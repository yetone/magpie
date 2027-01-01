package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// sitesVendor stands for every vendor's host: it keeps the bodies it is
// sent and answers with turns, one a request and the last from then on.
type sitesVendor struct {
	mu    sync.Mutex
	got   []string
	turns []string
}

func (v *sitesVendor) bodies() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.got)
}

func sitesServer(t *testing.T, turns []string, ps ...provider.Provider) (*Server, *sitesVendor) {
	t.Helper()
	fresh(t)
	setHome(t, t.TempDir()) // no signed-in agent searches
	forgetSearchKeys()
	v := &sitesVendor{turns: turns}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		v.mu.Lock()
		v.got = append(v.got, string(b))
		turn := v.turns[min(len(v.got), len(v.turns))-1]
		v.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, turn)
	}))
	t.Cleanup(up.Close)
	for _, p := range ps {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	addr := strings.TrimPrefix(up.URL, "http://")
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
		if !strings.HasPrefix(to, "127.0.0.1:") { // else a fake of its own
			to = addr
		}
		return (&net.Dialer{}).DialContext(ctx, network, to)
	}}}
	return s, v
}

var (
	sitesChatSaid = sse(`data: {"id":"d","choices":[{"index":0,"delta":{"role":"assistant","content":"Done."}}]}`,
		`data: {"id":"d","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`,
		`data: [DONE]`)
	sitesChatSearches = sse(`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"latest go\"}"}},{"index":1,"id":"call_2","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"go news\"}"}}]}}]}`,
		`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":30,"completion_tokens":7}}`,
		`data: [DONE]`)
	sitesAnthropicSaid = sse(`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":5,"output_tokens":1}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Done."}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	sitesResponsesSaid = sse(`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r","object":"response","status":"in_progress","model":"x","output":[]}}`,
		`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"i","role":"assistant","content":[]}}`,
		`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","item_id":"i","output_index":0,"content_index":0,"delta":"Done."}`,
		`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"i","role":"assistant","content":[{"type":"output_text","text":"Done."}]}}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r","object":"response","status":"completed","model":"x","output":[{"type":"message","id":"i","role":"assistant","content":[{"type":"output_text","text":"Done."}]}],"usage":{"input_tokens":5,"output_tokens":4,"total_tokens":9}}}`)
)

// asksToSearch is whether body asks its vendor to search the web itself. A
// function named web_search is magpie's own search, which holds the sites.
func asksToSearch(body string) bool {
	for _, tool := range gjson.Get(body, "tools").Array() {
		if typ := tool.Get("type").String(); typ != "function" && !tool.Get("input_schema").Exists() && strings.Contains(tool.Raw, "search") {
			return true
		}
	}
	return gjson.Get(body, `plugins.#(id=="web")`).Exists() || gjson.Get(body, "web_search_options").Exists()
}

func sitesSaidBy(proto provider.Protocol) string {
	switch proto {
	case provider.Anthropic:
		return sitesAnthropicSaid
	case provider.Responses:
		return sitesResponsesSaid
	}
	return sitesChatSaid
}

