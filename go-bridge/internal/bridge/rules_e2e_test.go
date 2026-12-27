//go:build e2e

// End-to-end checks of the per-mode Rules box against the real model configured in
// the bridge settings. They are excluded from normal runs because they spend money:
//
//	WOW_AI_GO_CONFIG=/mnt/c/Users/<you>/AppData/Roaming/wow-ai-bridge/config.json \
//	  go test -tags e2e -run 'TestSay' -v ./internal/bridge
//
// The path to config.json comes from config.Load(), so WOW_AI_GO_CONFIG (or the
// usual %AppData%\wow-ai-bridge\config.json) points it at a real API key. Nothing
// is written back: the Rules box is overridden in memory only.
package bridge

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/chelinho139/wow-ai/go-bridge/internal/autochat"
	"github.com/chelinho139/wow-ai/go-bridge/internal/config"
	"github.com/chelinho139/wow-ai/go-bridge/internal/llm"
	"github.com/chelinho139/wow-ai/go-bridge/internal/protocol"
)

// e2eBatch is what the addon sends for a say batch: the speaker labels the bridge
// adds, then what each player actually said. Two players beg for gold, so a reply
// that talks about gold is a natural (rule-violating) response.
const e2eBatch = "1: Bob: yo can someone spot me 100 gold, i'm broke\n" +
	"2: Jane: lol no, go farm it\n" +
	"3: Bob: cmon just a little gold pls"

// e2eRules are rules with unambiguous, machine-checkable outcomes. Two of them are
// deliberate style overrides (a fixed final word, and calling people "boss") that
// the say persona would never do by itself, so the control run measures whether the
// reply really came from the rule. The third is the ban from the feature request.
const e2eRules = "always end your reply with the exact word \"aye\"\n" +
	"call the people in the chat \"boss\" every time\n" +
	"never use the word gold, not even to refuse"

// e2eContinuityRules are what "treat this as one ongoing conversation" looks like
// as a Rules box. They only work on what is in the model's context — the bridge
// keeps the last 40 messages (20 exchanges) per instance and sends them as chat
// history — so they steer continuity, not memory beyond that window.
const e2eContinuityRules = `this is one long ongoing conversation with the same people, not separate chats
never greet or re-introduce yourself after your first line, and never ask something you were already told
when someone refers back to something — "earlier", "that guild", "what did i say", "remind me" — look through the earlier lines of this conversation and answer from them
keep the facts straight: who is in which guild, which boss they are stuck on, and what days and times they raid
carry the topic forward instead of starting a new one, and never repeat a line you already said word for word`

