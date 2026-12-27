package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Config is the Go bridge settings (JSON next to the binary or in AppData).
type Config struct {
	AddonDir           string        `json:"addonDir"`
	SavedVariablesFile string        `json:"savedVariablesFile"`
	InboxFile          string        `json:"inboxFile"`
	DefaultCwd         string        `json:"defaultCwd"`
	TocInterface       string        `json:"tocInterface"`
	Slots              int           `json:"slots"`
	ActMax             int           `json:"actMax"`
	PresenceMax        int           `json:"presenceMax"`
	PresenceIntervalMs int           `json:"presenceIntervalMs"`
	MaxParallel        int           `json:"maxParallel"`
	ProgressWriteMs    int           `json:"progressWriteMs"`
	MaxInstances       int           `json:"maxInstances"`
	PrimerFile         string        `json:"primerFile"`
	Debug              bool          `json:"debug"` // when true, Status log shows capture/startup/diagnostics
	Capture            CaptureConfig `json:"capture"`
	LLM                LLMConfig     `json:"llm"`
	Modes              ModesConfig   `json:"modes"`
	Profile            ProfileConfig `json:"profile"`
	Enforce            EnforceConfig `json:"enforce"`
	// Beliefs is shared common ground for every persona mode (whisper, party, say):
	// the player's own beliefs and facts, one per line. It used to be a say-only
	// override; Load migrates the old value here.
	Beliefs string `json:"beliefs"`
	// Rules is the master Rules box (Settings → LLM): it applies to every persona
	// mode. Each mode's own Rules are added to it; where they conflict, the mode's
	// rule wins (see protocol.Style.RulesPrompt).
	Rules string `json:"rules"`
}

// ProfileConfig is the player's own reference material for the persona modes — the
// "Myself" tab. It is free text per category, injected into the whisper/party/say
// prompts so the personas sound like the same real person and can answer things like
// "what do you think of that guild?" from the player's actual views. The per-mode
// reply style stays dominant; this is background used only when it fits. Tone and
// slang are deliberately NOT here — those live in each mode's Reply style.
type ProfileConfig struct {
	About     string `json:"about"`     // who I am: age, work/study, region, how long I've played, main
	Interests string `json:"interests"` // interests & hobbies, in game and out
	Opinions  string `json:"opinions"`  // opinions & hot takes, in game and general
}

// ModesConfig holds the per-mode bridge switches and tuning for the persona
// modes (auto-whisper, auto-party, and surrounding-/say).
type ModesConfig struct {
	Whisper ModeConfig    `json:"whisper"`
	Party   ModeConfig    `json:"party"`
	Say     SayModeConfig `json:"say"`
}

// ModeConfig is a bridge-side master switch for one persona mode. The in-game
// addon checkbox still decides whether a job is sent at all; this lets the
// bridge ignore jobs for a mode without re-installing the addon.
//
// ReplyChance is the percent of incoming lines the mode answers (0..100); the
// rest are skipped on the bridge side without asking the model. Nil means 100.
// MinWords/MaxWords bound the reply length; a random budget in that range is
// sent to the model each turn as a soft target (never a client-side clip).
//
// Style maps a persona style-field key (personality, education, slang, role,
// ...) to the chosen option key from protocol.PersonaFields(mode). A missing or
// empty entry uses that field's default option, which reproduces the built-in
// persona. The per-mode Rules box is the player's own free-text rules, one per
// line — e.g. "do not repeat other players' words or meanings". It reaches the
// model as instructions, so it shapes every reply; empty means no extra rules.
//
// Personality/Education/Characteristics/Slang are deprecated: old config.json
// files had them as additive tweaks. Load migrates them into Style and clears
// them so new saves write only the Style map.
//
// The legacy per-mode enforcement fields below are only read by the migration in
// Load (old config.json files had them per mode). New saves write the single
// Config.Enforce block instead, and the fields are cleared so they disappear.
type ModeConfig struct {
	Enabled     *bool             `json:"enabled"`
	ReplyChance *int              `json:"replyChance"`
	MinWords    *int              `json:"minWords"`
	MaxWords    *int              `json:"maxWords"`
	Style       map[string]string `json:"style,omitempty"`
	Rules       string            `json:"rules"`
	// Deprecated style keys: migrated into Style by Load.
	Personality     string `json:"personality,omitempty"`
	Education       string `json:"education,omitempty"`
	Characteristics string `json:"characteristics,omitempty"`
	Slang           string `json:"slang,omitempty"`
	EnforceNoRepeat *bool  `json:"enforceNoRepeat,omitempty"` // deprecated: migrated to enforce
	RepeatMaxPct    *int   `json:"repeatMaxPct,omitempty"`    // deprecated
	Banned          string `json:"banned,omitempty"`          // deprecated
	SkipLines       string `json:"skipLines,omitempty"`       // deprecated
	OnViolation     string `json:"onViolation,omitempty"`     // deprecated
}

