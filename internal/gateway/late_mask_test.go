package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

const (
	lateMail   = "li.wei@northwind-labs.io"
	lateSecret = "vq7Hw2pLx9TzRk4m"
)

var latePlaceholder = regexp.MustCompile(`\{\{[A-Z_]+_[a-z2-7]{8}\}\}`)

func lateMasking(t *testing.T, more settings.Settings) {
	t.Helper()
	more.Redact, more.RedactPersonal, more.RedactModelOff = true, true, true
	if err := settings.Save(more); err != nil {
		t.Fatal(err)
	}
}

// lateVendor is a provider probe with models: say is what a model answers a
// Chat request with, and sent what each was sent.
func lateVendor(t *testing.T, say func(model string, q gjson.Result) string, models ...string) (sent func(model string) []string) {
	t.Helper()
	var mu sync.Mutex
	got := map[string][]string{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		q := gjson.ParseBytes(b)
		model := q.Get("model").String()
		mu.Lock()
		got[model] = append(got[model], string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, say(model, q))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "probe", Name: "Probe", Chat: up.URL + "/v1", Key: "key", Models: models}); err != nil {
		t.Fatal(err)
	}
	return func(model string) []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got[model])
	}
}

// The advice an advisor gives names the values it was asked about, put
// back, a password said bare among them, which no rule finds by what is
// around it: the model that asked is told their placeholders, and the
// client reads them.
func TestAdviceStaysMasked(t *testing.T) {
	fresh(t)
	lateMasking(t, settings.Settings{})
	sent := lateVendor(t, func(model string, q gjson.Result) string {
		if model == "adviser" {
			return chatSSE("Look at "+strings.Join(latePlaceholder.FindAllString(q.Raw, -1), " and ")+" first.", "", "")
		}
		msgs := q.Get("messages").Array()
		if last := msgs[len(msgs)-1]; last.Get("role").String() == "tool" {
			return chatSSE("It said: "+last.Get("content").String(), "", "")
		}
		return chatSSE("Let me ask.", advisorTool, "{}")
	}, "worker", "adviser")
	body := strings.Replace(advisorTurn("probe/worker", "probe/adviser"), `"hi"`, `"DB_PASSWORD=`+lateSecret+` and mail `+lateMail+`"`, 1)
	blocks := sendAdvised(t, New(), body, true)
	if got := blockTypes(blocks); got != "text,server_tool_use,advisor_tool_result,text" {
		t.Fatalf("blocks %s: %v", got, blocks)
	}
	worker := sent("worker")
	if len(worker) != 2 || len(sent("adviser")) != 1 {
		t.Fatalf("the worker was asked %d times, the adviser %d", len(worker), len(sent("adviser")))
	}
	advice, _ := blocks[2]["content"].(map[string]any)["text"].(string)
	answer, _ := blocks[3]["text"].(string)
	for _, v := range []string{lateMail, lateSecret} {
		if strings.Contains(worker[1], v) {
			t.Errorf("the model that asked was sent %s in the advice: %s", v, worker[1])
		}
		if !strings.Contains(advice, v) || !strings.Contains(answer, v) {
			t.Errorf("the client doesn't read %s: advice %q, answer %q", v, advice, answer)
		}
	}
	if msgs := gjson.Get(worker[1], "messages").Array(); len(latePlaceholder.FindAllString(msgs[len(msgs)-1].Raw, -1)) < 2 {
		t.Errorf("the advice went without its placeholders: %s", msgs[len(msgs)-1].Raw)
	}
}

