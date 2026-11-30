package protocol

import "strings"

// Enforce is the machine-checkable half of a mode's rules. The free-text Rules box
// is a request to the model and can be ignored; these checks run in the bridge after
// the reply comes back, so a violation can be caught and acted on.
//
// It only covers what a computer can verify:
//   - SkipLines: incoming lines that must never get a reply (exact enforcement, the
//     model is not called at all).
//   - Banned: words/phrases that must not appear in a reply.
//   - NoRepeat: the reply must not recycle the incoming line's content words.
//
// Anything subjective ("be creative", "act superior") stays in the Rules box.
type Enforce struct {
	NoRepeat     bool
	RepeatMaxPct int      // 0..100: how much of the reply may reuse input content words
	Banned       []string // case-insensitive substrings; empty entries ignored
	SkipLines    []string // case-insensitive substrings of incoming lines
	OnViolation  string   // "retry" (default), "drop" or "speak"
}

// Violation actions.
const (
	ViolationRetry = "retry"
	ViolationDrop  = "drop"
	ViolationSpeak = "speak"
)

// Enabled reports whether any check is configured.
func (e Enforce) Enabled() bool {
	return e.NoRepeat || len(e.Banned) > 0 || len(e.SkipLines) > 0
}

// Action normalises OnViolation, defaulting to a single retry.
func (e Enforce) Action() string {
	switch strings.ToLower(strings.TrimSpace(e.OnViolation)) {
	case ViolationDrop:
		return ViolationDrop
	case ViolationSpeak:
		return ViolationSpeak
	default:
		return ViolationRetry
	}
}

// Skip reports whether an incoming line matches one of the skip phrases, and which.
func (e Enforce) Skip(line string) (string, bool) {
	low := strings.ToLower(line)
	for _, p := range e.SkipLines {
		if p = strings.TrimSpace(p); p != "" && strings.Contains(low, strings.ToLower(p)) {
			return p, true
		}
	}
	return "", false
}

// Check returns "" when the reply passes, or a short human-readable reason when it
// violates a rule. reason is used both for the debug log and for the retry prompt.
func (e Enforce) Check(reply, incoming string) string {
	low := strings.ToLower(reply)
	for _, b := range e.Banned {
		if b = strings.TrimSpace(b); b != "" && strings.Contains(low, strings.ToLower(b)) {
			return `contains the banned phrase "` + b + `"`
		}
	}
	if e.NoRepeat {
		replyWords := contentWords(reply)
		if len(replyWords) > 0 {
			incomingWords := map[string]bool{}
			for _, w := range contentWords(incoming) {
				incomingWords[w] = true
			}
			reused := 0
			var sample []string
			for _, w := range replyWords {
				if incomingWords[w] {
					reused++
					if len(sample) < 3 {
						sample = append(sample, w)
					}
				}
			}
			pct := reused * 100 / len(replyWords)
			if pct > e.RepeatMaxPct {
				return `reuses the player's words (` + strings.Join(sample, ", ") + `)`
			}
		}
	}
	return ""
}

// contentWords returns the meaningful words of s, lowercased and de-duplicated in
// order: letters/digits only, length > 2, without common function words.
func contentWords(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '\''
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.ReplaceAll(f, "'", "")
		if len(f) < 3 || stopWords[f] || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// stopWords are ignored by the repetition check so ordinary glue words don't count
// as "reusing the player's words".
var stopWords = map[string]bool{
	"and": true, "are": true, "but": true, "can": true, "could": true, "did": true,
	"does": true, "dont": true, "for": true, "from": true, "get": true, "got": true,
	"had": true, "has": true, "have": true, "her": true, "him": true, "his": true,
	"how": true, "im": true, "into": true, "its": true, "just": true, "like": true,
	"not": true, "now": true, "one": true, "our": true, "out": true, "she": true,
	"should": true, "tell": true, "than": true, "that": true, "the": true, "their": true,
	"them": true, "then": true, "there": true, "these": true, "they": true, "thing": true,
	"think": true, "this": true, "those": true, "too": true, "was": true, "way": true,
	"were": true, "what": true, "when": true, "where": true, "who": true, "why": true,
	"will": true, "with": true, "would": true, "you": true, "your": true, "youre": true,
}