// SayModeConfig tunes the surrounding-/say collector.
type SayModeConfig struct {
	Enabled        *bool `json:"enabled"`        // answer collected /say at all
	ReplyChance    *int  `json:"replyChance"`    // percent of batches that get answered (0..100)
	CollectSeconds *int  `json:"collectSeconds"` // how long to gather lines before deciding
	MinWords       *int  `json:"minWords"`       // shortest say reply
	MaxWords       *int  `json:"maxWords"`       // longest say reply
	// ShortBurst is the say mode "Short burst" checkbox under Reply style. When
	// on, a batch with more than 3 say lines within 1 second replaces the How to
	// answer clause with the pick-one-best-line instructions. Off by default.
	ShortBurst bool              `json:"shortBurst,omitempty"`
	Style      map[string]string `json:"style,omitempty"`
	Rules      string            `json:"rules"` // player's own per-line rules for /say mode
	// Deprecated style keys: migrated into Style by Load.
	Personality     string `json:"personality,omitempty"`
	Education       string `json:"education,omitempty"`
	Characteristics string `json:"characteristics,omitempty"`
	Slang           string `json:"slang,omitempty"`
	Beliefs         string `json:"beliefs,omitempty"` // deprecated: migrated to the top-level beliefs
	// Deprecated per-mode enforcement fields: migrated to Config.Enforce by Load.
	EnforceNoRepeat *bool  `json:"enforceNoRepeat,omitempty"`
	RepeatMaxPct    *int   `json:"repeatMaxPct,omitempty"`
	Banned          string `json:"banned,omitempty"`
	SkipLines       string `json:"skipLines,omitempty"`
	OnViolation     string `json:"onViolation,omitempty"`
}

// EnforceConfig is the enforcement layer: rules the bridge checks itself after the
// model answers, shared by every auto-reply mode (whisper, party, say). It was per
// mode before; load consolidates old settings into this one block.
type EnforceConfig struct {
	NoRepeat     bool   `json:"noRepeat"`     // reject replies that recycle the player's words
	RepeatMaxPct *int   `json:"repeatMaxPct"` // 0..100: tolerated share of reused words
	Banned       string `json:"banned"`       // one phrase per line; replies must not contain them
	SkipLines    string `json:"skipLines"`    // one phrase per line; matching lines get no reply
	OnViolation  string `json:"onViolation"`  // retry (default) | drop | speak
}

// Bool and Int return pointers for the nullable mode fields, whose nil value
// means "not configured, use the default".
func Bool(v bool) *bool { return &v }
func Int(v int) *int    { return &v }

type CaptureConfig struct {
	Enabled     bool   `json:"enabled"`
	ProcessName string `json:"processName"`
	CellPx      int    `json:"cellPx"`
	CellsPerRow int    `json:"cellsPerRow"`
	MaxRows     int    `json:"maxRows"`
	IntervalMs  int    `json:"intervalMs"`
	WindowTitle string `json:"windowTitle"`
}

type LLMConfig struct {
	Provider    string  `json:"provider"` // openai | deepseek | anthropic | openai-compatible
	BaseURL     string  `json:"baseURL"`
	APIKey      string  `json:"apiKey"`
	Model       string  `json:"model"`
	AgentName   string  `json:"agentName"` // shown in-game (default: api)
	MaxTokens   int     `json:"maxTokens"`
	Temperature float64 `json:"temperature"`
	// WebSearch lets the model call the bridge's web_search tool before answering,
	// so questions about current facts (prices, news, scores) are looked up instead
	// of guessed. Off by default: tool calls cost extra API calls and latency.
	WebSearch bool `json:"webSearch"`
}

