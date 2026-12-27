package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

// withURL redirects a vendor endpoint var to a test server.
func withURL(t *testing.T, target *string, url string) {
	t.Helper()
	old := *target
	*target = url
	t.Cleanup(func() { *target = old })
}

const webFixture = `<!doctype html>
<html><head><title>Ignored Title</title>
<style>.x{color:red}</style>
<script>if (a < b) { location.href = "/x"; } // > comment trap</script>
</head>
<body>
<!-- a > b comment -->
<h1>Hello &amp; welcome</h1>
<p>Intro <b>bold</b> and <i>ital</i>.</p>
<p>See <a href="https://example.com/docs">the docs</a> for more.</p>
<ul><li>one</li><li>two</li></ul>
<pre><code>go test ./...</code></pre>
<table><tr><th>A</th><td>1</td></tr></table>
<img src="/pic.png" alt="pic">
<p>Break<br>after.</p>
</body></html>`

func TestWebFetchHTMLToMarkdown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, webFixture)
	}))
	defer srv.Close()
	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`/page"}`))
	if r.IsError {
		t.Fatalf("fetch failed: %s", r.Content)
	}
	for _, want := range []string{
		"# Ignored Title",
		"# Hello & welcome",
		"Intro **bold** and *ital*.",
		"[the docs](https://example.com/docs)",
		"- one\n- two",
		"```\ngo test ./...\n```",
		"A | 1 |",
		"![pic](/pic.png)",
		"Break\nafter.",
	} {
		if !strings.Contains(r.Content, want) {
			t.Errorf("markdown missing %q in:\n%s", want, r.Content)
		}
	}
	for _, bad := range []string{"location.href", ".x{color", "b comment", "<h1>"} {
		if strings.Contains(r.Content, bad) {
			t.Errorf("markdown kept %q in:\n%s", bad, r.Content)
		}
	}
	if !strings.Contains(r.Summary, "markdown") || !strings.Contains(r.Summary, "page") {
		t.Errorf("summary: %q", r.Summary)
	}
}

func TestWebFetchFormats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "plain body")
		default:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, webFixture)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	r := webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`/page","format":"text"}`))
	if r.IsError || !strings.Contains(r.Content, "Intro bold and ital.") || strings.Contains(r.Content, "**") {
		t.Errorf("text format: %+v", r)
	}
	r = webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`/page","format":"html"}`))
	if r.IsError || !strings.Contains(r.Content, "<h1>Hello") {
		t.Errorf("html format: %+v", r)
	}
	r = webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`/json"}`))
	if r.IsError || r.Content != `{"ok":true}` {
		t.Errorf("json passthrough: %+v", r)
	}
	r = webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`/text"}`))
	if r.IsError || r.Content != "plain body" {
		t.Errorf("text passthrough: %+v", r)
	}
}

func TestWebFetchErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			http.Error(w, "gone fishing", http.StatusNotFound)
		case "/png":
			w.Header().Set("Content-Type", "image/png")
			io.WriteString(w, "\x89PNG")
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/big":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<p>"+strings.Repeat("word ", 20000)+"</p>")
		default:
			io.WriteString(w, "ok")
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	cases := []struct{ in, want string }{
		{`{"op":"fetch","url":"` + srv.URL + `/missing"}`, "http 404"},
		{`{"op":"fetch","url":"` + srv.URL + `/png"}`, "unsupported content type"},
		{`{"op":"fetch","url":"` + srv.URL + `/loop"}`, "redirects"},
		{`{"op":"fetch","url":"ftp://x/y"}`, "absolute http(s)"},
		{`{"op":"fetch","url":"notaurl"}`, "absolute http(s)"},
		{`{"op":"fetch","url":"` + srv.URL + `","format":"pdf"}`, "format must be"},
		{`{"op":"fetch","url":"` + srv.URL + `","timeout":0}`, "timeout must be"},
		{`{"op":"fetch","url":"` + srv.URL + `","timeout":999}`, "timeout must be"},
		{`{"op":"fetch"}`, "absolute http(s)"},
		{`{"op":"nope"}`, `op must be "fetch" or "search"`},
	}
	for _, c := range cases {
		r := webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(c.in))
		if !r.IsError || !strings.Contains(r.Content, c.want) {
			t.Errorf("%s: want error containing %q, got %+v", c.in, c.want, r)
		}
	}
	r := webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`/big"}`))
	if r.IsError || !strings.Contains(r.Content, "truncated:") {
		t.Errorf("big page should be truncated, got err=%v len=%d", r.IsError, len(r.Content))
	}
}

func TestWebFetchTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-block
	}))
	defer srv.Close()
	defer close(block)
	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`","timeout":1}`))
	if !r.IsError || !strings.Contains(r.Content, "fetch failed") {
		t.Fatalf("want timeout error, got %+v", r)
	}
}

func TestWebDisabledRefusesFetchAndSearch(t *testing.T) {
	// A disabled web tool refuses both ops before the argument decode, the
	// private-address ask and any resolver or HTTP step (web.enabled:false /
	// --no-web, SPECS §4/§10), and the refusal is internal: Registry.Run must
	// not arm the skill hint off it.
	hits, asked := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		io.WriteString(w, "should never be fetched")
	}))
	defer srv.Close()
	oldLookup := webLookupNetIP
	webLookupNetIP = func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error("resolver called for a disabled web tool")
		return nil, nil
	}
	t.Cleanup(func() { webLookupNetIP = oldLookup })
	env := &Env{
		WebDisabled: true, WebProvider: "exa", WebKey: "k",
		Ask: func(context.Context, Question) Answer {
			asked++
			t.Error("Ask called for a disabled web tool")
			return Deny
		},
	}
	for _, in := range []string{
		`{"op":"fetch","url":"` + srv.URL + `/"}`,
		`{"op":"fetch","url":"http://127.0.0.1:1/"}`,
		`{"op":"search","query":"q"}`,
	} {
		r := webTool{}.Run(context.Background(), env, json.RawMessage(in))
		if !r.IsError || !strings.Contains(r.Content, "refused: web tool is disabled") {
			t.Fatalf("%s: want the disabled refusal, got %+v", in, r)
		}
	}
	if asked != 0 || hits != 0 {
		t.Fatalf("disabled web tool must not ask (%d) or fetch (%d)", asked, hits)
	}
	// Registry.Run arms the skill hint on a "refused:" error unless the
	// refusal is marked internal — a switch the model cannot fix must not
	// trigger a "record what you learned" nudge.
	renv := &Env{WebDisabled: true, SkillGuard: func(string, string, []byte) error { return nil }, SkillCold: true}
	res := NewRegistry(webTool{}).Run(context.Background(), renv,
		llm.ToolCall{Name: "web", Input: json.RawMessage(`{"op":"fetch","url":"http://127.0.0.1:1/"}`)})
	if !res.IsError || !strings.Contains(res.Content, "refused: web tool is disabled") {
		t.Fatalf("registry: want the disabled refusal, got %+v", res)
	}
	if renv.SkillHintArmed {
		t.Fatal("the disabled refusal must not arm the skill hint")
	}
}

func TestWebSearchTavilyKeyless(t *testing.T) {
	var gotKeyless, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKeyless = r.Header.Get("X-Tavily-Access-Mode")
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"Result One","url":"https://a.example","content":"first snippet"},{"title":"Two","url":"https://b.example","content":"second"}]}`)
	}))
	defer srv.Close()
	withURL(t, &webTavilyURL, srv.URL)
	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"search","query":"golang testing"}`))
	if r.IsError {
		t.Fatalf("search failed: %s", r.Content)
	}
	if gotKeyless != "keyless" || gotAuth != "" {
		t.Errorf("keyless mode headers: keyless=%q auth=%q", gotKeyless, gotAuth)
	}
	if !strings.Contains(gotBody, `"query":"golang testing"`) || !strings.Contains(gotBody, `"search_depth":"basic"`) || !strings.Contains(gotBody, `"max_results":5`) {
		t.Errorf("request body: %s", gotBody)
	}
	want := "1. Result One\n   https://a.example\n   first snippet\n2. Two\n   https://b.example\n   second"
	if r.Content != want {
		t.Errorf("content:\n%s\nwant:\n%s", r.Content, want)
	}
	if r.Summary != `"golang testing" (2 results, tavily keyless)` {
		t.Errorf("summary: %q", r.Summary)
	}

	r = webTool{}.Run(context.Background(), &Env{WebKey: "tvly-secret"}, json.RawMessage(`{"op":"search","query":"q","maxResults":2}`))
	if r.IsError {
		t.Fatalf("keyed search failed: %s", r.Content)
	}
	if gotKeyless != "" || gotAuth != "Bearer tvly-secret" {
		t.Errorf("keyed mode headers: keyless=%q auth=%q", gotKeyless, gotAuth)
	}
	if !strings.Contains(gotBody, `"max_results":2`) {
		t.Errorf("maxResults not forwarded: %s", gotBody)
	}
	if !strings.Contains(r.Summary, "tavily key") {
		t.Errorf("summary should say key mode: %q", r.Summary)
	}
}

