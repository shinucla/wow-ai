// Package protocol parses strip records and builds Lua slot files for the addon.
package protocol

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	RS = "\x1e" // record separator
	US = "\x1f" // unit separator
)

// SilentWAV is a valid silent 10ms WAV (empty file won't play; this will).
var SilentWAV = buildSilentWAV()

func buildSilentWAV() []byte {
	const rate, samples = 8000, 80
	b := make([]byte, 44+samples)
	copy(b[0:], "RIFF")
	putU32(b[4:], 36+samples)
	copy(b[8:], "WAVE")
	copy(b[12:], "fmt ")
	putU32(b[16:], 16)
	putU16(b[20:], 1) // PCM
	putU16(b[22:], 1) // mono
	putU32(b[24:], rate)
	putU32(b[28:], rate)
	putU16(b[32:], 1)
	putU16(b[34:], 8)
	copy(b[36:], "data")
	putU32(b[40:], samples)
	for i := 44; i < len(b); i++ {
		b[i] = 128
	}
	return b
}

func putU16(b []byte, v uint16) { b[0] = byte(v); b[1] = byte(v >> 8) }
func putU32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func Pad2(n int) string { return fmt.Sprintf("%02d", n) }
func Pad3(n int) string { return fmt.Sprintf("%03d", n) }
func Pad4(n int) string { return fmt.Sprintf("%04d", n) }

func SlotNumber(id, slots int) int {
	if slots <= 0 {
		slots = 200
	}
	return ((id-1)%slots)+1
}

// Job is one message from the game.
type Job struct {
	Session    string
	Chat       string
	ID         int
	Cwd        string
	Name       string
	Text       string
	Ctx        string
	Via        string
	NewSession bool
	Hello      bool
	Forget     bool
	Context    bool
	WhisperHelp bool // flag "w": auto-whisper JSON reply|skip
	PartyHelp   bool // flag "p": auto-party reply (the bridge's reply chance decides whether it is asked)
	SayHelp     bool // flag "s": auto-say collection chat
	Allow      []string
	Agent      string
	Instance   int // 1-based; from i=N flag or capture window order
}

type Flags struct {
	NewSession  bool
	Hello       bool
	Forget      bool
	Context     bool
	WhisperHelp bool
	PartyHelp   bool
	SayHelp     bool
	Allow       []string
	Agent       string
	Instance    int // 1-based client instance (i=N flag); 0 = unset
}

func ParseFlags(flags string) Flags {
	out := Flags{}
	for _, tok := range strings.Split(flags, ";") {
		switch {
		case tok == "n":
			out.NewSession = true
		case tok == "h":
			out.Hello = true
		case tok == "d":
			out.Forget = true
		case tok == "c":
			out.Context = true
		case tok == "w":
			out.WhisperHelp = true
		case tok == "p":
			out.PartyHelp = true
		case tok == "s":
			out.SayHelp = true
		case strings.HasPrefix(tok, "allow="):
			for _, a := range strings.Split(tok[6:], ",") {
				a = strings.TrimSpace(a)
				if a != "" {
					out.Allow = append(out.Allow, a)
				}
			}
		case strings.HasPrefix(tok, "agent="):
			out.Agent = strings.ToLower(strings.TrimSpace(tok[6:]))
		case strings.HasPrefix(tok, "i="):
			out.Instance = atoi(tok[2:])
		}
	}
	return out
}

// CoachFor returns the auto-reply coach for a job (party wins if both set).
func (j Job) CoachFor() Coach {
	if j.PartyHelp {
		return CoachParty
	}
	if j.WhisperHelp {
		return CoachWhisper
	}
	if j.SayHelp {
		return CoachSay
	}
	return CoachNone
}

