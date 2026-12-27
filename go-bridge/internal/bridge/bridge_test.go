package bridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chelinho139/wow-ai/go-bridge/internal/config"
	"github.com/chelinho139/wow-ai/go-bridge/internal/llm"
	"github.com/chelinho139/wow-ai/go-bridge/internal/protocol"
)

// fakeLLM is a minimal OpenAI-compatible endpoint that records the prompts it sees.
// responses, when set, scripts the replies in order (used by enforcement tests).
type fakeLLM struct {
	mu        sync.Mutex
	prompts   []string
	systems   []string
	bodies    []string
	responses []string
}

func (f *fakeLLM) lastBody() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bodies) == 0 {
		return ""
	}
	return f.bodies[len(f.bodies)-1]
}

func (f *fakeLLM) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prompts)
}

func (f *fakeLLM) lastPrompt() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.prompts) == 0 {
		return ""
	}
	return f.prompts[len(f.prompts)-1]
}

func (f *fakeLLM) lastSystem() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.systems) == 0 {
		return ""
	}
	return f.systems[len(f.systems)-1]
}

func (f *fakeLLM) server() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		prompt, system := "", ""
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if prompt == "" && req.Messages[i].Role == "user" {
				prompt = req.Messages[i].Content
			}
			if req.Messages[i].Role == "system" {
				system = req.Messages[i].Content
				break
			}
		}
		f.mu.Lock()
		f.prompts = append(f.prompts, prompt)
		f.systems = append(f.systems, system)
		f.bodies = append(f.bodies, string(body))
		reply := `{"text":"Paris."}`
		if len(f.responses) > 0 {
			reply, f.responses = f.responses[0], f.responses[1:]
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"content": reply}},
			},
		})
	})
	return httptest.NewServer(mux)
}

func newTestEngine(t *testing.T, baseURL string) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.AddonDir = dir
	cfg.Slots = 5
	cfg.MaxInstances = 1
	cfg.MaxParallel = 2
	cfg.DefaultCwd = dir
	cfg.LLM.Provider = "openai"
	cfg.LLM.BaseURL = baseURL
	cfg.LLM.APIKey = "test-key"
	cfg.LLM.Model = "test-model"
	e := New(cfg, filepath.Join(dir, "config.json"), func(string) {})
	return e, dir
}

func sayJob(id int, text string) protocol.Job {
	return protocol.Job{
		Session: "sess", Chat: "saychat", ID: id, Cwd: "",
		Text: text, SayHelp: true, Instance: 1, Via: "pixel",
	}
}

// A say line must be collected, not answered. The LLM is untouched until the flush.
func TestSayJobsAreCollectedNotAnswered(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.dispatch(context.Background(), sayJob(1, "what is the capital of France?"))
	e.dispatch(context.Background(), sayJob(2, "and of Italy?"))

	if got := fake.calls(); got != 0 {
		t.Fatalf("say lines must not reach the LLM before the flush, got %d calls", got)
	}
	if len(e.sayBuf[1]) != 2 {
		t.Fatalf("expected 2 collected say lines, got %d", len(e.sayBuf[1]))
	}
}