func Default() Config {
	return Config{
		TocInterface:       "30300",
		Slots:              200,
		ActMax:             60,
		PresenceMax:        2000,
		PresenceIntervalMs: 30000,
		MaxParallel:        3,
		ProgressWriteMs:    3000,
		MaxInstances:       4,
		Capture: CaptureConfig{
			Enabled:     true,
			ProcessName: "Wow",
			CellPx:      4,
			CellsPerRow: 200,
			MaxRows:     48,
			IntervalMs:  250,
		},
		LLM: LLMConfig{
			Provider:    "openai",
			BaseURL:     "https://api.openai.com/v1",
			Model:       "gpt-4o-mini",
			AgentName:   "api",
			MaxTokens:   2048,
			Temperature: 0.7,
		},
		Modes: ModesConfig{
			Whisper: ModeConfig{Enabled: Bool(true), ReplyChance: Int(100), MinWords: Int(4), MaxWords: Int(13)},
			Party:   ModeConfig{Enabled: Bool(true), ReplyChance: Int(100), MinWords: Int(4), MaxWords: Int(13)},
			Say: SayModeConfig{
				Enabled:        Bool(true),
				ReplyChance:    Int(100),
				CollectSeconds: Int(10),
				MinWords:       Int(4),
				MaxWords:       Int(13),
			},
		},
	}
}

