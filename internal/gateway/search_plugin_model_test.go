package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A plugin that marks a model of its list as one that searches the web by
// itself (m.searches) is offered in Settings' searcher picker with that
// model alone, is the searcher magpie picks when nothing better is on, and
// searches when asked in plain words. Every plugin's provider was left out
// of the picker whatever its models did, so Trae's search model couldn't
// be picked (01huadalang on Discord, 10-20).
func TestPluginSearchModelIsASearcher(t *testing.T) {
	t.Setenv("FAKE_SEARCHER", "1")
	var mu sync.Mutex
	var asked []string
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q struct {
			Model string            `json:"model"`
			Tools []json.RawMessage `json:"tools"`
		}
		json.Unmarshal(b, &q)
		mu.Lock()
		asked = append(asked, r.URL.Path+" "+q.Model)
		mu.Unlock()
		if q.Model != "fake-search" || len(q.Tools) > 0 {
			http.Error(w, `{"error":{"message":"unexpected"}}`, 400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"上海今天小雨，22/17℃。来源：https://www.weather.com.cn/weather/101020100.shtml"},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))

	var offered []string
	for _, c := range Searchers() {
		for _, m := range c.Models {
			offered = append(offered, c.Provider.ID+"/"+m.ID)
		}
		if c.Provider.ID == pid && (c.Small != "fake-search" || c.ManualOnly) {
			t.Fatalf("the plugin searches with %q, manual only %v", c.Small, c.ManualOnly)
		}
	}
	if !slices.Equal(offered, []string{pid + "/fake-search"}) {
		t.Fatalf("the picker offers %v, want the plugin's fake-search alone", offered)
	}
	p, m, ok := searcher()
	if !ok || p.ID != pid || m != "fake-search" {
		t.Fatalf("searcher = %s %s %v", p.ID, m, ok)
	}
	// and a Remote magpie's list says it searches natively, so a magpie
	// that has this one as its Remote magpie may pick it too (#7475),
	// and the plugin's other models are searched for
	if got := webSearchOf(provider.Entry{Provider: &p, Model: "fake-search"}, true); got != searchNative {
		t.Errorf("the plugin's search model is listed web_search %q, want %q", got, searchNative)
	}
	for _, other := range p.Available() {
		if other.ID == "fake-search" {
			continue
		}
		if got := webSearchOf(provider.Entry{Provider: &p, Model: other.ID}, true); got == searchNative {
			t.Errorf("the plugin's %s is listed web_search %q", other.ID, got)
		}
	}

	said, _, err := New().webSearch(context.Background(), "今天上海天气")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "22/17℃") {
		t.Fatalf("the search said %q", said)
	}
	mu.Lock()
	got := slices.Clone(asked)
	mu.Unlock()
	if !slices.Equal(got, []string{"/v1/chat/completions fake-search"}) {
		t.Fatalf("the vendor was asked %q", got)
	}
}

// A plugin that acts only when asked (provider.AskedOnly: agy-cli) and
// says its upstream searches (agy's own search_web) is sent the client's
// web_search as sent (tmr11235 on X: agy-cli's Gemini had magpie search
// for it), but is no searcher magpie picks by itself, nor one another
// magpie may pick through this one's list: Google turns away an account it
// sees used outside its own apps. Settings may still name it. The plugin
// says it searches only when this magpie says it keeps to that
// (magpie.askedOnlySearches).
func TestAskedOnlyPluginSearchesOnlyWhenNamed(t *testing.T) {
	t.Setenv("FAKE_SEARCHES_ASKED", "1")
	var mu sync.Mutex
	var tools []string
	pid := besideFake(t, "agy-cli", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q struct {
			Tools []struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"tools"`
		}
		json.Unmarshal(b, &q)
		mu.Lock()
		for _, tl := range q.Tools {
			tools = append(tools, tl.Type+":"+tl.Name)
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":5}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Go 1.27.1 is out."}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`))
	}))
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	if !provider.AskedOnly(p.PluginProvider()) {
		t.Fatalf("%s isn't asked-only", pid)
	}
	if !searchesModel(*p, provider.Anthropic, "fake-claude") {
		t.Fatal("agy-cli's model isn't sent the client's web_search")
	}
	if r := searchRank(*p); r >= 0 {
		t.Errorf("magpie may pick agy-cli to search for other models by itself (rank %d)", r)
	}
	if got, _, ok := autoSearcher(); ok && got.ID == pid {
		t.Error("magpie picked agy-cli as its searcher by itself")
	}
	named := false
	for _, c := range Searchers() {
		if c.Provider.ID != pid {
			continue
		}
		named = true
		if !c.ManualOnly {
			t.Error("agy-cli is in the searcher picker as one magpie picks by itself")
		}
	}
	if !named {
		t.Error("Settings can't name agy-cli as the searcher")
	}
	if q, m, why := namedSearcher(pid + "/fake-claude"); why != "" || q == nil || q.ID != pid || m != "fake-claude" {
		t.Errorf("Settings naming agy-cli/fake-claude: %v %q %q", q, m, why)
	}
	for _, m := range p.Available() {
		if got := webSearchOf(provider.Entry{Provider: p, Model: m.ID}, true); got == searchNative {
			t.Errorf("agy-cli's %s is listed to another magpie as web_search %q", m.ID, got)
		}
	}
	body := `{"model":"` + pid + `/fake-claude","max_tokens":1000,"stream":false,
		"messages":[{"role":"user","content":"Perform a web search for the query: latest go"}],
		"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":8}]}`
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Go 1.27.1 is out.") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(tools, "web_search_20250305:web_search") {
		t.Fatalf("the plugin was sent %v, not the client's web_search", tools)
	}
}
