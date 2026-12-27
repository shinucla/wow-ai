package ui

import (
	"bytes"
	"strings"
	"testing"
)

// The settings page is one big html/template literal; executing it here catches
// quoting/escaping mistakes long before a browser would.
func TestPageTemplateRendersTabs(t *testing.T) {
	var buf bytes.Buffer
	if err := pageTmpl.Execute(&buf, nil); err != nil {
		t.Fatalf("executing page template: %v", err)
	}
	page := buf.String()

	for _, want := range []string{
		`data-tab="status"`,
		`data-tab="game"`,
		`data-tab="llm"`,
		`data-tab="whisper"`,
		`data-tab="party"`,
		`data-tab="say"`,
		`data-tab="myself"`,
		`data-tab="logging"`,
		`id="tab-say"`,
		`id="tab-myself"`,
		`id="profileAbout"`,
		`id="profileInterests"`,
		`id="profileOpinions"`,
		`id="whisperStyleFields"`,
		`id="partyStyleFields"`,
		`id="sayStyleFields"`,
		`const STYLE_MODES = ['whisper', 'party', 'say'];`,
		`let STYLE_SPEC = {};`,
		`mode + 'Style_' + field`,
		`sel.dataset.field = f.key;`,
		`const picked = m.style || {};`,
		`return { style, rules: $(mode + 'Rules').value };`,
		`id="whisperRules"`,
		`id="partyRules"`,
		`id="sayRules"`,
		// Enforcement lives once, on the LLM tab, for every auto-reply mode.
		`id="enforceNoRepeat"`,
		`id="repeatMaxPct"`,
		`id="banned"`,
		`id="skipLines"`,
		`id="onViolation"`,
		`id="webSearch"`,
		`id="beliefs"`,
		`id="rules"`,
		`id="sayReplyChance"`,
		`id="partyReplyChance"`,
		`id="whisperReplyChance"`,
		`id="whisperMinWords"`,
		`id="whisperMaxWords"`,
		`id="partyMinWords"`,
		`id="partyMaxWords"`,
		`id="sayCollectSeconds"`,
		`id="sayShortBurst"`,
		`$('sayShortBurst').checked = !!ms.shortBurst;`,
		`shortBurst: $('sayShortBurst').checked,`,
		// The Inject test picks a mode and both player names, and the log must be a
		// textarea so a selection survives the status refresh.
		`id="inject-mode"`,
		`id="inject-from"`,
		`id="inject-self"`,
		`<textarea class="log" id="log" readonly`,
		`mode: $('inject-mode').value`,
		`from: $('inject-from').value.trim()`,
		`self: $('inject-self').value.trim()`,
		// Enter in the inject box does the same thing as the button.
		`$('inject-text').addEventListener('keydown'`,
		`e.key === 'Enter' && !e.shiftKey`,
		`id="whisperEnabled"`,
		`id="partyEnabled"`,
		// Reply style dropdowns are generated per mode from /api/style-options, so
		// every persona field (not just the original four) is rendered and saved.
		`await fillStyleSelects();`,
		`document.createElement('select')`,
		`sel.id = styleSelectId(mode, f.key);`,
		`if (sel.selectedIndex < 0) sel.value = '';`,
		// The Rules boxes must be read and restored by the shared style helpers;
		// otherwise they would show stale values and never reach config.json.
		`rules: $(mode + 'Rules').value`,
		`$(mode + 'Rules').value = m.rules || ''`,
		// Shared beliefs live on the LLM tab and must round-trip.
		`$('beliefs').value = c.beliefs || '';`,
		`cur.beliefs = $('beliefs').value;`,
		`$('rules').value = c.rules || '';`,
		`cur.rules = $('rules').value;`,
		// Web search is opt-in and must round-trip or it can never be enabled.
		`$('webSearch').checked = !!llm.webSearch;`,
		`cur.llm.webSearch = $('webSearch').checked;`,
		// The shared enforcement block must round-trip, or the bridge would never
		// see what the user configured.
		`const enf = c.enforce || {};`,
		`cur.enforce = {`,
		`skipLines: $('skipLines').value,`,
		// The log must follow new lines only when the reader is at the bottom, so
		// scrolling up to read history is not undone by the next poll.
		`const follow = logPinnedToBottom(log);`,
		`log.scrollTop = follow ? log.scrollHeight : keptTop;`,
		`function logPinnedToBottom(el) {`,
		`value="deepseek"`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("settings page is missing %s", want)
		}
	}

	// The AddOns path must reach the browser with escaped backslashes so the JS
	// string keeps single backslashes.
	if !strings.Contains(page, `'\\WoWAI\\Inbox.lua'`) {
		t.Fatalf("inbox file path lost its backslash escaping")
	}

	// Every tab with editable fields must be in SETTINGS_TABS, or its Save button
	// (the shared form-actions bar) never shows. Myself was missing once.
	i := strings.Index(page, "SETTINGS_TABS = [")
	if i < 0 {
		t.Fatal("SETTINGS_TABS not found in the page script")
	}
	tabs := page[i:]
	if j := strings.Index(tabs, "]"); j >= 0 {
		tabs = tabs[:j]
	}
	for _, want := range []string{"'game'", "'llm'", "'whisper'", "'party'", "'say'", "'myself'", "'logging'"} {
		if !strings.Contains(tabs, want) {
			t.Fatalf("SETTINGS_TABS is missing %s, so that tab has no Save button: %s", want, tabs)
		}
	}
}