// A client's web search held to some sites is held to them on every API it
// is translated to: told in the vendor's own fields where it documents some,
// and not asked to search at all where it can't be told them all.
func TestSearchSitesTranslated(t *testing.T) {
	anthropic := func(model, lists string) (string, string) {
		return "/v1/messages", `{"model":"` + model + `","max_tokens":100,"stream":true,"tools":[{"type":"web_search_20250305","name":"web_search"` + lists + `}],"messages":[{"role":"user","content":"latest go?"}]}`
	}
	responses := func(model, lists string) (string, string) {
		return "/v1/responses", `{"model":"` + model + `","stream":true,"tools":[{"type":"web_search"` + lists + `}],"input":"latest go?"}`
	}
	chat := func(model, lists string) (string, string) {
		return "/v1/chat/completions", `{"model":"` + model + `","stream":true,"tools":[{"type":"web_search"` + lists + `}],"messages":[{"role":"user","content":"latest go?"}]}`
	}
	google := func(model, lists string) (string, string) {
		return "/v1beta/models/" + model + ":streamGenerateContent?alt=sse", `{"tools":[{"googleSearch":{` + strings.TrimPrefix(lists, ",") + `}}],"contents":[{"role":"user","parts":[{"text":"latest go?"}]}]}`
	}
	openAI := provider.Provider{ID: "up", Name: "Up", Key: "k", Responses: "http://api.openai.com/v1", Models: []string{"gpt-5.5"}}
	xai := provider.Provider{ID: "up", Name: "Up", Key: "k", Responses: "http://api.x.ai/v1", Models: []string{"grok-5"}}
	claude := provider.Provider{ID: "up", Name: "Up", Key: "k", Anthropic: "http://api.anthropic.com", Models: []string{"claude-sonnet-5"}}
	router := provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: "http://openrouter.ai/api/v1", Models: []string{"z/some-model"}}
	zhipu := provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: "http://open.bigmodel.cn/api/paas/v4", Models: []string{"glm-5"}}
	six := `"a.com","b.com","c.com","d.com","e.com","f.com"`
	const toolFilters = `tools.#(type=="web_search").filters`
	const claudeTool = `tools.#(name=="web_search")`
	for _, c := range []struct {
		name  string
		p     provider.Provider
		ask   func(model, lists string) (string, string)
		lists string
		at    string // where the sites are in the body sent
		want  string // what is there, "" for no search asked for
	}{
		{"Anthropic to OpenAI, allowed", openAI, anthropic, `,"allowed_domains":["Docs.Python.org"]`, toolFilters, `{"allowed_domains":["docs.python.org"]}`},
		{"Anthropic to OpenAI, blocked", openAI, anthropic, `,"blocked_domains":["bad.example"]`, toolFilters, `{"blocked_domains":["bad.example"]}`},
		{"Anthropic to OpenAI, a path", openAI, anthropic, `,"allowed_domains":["example.com/blog"]`, toolFilters, ""},
		{"Anthropic to xAI, blocked", xai, anthropic, `,"blocked_domains":["bad.example"]`, toolFilters, `{"excluded_domains":["bad.example"]}`},
		{"Anthropic to xAI, more than it takes", xai, anthropic, `,"allowed_domains":[` + six + `]`, toolFilters, ""},
		{"Anthropic to OpenRouter, both", router, anthropic, `,"allowed_domains":["a.com"],"blocked_domains":["x.a.com"]`, `plugins.#(id=="web")`, `{"engine":"exa","exclude_domains":["x.a.com"],"id":"web","include_domains":["a.com"]}`},
		{"Anthropic to Zhipu, none told", zhipu, anthropic, `,"allowed_domains":["a.com"]`, "tools", ""},
		{"Responses to Anthropic, allowed", claude, responses, `,"filters":{"allowed_domains":["a.com"]}`, claudeTool + ".allowed_domains", `["a.com"]`},
		{"Responses to Anthropic, both as one", claude, responses, `,"filters":{"allowed_domains":["a.com","b.com"],"blocked_domains":["b.com"]}`, claudeTool + ".allowed_domains", `["a.com"]`},
		{"Responses to Anthropic, both that one can't say", claude, responses, `,"filters":{"allowed_domains":["a.com"],"blocked_domains":["x.a.com"]}`, claudeTool, ""},
		{"Responses to OpenRouter, blocked", router, responses, `,"filters":{"blocked_domains":["bad.example"]}`, `plugins.#(id=="web").exclude_domains`, `["bad.example"]`},
		{"Chat to Anthropic, blocked", claude, chat, `,"filters":{"blocked_domains":["bad.example"]}`, claudeTool + ".blocked_domains", `["bad.example"]`},
		{"Chat to OpenAI's Responses, on the tool", openAI, chat, `,"blocked_domains":["bad.example"]`, toolFilters + ".blocked_domains", `["bad.example"]`},
		{"Gemini to Anthropic", claude, google, `,"excludeDomains":["bad.example"]`, claudeTool + ".blocked_domains", `["bad.example"]`},
		{"Gemini to OpenAI, as Python names it", openAI, google, `,"exclude_domains":["bad.example"]`, toolFilters + ".blocked_domains", `["bad.example"]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			proto := provider.Chat
			switch {
			case c.p.Anthropic != "":
				proto = provider.Anthropic
			case c.p.Responses != "":
				proto = provider.Responses
			}
			s, v := sitesServer(t, []string{sitesSaidBy(proto)}, c.p)
			path, body := c.ask("up/"+c.p.Models[0], c.lists)
			if code, reply := postTo(t, s, path, body); code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			sent := v.bodies()
			if len(sent) != 1 {
				t.Fatalf("asked %d times: %v", len(sent), sent)
			}
			got := gjson.Get(sent[0], c.at)
			if c.want == "" {
				if asksToSearch(sent[0]) {
					t.Fatalf("asked to search the whole web: %s", sent[0])
				}
				return
			}
			var is, want any
			json.Unmarshal([]byte(got.Raw), &is)
			if err := json.Unmarshal([]byte(c.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(is, want) {
				t.Fatalf("at %s: %s, want %s in %s", c.at, got.Raw, c.want, sent[0])
			}
		})
	}
}

// Without sites named the tools are sent as before.
func TestSearchSitesUnsaidLeavesTools(t *testing.T) {
	for _, shape := range []siteShape{sitesUntold, sitesOpenAI, sitesXAI, sitesAnthropic, sitesBoth, sitesOpenRouter} {
		r := &Request{WebSearch: true, siteShape: shape}
		if !r.hostedSearch() {
			t.Errorf("shape %d: no search asked for", shape)
		}
		if got := r.withSites(map[string]any{"type": "web_search"}); !reflect.DeepEqual(got, map[string]any{"type": "web_search"}) {
			t.Errorf("shape %d: %v", shape, got)
		}
	}
}

// A vendor that can't be told the sites has magpie search for it, several
// searches at once included: what is found elsewhere isn't handed on, and
// the query names the sites.
func TestSearchSitesHeldByMagpiesSearch(t *testing.T) {
	zhipu := provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: "http://open.bigmodel.cn/api/paas/v4", Models: []string{"glm-5"}}
	for _, c := range []struct {
		name, lists string
		found       bool
		asked       string
	}{
		{"allowed", `,"allowed_domains":["go.dev"]`, true, " (site:go.dev)"},
		{"allowed elsewhere", `,"allowed_domains":["python.org"]`, false, " (site:python.org)"},
		{"blocked", `,"blocked_domains":["go.dev"]`, false, " -site:go.dev"},
		{"a path blocked", `,"blocked_domains":["go.dev/dl"]`, false, ""},
		{"another path blocked", `,"blocked_domains":["go.dev/blog"]`, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, v := sitesServer(t, []string{sitesChatSearches, sitesChatSaid}, zhipu)
			apis := newSearchAPIs(t)
			if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
				t.Fatal(err)
			}
			code, reply := postTo(t, s, "/v1/messages", `{"model":"up/glm-5","max_tokens":100,"stream":true,"tools":[{"type":"web_search_20250305","name":"web_search"`+c.lists+`}],"messages":[{"role":"user","content":"latest go?"}]}`)
			if code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			sent := v.bodies()
			if len(sent) != 2 {
				t.Fatalf("asked %d times: %v", len(sent), sent)
			}
			if got := strings.Contains(sent[1], "go1.27.1 is the latest release."); got != c.found {
				t.Errorf("handed the page: %v, want %v: %s", got, c.found, sent[1])
			}
			if got := strings.Contains(reply, "https://go.dev/dl/"); got != c.found {
				t.Errorf("the client is shown the page: %v, want %v: %s", got, c.found, reply)
			}
			apis.mu.Lock()
			defer apis.mu.Unlock()
			slices.Sort(apis.asked)
			if want := []string{"tavily: go news" + c.asked, "tavily: latest go" + c.asked}; !slices.Equal(apis.asked, want) {
				t.Errorf("asked %q, want %q", apis.asked, want)
			}
		})
	}
}

// A site to leave out that can't be read, or a list to search with nothing
// in it that can, is said to the client; the vendor is asked nothing.
func TestSearchSitesThatCantBeRead(t *testing.T) {
	zhipu := provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: "http://open.bigmodel.cn/api/paas/v4", Models: []string{"glm-5"}}
	for _, c := range []struct {
		lists string
		code  int
	}{
		{`,"blocked_domains":["good.example","b@d"]`, 400},
		{`,"allowed_domains":["b@d"]`, 400},
		{`,"allowed_domains":["b@d","good.example"]`, 200},
		{`,"allowed_domains":[]`, 200},
	} {
		s, v := sitesServer(t, []string{sitesChatSaid}, zhipu)
		code, reply := postTo(t, s, "/v1/messages", `{"model":"up/glm-5","max_tokens":100,"stream":true,"tools":[{"type":"web_search_20250305","name":"web_search"`+c.lists+`}],"messages":[{"role":"user","content":"latest go?"}]}`)
		if code != c.code {
			t.Errorf("%s: %d %s", c.lists, code, reply)
		}
		if c.code == 400 && (!strings.Contains(reply, "b@d") || len(v.bodies()) != 0) {
			t.Errorf("%s: said %s, vendor asked %v", c.lists, reply, v.bodies())
		}
	}
}

// Ark's Responses takes no filters, so a Responses client's are kept by
// magpie rather than relayed there to be passed over.
func TestSearchSitesNotRelayedUnread(t *testing.T) {
	ark := provider.Provider{ID: "up", Name: "Up", Key: "k", Responses: "http://" + arkHost + "/api/v3", Models: []string{"doubao-x"}}
	for _, lists := range []string{`,"filters":{"allowed_domains":["a.com"]}`, `,"filters":{"blocked_domains":["a.com"]}`} {
		s, v := sitesServer(t, []string{sitesResponsesSaid}, ark)
		if code, reply := postTo(t, s, "/v1/responses", `{"model":"up/doubao-x","stream":true,"tools":[{"type":"web_search"`+lists+`}],"input":"latest go?"}`); code != 200 {
			t.Fatalf("%d %s", code, reply)
		}
		if sent := v.bodies(); len(sent) != 1 || asksToSearch(sent[0]) {
			t.Errorf("%s: %v", lists, sent)
		}
	}
	s, v := sitesServer(t, []string{sitesResponsesSaid}, ark)
	postTo(t, s, "/v1/responses", `{"model":"up/doubao-x","stream":true,"tools":[{"type":"web_search"}],"input":"latest go?"}`)
	if sent := v.bodies(); len(sent) != 1 || !asksToSearch(sent[0]) {
		t.Errorf("no sites named: %v", sent)
	}
}

// xAI calls blocked_domains excluded_domains: a Responses client's are sent
// by its name, what it reads is relayed as it came.
func TestSearchSitesNamedAsXAIReadsThem(t *testing.T) {
	xai := provider.Provider{ID: "up", Name: "Up", Key: "k", Responses: "http://api.x.ai/v1", Models: []string{"grok-5"}}
	for lists, want := range map[string]string{
		`,"filters":{"blocked_domains":["bad.example"]}`:  `{"excluded_domains":["bad.example"]}`,
		`,"filters":{"excluded_domains":["bad.example"]}`: `{"excluded_domains":["bad.example"]}`,
		`,"filters":{"allowed_domains":["a.com"]}`:        `{"allowed_domains":["a.com"]}`,
	} {
		s, v := sitesServer(t, []string{sitesResponsesSaid}, xai)
		if code, reply := postTo(t, s, "/v1/responses", `{"model":"up/grok-5","stream":true,"tools":[{"type":"web_search"`+lists+`}],"input":"latest go?"}`); code != 200 {
			t.Fatalf("%d %s", code, reply)
		}
		if sent := v.bodies(); len(sent) != 1 || gjson.Get(sent[0], `tools.#(type=="web_search").filters`).Raw != want {
			t.Errorf("%s: %v", lists, sent)
		}
	}
}

