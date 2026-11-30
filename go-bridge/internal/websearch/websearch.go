// Package websearch gives the bridge a small web_search tool for the LLM: it asks
// DuckDuckGo's HTML endpoint (no API key, no external module) and returns the top
// results as plain text the model can read.
package websearch

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/chelinho139/wow-ai/go-bridge/internal/llm"
)

// endpoint is a variable so tests can point it at an httptest server.
var endpoint = "https://html.duckduckgo.com/html/"

var client = &http.Client{Timeout: 15 * time.Second}

const (
	userAgent    = "Mozilla/5.0 (compatible; wow-ai-bridge/1.0)"
	maxPageBytes = 1 << 20
	maxSnippet   = 400
)

// Result is one search hit.
type Result struct {
	Title   string
	URL     string
	Snippet string
}

// Query searches the web and returns a short numbered list of results.
func Query(ctx context.Context, query string, n int) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("empty search query")
	}
	if n <= 0 {
		n = 5
	}
	u := endpoint + "?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.8")
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPageBytes))
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("search returned HTTP %d", res.StatusCode)
	}
	results := ParseHTML(string(body), n)
	if len(results) == 0 {
		return "", fmt.Errorf("no search results")
	}
	var b strings.Builder
	for i, r := range results {
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, r.Title, r.URL)
		if r.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", r.Snippet)
		}
	}
	// Snippets often omit the number people asked for (a stock quote, a score), so
	// also read the first couple of pages and append their text. A failed fetch is
	// not fatal: the model still gets the list and is told to say it could not check.
	if fetchTop {
		var text strings.Builder
		kept := 0
		for i, r := range results {
			if i >= maxFetchedPages || kept >= maxKeptPages {
				break
			}
			page := fetchText(ctx, r.URL, maxPageText)
			if page == "" {
				continue
			}
			fmt.Fprintf(&text, "\n[%s]\n%s\n", r.URL, focusText(page))
			kept++
		}
		if text.Len() > 0 {
			b.WriteString("\nReadable text from the top results:")
			b.WriteString(text.String())
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// fetchTop can be turned off in tests so they never touch the network.
var fetchTop = true

const (
	maxFetchedPages = 5    // result pages considered per search
	maxKeptPages    = 3    // pages actually appended to the output
	maxPageText     = 4000 // chars read per page before focusing
)

// priceRE finds quote-like numbers (a currency amount, or a decimal price). Pages
// with one are focused around it, so navigation text doesn't bury the number.
var priceRE = regexp.MustCompile(`[$€£]\s?\d{1,6}(?:\.\d+)?|\b\d{1,5}\.\d{2}\b`)

// focusText keeps the text around the first quote-like number, or the page head.
func focusText(text string) string {
	if loc := priceRE.FindStringIndex(text); loc != nil {
		start := loc[0] - 200
		if start < 0 {
			start = 0
		}
		end := loc[1] + 600
		if end > len(text) {
			end = len(text)
		}
		return "…" + text[start:end] + "…"
	}
	if len(text) > 800 {
		return text[:800] + "…"
	}
	return text
}

var (
	scriptRE    = regexp.MustCompile(`(?is)<(script|style|noscript|svg)\b.*?</(script|style|noscript|svg)>`)
	commentRE   = regexp.MustCompile(`(?s)<!--.*?-->`)
	breakRE     = regexp.MustCompile(`(?i)<(br|/p|/div|/li|/tr|/h[1-6]|/section|/article)\b[^>]*>`)
	inlineGapRE = regexp.MustCompile(`[ \t\f\r]+`)
	blankRunsRE = regexp.MustCompile(`\n\s*\n(\s*\n)+`)
)

// fetchText downloads one page and returns readable text, or "" on any failure.
func fetchText(ctx context.Context, rawURL string, limit int) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.8")
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "html") {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPageBytes))
	if err != nil {
		return ""
	}
	text := HTMLToText(string(body))
	if len(text) > limit {
		text = text[:limit] + "…"
	}
	return text
}

// HTMLToText drops scripts/styles, turns block tags into line breaks and strips tags.
func HTMLToText(s string) string {
	s = commentRE.ReplaceAllString(s, "")
	s = scriptRE.ReplaceAllString(s, "")
	s = breakRE.ReplaceAllString(s, "\n")
	s = anyTagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = inlineGapRE.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	s = strings.Join(lines, "\n")
	s = blankRunsRE.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var (
	titleRE   = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*>(.*?)</a>`)
	hrefRE    = regexp.MustCompile(`(?i)href="([^"]+)"`)
	snippetRE = regexp.MustCompile(`(?is)<(?:a|div|span)[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</(?:a|div|span)>`)
	anyTagRE  = regexp.MustCompile(`(?s)<[^>]+>`)
	spaceRE   = regexp.MustCompile(`[ \t\r\n\f]+`)
)

// ParseHTML extracts results from a DuckDuckGo HTML page. Export for tests.
func ParseHTML(page string, n int) []Result {
	titles := titleRE.FindAllStringSubmatch(page, -1)
	snippets := snippetRE.FindAllStringSubmatch(page, -1)
	out := make([]Result, 0, len(titles))
	for i, m := range titles {
		href := ""
		if h := hrefRE.FindStringSubmatch(m[0]); len(h) > 1 {
			href = unwrapURL(html.UnescapeString(h[1]))
		}
		r := Result{Title: clean(m[1]), URL: href}
		if i < len(snippets) {
			r.Snippet = clean(snippets[i][1])
		}
		if r.Title == "" || r.URL == "" {
			continue
		}
		if len(r.Snippet) > maxSnippet {
			r.Snippet = r.Snippet[:maxSnippet] + "…"
		}
		out = append(out, r)
		if len(out) >= n {
			break
		}
	}
	return out
}

// unwrapURL turns DuckDuckGo's /l/?uddg=<real> redirect into the real URL.
func unwrapURL(raw string) string {
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if strings.Contains(u.Host, "duckduckgo.com") {
		if real := u.Query().Get("uddg"); real != "" {
			return real
		}
	}
	return raw
}

func clean(s string) string {
	s = anyTagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(spaceRE.ReplaceAllString(s, " "))
}

// Tool returns the web_search tool for llm.ChatTools.
func Tool() llm.Tool {
	return llm.Tool{
		Name: "web_search",
		Description: "Search the public web for current facts (prices, scores, news, releases, dates). " +
			"Returns the top results with title, URL and a short snippet. Use it instead of guessing " +
			"whenever the answer depends on something that changes over time.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "What to search for, e.g. \"nvidia stock price today\".",
				},
			},
			"required": []string{"query"},
		},
		Run: func(ctx context.Context, args string) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := json.Unmarshal([]byte(args), &in); err != nil {
				return "", fmt.Errorf("bad arguments: %w", err)
			}
			return Query(ctx, in.Query, 5)
		},
	}
}
