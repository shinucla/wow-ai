# Go UI Bridge (Windows)

A Windows-native companion for the WoW AI addon. Same pixel-strip in / slot-file out protocol as the Node bridge, plus a local Settings UI for LLM API keys.

## What it does

1. Captures the top-left colored squares from the WoW window (GDI).
2. Decodes them into chat messages.
3. Calls an LLM API (OpenAI, Anthropic, or any OpenAI-compatible endpoint).
4. Writes replies into `WoWAI_S###` slot files and flips signal `.wav` files.
5. Opens a local Status + Settings page in your browser.

This bridge talks to **HTTP LLM APIs** (token in Settings). It does not launch the Claude/Codex CLIs — use the Node bridge for those.

## Whisper / party short-circuit testers

Same saved API key, coach prompt, and JSON parse as in-game auto-reply — no WoW window required:

```bash
cd go-bridge
make run-whisper                              # interactive (WSL picks Windows AppData config)
make run-whisper ARGS='are you an ai bot?'    # one-shot
make run-party                                # interactive party coach
make run-party ARGS='Bob: ready for pulls?'   # one-shot (Name: message)
```

## Multi-client (two 3.3.5a windows, one install)

One game folder means one shared `Interface\AddOns`. Isolation uses **instance numbers**:

1. In Settings set **Max game clients** (e.g. `2`) → Save → **Install slots** → fully restart both WoW windows.
2. Arrange windows left → right. The bridge labels them instance **1**, **2**, …
3. In the left client: `/wow-ai instance 1`
4. In the right client: `/wow-ai instance 2`
5. Start the bridge. Each client’s pixel strip is captured from its own window; replies and signal `.wav` files go under `WoWAI\i01\` / `WoWAI\i02\` and slot addons `WoWAI_I01_S###` / `WoWAI_I02_S###`.

A must not receive B’s replies: different slot trees and ack/sig paths, plus an `instance` field on each reply record.

## Build (on Windows)

```powershell
cd go-bridge
go test ./...
go build -o wow-ai-bridge.exe ./cmd/wow-ai-bridge
```

Cross-compile from Linux/WSL (capture only works when the exe runs on Windows):

```bash
cd go-bridge
GOOS=windows GOARCH=amd64 go build -o wow-ai-bridge.exe ./cmd/wow-ai-bridge
```

### Checking that your Rules box actually reaches the model

`go test ./...` uses a fake HTTP endpoint, so it proves the rules reach the prompt but
not that the model obeys them. For that there are opt-in end-to-end tests that make
real API calls with the key already saved in `config.json`:

```bash
cd go-bridge
WOW_AI_GO_CONFIG=/path/to/config.json \
  go test -tags e2e -run 'TestSay' -v ./internal/bridge
```

| Test | What it checks |
|------|----------------|
| `TestSayRulesChangeRealReplies` | One mock say batch, three samples with rules and three without: rules that force a final word (`aye`) and a form of address (`boss`) must show up only when the box is filled in. |
| `TestSayBeliefsOverrideChangesRealReplies` | The same gold-begging batch with an "earn it" Beliefs & facts setting (expects push-back) and with a generous override (expects an offer instead) — the shared Beliefs box is live, not decorative. |
| `TestSayRulesKeepLongConversationContinuous` | Eight continuous say batches through a real engine. Turns 4-6 ask about facts planted in turns 1-3, so a correct answer proves the whole conversation is sent, not just the current batch; it also counts re-greetings and repeated lines. |
| `TestSayHistoryWindowIsTheRealLimit` | Plants a fact, then asks 2 turns later (recalled) and 21 turns later (gone): `runSay` keeps the last 40 messages / 20 exchanges per instance, and that is the real ceiling on continuity. |

They cost a few dozen short calls and are skipped when `-short` is set or no key is
configured. Nothing in `config.json` is modified.

## First run