func TestWebSearchExa(t *testing.T) {
	var gotKey, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"E1","url":"https://e.example","text":"exa snippet"}]}`)
	}))
	defer srv.Close()
	withURL(t, &webExaURL, srv.URL)
	env := &Env{WebProvider: "exa", WebKey: "exa-key"}
	r := webTool{}.Run(context.Background(), env, json.RawMessage(`{"op":"search","query":"q","maxResults":3}`))
	if r.IsError {
		t.Fatalf("exa search failed: %s", r.Content)
	}
	if gotKey != "exa-key" || !strings.Contains(gotBody, `"numResults":3`) || !strings.Contains(gotBody, `"maxCharacters":300`) {
		t.Errorf("request: key=%q body=%s", gotKey, gotBody)
	}
	if !strings.Contains(r.Content, "E1") || !strings.Contains(r.Content, "exa snippet") {
		t.Errorf("content: %s", r.Content)
	}
	// Without a key exa refuses, naming the config key.
	r = webTool{}.Run(context.Background(), &Env{WebProvider: "exa"}, json.RawMessage(`{"op":"search","query":"q"}`))
	if !r.IsError || !strings.Contains(r.Content, "web.search.apiKey") {
		t.Errorf("keyless exa should refuse: %+v", r)
	}
}

func TestWebSearchErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"detail":{"error":"invalid api key"}}`)
	}))
	defer srv.Close()
	withURL(t, &webTavilyURL, srv.URL)
	ctx := context.Background()
	for _, c := range []struct{ in, want string }{
		{`{"op":"search"}`, "query is required"},
		{`{"op":"search","query":" ","maxResults":0}`, "query is required"},
		{`{"op":"search","query":"q","maxResults":11}`, "maxResults must be"},
		{`{"op":"search","query":"q","maxResults":0}`, "maxResults must be"},
		{`{"op":"search","query":"q"}`, "http 401"},
	} {
		r := webTool{}.Run(ctx, &Env{Ask: AutoAllow}, json.RawMessage(c.in))
		if !r.IsError || !strings.Contains(r.Content, c.want) {
			t.Errorf("%s: want %q, got %+v", c.in, c.want, r)
		}
	}
	r := webTool{}.Run(ctx, &Env{WebProvider: "bing"}, json.RawMessage(`{"op":"search","query":"q"}`))
	if !r.IsError || !strings.Contains(r.Content, "unknown") {
		t.Errorf("unknown provider: %+v", r)
	}
}

func TestWebSearchEmptyResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()
	withURL(t, &webTavilyURL, srv.URL)
	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"search","query":"zzz"}`))
	if r.IsError || r.Content != "no results" || !strings.Contains(r.Summary, "0 results") {
		t.Errorf("empty results: %+v", r)
	}
}

func TestWebHTMLConverters(t *testing.T) {
	// Inline boundaries stay separate words.
	if got := webHTMLToMarkdown(`<p>Hello <b>world</b>!</p>`); !strings.Contains(got, "Hello **world**!") {
		t.Errorf("inline boundary: %q", got)
	}
	// Unknown elements degrade to text; comments and script with a `<` survive nothing.
	got := webHTMLToMarkdown(`<div><custom-tag>x</custom-tag><!-- drop <me> --><script>a<b</script>y</div>`)
	if !strings.Contains(got, "x") || !strings.Contains(got, "y") || strings.Contains(got, "drop") || strings.Contains(got, "a<b") {
		t.Errorf("degrade: %q", got)
	}
	// NBSP becomes a plain space.
	if got := webHTMLToText("<p>a&nbsp;b</p>"); got != "a b" {
		t.Errorf("nbsp: %q", got)
	}
	// Rune-safe truncation never splits a multi-byte rune.
	s := strings.Repeat("é", 10)
	if cut := cutWeb(s, 5); cut != "éé" {
		t.Errorf("cutWeb runes: %q", cut)
	}
}

// TestWebFetchWireCapIsReported: a body past the 2 MiB read cap is cut, and
// the result says so even when the rendered page fits the output limit —
// otherwise the model takes a partial page for the whole one.
func TestWebFetchWireCapIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<p>start</p><script>"+strings.Repeat("x", webReadLimit)+"</script><p>end</p>")
	}))
	defer srv.Close()
	env, _ := testEnv(t)
	env.Ask = AutoAllow
	r := webTool{}.Run(context.Background(), env, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`"}`))
	if r.IsError || !strings.Contains(r.Content, "start") || !strings.Contains(r.Content, "read cap") {
		t.Fatalf("wire cap not reported: %.200q", r.Content)
	}
}

