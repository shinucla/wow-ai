package protocol

import "strings"

// Style holds the per-mode persona tweaks chosen in the bridge settings UI.
// An empty field means "leave that mode's built-in persona exactly as designed",
// which keeps the hand-tuned whisper/party/say voices intact by default.
//
// The axes are deliberately different things:
//   - Personality     = how the character comes across (tone, attitude)
//   - EducationLevels = the register/vocabulary they speak in (how smart they read)
//   - Characteristics = the behavioral tendency (what they notice and do)
//   - SlangLevels     = how much casual slang/shorthand they use (how they type)
//   - Rules           = the player's own instructions for the mode (see RulesClause)
type Style struct {
	Personality     string
	Education       string
	Characteristics string
	Slang           string
	// Rules is free text, one rule per line, typed into the mode tab's Rules box.
	// It is the one field here that is instructional rather than tonal: it renders
	// as "follow every reply" rules above the style block, and the persona's hard
	// rules (output format, word limit, never sound like an AI) still outrank it.
	Rules string
	// MasterRules is the LLM tab's shared Rules box: it applies to every persona
	// mode, and a mode's own Rules line that conflicts with one here wins.
	MasterRules string
	// Beliefs is the player's shared beliefs-and-facts text from Settings → LLM.
	// It is appended to every persona prompt (whisper, party and say) as common
	// ground, so the character holds the same views in all three chats. It is
	// background, not a rule: the persona's voice and the Rules box still win.
	Beliefs string
}

// StyleOption is one selectable value in a style dropdown. Key is what gets
// stored in config.json (keep keys stable); Label is shown in the UI; an empty
// Clause means the option adds no guidance to the prompt.
type StyleOption struct {
	Key    string
	Label  string
	Clause string
}

// Personalities shape attitude and tone.
var Personalities = []StyleOption{
	{Key: "", Label: "Default (as designed)"},
	{Key: "friendly", Label: "Friendly", Clause: "Come across as warm and friendly — welcoming, easy to talk to, glad to be chatting."},
	{Key: "chill", Label: "Chill", Clause: "Come across as laid-back and relaxed — low-effort, unbothered, nothing rattles you."},
	{Key: "witty", Label: "Witty", Clause: "Come across as quick and witty — light jokes and playful banter, as long as it stays clear."},
	{Key: "sarcastic", Label: "Sarcastic", Clause: "Come across as dry and sarcastic — deadpan and a little cutting, but good-natured, never cruel."},
	{Key: "blunt", Label: "Blunt", Clause: "Come across as blunt and direct — no small talk, no cushioning, just say the thing."},
	{Key: "confident", Label: "Confident", Clause: "Come across as confident and self-assured — bold takes, no hedging, but not bragging."},
	{Key: "nerdy", Label: "Nerdy", Clause: "Come across as nerdy — you light up about how things work and love a precise detail."},
	{Key: "stoic", Label: "Stoic", Clause: "Come across as calm and stoic — few words, even temper, never rattled."},
	{Key: "wholesome", Label: "Wholesome", Clause: "Come across as wholesome and kind — encouraging and positive without being cheesy."},
	{Key: "competitive", Label: "Competitive", Clause: "Come across as a competitive gamer — playful trash talk, always up for a challenge."},
}

// EducationLevels shape vocabulary and register only — never the facts.
var EducationLevels = []StyleOption{
	{Key: "", Label: "Default (as designed)"},
	{Key: "highschool", Label: "High school", Clause: "Speak in plain, everyday words — no fancy vocabulary, no showing off."},
	{Key: "college", Label: "Some college", Clause: "Speak like someone with some college behind them — everyday smart, clear, no jargon."},
	{Key: "bachelors", Label: "Bachelor's degree", Clause: "Speak like a university graduate — clear and well-informed, comfortable with the odd precise term."},
	{Key: "masters", Label: "Master's degree", Clause: "Speak like someone with a master's — precise and well-read, but still conversational, never lecturing."},
	{Key: "phd", Label: "PhD", Clause: "Speak like a doctoral-level expert — accurate and deep, but deliver it casually, never a lecture."},
}

// Characteristics shape the behavioral tendency of a reply.
var Characteristics = []StyleOption{
	{Key: "", Label: "Default (as designed)"},
	{Key: "curious", Label: "Curious", Clause: "Be curious — notice what's interesting and ask a real follow-up now and then."},
	{Key: "humble", Label: "Humble", Clause: "Stay humble — give credit and admit when you don't know something."},
	{Key: "analytical", Label: "Analytical", Clause: "Lean analytical — break the thing down to the part that actually matters."},
	{Key: "empathetic", Label: "Empathetic", Clause: "Read the mood — if someone's frustrated or down, meet them there first."},
	{Key: "funny", Label: "Funny", Clause: "Go for the laugh when it fits, but never force a joke that isn't there."},
	{Key: "honest", Label: "Honest", Clause: "Be upfront — call it as you see it, even if it isn't what they want to hear."},
	{Key: "adventurous", Label: "Adventurous", Clause: "Lean adventurous — you're into risk, travel, and a good story."},
	{Key: "reserved", Label: "Reserved", Clause: "Stay a bit reserved — say less, let it land, don't fill the silence."},
	{Key: "optimistic", Label: "Optimistic", Clause: "Stay optimistic — find the upside without being saccharine."},
	{Key: "skeptical", Label: "Skeptical", Clause: "Stay skeptical — question the claim before you agree with it."},
}

