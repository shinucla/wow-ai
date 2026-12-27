package protocol

import (
	"strings"
	"testing"
)

var personaModes = []Coach{CoachWhisper, CoachParty, CoachSay}

// No selection means every field uses its default option. That default build
// must reproduce the built-in personas that used to live as hardcoded strings.
func TestZeroStyleReproducesDefaultPersonas(t *testing.T) {
	for _, coach := range personaModes {
		plain := SystemPrompt("", "", coach, Style{})
		if strings.TrimSpace(plain) == "" {
			t.Fatalf("%s: default prompt is empty", coach)
		}
		if strings.Contains(plain, "Reply style for this character") {
			t.Fatalf("%s: the old additive style block must be gone", coach)
		}
		if strings.Contains(plain, "{{") || strings.Contains(plain, "<no value>") {
			t.Fatalf("%s: a template marker leaked into the prompt", coach)
		}
		// Explicit empty values and unknown keys also resolve to the defaults.
		explicit := Style{Selections: map[string]string{"personality": "", "not_a_field": "whatever"}}
		if got := SystemPrompt("", "", coach, explicit); got != plain {
			t.Fatalf("%s: empty/unknown selections must behave like a zero Style", coach)
		}
	}
	if !(Style{}).IsZero() {
		t.Fatal("empty style should report IsZero")
	}
	if (Style{Selections: map[string]string{"personality": "witty"}}).IsZero() {
		t.Fatal("a selected option must make IsZero false")
	}
}

// Every default option together must still say everything the old hardcoded
// personas said. These are the key lines users and tests rely on.
func TestDefaultPersonaTextIsPreserved(t *testing.T) {
	want := map[Coach][]string{
		CoachWhisper: {
			"You are replying to a whisper in World of Warcraft. You always reply",
			`{"text":"short reply here"}`,
			"smart, cocky alpha-male — short fuse, dismissive, sharp",
			"plain simple English",
			"Be creative every time",
			"Every real whisper gets an answer",
			"brush them off instead",
			"ALL LOWERCASE",
			"NEVER sound like customer service",
			"NEVER let them figure out you are an AI",
			"Get pissed off and deny it",
		},
		CoachParty: {
			"You are replying in party chat in World of Warcraft",
			"Never bother with raid chat or battleground chat",
			`{"text":"short reply here"}`,
			"composed and steady",
			"warmer and more engaging",
			"calm under pressure, not frantic, not try-hard",
			"No cocky bully energy",
			"informal, plain English, verbal",
			"Sharp critical thinking",
			"keeping /p alive",
			"Be creative every time",
			"Abbreviations/lowercase OK",
			"Keep the thread going",
			"gibberish",
			"ALL LOWERCASE",
			"slang-free plain words",
			"composed but firm denial",
		},
		CoachSay: {
			"You are speaking in /say chat in World of Warcraft",
			`"1: Bob: ...", "2: Jane: ..."`,
			`{"text":"short reply here"}`,
			"university PhD student",
			"quietly very knowledgeable",
			"wear it lightly",
			"friendly and quick, never a professor at a podium",
			"make the player look smart and cool",
			"Use a name only when it earns its place",
			"Never invent or guess a name",
			"When in doubt, say something",
			"Gen-Z slang",
			"1 line in 20",
			"Never sound like an AI",
			"let me know if",
			"ALL LOWERCASE",
			"Be factually accurate",
		},
	}
	for coach, lines := range want {
		plain := SystemPrompt("", "", coach, Style{})
		for _, line := range lines {
			if !strings.Contains(plain, line) {
				t.Fatalf("%s default prompt is missing %q:\n%s", coach, line, plain)
			}
		}
	}
}

