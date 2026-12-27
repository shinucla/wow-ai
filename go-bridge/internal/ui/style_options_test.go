package ui

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// The dropdown catalogs are served from the protocol package so labels and fields
// cannot drift from the clauses the prompt builder actually uses. Every mode has
// its own full set of persona fields; each field starts with the default option.
func TestStyleOptionsEndpoint(t *testing.T) {
	rec := httptest.NewRecorder()
	(&App{}).handleStyleOptions(rec, httptest.NewRequest("GET", "/api/style-options", nil))

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Modes map[string][]struct {
			Key     string `json:"key"`
			Label   string `json:"label"`
			Options []struct {
				Key   string `json:"key"`
				Label string `json:"label"`
			} `json:"options"`
		} `json:"modes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	minFields := map[string]int{"whisper": 9, "party": 10, "say": 12}
	common := []string{"format", "personality", "education", "characteristics", "slang", "how_to_answer", "reply_rules", "anti_ai"}
	for mode, min := range minFields {
		fields := body.Modes[mode]
		if len(fields) < min {
			t.Fatalf("%s: got %d fields, want at least %d", mode, len(fields), min)
		}
		byKey := map[string]bool{}
		for _, f := range fields {
			if f.Key == "" || f.Label == "" {
				t.Fatalf("%s: field needs key and label: %+v", mode, f)
			}
			if byKey[f.Key] {
				t.Fatalf("%s: duplicate field key %q", mode, f.Key)
			}
			byKey[f.Key] = true
			if len(f.Options) < 2 {
				t.Fatalf("%s/%s: want a default and at least one alternative, got %d", mode, f.Key, len(f.Options))
			}
			if f.Options[0].Key != "" || f.Options[0].Label == "" {
				t.Fatalf("%s/%s: first option must be the labelled default, got %+v", mode, f.Key, f.Options[0])
			}
			seen := map[string]bool{}
			for _, o := range f.Options {
				if seen[o.Key] {
					t.Fatalf("%s/%s: duplicate option key %q", mode, f.Key, o.Key)
				}
				seen[o.Key] = true
				if o.Label == "" {
					t.Fatalf("%s/%s: option %q has no label", mode, f.Key, o.Key)
				}
			}
		}
		for _, key := range common {
			if !byKey[key] {
				t.Fatalf("%s: missing field %q", mode, key)
			}
		}
		// Beliefs and hobbies come from the shared LLM and Myself tabs, not from
		// per-mode dropdowns.
		for _, removed := range []string{"stance", "interests"} {
			if byKey[removed] {
				t.Fatalf("%s: removed field %q is still served", mode, removed)
			}
		}
		for _, f := range fields {
			if f.Label == "Beliefs & stance" || f.Label == "Loves & hobbies" {
				t.Fatalf("%s: removed dropdown %q is still served", mode, f.Label)
			}
		}
	}

	// The old generic keys still select in the new persona dropdowns.
	wantOption := func(mode, field, key string) {
		t.Helper()
		for _, f := range body.Modes[mode] {
			if f.Key != field {
				continue
			}
			for _, o := range f.Options {
				if o.Key == key {
					return
				}
			}
			t.Fatalf("%s/%s: option %q missing", mode, field, key)
		}
		t.Fatalf("%s: field %q missing", mode, field)
	}
	wantOption("whisper", "personality", "sarcastic")
	wantOption("party", "education", "phd")
	wantOption("say", "characteristics", "curious")
	wantOption("say", "slang", "none")
	// Short burst is now a checkbox, not a How to answer option.
	for _, f := range body.Modes["say"] {
		if f.Key != "how_to_answer" {
			continue
		}
		for _, o := range f.Options {
			if o.Key == "pick_best" {
				t.Fatal("pick_best must not be served as a How to answer option any more")
			}
		}
	}
}