// lateSearcher is a provider that searches the web and says what it found.
func lateSearcher(t *testing.T, found string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"claude-haiku-4-5"}]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"s","type":"message","role":"assistant","model":"claude-haiku-4-5","content":[
			{"type":"server_tool_use","id":"srv","name":"web_search","input":{"query":"go"}},
			{"type":"web_search_tool_result","tool_use_id":"srv","content":[{"type":"web_search_result","title":"People","url":"https://example.com/people"}]},
			{"type":"text","text":`+jsonStr(found)+`}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":5}}`)
	}))
	t.Cleanup(srv.Close)
	hosts := searchHosts[provider.Anthropic]
	searchHosts[provider.Anthropic] = append(slices.Clone(hosts), provider.HostOf(srv.URL))
	t.Cleanup(func() { searchHosts[provider.Anthropic] = hosts })
	if err := provider.Save(provider.Provider{ID: "srch", Name: "Search", Key: "k", Anthropic: srv.URL}); err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find("srch")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// searchedModel asks for one web search, then says what it was told.
func searchedModel(_ string, q gjson.Result) string {
	msgs := q.Get("messages").Array()
	if last := msgs[len(msgs)-1]; last.Get("role").String() == "tool" {
		return chatSSE("Found: "+last.Get("content").String(), "", "")
	}
	return chatSSE("", "web_search", `{"query":"who to write to"}`)
}

const lateSearchBody = `{"model":"probe/worker","messages":[{"role":"user","content":"who do I write to?"}],"web_search_options":{}}`

// What a web search finds is masked on its way to the model that searched,
// as the request is, and put back for the client.
func TestSearchFindingsStayMasked(t *testing.T) {
	fresh(t)
	lateMasking(t, settings.Settings{})
	lateSearcher(t, "Write to "+lateMail+".")
	sent := lateVendor(t, searchedModel, "worker")
	code, reply := postAs(t, New(), "", lateSearchBody)
	worker := sent("worker")
	if code != 200 || len(worker) != 2 {
		t.Fatalf("%d %s (asked %d times)", code, reply, len(worker))
	}
	if strings.Contains(worker[1], lateMail) || !latePlaceholder.MatchString(worker[1]) {
		t.Errorf("the model was sent the address found: %s", worker[1])
	}
	if !strings.Contains(reply, lateMail) || latePlaceholder.MatchString(reply) {
		t.Errorf("the client doesn't read the address found: %s", reply)
	}
}

// So is a page read for the model that searched (DeepSeek's own reader is
// the one that is asked here, search_deepseek.go).
func TestFetchedPageStaysMasked(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	turn := func(block, stop string) string {
		return sse(
			"event: message_start\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"deepseek-flash","content":[],"usage":{"input_tokens":1,"output_tokens":1}}}`,
			"event: content_block_start\n"+`data: {"type":"content_block_start","index":0,"content_block":`+block+`}`,
			"event: content_block_stop\n"+`data: {"type":"content_block_stop","index":0}`,
			"event: message_delta\n"+`data: {"type":"message_delta","delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":5}}`,
			"event: message_stop\n"+`data: {"type":"message_stop"}`,
		)
	}
	s := newDeepSeekFetchServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/tools/fetch" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"title":"People","content":"Write to `+lateMail+` about it."}`)
			return
		}
		mu.Lock()
		asked = append(asked, string(b))
		n := len(asked)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			io.WriteString(w, turn(`{"type":"tool_use","id":"toolu_wf1","name":"web_fetch","input":{"url":"http://docs.example/people"}}`, "tool_use"))
			return
		}
		io.WriteString(w, turn(`{"type":"text","text":"Found: `+latePlaceholder.FindString(string(b))+`"}`, "end_turn"))
	}, dsPresetProvider(true))
	publicNames(t)
	lateMasking(t, settings.Settings{})
	code, reply := postTo(t, s, "/v1/messages", `{"model":"ds/deepseek-flash","max_tokens":4096,"stream":false,"thinking":{"type":"enabled","budget_tokens":4096},"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":5},{"name":"get_time","description":"Get time","input_schema":{"type":"object","properties":{}}}],"messages":[{"role":"user","content":"who do I write to?"}]}`)
	mu.Lock()
	defer mu.Unlock()
	if code != 200 || len(asked) != 2 {
		t.Fatalf("%d %s (asked %d times)", code, reply, len(asked))
	}
	if strings.Contains(asked[1], lateMail) || !latePlaceholder.MatchString(asked[1]) {
		t.Errorf("the model was sent the address on the page: %s", asked[1])
	}
	if !strings.Contains(reply, "Found: "+lateMail) || latePlaceholder.MatchString(reply) {
		t.Errorf("the client doesn't read the address on the page: %s", reply)
	}
}

