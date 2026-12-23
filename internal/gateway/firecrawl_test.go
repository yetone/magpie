package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// deepTutorAsks is what DeepTutor 1.7.7's Firecrawl provider posts for a
// search (deeptutor/services/search/providers/firecrawl.py).
const deepTutorAsks = `{"query":"latest go","limit":5,"sources":[{"type":"web"}],"timeout":60000}`

type firecrawlReply struct {
	Success bool
	Error   string
	Data    struct {
		Web []struct{ URL, Title, Description string }
	}
}

// firecrawlPost asks h for path with body, from addr, with hdr as name,
// value pairs ("Host" the request's own).
func firecrawlPost(t *testing.T, h http.Handler, method, path, addr, body string, hdr ...string) (int, firecrawlReply, string) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr, r.Host = addr, "127.0.0.1:3425"
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			r.Host = hdr[i+1]
			continue
		}
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out firecrawlReply
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Body.String()
}

// manyPages is a SearXNG that finds eight pages, and the user's search.
func manyPages(t *testing.T) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var found []map[string]string
		for i := 1; i <= 8; i++ {
			found = append(found, map[string]string{"title": fmt.Sprint("Page ", i), "url": fmt.Sprintf("https://example.com/%d", i), "content": fmt.Sprint("What page ", i, " says.")})
		}
		json.NewEncoder(w).Encode(map[string]any{"results": found})
	}))
	t.Cleanup(up.Close)
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "searxng", URL: up.URL}); err != nil {
		t.Fatal(err)
	}
}

const agentHere = "127.0.0.1:50000"

// anan_0615 on X: DeepTutor connected to magpie still asked for a search
// API key of its own. Its Firecrawl provider, given magpie's address,
// searches with the search the user set up in magpie, and reads the pages
// as Firecrawl's; the search is one row of the request log.
func TestFirecrawlSearchServesTheUsersSearch(t *testing.T) {
	fresh(t)
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	_, secrets := newCaller(t, "Laptop")
	h := lanGuard(New().Handler())
	code, got, body := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, deepTutorAsks, "Authorization", "Bearer "+secrets[0])
	if code != 200 || strings.TrimSpace(body) != `{"data":{"web":[{"url":"https://go.dev/dl/","title":"Go downloads","description":"go1.27.1 is the latest release."}]},"success":true}` || !got.Success {
		t.Fatalf("%d %s", code, body)
	}
	if strings.Join(apis.asked, "|") != "tavily: latest go" {
		t.Fatalf("asked %q", apis.asked)
	}
	rows := mcpRows(t)
	if len(rows) != 1 || rows[0].Requested != "web_search" || rows[0].Host != "magpie-web-search" || rows[0].Endpoint != FirecrawlSearchPath || rows[0].Error != "" || rows[0].CallerKeyName != "Laptop" {
		t.Fatalf("rows %+v", rows)
	}
	if _, text := loggedRows(t); strings.Contains(text, "latest go") {
		t.Fatalf("the query was kept: %s", text)
	}
}

// The count asked for is given, held to magpie's own most; with none
// named, the count the user set.
func TestFirecrawlSearchHonoursTheCount(t *testing.T) {
	fresh(t)
	manyPages(t)
	h := lanGuard(New().Handler())
	st := settings.Load()
	st.SearchCount = 6
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]int{
		`{"query":"q","limit":3}`: 3, `{"query":"q","limit":1}`: 1, `{"query":"q","limit":100}`: 8, `{"query":"q","limit":0}`: 1, `{"query":"q"}`: 6,
	} {
		_, got, raw := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, body)
		if len(got.Data.Web) != want || got.Data.Web[0].URL != "https://example.com/1" || got.Data.Web[0].Description != "What page 1 says." {
			t.Errorf("%s: %d pages, not %d: %s", body, len(got.Data.Web), want, raw)
		}
	}
}