// TestWebFetchOverflowSpills: rendered output past 12K chars is cut for the
// model and saved in full (webOutputMax matches ShellMaxOutput).
func TestWebFetchOverflowSpills(t *testing.T) {
	body := strings.Repeat("word ", 10_000) + "THE-END"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, body)
	}))
	defer srv.Close()
	env, _ := testEnv(t)
	env.Ask = AutoAllow
	env.SpillDir = t.TempDir()
	r := webTool{}.Run(context.Background(), env, json.RawMessage(`{"op":"fetch","url":"`+srv.URL+`"}`))
	if r.IsError || len(r.Content) > webOutputMax+600 || strings.Contains(r.Content, "THE-END") {
		t.Fatalf("cut: %d chars", len(r.Content))
	}
	b, err := os.ReadFile(spilledPath(t, r.Content))
	if err != nil || !strings.HasSuffix(string(b), "THE-END") {
		t.Fatalf("spilled: %v", err)
	}
}

// TestWebHTMLStrayClosingPre: an unmatched </pre> must not leave the
// renderer unable to enter preformatted mode for a later block.
// Chrome stripping is a tag-depth pass: an article's own <header> survives,
// nested navs drop fully, and a form-wrapped <main> (issue trackers) keeps its
// content while the interactive controls inside it are dropped. The stripped
// render only wins when it keeps enough of the page (webChromeFallback).
func TestWebHTMLChromeStripping(t *testing.T) {
	if webOutputMax != 12_000 {
		t.Fatalf("webOutputMax = %d, want 12_000", webOutputMax)
	}
	body := "BODY_START " + strings.Repeat("Substantive article body text. ", 14) + " BODY_END"
	page := `<!doctype html><html><head><title>Doc Title</title></head><body>` +
		`<header><nav>Site menu</nav><a href="/login">Sign in link</a></header>` +
		`<form action="/search"><select><option>OptionLabel</option></select><button>ButtonLabel</button><p>Find things</p></form>` +
		`<main><article><header><h1>Article Headline</h1><p>Byline text</p></header><p>` + body + `</p></article></main>` +
		`<aside>Related links</aside><footer>Copyright footer</footer></body></html>`
	got := webHTMLToMarkdown(page)
	for _, want := range []string{"# Article Headline", "Byline text", "BODY_START", "BODY_END", "Find things"} {
		if !strings.Contains(got, want) {
			t.Errorf("stripped markdown missing %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{"Site menu", "Sign in link", "OptionLabel", "ButtonLabel", "Related links", "Copyright footer"} {
		if strings.Contains(got, bad) {
			t.Errorf("stripped markdown kept chrome %q:\n%s", bad, got)
		}
	}
	// Nested same-name tags: the regex era would have stopped at the inner
	// </nav> and leaked the outer nav's remaining text.
	nested := `<nav><nav>INNER_MENU</nav>AFTER_INNER</nav><main><p>` + body + `</p></main>`
	got = webHTMLToMarkdown(nested)
	if strings.Contains(got, "INNER_MENU") || strings.Contains(got, "AFTER_INNER") || !strings.Contains(got, "BODY_START") {
		t.Errorf("nested nav leaked or main lost:\n%s", got)
	}
	// M-7: datalist is chrome (its options may legally omit </option>), and
	// skipping it must not swallow the main content that follows.
	datalist := `<datalist id="dl"><option value="a"><option value="b"><main><p>` + body + `</p></main>`
	got = webHTMLToMarkdown(datalist)
	if !strings.Contains(got, "BODY_START") || strings.Contains(got, `value="a"`) {
		t.Errorf("datalist chrome swallowed main or leaked options:\n%s", got)
	}
	// A form wrapping <main> is not chrome.
	wrapped := `<form><main><h1>Issue Title</h1><p>` + body + `</p></main></form>`
	got = webHTMLToMarkdown(wrapped)
	if !strings.Contains(got, "Issue Title") || !strings.Contains(got, "BODY_START") {
		t.Errorf("form-wrapped main lost:\n%s", got)
	}
	// The text renderer keeps its historic full-text behaviour (no chrome pass).
	if plain := webHTMLToText(`<nav>Site menu</nav><p>hi</p>`); !strings.Contains(plain, "Site menu") || !strings.Contains(plain, "hi") {
		t.Errorf("text mode must not chrome-strip: %q", plain)
	}
	// Guard 1: a short stripped page falls back to the unstripped render.
	if got := webHTMLToMarkdown(`<nav>site menu marker</nav><p>Hello body.</p>`); !strings.Contains(got, "site menu marker") || !strings.Contains(got, "Hello body.") {
		t.Errorf("short-page fallback did not restore the unstripped render: %q", got)
	}
	// Guard 2: a stripped body under 15%% of a >=400-char page falls back.
	menu := strings.Repeat("m", 1500)
	tiny := strings.Repeat("b", 250)
	if got := webHTMLToMarkdown(`<nav>` + menu + `</nav><p>` + tiny + `</p>`); !strings.Contains(got, menu) || !strings.Contains(got, tiny) {
		t.Errorf("ratio fallback did not restore the unstripped render (len %d)", len(got))
	}
}

func TestWebHTMLStrayClosingPre(t *testing.T) {
	got := webHTMLToText("<p>intro</pre></p><pre>a  b\n  c</pre>")
	if !strings.Contains(got, "a  b\n  c") {
		t.Fatalf("later <pre> lost its whitespace: %q", got)
	}
}

func TestWebSearchLogOmitsQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"T","url":"https://e.x/a","content":"c"}]}`)
	}))
	defer srv.Close()
	old := webTavilyURL
	webTavilyURL = srv.URL
	t.Cleanup(func() { webTavilyURL = old })
	log := captureLog(t, slog.LevelDebug)
	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"search","query":"private words"}`))
	if r.IsError {
		t.Fatal(r.Content)
	}
	out := log.String()
	if !strings.Contains(out, `msg="web search" provider=tavily keyed=false results=1`) || strings.Contains(out, "private") {
		t.Fatalf("search line:\n%s", out)
	}
}

