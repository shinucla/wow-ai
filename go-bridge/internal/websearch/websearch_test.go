package websearch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const samplePage = `<html><body>
<div class="result results_links">
  <h2><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Ffinance.example.com%2Fnvda&amp;rut=abc">NVIDIA (NVDA) Stock Price &amp; News</a></h2>
  <a class="result__snippet" href="#">Get the latest NVIDIA price: <b>$180.45</b> at 14:03 UTC.</a>
</div>
<div class="result results_links">
  <a class="result__a" href="https://www.example.org/nvda">NVDA quote — Example</a>
  <div class="result__snippet">Real-time quote and chart.</div>
</div>
</body></html>`

func TestParseHTML(t *testing.T) {
	got := ParseHTML(samplePage, 5)
	if len(got) != 2 {
		t.Fatalf("expected 2 results, got %d: %+v", len(got), got)
	}
	if got[0].URL != "https://finance.example.com/nvda" {
		t.Fatalf("redirect not unwrapped: %q", got[0].URL)
	}
	if !strings.Contains(got[0].Title, "NVIDIA (NVDA) Stock Price") {
		t.Fatalf("title not cleaned: %q", got[0].Title)
	}
	if !strings.Contains(got[0].Snippet, "$180.45") {
		t.Fatalf("snippet not cleaned: %q", got[0].Snippet)
	}
	if got[1].URL != "https://www.example.org/nvda" {
		t.Fatalf("direct URL changed: %q", got[1].URL)
	}
	if n := ParseHTML(samplePage, 1); len(n) != 1 {
		t.Fatalf("limit not applied: %d", len(n))
	}
	if got := ParseHTML("<html>nothing</html>", 5); len(got) != 0 {
		t.Fatalf("empty page should yield no results, got %+v", got)
	}
}

func TestQueryUsesEndpoint(t *testing.T) {
	old, oldTop := endpoint, fetchTop
	defer func() { endpoint, fetchTop = old, oldTop }()
	fetchTop = false // never fetch the result page from a test
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("q"); q != "nvidia stock price" {
			t.Errorf("query = %q", q)
		}
		_, _ = w.Write([]byte(samplePage))
	}))
	defer srv.Close()
	endpoint = srv.URL + "/html/"

	out, err := Query(context.Background(), "nvidia stock price", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1. NVIDIA") || !strings.Contains(out, "https://finance.example.com/nvda") {
		t.Fatalf("formatted output missing results:\n%s", out)
	}
	if _, err := Query(context.Background(), "   ", 5); err == nil {
		t.Fatal("an empty query must be rejected")
	}
}

// The top result's readable text is appended, so numbers the snippets omit (a
// stock quote, a score) can still reach the model.
func TestQueryAppendsTopResultText(t *testing.T) {
	old, oldTop := endpoint, fetchTop
	defer func() { endpoint, fetchTop = old, oldTop }()
	fetchTop = true

	var page *httptest.Server
	page = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><script>var x=1</script></head><body>
			<h1>NVDA</h1><p>Regular market price <b>180.45 USD</b></p></body></html>`))
	}))
	defer page.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><a class="result__a" href="` + page.URL + `">NVDA quote</a>
			<a class="result__snippet">latest price</a></body></html>`))
	}))
	defer srv.Close()
	endpoint = srv.URL + "/html/"

	out, err := Query(context.Background(), "nvda", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Readable text from the top results:") || !strings.Contains(out, "180.45 USD") {
		t.Fatalf("top result text missing from tool output:\n%s", out)
	}
	if strings.Contains(out, "var x=1") {
		t.Fatalf("scripts must be stripped:\n%s", out)
	}
}

func TestToolSchema(t *testing.T) {
	tool := Tool()
	if tool.Name != "web_search" || tool.Run == nil {
		t.Fatalf("tool = %+v", tool)
	}
	props := tool.Parameters["properties"].(map[string]any)
	if _, ok := props["query"]; !ok {
		t.Fatal("schema must require a query parameter")
	}
	// Bad arguments become an error the model can read, not a panic.
	if _, err := tool.Run(context.Background(), "not json"); err == nil {
		t.Fatal("bad arguments should error")
	}
}