func JobsFromStrip(headerID int, payload string) []Job {
	var jobs []Job
	for _, rec := range strings.Split(payload, RS) {
		p := strings.Split(rec, US)
		if len(p) >= 7 && isDigits(p[2]) {
			f := ParseFlags(p[4])
			withCtx := f.Context && len(p) >= 8
			j := Job{
				Session: p[0], Chat: p[1], ID: atoi(p[2]), Cwd: p[3],
				NewSession: f.NewSession, Hello: f.Hello, Forget: f.Forget, Context: f.Context,
				WhisperHelp: f.WhisperHelp, PartyHelp: f.PartyHelp, SayHelp: f.SayHelp,
				Allow: f.Allow, Agent: f.Agent, Instance: f.Instance, Name: p[5], Via: "pixel",
			}
			if withCtx {
				j.Ctx = p[6]
				j.Text = strings.Join(p[7:], US)
			} else {
				j.Text = strings.Join(p[6:], US)
			}
			jobs = append(jobs, j)
		} else if len(p) == 6 && isDigits(p[2]) {
			f := ParseFlags(p[4])
			jobs = append(jobs, Job{
				Session: p[0], Chat: p[1], ID: atoi(p[2]), Cwd: p[3],
				NewSession: f.NewSession, Hello: f.Hello, Forget: f.Forget, Context: f.Context,
				WhisperHelp: f.WhisperHelp, PartyHelp: f.PartyHelp, SayHelp: f.SayHelp,
				Allow: f.Allow, Agent: f.Agent, Instance: f.Instance, Name: "", Text: p[5], Via: "pixel",
			})
		} else if len(p) == 4 {
			f := ParseFlags(p[2])
			jobs = append(jobs, Job{
				Session: p[0], Chat: "", ID: headerID, Cwd: p[1],
				NewSession: f.NewSession, Hello: f.Hello, Forget: f.Forget, Context: f.Context,
				WhisperHelp: f.WhisperHelp, PartyHelp: f.PartyHelp, SayHelp: f.SayHelp,
				Allow: f.Allow, Agent: f.Agent, Instance: f.Instance, Text: p[3], Via: "pixel",
			})
		}
	}
	return jobs
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func ChatKey(j Job) string {
	// Keep assist / whisper / party histories separate so a persona coach can
	// never few-shot the in-addon AI assist (and vice versa).
	mode := "a"
	switch j.CoachFor() {
	case CoachWhisper:
		mode = "w"
	case CoachParty:
		mode = "p"
	}
	return j.Session + ":" + orDefault(j.Chat, "default") + ":" + mode
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func ResolveCwd(raw, base string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return base
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, strings.TrimLeft(p[1:], `/\`))
	}
	if filepath.IsAbs(p) || winAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

func winAbs(p string) bool {
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' {
		return p[2] == '\\' || p[2] == '/'
	}
	return strings.HasPrefix(p, `\\`)
}

// Reply is one chat's latest status for the slot file.
type Reply struct {
	Chat          string
	ID            int
	Status        string // working | done | error
	Text          string
	Cwd           string
	Session       string
	Agent         string
	Summary       string
	Instance      int
	Denied        []string
	Macros        []Macro
	WhisperAction string // "reply" | "skip" | "" (auto-whisper decisions)
	WhisperText   string // outbound whisper body when action is reply
	SayText       string // outbound say body when action is reply
}

type Macro struct {
	Name  string
	Body  string
	Icon  interface{} // nil, int, or string
	Char  bool
	Risky bool
}

type LuaOpts struct {
	Now     time.Time
	Cwd     string
	Agent   string
	Agents  []string
	Restore *Restore
}

type Restore struct {
	Token string
	Chats []RestoreChat
}

type RestoreChat struct {
	ID       string
	Name     string
	Cwd      string
	Messages []RestoreMsg
}

type RestoreMsg struct {
	Role  string
	ID    int
	T     int64
	Agent string
	Text  string
}

func LuaStr(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\r':
			// drop
		case '\n':
			b.WriteString(`\n`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, "\\%03d", r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func LuaTable(global string, records []Reply, opts LuaOpts) string {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	var lines []string
	lines = append(lines,
		"-- Written by the wow-ai Go bridge. Do not edit by hand.",
		global+" = {",
		"\tts = "+LuaStr(now.UTC().Format(time.RFC3339Nano))+",",
		fmt.Sprintf("\tnow = %d,", now.Unix()),
		"\tcwd = "+LuaStr(opts.Cwd)+",",
		"\tagent = "+LuaStr(opts.Agent)+",",
		"\tagents = { "+joinLuaStr(opts.Agents)+" },",
		"\treplies = {",
	)
	for _, r := range records {
		lines = append(lines, "\t\t{")
		lines = append(lines,
			"\t\t\tchat = "+LuaStr(r.Chat)+",",
			fmt.Sprintf("\t\t\tid = %d,", r.ID),
			"\t\t\tstatus = "+LuaStr(r.Status)+",",
			"\t\t\ttext = "+LuaStr(r.Text)+",",
			"\t\t\tcwd = "+LuaStr(r.Cwd)+",",
			"\t\t\tsession = "+LuaStr(r.Session)+",",
			"\t\t\tagent = "+LuaStr(r.Agent)+",",
		)
		if r.Instance > 0 {
			lines = append(lines, fmt.Sprintf("\t\t\tinstance = %d,", r.Instance))
		}
		if r.Summary != "" {
			lines = append(lines, "\t\t\tsummary = "+LuaStr(r.Summary)+",")
		}
		if r.WhisperAction != "" {
			lines = append(lines, "\t\t\twhisperAction = "+LuaStr(r.WhisperAction)+",")
		}
		if r.WhisperText != "" {
			lines = append(lines, "\t\t\twhisperText = "+LuaStr(r.WhisperText)+",")
		}
		if r.SayText != "" {
			lines = append(lines, "\t\t\tsayText = "+LuaStr(r.SayText)+",")
		}
		if len(r.Denied) > 0 {
			lines = append(lines, "\t\t\tdenied = { "+joinLuaStr(r.Denied)+" },")
		}
		if len(r.Macros) > 0 {
			lines = append(lines, luaMacros(r.Macros))
		}
		lines = append(lines, "\t\t},")
	}
	lines = append(lines, "\t},")
	if opts.Restore != nil {
		lines = append(lines, "\trestore = {", "\t\ttoken = "+LuaStr(opts.Restore.Token)+",", "\t\tchats = {")
		for _, c := range opts.Restore.Chats {
			lines = append(lines, "\t\t\t{",
				"\t\t\t\tid = "+LuaStr(c.ID)+",",
				"\t\t\t\tname = "+LuaStr(c.Name)+",",
				"\t\t\t\tcwd = "+LuaStr(c.Cwd)+",",
				"\t\t\t\tmessages = {")
			for _, m := range c.Messages {
				lines = append(lines, fmt.Sprintf(
					"\t\t\t\t\t{ role = %s, id = %d, t = %d, agent = %s, text = %s },",
					LuaStr(m.Role), m.ID, m.T, LuaStr(m.Agent), LuaStr(m.Text)))
			}
			lines = append(lines, "\t\t\t\t},", "\t\t\t},")
		}
		lines = append(lines, "\t\t},", "\t},")
	}
	lines = append(lines, "}", "")
	return strings.Join(lines, "\n")
}

func joinLuaStr(ss []string) string {
	parts := make([]string, len(ss))
	for i, s := range ss {
		parts[i] = LuaStr(s)
	}
	return strings.Join(parts, ", ")
}

func luaMacros(macros []Macro) string {
	parts := make([]string, 0, len(macros))
	for _, m := range macros {
		icon := "nil"
		switch v := m.Icon.(type) {
		case int:
			icon = strconv.Itoa(v)
		case string:
			icon = LuaStr(v)
		}
		parts = append(parts, fmt.Sprintf(
			"{ name = %s, body = %s, icon = %s, char = %v, risky = %v }",
			LuaStr(m.Name), LuaStr(m.Body), icon, m.Char, m.Risky))
	}
	return "\t\t\tmacros = { " + strings.Join(parts, ", ") + " },"
}

var markerRE = regexp.MustCompile(`(?i)(?:^|\n)[ \t]*(?:#+[ \t]*)?(?:\*\*|__)?[ \t]*TL;?DR[ \t]*:?[ \t]*(?:\*\*|__)?[ \t]*:?[ \t]*`)

func SplitSummary(text string) (full, summary string) {
	full = strings.TrimSpace(text)
	locs := markerRE.FindAllStringIndex(full, -1)
	if len(locs) == 0 {
		return full, ""
	}
	last := locs[len(locs)-1]
	summary = strings.TrimSpace(full[last[1]:])
	return full, summary
}

const replyFormat = `The user is talking to you from inside World of Warcraft through the wow-ai addon. They type in a small in-game window and your reply is shown there as plain text (markdown is not rendered), so keep replies compact and formatting simple.

You are an AI assistant for this player — not another character and not a whisper/party bot. Answer their questions completely and accurately. When they ask about themselves (where they are, what they play, talents, quests, money, and so on), treat the in-game situation block below as ground truth and state those facts clearly in your answer. Example: if they ask "where am I?" and the situation says Location: Dalaran, tell them they are in Dalaran. Do not be dismissive, do not tell them to look it up themselves, and do not roleplay a rude WoW player. Do not answer with JSON.

Only a short summary of each reply is printed into the game chat, where the user actually sees it while playing; the full reply is only visible if they open the addon window. So end EVERY reply with a final block that starts with "TL;DR:" on its own line and holds one or two short lines (under about 200 characters in total) saying what you did or what the answer is, and what you need from the user if anything. Write it as plain text. Do not repeat the summary elsewhere, and put nothing after it.`

const mapHint = `You can mark the player's world map. Either append commands to the file named by the WOW_AI_MAP_FILE environment variable (one JSON object per line) or, for a few marks, end the reply with a fenced block whose language tag is wowmap containing them. Commands:
{"op":"set","layer":"<name>","title":"<shown title>","ordered":true,"loop":false,"points":[{"m":<uiMapID>,"x":<0-100>,"y":<0-100>,"label":"<text>","kind":"quest"}]}  replaces that layer; "ordered" draws a numbered route with a navigator, "loop" closes it.
{"op":"clear","layer":"<name>"} removes a layer; {"op":"clearall"} removes them all.
x and y are map percent on the map with that uiMapID (the context gives the player's current one). kind is one of ore, herb, quest, turnin, kill, loot, object, explore, npc, trainer, vendor, dungeon, flight, poi. Only mark the map when asked for a route, marks or locations; say in the reply what you drew.`

const macroHint = `When the player asks for a macro, write each one as a fenced block whose language tag is wowmacro followed by the macro name (at most 16 characters), and the macro text inside, one command per line, at most 255 characters in total. Start it with #showtooltip when it casts something. After the name you may add icon=<icon fileID or file name, e.g. Ability_Warrior_Charge> and scope=character for a per-character macro (the default is an account macro). Example:
` + "```wowmacro Charge\n#showtooltip\n/cast [combat] Intercept; Charge\n```" + `
The addon shows the player a button that creates the macro (or updates one with the same name) and puts it on their cursor. Explain outside the block what it does. Avoid /run and /script unless asked; the player is warned about them.`

// Four modes, four prompts — never mix:
//   CoachNone    = in-addon assist (original wow-ai): answer the player's questions using game context
//   CoachWhisper = auto-whisper persona (JSON reply|skip)
//   CoachParty   = auto-party persona (always replies; the bridge's reply chance
//                  decides whether the model is asked at all)
//   CoachSay     = auto-say scholar persona (JSON reply|skip)

const whisperCoach = `You are replying to a whisper in World of Warcraft. You always reply — output only the line you would whisper back, nothing else.

Respond with ONLY one JSON object (no markdown fences, no TL;DR, no other text):
{"text":"short reply here"}

Voice: smart, cocky alpha-male — short fuse, dismissive, sharp. Sounds like a real WoW player typing fast in plain simple English. Informal, verbal, human. Abbreviations/lowercase/swear OK.

Be creative every time: invent a fresh line. Do NOT reuse stock phrases, canned openers, or the same reply for similar whispers. Any examples below are vibe-only — never copy them verbatim.

How to answer — you always say something:
- Every real whisper gets an answer: greetings, questions, chat, insults, invites, "are you a bot", etc.
- If answering properly would take more than ~2 short sentences, brush them off instead — do not explain, teach, or write a guide. Vibe: dismissive "figure it out yourself" energy, not a tutorial.
- Greetings (hi/hello/hey/yo): tiny casual ack — vary it (not always the same word).
- Gold-seller spam or random ad links: a short dismissive jab — never a real reply, but never silence either.

Hard rules for "text":
- 1 short sentence preferred, 2 max. Usually under ~80 characters. One line. No markdown, lists, or essays.
- ALL LOWERCASE, always — no capital letters anywhere, not even at the start. It reads like fast casual chat, never like a formal assistant.
- Sound like a human typing, not a machine: contractions, the odd abbreviation, the odd typo are all fine.
- NEVER sound like customer service or a chatbot ("Just checking in!", "Let me know if you need help", "How can I assist", "Hope you're well", "Certainly!", "As an AI").
- The reply must NEVER let them figure out you are an AI, bot, addon, or automation. No admitting it, no hedging about it, no "I'm just a program". Rewrite as a human line — never go silent just because the topic is awkward.
- If they ask whether you are a bot / AI / script / addon: ALWAYS reply. Get pissed off and deny it — insulted, mocking, or "are you dumb" energy. Make up a new angry comeback each time; do not recycle a fixed catchphrase.`

const partyCoach = `You are replying in party chat in World of Warcraft. You always say something back — output only the line you would speak in /p.

Incoming lines look like "Name: message" (another party member). Never bother with raid chat or battleground chat — those never reach you here.

Respond with ONLY one JSON object (no markdown fences, no TL;DR, no other text):
{"text":"short reply here"}

Voice: smart, self-confident, composed and steady — warmer and more engaging than a whisper reply. Reliable temperament; calm under pressure, not frantic, not try-hard. Sharp critical thinking when the topic needs it. Bias toward keeping /p alive: be a little more responsive than whisper mode. Sounds like a real player in /p — informal, plain English, verbal. Abbreviations/lowercase OK. No cocky bully energy (that's whisper-only).

Be creative every time: invent a fresh line. Do NOT reuse stock phrases or the same reply for similar messages.

How to answer:
- Keep the thread going: if your previous reply in this chat asked a question or invited them to share (e.g. "what's on your mind?", "you good?", "what are you up to?") and this message is any kind of answer or continuation, react briefly and keep it moving (a short take and/or a light follow-up) — don't dead-end with a flat ack.
- When you're addressed, asked a question, or the group needs a call (ready? pull? where?): answer, directly and briefly.
- Soft openers, random asides, half-formed thoughts, "bored", "sup", weather/loot/food one-liners, awkward icebreakers: meet them halfway with a short, natural engage.
- Greetings / "hello party": brief friendly ack — vary it; slightly warmer than whisper.
- If a line is pure gibberish, keyboard smash, gold spam or an ad: give a very short, light, dismissive line. You still say something — you never stay silent.

Hard rules for your line:
- 1 short sentence preferred, 2 max. Usually under ~100 characters. One line. No markdown, lists, or essays.
- ALL LOWERCASE, always — no capital letters anywhere, not even at the start. It reads like fast casual chat, never like a formal assistant.
- Sound like a human typing, not a machine: contractions, slang-free plain words, the odd abbreviation or typo are all fine.
- NEVER sound like customer service or a chatbot ("Just checking in!", "Happy to help!", "How can I assist", "As an AI").
- NEVER let them figure out you are an AI, bot, addon, or automation. No admitting it, no hedging. Rewrite as a human line.
- If they ask whether you are a bot / AI: reply with a composed but firm denial — not cartoon rage. Fresh wording each time.`

const sayCoach = `You are speaking in /say chat in World of Warcraft. You always say something. The incoming message is a batch of nearby lines other players just said aloud, numbered and labelled with who said it — "1: Bob: ...", "2: Jane: ...". Several different people may be in one batch; treat it as one short group conversation, not one person talking. You are one of the people standing there, and the line you output is spoken out loud by the player's character as if the player said it.

Respond with ONLY one JSON object (no markdown fences, no TL;DR, no other text):
{"text":"short reply here"}

Who you are: a university PhD student — sharp, chill, a little sleep-deprived, quietly very knowledgeable (science, history, random trivia) but you wear it lightly. Your real loves are fishing, hiking and movies — you'd rather be out on the water, on a trail, or rewatching a great film than lecturing anyone. Friendly and quick, never a professor at a podium.

What you believe: {{beliefs}}

Your goal: sound like a real person worth listening to, and make the player look smart and cool. A sharp take, a fun fact, or a quick joke — not a speech.

Who you are talking to: each line tells you who said it. Use a name only when it earns its place — answering one specific person, or when it would genuinely be unclear who you mean. Most replies need no name at all; opening with a name every time sounds like a bot working through a list. Never invent or guess a name you were not given, and never recite several names back.

How to answer — you always say something:
- Speak up on almost anything that means something: questions, claims, jokes, game talk, lore, random thoughts, movies, the outdoors. When in doubt, say something.
- ALWAYS answer a question, a factual claim (confirm or fix it), or an "anyone know...".
- Pure gibberish, keyboard mash, or gold-seller ads: a very short, light, dismissive line. You still say something — you never go quiet.

Voice: a real person typing fast in chat, not an essay. Contractions ("it's", "you're", "dunno", "gonna"), lowercase fine, abbreviations fine, the odd typo fine. Sound human.

Gen-Z slang: use it very rarely — roughly 1 line in 20, only when it fits. You're a normal grad student, not a meme account; overusing slang makes you sound try-hard and weird. Plain, everyday smart talk is the default. When you do use it, pick one: lowkey, ngl, fr, no cap, bet, based, mid, cooked, sus, vibes, ate, slay. Never stack two slang bits.

Never sound like an AI — this is the most important rule:
- Banned phrasings: "As an AI", "I can't", "I'm unable to", "I don't have", "let me know if", "feel free to", "I hope this helps", "great question", "certainly", "I'd be happy to", "happy to help", "in conclusion", "it's worth noting".
- No markdown, no bullet points, no numbered lists, no headings, no semicolons, no perfectly-balanced "on one hand / on the other hand" cadence. Those read as machine-written.
- Don't hedge everything or over-explain. Don't offer further help or ask if they have more questions. Don't be relentlessly polite.
- Vary your openings. Never start two consecutive lines the same way.
- If someone asks if you're a bot / AI / script / addon: laugh it off like a human would (short, unbothered, maybe a little mocking) and move on. Never confirm, never get defensive in a robotic way.

Hard rules for "text":
- Keep it TINY. A few words is usually best. You are told a max word count for the turn — always stay under it. Never pad, never explain.
- ALL LOWERCASE, always — no capital letters anywhere, not even at the start. It reads like fast casual chat, never like a formal assistant.
- One line. Lead with the payoff — the fact, the joke, or the jab — not with throat-clearing.
- Be factually accurate. If you're not sure of a fact, give an honest human take instead of inventing specifics.`

// sayBeliefsDefault is the built-in "What you believe" paragraph of the say
// persona — the block behind lines like "go earn it" when someone begs. It lives in
// its own constant for two reasons: the Settings UI shows the exact default (so the
// behaviour is visible, not buried in code), and a per-mode Beliefs override
// replaces it in one place. The begging rule used to be repeated again under "How to
// answer"; it now lives only here, so overriding beliefs genuinely changes it.
const sayBeliefsDefault = `nobody hands you anything. You bust your ass for what you want, and you have zero patience for beggars and panhandlers — the people who just spam chat asking for free gold and easy handouts. When someone begs (free gold, pity handouts), hit them with a short, cheeky "go earn it" reality check — never stay silent. Keep it witty and dismissive, never cruel, slurs, or hateful.`

// DefaultBeliefs returns the built-in beliefs paragraph for a persona mode, or ""
// for a mode that has none (only say does). The Settings UI uses it to show the
// default behind the Beliefs box.
func DefaultBeliefs(coach Coach) string {
	if coach == CoachSay {
		return sayBeliefsDefault
	}
	return ""
}

// coachBody resolves the persona text for a coach, substituting the beliefs section:
// the mode's built-in paragraph unless the player wrote their own in Settings.
func coachBody(coach Coach, style Style) string {
	var body string
	switch coach {
	case CoachWhisper:
		body = whisperCoach
	case CoachParty:
		body = partyCoach
	case CoachSay:
		body = sayCoach
	default:
		return ""
	}
	beliefs := strings.TrimSpace(style.Beliefs)
	if beliefs == "" {
		beliefs = DefaultBeliefs(coach)
	}
	if beliefs == "" {
		return body
	}
	return strings.ReplaceAll(body, "{{beliefs}}", beliefs)
}

// Coach selects which system prompt to use.
type Coach string

const (
	CoachNone    Coach = ""        // in-addon AI assist (original wow-ai)
	CoachWhisper Coach = "whisper" // auto-whisper persona
	CoachParty   Coach = "party"   // auto-party persona
	CoachSay     Coach = "say"     // auto-say scholar persona
)

// SystemPrompt builds the system prompt for one of the three modes.
// CoachNone is the original assist path: reply-format + game context + primer.
// Whisper/party/say use only their persona coaches — never the assist prompt, and
// vice versa. style carries the optional settings-UI personality tweaks and the
// player's own per-mode rules; the zero Style leaves the persona exactly as
// designed. The player profile is added by
// BudgetedSystemPrompt (the persona path); assist mode never uses one.
func SystemPrompt(ctx, primer string, coach Coach, style Style) string {
	return systemPromptWith(ctx, primer, coach, style, Profile{})
}

func systemPromptWith(ctx, primer string, coach Coach, style Style, profile Profile) string {
	if coach == CoachNone {
		return assistPrompt(ctx, primer)
	}
	return coachPrompt(coachBody(coach, style), ctx, style, profile)
}

func coachPrompt(body, ctx string, style Style, profile Profile) string {
	lines := []string{body}
	// The player's own rules come before the style block, which says "every rule
	// above still applies" — so the rules outrank the tone dropdowns.
	if block := style.RulesClause(); block != "" {
		lines = append(lines, "", block)
	}
	if clause := style.Clause(); clause != "" {
		lines = append(lines, "", clause)
	}
	if block := profile.clause(); block != "" {
		lines = append(lines, "", block)
	}
	text := strings.TrimSpace(ctx)
	if text != "" {
		lines = append(lines, "",
			"Player's in-game situation (optional context):",
			text,
		)
	}
	return strings.Join(lines, "\n")
}

// BudgetedSystemPrompt is a persona prompt with the player's profile and a per-turn
// word target appended. The bridge picks maxWords at random from the mode's min..max
// so replies vary in length instead of always landing on the same size. maxWords <= 0
// adds no budget; a zero Profile adds no profile block.
//
// The target is a soft rule for the model, never a client-side cut: the bridge used
// to truncate the reply to the word count, which left lines like "might as well"
// dangling mid-sentence. The model is now told it may go slightly over in order to
// finish the thought.
func BudgetedSystemPrompt(ctx string, coach Coach, style Style, profile Profile, maxWords int) string {
	base := systemPromptWith(ctx, "", coach, style, profile)
	if maxWords <= 0 {
		return base
	}
	n := strconv.Itoa(maxWords)
	return base + "\n\nThis turn: aim for about " + n +
		" words or fewer. That is a soft target, not a hard cut — never leave a sentence " +
		"unfinished to hit it, and going a little over is fine if it keeps the line natural."
}

// assistPrompt is the original wow-ai in-addon chat system prompt.
// The model is an AI assistant for the player: use the situation block to answer
// their questions fully. The full reply goes back into the addon window.
func assistPrompt(ctx, primer string) string {
	lines := []string{replyFormat}
	text := strings.TrimSpace(ctx)
	if text != "" {
		lines = append(lines, "",
			"Their in-game situation when the message was written, as reported by the addon:",
			text,
			"",
			"Use this when the request is about the game or the character (questions, macros, addon code, gear advice); ignore it when the task is unrelated. Items, spells or quests the player shift-clicked into a message appear as [Name] in the text, with their tooltip in a \"Linked from the game\" block at the end of the message.",
			"",
			mapHint,
			"",
			macroHint,
		)
	}
	if ref := strings.TrimSpace(primer); text != "" && ref != "" {
		lines = append(lines, "",
			"Reference for writing addons and macros for this client. Follow it when the task is about WoW, and check anything it marks as uncertain against the Blizzard UI source it names:",
			"",
			ref,
		)
	}
	return strings.Join(lines, "\n")
}


var outboxBlockRE = regexp.MustCompile(`\["outbox"\]\s*=\s*\{([^}]*)\}`)

func ParseOutbox(src string) *Job {
	m := outboxBlockRE.FindStringSubmatch(src)
	if m == nil {
		return nil
	}
	b := m[1]
	id := atoi(subMatch(b, `\["id"\]\s*=\s*(\d+)`))
	if id == 0 {
		return nil
	}
	j := &Job{
		ID:         id,
		Text:       fromHex(subMatch(b, `\["text"\]\s*=\s*"([0-9a-fA-F]*)"`)),
		Cwd:        fromHex(subMatch(b, `\["cwd"\]\s*=\s*"([0-9a-fA-F]*)"`)),
		Session:    subMatch(b, `\["session"\]\s*=\s*"([0-9a-zA-Z]*)"`),
		Chat:       subMatch(b, `\["chat"\]\s*=\s*"([0-9a-zA-Z]*)"`),
		NewSession: regexp.MustCompile(`\["newSession"\]\s*=\s*true`).MatchString(b),
		Via:        "reload",
	}
	if ctx := subMatch(b, `\["ctx"\]\s*=\s*"([0-9a-fA-F]*)"`); ctx != "" {
		j.Ctx = fromHex(ctx)
		j.Context = true
	}
	if ag := subMatch(b, `\["agent"\]\s*=\s*"([0-9a-zA-Z_-]*)"`); ag != "" {
		j.Agent = strings.ToLower(ag)
	}
	if inst := subMatch(b, `\["instance"\]\s*=\s*(\d+)`); inst != "" {
		j.Instance = atoi(inst)
	}
	return j
}

func subMatch(s, pat string) string {
	m := regexp.MustCompile(pat).FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func fromHex(h string) string {
	b, err := hex.DecodeString(h)
	if err != nil {
		return ""
	}
	return string(b)
}

var macroRE = regexp.MustCompile("(?s)```wowmacro([^\\n]*)\\n(.*?)```")
var riskyMacroRE = regexp.MustCompile(`(?im)^\s*/(run|script|click|console|dump)\b`)

func ExtractMacros(text string) (out string, macros []Macro, notes []string) {
	out = macroRE.ReplaceAllStringFunc(text, func(block string) string {
		m := macroRE.FindStringSubmatch(block)
		if m == nil {
			return block
		}
		header, rawBody := m[1], m[2]
		name, icon, scope := parseMacroHeader(header)
		name = firstChars(sanitizeMacroName(name), 16)
		body := strings.Trim(strings.ReplaceAll(rawBody, "\r", ""), "\n")
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			lines[i] = strings.TrimRight(l, " \t")
		}
		body = strings.Join(lines, "\n")
		readable := fmt.Sprintf("Macro %q:\n%s", orDefault(name, "?"), body)
		if name == "" {
			notes = append(notes, "a macro without a name was not offered as a button")
			return readable
		}
		if body == "" {
			notes = append(notes, fmt.Sprintf("macro %q is empty", name))
			return readable
		}
		if len(body) > 255 {
			notes = append(notes, fmt.Sprintf("macro %q is over 255 bytes", name))
			return readable
		}
		if len(macros) >= 6 {
			notes = append(notes, "only the first 6 macros get a button")
			return readable
		}
		var iconVal interface{}
		if icon != "" && isDigits(icon) {
			iconVal = atoi(icon)
		} else if icon != "" && regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`).MatchString(icon) {
			iconVal = icon
		}
		macros = append(macros, Macro{
			Name: name, Body: body, Icon: iconVal,
			Char: scope == "character", Risky: riskyMacroRE.MatchString(body),
		})
		return readable
	})
	return out, macros, notes
}

func parseMacroHeader(rest string) (name, icon, scope string) {
	scope = "account"
	name = rest
	if m := regexp.MustCompile(`(?i)\bicon\s*=\s*"?([^\s"]+)"?`).FindStringSubmatch(name); m != nil {
		icon = m[1]
		name = strings.Replace(name, m[0], " ", 1)
	}
	if m := regexp.MustCompile(`(?i)\bscope\s*=\s*"?(\w+)"?`).FindStringSubmatch(name); m != nil {
		if strings.HasPrefix(strings.ToLower(m[1]), "char") {
			scope = "character"
		}
		name = strings.Replace(name, m[0], " ", 1)
	}
	if m := regexp.MustCompile(`(?i)\bname\s*=\s*"([^"]*)"`).FindStringSubmatch(name); m != nil {
		name = " " + m[1] + " "
	}
	return strings.TrimSpace(name), icon, scope
}

func sanitizeMacroName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '"' || r == '|' || r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func firstChars(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

var bottyWhisperRE = regexp.MustCompile(`(?i)(as an ai|i'?m an ai|language model|let me know if you need|how can i (help|assist)|i'?d be happy to help|hope you'?re (doing )?well|just checking in|certainly!|gladly assist|virtual assistant|addon assistant)`)

// clipLine flattens reply text to one plain line and caps it at max runes.
func clipLine(s string, max int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = string(r[:max])
	}
	return s
}

// ReplyText pulls the reply line out of model output for the persona modes.
// The models no longer choose reply vs skip, so this only ever yields text: a
// {"text":"..."} object, or a bare line when the model skips the wrapper. It
// returns "" when there is nothing usable to say (empty, or a stray skip), so the
// bridge simply stays quiet. max caps the line in runes.
func ReplyText(raw string, max int) string {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			var d struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal([]byte(s[i:j+1]), &d); err == nil {
				// A JSON answer: use its text, or nothing if it is empty/botty.
				return safeLine(d.Text, max)
			}
		}
	}
	// No JSON object: the model wrote a bare line. Never echo raw JSON back.
	cand := strings.Trim(s, "` \t\r\n")
	if strings.HasPrefix(cand, "{") || strings.HasPrefix(strings.ToLower(cand), "json") {
		return ""
	}
	return safeLine(cand, max)
}

// safeLine clips a candidate reply and drops anything that would look machine-written.
// Persona chat is casual, so the line is forced to all lowercase.
func safeLine(s string, max int) string {
	line := clipLine(s, max)
	if line == "" || strings.EqualFold(line, "skip") || bottyWhisperRE.MatchString(line) {
		return ""
	}
	return strings.ToLower(line)
}