func TestWebFetchPrivateAddressNeedsApproval(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("secret"))
	}))
	defer srv.Close()
	input := json.RawMessage(`{"op":"fetch","url":"` + srv.URL + `/"}`)

	var asked []Question
	deny := func(_ context.Context, q Question) Answer { asked = append(asked, q); return Deny }
	envs := map[string]*Env{"no asker": {}, "denied": {Ask: deny}}
	for name, env := range envs {
		r := webTool{}.Run(context.Background(), env, input)
		if !r.IsError || !strings.Contains(r.Content, "private or local") || strings.Contains(r.Content, "secret") {
			t.Errorf("%s: want a refusal, got %+v", name, r)
		}
	}
	if len(asked) != 1 || asked[0].Kind != "web" || asked[0].CanAlways {
		t.Errorf("want one ask-every-time web question, got %+v", asked)
	}

	asked = nil
	allow := func(_ context.Context, q Question) Answer { asked = append(asked, q); return AllowOnce }
	r := webTool{}.Run(context.Background(), &Env{Ask: allow}, input)
	if r.IsError || r.Content != "secret" {
		t.Errorf("approved fetch: %+v", r)
	}
	if len(asked) != 1 {
		t.Errorf("one approval should cover the call, asked %d times", len(asked))
	}
}

func TestWebFetchRedirectToPrivateAddressNeedsApproval(t *testing.T) {
	// Same-origin redirect (same scheme, host, and port) asks once.
	sameOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.Write([]byte("internal"))
	}))
	defer sameOrigin.Close()
	n := 0
	allow := func(context.Context, Question) Answer { n++; return AllowOnce }
	r := webTool{}.Run(context.Background(), &Env{Ask: allow}, json.RawMessage(`{"op":"fetch","url":"`+sameOrigin.URL+`/start"}`))
	if r.IsError || r.Content != "internal" || n != 1 {
		t.Errorf("same-origin redirect: asked %d times, got %+v", n, r)
	}

	// Cross-port redirect on localhost pivots to a different local service and
	// must ask again with NoSession=true.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("other-service"))
	}))
	defer target.Close()
	hop := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer hop.Close()
	var asked []Question
	askCross := func(_ context.Context, q Question) Answer { asked = append(asked, q); return AllowOnce }
	r2 := webTool{}.Run(context.Background(), &Env{Ask: askCross}, json.RawMessage(`{"op":"fetch","url":"`+hop.URL+`/"}`))
	if r2.IsError || r2.Content != "other-service" || len(asked) != 2 || !asked[1].NoSession {
		t.Errorf("cross-port redirect: asked=%+v got=%+v", asked, r2)
	}
}