// Fields are the dropdowns: each has a default option first (key "") and unique
// non-empty keys for every alternative, and every option maps to prompt text.
func TestPersonaFieldsAreWellFormed(t *testing.T) {
	minFields := map[string]int{"whisper": 9, "party": 10, "say": 12}
	for _, mode := range []string{"whisper", "party", "say"} {
		fields := PersonaFields(mode)
		if len(fields) < minFields[mode] {
			t.Fatalf("%s: got %d fields, want at least %d", mode, len(fields), minFields[mode])
		}
		seenField := map[string]bool{}
		for _, f := range fields {
			if f.Key == "" || f.Label == "" {
				t.Fatalf("%s: every field needs a key and label: %+v", mode, f)
			}
			if seenField[f.Key] {
				t.Fatalf("%s: duplicate field key %q", mode, f.Key)
			}
			seenField[f.Key] = true
			if len(f.Options) < 2 {
				t.Fatalf("%s/%s: a dropdown needs a default and at least one alternative", mode, f.Key)
			}
			if f.Options[0].Key != "" {
				t.Fatalf("%s/%s: first option must be the default (key \"\"), got %q", mode, f.Key, f.Options[0].Key)
			}
			seenOpt := map[string]bool{}
			for _, o := range f.Options {
				if seenOpt[o.Key] {
					t.Fatalf("%s/%s: duplicate option key %q", mode, f.Key, o.Key)
				}
				seenOpt[o.Key] = true
				if o.Label == "" || strings.TrimSpace(o.Clause) == "" {
					t.Fatalf("%s/%s: option %q needs both a label and prompt sentences", mode, f.Key, o.Key)
				}
			}
			// Unknown keys must fall back to the default clause, never an empty hole.
			if got := f.Clause("definitely-not-real"); got != f.Options[0].Clause {
				t.Fatalf("%s/%s: unknown option must resolve to the default clause", mode, f.Key)
			}
		}
		for _, key := range []string{"personality", "education", "characteristics", "slang"} {
			if !seenField[key] {
				t.Fatalf("%s: missing field %q", mode, key)
			}
		}
		// Beliefs come from LLM → Beliefs & facts, and hobbies from Myself →
		// Interests & hobbies / Opinions & hot takes. There must be no per-mode
		// dropdown duplicating either setting.
		for _, removed := range []string{"stance", "interests"} {
			if seenField[removed] {
				t.Fatalf("%s: field %q must not exist; that trait lives in the shared settings", mode, removed)
			}
		}
	}
	if fields := PersonaFields("assist"); len(fields) != 0 {
		t.Fatalf("assist mode must not have persona fields, got %d", len(fields))
	}
}

// Say has no per-mode beliefs or hobbies dropdowns: those live in Settings → LLM
// (Beliefs & facts) and Settings → Myself (Interests & hobbies, Opinions & hot takes).
// The shared boxes still reach the say prompt, and the old default phrases are gone
// unless the player puts them in those boxes.
func TestSayUsesSharedBeliefsAndProfileNotDropdowns(t *testing.T) {
	fields := PersonaFields("say")
	for _, f := range fields {
		if f.Label == "Beliefs & stance" || f.Label == "Loves & hobbies" {
			t.Fatalf("say still has removed dropdown %q", f.Label)
		}
	}
	plain := SystemPrompt("", "", CoachSay, Style{})
	for _, gone := range []string{"What you believe:", "nobody hands you anything", "go earn it", "fishing, hiking and movies"} {
		if strings.Contains(plain, gone) {
			t.Fatalf("say default prompt still contains removed persona text %q", gone)
		}
	}
	with := BudgetedSystemPrompt("", CoachSay, Style{Beliefs: "nobody hands you anything\n- tell beggars to go earn it"},
		Profile{Interests: "fishing, hiking and movies"}, 7)
	for _, want := range []string{"- nobody hands you anything", "- tell beggars to go earn it", "Interests and hobbies: fishing, hiking and movies"} {
		if !strings.Contains(with, want) {
			t.Fatalf("shared settings missing %q from the say prompt:\n%s", want, with)
		}
	}
}