// flushSay ships one batch, clears the buffer, and publishes the answer as sayText.
func TestSayFlushShipsBatchAndClears(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, dir := newTestEngine(t, srv.URL)

	e.dispatch(context.Background(), sayJob(1, "what is the capital of France?"))
	e.dispatch(context.Background(), sayJob(2, "and of Italy?"))

	// Force the "answer" roll for this test.
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.flushSay(context.Background())

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fake.calls() != 1 {
		t.Fatalf("expected exactly one batched LLM call, got %d", fake.calls())
	}
	p := fake.lastPrompt()
	if !strings.Contains(p, "what is the capital of France?") || !strings.Contains(p, "and of Italy?") {
		t.Fatalf("batch must carry every collected line, got:\n%s", p)
	}
	if len(e.sayBuf[1]) != 0 {
		t.Fatalf("buffer must be cleared after the flush, still %d", len(e.sayBuf[1]))
	}

	// The answer must land in the slot file as sayText, so the addon speaks it in /s.
	slot := filepath.Join(dir, "WoWAI_I01_S001", "Inbox.lua")
	deadline = time.Now().Add(3 * time.Second)
	for {
		b, err := os.ReadFile(slot)
		if err == nil && strings.Contains(string(b), `sayText = "paris."`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sayText never reached the slot file (err=%v)", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// When the roll says "stay quiet", the batch is dropped: no LLM call, buffer
// cleared, and a done reply goes out so the addon stops waiting.
func TestSayFlushCanDropWithoutAnswering(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, dir := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Say.ReplyChance = config.Int(0)

	e.dispatch(context.Background(), sayJob(1, "anyone got spare gold?"))
	e.flushSay(context.Background())

	time.Sleep(50 * time.Millisecond)
	if fake.calls() != 0 {
		t.Fatalf("a dropped batch must not reach the LLM, got %d calls", fake.calls())
	}
	if len(e.sayBuf[1]) != 0 {
		t.Fatalf("dropped batch must be cleared, still %d", len(e.sayBuf[1]))
	}
	slot := filepath.Join(dir, "WoWAI_I01_S001", "Inbox.lua")
	b, err := os.ReadFile(slot)
	if err != nil || !strings.Contains(string(b), `status = "done"`) {
		t.Fatalf("a dropped batch should still publish a done reply so the addon stops waiting (err=%v):\n%s", err, b)
	}
	if strings.Contains(string(b), `sayText = `) {
		t.Fatalf("a dropped batch must not carry sayText:\n%s", b)
	}
}

// Web search is opt-in: with it on, the assistant request carries the tool and the
// hint; with it off, the request is the same plain chat as before.
func TestWebSearchToolIsOptIn(t *testing.T) {
	run := func(t *testing.T, enabled bool) string {
		t.Helper()
		fake := &fakeLLM{}
		srv := fake.server()
		defer srv.Close()
		e, _ := newTestEngine(t, srv.URL)
		e.Cfg.LLM.WebSearch = enabled
		e.dispatch(context.Background(), protocol.Job{
			Session: "sess", Chat: "chat1", ID: 1, Text: "what is nvidia at today?", Instance: 1, Via: "pixel",
		})
		deadline := time.Now().Add(3 * time.Second)
		for fake.calls() == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		return fake.lastBody()
	}

	on := run(t, true)
	if !strings.Contains(on, `"web_search"`) || !strings.Contains(on, `"tools"`) {
		t.Fatalf("web search tool missing from the request:\n%s", on)
	}
	if !strings.Contains(on, "You have a web_search tool") {
		t.Fatalf("the search hint must reach the system prompt:\n%s", on)
	}
	off := run(t, false)
	if strings.Contains(off, "web_search") || strings.Contains(off, `"tools"`) {
		t.Fatalf("tools must not be offered unless enabled:\n%s", off)
	}
}

// Web search must reach the persona modes too, not just the in-game assistant.
func TestWebSearchReachesPersonaModes(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)
	e.Cfg.LLM.WebSearch = true

	// say
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.dispatch(context.Background(), sayJob(1, "what is the nvda close today?"))
	e.flushSay(context.Background())
	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	sayBody := fake.lastBody()
	if !strings.Contains(sayBody, `"web_search"`) {
		t.Fatalf("say mode must offer the web_search tool:\n%s", sayBody)
	}
	if !strings.Contains(sayBody, "never say you will check") {
		t.Fatalf("the tool hint must reach the say prompt:\n%s", sayBody)
	}

	// whisper
	e.Cfg.Modes.Whisper.ReplyChance = config.Int(100)
	e.runJob(context.Background(), whisperJob(2, "what is nvda at?"))
	if body := fake.lastBody(); !strings.Contains(body, `"web_search"`) {
		t.Fatalf("whisper mode must offer the web_search tool:\n%s", body)
	}
}

// A lookup question must force a tool call instead of a "hold on, pulling it up"
// filler answer; ordinary chat must not force anything.
func TestLookupIntentForcesToolUse(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)
	e.Cfg.LLM.WebSearch = true
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)

	e.dispatch(context.Background(), sayJob(1, "what is the stock price of major tech companies today"))
	e.flushSay(context.Background())
	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if body := fake.lastBody(); !strings.Contains(body, `"tool_choice":"required"`) {
		t.Fatalf("a lookup question must force the tool:\n%s", body)
	}

	e.dispatch(context.Background(), sayJob(2, "hey, how is it going"))
	e.flushSay(context.Background())
	deadline = time.Now().Add(3 * time.Second)
	for fake.calls() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if body := fake.lastBody(); strings.Contains(body, `"tool_choice"`) {
		t.Fatalf("ordinary chat must not force a tool:\n%s", body)
	}
}

