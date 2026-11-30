package protocol

import "testing"

func TestEnforceSkip(t *testing.T) {
	e := Enforce{SkipLines: []string{"casting rejuvenation", "  ", "on you"}}
	if phrase, ok := e.Skip("Bob casts Casting Rejuvenation on you, but you're not in line of sight!"); !ok || phrase != "casting rejuvenation" {
		t.Fatalf("skip should match case-insensitively, got %q %v", phrase, ok)
	}
	if _, ok := e.Skip("anyone want a dungeon?"); ok {
		t.Fatal("unrelated line must not be skipped")
	}
	if !e.Enabled() {
		t.Fatal("configured skip lines should count as enabled")
	}
}

func TestEnforceBannedPhrases(t *testing.T) {
	e := Enforce{Banned: []string{"flag room", "gold"}}
	if reason := e.Check("the flag Room is a mess", "where's the flag room?"); reason == "" {
		t.Fatal("banned phrase must be detected case-insensitively")
	}
	if reason := e.Check("go fish instead", "can i have gold?"); reason != "" {
		t.Fatalf("clean reply flagged: %q", reason)
	}
}

func TestEnforceNoRepeat(t *testing.T) {
	e := Enforce{NoRepeat: true, RepeatMaxPct: 40}
	// 3 content words, all reused -> violation.
	if reason := e.Check("the flag room is the whole fight", "is the flag room the whole fight?"); reason == "" {
		t.Fatal("a reply made of the player's words must be rejected")
	}
	// 3 content words, none reused -> fine.
	if reason := e.Check("you can lead, i'll top the charts", "who should lead this pull?"); reason != "" {
		t.Fatalf("original reply flagged: %q", reason)
	}
	// Glue words never count as reuse.
	e = Enforce{NoRepeat: true, RepeatMaxPct: 0}
	if reason := e.Check("i think that this is for you", "what is this for?"); reason != "" {
		t.Fatalf("function words must be ignored: %q", reason)
	}
}

func TestEnforceDisabledAndAction(t *testing.T) {
	var e Enforce
	if e.Enabled() {
		t.Fatal("zero Enforce must be disabled")
	}
	if reason := e.Check("anything", "anything"); reason != "" {
		t.Fatalf("disabled checks must pass everything, got %q", reason)
	}
	for in, want := range map[string]string{
		"":          ViolationRetry,
		"retry":     ViolationRetry,
		"DROP":      ViolationDrop,
		"Speak":     ViolationSpeak,
		"nonsense":  ViolationRetry,
		" drop \n":  ViolationDrop,
		"something": ViolationRetry,
	} {
		if got := (Enforce{OnViolation: in}).Action(); got != want {
			t.Fatalf("Action(%q) = %q, want %q", in, got, want)
		}
	}
}
