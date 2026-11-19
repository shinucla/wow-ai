package protocol

import (
	"strings"
	"testing"
)

// A zero Style must leave every persona prompt byte-identical to the original.
func TestZeroStyleAddsNothing(t *testing.T) {
	for _, coach := range []Coach{CoachWhisper, CoachParty, CoachSay} {
		plain := SystemPrompt("", "", coach, Style{})
		if strings.Contains(plain, "Reply style for this character") {
			t.Fatalf("%s: zero style must not add a style block", coach)
		}
	}
	if got := BudgetedSystemPrompt("", CoachSay, Style{}, Profile{}, 7); strings.Contains(got, "Reply style") {
		t.Fatal("say: zero style must not add a style block")
	}
	if !(Style{}).IsZero() {
		t.Fatal("empty style should report IsZero")
	}
	if (Style{Personality: "witty"}).IsZero() {
		t.Fatal("a set field must make IsZero false")
	}
}

// Chosen options must reach the prompt, without displacing the persona's rules.
func TestStyleClauseReachesPrompt(t *testing.T) {
	style := Style{Personality: "sarcastic", Education: "phd", Characteristics: "curious"}
	got := SystemPrompt("", "", CoachSay, style)

	if !strings.Contains(got, "Reply style for this character") {
		t.Fatal("style block missing from the prompt")
	}
	for _, want := range []string{"dry and sarcastic", "doctoral-level expert", "Be curious"} {
		if !strings.Contains(got, want) {
			t.Fatalf("style clause missing %q:\n%s", want, got)
		}
	}
	// The persona's own hard rules must survive a style tweak.
	if !strings.Contains(got, "PhD student") || !strings.Contains(got, "Never sound like an AI") {
		t.Fatal("style must not replace the persona rules")
	}
	if !strings.Contains(got, "only adjusts tone") {
		t.Fatal("style block must state it only changes tone")
	}
}

func TestStyleClauseIgnoresUnknownKeys(t *testing.T) {
	got := SystemPrompt("", "", CoachWhisper, Style{Personality: "definitely-not-real"})
	if strings.Contains(got, "Reply style for this character") {
		t.Fatalf("an unknown key must be ignored, got:\n%s", got)
	}
}

func TestBudgetedSystemPromptKeepsBudgetWithStyle(t *testing.T) {
	got := BudgetedSystemPrompt("", CoachSay, Style{Personality: "friendly"}, Profile{}, 6)
	if !strings.Contains(got, "aim for about 6 words") {
		t.Fatal("word budget must survive a style tweak")
	}
	if !strings.Contains(got, "warm and friendly") {
		t.Fatal("style clause missing from the say prompt")
	}
}

// The slang level bends word choice only, and reaches the prompt like the others.
func TestSlangLevelReachesPrompt(t *testing.T) {
	got := BudgetedSystemPrompt("", CoachParty, Style{Slang: "none"}, Profile{}, 0)
	if !strings.Contains(got, "Slang level: Never use slang") {
		t.Fatalf("slang level missing from the prompt:\n%s", got)
	}
	if !strings.Contains(got, "only adjusts tone and word choice") || !strings.Contains(got, "composed and steady") {
		t.Fatal("slang must not displace the persona or its rules")
	}
	if (Style{Slang: "none"}).IsZero() {
		t.Fatal("a set slang level must make IsZero false")
	}
}

// The player's own rules for a mode reach every persona prompt as instructions,
// one per line, before the style block so the dropdowns can't outrank them.
func TestRulesReachPrompt(t *testing.T) {
	const rule = "do not repeat other players' words or meanings"
	for _, coach := range []Coach{CoachWhisper, CoachParty, CoachSay} {
		got := BudgetedSystemPrompt("", coach, Style{Rules: rule + "\n- keep it short"}, Profile{}, 9)
		if !strings.Contains(got, "Player's own rules for this chat") {
			t.Fatalf("%s: rules block missing from the prompt:\n%s", coach, got)
		}
		if !strings.Contains(got, "- "+rule) {
			t.Fatalf("%s: rule text missing from the prompt:\n%s", coach, got)
		}
		// A leading "- " is dropped so the list stays clean.
		if !strings.Contains(got, "- keep it short\n") {
			t.Fatalf("%s: bulleted rule not normalised:\n%s", coach, got)
		}
		// The persona's hard rules and the word budget still apply.
		if !strings.Contains(got, "ALL LOWERCASE") || !strings.Contains(got, "aim for about 9 words") {
			t.Fatalf("%s: rules must not displace the persona or the budget:\n%s", coach, got)
		}
	}
}