// Selecting an option swaps that field's default sentences for the option's
// sentences, and leaves the other persona traits in place.
func TestOptionSelectionSwapsOnlyThatTrait(t *testing.T) {
	// Say: personality swaps tone, keeps education, stance and guardrails.
	say := SystemPrompt("", "", CoachSay, Style{Selections: map[string]string{"personality": "friendly"}})
	if !strings.Contains(say, "warm and friendly") {
		t.Fatalf("say friendly personality missing:\n%s", say)
	}
	if strings.Contains(say, "sharp, chill and a little sleep-deprived") {
		t.Fatalf("selected personality must replace the default personality:\n%s", say)
	}
	for _, keep := range []string{"university PhD student", "make the player look smart", "Never sound like an AI", "Gen-Z slang"} {
		if !strings.Contains(say, keep) {
			t.Fatalf("changing personality must not remove %q:\n%s", keep, say)
		}
	}

	// Say: changing education replaces the PhD background with the chosen level.
	hs := SystemPrompt("", "", CoachSay, Style{Selections: map[string]string{"education": "highschool"}})
	if !strings.Contains(hs, "plain, everyday words") {
		t.Fatalf("say high-school education missing:\n%s", hs)
	}
	if strings.Contains(hs, "university PhD student") {
		t.Fatalf("selected education must replace the default education:\n%s", hs)
	}
	if !strings.Contains(hs, "make the player look smart") || !strings.Contains(hs, "ALL LOWERCASE") {
		t.Fatalf("education change must keep other traits:\n%s", hs)
	}

	// Whisper: the old personality key still selects, now by replacing the voice.
	whisper := SystemPrompt("", "", CoachWhisper, Style{Selections: map[string]string{"personality": "sarcastic"}})
	if !strings.Contains(whisper, "dry and sarcastic") {
		t.Fatalf("whisper sarcastic personality missing:\n%s", whisper)
	}
	if strings.Contains(whisper, "cocky alpha-male") {
		t.Fatalf("selected whisper personality must replace the default voice:\n%s", whisper)
	}
	if !strings.Contains(whisper, "How to answer") || !strings.Contains(whisper, "ALL LOWERCASE") {
		t.Fatalf("whisper personality change must keep the rules:\n%s", whisper)
	}

	// Party: slang key none replaces the default and leaves the voice intact.
	party := SystemPrompt("", "", CoachParty, Style{Selections: map[string]string{"slang": "none"}})
	if !strings.Contains(party, "Never use slang") {
		t.Fatalf("party slang none missing:\n%s", party)
	}
	if !strings.Contains(party, "composed and steady") || strings.Contains(party, "Abbreviations/lowercase OK") {
		t.Fatalf("slang none must replace only the slang clause:\n%s", party)
	}
}

func TestNewDropdownsChangeTheirOwnSections(t *testing.T) {
	cases := []struct {
		mode    Coach
		sel     map[string]string
		want    []string
		notWant []string
	}{
		{CoachSay, map[string]string{"format": "line"},
			[]string{"Respond with ONLY the line itself as plain text"}, []string{"Respond with ONLY one JSON object"}},
		{CoachSay, map[string]string{"reply_rules": "blunt"},
			[]string{"a few words is almost always enough"}, []string{"A few words is usually best"}},
		{CoachWhisper, map[string]string{"format": "line"},
			[]string{"Respond with ONLY the line itself as plain text"}, []string{"Respond with ONLY one JSON object"}},
		{CoachWhisper, map[string]string{"how_to_answer": "direct"},
			[]string{"Give every real whisper a short, direct answer"}, []string{"brush them off instead"}},
		{CoachWhisper, map[string]string{"role": "friend"},
			[]string{"whisper from someone you know"}, []string{"You are replying to a whisper in World of Warcraft"}},
		{CoachWhisper, map[string]string{"anti_ai": "dry"},
			[]string{"dry, mocking disbelief"}, []string{"Get pissed off and deny it"}},
		{CoachParty, map[string]string{"role": "casual"},
			[]string{"Keep it light, friendly and useful for the group"}, []string{"Never bother with raid chat or battleground chat"}},
		{CoachParty, map[string]string{"freshness": "steady"},
			[]string{"keep a recognizable voice from reply to reply"}, []string{"Be creative every time"}},
		{CoachParty, map[string]string{"slang": "none"},
			[]string{"Never use slang"}, []string{"Abbreviations/lowercase OK"}},
	}
	for _, c := range cases {
		got := SystemPrompt("", "", c.mode, Style{Selections: c.sel})
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Fatalf("%s %v: missing %q:\n%s", c.mode, c.sel, w, got)
			}
		}
		for _, nw := range c.notWant {
			if strings.Contains(got, nw) {
				t.Fatalf("%s %v: default text %q should have been replaced:\n%s", c.mode, c.sel, nw, got)
			}
		}
	}
}

