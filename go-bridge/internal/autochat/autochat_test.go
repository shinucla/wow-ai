package autochat_test

import (
	"context"
	"strings"
	"testing"

	"github.com/chelinho139/wow-ai/go-bridge/internal/autochat"
	"github.com/chelinho139/wow-ai/go-bridge/internal/llm"
	"github.com/chelinho139/wow-ai/go-bridge/internal/protocol"
)

type stubChat struct {
	raw  string
	sys  string
	user string
}

func (s *stubChat) Chat(_ context.Context, system, user string, _ []llm.Message) (string, error) {
	s.sys, s.user = system, user
	return s.raw, nil
}

// stubToolChat records whether the tool path was used instead of plain Chat.
type stubToolChat struct {
	raw       string
	sys       string
	usedTools bool
	tools     int
	rounds    int
}

func (s *stubToolChat) Chat(_ context.Context, system, user string, _ []llm.Message) (string, error) {
	s.sys = system
	return s.raw, nil
}

func (s *stubToolChat) ChatTools(_ context.Context, system, _ string, _ []llm.Message, tools []llm.Tool, rounds int, _ bool) (string, error) {
	s.sys = system
	s.usedTools = true
	s.tools = len(tools)
	s.rounds = rounds
	return s.raw, nil
}

// The persona path must use tool calling when the bridge enables it, and the hint
// that goes with the tools must reach the system prompt.
func TestDecideToolsUsesChatTools(t *testing.T) {
	s := &stubToolChat{raw: `{"text":"nvda is up"}`}
	tool := llm.Tool{Name: "web_search", Run: func(context.Context, string) (string, error) { return "ok", nil }}
	r, err := autochat.DecideTools(context.Background(), s, protocol.CoachSay, "1: Bob: nvda?",
		"", nil, 10, protocol.Style{}, protocol.Profile{}, []llm.Tool{tool}, "\n\nUse the web.", 4, false)
	if err != nil {
		t.Fatal(err)
	}
	if !s.usedTools || s.tools != 1 || s.rounds != 4 {
		t.Fatalf("tool path not used: %+v", s)
	}
	if !strings.Contains(s.sys, "Use the web.") {
		t.Fatalf("tool hint missing from the system prompt:\n%s", s.sys)
	}
	if r.Text != "nvda is up" {
		t.Fatalf("%+v", r)
	}
}

// Without tools the plain Chat path is used, so the no-tool prompt is unchanged.
func TestDecideWithoutToolsUsesChat(t *testing.T) {
	s := &stubToolChat{raw: `{"text":"hi"}`}
	if _, err := autochat.DecideTools(context.Background(), s, protocol.CoachParty, "Bob: hi",
		"", nil, 0, protocol.Style{}, protocol.Profile{}, nil, "\n\nignored", 4, false); err != nil {
		t.Fatal(err)
	}
	if s.usedTools {
		t.Fatal("no tools configured must not use the tool path")
	}
	if strings.Contains(s.sys, "ignored") {
		t.Fatalf("the hint must only be added when tools are enabled:\n%s", s.sys)
	}
}

func TestDecideWhisper(t *testing.T) {
	s := &stubChat{raw: `{"text":"yo"}`}
	r, err := autochat.Decide(context.Background(), s, protocol.CoachWhisper, "hi", "", nil, 0, protocol.Style{}, protocol.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "yo" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(s.sys, "cocky alpha-male") {
		t.Fatal(s.sys)
	}
}

func TestDecideParty(t *testing.T) {
	s := &stubChat{raw: `{"text":"ready"}`}
	r, err := autochat.Decide(context.Background(), s, protocol.CoachParty, "Bob: ready?", "", nil, 0, protocol.Style{}, protocol.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "ready" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(s.sys, "composed and steady") || strings.Contains(s.sys, "cocky alpha-male") {
		t.Fatal(s.sys)
	}
}

// The model always speaks, so a plain line with no JSON is the reply.
func TestDecidePartyAcceptsAPlainLine(t *testing.T) {
	s := &stubChat{raw: "yeah I'm in"}
	r, err := autochat.Decide(context.Background(), s, protocol.CoachParty, "Bob: ready?", "", nil, 0, protocol.Style{}, protocol.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "yeah i'm in" {
		t.Fatalf("a plain line must be the party reply, lowercased: %+v", r)
	}
	if strings.Contains(s.sys, `"action"`) {
		t.Fatal("the party prompt must not offer the model an action")
	}
}

func TestDecideSayWordTargetIsSoft(t *testing.T) {
	// The word target is a prompt rule, not a client-side cut: a reply that runs
	// over the target must come back whole, or spoken lines end mid-sentence.
	const long = "I wish someone handed me six hundred gold too honestly no cap"
	s := &stubChat{raw: long}
	r, err := autochat.Decide(context.Background(), s, protocol.CoachSay, "1: give me 600g pls", "", nil, 5, protocol.Style{}, protocol.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != strings.ToLower(long) {
		t.Fatalf("an over-target reply must not be clipped: %q", r.Text)
	}
	if got := len(strings.Fields(r.Text)); got <= 5 {
		t.Fatalf("test line should exceed the target, got %d words", got)
	}
	if !strings.Contains(s.sys, "aim for about 5 words") {
		t.Fatal("say system prompt must carry the word target:\n", s.sys)
	}
	if !strings.Contains(s.sys, "soft target, not a hard cut") {
		t.Fatal("the word target must be stated as a soft rule:\n", s.sys)
	}
	if !strings.Contains(s.sys, "PhD student") {
		t.Fatal("say system prompt must use the PhD-student persona")
	}
}

// A coach that is not a persona mode must be rejected outright.
func TestDecideRejectsNonPersonaCoach(t *testing.T) {
	s := &stubChat{raw: "hi"}
	if _, err := autochat.Decide(context.Background(), s, protocol.CoachNone, "hi", "", nil, 0, protocol.Style{}, protocol.Profile{}); err == nil {
		t.Fatal("assist mode must not use the persona path")
	}
}

// The "Myself" profile reaches the persona system prompt as reference background.
func TestDecideIncludesProfile(t *testing.T) {
	s := &stubChat{raw: "yeah"}
	prof := protocol.Profile{Opinions: "hates overpriced auction house flippers"}
	if _, err := autochat.Decide(context.Background(), s, protocol.CoachParty, "Bob: hi", "", nil, 0, protocol.Style{}, prof); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.sys, "hates overpriced auction house flippers") || !strings.Contains(s.sys, "rules above always win") {
		t.Fatalf("profile must reach the persona system prompt:\n%s", s.sys)
	}
}