// A drop for one say batch must signal that batch's id, never the newer line's id:
// the newer one is what the addon is currently waiting for.
func TestDropSayKeepsItsOwnID(t *testing.T) {
	e, dir := newTestEngine(t, "http://127.0.0.1:1")
	e.mu.Lock()
	e.sayID[1] = 2 // a newer line has already been collected
	e.sayChat[1] = "saychat"
	e.mu.Unlock()

	e.dropSayReply(1, 1)

	sig := func(id int) string {
		n := protocol.SlotNumber(id, 5)
		return filepath.Join(dir, "WoWAI", "i01", "sig", protocol.Pad3(n)+".wav")
	}
	if _, err := os.Stat(sig(1)); err != nil {
		t.Fatalf("the dropped batch must be signalled: %v", err)
	}
	if _, err := os.Stat(sig(2)); err == nil {
		t.Fatal("a drop for batch 1 must not signal the newer id 2")
	}
}

// A normal chat job must still be answered at once: say collection must not gate it.
func TestChatJobIsUnaffectedBySayCollection(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.dispatch(context.Background(), sayJob(1, "some nearby say"))
	e.dispatch(context.Background(), protocol.Job{
		Session: "sess", Chat: "chat1", ID: 2, Text: "hello ai", Instance: 1, Via: "pixel",
	})

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fake.calls() != 1 {
		t.Fatalf("the chat message should be answered right away, got %d calls", fake.calls())
	}
	if got := fake.lastPrompt(); got != "hello ai" {
		t.Fatalf("chat job prompt got mixed with say lines: %q", got)
	}
	if len(e.sayBuf[1]) != 1 {
		t.Fatalf("the say line must stay collected, buffer=%d", len(e.sayBuf[1]))
	}
}

// With say mode switched off, even a certain reply roll must not reach the LLM;
// the batch is dropped and the addon is told the batch is done.
func TestSayModeOffDropsWithoutAnswering(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, dir := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Say.Enabled = config.Bool(false)
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)

	e.dispatch(context.Background(), sayJob(1, "anyone about?"))
	e.flushSay(context.Background())

	time.Sleep(50 * time.Millisecond)
	if fake.calls() != 0 {
		t.Fatalf("say mode off must not reach the LLM, got %d calls", fake.calls())
	}
	slot := filepath.Join(dir, "WoWAI_I01_S001", "Inbox.lua")
	b, err := os.ReadFile(slot)
	if err != nil || !strings.Contains(string(b), `status = "done"`) {
		t.Fatalf("say mode off should publish a done reply so the addon stops waiting (err=%v):\n%s", err, b)
	}
	if strings.Contains(string(b), `sayText = `) {
		t.Fatalf("say mode off must not carry sayText:\n%s", b)
	}
}

// With whisper mode switched off, the bridge answers "skip" without calling the LLM.
func TestWhisperModeOffSkipsWithoutLLM(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, dir := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Whisper.Enabled = config.Bool(false)
	e.runJob(context.Background(), whisperJob(1, "hey are you there?"))

	if fake.calls() != 0 {
		t.Fatalf("whisper mode off must not reach the LLM, got %d calls", fake.calls())
	}
	slot := filepath.Join(dir, "WoWAI_I01_S001", "Inbox.lua")
	b, err := os.ReadFile(slot)
	if err != nil {
		t.Fatalf("whisper reply was never written: %v", err)
	}
	if !strings.Contains(string(b), `whisperAction = "skip"`) {
		t.Fatalf("whisper mode off must publish a skip action:\n%s", b)
	}
	if strings.Contains(string(b), `whisperText = `) {
		t.Fatalf("a skip must not carry whisperText:\n%s", b)
	}
}

func whisperJob(id int, text string) protocol.Job {
	return protocol.Job{
		Session: "sess", Chat: "wchat", ID: id, Cwd: "",
		Text: text, WhisperHelp: true, Instance: 1, Via: "pixel",
	}
}

// The settings-UI Reply style dropdowns are the whisper persona prompt. Choosing
// another option replaces that trait in the prompt while the other defaults stay.
func TestWhisperStyleReachesLLM(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Whisper.Style = map[string]string{"personality": "sarcastic", "education": "phd"}
	e.runJob(context.Background(), whisperJob(1, "hey"))

	sys := fake.lastSystem()
	if !strings.Contains(sys, "dry and sarcastic") || !strings.Contains(sys, "doctoral-level expert") {
		t.Fatalf("whisper style selections did not reach the system prompt:\n%s", sys)
	}
	if strings.Contains(sys, "cocky alpha-male") {
		t.Fatal("the selected personality must replace the default whisper voice")
	}
	// Untouched fields still use their default persona options.
	if !strings.Contains(sys, "ALL LOWERCASE") || !strings.Contains(sys, "NEVER let them figure out you are an AI") {
		t.Fatalf("untouched whisper fields lost their default text:\n%s", sys)
	}
}