1. Copy the `addon/WoWAI` folder into your client's `Interface\AddOns\WoWAI` (or use your existing install).
2. Start `wow-ai-bridge.exe` — a browser tab opens.
3. Open **Settings**:
   - **AddOns folder** → e.g. `C:\Games\World of Warcraft - WOTLK 3.3.5a\Interface\AddOns`
   - **Process name** → usually `Wow` (no `.exe`) for 3.3.5a private servers
   - **TOC Interface** → `30300` for 3.3.5a
   - **Provider / API key / model**
   - **Beliefs & facts** (optional) → the character's views and facts, shared by whisper, party and say
   - **Master rules** (optional) → rules applied to every mode; each mode's own Rules are added, and win on conflict
4. Click **Save settings**, then **Install slots**, then fully quit and relaunch WoW.
5. Click **Start**. Enable the WoW AI addon in-game and send a message.

Config is saved under `%AppData%\wow-ai-bridge\config.json` (file mode restricted). Override with `-config path.json` or env `WOW_AI_GO_CONFIG`.

## Reply style and personas

Whisper, party and say personas are built from Settings → the mode tab → **Reply style**. Each dropdown is one trait (role, format, personality, education, characteristics, slang, how to answer, reply rules, and so on). Every option maps to prompt sentences, and the defaults reproduce the built-in persona exactly. Changing a dropdown swaps only that field's prompt block. Beliefs and hobbies are not per-mode dropdowns: use **LLM → Beliefs & facts** and **Myself → Interests & hobbies / Opinions & hot takes**, which are appended to every persona prompt. In say mode, the **Short burst** checkbox directly under Reply style enables pick-one-best-line behavior only when the collected batch contains a short burst: more than 3 say lines arriving within 1 second (counted after skip rules). It replaces the How to answer clause for that batch; on a normal batch the selected How to answer option runs unchanged. Off by default; saved as `modes.say.shortBurst` (the old `how_to_answer: pick_best` value migrates to it). The choices are saved under `modes.<mode>.style` in `config.json`; old `personality`/`education`/`characteristics`/`slang` keys are migrated into it on load. The persona definitions live in `internal/protocol/personas.go`.

## Web search (optional)

Settings → **LLM** → **Allow web search (tool calling)**. When enabled, the in-game assistant may call a `web_search` tool before it answers, so questions about current facts (stock prices, news, scores, patch notes) are looked up instead of guessed.

- The bridge searches DuckDuckGo's HTML endpoint (no API key), then reads the top result pages and keeps the text around quote-like numbers, so a price buried in a finance page is not lost.
- The model can search up to 4 times per reply, and the system prompt tells it to say plainly when it could not check rather than invent a number.
- Works on the OpenAI-compatible path (OpenAI, DeepSeek `deepseek-chat`) and on Anthropic models that support tool calling. `deepseek-reasoner` does not.
- Off by default: each search is an extra API round trip and a few seconds.
- All modes can use it: the in-game chat, and the whisper, party and say auto-replies. A turn that searches takes a few seconds longer; the spoken line is still one short message.

Try it in-game with something like *"what is nvidia trading at right now?"*.

## Flags

| Flag | Meaning |
|------|---------|
| (none) | Open browser UI |
| `-headless` | No UI; start capture immediately |
| `-install-slots` | Create slot pool + signal wavs, then exit |
| `-inject "hello"` | Fake an in-game message (needs API key) |
| `-config path` | Use that config file |

## Requirements

- Windows (for live capture)
- WoW windowed or borderless (not exclusive fullscreen)
- Addon already in `Interface\AddOns\WoWAI`
- An LLM API key

## Layout

```
go-bridge/
  cmd/wow-ai-bridge/     entrypoint + UI launch
  internal/codec/        pixel strip encode/decode
  internal/protocol/     strip records + Lua slot files
  internal/capture/      Windows GDI capture
  internal/llm/          OpenAI / Anthropic HTTP clients
  internal/publish/      slot writes + install-slots
  internal/signals/      ack/sig/act/presence wavs
  internal/bridge/       main loop
  internal/ui/           local Status + Settings web UI
  internal/config/       JSON settings
```
