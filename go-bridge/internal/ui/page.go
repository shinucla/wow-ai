package ui

import "html/template"

var pageTmpl = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<meta name="viewport" content="width=device-width, initial-scale=1"/>
<title>WoW AI Bridge</title>
<style>
  :root {
    --bg: #1a1d23;
    --panel: #242830;
    --border: #3a404c;
    --text: #e8eaed;
    --muted: #9aa0a6;
    --accent: #5b9fd4;
    --ok: #3d9a6a;
    --danger: #c45c5c;
    --font: "Segoe UI", system-ui, sans-serif;
    --mono: "Cascadia Mono", "Consolas", monospace;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0; background: var(--bg); color: var(--text);
    font: 14px/1.45 var(--font);
    min-height: 100vh;
  }
  header {
    display: flex; align-items: center; gap: 1rem; flex-wrap: wrap;
    padding: 0.85rem 1.25rem;
    border-bottom: 1px solid var(--border);
    background: var(--panel);
  }
  header h1 { margin: 0; font-size: 1.1rem; font-weight: 600; letter-spacing: 0.02em; }
  .badge {
    font-size: 0.75rem; padding: 0.15rem 0.5rem; border-radius: 999px;
    background: #333843; color: var(--muted);
  }
  .badge.on { background: #1e3d2f; color: #7dcea0; }
  nav { display: flex; gap: 0.25rem; margin-left: auto; flex-wrap: wrap; }
  nav button {
    background: transparent; border: 1px solid transparent; color: var(--muted);
    padding: 0.4rem 0.85rem; border-radius: 6px; cursor: pointer; font: inherit;
  }
  nav button.active, nav button:hover {
    color: var(--text); border-color: var(--border); background: #2c313a;
  }
  main { max-width: 920px; margin: 0 auto; padding: 1.25rem; }
  .tab { display: none; }
  .tab.active { display: block; }
  .row { display: flex; flex-wrap: wrap; gap: 0.6rem; margin-bottom: 1rem; align-items: center; }
  button.btn {
    background: var(--accent); color: #0b1220; border: none;
    padding: 0.5rem 1rem; border-radius: 6px; font: inherit; font-weight: 600; cursor: pointer;
  }
  button.btn.secondary { background: #3a404c; color: var(--text); }
  button.btn.danger { background: var(--danger); color: #fff; }
  button.btn:disabled { opacity: 0.5; cursor: default; }
  .log {
    background: #12151a; border: 1px solid var(--border); border-radius: 8px;
    padding: 0.75rem 1rem; height: 420px; overflow: auto;
    font: 12.5px/1.5 var(--mono); white-space: pre-wrap; word-break: break-word;
  }
  /* The log is a read-only textarea so lines can be selected and copied; it has to
     stretch like the div it replaced instead of taking the form-textarea sizing. */
  textarea.log { width: 100%; box-sizing: border-box; resize: vertical; }
  .form-grid { display: grid; gap: 0.85rem; }
  label { display: grid; gap: 0.3rem; color: var(--muted); font-size: 0.85rem; }
  input, select, textarea {
    background: #12151a; border: 1px solid var(--border); color: var(--text);
    border-radius: 6px; padding: 0.5rem 0.65rem; font: inherit;
  }
  textarea { min-height: 70px; resize: vertical; }
  .hint { color: var(--muted); font-size: 0.8rem; margin-top: 0.25rem; }
  .path { font: 12px var(--mono); color: var(--muted); margin-bottom: 1rem; }
  .section-title { margin: 1.25rem 0 0.5rem; font-size: 0.95rem; color: var(--text); }
  .section-title:first-child { margin-top: 0; }
  .two-col { display: grid; grid-template-columns: 1fr 1fr; gap: 0.85rem; }
  .style-fields { display: grid; grid-template-columns: 1fr 1fr; gap: 0.85rem; }
  .check-row {
    display: flex; align-items: center; gap: 0.55rem; flex-direction: row;
    color: var(--text); font-size: 0.9rem;
  }
  .check-row input { width: auto; margin: 0; }
  .form-actions {
    display: none; align-items: center; gap: 0.75rem; flex-wrap: wrap;
    margin-top: 1.5rem; padding-top: 1rem; border-top: 1px solid var(--border);
  }
</style>
</head>
<body>
<header>
  <h1>WoW AI Bridge</h1>
  <span id="badge" class="badge">stopped</span>
  <nav>
    <button type="button" class="active" data-tab="status">Status</button>
    <button type="button" data-tab="game">Game</button>
    <button type="button" data-tab="llm">LLM</button>
    <button type="button" data-tab="whisper">Whisper mode</button>
    <button type="button" data-tab="party">Party mode</button>
    <button type="button" data-tab="say">Say mode</button>
    <button type="button" data-tab="myself">Myself</button>
    <button type="button" data-tab="logging">Logging</button>
  </nav>
</header>
<main>
  <section id="tab-status" class="tab active">
    <div class="row">
      <button class="btn" id="btn-start" type="button">Start</button>
      <button class="btn danger" id="btn-stop" type="button">Stop</button>
      <button class="btn secondary" id="btn-slots" type="button">Install slots</button>
      <button class="btn secondary" id="btn-probe" type="button">Probe capture</button>
    </div>
    <div class="row">
      <select id="inject-mode" title="Which mode the injected line runs through">
        <option value="assist">assist</option>
        <option value="say">say</option>
        <option value="whisper">whisper</option>
        <option value="party">party</option>
      </select>
      <input id="inject-from" placeholder="From (player speaking)" style="flex:0 1 180px;min-width:110px"/>
      <input id="inject-self" placeholder="Me (your character)" style="flex:0 1 170px;min-width:110px"/>
      <input id="inject-text" placeholder="Inject test message (no game capture)" style="flex:1;min-width:180px"/>
      <button class="btn secondary" id="btn-inject" type="button">Inject</button>
    </div>
    <p class="hint">From is prefixed to the line the way the addon sends /say. Me becomes the character in the game context. say mode answers after the say collection window, so the reply lands a few seconds later.</p>
    <textarea class="log" id="log" readonly spellcheck="false" wrap="soft"></textarea>
  </section>

  <form id="settings" autocomplete="off">
    <section id="tab-game" class="tab">
      <p class="path" id="cfg-path"></p>
      <div class="form-grid">
        <label>AddOns folder (…\Interface\AddOns)
          <input name="addonDir" id="addonDir"/>
        </label>
        <label>SavedVariables file (optional, for /reload outbox)
          <input name="savedVariablesFile" id="savedVariablesFile"/>
        </label>
        <label>Default project folder
          <input name="defaultCwd" id="defaultCwd"/>
        </label>
        <div class="two-col">
          <label>TOC Interface
            <input name="tocInterface" id="tocInterface"/>
          </label>
          <label>Max game clients (instances)
            <input name="maxInstances" id="maxInstances" type="number" min="1" max="8"/>
          </label>
        </div>
        <label>WoW process name (no .exe)
          <input name="processName" id="processName"/>
        </label>
        <p class="hint">Two clients from the same install: Install slots once, set each window with /wow-ai instance 1 and /wow-ai instance 2 (left→right order), then restart WoW.</p>
      </div>
    </section>

    <section id="tab-llm" class="tab">
      <div class="form-grid">
        <label>Provider
          <select name="provider" id="provider">
            <option value="openai">OpenAI</option>
            <option value="deepseek">DeepSeek</option>
            <option value="anthropic">Anthropic</option>
            <option value="openai-compatible">OpenAI-compatible</option>
          </select>
        </label>
        <label>API base URL
          <input name="baseURL" id="baseURL"/>
        </label>
        <label>API key / access token
          <input name="apiKey" id="apiKey" type="password"/>
        </label>
        <label>Model
          <input name="model" id="model"/>
          <span class="hint" id="modelHint"></span>
        </label>
        <div class="two-col">
          <label>In-game agent name
            <input name="agentName" id="agentName"/>
          </label>
          <label>Max tokens
            <input name="maxTokens" id="maxTokens" type="number"/>
          </label>
        </div>
        <label>Temperature
          <input name="temperature" id="temperature" type="number" step="0.1" min="0" max="2"/>
        </label>
        <label class="check-row">
          <input name="webSearch" id="webSearch" type="checkbox"/>
          Allow web search (tool calling)
        </label>
        <p class="hint">When on, the model may call the bridge's <code>web_search</code> tool before answering, so current facts (stock prices, news, scores) are looked up instead of guessed. Each search costs an extra API round trip. Works with OpenAI, DeepSeek and Anthropic models that support tool calling. Used by the in-game chat and by the whisper, party and say auto-replies; a turn that needs a lookup takes a few seconds longer, and the spoken line is still one short message.</p>
        <p class="hint">DeepSeek: models are <code>deepseek-chat</code> (fast) and <code>deepseek-reasoner</code> (slower, deeper). Keys are stored in your user config file (mode 0600). Prefer OS credential stores for production later.</p>
        <div class="section-title">Master rules (all modes)</div>
        <label>Master rules
          <textarea name="rules" id="rules" rows="4" placeholder="do not repeat other players' words or meanings"></textarea>
        </label>
        <p class="hint">One rule per line. These apply to the whisper, party <b>and</b> say prompts. Each mode's own Rules box is added on top of them — the two are merged, and where a mode rule conflicts with a master rule, the mode rule wins.</p>
        <div class="section-title">Enforcement (whisper, party and say)</div>
        <p class="hint">The Rules boxes on each mode tab are requests to the model; these are the checks the bridge runs itself once a reply comes back, shared by every auto-reply mode. &quot;Never reply when a line contains&quot; is exact — the model is not called at all.</p>
        <label class="check-row">
          <input name="enforceNoRepeat" id="enforceNoRepeat" type="checkbox"/>
          Reject replies that reuse the player's words
        </label>
        <label>Reuse allowed (%)
          <input name="repeatMaxPct" id="repeatMaxPct" type="number" min="0" max="100"/>
        </label>
        <label>Banned words or phrases (one per line)
          <textarea name="banned" id="banned" rows="2" placeholder="flag room"></textarea>
        </label>
        <label>Never reply when a line contains (one per line)
          <textarea name="skipLines" id="skipLines" rows="2" placeholder="casting rejuvenation on you"></textarea>
        </label>
        <label>If a reply still violates
          <select id="onViolation">
            <option value="retry">Retry once</option>
            <option value="drop">Stay silent</option>
            <option value="speak">Speak it anyway</option>
          </select>
        </label>
        <div class="section-title">Beliefs &amp; facts (shared)</div>
        <label>Beliefs and facts
          <textarea name="beliefs" id="beliefs" rows="5" placeholder="what the character believes, knows and holds to be true — one per line"></textarea>
        </label>
        <p class="hint">Common ground for every conversation: these go into the whisper, party <b>and</b> say prompts, so the character holds the same views in every chat. Treat them as background facts and opinions, not rules — the persona's voice, the mode's Rules box and the reply format still win. One item per line; blank lines are ignored.</p>
      </div>
    </section>

    <section id="tab-whisper" class="tab">
      <div class="form-grid">
        <label class="check-row">
          <input name="whisperEnabled" id="whisperEnabled" type="checkbox"/>
          Auto-reply to whispers (bridge master switch)
        </label>
        <p class="hint">When off, the bridge ignores whisper auto-reply jobs and answers &quot;skip&quot;, so nothing is spoken. The in-game <b>Auto-whisper</b> checkbox still decides whether the addon sends a whisper at all — a private whisper is never answered unless that is on.</p>
        <label>Reply chance (%)
          <input name="whisperReplyChance" id="whisperReplyChance" type="number" min="0" max="100"/>
        </label>
        <p class="hint">Share of whispers the persona answers; the rest are skipped on the bridge side without asking the model. 100 = answer every whisper.</p>
        <div class="two-col">
          <label>Min words per reply
            <input name="whisperMinWords" id="whisperMinWords" type="number" min="1" max="100"/>
          </label>
          <label>Max words per reply
            <input name="whisperMaxWords" id="whisperMaxWords" type="number" min="1" max="100"/>
          </label>
        </div>
        <p class="hint">Each reply picks a random target between min and max, so answers vary instead of all matching. This is a soft rule in the prompt, not a cut — the bridge never truncates a line, so a reply that runs slightly long keeps its ending.</p>
        <div class="section-title">Rules for this mode</div>
        <label>Rules
          <textarea name="whisperRules" id="whisperRules" rows="3" placeholder="do not repeat other players' words or meanings"></textarea>
        </label>
        <p class="hint">Optional, one rule per line. These go into every whisper prompt as instructions the model must follow, on top of the persona — so they shape how each reply comes back. They can't change the output format or the word budget.</p>
        <div class="section-title">Reply style (the persona)</div>
        <div class="style-fields" id="whisperStyleFields"></div>
        <p class="hint">These dropdowns build the whisper persona prompt. Each option maps to prompt sentences. Defaults reproduce the built-in persona exactly; change any dropdown to swap that trait.</p>
      </div>
    </section>

    <section id="tab-party" class="tab">
      <div class="form-grid">
        <label class="check-row">
          <input name="partyEnabled" id="partyEnabled" type="checkbox"/>
          Auto-reply in party chat (bridge master switch)
        </label>
        <p class="hint">When off, the bridge ignores party auto-reply jobs and answers &quot;skip&quot;. The in-game <b>Auto-party</b> checkbox still decides whether the addon sends a party line at all.</p>
        <label>Reply chance (%)
          <input name="partyReplyChance" id="partyReplyChance" type="number" min="0" max="100"/>
        </label>
        <p class="hint">Share of party lines the persona answers; the rest are skipped on the bridge side without asking the model. 100 = answer every party line.</p>
        <div class="two-col">
          <label>Min words per reply
            <input name="partyMinWords" id="partyMinWords" type="number" min="1" max="100"/>
          </label>
          <label>Max words per reply
            <input name="partyMaxWords" id="partyMaxWords" type="number" min="1" max="100"/>
          </label>
        </div>
        <p class="hint">Each reply picks a random target between min and max, so answers vary instead of all matching. This is a soft rule in the prompt, not a cut — the bridge never truncates a line, so a reply that runs slightly long keeps its ending.</p>
        <div class="section-title">Rules for this mode</div>
        <label>Rules
          <textarea name="partyRules" id="partyRules" rows="3" placeholder="do not repeat other players' words or meanings"></textarea>
        </label>
        <p class="hint">Optional, one rule per line. These go into every party prompt as instructions the model must follow, on top of the persona — so they shape how each reply comes back. They can't change the output format or the word budget.</p>
        <div class="section-title">Reply style (the persona)</div>
        <div class="style-fields" id="partyStyleFields"></div>
        <p class="hint">These dropdowns build the party persona prompt. Each option maps to prompt sentences. Defaults reproduce the built-in persona exactly; change any dropdown to swap that trait.</p>
      </div>
    </section>

    <section id="tab-say" class="tab">
      <div class="form-grid">
        <label class="check-row">
          <input name="sayEnabled" id="sayEnabled" type="checkbox"/>
          Auto-say replies to nearby /say (bridge master switch)
        </label>
        <p class="hint">The in-game <b>Auto-say</b> checkbox decides whether surrounding /say lines are sent to the bridge. When this switch is off, the bridge collects and then quietly discards them.</p>
        <div class="two-col">
          <label>Reply chance (%)
            <input name="sayReplyChance" id="sayReplyChance" type="number" min="0" max="100"/>
          </label>
          <label>Collect for (seconds)
            <input name="sayCollectSeconds" id="sayCollectSeconds" type="number" min="1" max="300"/>
          </label>
        </div>
        <p class="hint">After each collection window the bridge rolls the reply chance. A lower chance means the character chimes in less often.</p>
        <div class="two-col">
          <label>Min words per reply
            <input name="sayMinWords" id="sayMinWords" type="number" min="1" max="100"/>
          </label>
          <label>Max words per reply
            <input name="sayMaxWords" id="sayMaxWords" type="number" min="1" max="100"/>
          </label>
        </div>
        <p class="hint">Each reply picks a random target between min and max, so answers vary instead of all matching. This is a soft rule in the prompt, not a cut — the bridge never truncates a line, so a reply that runs slightly long keeps its ending.</p>
        <div class="section-title">Rules for this mode</div>
        <label>Rules
          <textarea name="sayRules" id="sayRules" rows="3" placeholder="do not repeat other players' words or meanings"></textarea>
        </label>
        <p class="hint">Optional, one rule per line. These go into every /say prompt as instructions the model must follow, on top of the persona — so they shape how each line comes back. They can't change the output format or the word budget.</p>
        <div class="section-title">Reply style (the persona)</div>
        <label class="check-row">
          <input name="sayShortBurst" id="sayShortBurst" type="checkbox"/>
          Short burst: pick one best line (4+ lines in 1 s)
        </label>
        <p class="hint">When on, a /say batch with more than 3 lines arriving within 1 second replaces the How to answer setting below with instructions to pick only the single strongest line and reply only to it. Normal batches keep the selected How to answer option. Off by default.</p>
        <div class="style-fields" id="sayStyleFields"></div>
        <p class="hint">These dropdowns build the /say persona prompt. Each option maps to prompt sentences. Defaults reproduce the built-in persona exactly; change any dropdown to swap that trait. The word budget is still sent every turn and the bridge still forces one lowercase line.</p>
      </div>
    </section>

    <section id="tab-myself" class="tab">
      <div class="form-grid">
        <p class="hint">Background about the real you. The whisper, party and say personas read this so they sound like the same person across chats, and so questions like &quot;what do you think of that guild?&quot; get your actual view instead of an invented one. This is reference and facts only — tone and slang come from each mode tab's Reply style. Leave anything blank to skip it.</p>
        <label>Who I am
          <textarea name="profileAbout" id="profileAbout" rows="2" placeholder="age, work or study, region, how long I've played, main character and class"></textarea>
        </label>
        <label>Interests &amp; hobbies
          <textarea name="profileInterests" id="profileInterests" rows="2" placeholder="what I do for fun, favourite games, films, music, food, outdoor stuff"></textarea>
        </label>
        <label>Opinions &amp; hot takes
          <textarea name="profileOpinions" id="profileOpinions" rows="3" placeholder="what I think about guilds, classes, servers, game changes, pet peeves"></textarea>
        </label>
      </div>
    </section>

    <section id="tab-logging" class="tab">
      <div class="form-grid">
        <label class="check-row">
          <input name="debug" id="debug" type="checkbox"/>
          Debug log
        </label>
        <p class="hint">When off, Status only shows game chat traffic and errors. When on, also shows capture lock, startup, context size, probes, say word budgets, and raw model replies.</p>
      </div>
    </section>

    <div class="form-actions" id="form-actions">
      <button class="btn" type="submit">Save settings</button>
      <span class="hint" id="save-note"></span>
    </div>
  </form>
</main>
<script>
const $ = (id) => document.getElementById(id);

const SETTINGS_TABS = ['game','llm','whisper','party','say','myself','logging'];

const PROVIDERS = {
  openai:              { base: 'https://api.openai.com/v1',   model: 'gpt-4o-mini',              hint: 'e.g. gpt-4o-mini, gpt-4o' },
  deepseek:            { base: 'https://api.deepseek.com/v1', model: 'deepseek-chat',            hint: 'deepseek-chat (fast) or deepseek-reasoner (slower, deeper)' },
  anthropic:           { base: 'https://api.anthropic.com',   model: 'claude-3-5-sonnet-latest', hint: 'e.g. claude-3-5-sonnet-latest' },
  'openai-compatible': { base: '',                            model: '',                         hint: 'Any OpenAI-style /chat/completions endpoint (local server, OpenRouter, ...)' },
};

function showTab(name) {
  document.querySelectorAll('nav button').forEach(b => b.classList.toggle('active', b.dataset.tab === name));
  document.querySelectorAll('.tab').forEach(t => t.classList.remove('active'));
  const el = $('tab-' + name);
  if (el) el.classList.add('active');
  $('form-actions').style.display = SETTINGS_TABS.includes(name) ? 'flex' : 'none';
}
document.querySelectorAll('nav button').forEach(btn => {
  btn.onclick = () => showTab(btn.dataset.tab);
});

const num = (id, def) => {
  const v = $(id).value.trim();
  return v === '' ? def : Number(v);
};

function applyProviderPreset(force) {
  const p = PROVIDERS[$('provider').value] || {};
  const knownBases = Object.values(PROVIDERS).map(x => x.base).filter(Boolean);
  const knownModels = Object.values(PROVIDERS).map(x => x.model).filter(Boolean);
  const base = $('baseURL').value.trim();
  const model = $('model').value.trim();
  if (force || base === '' || knownBases.includes(base)) $('baseURL').value = p.base || '';
  if (force || model === '' || knownModels.includes(model)) $('model').value = p.model || '';
  $('modelHint').textContent = p.hint || '';
}
$('provider').onchange = () => applyProviderPreset(false);

// Each mode's Reply style dropdowns are built from the same Go style-field
// catalogs the prompt builder uses, so labels and fields can never drift from
// behaviour. Adding a field in protocol.PersonaFields adds a dropdown here.
const STYLE_MODES = ['whisper', 'party', 'say'];
let STYLE_SPEC = {};

function styleSelectId(mode, field) {
  return mode + 'Style_' + field;
}

async function fillStyleSelects() {
  let spec;
  try {
    spec = await (await fetch('/api/style-options')).json();
  } catch (_) {
    return;
  }
  STYLE_SPEC = spec.modes || {};
  for (const mode of STYLE_MODES) {
    const box = $(mode + 'StyleFields');
    if (!box) continue;
    box.innerHTML = '';
    for (const f of (STYLE_SPEC[mode] || [])) {
      const label = document.createElement('label');
      label.textContent = f.label;
      const sel = document.createElement('select');
      sel.id = styleSelectId(mode, f.key);
      sel.dataset.field = f.key;
      for (const o of (f.options || [])) {
        const opt = document.createElement('option');
        opt.value = o.key;
        opt.textContent = o.label;
        sel.appendChild(opt);
      }
      label.appendChild(sel);
      box.appendChild(label);
    }
  }
}

function readStyle(mode) {
  const style = {};
  for (const f of (STYLE_SPEC[mode] || [])) {
    const sel = $(styleSelectId(mode, f.key));
    // Empty option = default; leave it out so config.json stays small.
    if (sel && sel.value) style[f.key] = sel.value;
  }
  return { style, rules: $(mode + 'Rules').value };
}

function applyStyle(mode, s) {
  const m = s || {};
  const picked = m.style || {};
  for (const f of (STYLE_SPEC[mode] || [])) {
    const sel = $(styleSelectId(mode, f.key));
    if (!sel) continue;
    // New saves use m.style; old config files may still carry the four legacy
    // keys at the mode level until the server migrates them.
    const val = picked[f.key] != null ? picked[f.key] : (m[f.key] || '');
    sel.value = val;
    if (sel.selectedIndex < 0) sel.value = ''; // unknown key falls back to default
  }
  $(mode + 'Rules').value = m.rules || '';
}

async function refresh() {
  const s = await (await fetch('/api/status')).json();
  const badge = $('badge');
  badge.textContent = s.running ? 'running' : 'stopped';
  badge.className = 'badge' + (s.running ? ' on' : '');
  if (!s.running) {
    // Keep a sticky hint in the log area header via title attribute.
    $('log').title = 'Capture is stopped — click Start or the strip is never read';
  } else {
    $('log').title = '';
  }
  // Only follow the newest line while the reader is already at the bottom. If they
  // scrolled up to read history, keep their position; scrolling back to the bottom
  // hands auto-follow back to the page.
  const log = $('log');
  const follow = logPinnedToBottom(log);
  const keptTop = log.scrollTop;
  // The log is a read-only textarea so the reader can select and copy lines.
  // Writing .value resets the selection, so keep it across a refresh — otherwise a
  // selection made before the next 1.5 s poll disappears mid-copy.
  const prev = log.value;
  const next = (s.logs || []).join('\n');
  if (prev !== next) {
    const selStart = log.selectionStart, selEnd = log.selectionEnd, selDir = log.selectionDirection;
    // Once the 500-line buffer rolls over, lines are dropped from the front and
    // every offset shifts. Realign on the last line that was already there.
    let shift = 0;
    if (prev && !next.startsWith(prev)) {
      const lastLine = prev.slice(prev.lastIndexOf('\n') + 1);
      const at = lastLine ? next.lastIndexOf(lastLine) : -1;
      if (at >= 0) shift = at - (prev.length - lastLine.length);
    }
    log.value = next;
    if (document.activeElement === log) {
      const len = next.length;
      const start = Math.min(Math.max(selStart + shift, 0), len);
      const end = Math.min(Math.max(selEnd + shift, 0), len);
      log.setSelectionRange(start, end, selDir);
    }
  }
  log.scrollTop = follow ? log.scrollHeight : keptTop;
  $('cfg-path').textContent = 'Config: ' + (s.cfgPath || '');
  $('btn-start').disabled = s.running;
  $('btn-stop').disabled = !s.running;
}

// logPinnedToBottom reports whether the log box is scrolled to (or within a few
// pixels of) its end, i.e. whether the reader is following the live output.
function logPinnedToBottom(el) {
  return el.scrollHeight - el.scrollTop - el.clientHeight <= 8;
}

async function loadConfig() {
  const c = await (await fetch('/api/config')).json();
  $('addonDir').value = c.addonDir || '';
  $('savedVariablesFile').value = c.savedVariablesFile || '';
  $('defaultCwd').value = c.defaultCwd || '';
  $('tocInterface').value = c.tocInterface || '30300';
  $('maxInstances').value = c.maxInstances || 4;
  $('processName').value = (c.capture && c.capture.processName) || 'Wow';

  const llm = c.llm || {};
  $('provider').value = llm.provider || 'openai';
  $('baseURL').value = llm.baseURL || '';
  $('apiKey').value = llm.apiKey || '';
  $('model').value = llm.model || '';
  $('agentName').value = llm.agentName || 'api';
  $('maxTokens').value = llm.maxTokens || 2048;
  $('temperature').value = (llm.temperature != null) ? llm.temperature : 0.7;
  $('webSearch').checked = !!llm.webSearch;
  applyProviderPreset(false);

  const m = c.modes || {};
  const mw = m.whisper || {}, mp = m.party || {}, ms = m.say || {};
  $('whisperEnabled').checked = mw.enabled !== false;
  $('whisperReplyChance').value = (mw.replyChance != null) ? mw.replyChance : 100;
  $('whisperMinWords').value = (mw.minWords != null) ? mw.minWords : 4;
  $('whisperMaxWords').value = (mw.maxWords != null) ? mw.maxWords : 13;
  $('partyEnabled').checked = mp.enabled !== false;
  $('partyReplyChance').value = (mp.replyChance != null) ? mp.replyChance : 100;
  $('partyMinWords').value = (mp.minWords != null) ? mp.minWords : 4;
  $('partyMaxWords').value = (mp.maxWords != null) ? mp.maxWords : 13;
  $('sayEnabled').checked = ms.enabled !== false;
  $('sayReplyChance').value = (ms.replyChance != null) ? ms.replyChance : 100;
  $('sayCollectSeconds').value = (ms.collectSeconds != null) ? ms.collectSeconds : 10;
  $('sayMinWords').value = (ms.minWords != null) ? ms.minWords : 4;
  $('sayMaxWords').value = (ms.maxWords != null) ? ms.maxWords : 13;
  $('sayShortBurst').checked = !!ms.shortBurst;
  applyStyle('whisper', mw);
  applyStyle('party', mp);
  applyStyle('say', ms);

  const p = c.profile || {};
  $('profileAbout').value = p.about || '';
  $('profileInterests').value = p.interests || '';
  $('profileOpinions').value = p.opinions || '';

  const enf = c.enforce || {};
  $('enforceNoRepeat').checked = !!enf.noRepeat;
  $('repeatMaxPct').value = (enf.repeatMaxPct != null) ? enf.repeatMaxPct : 40;
  $('banned').value = enf.banned || '';
  $('skipLines').value = enf.skipLines || '';
  $('onViolation').value = enf.onViolation || 'retry';

  $('beliefs').value = c.beliefs || '';
  $('rules').value = c.rules || '';

  $('debug').checked = !!c.debug;
}

$('settings').onsubmit = async (e) => {
  e.preventDefault();
  const cur = await (await fetch('/api/config')).json();
  cur.addonDir = $('addonDir').value.trim();
  cur.inboxFile = cur.addonDir ? cur.addonDir.replace(/[\\/]+$/, '') + '\\WoWAI\\Inbox.lua' : '';
  cur.savedVariablesFile = $('savedVariablesFile').value.trim();
  cur.defaultCwd = $('defaultCwd').value.trim();
  cur.tocInterface = $('tocInterface').value.trim() || '30300';
  cur.maxInstances = num('maxInstances', 4) || 4;
  cur.capture = cur.capture || {};
  cur.capture.enabled = true;
  cur.capture.processName = $('processName').value.trim() || 'Wow';

  cur.llm = cur.llm || {};
  cur.llm.provider = $('provider').value;
  cur.llm.baseURL = $('baseURL').value.trim();
  cur.llm.apiKey = $('apiKey').value;
  cur.llm.model = $('model').value.trim();
  cur.llm.agentName = $('agentName').value.trim() || 'api';
  cur.llm.maxTokens = num('maxTokens', 2048) || 2048;
  cur.llm.temperature = num('temperature', 0.7);
  cur.llm.webSearch = $('webSearch').checked;

  cur.modes = {
    whisper: Object.assign({
      enabled: $('whisperEnabled').checked,
      replyChance: num('whisperReplyChance', 100),
      minWords: num('whisperMinWords', 4),
      maxWords: num('whisperMaxWords', 13),
    }, readStyle('whisper')),
    party:   Object.assign({
      enabled: $('partyEnabled').checked,
      replyChance: num('partyReplyChance', 100),
      minWords: num('partyMinWords', 4),
      maxWords: num('partyMaxWords', 13),
    }, readStyle('party')),
    say: Object.assign({
      enabled: $('sayEnabled').checked,
      replyChance: num('sayReplyChance', 100),
      collectSeconds: num('sayCollectSeconds', 10),
      minWords: num('sayMinWords', 4),
      maxWords: num('sayMaxWords', 13),
      shortBurst: $('sayShortBurst').checked,
    }, readStyle('say')),
  };

  cur.debug = $('debug').checked;

  cur.profile = {
    about: $('profileAbout').value.trim(),
    interests: $('profileInterests').value.trim(),
    opinions: $('profileOpinions').value.trim(),
  };

  cur.enforce = {
    noRepeat: $('enforceNoRepeat').checked,
    repeatMaxPct: num('repeatMaxPct', 40),
    banned: $('banned').value,
    skipLines: $('skipLines').value,
    onViolation: $('onViolation').value,
  };

  cur.beliefs = $('beliefs').value;
  cur.rules = $('rules').value;

  const res = await fetch('/api/config', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(cur),
  });
  const note = $('save-note');
  if (!res.ok) {
    note.textContent = 'save failed: ' + (await res.text());
  } else {
    note.textContent = 'saved';
    setTimeout(() => { note.textContent = ''; }, 2000);
  }
  await refresh();
};

$('btn-start').onclick = async () => {
  const res = await fetch('/api/start', {method:'POST'});
  if (!res.ok) alert(await res.text());
  await refresh();
};
$('btn-stop').onclick = async () => { await fetch('/api/stop', {method:'POST'}); await refresh(); };
$('btn-slots').onclick = async () => {
  const res = await fetch('/api/install-slots', {method:'POST'});
  if (!res.ok) alert(await res.text());
  await refresh();
};
$('btn-probe').onclick = async () => {
  const res = await fetch('/api/probe', {method:'POST'});
  const body = await res.text();
  if (!res.ok) {
    alert('Probe failed: ' + body);
  } else {
    try {
      const j = JSON.parse(body);
      if (j.error) alert(j.error);
      else if (!j.windows || !j.windows.length) alert('No WoW windows found for process "' + (j.processName||'?') + '"');
      else {
        const lines = j.windows.map(w =>
          'i' + w.instance + ' clientOrigin=(' + w.clientScreenX + ',' + w.clientScreenY + ') → ' + w.decode +
          (w.imagePath ? '\n  saved ' + w.imagePath : '')
        );
        alert((j.note ? j.note + '\n\n' : '') + lines.join('\n'));
      }
    } catch (_) {}
  }
  await refresh();
};
// injectNow is shared by the Inject button and Enter in the text box, so the two
// paths can never send different bodies.
const injectNow = async () => {
  const text = $('inject-text').value.trim();
  if (!text) return;
  const res = await fetch('/api/inject', {
    method: 'POST',
    headers: {'Content-Type':'application/json'},
    body: JSON.stringify({
      text,
      mode: $('inject-mode').value,
      from: $('inject-from').value.trim(),
      self: $('inject-self').value.trim(),
    }),
  });
  if (!res.ok) {
    alert('Inject failed: ' + (await res.text()));
    await refresh();
    return;
  }
  $('inject-text').value = '';
  await refresh();
};
$('btn-inject').onclick = injectNow;
$('inject-text').addEventListener('keydown', e => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    injectNow();
  }
});

// Ctrl/Cmd+A inside the log selects the log, not the whole page. A focused
// textarea already does this, but keeping it explicit also covers WebView hosts
// that hand the shortcut to the page first.
$('log').addEventListener('keydown', e => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
    e.preventDefault();
    $('log').select();
  }
});

(async () => {
  await fillStyleSelects();
  await loadConfig();
  refresh();
  setInterval(refresh, 1500);
})();
</script>
</body>
</html>
`))