func TestWebPrivateHost(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "app.localhost": true, "127.0.0.1": true, "::1": true, "10.1.2.3": true,
		"192.168.0.10": true, "172.16.0.1": true, "169.254.169.254": true, "0.0.0.0": true,
		// RFC 6598 shared address space: Alibaba's metadata service and
		// every Tailscale/CGNAT peer live here, and Go's IsPrivate misses it.
		// Both /10 boundaries are pinned so a widened mask cannot pass.
		"100.64.0.1": true, "100.100.100.200": true, "100.127.255.255": true,
		"100.63.255.255": false, "100.128.0.0": false,
		// IETF protocol assignments and benchmarking: never a public peer.
		"192.0.0.9": true, "198.18.0.1": true, "198.19.255.255": true, "198.20.0.1": false,
		// A zoned literal (RFC 6874 %25 in a URL) is still that address; the
		// zone picks an interface and must not hide it from the check.
		// net.ParseIP fails on the zone form, so this leans on LookupIP's
		// netip fast path (lookup.go) — pinned so it can never silently skip.
		"::1%lo": true, "fe80::1%eth0": true,
		"8.8.8.8": false, "2606:4700:4700::1111": false, "2001:db8::1%eth0": false,
	} {
		if got := webPrivateHost(host); got != want {
			t.Errorf("webPrivateHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// TestWebFetchCGNATAddressNeedsApproval: 100.64.0.0/10 is where Alibaba's
// metadata service (100.100.100.200) and every Tailscale peer answer. The
// gate must ask for it like any private address and refuse before any
// connection when there is no yes — the address itself is never dialed here.
func TestWebFetchCGNATAddressNeedsApproval(t *testing.T) {
	input := json.RawMessage(`{"op":"fetch","url":"http://100.100.100.200/latest/meta-data/"}`)
	var asked []Question
	deny := func(_ context.Context, q Question) Answer { asked = append(asked, q); return Deny }
	for name, env := range map[string]*Env{"no asker": {}, "denied": {Ask: deny}} {
		r := webTool{}.Run(context.Background(), env, input)
		if !r.IsError || !strings.Contains(r.Content, "private or local") {
			t.Errorf("%s: want a private-address refusal, got %+v", name, r)
		}
	}
	if len(asked) != 1 || asked[0].Kind != "web" || asked[0].CanAlways ||
		!strings.Contains(asked[0].Subject, "100.100.100.200") {
		t.Errorf("want one ask-every-time web question naming the host, got %+v", asked)
	}
}

// TestWebFetchZonedLiteralNeedsApproval: "http://[::1%25lo]/" is a loopback
// literal with a zone. net.ParseIP cannot parse the zoned form, so the ask
// leans on the resolver's fast path and the dialer's own check skips it —
// the gate must hold end to end anyway: denied (or no asker) refuses before
// any connection, approved reaches the host.
func TestWebFetchZonedLiteralNeedsApproval(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("secret"))
	})}
	go srv.Serve(ln)
	defer srv.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	zone := ""
	for _, z := range []string{"lo", "lo0"} { // Linux, then macOS naming
		if c, err := net.Dial("tcp", fmt.Sprintf("[::1%%%s]:%d", z, port)); err == nil {
			c.Close()
			zone = z
			break
		}
	}
	if zone == "" {
		t.Skip("no loopback interface zone to dial through")
	}
	raw := json.RawMessage(fmt.Sprintf(`{"op":"fetch","url":"http://[::1%%25%s]:%d/"}`, zone, port))

	var asked []Question
	deny := func(_ context.Context, q Question) Answer { asked = append(asked, q); return Deny }
	for name, env := range map[string]*Env{"no asker": {}, "denied": {Ask: deny}} {
		r := webTool{}.Run(context.Background(), env, raw)
		if !r.IsError || !strings.Contains(r.Content, "private or local") || strings.Contains(r.Content, "secret") {
			t.Errorf("%s: want a refusal, got %+v", name, r)
		}
	}
	if len(asked) != 1 || asked[0].Kind != "web" || asked[0].CanAlways {
		t.Errorf("want one ask-every-time web question, got %+v", asked)
	}

	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, raw)
	if r.IsError || r.Content != "secret" {
		t.Errorf("approved zoned fetch: %+v", r)
	}
}

// TestWebDataAttrsAreNotLinkAttrs: only a real href/src/alt counts — the
// $attr sits after the real one so a data-* match would win the map.
func TestWebDataAttrsAreNotLinkAttrs(t *testing.T) {
	h := `<p><img src="/real.png" data-src="/lazy.png" alt="pic">` +
		`<a href="https://good" data-href="https://evil">x</a></p>`
	got := webHTMLToMarkdown(h)
	if !strings.Contains(got, "![pic](/real.png)") || !strings.Contains(got, "[x](https://good)") {
		t.Fatalf("data-* attributes leaked into the link markup: %q", got)
	}
	if strings.Contains(got, "lazy.png") || strings.Contains(got, "evil") {
		t.Fatalf("a data-* attribute value was used: %q", got)
	}
}