// With the dropdowns left on Default, the prompt is the built-in persona built
// from the default options — no extra overlay block.
func TestDefaultStyleUsesDefaultPersona(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.runJob(context.Background(), whisperJob(1, "hey"))

	sys := fake.lastSystem()
	if !strings.Contains(sys, "cocky alpha-male") || !strings.Contains(sys, "How to answer") {
		t.Fatalf("default whisper persona missing:\n%s", sys)
	}
	if strings.Contains(sys, "Reply style for this character") {
		t.Fatalf("default style should add no separate style block:\n%s", sys)
	}
}

// The say collector must apply its own style selection and leave other traits.
func TestSayStyleReachesLLM(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.Cfg.Modes.Say.Style = map[string]string{"personality": "witty"}
	e.dispatch(context.Background(), sayJob(1, "what is the capital of France?"))
	e.flushSay(context.Background())

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	sys := fake.lastSystem()
	if !strings.Contains(sys, "quick and witty") {
		t.Fatalf("say style selection did not reach the system prompt:\n%s", sys)
	}
	if strings.Contains(sys, "sharp, chill and a little sleep-deprived") {
		t.Fatalf("say personality selection must replace the default personality:\n%s", sys)
	}
	if !strings.Contains(sys, "university PhD student") || !strings.Contains(sys, "make the player look smart") {
		t.Fatalf("untouched say persona fields must stay:\n%s", sys)
	}
}

// Each mode's Rules box must reach that mode's prompt, and only that mode's: the
// box would otherwise save to config.json and silently do nothing.
func TestRulesReachOnlyTheirOwnModePrompt(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	const sayRule = "never mention gold"
	const masterRule = "keep it short"
	e.Cfg.Rules = masterRule
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.Cfg.Modes.Say.Rules = sayRule
	e.dispatch(context.Background(), sayJob(1, "can someone spot me 100g?"))
	e.flushSay(context.Background())

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	sys := fake.lastSystem()
	if !strings.Contains(sys, "Rules for this mode") || !strings.Contains(sys, "- "+sayRule) {
		t.Fatalf("say rules did not reach the say prompt:\n%s", sys)
	}
	if !strings.Contains(sys, "Master rules") || !strings.Contains(sys, "- "+masterRule) {
		t.Fatalf("master rules did not reach the say prompt:\n%s", sys)
	}
	if !strings.Contains(sys, "PhD student") {
		t.Fatal("rules must not replace the say persona")
	}

	// A whisper job must not pick up the say rules, but does get the master rules.
	e.Cfg.Modes.Whisper.ReplyChance = config.Int(100)
	e.runJob(context.Background(), whisperJob(2, "hello"))
	whisperSys := fake.lastSystem()
	if strings.Contains(whisperSys, sayRule) {
		t.Fatalf("say rules leaked into the whisper prompt:\n%s", whisperSys)
	}
	if !strings.Contains(whisperSys, "- "+masterRule) {
		t.Fatalf("master rules must reach every mode:\n%s", whisperSys)
	}
}

// Shared beliefs are common ground: one setting must reach every persona prompt,
// including say, whose beliefs no longer live in a per-mode dropdown.
func TestSharedBeliefsReachEveryMode(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Beliefs = "gold has no value here"
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.dispatch(context.Background(), sayJob(1, "can someone spot me 100g?"))
	e.flushSay(context.Background())
	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	saySys := fake.lastSystem()
	if !strings.Contains(saySys, "- gold has no value here") {
		t.Fatalf("shared beliefs did not reach the say prompt:\n%s", saySys)
	}
	if strings.Contains(saySys, "What you believe:") {
		t.Fatal("say must not carry a built-in stance; Beliefs & facts is the only source")
	}

	// Same block for whisper.
	e.Cfg.Modes.Whisper.ReplyChance = config.Int(100)
	e.runJob(context.Background(), whisperJob(2, "hey"))
	if sys := fake.lastSystem(); !strings.Contains(sys, "- gold has no value here") {
		t.Fatalf("shared beliefs did not reach the whisper prompt:\n%s", sys)
	}
}