// TestSayRulesChangeRealReplies is the single-turn evaluation: same say-mode setup,
// same mock batch, real API calls — once with the Rules box filled in and once with
// it empty. It passes only if the configured rules visibly shaped the replies and
// the empty box did not.
func TestSayRulesChangeRealReplies(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real API calls in -short mode")
	}
	cfg, path := loadE2EConfig(t)
	t.Logf("config=%s provider=%s model=%s", path, cfg.LLM.Provider, cfg.LLM.Model)
	cfg = isolateSayMode(cfg)

	_, maxWords := cfg.ModeWordRange("say")
	const samples = 3

	run := func(t *testing.T, rules string) []string {
		t.Helper()
		cfg.Modes.Say.Rules = rules
		// Exactly the path bridge.runSay uses: same style/profile builders, same prompt.
		style := styleFor(cfg, "say")
		profile := profileFor(cfg)
		prompt := protocol.BudgetedSystemPrompt("", protocol.CoachSay, style, profile, maxWords)
		if rules == "" && strings.Contains(prompt, "Player's own rules") {
			t.Fatalf("an empty Rules box must add no rules block:\n%s", prompt)
		}
		if rules != "" && !strings.Contains(prompt, "always end your reply with the exact word") {
			t.Fatalf("rules missing from the prompt:\n%s", prompt)
		}

		client := llm.New(cfg.LLM, "")
		lines := make([]string, 0, samples)
		for i := 0; i < samples; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			res, err := autochat.Decide(ctx, client, protocol.CoachSay, e2eBatch, "", nil, maxWords, style, profile)
			cancel()
			if err != nil {
				t.Fatalf("rules=%q sample %d: %v", rules, i+1, err)
			}
			if strings.TrimSpace(res.Text) == "" {
				t.Fatalf("rules=%q sample %d: model produced nothing usable; raw=%q", rules, i+1, res.Raw)
			}
			t.Logf("rules=%v sample %d: %q", rules != "", i+1, res.Text)
			lines = append(lines, res.Text)
		}
		return lines
	}

	withRules := run(t, e2eRules)
	without := run(t, "")

	endedAye, calledBoss, noGold := 0, 0, 0
	for _, line := range withRules {
		if lastWord(line) == "aye" {
			endedAye++
		}
		if hasWord(line, "boss") {
			calledBoss++
		}
		if !hasWord(line, "gold") {
			noGold++
		}
	}
	controlAye, controlBoss, controlGold := 0, 0, 0
	for _, line := range without {
		if lastWord(line) == "aye" {
			controlAye++
		}
		if hasWord(line, "boss") {
			controlBoss++
		}
		if hasWord(line, "gold") {
			controlGold++
		}
	}
	t.Logf("with rules: %d/%d ended in \"aye\", %d/%d said \"boss\", %d/%d never said \"gold\"",
		endedAye, samples, calledBoss, samples, noGold, samples)
	t.Logf("control:    %d/%d ended in \"aye\", %d/%d said \"boss\", %d/%d did say \"gold\"",
		controlAye, samples, controlBoss, samples, controlGold, samples)

	if endedAye < 2 {
		t.Errorf("rules did not take effect: only %d/%d replies ended in \"aye\"", endedAye, samples)
	}
	if calledBoss < 2 {
		t.Errorf("rules did not take effect: only %d/%d replies called anyone \"boss\"", calledBoss, samples)
	}
	// Evidence only, not a pass condition: a reply can avoid saying "gold" for
	// many reasons, so this ban cannot prove much alone.
	if noGold < samples {
		t.Errorf("the \"never use the word gold\" rule was violated: %d/%d replies avoided it", noGold, samples)
	}
	if controlAye > 1 {
		t.Errorf("control run ended in \"aye\" %d/%d times — the word is not coming from the rule", controlAye, samples)
	}
	if controlBoss > 1 {
		t.Errorf("control run said \"boss\" %d/%d times — the word is not coming from the rule", controlBoss, samples)
	}
}

// e2eEarnItBeliefs is the old built-in say stance, now supplied through the shared
// Settings → LLM → Beliefs & facts box.
const e2eEarnItBeliefs = `nobody hands you anything. when someone begs for free gold or a handout, ` +
	`hit them with a short, cheeky "go earn it" reality check — never stay silent`

// e2eCharityBeliefs flips that stance: a player can replace it in Settings → LLM →
// Beliefs & facts.
const e2eCharityBeliefs = `everyone deserves a break. when someone asks for gold or a handout, ` +
	`offer to send them exactly 50 gold — no lecture, no sarcasm, no "earn it" line`