// Of the plugins speaking Anthropic's API, Kiro reads the sites its search
// is held to; Antigravity CLI passes them over, so it isn't asked.
func TestSearchSitesOnAnthropicPlugins(t *testing.T) {
	scoped := []byte(`{"model":"m","max_tokens":9,"tools":[{"type":"web_search_20250305","name":"web_search","allowed_domains":["a.com"]}],"messages":[{"role":"user","content":"hi"}]}`)
	open := []byte(strings.Replace(string(scoped), `,"allowed_domains":["a.com"]`, "", 1))
	for id, reads := range map[string]bool{"kiro": true, "agy-cli": false} {
		p := provider.PluginForTest(id, id)
		if got := sitesUnread(p, provider.Anthropic, "m", scoped); got == reads {
			t.Errorf("%s: unread %v", id, got)
		}
		if sitesUnread(p, provider.Anthropic, "m", open) {
			t.Errorf("%s: no sites named, not relayed", id)
		}
		if got := siteShapeOf(p, provider.Anthropic, "m") == sitesAnthropic; got != reads {
			t.Errorf("%s: told %v", id, got)
		}
	}
}

// A Claude subscription's run is handed magpie's search for a search held
// to some sites, as Claude Code's own WebSearch isn't told them; with
// nothing to search with, it searches nothing.
func TestSearchSitesOnClaudeSubscription(t *testing.T) {
	fresh(t)
	setHome(t, t.TempDir())
	forgetSearchKeys()
	ask := func(lists string) (int, bool, []string) {
		t.Helper()
		s := New()
		var web bool
		var tools []string
		start := func(_ context.Context, req *Request) (*subscriptionRun, <-chan Event, error) {
			web = req.WebSearch
			for _, tl := range req.Tools {
				tools = append(tools, tl.Name)
			}
			ch := make(chan Event, 3)
			ch <- Event{Kind: KStart, MsgID: "m1", Model: "claude-sonnet-5"}
			ch <- Event{Kind: KText, Text: "ok"}
			ch <- Event{Kind: KStop, Stop: "stop"}
			close(ch)
			return &subscriptionRun{bridge: s.subscription}, ch, nil
		}
		body := `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"` + lists + `}],"messages":[{"role":"user","content":"latest go?"}]}`
		var u Usage
		code, _ := s.serveSubscription(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body)), provider.Anthropic, "Claude Code", "claude-sonnet-5", "", []byte(body), &u, start)
		return code, web, tools
	}
	if code, web, tools := ask(`,"allowed_domains":["a.com"]`); code != 200 || web || len(tools) != 0 {
		t.Errorf("nothing to search with: %d, its own search %v, tools %v", code, web, tools)
	}
	if code, web, _ := ask(``); code != 200 || !web {
		t.Errorf("no sites named: %d, its own search %v", code, web)
	}
	if code, _, _ := ask(`,"blocked_domains":["b@d"]`); code != 400 {
		t.Errorf("a site that can't be read: %d", code)
	}
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	if code, web, tools := ask(`,"allowed_domains":["a.com"]`); code != 200 || web || len(tools) != 1 {
		t.Errorf("magpie searches: %d, its own search %v, tools %v", code, web, tools)
	}
}