// A search that isn't done is an error that says why, never an empty list
// that reads as a web with nothing on the question; and the request log
// has it, since DeepTutor goes on to another search without a word.
func TestFirecrawlSearchSaysWhyItFailed(t *testing.T) {
	fresh(t)
	h := lanGuard(New().Handler())
	ask := func(want int, why string) {
		t.Helper()
		code, got, body := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, deepTutorAsks)
		if code != want || got.Success || !strings.Contains(got.Error, why) || strings.Contains(body, `"data"`) {
			t.Errorf("%d %s, not %d with %q", code, body, want, why)
		}
		rows := mcpRows(t)
		if len(rows) == 0 || !strings.Contains(rows[len(rows)-1].Error, why) || rows[len(rows)-1].Endpoint != FirecrawlSearchPath {
			t.Errorf("the request log says %+v, not %q", rows, why)
		}
	}
	ask(503, "Settings → Models → Web search")
	apis := newSearchAPIs(t)
	apis.broken = true
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	ask(502, "down")
	none := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"results":[]}`) }))
	defer none.Close()
	provider.RemoveSearchAPI("tavily")
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "searxng", URL: none.URL}); err != nil {
		t.Fatal(err)
	}
	ask(502, "found nothing")
	withoutSearch(t)
	ask(503, "Plugins › Built-in")
}

// What isn't a search of the web's pages is refused in words, and the rest
// of Firecrawl's API as not supported, not as a wrong address.
func TestFirecrawlAnswersTheSearchOnly(t *testing.T) {
	fresh(t)
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	for _, c := range []struct {
		method, path, body string
		code               int
		why                string
	}{
		{"POST", FirecrawlSearchPath, `nope`, 400, "isn't a Firecrawl search"},
		{"POST", FirecrawlSearchPath, `{"query":"  "}`, 400, "needs a query"},
		{"POST", FirecrawlSearchPath, `{"query":"q","sources":[{"type":"images"}]}`, 501, "web pages only"},
		{"POST", FirecrawlSearchPath, `{"query":"q","sources":["news"]}`, 501, "web pages only"},
		{"GET", FirecrawlSearchPath, ``, 501, "doesn't support GET /firecrawl/v2/search"},
		{"POST", FirecrawlPath + "/v2/scrape", `{"url":"https://go.dev/"}`, 501, "doesn't support POST /firecrawl/v2/scrape"},
		{"POST", FirecrawlPath + "/v2/crawl", `{}`, 501, "it answers the search only (POST /firecrawl/v2/search)"},
		{"POST", FirecrawlPath + "/v1/search", `{"query":"q"}`, 501, "doesn't support"},
	} {
		code, got, body := firecrawlPost(t, h, c.method, c.path, agentHere, c.body)
		if code != c.code || got.Success || !strings.Contains(got.Error, c.why) {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, code, body)
		}
	}
	if len(apis.asked) != 0 {
		t.Fatalf("searched: %q", apis.asked)
	}
	// both ways Firecrawl's docs write a source, and page contents asked
	// for beside the search, which are passed over
	for _, body := range []string{`{"query":"q","sources":["web"]}`, `{"query":"q","sources":[{"type":"news"},{"type":"web"}],"scrapeOptions":{"formats":[{"type":"markdown"}]}}`} {
		if code, got, raw := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, body); code != 200 || len(got.Data.Web) != 1 || strings.Contains(raw, "markdown") {
			t.Errorf("%s: %d %s", body, code, raw)
		}
	}
	if code, _, _ := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, `{"query":"`+strings.Repeat("q", 1<<20)+`"}`); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body past the limit: %d", code)
	}
}

// The route spends the user's search, so it is held as the search MCP
// server is: another computer needs a shared magpie and a gateway key, and
// a web page (another site's, an opaque one, one rebound to 127.0.0.1, one
// on this computer) is turned away before anything is searched.
func TestFirecrawlSearchGuarded(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	const there = "192.0.2.7:4000"
	ask := func(addr string, hdr ...string) int {
		t.Helper()
		code, _, _ := firecrawlPost(t, h, "POST", FirecrawlSearchPath, addr, deepTutorAsks, hdr...)
		return code
	}
	if code := ask(there); code != 403 {
		t.Errorf("not shared: %d", code)
	}
	_, secrets := newCaller(t, "Laptop") // shares magpie
	for name, c := range map[string]struct {
		addr string
		hdr  []string
	}{
		"another computer, no key":       {there, nil},
		"another computer, a wrong key":  {there, []string{"Authorization", "Bearer sk-magpie-wrong"}},
		"another site's page":            {agentHere, []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}},
		"an opaque page":                 {agentHere, []string{"Origin", "null", "Sec-Fetch-Site", "cross-site"}},
		"a page on this computer":        {agentHere, []string{"Origin", "http://localhost:5173", "Sec-Fetch-Site", "same-site"}},
		"magpie's own origin":            {agentHere, []string{"Origin", "http://127.0.0.1:3425", "Sec-Fetch-Site", "same-origin"}},
		"a rebound page":                 {agentHere, []string{"Host", "rebind.attacker.example:3425", "Origin", "http://rebind.attacker.example:3425", "Sec-Fetch-Site", "same-origin"}},
		"a rebound page, no Origin":      {agentHere, []string{"Host", "rebind.attacker.example:3425", "Sec-Fetch-Site", "same-origin"}},
		"a rebound page, its browser":    {agentHere, []string{"Host", "rebind.attacker.example:3425", "User-Agent", "Mozilla/5.0 (Macintosh)"}},
		"an opaque page, a wrong key":    {agentHere, []string{"Origin", "null", "Authorization", "Bearer sk-magpie-wrong"}},
		"another site's, another's path": {there, []string{"Origin", "https://evil.example"}},
	} {
		if code := ask(c.addr, c.hdr...); code != 401 && code != 403 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if len(apis.asked) != 0 {
		t.Fatalf("searched for a refused request: %q", apis.asked)
	}
	if code := ask(there, "Authorization", "Bearer "+secrets[0]); code != 200 {
		t.Errorf("shared, with its key: %d", code)
	}
}

// A key may search here when it may use magpie's web search as an MCP
// tool, and not else: no second rule. A key held to some models isn't held
// by them, one for models only or for other servers doesn't search.
func TestFirecrawlSearchFollowsTheKeysMCP(t *testing.T) {
	fresh(t)
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	for name, c := range map[string]struct {
		op    string
		set   access.Change
		wants bool
	}{
		"held to one model":        {"models-key", access.Change{Models: []string{"plan/m1"}}, true},
		"for MCP servers only":     {"models-key", access.Change{Models: []string{access.NoModels}}, true},
		"for models only":          {"mcp-key", access.Change{MCP: []string{access.NoMCP}}, false},
		"held to another server":   {"mcp-key", access.Change{MCP: []string{"github"}}, false},
		"held to web search":       {"mcp-key", access.Change{MCP: []string{"magpie-web-search"}}, true},
		"held to its web_search":   {"mcp-key", access.Change{MCP: []string{"magpie-web-search/web_search"}}, true},
		"held to its web_fetch":    {"mcp-key", access.Change{MCP: []string{"magpie-web-search/web_fetch"}}, false},
		"for reading the use only": {"access-key", access.Change{ReadOnly: true}, false},
	} {
		keys, secrets := newCaller(t, name)
		c.set.Key = keys[0].ID
		if _, err := access.Update(c.op, c.set); err != nil {
			t.Fatal(name, err)
		}
		auth := []string{"Authorization", "Bearer " + secrets[0]}
		apis.asked = nil
		code, _, body := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, deepTutorAsks, auth...)
		tool := mcpPost(h, agentHere, mcpSearchCall, auth...)
		byTool := tool.Code == 200 && !strings.Contains(tool.Body.String(), `"error"`) && !strings.Contains(tool.Body.String(), `"isError":true`)
		if (code == 200) != c.wants || byTool != c.wants || code != 200 && code != 403 {
			t.Errorf("a key %s: %d %s; the MCP tool %d %s", name, code, body, tool.Code, tool.Body)
		}
		if !c.wants && len(apis.asked) != 0 {
			t.Errorf("a key %s searched: %q", name, apis.asked)
		}
		// A key for models only is told so, with how its owner changes it.
		if name == "for models only" && !strings.Contains(body, KeyNoMCPCode) {
			t.Errorf("a key %s: %s, want %s", name, body, KeyNoMCPCode)
		}
	}
}

// A key past its limit searches no more, and is told which limit; a key
// held to one while key limits are off is refused too.
func TestFirecrawlSearchHeldToKeyLimit(t *testing.T) {
	fresh(t)
	budget.Forget()
	pinLimitClock(t)
	limitedUpstream(t, 0)
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 700})
	h := lanGuard(New().Handler())
	auth := []string{"Authorization", "Bearer " + secrets[0]}
	if code, _, body := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, deepTutorAsks, auth...); code != 200 {
		t.Fatalf("within its limit: %d %s", code, body)
	}
	for range 2 {
		if code, _, body := firecrawlPost(t, h, "POST", "/v1/chat/completions", agentHere, chatReq, auth...); code != 200 {
			t.Fatal(code, body)
		}
	}
	apis.asked = nil
	if code, _, body := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, deepTutorAsks, auth...); code != 429 || !strings.Contains(body, "Capped") {
		t.Fatalf("a spent key: %d %s", code, body)
	}
	if rec := lastUsage(t); !rec.Rejected || rec.Endpoint != FirecrawlSearchPath || rec.CallerKeyID != keys[0].ID {
		t.Fatalf("its refusal recorded as %+v", rec)
	}
	withoutLimits(t)
	if code, _, body := firecrawlPost(t, h, "POST", FirecrawlSearchPath, agentHere, deepTutorAsks, auth...); code != 503 {
		t.Fatalf("key limits off: %d %s", code, body)
	}
	if len(apis.asked) != 0 {
		t.Fatalf("a spent key searched: %q", apis.asked)
	}
}

// What is masked on its way to the search is given back to the agent that
// wrote it.
func TestFirecrawlSearchQueryMasked(t *testing.T) {
	const phone = "13812345678"
	fresh(t)
	if err := settings.Save(settings.Settings{RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	var asked string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("q")
		json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"title": "About " + asked, "url": "https://example.com/", "content": "Results for " + asked}}})
	}))
	defer api.Close()
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "searxng", URL: api.URL}); err != nil {
		t.Fatal(err)
	}
	_, got, body := firecrawlPost(t, lanGuard(New().Handler()), "POST", FirecrawlSearchPath, agentHere, `{"query":"`+phone+`"}`)
	if strings.Contains(asked, phone) || !strings.Contains(asked, "{{PHONE_") {
		t.Fatalf("the search API was asked %q", asked)
	}
	if len(got.Data.Web) != 1 || got.Data.Web[0].Title != "About "+phone || got.Data.Web[0].Description != "Results for "+phone {
		t.Fatalf("the agent got %s", body)
	}
}

// With a provider's model searching, what it said of the pages is on them:
// a page found is no answer by its title alone.
func TestFirecrawlSearchByAProvidersModel(t *testing.T) {
	searchSandbox(t)
	ds := newFakeDeepSeek(t)
	searchesOn(t, provider.Responses, ds.URL)
	save(t, provider.Provider{ID: "ds", Name: "DeepSeek", Key: "k", Chat: ds.URL + "/v1", Responses: ds.URL + "/v1", Models: []string{"deepseek-flash"}})
	st := settings.Load()
	st.Searcher = ""
	settings.Save(st)
	code, got, body := firecrawlPost(t, lanGuard(New().Handler()), "POST", FirecrawlSearchPath, agentHere, `{"query":"今天上海天气","limit":5}`)
	if code != 200 || len(got.Data.Web) != 1 || got.Data.Web[0].URL != "https://www.weather.com.cn/weather/101020100.shtml" || got.Data.Web[0].Description != "上海今天小雨，22/17℃。" {
		t.Fatalf("%d %s", code, body)
	}
}

// The report's lines go to the pages they are of, all of them, as they
// were written.
func TestFirecrawlPagesSayTheReport(t *testing.T) {
	a, b, c := Hit{Title: "A", URL: "https://a.example/x"}, Hit{Title: "B", URL: "https://b.example/"}, Hit{Title: "C", URL: "https://c.example/z", Cited: "C's own words."}
	for name, tc := range map[string]struct {
		hits   []Hit
		report string
		most   int
		want   []firecrawlPage
	}{
		"no report": {[]Hit{c, a, c}, "", 5, []firecrawlPage{{c.URL, "C", "C's own words."}, {a.URL, "A", ""}}},
		"one line a page, in the report's order": {[]Hit{a, b, c},
			"- B is 2 (https://b.example)\n- A is 1 https://a.example/x.", 5,
			[]firecrawlPage{{b.URL, "B", "- B is 2 (https://b.example)"}, {a.URL, "A", "- A is 1 https://a.example/x."}, {c.URL, "C", "C's own words."}}},
		"facts over the page's own line": {[]Hit{a, b},
			"## First\nIt is 1.\nA — https://a.example/x\n\n## Second\nIt is 2.\n[B](https://b.example/)", 5,
			[]firecrawlPage{{a.URL, "A", "## First\nIt is 1."}, {b.URL, "B", "## Second\nIt is 2."}}},
		"facts under it": {[]Hit{a, b},
			"1. A — https://a.example/x\n   It is 1.\n2. B — https://b.example/\n   It is 2.", 5,
			[]firecrawlPage{{a.URL, "A", "1. A — https://a.example/x\n   It is 1."}, {b.URL, "B", "2. B — https://b.example/\n   It is 2."}}},
		"an answer, then its pages": {[]Hit{a, b},
			"It is 3 in all.\n\nA — https://a.example/x\nB — https://b.example/", 5,
			[]firecrawlPage{{a.URL, "A", "It is 3 in all."}, {b.URL, "B", ""}}},
		"a line of two pages": {[]Hit{a, b},
			"Both say 1: https://b.example/ and https://a.example/x", 5,
			[]firecrawlPage{{b.URL, "B", "Both say 1: https://b.example/ and https://a.example/x"}, {a.URL, "A", "Both say 1: https://b.example/ and https://a.example/x"}}},
		"names none of them": {[]Hit{c, a}, "It is 1.\nIt is 2.", 5,
			[]firecrawlPage{{c.URL, "C", "It is 1.\nIt is 2.\nC's own words."}, {a.URL, "A", ""}}},
		"held to the count": {[]Hit{a, b, c}, "It is 2: https://b.example/", 1,
			[]firecrawlPage{{b.URL, "B", "It is 2: https://b.example/"}}},
		"no pages but the report's": {nil, "上海今天小雨，见 https://a.example/x。更多：[B 天气](https://b.example/w_(x)).", 5,
			[]firecrawlPage{{a.URL, a.URL, "上海今天小雨，见 https://a.example/x。更多：[B 天气](https://b.example/w_(x))."},
				{"https://b.example/w_(x)", "B 天气", "上海今天小雨，见 https://a.example/x。更多：[B 天气](https://b.example/w_(x))."}}},
		"nothing": {nil, "I couldn't find it.", 5, nil},
	} {
		if got := firecrawlPages(tc.hits, tc.report, tc.most); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}