func TestWebFetchRedirectToOtherPrivateHostAsksAgain(t *testing.T) {
	hop := httptest.NewServer(http.RedirectHandler("http://169.254.169.254/latest", http.StatusFound))
	defer hop.Close()
	var subjects []string
	ask := func(_ context.Context, q Question) Answer {
		subjects = append(subjects, q.Subject)
		if strings.Contains(q.Subject, "169.254") {
			return Deny
		}
		return AllowOnce
	}
	r := webTool{}.Run(context.Background(), &Env{Ask: ask}, json.RawMessage(`{"op":"fetch","url":"`+hop.URL+`/"}`))
	if !r.IsError || len(subjects) != 2 {
		t.Errorf("want a second question for the metadata host, asked %v, got %+v", subjects, r)
	}
}

// TestRedirectSourceIsTheLastHop: a hop's question must name the page that
// redirected there — the last entry of via (net/http hands the chain
// oldest-first), never the URL the fetch started at.
func TestRedirectSourceIsTheLastHop(t *testing.T) {
	mk := func(raw string) *http.Request {
		r, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if redirectSource(nil) != nil {
		t.Fatal("no chain means no source")
	}
	via := []*http.Request{mk("http://a.test/one"), mk("http://b.test/two"), mk("http://c.test/three")}
	if got := redirectSource(via); got == nil || got.Host != "c.test" || got.Path != "/three" {
		t.Fatalf("want the last hop (c.test/three), got %v", got)
	}
}

// TestWebFetchSessionAllow: a private host approved "for this session" is not
// asked about again, and both fetches reach it — the remembered answer still
// fills the dialer's approved addresses.
func TestWebFetchSessionAllow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("secret"))
	}))
	defer srv.Close()
	var asked []Question
	ask := RememberSession(func(_ context.Context, q Question) Answer {
		asked = append(asked, q)
		return AllowSession
	})
	env := &Env{Ask: ask}
	input := json.RawMessage(`{"op":"fetch","url":"` + srv.URL + `/"}`)
	for i := 0; i < 2; i++ {
		if r := (webTool{}).Run(context.Background(), env, input); r.IsError || r.Content != "secret" {
			t.Fatalf("fetch %d: asked=%v got %+v", i, asked, r)
		}
	}
	if len(asked) != 1 {
		t.Fatalf("a session-allowed host must be asked once, asked %d times: %+v", len(asked), asked)
	}
	if asked[0].Kind != "web" || asked[0].SessionExact() || asked[0].NoSession {
		t.Fatalf("question %+v", asked[0])
	}
}

// TestWebFetchRedirectHopToSessionHostStillAsks: only a fetch that STARTS at a
// session-allowed host may skip the prompt. A redirect to that same host while
// fetching something else is a hop — it always asks and offers no session row.
func TestWebFetchRedirectHopToSessionHostStillAsks(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("internal"))
	}))
	defer target.Close()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(target.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	local := "http://localhost:" + port + "/"
	hop := httptest.NewServer(http.RedirectHandler(local, http.StatusFound))
	defer hop.Close()

	var asked []Question
	ask := RememberSession(func(_ context.Context, q Question) Answer {
		asked = append(asked, q)
		return AllowSession
	})
	env := &Env{Ask: ask}
	if r := (webTool{}).Run(context.Background(), env, json.RawMessage(`{"op":"fetch","url":"`+local+`/"}`)); r.IsError || r.Content != "internal" {
		t.Fatalf("first fetch: %+v", r)
	}
	// localhost is now session-allowed, but the hop below starts at 127.0.0.1
	// and is redirected to localhost: that hop must still be asked about.
	r := webTool{}.Run(context.Background(), env, json.RawMessage(`{"op":"fetch","url":"`+hop.URL+`/"}`))
	if r.IsError || r.Content != "internal" {
		t.Fatalf("hop fetch: %+v", r)
	}
	last := asked[len(asked)-1]
	if len(asked) != 3 || last.Subject != "fetch localhost" || !last.NoSession {
		t.Fatalf("the redirect hop must ask with NoSession: %+v", asked)
	}
	// The hop's question shows where the fetch is being sent, and which URL
	// sent it there — not the URL the fetch started at alone.
	if !strings.Contains(last.Detail, local) || !strings.Contains(last.Detail, "redirected from "+hop.URL) {
		t.Fatalf("the hop question must name its target and its source: %q", last.Detail)
	}
	if strings.Contains(asked[0].Detail, "redirected") {
		t.Fatalf("a fetch's own host is not a redirect: %q", asked[0].Detail)
	}
}