// Interactions' google_search is told on with the sites it names.
func TestSearchSitesOfInteractions(t *testing.T) {
	claude := provider.Provider{ID: "up", Name: "Up", Key: "k", Anthropic: "http://api.anthropic.com", Models: []string{"claude-sonnet-5"}}
	s, v := sitesServer(t, []string{sitesAnthropicSaid}, claude)
	code, reply := postTo(t, s, "/v1beta/interactions", `{"model":"up/claude-sonnet-5","input":"latest go?","tools":[{"type":"google_search","exclude_domains":["bad.example"]}]}`)
	if sent := v.bodies(); len(sent) != 1 || gjson.Get(sent[0], `tools.#(name=="web_search").blocked_domains`).Raw != `["bad.example"]` {
		t.Fatalf("%d %s, sent %v", code, reply, sent)
	}
}

func TestReadSites(t *testing.T) {
	for in, want := range map[string]string{
		"Example.COM": "example.com", "https://example.com/": "example.com", "example.com:443": "example.com",
		"*.example.com": "example.com", "example.com.": "example.com", "site:example.com": "example.com",
		"https://example.com/a/b/?q=1#x": "example.com/a/b", "bücher.de": "xn--bcher-kva.de", "localhost": "localhost",
		"": "", "b@d": "", "a..b": "", "https://": "", "*": "", "a b": "",
	} {
		if got := readSite(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	out, bad := readSites([]string{"a.com"}, []string{"A.com", "b.com", "b@d", "c d"})
	if !slices.Equal(out, []string{"a.com", "b.com"}) || bad != "b@d" {
		t.Errorf("%v, bad %q", out, bad)
	}
	if got := namedSites([]string{"a.com, b.com;c.com", " ", ""}); !slices.Equal(got, []string{"a.com", "b.com", "c.com"}) {
		t.Errorf("several in one: %v", got)
	}
}

// Every name the lists go by is read, wherever in the tool it is.
func TestHoldSearchRaw(t *testing.T) {
	for _, c := range []struct{ tool, allowed, blocked string }{
		{`{"allowed_domains":["a.com"]}`, "a.com", ""},
		{`{"filters":{"allowed_domains":["a.com"],"excluded_domains":["b.com"]}}`, "a.com", "b.com"},
		{`{"include_domains":["a.com"],"exclude_domains":["b.com"]}`, "a.com", "b.com"},
		{`{"web_search":{"search_domain_filter":"a.com"}}`, "a.com", ""},
		{`{"search_domain_filter":["a.com","-b.com"]}`, "a.com", "b.com"},
		{`{"search_domain_filter":["-b.com"]}`, "", "b.com"},
		{`{"excludeDomains":["b.com"]}`, "", "b.com"},
		{`{"allowed_domains":null,"blocked_domains":[]}`, "", ""},
		{`{"allowed_domains":{"a":1}}`, "!", ""},
		{`"text"`, "", ""},
	} {
		var r Request
		r.holdSearchRaw(gjson.Parse(c.tool))
		if c.allowed == "!" {
			if r.sitesRefused() == "" {
				t.Errorf("%s: read as %q", c.tool, r.SearchAllowed)
			}
			continue
		}
		if got := strings.Join(r.SearchAllowed, " "); got != c.allowed {
			t.Errorf("%s: allowed %q", c.tool, got)
		}
		if got := strings.Join(r.SearchBlocked, " "); got != c.blocked {
			t.Errorf("%s: blocked %q", c.tool, got)
		}
		if r.WebSearchScoped != (c.allowed+c.blocked != "") {
			t.Errorf("%s: scoped %v", c.tool, r.WebSearchScoped)
		}
	}
}

func TestHeldSitesHas(t *testing.T) {
	held := func(only, never string) *heldSites {
		return sitesHeld(withScope(context.Background(), scopeHeldTo(strings.Fields(only), strings.Fields(never))))
	}
	for _, c := range []struct {
		only, never, link, title string
		want                     bool
	}{
		{"a.com", "", "https://a.com/x", "", true},
		{"a.com", "", "https://docs.a.com/x", "", true},
		{"a.com", "", "https://A.com:443/x", "", true},
		{"www.a.com", "", "https://a.com/", "", true},
		{"a.com", "", "https://nota.com/", "", false},
		{"a.com", "", "https://a.com.evil.example/", "", false},
		{"a.com", "", "https://evil.example/a.com", "", false},
		{"a.com", "", "https://a.com@evil.example/", "", false},
		{"a.com", "", "ftp://a.com/", "", false},
		{"a.com", "", "", "a.com", false},
		{"a.com/blog", "", "https://a.com/blog/1", "", true},
		{"a.com/blog", "", "https://a.com/blogger", "", false},
		{"a.com/blog", "", "https://a.com/blog/../secret", "", false},
		{"a.com/blog", "", "https://a.com/blog/%2e%2e/secret", "", false},
		{"a.com/blog", "", "https://x.a.com/blog/1", "", false},
		{"a.com/*/news", "", "https://a.com/en/news/1", "", true},
		{"a.com/*/news", "", "https://a.com/en/us/news", "", false},
		{"", "b.com", "https://a.com/", "", true},
		{"", "b.com", "https://x.b.com/", "", false},
		{"", "www.b.com", "https://b.com/", "", false},
		{"", "b.com/ads", "https://b.com/", "", true},
		{"", "b.com/ads", "https://b.com/ADS-2", "", false},
		{"", "b.com/ads", "https://x.b.com/ads", "", false},
		{"a.com", "x.a.com", "https://x.a.com/", "", false},
		{"a.com", "x.a.com", "https://a.com/", "", true},
		{"a.com", "", "https://" + groundingHost + "/r/1", "a.com", true},
		{"a.com", "", "https://" + groundingHost + "/r/1", "b.com", false},
		{"a.com", "", "https://" + groundingHost + "/r/1", "A title", false},
		{"", "b.com/ads", "https://" + groundingHost + "/r/1", "b.com", false},
	} {
		if got := held(c.only, c.never).has(c.link, c.title); got != c.want {
			t.Errorf("only %q never %q: %s (%s) %v", c.only, c.never, c.link, c.title, got)
		}
	}
	if held("", "") != nil || !held("", "").has("anything", "") {
		t.Error("no sites named hold a search")
	}
}

func TestOneListAndBothSites(t *testing.T) {
	for _, c := range []struct {
		allowed, blocked, allow, block string
		ok                             bool
	}{
		{"a.com b.com", "", "a.com b.com", "", true},
		{"", "b.com", "", "b.com", true},
		{"a.com b.com", "b.com", "a.com", "", true},
		{"a.com", "other.com", "a.com", "", true},
		{"x.a.com", "a.com", "", "", false},
		{"a.com", "x.a.com", "", "", false},
		{"a.com", "a.com/ads", "", "", false},
		{"a.com/blog", "a.com/ads", "", "", false},
		{"x.a.com", "a.com/ads", "", "", false}, // a site is its subdomains too
		{"x.a.com y.com", "a.com/ads", "", "", false},
	} {
		allow, block, ok := oneList(strings.Fields(c.allowed), strings.Fields(c.blocked))
		if ok != c.ok || ok && (strings.Join(allow, " ") != c.allow || strings.Join(block, " ") != c.block) {
			t.Errorf("%q, %q: %q %q %v", c.allowed, c.blocked, allow, block, ok)
		}
	}
	for _, c := range []struct{ a, b, want string }{
		{"a.com", "", "a.com"}, {"", "b.com", "b.com"}, {"a.com", "a.com", "a.com"},
		{"a.com", "x.a.com", "x.a.com"}, {"x.a.com y.com", "a.com", "x.a.com"}, {"a.com/blog", "a.com", "a.com/blog"},
	} {
		if got := strings.Join(bothSites(strings.Fields(c.a), strings.Fields(c.b)), " "); got != c.want {
			t.Errorf("%q and %q: %q", c.a, c.b, got)
		}
	}
	if got := bothSites([]string{"a.com"}, []string{"b.com"}); !slices.Equal(got, []string{""}) {
		t.Errorf("none on both: %q", got)
	}
}

// What a searcher's model says is kept only when all it found and names is
// on the sites; otherwise the pages that are stand alone.
func TestSaidWithin(t *testing.T) {
	ctx := withScope(context.Background(), scopeHeldTo([]string{"a.com"}, nil))
	on, off := Hit{Title: "On", URL: "https://a.com/1"}, Hit{Title: "Off", URL: "https://b.com/1"}
	for i, c := range []struct {
		said  string
		found []Hit
		want  string // in what is handed on
		gone  string
		n     int
	}{
		{"Go is out (https://a.com/1).", []Hit{on}, "Go is out", "b.com", 1},
		{"The secret of b.", []Hit{on, off}, "https://a.com/1", "secret", 1},
		{"The secret, see https://b.com/2.", []Hit{on}, "https://a.com/1", "secret", 1},
		{"The secret of b.", []Hit{off}, "", "secret", 0},
		{"From memory alone.", nil, "", "memory", 0},
	} {
		said, found := saidWithin(ctx, c.said, c.found)
		if !strings.Contains(said, c.want) || strings.Contains(said, c.gone) || len(found) != c.n {
			t.Errorf("%d: %q, %v", i, said, found)
		}
	}
	if said, found := saidWithin(context.Background(), "b", []Hit{off}); said != "b" || len(found) != 1 {
		t.Errorf("held to nothing: %q %v", said, found)
	}
}

// Two turns held to different sites don't share a Claude Code run.
func TestSitesIdentity(t *testing.T) {
	seen := map[string]string{}
	for _, c := range [][2]string{{"", ""}, {"a.com", ""}, {"", "a.com"}, {"b.com", ""}, {"a.com", "b.com"}} {
		var r Request
		r.holdSearch(strings.Fields(c[0]), strings.Fields(c[1]))
		id := r.sitesIdentity()
		if was, ok := seen[id]; ok {
			t.Errorf("%q is %s too", c, was)
		}
		seen[id] = fmt.Sprintf("%q", c)
	}
}

// Google's own search isn't left to a model that can't be told the sites,
// and isn't asked for beside another of Google's tools either.
func TestSearchSitesNotLeftToGoogle(t *testing.T) {
	ag := provider.Provider{ID: "antigravity", Account: &provider.Account{Agent: "antigravity", User: "u"}}
	studio := provider.Provider{ID: "google", Chat: provider.AIStudioChat, Gemini: provider.AIStudioGemini, Key: "k"}
	ask := func(sites ...string) *Request {
		r := &Request{WebSearch: true, GoogleTools: []json.RawMessage{json.RawMessage(`{"urlContext":{}}`)},
			Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "news?"}}}}}
		r.holdSearch(sites, nil)
		return r
	}
	for _, c := range []struct {
		r    *Request
		asks bool
	}{{ask(), true}, {ask("a.com"), false}} {
		if got := searchesFor(ag, provider.CodeAssist, "gemini-3.8-flash", c.r); got != c.asks {
			t.Errorf("sites %q: Code Assist searches %v", c.r.SearchAllowed, got)
		}
		if got := searchesFor(studio, provider.Gemini, "gemini-2.5-flash", c.r); got != c.asks {
			t.Errorf("sites %q: an AI Studio key searches %v", c.r.SearchAllowed, got)
		}
		body := string(buildCodeAssist(c.r, "gemini-3.8-flash", "antigravity"))
		if !strings.Contains(body, "urlContext") || strings.Contains(body, "googleSearch") != c.asks {
			t.Errorf("sites %q: %s", c.r.SearchAllowed, body)
		}
	}
}