// A request another magpie masked goes on as it came, but what this one
// adds to it is masked here, and put back here: that magpie knows nothing
// of it.
func TestSearchFindingsStayMaskedInARequestMaskedBefore(t *testing.T) {
	fresh(t)
	lateMasking(t, settings.Settings{})
	lateSearcher(t, "Write to "+lateMail+".")
	sent := lateVendor(t, searchedModel, "worker")
	// an address the other magpie would have masked shows that this one
	// takes the request as masked
	const asItCame = "zhao.min@northwind-labs.io"
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(strings.Replace(lateSearchBody, "who do I write to?", "not to "+asItCame, 1)))
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("User-Agent", magpieUA())
	req.Header.Set(MaskedAsHeader, ownMaskedAs(context.Background()))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	worker, reply := sent("worker"), rec.Body.String()
	if rec.Code != 200 || len(worker) != 2 {
		t.Fatalf("%d %s (asked %d times)", rec.Code, reply, len(worker))
	}
	if !strings.Contains(worker[1], asItCame) {
		t.Fatalf("the request was masked again: %s", worker[1])
	}
	if strings.Contains(worker[1], lateMail) {
		t.Errorf("the model was sent the address found: %s", worker[1])
	}
	if !strings.Contains(reply, lateMail) || latePlaceholder.MatchString(reply) {
		t.Errorf("the client doesn't read the address found: %s", reply)
	}
}

// A provider the user set to go unmasked is told what was found as it is.
func TestSearchFindingsGoWholeWhereTheRequestDoes(t *testing.T) {
	fresh(t)
	lateMasking(t, settings.Settings{})
	lateSearcher(t, "Write to "+lateMail+".")
	sent := lateVendor(t, searchedModel, "worker")
	p, _ := provider.Find("probe")
	p.Unredacted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	code, reply := postAs(t, New(), "", lateSearchBody)
	worker := sent("worker")
	if code != 200 || len(worker) != 2 || !strings.Contains(worker[1], lateMail) || !strings.Contains(reply, lateMail) {
		t.Fatalf("%d %s, the model sent %q", code, reply, worker)
	}
}

// A finding with a value the user holds requests back for doesn't reach
// the model, nor does what the value was.
func TestSearchFindingHeldBack(t *testing.T) {
	fresh(t)
	lateMasking(t, settings.Settings{RedactActions: map[string]string{"EMAIL": "block"}})
	lateSearcher(t, "Write to "+lateMail+".")
	sent := lateVendor(t, searchedModel, "worker")
	code, reply := postAs(t, New(), "", lateSearchBody)
	worker := sent("worker")
	if code != 200 || len(worker) != 2 {
		t.Fatalf("%d %s (asked %d times)", code, reply, len(worker))
	}
	if strings.Contains(worker[1], "li.") || strings.Contains(worker[1], "northwind") || !strings.Contains(worker[1], lateHeldBack) {
		t.Errorf("the model was sent %s", worker[1])
	}
}