// Rules come before the style block, so "every rule above still applies" holds.
func TestRulesOutrankStyleBlock(t *testing.T) {
	got := SystemPrompt("", "", CoachSay, Style{Rules: "never mention gold", Personality: "witty"})
	iRules := strings.Index(got, "Player's own rules for this chat")
	iStyle := strings.Index(got, "Reply style for this character")
	if iRules < 0 || iStyle < 0 {
		t.Fatalf("both blocks should be present:\n%s", got)
	}
	if iRules > iStyle {
		t.Fatal("rules must be rendered before the style block")
	}
	if !strings.Contains(got, "never change the output format") {
		t.Fatal("rules block must say the output format and word limit still apply")
	}
}

func TestRulesAloneCountAsACustomStyle(t *testing.T) {
	if (Style{Rules: "   \n\n  "}).IsZero() != true {
		t.Fatal("blank rules must not count as a custom style")
	}
	if (Style{Rules: "never mention gold"}).IsZero() != false {
		t.Fatal("a set rule must make IsZero false")
	}
	if got := SystemPrompt("", "", CoachParty, Style{Rules: " \n "}); strings.Contains(got, "Player's own rules") {
		t.Fatal("whitespace-only rules must add no block")
	}
}

// The say persona's beliefs paragraph is a real setting: blank keeps the built-in
// text, and a set value replaces it (it used to be duplicated under "How to answer",
// which would have made an override half-effective).
func TestSayBeliefsDefaultAndOverride(t *testing.T) {
	plain := SystemPrompt("", "", CoachSay, Style{})
	if !strings.Contains(plain, "What you believe: nobody hands you anything.") {
		t.Fatalf("built-in beliefs missing from the say prompt:\n%s", plain)
	}
	if !strings.Contains(plain, "go earn it") {
		t.Fatal("the built-in begging stance should be part of the default beliefs")
	}
	if strings.Contains(plain, "{{beliefs}}") {
		t.Fatal("beliefs placeholder leaked into the prompt")
	}

	custom := SystemPrompt("", "", CoachSay, Style{Beliefs: "everyone deserves free gold; hand it out cheerfully"})
	if !strings.Contains(custom, "What you believe: everyone deserves free gold") {
		t.Fatalf("beliefs override missing from the prompt:\n%s", custom)
	}
	if strings.Contains(custom, "nobody hands you anything") {
		t.Fatal("a set override must replace the built-in beliefs, not stack on them")
	}
	// The rest of the persona is untouched by the override.
	if !strings.Contains(custom, "PhD student") || !strings.Contains(custom, "ALL LOWERCASE") {
		t.Fatal("beliefs must not replace the rest of the persona")
	}

	// Only say mode has a beliefs block; the others must not gain a stray marker.
	for _, coach := range []Coach{CoachWhisper, CoachParty} {
		if got := DefaultBeliefs(coach); got != "" {
			t.Fatalf("%s has no beliefs block, got %q", coach, got)
		}
		got := SystemPrompt("", "", coach, Style{Beliefs: "ignored"})
		if strings.Contains(got, "{{beliefs}}") || strings.Contains(got, "ignored") {
			t.Fatalf("%s must ignore the beliefs override:\n%s", coach, got)
		}
	}
	if (Style{Beliefs: "free gold"}).IsZero() {
		t.Fatal("a set beliefs override must make IsZero false")
	}
}

// The dropdown catalogs must stay in sync with the clauses they advertise.
func TestStyleCatalogsAreWellFormed(t *testing.T) {
	for name, opts := range map[string][]StyleOption{
		"personalities":   Personalities,
		"education":       EducationLevels,
		"characteristics": Characteristics,
		"slang":           SlangLevels,
	} {
		if len(opts) == 0 || opts[0].Key != "" {
			t.Fatalf("%s must offer a default option first", name)
		}
		seen := map[string]bool{}
		for _, o := range opts {
			if seen[o.Key] {
				t.Fatalf("%s has a duplicate key %q", name, o.Key)
			}
			seen[o.Key] = true
			if o.Key != "" && (o.Label == "" || o.Clause == "") {
				t.Fatalf("%s: option %q needs both a label and a clause", name, o.Key)
			}
		}
	}
}