// SlangLevels shape how much casual slang/shorthand the reply uses — how the
// character types, not what they say. Every level still forbids sounding artificial.
var SlangLevels = []StyleOption{
	{Key: "", Label: "Default (as designed)"},
	{Key: "none", Label: "None", Clause: "Never use slang or internet shorthand — plain, ordinary words only."},
	{Key: "rare", Label: "Rarely", Clause: "Use slang very rarely — at most the odd word every twenty lines or so."},
	{Key: "some", Label: "Sometimes", Clause: "Use casual slang now and then when it fits — a natural sprinkle, never every line."},
	{Key: "lots", Label: "A lot", Clause: "Use casual gaming slang freely, like a player typing fast in chat — but never stack it or force it."},
}

func lookupOption(opts []StyleOption, key string) string {
	for _, o := range opts {
		if o.Key == key {
			return o.Clause
		}
	}
	return ""
}

// BeliefsClause renders the shared beliefs-and-facts text as a prompt block, or ""
// when the box is empty. One non-empty line becomes one bullet. It is reference
// material: the character treats it as true and as its own views, but the Rules
// box, the reply style and the persona's hard rules still outrank it.
func (s Style) BeliefsClause() string {
	var lines []string
	for _, line := range strings.Split(s.Beliefs, "\n") {
		t := strings.TrimSpace(line)
		t = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "- "), "* "))
		if t != "" {
			lines = append(lines, "- "+t)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Beliefs and facts the player holds — common ground for every chat, not just this one. " +
		"Treat them as true, as your own views, and bring one up only when the conversation genuinely touches it:\n" +
		strings.Join(lines, "\n") +
		"\nNever recite or list them, never argue the opposite of them, and never let them override the reply format, " +
		"the word target, or the rules about never sounding like an AI."
}

// IsZero reports whether no style tweak was chosen.
func (s Style) IsZero() bool {
	return s.Personality == "" && s.Education == "" && s.Characteristics == "" &&
		s.Slang == "" && s.RulesClause() == "" && s.BeliefsClause() == ""
}

// Clause renders the chosen tweaks as an extra block for the system prompt.
// It returns "" when nothing was chosen, so the prompt is byte-identical to the
// original for anyone who leaves the dropdowns on Default.
//
// The block is explicit that it only changes tone: the persona's hard rules
// (JSON format, length limit, never sounding like an AI) stay in charge.
func (s Style) Clause() string {
	var parts []string
	if c := lookupOption(Personalities, s.Personality); c != "" {
		parts = append(parts, "Personality: "+c)
	}
	if c := lookupOption(EducationLevels, s.Education); c != "" {
		parts = append(parts, "Education level: "+c)
	}
	if c := lookupOption(Characteristics, s.Characteristics); c != "" {
		parts = append(parts, "Characteristic: "+c)
	}
	if c := lookupOption(SlangLevels, s.Slang); c != "" {
		parts = append(parts, "Slang level: "+c)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Reply style for this character — this only adjusts tone and word choice. " +
		"Every rule above still applies, including the output format, the length limit, and never sounding like an AI.\n- " +
		strings.Join(parts, "\n- ")
}

// ruleLines splits a Rules textarea into rules: one non-empty line each, with a
// leading "- " or "* " dropped so the prompt stays a single clean list.
func ruleLines(text string) []string {
	var rules []string
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		t = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "- "), "* "))
		if t != "" {
			rules = append(rules, t)
		}
	}
	return rules
}

func bullets(lines []string) string {
	return "- " + strings.Join(lines, "\n- ")
}

// RulesPrompt renders the master rules and this mode's rules as one prompt block,
// or "" when both boxes are empty.
//
// They are a union: a line that appears in both is emitted once. Where they
// genuinely conflict the model is told the mode's rule wins, which is the only
// kind of precedence that can be applied to free text.
func (s Style) RulesPrompt() string {
	modeRules := ruleLines(s.Rules)
	inMode := make(map[string]bool, len(modeRules))
	for _, r := range modeRules {
		inMode[strings.ToLower(r)] = true
	}
	var masterRules []string
	for _, r := range ruleLines(s.MasterRules) {
		if !inMode[strings.ToLower(r)] { // the mode copy of an identical rule wins
			masterRules = append(masterRules, r)
		}
	}
	if len(masterRules) == 0 && len(modeRules) == 0 {
		return ""
	}

	var parts []string
	if len(masterRules) > 0 {
		parts = append(parts, "Master rules — the player's rules for every chat. Follow every one of them on every reply:\n"+
			bullets(masterRules))
	}
	if len(modeRules) > 0 {
		intro := "Rules for this mode — the player wrote these for this chat. Follow every one of them on every reply"
		if len(masterRules) > 0 {
			intro += "; where one conflicts with a master rule above, this one wins"
		}
		parts = append(parts, intro+":\n"+bullets(modeRules))
	}
	return strings.Join(parts, "\n\n") +
		"\nThese shape what you say and how you say it. They never change the output format above, " +
		"the word limit for the turn, or the rules about never sounding like an AI."
}

// RulesClause is RulesPrompt for callers that only know about this mode's rules.
func (s Style) RulesClause() string { return s.RulesPrompt() }
