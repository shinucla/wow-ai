package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A config file written before the modes section existed must still enable every
// mode: zero-value bools must not silently turn auto-reply off.
func TestModeDefaultsWhenModesAbsent(t *testing.T) {
	var c Config
	c.ApplyDefaults()

	if !c.ModeEnabled("whisper") || !c.ModeEnabled("party") || !c.ModeEnabled("say") {
		t.Fatalf("modes must default to enabled, got whisper=%v party=%v say=%v",
			c.ModeEnabled("whisper"), c.ModeEnabled("party"), c.ModeEnabled("say"))
	}
	// Every persona mode defaults to 100 (always ask the model), so a legacy config
	// never starts skipping lines it used to answer.
	for _, mode := range []string{"whisper", "party", "say"} {
		if got := c.ModeReplyChancePct(mode); got != 100 {
			t.Fatalf("default %s reply chance = %d, want 100", mode, got)
		}
		lo, hi := c.ModeWordRange(mode)
		if lo != 4 || hi != 13 {
			t.Fatalf("default %s word range = %d..%d, want 4..13", mode, lo, hi)
		}
	}
	if got := c.ModeReplyChancePct("assist"); got != 100 {
		t.Fatalf("a mode without the setting must be 100, got %d", got)
	}
	if got := c.SayCollectSeconds(); got != 10 {
		t.Fatalf("default say collect seconds = %d, want 10", got)
	}
	if c.ModeEnabled("nope") != true {
		t.Fatalf("an unknown mode name should default to enabled")
	}
}

func TestModeExplicitValuesAndClamping(t *testing.T) {
	c := Default()
	c.Modes.Say.ReplyChance = Int(999)
	c.Modes.Say.CollectSeconds = Int(0)
	c.Modes.Say.MinWords = Int(20)
	c.Modes.Say.MaxWords = Int(5)
	c.ApplyDefaults()

	if got := c.SayReplyChancePct(); got != 100 {
		t.Fatalf("reply chance should clamp to 100, got %d", got)
	}
	if got := c.SayCollectSeconds(); got != 1 {
		t.Fatalf("collect seconds should clamp up to 1, got %d", got)
	}
	lo, hi := c.ModeWordRange("say")
	if lo != 5 || hi != 20 {
		t.Fatalf("an inverted word range should be swapped, got %d..%d", lo, hi)
	}

	c.Modes.Whisper.Enabled = Bool(false)
	if c.ModeEnabled("whisper") {
		t.Fatalf("an explicit false must turn the mode off")
	}

	c.Modes.Party.ReplyChance = Int(999)
	c.Modes.Whisper.ReplyChance = Int(-5)
	if got := c.ModeReplyChancePct("party"); got != 100 {
		t.Fatalf("party reply chance should clamp to 100, got %d", got)
	}
	if got := c.ModeReplyChancePct("whisper"); got != 0 {
		t.Fatalf("whisper reply chance should clamp up to 0, got %d", got)
	}
	if got := c.ModeReplyChancePct("nope"); got != 100 {
		t.Fatalf("an unknown mode should default to 100, got %d", got)
	}
}

// Each mode keeps its own free-text rules, and a config without them has none.
func TestModeRulesArePerMode(t *testing.T) {
	var c Config
	c.ApplyDefaults()
	for _, mode := range []string{"whisper", "party", "say"} {
		if got := c.ModeRules(mode); got != "" {
			t.Fatalf("a legacy config must have no %s rules, got %q", mode, got)
		}
	}
	if got := c.ModeRules("assist"); got != "" {
		t.Fatalf("assist has no rules box, got %q", got)
	}

	c.Modes.Whisper.Rules = "do not repeat their words"
	c.Modes.Party.Rules = "party only"
	c.Modes.Say.Rules = "say only"
	c.ApplyDefaults()

	if got := c.ModeRules("whisper"); got != "do not repeat their words" {
		t.Fatalf("whisper rules = %q", got)
	}
	if got := c.ModeRules("party"); got != "party only" {
		t.Fatalf("party rules = %q", got)
	}
	if got := c.ModeRules("say"); got != "say only" {
		t.Fatalf("say rules = %q", got)
	}
}

// The old say-only beliefs box becomes the shared top-level beliefs block.
func TestBeliefsMigration(t *testing.T) {
	c := Default()
	c.Modes.Say.Beliefs = "gold has no value\ntotems win fights"
	if !c.migrateLegacy() {
		t.Fatal("say beliefs should migrate")
	}
	if c.Beliefs != "gold has no value\ntotems win fights" {
		t.Fatalf("shared beliefs = %q", c.Beliefs)
	}
	if c.Modes.Say.Beliefs != "" {
		t.Fatal("the deprecated say beliefs must be cleared")
	}
	if c.migrateLegacy() {
		t.Fatal("migration must be idempotent")
	}

	// A shared value already present wins; the old say value is just dropped.
	c = Default()
	c.Beliefs = "already shared"
	c.Modes.Say.Beliefs = "stale say copy"
	c.migrateLegacy()
	if c.Beliefs != "already shared" || c.Modes.Say.Beliefs != "" {
		t.Fatalf("beliefs = %q, say = %q", c.Beliefs, c.Modes.Say.Beliefs)
	}
}

