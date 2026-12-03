package publish

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chelinho139/wow-ai/go-bridge/internal/protocol"
)

// Two replies for the same chat must both reach the slot: one used to overwrite the
// other because the cache was keyed by chat alone.
func TestPublishKeepsEveryOutstandingReply(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 1, 3, "", "api", nil, 0)
	p.Publish("say:1", protocol.Reply{Chat: "saychat", ID: 1, Status: "done", SayText: "first answer"}, true)
	p.Publish("say:1", protocol.Reply{Chat: "saychat", ID: 2, Status: "done", SayText: "second answer"}, true)

	data, err := os.ReadFile(filepath.Join(dir, "WoWAI", "i01", "Inbox.lua"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{"first answer", "second answer"} {
		if !strings.Contains(body, want) {
			t.Fatalf("slot is missing %q:\n%s", want, body)
		}
	}
	if strings.Index(body, "first answer") > strings.Index(body, "second answer") {
		t.Fatal("replies must be written oldest first")
	}
}

// The same chat+id updated in place (working -> done) must not duplicate, and the
// cache must drop the oldest replies once it is full.
func TestPublishUpdatesInPlaceAndPrunes(t *testing.T) {
	dir := t.TempDir()
	p := New(dir, 1, 3, "", "api", nil, 0)
	p.Publish("c1", protocol.Reply{Chat: "c1", ID: 1, Status: "working", Text: "…"}, true)
	p.Publish("c1", protocol.Reply{Chat: "c1", ID: 1, Status: "done", Text: "the answer"}, true)

	for i := 2; i <= maxLiveReplies+5; i++ {
		p.Publish("say:1", protocol.Reply{Chat: "saychat", ID: i, Status: "done", Text: fmt.Sprintf("reply %d", i)}, false)
	}
	p.Refresh()

	data, _ := os.ReadFile(filepath.Join(dir, "WoWAI", "i01", "Inbox.lua"))
	body := string(data)
	if strings.Contains(body, "the answer") {
		t.Fatal("an update must replace the working entry, not keep both")
	}
	if strings.Contains(body, "reply 3 ") || strings.Contains(body, `"reply 3"`) {
		t.Fatal("the oldest replies should be pruned once the cache is full")
	}
	if !strings.Contains(body, fmt.Sprintf("reply %d", maxLiveReplies+5)) {
		t.Fatal("the newest reply must survive pruning")
	}
}

// A write failure is reported instead of being swallowed.
func TestPublishReportsWriteFailure(t *testing.T) {
	var logs []string
	p := New("", 1, 3, "", "api", nil, 0) // empty AddonDir: writeNow errors
	p.Log = func(s string) { logs = append(logs, s) }
	p.Publish("c1", protocol.Reply{Chat: "c1", ID: 1, Status: "done", Text: "x"}, true)
	if len(logs) == 0 || !strings.Contains(logs[0], "publish") {
		t.Fatalf("a failed write should be logged, got %v", logs)
	}
}
