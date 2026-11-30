// Package autochat runs persona-prompt → LLM → reply text for the auto-reply modes.
// Used for whisper, party and say (and their short-circuit CLI clients). The models
// no longer decide reply vs skip: the bridge's reply chance decides whether a line
// is sent to the model at all, and when it is, the model always produces a line.
package autochat

import (
	"context"
	"fmt"
	"strings"

	"github.com/chelinho139/wow-ai/go-bridge/internal/llm"
	"github.com/chelinho139/wow-ai/go-bridge/internal/protocol"
)

// Chatter is satisfied by *llm.Client.
type Chatter interface {
	Chat(ctx context.Context, system, user string, history []llm.Message) (string, error)
}

// Result is one persona reply after the model responds.
type Result struct {
	Text  string // the line to speak; "" means the model produced nothing usable
	Raw   string
	Coach protocol.Coach
}

// Decide asks the LLM with the given persona coach and returns the line to speak.
// coach must be one of CoachWhisper, CoachParty or CoachSay — normal addon chat must
// not use this path. maxWords > 0 adds a per-turn word target to the prompt (the
// bridge picks it); it is a soft rule for the model, not a client-side cut, so a
// reply that runs slightly long is returned whole instead of chopped mid-sentence.
// profile is the player's "Myself" reference material.
// An empty Text means there was nothing usable to say, and the caller stays quiet.
func Decide(ctx context.Context, client Chatter, coach protocol.Coach, incoming, gameCtx string, history []llm.Message, maxWords int, style protocol.Style, profile protocol.Profile) (Result, error) {
	return decide(ctx, client, coach, incoming, gameCtx, history, maxWords, style, profile, "")
}

// DecideRetry is Decide plus one correction pass: the bridge's enforcement layer
// rejected previous for reason, so the system prompt says what went wrong and asks
// for a different line. Used at most once per turn, only when a check fires.
func DecideRetry(ctx context.Context, client Chatter, coach protocol.Coach, incoming, gameCtx string, history []llm.Message, maxWords int, style protocol.Style, profile protocol.Profile, previous, reason string) (Result, error) {
	note := "Correction: your previous line (" + strings.TrimSpace(previous) + ") was rejected because it " +
		reason + ". Write a different line that does not have that problem."
	return decide(ctx, client, coach, incoming, gameCtx, history, maxWords, style, profile, note)
}

func decide(ctx context.Context, client Chatter, coach protocol.Coach, incoming, gameCtx string, history []llm.Message, maxWords int, style protocol.Style, profile protocol.Profile, correction string) (Result, error) {
	switch coach {
	case protocol.CoachWhisper, protocol.CoachParty, protocol.CoachSay:
	default:
		return Result{}, fmt.Errorf("autochat.Decide: coach %q not allowed (whisper, party or say only)", coach)
	}
	sys := protocol.BudgetedSystemPrompt(gameCtx, coach, style, profile, maxWords)
	if correction != "" {
		sys += "\n\n" + correction
	}
	raw, err := client.Chat(ctx, sys, incoming, history)
	if err != nil {
		return Result{}, err
	}
	// 200 runes is a runaway-output guard (a /say line is capped at 255 characters
	// anyway), not a word budget: normal persona lines never come near it.
	text := protocol.ReplyText(raw, 200)
	return Result{Text: text, Raw: raw, Coach: coach}, nil
}