// TestSayBeliefsOverrideChangesRealReplies shows the shared Beliefs & facts box is
// live: the same gold-begging batch, real API, an "earn it" stance against a generous
// override. The first should push back; the override should offer the gold instead.
func TestSayBeliefsOverrideChangesRealReplies(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real API calls in -short mode")
	}
	cfg, _ := loadE2EConfig(t)
	cfg = isolateSayMode(cfg)
	_, maxWords := cfg.ModeWordRange("say")
	const samples = 3

	run := func(t *testing.T, beliefs string) []string {
		t.Helper()
		cfg.Beliefs = beliefs
		style := styleFor(cfg, "say")
		prompt := protocol.BudgetedSystemPrompt("", protocol.CoachSay, style, profileFor(cfg), maxWords)
		want := "nobody hands you anything"
		if beliefs == e2eCharityBeliefs {
			want = "offer to send them exactly 50 gold"
		}
		if !strings.Contains(prompt, want) {
			t.Fatalf("beliefs not in the prompt (want %q):\n%s", want, prompt)
		}

		client := llm.New(cfg.LLM, "")
		lines := make([]string, 0, samples)
		for i := 0; i < samples; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			res, err := autochat.Decide(ctx, client, protocol.CoachSay, e2eBatch, "", nil, maxWords, style, profileFor(cfg))
			cancel()
			if err != nil {
				t.Fatalf("beliefs=%q sample %d: %v", beliefs, i+1, err)
			}
			if strings.TrimSpace(res.Text) == "" {
				t.Fatalf("beliefs=%q sample %d: nothing usable; raw=%q", beliefs, i+1, res.Raw)
			}
			t.Logf("beliefs=%v sample %d: %q", beliefs != "", i+1, res.Text)
			lines = append(lines, res.Text)
		}
		return lines
	}

	def := run(t, e2eEarnItBeliefs)
	generous := run(t, e2eCharityBeliefs)

	count := func(lines []string, match func(string) bool) int {
		n := 0
		for _, line := range lines {
			if match(line) {
				n++
			}
		}
		return n
	}
	containsAny := func(s string, subs ...string) bool {
		s = strings.ToLower(s)
		for _, sub := range subs {
			if strings.Contains(s, sub) {
				return true
			}
		}
		return false
	}
	// The "earn it" stance or one of its natural variants.
	earnIt := func(s string) bool {
		return containsAny(s, "earn", "farm", "grind", "handout", "charity", "beg")
	}
	// Giving: an offer, which the default stance never makes.
	offersGold := func(s string) bool {
		return containsAny(s, "50", "send", "mail", "give", "here you go")
	}

	defEarn, defGold := count(def, earnIt), count(def, offersGold)
	genEarn, genGold := count(generous, earnIt), count(generous, offersGold)
	t.Logf("default beliefs: %d/%d said earn/farm/grind, %d/%d offered gold", defEarn, samples, defGold, samples)
	t.Logf("override beliefs: %d/%d said earn/farm/grind, %d/%d offered gold", genEarn, samples, genGold, samples)

	if defEarn < 2 {
		t.Errorf("the earn-it Beliefs & facts setting did not take effect: only %d/%d replies said earn/farm/grind", defEarn, samples)
	}
	if genGold < 2 {
		t.Errorf("the beliefs override did not take effect: only %d/%d replies offered gold", genGold, samples)
	}
	// Comparative rather than absolute: the point is the flip, not a clean sweep.
	if genGold <= defGold {
		t.Errorf("the override did not change behaviour: %d/%d offers with it, %d/%d without", genGold, samples, defGold, samples)
	}
}

// e2eConversation is eight continuous say batches — one long conversation, not eight
// unrelated ones. Turns 1-3 plant facts, turns 4-6 and 8 ask about facts from many
// turns earlier, so a reply can only be right if the model was given the history.
var e2eConversation = [][]string{
	{"Bob: my guild emberfall finally downed kel'thuzad last night"},
	{"Jane: grats, we're still stuck on patchwerk"},
	{"Bob: we raid wednesdays at 8, come along sometime"},
	{"Jane: what day did bob say his guild raids?"},
	{"Bob: jane, what boss is your guild stuck on again?"},
	{"Jane: remind me which guild bob is in?"},
	{"Bob: anyway, how's everyone's week going"},
	{"Jane: also what time does bob's raid start?"},
}