// A skip rule is enforced before the model: the line never becomes an API call.
func TestSaySkipRuleNeverCallsModel(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.Cfg.Enforce.SkipLines = "casting rejuvenation on you"
	e.dispatch(context.Background(), sayJob(1, "Bob: Casting Rejuvenation on you, but you're not in line of sight!"))
	e.flushSay(context.Background())

	time.Sleep(300 * time.Millisecond)
	if n := fake.calls(); n != 0 {
		t.Fatalf("a skipped line must not reach the model, got %d call(s)", n)
	}
	if h := sayHistoryLen(e); h != 0 {
		t.Fatalf("a skipped line must not enter the conversation, got %d messages", h)
	}
}

// A banned phrase is caught after the reply and retried once with a correction.
func TestWhisperEnforcementRetriesBannedPhrase(t *testing.T) {
	fake := &fakeLLM{responses: []string{
		`{"text":"flag room is a mess"}`,
		`{"text":"go get the flag yourself"}`,
	}}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Whisper.ReplyChance = config.Int(100)
	e.Cfg.Enforce.Banned = "flag room"
	e.Cfg.Enforce.OnViolation = "retry"
	job := whisperJob(1, "where is the objective?")
	e.runJob(context.Background(), job)

	if n := fake.calls(); n != 2 {
		t.Fatalf("a violation must trigger exactly one retry (2 calls), got %d", n)
	}
	if sys := fake.lastSystem(); !strings.Contains(sys, "was rejected because it") || !strings.Contains(sys, "banned phrase") {
		t.Fatalf("the retry prompt must say what was rejected and why:\n%s", sys)
	}
	e.mu.Lock()
	hist := append([]llm.Message(nil), e.history[protocol.ChatKey(job)]...)
	e.mu.Unlock()
	if len(hist) == 0 {
		t.Fatal("the accepted reply should be kept in history")
	}
	if last := hist[len(hist)-1].Content; strings.Contains(last, "flag room") || last != "go get the flag yourself" {
		t.Fatalf("the rejected line must not be the one spoken: %q", last)
	}
}

// With "stay silent" the violating reply is dropped and no retry is spent.
func TestWhisperEnforcementDropStaysSilent(t *testing.T) {
	fake := &fakeLLM{responses: []string{`{"text":"flag room is a mess"}`}}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Whisper.ReplyChance = config.Int(100)
	e.Cfg.Enforce.Banned = "flag room"
	e.Cfg.Enforce.OnViolation = "drop"
	job := whisperJob(1, "where is the objective?")
	e.runJob(context.Background(), job)

	if n := fake.calls(); n != 1 {
		t.Fatalf("drop must not retry, got %d call(s)", n)
	}
	e.mu.Lock()
	hist := append([]llm.Message(nil), e.history[protocol.ChatKey(job)]...)
	e.mu.Unlock()
	if len(hist) == 0 || hist[len(hist)-1].Content != "" {
		t.Fatalf("a dropped reply must not be spoken: %+v", hist)
	}
}

// The no-repeat check works on the say batch: a reply made of the player's own
// words is rejected and the retry's wording is what gets spoken.
func TestSayEnforcementNoRepeat(t *testing.T) {
	fake := &fakeLLM{responses: []string{
		`{"text":"the flag room is the whole fight"}`,
		`{"text":"pull the map instead of arguing"}`,
	}}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.Cfg.Enforce.NoRepeat = true
	e.Cfg.Enforce.RepeatMaxPct = config.Int(40)
	e.dispatch(context.Background(), sayJob(1, "Bob: is the flag room the whole fight?"))
	e.flushSay(context.Background())

	deadline := time.Now().Add(3 * time.Second)
	for sayHistoryLen(e) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := fake.calls(); n != 2 {
		t.Fatalf("expected a retry for the repeated words, got %d call(s)", n)
	}
	e.mu.Lock()
	hist := append([]llm.Message(nil), e.history["say:1"]...)
	e.mu.Unlock()
	if len(hist) < 2 || hist[len(hist)-1].Content != "pull the map instead of arguing" {
		t.Fatalf("the retry's line should be the one spoken: %+v", hist)
	}
}

func sayHistoryLen(e *Engine) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.history["say:1"])
}