// Regression tests for H-18 & web.go:205: special-use IP ranges, fail-closed
// dialer control, per-host approved IP isolation, and URL credential redaction.
func TestWebPrivateHostSpecialRanges(t *testing.T) {
	for _, host := range []string{
		"64:ff9b::169.254.169.254",
		"64:ff9b:1::1",
		"0.1.2.3",
		"::127.0.0.1",
		"::ffff:127.0.0.1",
		"::ffff:8.8.8.8",
		"2002:7f00:0001::1",
		"2001:0::1",
		"240.0.0.1",
		"255.255.255.255",
		"224.0.0.1",
		"ff02::1",
		"fec0::1",
		"::ffff:0:127.0.0.1",
	} {
		if !webPrivateHost(host) {
			t.Errorf("webPrivateHost(%q) = false, want true", host)
		}
	}
}

func TestWebCheckDialAddressFailClosedAndPerHost(t *testing.T) {
	// Malformed or unparseable socket addresses must fail closed.
	if err := webCheckDialAddress("example.com", "not-host-port", nil); err == nil {
		t.Fatal("malformed address must fail closed")
	}
	if err := webCheckDialAddress("example.com", "notanip:80", nil); err == nil {
		t.Fatal("unparseable IP must fail closed")
	}
	// Zoned link-local IPv6 must be refused unless approved for this host.
	if err := webCheckDialAddress("fe80::1%eth0", "[fe80::1%eth0]:80", nil); err == nil {
		t.Fatal("unapproved zoned IPv6 must fail closed")
	}
	// Approving 127.0.0.1 for local.example does not approve it for attacker.example.
	okIPs := map[string]map[netip.Addr]bool{
		"local.example": {netip.MustParseAddr("127.0.0.1"): true},
	}
	if err := webCheckDialAddress("local.example", "127.0.0.1:80", okIPs["local.example"]); err != nil {
		t.Fatalf("approved host should pass: %v", err)
	}
	if err := webCheckDialAddress("attacker.example", "127.0.0.1:80", okIPs["attacker.example"]); err == nil {
		t.Fatal("cross-host okIPs reuse must be refused")
	}
}

func TestWebFetchLogRedactsCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	credURL := strings.Replace(srv.URL, "http://", "http://alice:supersecret@", 1) + "/page"
	log := captureLog(t, slog.LevelDebug)
	r := webTool{}.Run(context.Background(), &Env{Ask: AutoAllow}, json.RawMessage(`{"op":"fetch","url":"`+credURL+`"}`))
	if r.IsError {
		t.Fatalf("fetch failed: %s", r.Content)
	}
	if strings.Contains(log.String(), "supersecret") {
		t.Fatalf("web fetch debug log leaked credentials:\n%s", log.String())
	}
}

// L-2: an unclosed chrome element followed by a closing </main>/</article>/
// </body> must not swallow the rest of a malformed page; and a page with no
// chrome keeps the single-pass result identical.
// L-3: an unclosed <nav> whose subtree is broken by </div> must not swallow a
// following <main> (HTML5 forbids <main> inside nav/aside/header/footer).
func TestWebHTMLUnclosedChromeMain(t *testing.T) {
	lead := "<p>" + strings.Repeat("lead-in content before the broken nav ", 8) + "</p>"
	article := strings.Repeat("real article content after the broken nav ", 10)
	page := `<title>Broken</title><body>` + lead +
		`<div><nav><a href="/">Home</a></div><main><h1>Headline</h1><p>` + article + `</p></main></body>`
	got := webHTMLToMarkdown(page)
	if !strings.Contains(got, "real article content after the broken nav") || !strings.Contains(got, "Headline") {
		t.Fatalf("main after an unclosed nav was swallowed: %q", got[:min(len(got), 200)])
	}
	if strings.Contains(got, "Home") {
		t.Fatalf("chrome nav leaked: %q", got[:min(len(got), 200)])
	}
}

func TestWebHTMLUnclosedChromeRecovers(t *testing.T) {
	body := strings.Repeat("real article content after the broken nav ", 10)
	page := `<title>Broken</title><body><nav>menu marker <p>lost</p></main><p>` + body + `</p></body>`
	got := webHTMLToMarkdown(page)
	if strings.Contains(got, "menu marker") {
		t.Fatalf("chrome inside the unclosed nav leaked after </main> recovery: %q", got[:min(len(got), 120)])
	}
	if !strings.Contains(got, "real article content after the broken nav") {
		t.Fatalf("content after mismatched </main> was swallowed: %q", got)
	}
	// No chrome tags at all: the single prepared pass renders the same page.
	plain := `<p>Hello <b>world</b>!</p>`
	if got := webHTMLToMarkdown(plain); got != "Hello **world**!" {
		t.Fatalf("no-chrome render changed: %q", got)
	}
}