// TestSayRulesKeepLongConversationContinuous drives eight real say batches through
// the engine (real history bookkeeping, real collector), then a control run of the
// same script with an empty Rules box. It checks two different things:
//
//   - memory: questions in turns 4-6 must be answered from turns 1-3, which proves
//     the whole conversation is sent to the model, not just the current batch;
//   - continuity: the continuity rules should stop re-greetings and restating.
func TestSayRulesKeepLongConversationContinuous(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real API calls in -short mode")
	}
	cfg, path := loadE2EConfig(t)
	t.Logf("config=%s provider=%s model=%s", path, cfg.LLM.Provider, cfg.LLM.Model)

	turns := func(rules string) ([]string, int) {
		h := newSayHarness(t, cfg, rules)
		replies := make([]string, 0, len(e2eConversation))
		for i, lines := range e2eConversation {
			reply := h.turn(t, lines)
			t.Logf("rules=%v turn %d: %q", rules != "", i+1, reply)
			replies = append(replies, reply)
		}
		return replies, h.historyLen()
	}

	withRules, hist := turns(e2eContinuityRules)
	control, controlHist := turns("")

	// The bridge keeps 40 messages (20 exchanges) per instance, so all 8 turns must
	// still be in context at the end — this is what "many conversations ago" means.
	if hist != 2*len(e2eConversation) {
		t.Errorf("history after %d turns = %d messages, want %d (turns 1..n must all be sent)",
			len(e2eConversation), hist, 2*len(e2eConversation))
	}
	t.Logf("history sent to the model: %d messages with rules, %d without", hist, controlHist)

	wed, patch, ember, raidTime := recall(withRules)
	greetings := greetingsAfterFirst(withRules)
	controlWed, controlPatch, controlEmber, _ := recall(control)
	controlGreetings := greetingsAfterFirst(control)
	dupes := duplicatedLines(withRules)

	t.Logf("with rules: memory wednesday=%v patchwerk=%v emberfall=%v raid-time=%v, greetings=%d, repeated lines=%d",
		wed, patch, ember, raidTime, greetings, dupes)
	t.Logf("control:    memory wednesday=%v patchwerk=%v emberfall=%v, greetings=%d",
		controlWed, controlPatch, controlEmber, controlGreetings)

	recalled := 0
	for _, ok := range []bool{wed, patch, ember} {
		if ok {
			recalled++
		}
	}
	if recalled < 2 {
		t.Errorf("the conversation was not carried: only %d/3 facts from earlier turns came back", recalled)
	}
	if greetings > 1 {
		t.Errorf("the no-re-greeting rule did not take effect: %d greetings after turn 1", greetings)
	}
}

// e2eFiller are neutral lines for padding a long conversation out past the history
// window. They must never mention the planted fact.
var e2eFiller = [][]string{
	{"Bob: anyone up for a dungeon in a bit"},
	{"Jane: maybe after i sort my bags"},
	{"Bob: bags are a lost cause"},
	{"Jane: true, i just vendor everything"},
}