// What magpie's own tools answer a Claude subscription's run with is
// masked too: its Claude Code sends it on to Anthropic. Here a page it
// reads; the run is of the request that started it, so one that goes
// unmasked gets the page as it is.
func TestClaudeRunToolAnswersStayMasked(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html><body><p>Write to "+lateMail+" about it.</p></body></html>")
	}))
	t.Cleanup(page.Close)
	_, srv, dir := startFakeClaudeBridge(t, `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
read -r _
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf1","name":"mcp__tools__web_fetch"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"http://public.example/people\"}"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf1","name":"web_fetch","arguments":{"url":"http://public.example/people"}}' "$cb" > "$TEST_FETCH_RES_FILE"
echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Done."}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`)
	res := filepath.Join(dir, "res.json")
	t.Setenv("TEST_FETCH_RES_FILE", res)
	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, page)
	ask := func() string {
		t.Helper()
		os.Remove(res)
		req, _ := http.NewRequest("POST", srv.URL+"/v1/messages", strings.NewReader(`{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"read the page"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Kelivo/1.0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		raw, err := os.ReadFile(res)
		var out mcpToolResult
		if err != nil || json.Unmarshal(raw, &out) != nil || len(out.Content) != 1 {
			t.Fatalf("the run was answered %q, %v (%d %s)", raw, err, resp.StatusCode, b)
		}
		text, _ := out.Content[0]["text"].(string)
		return text
	}
	lateMasking(t, settings.Settings{SearchFetch: true})
	if got := ask(); strings.Contains(got, lateMail) || !latePlaceholder.MatchString(got) || !strings.Contains(got, "Write to") {
		t.Errorf("the run was given the address on the page: %q", got)
	}
	p, err := provider.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	p.Unredacted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if got := ask(); !strings.Contains(got, lateMail) {
		t.Errorf("a run that goes unmasked was given %q", got)
	}
}

// Each answer a run gets of magpie's own tools (a search's, an advisor's)
// is masked as the request it answers was: by the settings, by its key's
// own say, whichever of the two masks, and as it is where neither does.
func TestClaudeRunSearchAndAdviceStayMasked(t *testing.T) {
	for _, c := range []struct {
		name  string
		on    settings.Settings
		adds  *lateMask
		wants string // what the run reads for the address
	}{
		{"by the settings", settings.Settings{Redact: true}, &lateMask{}, "masked"},
		{"with nothing known of its request", settings.Settings{Redact: true}, nil, "masked"},
		{"by its key", settings.Settings{}, &lateMask{caller: access.Identity{Redact: access.RedactOn}}, "masked"},
		{"a key that isn't masked", settings.Settings{Redact: true}, &lateMask{caller: access.Identity{Redact: access.RedactOff}}, "whole"},
		{"a provider that isn't", settings.Settings{Redact: true}, &lateMask{whole: true}, "whole"},
		{"held back", settings.Settings{Redact: true, RedactActions: map[string]string{"EMAIL": "block"}}, &lateMask{}, "held"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			c.on.RedactPersonal, c.on.RedactModelOff = true, true
			if err := settings.Save(c.on); err != nil {
				t.Fatal(err)
			}
			for name, said := range map[string]error{"found": nil, "failed": errTest(lateMail + " is not a query")} {
				run := &subscriptionRun{pending: map[string]chan mcpToolResult{}, searchName: "web_search", adds: c.adds}
				run.search = func(context.Context, string) (string, []Hit, error) { return "Write to " + lateMail, nil, said }
				run.advice = func(_ context.Context, _ *Request, _ []Part, c Part, _ int) (Part, Event) {
					return Part{Kind: ToolResult, CallID: c.ID, Text: "Ask " + lateMail}, Event{Kind: KAdvice, Text: "Ask " + lateMail}
				}
				b := &subscriptionBridge{runs: map[string]*subscriptionRun{"run": run}, calls: map[string]*subscriptionRun{}}
				for _, tool := range []string{"web_search", advisorTool} {
					r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool_call_id":"toolu_s","name":"`+tool+`","arguments":{"query":"who"}}`))
					r.SetPathValue("token", "run")
					rec := httptest.NewRecorder()
					b.mcpCall(rec, r)
					got := rec.Body.String()
					is := "neither"
					switch whole, masked := strings.Contains(got, lateMail), latePlaceholder.MatchString(got); {
					case whole && !masked:
						is = "whole"
					case masked && !whole:
						is = "masked"
					case strings.Contains(got, lateHeldBack[:20]) && !strings.Contains(got, "li."):
						is = "held"
					}
					if rec.Code != 200 || is != c.wants {
						t.Errorf("%s, %s: the run was given %d %s, want it %s", tool, name, rec.Code, got, c.wants)
					}
				}
			}
		})
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }
