package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/chelinho139/wow-ai/go-bridge/internal/config"
)

// Tool is one function the model may call while answering. Run receives the raw
// JSON arguments from the model and returns text that is fed back to it (truncated
// to keep a tool from flooding the context).
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
	Run         func(ctx context.Context, args string) (string, error)
}

// defaultToolRounds bounds the tool loop: model call → tool → model call, ...
const defaultToolRounds = 4

// maxToolResultChars caps one tool result before it goes back to the model.
const maxToolResultChars = 4000

type toolCall struct {
	ID   string
	Name string
	Args string
}

func findTool(tools []Tool, name string) *Tool {
	for i := range tools {
		if tools[i].Name == name {
			return &tools[i]
		}
	}
	return nil
}

// execTool runs one call and returns text for the model. Errors become tool output
// rather than failing the turn, so the model can tell the user what went wrong.
func execTool(ctx context.Context, tools []Tool, call toolCall) string {
	t := findTool(tools, call.Name)
	if t == nil {
		return `error: unknown tool "` + call.Name + `"`
	}
	args := strings.TrimSpace(call.Args)
	if args == "" {
		args = "{}"
	}
	out, err := t.Run(ctx, args)
	if err != nil {
		if out != "" {
			out += "\n\n"
		}
		return out + "error: " + err.Error()
	}
	if len(out) > maxToolResultChars {
		out = out[:maxToolResultChars] + "…"
	}
	return out
}

// ChatTools is Chat with tool calling. The model may ask for a tool; the bridge runs
// it and sends the result back, up to rounds model calls. With no tools it behaves
// exactly like Chat. force makes the first model call require a tool (tool_choice
// "required"/"any"), so a lookup question cannot come back as "let me check later".
func (c *Client) ChatTools(ctx context.Context, system, user string, history []Message, tools []Tool, rounds int, force bool) (string, error) {
	cfg := c.snapshot()
	if strings.TrimSpace(cfg.APIKey) == "" {
		return "", fmt.Errorf("API key is empty — set it in Settings")
	}
	if len(tools) == 0 {
		return c.Chat(ctx, system, user, history)
	}
	if rounds <= 0 {
		rounds = defaultToolRounds
	}
	if strings.EqualFold(cfg.Provider, "anthropic") {
		return c.chatToolsAnthropic(ctx, cfg, system, user, history, tools, rounds, force)
	}
	return c.chatToolsOpenAI(ctx, cfg, system, user, history, tools, rounds, force)
}

// --- OpenAI-compatible (also DeepSeek and openai-compatible endpoints) ---

type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type oaToolMessage struct {
	Role       string       `json:"role"`
	Content    string       `json:"content,omitempty"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaToolResponse struct {
	Choices []struct {
		Message struct {
			Content   string       `json:"content"`
			ToolCalls []oaToolCall `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) chatToolsOpenAI(ctx context.Context, cfg config.LLMConfig, system, user string, history []Message, tools []Tool, rounds int, force bool) (string, error) {
	msgs := make([]oaToolMessage, 0, len(history)+3)
	if system != "" {
		msgs = append(msgs, oaToolMessage{Role: "system", Content: system})
	}
	for _, h := range history {
		role := h.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, oaToolMessage{Role: role, Content: h.Content})
	}
	msgs = append(msgs, oaToolMessage{Role: "user", Content: user})

	toolSpecs := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		toolSpecs = append(toolSpecs, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			},
		})
	}

	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		if strings.EqualFold(cfg.Provider, "deepseek") {
			base = "https://api.deepseek.com/v1"
		} else {
			base = "https://api.openai.com/v1"
		}
	}

	var lastText string
	for round := range rounds {
		body := map[string]any{
			"model":       cfg.Model,
			"messages":    msgs,
			"max_tokens":  cfg.MaxTokens,
			"temperature": cfg.Temperature,
			"tools":       toolSpecs,
		}
		// Force the search on the first round when the line looks like a lookup.
		if force && round == 0 {
			body["tool_choice"] = "required"
		}
		raw, err := c.postJSONRaw(ctx, base+"/chat/completions", map[string]string{
			"Authorization": "Bearer " + cfg.APIKey,
			"Content-Type":  "application/json",
		}, body)
		if err != nil {
			return "", err
		}
		var resp oaToolResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", err
		}
		if resp.Error != nil {
			return "", fmt.Errorf("%s", resp.Error.Message)
		}
		if len(resp.Choices) == 0 {
			return "", fmt.Errorf("empty response from API")
		}
		msg := resp.Choices[0].Message
		if msg.Content != "" {
			lastText = msg.Content
		}
		if len(msg.ToolCalls) == 0 {
			return msg.Content, nil
		}

		msgs = append(msgs, oaToolMessage{Role: "assistant", Content: msg.Content, ToolCalls: msg.ToolCalls})
		for _, call := range msg.ToolCalls {
			result := execTool(ctx, tools, toolCall{ID: call.ID, Name: call.Function.Name, Args: call.Function.Arguments})
			msgs = append(msgs, oaToolMessage{Role: "tool", ToolCallID: call.ID, Content: result})
		}
	}
	// Round limit hit: return whatever the model said alongside its last tool calls.
	return lastText, nil
}