func Path() (string, error) {
	if p := os.Getenv("WOW_AI_GO_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "wow-ai-bridge", "config.json"), nil
}

func Load() (Config, string, error) {
	cfg := Default()
	path, err := Path()
	if err != nil {
		return cfg, "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, path, nil
	}
	if err != nil {
		return cfg, path, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, path, err
	}
	cfg.ApplyDefaults()
	// Old configs carried enforcement settings per mode and style tweaks as four
	// separate keys; fold them into the shared blocks and rewrite the file once so
	// the deprecated keys disappear.
	changed := cfg.migrateLegacy()
	if cfg.migrateLegacyStyles() {
		changed = true
	}
	if changed {
		_ = cfg.Save(path)
	}
	return cfg, path, nil
}

// ApplyDefaults fills zero fields with sensible defaults.
func (c *Config) ApplyDefaults() {
	d := Default()
	if c.Slots == 0 {
		c.Slots = d.Slots
	}
	if c.ActMax == 0 {
		c.ActMax = d.ActMax
	}
	if c.PresenceMax == 0 {
		c.PresenceMax = d.PresenceMax
	}
	if c.PresenceIntervalMs == 0 {
		c.PresenceIntervalMs = d.PresenceIntervalMs
	}
	if c.MaxParallel == 0 {
		c.MaxParallel = d.MaxParallel
	}
	if c.ProgressWriteMs == 0 {
		c.ProgressWriteMs = d.ProgressWriteMs
	}
	if c.MaxInstances == 0 {
		c.MaxInstances = d.MaxInstances
	}
	if c.TocInterface == "" {
		c.TocInterface = d.TocInterface
	}
	if c.Capture.ProcessName == "" {
		c.Capture.ProcessName = d.Capture.ProcessName
	}
	if c.Capture.CellPx == 0 {
		c.Capture.CellPx = d.Capture.CellPx
	}
	if c.Capture.CellsPerRow == 0 {
		c.Capture.CellsPerRow = d.Capture.CellsPerRow
	}
	if c.Capture.MaxRows == 0 {
		c.Capture.MaxRows = d.Capture.MaxRows
	}
	if c.Capture.IntervalMs == 0 {
		c.Capture.IntervalMs = d.Capture.IntervalMs
	}
	if c.LLM.Provider == "" {
		c.LLM.Provider = d.LLM.Provider
	}
	if c.LLM.BaseURL == "" {
		c.LLM.BaseURL = d.LLM.BaseURL
	}
	if c.LLM.Model == "" {
		c.LLM.Model = d.LLM.Model
	}
	if c.LLM.AgentName == "" {
		c.LLM.AgentName = d.LLM.AgentName
	}
	if c.LLM.MaxTokens == 0 {
		c.LLM.MaxTokens = d.LLM.MaxTokens
	}
	if c.AddonDir != "" {
		c.InboxFile = filepath.Join(c.AddonDir, "WoWAI", "Inbox.lua")
	}
	if c.Modes.Whisper.Enabled == nil {
		c.Modes.Whisper.Enabled = d.Modes.Whisper.Enabled
	}
	if c.Modes.Whisper.ReplyChance == nil {
		c.Modes.Whisper.ReplyChance = d.Modes.Whisper.ReplyChance
	}
	if c.Modes.Whisper.MinWords == nil {
		c.Modes.Whisper.MinWords = d.Modes.Whisper.MinWords
	}
	if c.Modes.Whisper.MaxWords == nil {
		c.Modes.Whisper.MaxWords = d.Modes.Whisper.MaxWords
	}
	if c.Modes.Party.Enabled == nil {
		c.Modes.Party.Enabled = d.Modes.Party.Enabled
	}
	if c.Modes.Party.ReplyChance == nil {
		c.Modes.Party.ReplyChance = d.Modes.Party.ReplyChance
	}
	if c.Modes.Party.MinWords == nil {
		c.Modes.Party.MinWords = d.Modes.Party.MinWords
	}
	if c.Modes.Party.MaxWords == nil {
		c.Modes.Party.MaxWords = d.Modes.Party.MaxWords
	}
	if c.Modes.Say.Enabled == nil {
		c.Modes.Say.Enabled = d.Modes.Say.Enabled
	}
	if c.Modes.Say.ReplyChance == nil {
		c.Modes.Say.ReplyChance = d.Modes.Say.ReplyChance
	}
	if c.Modes.Say.CollectSeconds == nil {
		c.Modes.Say.CollectSeconds = d.Modes.Say.CollectSeconds
	}
	if c.Modes.Say.MinWords == nil {
		c.Modes.Say.MinWords = d.Modes.Say.MinWords
	}
	if c.Modes.Say.MaxWords == nil {
		c.Modes.Say.MaxWords = d.Modes.Say.MaxWords
	}
}

// ModeEnabled reports whether a persona mode is switched on. Accepted names are
// "whisper", "party", and "say". Unknown names default to enabled.
func (c Config) ModeEnabled(mode string) bool {
	switch mode {
	case "whisper":
		return boolVal(c.Modes.Whisper.Enabled, true)
	case "party":
		return boolVal(c.Modes.Party.Enabled, true)
	case "say":
		return boolVal(c.Modes.Say.Enabled, true)
	}
	return true
}

// ModeStyleSelections returns the chosen style-field options for a persona mode
// ("whisper", "party", "say"). A missing or empty entry means that field's
// default option. The deprecated four style keys are merged in as a fallback so
// a config built in memory (or not yet migrated) still selects them.
func (c Config) ModeStyleSelections(mode string) map[string]string {
	out := map[string]string{}
	add := func(style map[string]string, legacy map[string]string) {
		for k, v := range style {
			if v != "" {
				out[k] = v
			}
		}
		for k, v := range legacy {
			if v != "" && out[k] == "" {
				out[k] = v
			}
		}
	}
	switch mode {
	case "whisper":
		m := c.Modes.Whisper
		add(m.Style, map[string]string{
			"personality": m.Personality, "education": m.Education,
			"characteristics": m.Characteristics, "slang": m.Slang,
		})
	case "party":
		m := c.Modes.Party
		add(m.Style, map[string]string{
			"personality": m.Personality, "education": m.Education,
			"characteristics": m.Characteristics, "slang": m.Slang,
		})
	case "say":
		m := c.Modes.Say
		add(m.Style, map[string]string{
			"personality": m.Personality, "education": m.Education,
			"characteristics": m.Characteristics, "slang": m.Slang,
		})
	}
	return out
}

// migrateLegacyStyles moves the old four style fields into the Style map and
// clears them, so a migrated config uses one uniform shape. Existing Style map
// entries win; the deprecated keys are dropped either way.
func (c *Config) migrateLegacyStyles() bool {
	changed := false
	move := func(style *map[string]string, legacy map[string]*string) {
		for key, p := range legacy {
			if *p == "" {
				continue
			}
			if *style == nil {
				*style = map[string]string{}
			}
			if (*style)[key] == "" {
				(*style)[key] = *p
			}
			*p = ""
			changed = true
		}
	}
	move(&c.Modes.Whisper.Style, map[string]*string{
		"personality": &c.Modes.Whisper.Personality, "education": &c.Modes.Whisper.Education,
		"characteristics": &c.Modes.Whisper.Characteristics, "slang": &c.Modes.Whisper.Slang,
	})
	move(&c.Modes.Party.Style, map[string]*string{
		"personality": &c.Modes.Party.Personality, "education": &c.Modes.Party.Education,
		"characteristics": &c.Modes.Party.Characteristics, "slang": &c.Modes.Party.Slang,
	})
	move(&c.Modes.Say.Style, map[string]*string{
		"personality": &c.Modes.Say.Personality, "education": &c.Modes.Say.Education,
		"characteristics": &c.Modes.Say.Characteristics, "slang": &c.Modes.Say.Slang,
	})
	// The short-lived pick_best dropdown option became the Short burst checkbox.
	if c.Modes.Say.Style["how_to_answer"] == "pick_best" {
		c.Modes.Say.ShortBurst = true
		delete(c.Modes.Say.Style, "how_to_answer")
		changed = true
	}
	return changed
}

// ModeRules returns the player's own free-text rules for a persona mode
// ("whisper", "party", "say"), one rule per line, or "" for no rules.
func (c Config) ModeRules(mode string) string {
	switch mode {
	case "whisper":
		return c.Modes.Whisper.Rules
	case "party":
		return c.Modes.Party.Rules
	case "say":
		return c.Modes.Say.Rules
	}
	return ""
}

// Enforcement returns the shared enforcement settings. repeatMaxPct defaults to
// 40, onViolation is left empty ("retry" is applied by protocol.Enforce).
func (c Config) Enforcement() (noRepeat bool, repeatMaxPct int, banned, skipLines []string, onViolation string) {
	return c.Enforce.NoRepeat, clampInt(intVal(c.Enforce.RepeatMaxPct, 40), 0, 100),
		splitRuleLines(c.Enforce.Banned), splitRuleLines(c.Enforce.SkipLines), c.Enforce.OnViolation
}

// migrateLegacy folds the old per-mode settings into the shared blocks
// (Config.Enforce and Config.Beliefs), then clears them. It reports whether anything changed so
// Load can rewrite config.json once. Consolidation rules:
//   - noRepeat: on if any mode had it on;
//   - repeatMaxPct: the strictest (lowest) value any mode set;
//   - banned/skip lines: union, case-insensitive de-duplicated;
//   - onViolation: the strictest deliberate action wins (drop > speak > retry), so
//     a mode that asked to stay silent is not softened by another mode's default;
//   - say beliefs: moved to the shared top-level beliefs when that is still empty.
func (c *Config) migrateLegacy() bool {
	type legacy struct {
		noRepeat *bool
		pct      *int
		banned   string
		skip     string
		on       string
	}
	modes := []*legacy{
		{c.Modes.Whisper.EnforceNoRepeat, c.Modes.Whisper.RepeatMaxPct, c.Modes.Whisper.Banned, c.Modes.Whisper.SkipLines, c.Modes.Whisper.OnViolation},
		{c.Modes.Party.EnforceNoRepeat, c.Modes.Party.RepeatMaxPct, c.Modes.Party.Banned, c.Modes.Party.SkipLines, c.Modes.Party.OnViolation},
		{c.Modes.Say.EnforceNoRepeat, c.Modes.Say.RepeatMaxPct, c.Modes.Say.Banned, c.Modes.Say.SkipLines, c.Modes.Say.OnViolation},
	}
	changed := false
	noRepeat := c.Enforce.NoRepeat
	var pct *int
	if c.Enforce.RepeatMaxPct != nil {
		v := *c.Enforce.RepeatMaxPct
		pct = &v
	}
	banned := splitRuleLines(c.Enforce.Banned)
	skip := splitRuleLines(c.Enforce.SkipLines)
	var actions []string
	if c.Enforce.OnViolation != "" {
		actions = append(actions, c.Enforce.OnViolation)
	}

	for _, m := range modes {
		if m.noRepeat != nil && *m.noRepeat {
			noRepeat = true
		}
		if m.pct != nil && (pct == nil || *m.pct < *pct) {
			v := *m.pct
			pct = &v
		}
		banned = append(banned, splitRuleLines(m.banned)...)
		skip = append(skip, splitRuleLines(m.skip)...)
		if m.on != "" {
			actions = append(actions, m.on)
		}
		if (m.noRepeat != nil && *m.noRepeat) || m.pct != nil || m.banned != "" || m.skip != "" || m.on != "" {
			changed = true
		}
	}
	// The say-only beliefs box became shared common ground.
	if c.Modes.Say.Beliefs != "" {
		if strings.TrimSpace(c.Beliefs) == "" {
			c.Beliefs = c.Modes.Say.Beliefs
		}
		c.Modes.Say.Beliefs = ""
		changed = true
	}
	if !changed {
		return false
	}

	c.Enforce.NoRepeat = noRepeat
	c.Enforce.RepeatMaxPct = pct
	c.Enforce.Banned = strings.Join(dedupeLines(banned), "\n")
	c.Enforce.SkipLines = strings.Join(dedupeLines(skip), "\n")
	c.Enforce.OnViolation = strictestAction(actions)
	// Clear the deprecated fields so the next save drops them from config.json.
	c.Modes.Whisper.EnforceNoRepeat, c.Modes.Whisper.RepeatMaxPct = nil, nil
	c.Modes.Whisper.Banned, c.Modes.Whisper.SkipLines, c.Modes.Whisper.OnViolation = "", "", ""
	c.Modes.Party.EnforceNoRepeat, c.Modes.Party.RepeatMaxPct = nil, nil
	c.Modes.Party.Banned, c.Modes.Party.SkipLines, c.Modes.Party.OnViolation = "", "", ""
	c.Modes.Say.EnforceNoRepeat, c.Modes.Say.RepeatMaxPct = nil, nil
	c.Modes.Say.Banned, c.Modes.Say.SkipLines, c.Modes.Say.OnViolation = "", "", ""
	return true
}

// strictestAction picks the action that suppresses the most output when modes
// disagree: drop beats speak, speak beats retry (the default). Empty when none.
func strictestAction(actions []string) string {
	rank := map[string]int{"drop": 3, "speak": 2, "retry": 1}
	best, bestRank := "", 0
	for _, a := range actions {
		a = strings.ToLower(strings.TrimSpace(a))
		if r := rank[a]; r > bestRank {
			best, bestRank = a, r
		}
	}
	return best
}

// dedupeLines keeps the first spelling of each line, comparing case-insensitively.
func dedupeLines(lines []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l = strings.TrimSpace(l); l == "" || seen[strings.ToLower(l)] {
			continue
		}
		seen[strings.ToLower(l)] = true
		out = append(out, l)
	}
	return out
}