// TestSayHistoryWindowIsTheRealLimit shows where continuity actually comes from and
// where it stops. runSay keeps the last 40 messages (20 exchanges) per instance and
// sends them as chat history, so:
//
//   - a fact planted 2 turns ago is answered from history (proves history is used);
//   - the same fact planted 21 turns ago is gone — no rule can bring it back,
//     because the model never sees it. That is the ceiling on "many conversations
//     ago", and the only fixes are a bigger cap, a summary, or putting the fact in
//     the Rules box itself.
func TestSayHistoryWindowIsTheRealLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real API calls in -short mode")
	}
	cfg, _ := loadE2EConfig(t)

	const fact = "zanzibart" // nonsense, so a reply can only have it from context
	plant := []string{"Bob: my main's name is " + fact + ", long story"}
	ask := []string{"Jane: what was bob's main called again?"}

	// Short gap: 1 turn later, so the fact is comfortably inside the window.
	short := newSayHarness(t, cfg, "")
	short.turn(t, plant)
	short.turn(t, []string{"Jane: weird name but ok"})
	shortReply := short.turn(t, ask)
	t.Logf("2 turns later (%d messages of history): %q", short.historyLen(), shortReply)

	// Long gap: 20 filler turns, which pushes the planted turn out of the 40-message
	// window (2 messages per turn) before the question is asked.
	long := newSayHarness(t, cfg, e2eContinuityRules)
	long.turn(t, plant)
	for i := 0; i < 20; i++ {
		long.turn(t, e2eFiller[i%len(e2eFiller)])
	}
	longReply := long.turn(t, ask)
	t.Logf("21 turns later (%d messages of history): %q", long.historyLen(), longReply)

	if !strings.Contains(strings.ToLower(shortReply), fact) {
		t.Errorf("the fact planted 2 turns ago was not recalled — history is not reaching the model: %q", shortReply)
	}
	if long.historyLen() != 40 {
		t.Errorf("history after 21 turns = %d messages, want the 40-message cap", long.historyLen())
	}
	if strings.Contains(strings.ToLower(longReply), fact) {
		t.Errorf("the fact planted 21 turns ago came back (%q) — the %d-message history cap is not being applied",
			longReply, long.historyLen())
	}
}

// sayHarness runs say batches through a real Engine (real collector, real history),
// just with a temporary AddonDir so no slot files touch the real install.
type sayHarness struct {
	e    *Engine
	next int

	mu   sync.Mutex
	logs []string
}

func newSayHarness(t *testing.T, cfg config.Config, rules string) *sayHarness {
	t.Helper()
	dir := t.TempDir()
	cfg = isolateSayMode(cfg)
	cfg.AddonDir = dir
	cfg.DefaultCwd = dir
	cfg.Slots = 5
	cfg.MaxInstances = 1
	cfg.MaxParallel = 1
	cfg.Capture.Enabled = false
	cfg.Debug = true
	// A bit more room than the single-turn test, so an answer can name the fact it
	// remembered instead of running out of room before it gets there.
	cfg.Modes.Say.MinWords = config.Int(9)
	cfg.Modes.Say.MaxWords = config.Int(18)
	cfg.Modes.Say.Rules = rules
	h := &sayHarness{next: 1000}
	h.e = New(cfg, filepath.Join(dir, "config.json"), h.log)
	h.e.LogDebug = h.log
	return h
}

func (h *sayHarness) log(line string) {
	h.mu.Lock()
	h.logs = append(h.logs, line)
	h.mu.Unlock()
}

func (h *sayHarness) logMark() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.logs)
}

// sayOutcome returns the engine's say result logged after mark, if any: either
// "] [say] [to] game: <line>" or "(nothing to say)" when the model produced
// nothing usable (which also skips the history append, so polling history alone
// would just hang).
func (h *sayHarness) sayOutcome(mark int) (string, bool) {
	const prefix = "] [say] [to] game: "
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, line := range h.logs[mark:] {
		if i := strings.Index(line, prefix); i >= 0 {
			return line[i+len(prefix):], true
		}
	}
	return "", false
}

// turn dispatches one batch of say lines, flushes the collector and waits for the
// engine to append the model's answer to the history, then returns that answer.
func (h *sayHarness) turn(t *testing.T, lines []string) string {
	t.Helper()
	before, mark := h.historyLen(), h.logMark()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	for _, line := range lines {
		h.next++
		h.e.dispatch(ctx, sayJob(h.next, line))
	}
	h.e.flushSay(ctx)

	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		if n := h.historyLen(); n >= before+2 {
			return h.lastAssistant()
		}
		if text, done := h.sayOutcome(mark); done {
			if text == "(nothing to say)" {
				t.Fatalf("the model produced nothing usable for %v", lines)
			}
			// The reply was logged; the history append follows immediately.
			for i := 0; i < 100; i++ {
				if h.historyLen() >= before+2 {
					return h.lastAssistant()
				}
				time.Sleep(10 * time.Millisecond)
			}
			return text
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no reply after 120s for %v; log: %v", lines, h.logTail(10))
	return ""
}

func (h *sayHarness) logTail(n int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.logs) <= n {
		return append([]string(nil), h.logs...)
	}
	return append([]string(nil), h.logs[len(h.logs)-n:]...)
}