// Enforcement is one shared block, clamped and parsed from one-per-line text.
func TestEnforcement(t *testing.T) {
	var c Config
	c.ApplyDefaults()
	noRepeat, pct, banned, skip, on := c.Enforcement()
	if noRepeat || pct != 40 || len(banned) != 0 || len(skip) != 0 || on != "" {
		t.Fatalf("default enforcement = %v/%d/%v/%v/%q, want off/40/empty/empty/empty",
			noRepeat, pct, banned, skip, on)
	}

	c.Enforce = EnforceConfig{
		NoRepeat:     true,
		RepeatMaxPct: Int(999),
		Banned:       " gold \n\n  flag room  \n",
		SkipLines:    "casting rejuvenation\n",
		OnViolation:  "drop",
	}
	noRepeat, pct, banned, skip, on = c.Enforcement()
	if !noRepeat {
		t.Fatal("no-repeat should be on")
	}
	if pct != 100 {
		t.Fatalf("repeat pct should clamp to 100, got %d", pct)
	}
	if len(banned) != 2 || banned[0] != "gold" || banned[1] != "flag room" {
		t.Fatalf("banned lines = %q", banned)
	}
	if len(skip) != 1 || skip[0] != "casting rejuvenation" {
		t.Fatalf("skip lines = %q", skip)
	}
	if on != "drop" {
		t.Fatalf("onViolation = %q", on)
	}
}

// Existing per-mode enforcement settings are consolidated into the one block, with
// the strictest values, and the deprecated fields are cleared (and dropped on save).
func TestMigrateLegacy(t *testing.T) {
	c := Default()
	c.Modes.Whisper.EnforceNoRepeat = Bool(true)
	c.Modes.Whisper.RepeatMaxPct = Int(50)
	c.Modes.Whisper.Banned = "Gold\nflag room"
	c.Modes.Whisper.SkipLines = "casting rejuvenation"
	c.Modes.Party.EnforceNoRepeat = Bool(false)
	c.Modes.Party.RepeatMaxPct = Int(20)
	c.Modes.Party.Banned = "flag room\n  "
	c.Modes.Party.OnViolation = "drop"
	c.Modes.Say.SkipLines = "Casting Rejuvenation\naddon:"

	if !c.migrateLegacy() {
		t.Fatal("legacy per-mode settings should migrate")
	}
	noRepeat, pct, banned, skip, on := c.Enforcement()
	if !noRepeat {
		t.Fatal("no-repeat must stay on if any mode had it on")
	}
	if pct != 20 {
		t.Fatalf("the strictest repeat pct should win, got %d", pct)
	}
	wantBanned := []string{"Gold", "flag room"}
	if len(banned) != 2 || banned[0] != wantBanned[0] || banned[1] != wantBanned[1] {
		t.Fatalf("banned = %q, want %q (de-duplicated, order kept)", banned, wantBanned)
	}
	if len(skip) != 2 || skip[0] != "casting rejuvenation" || skip[1] != "addon:" {
		t.Fatalf("skip = %q", skip)
	}
	if on != "drop" {
		t.Fatalf("onViolation = %q", on)
	}
	// Deprecated fields are cleared so a save drops them.
	if c.Modes.Whisper.EnforceNoRepeat != nil || c.Modes.Whisper.Banned != "" || c.Modes.Party.SkipLines != "" || c.Modes.Say.OnViolation != "" {
		t.Fatalf("deprecated fields were not cleared: %+v", c.Modes)
	}
	// A second run is a no-op.
	if c.migrateLegacy() {
		t.Fatal("migration must be idempotent")
	}
	// A config with no legacy settings is untouched.
	var empty Config
	if empty.migrateLegacy() {
		t.Fatal("nothing to migrate should report false")
	}
}