// splitRuleLines turns a one-per-line textarea into trimmed, non-empty entries.
func splitRuleLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ModeReplyChancePct is the percent of incoming lines a persona mode ("whisper",
// "party", "say") answers; the rest are skipped on the bridge side without asking
// the model. Nil means 100. A mode without a setting (assist) is always 100.
func (c Config) ModeReplyChancePct(mode string) int {
	switch mode {
	case "whisper":
		return clampInt(intVal(c.Modes.Whisper.ReplyChance, 100), 0, 100)
	case "party":
		return clampInt(intVal(c.Modes.Party.ReplyChance, 100), 0, 100)
	case "say":
		return clampInt(intVal(c.Modes.Say.ReplyChance, 100), 0, 100)
	}
	return 100
}

// SayReplyChancePct is the percent of collected say batches that get answered.
func (c Config) SayReplyChancePct() int {
	return c.ModeReplyChancePct("say")
}

// SayCollectSeconds is how long the say collector gathers before deciding.
func (c Config) SayCollectSeconds() int {
	return clampInt(intVal(c.Modes.Say.CollectSeconds, 10), 1, 300)
}

// ModeWordRange is the shortest and longest reply for a persona mode, in words.
// The bridge picks a random budget in that range per turn.
func (c Config) ModeWordRange(mode string) (int, int) {
	var lo, hi *int
	switch mode {
	case "whisper":
		lo, hi = c.Modes.Whisper.MinWords, c.Modes.Whisper.MaxWords
	case "party":
		lo, hi = c.Modes.Party.MinWords, c.Modes.Party.MaxWords
	case "say":
		lo, hi = c.Modes.Say.MinWords, c.Modes.Say.MaxWords
	default:
		return 4, 13
	}
	l := clampInt(intVal(lo, 4), 1, 100)
	h := clampInt(intVal(hi, 13), 1, 100)
	if h < l {
		l, h = h, l
	}
	return l, h
}

func intVal(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

func boolVal(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (c Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func (c Config) AgentIDs() []string {
	name := c.LLM.AgentName
	if name == "" {
		name = "api"
	}
	return []string{name}
}