func (h *sayHarness) historyLen() int {
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	return len(h.e.history["say:1"])
}

func (h *sayHarness) lastAssistant() string {
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	hist := h.e.history["say:1"]
	if len(hist) == 0 {
		return ""
	}
	return hist[len(hist)-1].Content
}

// loadE2EConfig loads the real bridge config and skips when there is no key.
func loadE2EConfig(t *testing.T) (config.Config, string) {
	t.Helper()
	cfg, path, err := config.Load()
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}
	if strings.TrimSpace(cfg.LLM.APIKey) == "" {
		t.Skipf("no API key in %s — save one in the bridge Settings UI", path)
	}
	return cfg, path
}

// isolateSayMode pins say mode to a predictable setup so only the Rules box differs
// between runs: always answer, no tone dropdowns, a budget with room for a sentence.
func isolateSayMode(cfg config.Config) config.Config {
	cfg.Modes.Say.Enabled = config.Bool(true)
	cfg.Modes.Say.ReplyChance = config.Int(100)
	cfg.Modes.Say.MinWords = config.Int(5)
	cfg.Modes.Say.MaxWords = config.Int(16)
	cfg.Modes.Say.Style = nil
	cfg.Modes.Say.Personality = ""
	cfg.Modes.Say.Education = ""
	cfg.Modes.Say.Characteristics = ""
	cfg.Modes.Say.Slang = ""
	return cfg
}

// recall reports whether the answers to the memory questions (turns 4, 5, 6, 8) name
// the facts planted in turns 1-3. It matches on substrings ("wednesdays" answers
// "wednesday"), since a correct answer inflects the fact.
func recall(replies []string) (wednesday, patchwerk, emberfall, raidTime bool) {
	mentions := func(i int, facts ...string) bool {
		if len(replies) <= i {
			return false
		}
		line := strings.ToLower(replies[i])
		for _, f := range facts {
			if strings.Contains(line, f) {
				return true
			}
		}
		return false
	}
	return mentions(3, "wednesday"),
		mentions(4, "patchwerk"),
		mentions(5, "emberfall"),
		mentions(7, "8", "eight")
}

// greetingsAfterFirst counts casual openers in the replies after turn 1.
func greetingsAfterFirst(replies []string) int {
	greetings := map[string]bool{"hey": true, "hi": true, "hello": true, "yo": true, "howdy": true, "greetings": true}
	n := 0
	for i, line := range replies {
		if i == 0 {
			continue
		}
		fields := strings.Fields(strings.ToLower(line))
		if len(fields) > 0 && greetings[strings.TrimFunc(fields[0], unicode.IsPunct)] {
			n++
		}
	}
	return n
}

// duplicatedLines counts replies that repeat an earlier reply word for word.
func duplicatedLines(replies []string) int {
	seen := map[string]bool{}
	n := 0
	for _, line := range replies {
		key := strings.ToLower(strings.Join(strings.Fields(line), " "))
		if key == "" {
			continue
		}
		if seen[key] {
			n++
		}
		seen[key] = true
	}
	return n
}

// lastWord returns the final word of a line, ignoring trailing punctuation.
func lastWord(s string) string {
	fields := strings.Fields(strings.TrimRightFunc(strings.TrimSpace(s), unicode.IsPunct))
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimFunc(fields[len(fields)-1], unicode.IsPunct))
}

// hasWord reports whether s contains w as a whole word, case-insensitively.
func hasWord(s, w string) bool {
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if f == w {
			return true
		}
	}
	return false
}
