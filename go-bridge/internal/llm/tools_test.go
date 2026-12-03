package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chelinho139/wow-ai/go-bridge/internal/config"
)

func testClient(baseURL string) *Client {
	return New(config.LLMConfig{
		Provider: "openai", BaseURL: baseURL, APIKey: "k", Model: "m", MaxTokens: 256, Temperature: 0,
	}, "")
}

func searchTool(seen *[]string) Tool {
	return Tool{
		Name:        "web_search",
		Description: "search the web",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{"query": map[string]any{"type": "string"}},
			"required":   []string{"query"},
		},
		Run: func(_ context.Context, args string) (string, error) {
			*seen = append(*seen, args)
			return "1. NVIDIA (NVDA) — $180.45 at 14:03 UTC", nil
		},
	}
}

// The OpenAI-compatible loop: tool_calls -> run the tool -> send the result back ->
// final answer.
func TestChatToolsOpenAILoop(t *testing.T) {
	var bodies []string
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		call++
		w.Header().Set("Content-Type", "application/json")
		if call == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"nvidia stock price\"}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"nvda is $180.45 right now"}}]}`))
	}))
	defer srv.Close()

	var seen []string
	out, err := testClient(srv.URL).ChatTools(context.Background(), "sys", "nvda?", nil,
		[]Tool{searchTool(&seen)}, 4, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "180.45") {
		t.Fatalf("final answer missing: %q", out)
	}
	if call != 2 {
		t.Fatalf("expected 2 model calls, got %d", call)
	}
	if len(seen) != 1 || !strings.Contains(seen[0], "nvidia stock price") {
		t.Fatalf("tool did not receive the model's arguments: %v", seen)
	}
	if !strings.Contains(bodies[0], `"tools"`) || !strings.Contains(bodies[0], `"web_search"`) {
		t.Fatalf("tools missing from the first request:\n%s", bodies[0])
	}
	if !strings.Contains(bodies[1], `"role":"tool"`) || !strings.Contains(bodies[1], "180.45") {
		t.Fatalf("tool result not sent back to the model:\n%s", bodies[1])
	}
}

// An Anthropic loop uses tool_use / tool_result blocks.
func TestChatToolsAnthropicLoop(t *testing.T) {
	var bodies []string
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		call++
		w.Header().Set("Content-Type", "application/json")
		if call == 1 {
			_, _ = w.Write([]byte(`{"content":[
				{"type":"tool_use","id":"toolu_1","name":"web_search","input":{"query":"nvidia price"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"$180.45 as of 14:03 UTC"}]}`))
	}))
	defer srv.Close()

	c := New(config.LLMConfig{
		Provider: "anthropic", BaseURL: srv.URL, APIKey: "k", Model: "claude", MaxTokens: 256,
	}, "")
	var seen []string
	out, err := c.ChatTools(context.Background(), "sys", "nvda?", nil, []Tool{searchTool(&seen)}, 4, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "180.45") {
		t.Fatalf("final answer missing: %q", out)
	}
	if call != 2 {
		t.Fatalf("expected 2 model calls, got %d", call)
	}
	if !strings.Contains(bodies[0], `"input_schema"`) {
		t.Fatalf("Anthropic tool schema missing:\n%s", bodies[0])
	}
	var second struct {
		Messages []struct {
			Role    string            `json:"role"`
			Content []json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(bodies[1]), &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Messages) < 2 || !strings.Contains(bodies[1], `"tool_result"`) || !strings.Contains(bodies[1], "toolu_1") {
		t.Fatalf("tool_result block missing from the second request:\n%s", bodies[1])
	}
}

// A failing tool is reported to the model instead of failing the turn.
func TestChatToolsErrorIsFedBack(t *testing.T) {
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call++
		if call == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[
				{"id":"c1","type":"function","function":{"name":"web_search","arguments":"{}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"could not check"}}]}`))
	}))
	defer srv.Close()

	tool := Tool{Name: "web_search", Run: func(context.Context, string) (string, error) {
		return "", context.DeadlineExceeded
	}}
	out, err := testClient(srv.URL).ChatTools(context.Background(), "", "q", nil, []Tool{tool}, 4, false)
	if err != nil {
		t.Fatalf("tool errors must not fail the turn: %v", err)
	}
	if out != "could not check" {
		t.Fatalf("out = %q", out)
	}
}

// No tools means exactly the old behaviour.
func TestChatToolsWithoutToolsFallsBack(t *testing.T) {
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call++
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), `"tools"`) {
			t.Fatalf("no tools should be offered:\n%s", raw)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"plain"}}]}`))
	}))
	defer srv.Close()

	out, err := testClient(srv.URL).ChatTools(context.Background(), "", "hi", nil, nil, 4, false)
	if err != nil || out != "plain" || call != 1 {
		t.Fatalf("out=%q err=%v calls=%d", out, err, call)
	}
}

// A tool that keeps getting called must stop at the round limit.
func TestChatToolsStopsAtRoundLimit(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"thinking","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"web_search","arguments":"{}"}}]}}]}`))
	}))
	defer srv.Close()

	tool := Tool{Name: "web_search", Run: func(context.Context, string) (string, error) { return "r", nil }}
	out, err := testClient(srv.URL).ChatTools(context.Background(), "", "q", nil, []Tool{tool}, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("round limit not applied: %d calls", calls)
	}
	if out != "thinking" {
		t.Fatalf("the last text should be returned, got %q", out)
	}
}

// force makes the first model call demand a tool, and only the first.
func TestChatToolsForceFirstRound(t *testing.T) {
	var bodies []string
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		call++
		if call == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[
				{"id":"c1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"x\"}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"done"}}]}`))
	}))
	defer srv.Close()

	var seen []string
	out, err := testClient(srv.URL).ChatTools(context.Background(), "", "nvda price?", nil,
		[]Tool{searchTool(&seen)}, 4, true)
	if err != nil || out != "done" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if !strings.Contains(bodies[0], `"tool_choice":"required"`) {
		t.Fatalf("first round must force tool use:\n%s", bodies[0])
	}
	if strings.Contains(bodies[1], `"tool_choice"`) {
		t.Fatalf("only the first round should be forced:\n%s", bodies[1])
	}
}

// The empty-key guard still applies on the tool path.
func TestChatToolsNeedsAPIKey(t *testing.T) {
	c := New(config.LLMConfig{Provider: "openai", Model: "m"}, "")
	if _, err := c.ChatTools(context.Background(), "", "q", nil, []Tool{searchTool(new([]string))}, 4, false); err == nil {
		t.Fatal("an empty API key must be rejected")
	}
}
