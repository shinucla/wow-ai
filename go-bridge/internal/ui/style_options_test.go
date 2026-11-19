package ui

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// The dropdown catalogs are served from the protocol package so labels cannot
// drift from the clauses the prompt builder actually uses.
func TestStyleOptionsEndpoint(t *testing.T) {
	rec := httptest.NewRecorder()
	(&App{}).handleStyleOptions(rec, httptest.NewRequest("GET", "/api/style-options", nil))

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Personalities []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		} `json:"personalities"`
		Education       []map[string]string `json:"education"`
		Characteristics []map[string]string `json:"characteristics"`
		Slang           []map[string]string `json:"slang"`
		Beliefs         map[string]string   `json:"beliefs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(body.Personalities) < 5 || len(body.Education) < 3 || len(body.Characteristics) < 5 || len(body.Slang) < 4 {
		t.Fatalf("too few options: %d/%d/%d/%d",
			len(body.Personalities), len(body.Education), len(body.Characteristics), len(body.Slang))
	}
	// The first entry of each list must be the "leave it as designed" default.
	for _, list := range [][]map[string]string{body.Education, body.Characteristics, body.Slang} {
		if list[0]["key"] != "" {
			t.Fatalf("first option should be the empty default, got %q", list[0]["key"])
		}
	}
	if body.Personalities[0].Key != "" {
		t.Fatalf("first personality should be the empty default, got %q", body.Personalities[0].Key)
	}

	// The say persona's built-in beliefs are shown in Settings, so they must be
	// served from the prompt builder itself; the other modes have none.
	if !strings.Contains(body.Beliefs["say"], "go earn it") {
		t.Fatalf(`say beliefs default missing from style-options: %q`, body.Beliefs["say"])
	}
	if body.Beliefs["whisper"] != "" || body.Beliefs["party"] != "" {
		t.Fatalf("only say mode has beliefs, got whisper=%q party=%q",
			body.Beliefs["whisper"], body.Beliefs["party"])
	}
}