// The Short burst checkbox is a separate runtime flag, not a How to answer
// option. When set on say mode it swaps the whole How to answer clause; other
// modes and the default path keep their normal dropdown choices.
func TestSayShortBurstFlagSwapsHowToAnswer(t *testing.T) {
	burst := SystemPrompt("", "", CoachSay, Style{ShortBurst: true})
	for _, want := range []string{
		"this batch is a short burst",
		"more than 3 nearby lines arrived within 1 second",
		"Reply ONLY to that one line",
		"do not try to cover several points",
	} {
		if !strings.Contains(burst, want) {
			t.Fatalf("burst prompt missing %q:\n%s", want, burst)
		}
	}
	if strings.Contains(burst, "Speak up on almost anything that means something") {
		t.Fatalf("burst must replace the default How to answer clause:\n%s", burst)
	}
	// A selected How to answer option is replaced too while the burst flag is on.
	focused := SystemPrompt("", "", CoachSay, Style{Selections: map[string]string{"how_to_answer": "focused"}, ShortBurst: true})
	if !strings.Contains(focused, "Reply ONLY to that one line") || strings.Contains(focused, "Speak up on questions, factual claims, jokes and game talk") {
		t.Fatalf("burst must replace a selected How to answer option:\n%s", focused)
	}
	// With the flag off, the dropdown choice is untouched.
	normal := SystemPrompt("", "", CoachSay, Style{Selections: map[string]string{"how_to_answer": "focused"}})
	if !strings.Contains(normal, "Speak up on questions, factual claims, jokes and game talk") || strings.Contains(normal, "this batch is a short burst") {
		t.Fatalf("normal batch must keep the selected How to answer option:\n%s", normal)
	}
	// The flag is say-only: whisper and party ignore it.
	for _, coach := range []Coach{CoachWhisper, CoachParty} {
		got := SystemPrompt("", "", coach, Style{ShortBurst: true})
		if strings.Contains(got, "this batch is a short burst") {
			t.Fatalf("%s must ignore ShortBurst:\n%s", coach, got)
		}
	}
	// No dropdown option offers the old pick_best value any more.
	for _, f := range PersonaFields("say") {
		for _, o := range f.Options {
			if o.Key == "pick_best" {
				t.Fatalf("say/%s still offers the removed pick_best option", f.Key)
			}
		}
	}
	if (Style{ShortBurst: true}).IsZero() {
		t.Fatal("ShortBurst should count as a non-zero style")
	}
}

// The generic option catalogs still back the four main dropdowns and must stay
// well formed: default first, unique keys, label and clause on every real option.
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

func TestBudgetedSystemPromptKeepsBudgetWithSelections(t *testing.T) {
	got := BudgetedSystemPrompt("", CoachSay, Style{Selections: map[string]string{"personality": "friendly"}}, Profile{}, 6)
	if !strings.Contains(got, "aim for about 6 words") {
		t.Fatal("word budget must survive a style selection")
	}
	if !strings.Contains(got, "warm and friendly") {
		t.Fatal("friendly personality missing from the say prompt")
	}
	if !strings.Contains(got, "soft target, not a hard cut") {
		t.Fatal("the word target must stay a soft rule")
	}
}

// The player's own rules for a mode reach every persona prompt as instructions,
// after the persona, one per line.
func TestRulesReachPrompt(t *testing.T) {
	const rule = "do not repeat other players' words or meanings"
	for _, coach := range personaModes {
		got := BudgetedSystemPrompt("", coach, Style{Rules: rule + "\n- keep it short", Selections: map[string]string{}}, Profile{}, 9)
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

// Rules are appended after the persona prompt (so they can steer it), and still
// come before profile and beliefs.
func TestRulesFollowPersonaAndOutrankSelections(t *testing.T) {
	got := SystemPrompt("", "", CoachSay, Style{
		Selections: map[string]string{"personality": "witty"},
		Rules:      "never mention gold",
	})
	iPersona := strings.Index(got, "quick and witty")
	iRules := strings.Index(got, "Rules for this mode")
	if iPersona < 0 || iRules < 0 {
		t.Fatalf("both persona selection and rules should be present:\n%s", got)
	}
	if iPersona > iRules {
		t.Fatal("the persona selection must come before the rules block")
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
// on top of each persona, never replacing it.
func TestSharedBeliefsReachEveryPersona(t *testing.T) {
	const beliefs = "gold has no value on this server\n- totems win fights"
	for _, coach := range personaModes {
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
	if !strings.Contains(say, "Beliefs and facts the player holds") {
		t.Fatal("shared beliefs must reach the say prompt")
	}
	if strings.Contains(say, "What you believe:") || strings.Contains(say, "go earn it") {
		t.Fatal("say must not carry a built-in stance; beliefs come from the shared Beliefs & facts box")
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
