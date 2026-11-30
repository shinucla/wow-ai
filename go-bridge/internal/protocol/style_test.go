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
		if !strings.Contains(got, "Rules for this mode") {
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
	iRules := strings.Index(got, "Rules for this mode")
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
	if got := SystemPrompt("", "", CoachParty, Style{Rules: " \n "}); strings.Contains(got, "Rules for this mode") {
		t.Fatal("whitespace-only rules must add no block")
	}
}

// Master rules apply to every mode; a mode's rules are added to them, and an
// identical line is emitted once (the mode copy is the one that survives).
func TestMasterRulesUnionWithModeRules(t *testing.T) {
	style := Style{
		MasterRules: "never mention gold\n- do not repeat players' words",
		Rules:       "do not repeat players' words\nflag room is banned in ab",
	}
	got := SystemPrompt("", "", CoachWhisper, style)
	if !strings.Contains(got, "Master rules — the player's rules for every chat") {
		t.Fatalf("master rules block missing:\n%s", got)
	}
	if !strings.Contains(got, "- never mention gold") {
		t.Fatalf("master rule missing:\n%s", got)
	}
	// The shared line appears once, in the mode block (which wins).
	if n := strings.Count(got, "do not repeat players' words"); n != 1 {
		t.Fatalf("identical rule must appear once, got %d:\n%s", n, got)
	}
	if !strings.Contains(got, "Rules for this mode") || !strings.Contains(got, "- flag room is banned in ab") {
		t.Fatalf("mode rules missing:\n%s", got)
	}
	if !strings.Contains(got, "where one conflicts with a master rule above, this one wins") {
		t.Fatalf("precedence sentence missing:\n%s", got)
	}
}

func TestMasterRulesAloneAndPrecedenceWording(t *testing.T) {
	// Master rules alone: no misleading "above" precedence sentence.
	only := SystemPrompt("", "", CoachParty, Style{MasterRules: "keep it short"})
	if !strings.Contains(only, "Master rules") || !strings.Contains(only, "- keep it short") {
		t.Fatalf("master-only prompt missing the rules:\n%s", only)
	}
	if strings.Contains(only, "Rules for this mode") || strings.Contains(only, "conflicts with a master rule above") {
		t.Fatalf("master-only prompt must not mention mode rules:\n%s", only)
	}
	// Mode rules alone: no master block and no "above" wording.
	modeOnly := SystemPrompt("", "", CoachSay, Style{Rules: "be brief"})
	if strings.Contains(modeOnly, "Master rules") || strings.Contains(modeOnly, "conflicts with a master rule above") {
		t.Fatalf("mode-only prompt must not mention master rules:\n%s", modeOnly)
	}
	if !strings.Contains(modeOnly, "- be brief") {
		t.Fatalf("mode rule missing:\n%s", modeOnly)
	}
	if (Style{MasterRules: "x"}).IsZero() {
		t.Fatal("master rules must count as a custom style")
	}
}

// Shared beliefs are common ground: the same text reaches whisper, party and say,
// on top of each persona (including say's built-in stance), never replacing it.
func TestSharedBeliefsReachEveryPersona(t *testing.T) {
	const beliefs = "gold has no value on this server\n- totems win fights"
	for _, coach := range []Coach{CoachWhisper, CoachParty, CoachSay} {
		plain := SystemPrompt("", "", coach, Style{})
		if strings.Contains(plain, "Beliefs and facts the player holds") {
			t.Fatalf("%s: an empty beliefs box must add no block", coach)
		}
		got := SystemPrompt("", "", coach, Style{Beliefs: beliefs})
		for _, want := range []string{
			"Beliefs and facts the player holds",
			"common ground for every chat",
			"- gold has no value on this server",
			"- totems win fights",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("%s: shared beliefs missing %q:\n%s", coach, want, got)
			}
		}
		// The persona is untouched, and say keeps its built-in stance.
		if !strings.Contains(got, "ALL LOWERCASE") {
			t.Fatalf("%s: beliefs must not replace the persona", coach)
		}
		if strings.Contains(got, "{{") {
			t.Fatalf("%s: a template marker leaked into the prompt", coach)
		}
	}
	say := SystemPrompt("", "", CoachSay, Style{Beliefs: "gold has no value"})
	if !strings.Contains(say, "What you believe: nobody hands you anything") || !strings.Contains(say, "go earn it") {
		t.Fatal("say's built-in beliefs must survive alongside the shared ones")
	}

	// Beliefs sit after the profile, so profile facts are not displaced.
	with := BudgetedSystemPrompt("", CoachParty, Style{Beliefs: "gold is worthless"}, Profile{About: "31, backend dev"}, 8)
	if strings.Index(with, "About the player you are speaking as") > strings.Index(with, "Beliefs and facts the player holds") {
		t.Fatal("shared beliefs must come after the player profile")
	}

	if !(Style{Beliefs: "   \n\n "}).IsZero() {
		t.Fatal("blank beliefs must not count as a custom style")
	}
	if (Style{Beliefs: "gold is worthless"}).IsZero() {
		t.Fatal("a set beliefs block must make IsZero false")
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
