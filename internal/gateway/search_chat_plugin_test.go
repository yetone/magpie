package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

func besideFakeChatOnly(t *testing.T, id string, up http.Handler) string {
	t.Helper()
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", id)
	t.Setenv("FAKE_CHAT_ONLY", "1")
	t.Cleanup(plugin.Settle)
	testenv.FakeVendor(t, up)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.APIKey(ctx, id, 0, nil, "k1", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	pid := provider.PluginID(id)
	if p, err := provider.Find(pid); err != nil || !p.IsPlugin() || p.PluginProvider() != id {
		t.Fatalf("Find(%s) = %+v, %v", pid, p, err)
	}
	return pid
}

// A plugin whose only API is chat completions (Cursor's) can say its
// upstream answers a client's web search by itself (searches: true,
// feature-detected through magpie.chatSearches): the gateway passes the
// client's search on to it instead of offering magpie's web_search beside
// it, respects SearchAll, never picks or lists it as a searcher for other
// models, and reports it to another magpie as "magpie" rather than "native"
// so a peer magpie forwards direct searches for its models without picking
// them as a searcher.
func TestChatOnlyPluginSearchesWhenSaid(t *testing.T) {
	t.Setenv("FAKE_CHAT_SEARCHES", "1")
	var mu sync.Mutex
	var bodies []string
	pid := besideFakeChatOnly(t, "cursor", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		var q struct {
			Stream   bool              `json:"stream"`
			Tools    []json.RawMessage `json:"tools"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(b, &q)
		hasToolResult := slices.ContainsFunc(q.Messages, func(m struct {
			Role string `json:"role"`
		}) bool {
			return m.Role == "tool"
		})
		if q.Stream && strings.Contains(string(b), `"name":"web_search"`) && !hasToolResult {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"latest go\"}"}}]},"finish_reason":"tool_calls"}]}`,
				`data: [DONE]`))
			return
		}
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"id":"c2","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"Go 1.27.1 is out."},"finish_reason":"stop"}]}`,
				`data: [DONE]`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c3","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"Go 1.27.1 is out."},"finish_reason":"stop"}]}`)
	}))

	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Speaks(), []provider.Protocol{provider.Chat}) {
		t.Fatalf("Speaks = %v, want [chat]", p.Speaks())
	}
	if !searchesItself(*p, provider.Chat) || searchesItself(*p, provider.Anthropic) || searchesItself(*p, provider.Responses) {
		t.Fatalf("searchesItself: chat=%v anthropic=%v responses=%v",
			searchesItself(*p, provider.Chat), searchesItself(*p, provider.Anthropic), searchesItself(*p, provider.Responses))
	}
	if partSearcher(*p) {
		t.Error("partSearcher = true for a chat-only plugin with searches: true")
	}
	if r := searchRank(*p); r >= 0 {
		t.Errorf("searchRank = %d, want -1", r)
	}
	if r, manual := namedSearcherRank(*p); r >= 0 || manual {
		t.Errorf("namedSearcherRank = (%d, %v), want (-1, false)", r, manual)
	}
	for _, c := range Searchers() {
		if c.Provider.ID == pid {
			t.Errorf("Searchers() offers chat-only plugin %s", pid)
		}
	}
	for _, r := range RelaysSaidToSearch() {
		if r.ID == pid {
			t.Errorf("RelaysSaidToSearch() lists chat-only plugin %s", pid)
		}
	}
	for _, hasMagpieSearcher := range []bool{true, false} {
		if got := webSearchOf(provider.Entry{Provider: p, Model: "fake-1"}, hasMagpieSearcher); got != searchMagpie {
			t.Errorf("webSearchOf(magpie=%v) = %q, want %q", hasMagpieSearcher, got, searchMagpie)
		}
	}

	var tavilyAsked atomic.Int32
	tavily := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tavilyAsked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"query":"x","results":[{"title":"Go","url":"https://go.dev/dl/","content":"go1.27.1","score":0.9}]}`)
	}))
	defer tavily.Close()

	forgetSearchKeys()
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-good-0001", URL: tavily.URL}); err != nil {
		t.Fatal(err)
	}
	setAll := func(on bool) {
		t.Helper()
		st := settings.Load()
		st.SearchAll = on
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
	}
	post := func(path, body string) string {
		t.Helper()
		mu.Lock()
		bodies = nil
		mu.Unlock()
		tavilyAsked.Store(0)
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Go 1.27.1 is out.") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		mu.Lock()
		defer mu.Unlock()
		if len(bodies) == 0 {
			t.Fatalf("%s: plugin received no request", path)
		}
		return bodies[0]
	}

	setAll(false)

	// 1. Streamed Chat with web_search_options: {} goes straight through without magpie's tool.
	got := post("/v1/chat/completions", `{"model":"`+pid+`/fake-1","stream":true,"web_search_options":{},"messages":[{"role":"user","content":"latest go?"}]}`)
	if tavilyAsked.Load() != 0 || !strings.Contains(got, `"web_search_options":{}`) || strings.Contains(got, `"function"`) {
		t.Fatalf("chat stream web_search_options: tavily=%d body=%s", tavilyAsked.Load(), got)
	}

	// 2. Streamed Chat with tools: [{type: "web_search_preview"}] relays as sent without magpie's tool.
	got = post("/v1/chat/completions", `{"model":"`+pid+`/fake-1","stream":true,"tools":[{"type":"web_search_preview"}],"messages":[{"role":"user","content":"latest go?"}]}`)
	if tavilyAsked.Load() != 0 || !strings.Contains(got, `"web_search_preview"`) || strings.Contains(got, `"function"`) {
		t.Fatalf("chat stream web_search_preview: tavily=%d body=%s", tavilyAsked.Load(), got)
	}

	// 3. Chat with Google-shaped search tools takes the translation path: strips the nameless Google tool and sends web_search_options: {}.
	for _, gtool := range []string{`{"googleSearch":{}}`, `{"type":"google_search"}`} {
		got = post("/v1/chat/completions", `{"model":"`+pid+`/fake-1","stream":true,"tools":[`+gtool+`],"messages":[{"role":"user","content":"latest go?"}]}`)
		if tavilyAsked.Load() != 0 || !strings.Contains(got, `"web_search_options":{}`) || strings.Contains(got, `"tools"`) {
			t.Fatalf("chat google tool %s: tavily=%d body=%s", gtool, tavilyAsked.Load(), got)
		}
	}

	// 4. Anthropic /v1/messages and Responses /v1/responses translate to Chat with web_search_options: {}.
	got = post("/v1/messages", `{"model":"`+pid+`/fake-1","max_tokens":200,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"latest go?"}]}`)
	if tavilyAsked.Load() != 0 || !strings.Contains(got, `"web_search_options":{}`) || strings.Contains(got, `"tools"`) {
		t.Fatalf("anthropic to chat plugin: tavily=%d body=%s", tavilyAsked.Load(), got)
	}
	got = post("/v1/responses", `{"model":"`+pid+`/fake-1","stream":false,"tools":[{"type":"web_search"}],"input":"latest go?"}`)
	if tavilyAsked.Load() != 0 || !strings.Contains(got, `"web_search_options":{}`) || strings.Contains(got, `"tools"`) {
		t.Fatalf("responses to chat plugin: tavily=%d body=%s", tavilyAsked.Load(), got)
	}
	got = post("/v1beta/models/"+pid+"/fake-1:generateContent", `{"tools":[{"googleSearch":{}}],"contents":[{"role":"user","parts":[{"text":"latest go?"}]}]}`)
	if tavilyAsked.Load() != 0 || !strings.Contains(got, `"web_search_options":{}`) || strings.Contains(got, `"tools"`) {
		t.Fatalf("gemini to chat plugin: tavily=%d body=%s", tavilyAsked.Load(), got)
	}

	// 5. Chat without search (omitted or null web_search_options) sends no active web_search_options.
	got = post("/v1/chat/completions", `{"model":"`+pid+`/fake-1","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
	if strings.Contains(got, `"web_search_options"`) {
		t.Fatalf("chat without search added web_search_options: %s", got)
	}

	// 6. SearchAll on with Tavily ready: magpie searches for it and withholds web_search_options.
	setAll(true)
	got = post("/v1/chat/completions", `{"model":"`+pid+`/fake-1","stream":true,"web_search_options":{},"messages":[{"role":"user","content":"latest go?"}]}`)
	if tavilyAsked.Load() == 0 || strings.Contains(got, `"web_search_options"`) || !strings.Contains(got, `"name":"web_search"`) {
		t.Fatalf("SearchAll on: tavily=%d body=%s", tavilyAsked.Load(), got)
	}

	// 7. SearchAll on, but magpie has no searcher or search API: the plugin keeps its own search.
	if err := provider.RemoveSearchAPI("tavily"); err != nil {
		t.Fatal(err)
	}
	st := settings.Load()
	st.Searcher = "off"
	_ = settings.Save(st)
	got = post("/v1/chat/completions", `{"model":"`+pid+`/fake-1","stream":false,"web_search_options":{},"messages":[{"role":"user","content":"latest go?"}]}`)
	if !strings.Contains(got, `"web_search_options":{}`) || strings.Contains(got, `"name":"web_search"`) {
		t.Fatalf("SearchAll on without magpie searcher: body=%s", got)
	}
}

// A chat-only plugin that doesn't set searches: true still gets magpie's
// web_search tool, and a custom key+URL provider with Searches: true keeps
// searching on Anthropic/Responses rather than Chat (and a chat-only custom
// key+URL provider with Searches: true stays in RelaysSaidToSearch).
func TestChatPluginWithoutSearchesAndCustomRelayUnchanged(t *testing.T) {
	var mu sync.Mutex
	var got string
	pid := besideFakeChatOnly(t, "plainchat", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		if got == "" {
			got = string(b)
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`,
			`data: [DONE]`))
	}))
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	if searchesItself(*p, provider.Chat) {
		t.Fatal("plain chat plugin without searches: true reported searchesItself on Chat")
	}
	tavily := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"query":"x","results":[{"title":"Go","url":"https://go.dev/dl/","content":"go1.27.1","score":0.9}]}`)
	}))
	defer tavily.Close()
	forgetSearchKeys()
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-good-0001", URL: tavily.URL}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"`+pid+`/fake-1","stream":true,"web_search_options":{},"messages":[{"role":"user","content":"latest go?"}]}`)))
	if rec.Code != 200 || !strings.Contains(got, `"name":"web_search"`) {
		t.Fatalf("plain chat plugin: %d body=%s", rec.Code, got)
	}

	relay := provider.Provider{ID: "myrelay", Name: "MyRelay", Key: "sk-x", Chat: "https://relay.invalid/v1", Anthropic: "https://relay.invalid", Models: []string{"claude-sonnet-5"}, Searches: true}
	if searchesItself(relay, provider.Chat) || !searchesItself(relay, provider.Anthropic) {
		t.Fatalf("custom relay searchesItself: chat=%v anthropic=%v", searchesItself(relay, provider.Chat), searchesItself(relay, provider.Anthropic))
	}
	chatRelay := provider.Provider{ID: "chatrelay", Name: "ChatRelay", Key: "sk-y", Chat: "https://chatrelay.invalid/v1", Models: []string{"gpt-5"}, Searches: true}
	if err := provider.Save(chatRelay); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(RelaysSaidToSearch(), func(x provider.Provider) bool { return x.ID == "chatrelay" }) {
		t.Fatal("chat-only custom provider with Searches: true dropped out of RelaysSaidToSearch()")
	}
}