// A batch must keep each line's speaker label, both in the prompt the model sees
// and in the history kept for the next turn.
func TestSaySpeakerLabelReachesModelAndHistory(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Say.ReplyChance = config.Int(100)
	e.dispatch(context.Background(), sayJob(1, "Bob: where is the trainer?"))
	e.dispatch(context.Background(), sayJob(2, "Jane: depends on your faction"))
	e.flushSay(context.Background())

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fake.calls() != 1 {
		t.Fatalf("expected one batched call, got %d", fake.calls())
	}
	p := fake.lastPrompt()
	if !strings.Contains(p, "1: Bob: where is the trainer?") || !strings.Contains(p, "2: Jane: depends on your faction") {
		t.Fatalf("the numbered batch must carry each speaker:\n%s", p)
	}

	// The same labelled lines are the history the next turn builds on.
	deadline = time.Now().Add(2 * time.Second)
	for {
		e.mu.Lock()
		hist := append([]llm.Message(nil), e.history["say:1"]...)
		e.mu.Unlock()
		if len(hist) > 0 {
			if hist[0].Role != "user" || !strings.Contains(hist[0].Content, "Bob: where is the trainer?") {
				t.Fatalf("history must keep the speakers, got %+v", hist)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("say history was never recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func partyJob(id int, text string) protocol.Job {
	return protocol.Job{
		Session: "sess", Chat: "partychat", ID: id, Cwd: "",
		Text: text, PartyHelp: true, Instance: 1, Via: "pixel",
	}
}

// A lowered party reply chance skips on purpose without waking the model, and
// still publishes a done reply so the addon stops waiting on that id.
func TestPartyReplyChanceSkipsWithoutCallingModel(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, dir := newTestEngine(t, srv.URL)

	e.Cfg.Modes.Party.ReplyChance = config.Int(0)
	e.dispatch(context.Background(), partyJob(1, "Bob: ready?"))

	time.Sleep(60 * time.Millisecond)
	if fake.calls() != 0 {
		t.Fatalf("reply chance 0 must not reach the LLM, got %d calls", fake.calls())
	}
	slot := filepath.Join(dir, "WoWAI_I01_S001", "Inbox.lua")
	b, err := os.ReadFile(slot)
	if err != nil || !strings.Contains(string(b), `status = "done"`) {
		t.Fatalf("a chance-skip should still publish a done reply so the addon stops waiting (err=%v):\n%s", err, b)
	}
}

// The default (100%) still asks the model for party lines, like whisper always does.
func TestPartyReplyChanceDefaultAsksModel(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	e.dispatch(context.Background(), partyJob(1, "Bob: ready?"))

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fake.calls() != 1 {
		t.Fatalf("party at 100%% should ask the model, got %d calls", fake.calls())
	}
}

// The Status tab's Inject test has to produce the same wire record the addon
// would, so a test run exercises the real mode path rather than the assist one.
func TestInjectPayloadCarriesModeSpeakerAndSelf(t *testing.T) {
	cases := []struct {
		mode string
		want protocol.Coach
	}{
		{"", protocol.CoachNone},
		{"assist", protocol.CoachNone},
		{"say", protocol.CoachSay},
		{"whisper", protocol.CoachWhisper},
		{"party", protocol.CoachParty},
		{"SAY", protocol.CoachSay},
		{"nonsense", protocol.CoachNone},
	}
	for _, c := range cases {
		payload, mode := injectPayload(7, InjectOptions{
			Text: "hello there", Mode: c.mode, From: "Brataa", Self: "Kevington", Instance: 2,
		})
		jobs := protocol.JobsFromStrip(7, payload)
		if len(jobs) != 1 {
			t.Fatalf("mode %q: got %d jobs, want 1", c.mode, len(jobs))
		}
		j := jobs[0]
		if got := j.CoachFor(); got != c.want {
			t.Errorf("mode %q: coach = %v, want %v", c.mode, got, c.want)
		}
		if j.Text != "Brataa: hello there" {
			t.Errorf("mode %q: text = %q", c.mode, j.Text)
		}
		if j.Ctx != "Character: Kevington" {
			t.Errorf("mode %q: ctx = %q", c.mode, j.Ctx)
		}
		if j.Instance != 2 {
			t.Errorf("mode %q: instance = %d, want 2", c.mode, j.Instance)
		}
		if c.mode == "say" && mode != "say" || c.mode == "" && mode != "assist" {
			t.Errorf("mode %q: reported %q", c.mode, mode)
		}
	}
}

// With no speaker and no self name the record must stay the plain 7-field one
// the old inject produced, so the bridge falls back to the last known context.
func TestInjectPayloadWithoutExtras(t *testing.T) {
	payload, _ := injectPayload(1, InjectOptions{Text: "plain line"})
	jobs := protocol.JobsFromStrip(1, payload)
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
	j := jobs[0]
	if j.Text != "plain line" || j.Ctx != "" || j.Instance != 1 || j.CoachFor() != protocol.CoachNone {
		t.Errorf("job = %+v", j)
	}
}

// An injected say line must go through the real collector, carrying the speaker
// label and the self name the Status tab supplied.
func TestInjectSayReachesCollectorWithSpeakerAndSelf(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)
	e.Cfg.Modes.Say.ReplyChance = config.Int(100)

	if _, err := e.Inject(InjectOptions{
		Text: "you are a bot", Mode: "say", From: "Brataa", Self: "Kev",
	}); err != nil {
		t.Fatalf("inject: %v", err)
	}
	if got := e.context[1]; got != "Character: Kev" {
		t.Fatalf("context = %q, want the self name", got)
	}
	if len(e.sayBuf[1]) != 1 || e.sayBuf[1][0] != "Brataa: you are a bot" {
		t.Fatalf("say buffer = %q", e.sayBuf[1])
	}

	e.flushSay(context.Background())
	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := fake.calls(); got != 1 {
		t.Fatalf("expected one LLM call after the flush, got %d", got)
	}
	if p := fake.lastPrompt(); !strings.Contains(p, "Brataa: you are a bot") {
		t.Fatalf("prompt lost the speaker:\n%s", p)
	}
	if sys := fake.lastSystem(); !strings.Contains(sys, "Character: Kev") {
		t.Fatalf("system prompt lost the self name:\n%s", sys)
	}
}

// Whisper injection must take the persona path (not assist) and still carry the
// speaker and the self name.
func TestInjectWhisperReachesPersona(t *testing.T) {
	fake := &fakeLLM{}
	srv := fake.server()
	defer srv.Close()
	e, _ := newTestEngine(t, srv.URL)

	if _, err := e.Inject(InjectOptions{
		Text: "why did you ninja that", Mode: "whisper", From: "Khd", Self: "Kev",
	}); err != nil {
		t.Fatalf("inject: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fake.calls() != 1 {
		t.Fatalf("expected one LLM call, got %d", fake.calls())
	}
	if p := fake.lastPrompt(); !strings.Contains(p, "Khd: why did you ninja that") {
		t.Fatalf("prompt lost the speaker:\n%s", p)
	}
	if sys := fake.lastSystem(); !strings.Contains(sys, "Character: Kev") {
		t.Fatalf("system prompt lost the self name:\n%s", sys)
	}
}

// isShortBurst is the Short burst checkbox trigger: more than 3 say lines
// within any 1-second sliding window.
func TestIsShortBurst(t *testing.T) {
	base := time.Unix(1700000000, 0)
	at := func(ms ...int) []time.Time {
		out := make([]time.Time, len(ms))
		for i, m := range ms {
			out[i] = base.Add(time.Duration(m) * time.Millisecond)
		}
		return out
	}
	cases := []struct {
		name string
		ms   []int
		want bool
	}{
		{"three lines in 1s is not more than 3", []int{0, 100, 200}, false},
		{"four lines in 1s (exactly at boundary)", []int{0, 300, 600, 1000}, true},
		{"four lines just over 1s apart", []int{0, 300, 600, 1001}, false},
		{"four lines spread over 3s", []int{0, 700, 1400, 2100}, false},
		{"six lines, only pairs close", []int{0, 100, 2000, 2100, 4000, 4100}, false},
		{"a burst later in a longer batch", []int{0, 500, 1200, 1400, 1600, 1800}, true},
		{"two bursts split apart", []int{0, 100, 200, 3000, 3100, 3200, 3300}, true},
	}
	for _, c := range cases {
		if got := isShortBurst(at(c.ms...)); got != c.want {
			t.Fatalf("%s (%v): isShortBurst = %v, want %v", c.name, c.ms, got, c.want)
		}
	}
	if isShortBurst(nil) || isShortBurst(at(0, 0, 0, 0)[:0]) {
		t.Fatal("empty batch must not be a burst")
	}
}

func waitSayCalls(t *testing.T, fake *fakeLLM) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for fake.calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fake.calls() == 0 {
		t.Fatal("LLM was never called")
	}
}

// The Short burst checkbox is a separate on/off setting under Say mode's Reply
// style. When on it only changes the prompt for a short burst: more than 3 say
// lines within 1 second. Normal batches, bursts with the box off, and non-say
// modes keep their normal How to answer behavior.
func TestSayShortBurstCheckboxOnlyActivatesOnBurst(t *testing.T) {
	const defaultClause = "Speak up on almost anything that means something"
	const focusedClause = "Speak up on questions, factual claims, jokes and game talk"
	const burstClause = "Reply ONLY to that one line"
	four := []string{"Bob: one", "Jane: two", "Bob: three", "Jane: four"}
	cases := []struct {
		name       string
		shortBurst bool
		style      map[string]string
		lines      []string
		spreadMs   []int // optional: override arrival times for burst testing
		skip       string
		wantBurst  bool
		wantClause string
		notWant    string
	}{
		{
			name:       "checkbox on + four rapid lines triggers the burst prompt",
			shortBurst: true,
			lines:      four,
			wantBurst:  true,
			wantClause: burstClause,
			notWant:    defaultClause,
		},
		{
			name:       "checkbox on + focused dropdown + burst replaces How to answer",
			shortBurst: true,
			style:      map[string]string{"how_to_answer": "focused"},
			lines:      four,
			wantBurst:  true,
			wantClause: burstClause,
			notWant:    focusedClause,
		},
		{
			name:       "checkbox on + three rapid lines keeps the normal dropdown",
			shortBurst: true,
			lines:      four[:3],
			wantClause: defaultClause,
		},
		{
			name:       "checkbox on + four lines spread over 3 seconds stays normal",
			shortBurst: true,
			lines:      four,
			spreadMs:   []int{0, 700, 1400, 2100},
			wantClause: defaultClause,
		},
		{
			name:       "checkbox on + skip rules leave fewer than four lines, no burst",
			shortBurst: true,
			lines:      []string{"Bob: real question?", "Jane: real too", "Bob: third real", "Addon: casting rejuvenation on you"},
			skip:       "casting rejuvenation",
			wantClause: defaultClause,
		},
		{
			name:       "checkbox off + four rapid lines stays normal",
			shortBurst: false,
			lines:      four,
			wantClause: defaultClause,
		},
		{
			name:       "checkbox on + focused dropdown + three rapid lines stays focused",
			shortBurst: true,
			style:      map[string]string{"how_to_answer": "focused"},
			lines:      four[:3],
			wantClause: focusedClause,
			notWant:    "this batch is a short burst",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &fakeLLM{}
			srv := fake.server()
			defer srv.Close()
			e, _ := newTestEngine(t, srv.URL)
			e.Cfg.Modes.Say.ReplyChance = config.Int(100)
			e.Cfg.Modes.Say.ShortBurst = c.shortBurst
			e.Cfg.Modes.Say.Style = c.style
			e.Cfg.Enforce.SkipLines = c.skip
			for i, l := range c.lines {
				e.dispatch(context.Background(), sayJob(i+1, l))
			}
			if len(c.spreadMs) > 0 {
				base := time.Now()
				e.mu.Lock()
				e.sayAt[1] = make([]time.Time, len(c.spreadMs))
				for i, ms := range c.spreadMs {
					e.sayAt[1][i] = base.Add(time.Duration(ms) * time.Millisecond)
				}
				e.mu.Unlock()
			}
			e.flushSay(context.Background())
			waitSayCalls(t, fake)
			sys := fake.lastSystem()
			if !strings.Contains(sys, c.wantClause) {
				t.Fatalf("system prompt missing %q:\n%s", c.wantClause, sys)
			}
			burstClause := strings.Contains(sys, "this batch is a short burst")
			if burstClause != c.wantBurst {
				t.Fatalf("burst clause present = %v, want %v:\n%s", burstClause, c.wantBurst, sys)
			}
			if c.notWant != "" && strings.Contains(sys, c.notWant) {
				t.Fatalf("system prompt should not contain %q:\n%s", c.notWant, sys)
			}
			if c.wantBurst {
				for _, want := range []string{"more than 3 nearby lines", "Reply ONLY to that one line", "do not try to cover several points"} {
					if !strings.Contains(sys, want) {
						t.Fatalf("burst prompt missing %q:\n%s", want, sys)
					}
				}
			}
		})
	}
}