// Per-mode style dropdown selections live in one Style map per mode. The old
// four keys are migrated into it once and cleared, with existing selections
// winning if both are present.
func TestStyleSelectionsAndLegacyMigration(t *testing.T) {
	var c Config
	c.ApplyDefaults()
	if got := c.ModeStyleSelections("whisper"); len(got) != 0 {
		t.Fatalf("a default config has no style selections, got %v", got)
	}
	if got := c.ModeStyleSelections("assist"); len(got) != 0 {
		t.Fatalf("assist has no style selections, got %v", got)
	}

	c.Modes.Whisper.Style = map[string]string{"personality": "friendly"}
	c.Modes.Whisper.Education = "phd"
	c.Modes.Party.Style = map[string]string{"education": "masters"}
	c.Modes.Party.Education = "college"
	c.Modes.Party.Characteristics = "curious"
	c.Modes.Say.Slang = "none"
	c.Modes.Say.Style = map[string]string{"role": "group"}

	if !c.migrateLegacyStyles() {
		t.Fatal("legacy style keys should migrate")
	}
	if c.migrateLegacyStyles() {
		t.Fatal("style migration must be idempotent")
	}
	if c.Modes.Whisper.Style["personality"] != "friendly" || c.Modes.Whisper.Style["education"] != "phd" {
		t.Fatalf("whisper style = %v", c.Modes.Whisper.Style)
	}
	if c.Modes.Party.Style["education"] != "masters" || c.Modes.Party.Style["characteristics"] != "curious" {
		t.Fatalf("party style (existing map entry must win) = %v", c.Modes.Party.Style)
	}
	if c.Modes.Say.Style["slang"] != "none" || c.Modes.Say.Style["role"] != "group" {
		t.Fatalf("say style = %v", c.Modes.Say.Style)
	}
	if c.Modes.Whisper.Education != "" || c.Modes.Party.Education != "" ||
		c.Modes.Party.Characteristics != "" || c.Modes.Say.Slang != "" {
		t.Fatalf("deprecated style fields were not cleared: %+v", c.Modes)
	}
	if c.Modes.Whisper.Personality != "" || c.Modes.Say.Personality != "" {
		t.Fatal("all legacy style fields must be cleared")
	}

	// ModeStyleSelections returns a copy that merges any unmigrated legacy key.
	c.Modes.Whisper.Slang = "rare"
	got := c.ModeStyleSelections("whisper")
	if got["personality"] != "friendly" || got["slang"] != "rare" || got["education"] != "phd" {
		t.Fatalf("merged whisper selections = %v", got)
	}
	got["personality"] = "changed"
	if c.Modes.Whisper.Style["personality"] != "friendly" {
		t.Fatal("ModeStyleSelections must not mutate the config map")
	}
}

// An old config file loaded from disk is rewritten without the deprecated style
// keys, keeping their selected values in the Style map.
func TestLoadMigratesStyleKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{"modes":{"say":{"personality":"witty","slang":"none","rules":"be brief"},"whisper":{"education":"phd"}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WOW_AI_GO_CONFIG", path)
	cfg, _, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.ModeStyleSelections("say")
	if got["personality"] != "witty" || got["slang"] != "none" {
		t.Fatalf("say selections after load = %v", got)
	}
	if cfg.ModeRules("say") != "be brief" {
		t.Fatalf("say rules = %q", cfg.ModeRules("say"))
	}
	if cfg.ModeStyleSelections("whisper")["education"] != "phd" {
		t.Fatalf("whisper selections after load = %v", cfg.ModeStyleSelections("whisper"))
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk struct {
		Modes map[string]map[string]json.RawMessage `json:"modes"`
	}
	if err := json.Unmarshal(saved, &onDisk); err != nil {
		t.Fatal(err)
	}
	sayRaw := onDisk.Modes["say"]
	for _, stale := range []string{"personality", "slang", "education", "characteristics"} {
		if _, ok := sayRaw[stale]; ok {
			t.Fatalf("migrated config still has top-level deprecated key %q:\n%s", stale, saved)
		}
	}
	var sayStyle map[string]string
	if err := json.Unmarshal(sayRaw["style"], &sayStyle); err != nil {
		t.Fatalf("style map missing from saved config: %v\n%s", err, saved)
	}
	if sayStyle["personality"] != "witty" || sayStyle["slang"] != "none" {
		t.Fatalf("saved say style = %v", sayStyle)
	}
	if !strings.Contains(string(saved), `"style"`) {
		t.Fatalf("migrated config should carry the style map:\n%s", saved)
	}
}

// The temporary pick_best How to answer key became the say Short burst checkbox.
func TestPickBestStyleValueMigratesToShortBurst(t *testing.T) {
	if Default().Modes.Say.ShortBurst {
		t.Fatal("Short burst checkbox must default to off")
	}
	c := Default()
	c.Modes.Say.Style = map[string]string{"how_to_answer": "pick_best", "slang": "none"}
	if !c.migrateLegacyStyles() {
		t.Fatal("pick_best should migrate")
	}
	if !c.Modes.Say.ShortBurst {
		t.Fatal("pick_best should turn the Short burst checkbox on")
	}
	if _, ok := c.Modes.Say.Style["how_to_answer"]; ok {
		t.Fatalf("how_to_answer pick_best should be removed: %v", c.Modes.Say.Style)
	}
	if c.Modes.Say.Style["slang"] != "none" {
		t.Fatalf("other say selections must stay: %v", c.Modes.Say.Style)
	}
	if c.migrateLegacyStyles() {
		t.Fatal("migration must be idempotent")
	}
	// An ordinary How to answer choice is left alone.
	c = Default()
	c.Modes.Say.Style = map[string]string{"how_to_answer": "focused"}
	if c.migrateLegacyStyles() {
		t.Fatal("focused is still a valid dropdown option and must not migrate")
	}
	if c.Modes.Say.ShortBurst || c.Modes.Say.Style["how_to_answer"] != "focused" {
		t.Fatalf("focused was altered: %+v", c.Modes.Say)
	}
}