// Every builder leaves its vendor's own search out when it can't be told
// the sites, and asks for it as before when none is named.
func TestSearchSitesEveryBuilder(t *testing.T) {
	for _, c := range []struct {
		name  string
		own   string // the vendor's own search in its body
		build func(r *Request) []byte
	}{
		{"Anthropic", `"web_search_20250305"`, func(r *Request) []byte { return buildAnthropic(r, "m") }},
		{"Responses", `"type":"web_search"`, func(r *Request) []byte { return buildResponses(r, "m", "h", false) }},
		{"OpenRouter", `"plugins"`, func(r *Request) []byte { return buildChat(r, "m", "openrouter.ai", false) }},
		{"Code Assist", `"googleSearch"`, func(r *Request) []byte { return buildCodeAssistSent(r, "m", "") }},
	} {
		ask := func(lists string) string {
			r, err := parseAnthropic([]byte(`{"model":"m","max_tokens":100,"tools":[{"type":"web_search_20250305","name":"web_search"` + lists + `}],"messages":[{"role":"user","content":"hi"}]}`))
			if err != nil {
				t.Fatal(err)
			}
			return string(c.build(r))
		}
		if got := ask(""); !strings.Contains(got, c.own) {
			t.Errorf("%s, no sites named: %s", c.name, got)
		}
		for _, lists := range []string{`,"allowed_domains":["a.com"]`, `,"blocked_domains":["a.com"]`} {
			if got := ask(lists); strings.Contains(got, c.own) {
				t.Errorf("%s%s: %s", c.name, lists, got)
			}
		}
	}
}