// --- Anthropic ---

type anBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

type anToolMessage struct {
	Role    string    `json:"role"`
	Content []anBlock `json:"content"`
}

type anToolResponse struct {
	Content []anBlock `json:"content"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) chatToolsAnthropic(ctx context.Context, cfg config.LLMConfig, system, user string, history []Message, tools []Tool, rounds int, force bool) (string, error) {
	msgs := make([]anToolMessage, 0, len(history)+3)
	for _, h := range history {
		role := "user"
		if h.Role == "assistant" {
			role = "assistant"
		}
		if h.Role == "system" || strings.TrimSpace(h.Content) == "" {
			continue
		}
		msgs = append(msgs, anToolMessage{Role: role, Content: []anBlock{{Type: "text", Text: h.Content}}})
	}
	msgs = append(msgs, anToolMessage{Role: "user", Content: []anBlock{{Type: "text", Text: user}}})

	toolSpecs := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		toolSpecs = append(toolSpecs, map[string]any{
			"name":         t.Name,
			"description":  t.Description,
			"input_schema": t.Parameters,
		})
	}

	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" || strings.Contains(base, "openai.com") {
		base = "https://api.anthropic.com"
	}
	url := base + "/v1/messages"
	if strings.HasSuffix(base, "/v1") {
		url = base + "/messages"
	}

	var lastText string
	for round := range rounds {
		body := map[string]any{
			"model":      cfg.Model,
			"max_tokens": cfg.MaxTokens,
			"messages":   msgs,
			"tools":      toolSpecs,
		}
		if force && round == 0 {
			body["tool_choice"] = map[string]any{"type": "any"}
		}
		if system != "" {
			body["system"] = system
		}
		raw, err := c.postJSONRaw(ctx, url, map[string]string{
			"x-api-key":         cfg.APIKey,
			"anthropic-version": "2023-06-01",
			"Content-Type":      "application/json",
		}, body)
		if err != nil {
			return "", err
		}
		var resp anToolResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", err
		}
		if resp.Error != nil {
			return "", fmt.Errorf("%s", resp.Error.Message)
		}

		var text strings.Builder
		var calls []anBlock
		for _, b := range resp.Content {
			switch b.Type {
			case "text":
				text.WriteString(b.Text)
			case "tool_use":
				calls = append(calls, b)
			}
		}
		if s := strings.TrimSpace(text.String()); s != "" {
			lastText = s
		}
		if len(calls) == 0 {
			return text.String(), nil
		}

		msgs = append(msgs, anToolMessage{Role: "assistant", Content: resp.Content})
		results := make([]anBlock, 0, len(calls))
		for _, call := range calls {
			out := execTool(ctx, tools, toolCall{ID: call.ID, Name: call.Name, Args: string(call.Input)})
			results = append(results, anBlock{Type: "tool_result", ToolUseID: call.ID, Content: out})
		}
		msgs = append(msgs, anToolMessage{Role: "user", Content: results})
	}
	return lastText, nil
}
