package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What magpie looks up or draws for one reply is counted: a reply may hold
// tens of thousands of calls, and a page the model read may ask for them.

// TestReplyOfManySearchesSearchesFew has a model ask for 400 searches, or
// 400 pages, or both, in one round: at most a hundred are run, the rest are
// answered with why not, and the reply goes on.
func TestReplyOfManySearchesSearchesFew(t *testing.T) {
	for _, tc := range []struct {
		name            string
		searches, pages int
		most            int
	}{
		{"searches", 400, 0, 100},
		{"pages", 0, 400, 100},
		{"both", 200, 200, 100},
		{"a big batch", 12, 12, 24}, // all of them, as before
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			api := newSearchAPIs(t)
			if err := provider.SetSearchAPI(api.api("tavily", "tvly-k")); err != nil {
				t.Fatal(err)
			}
			var read atomic.Int32
			fetch := func(context.Context, fetchArgs) (string, error) {
				read.Add(1)
				return "a page", nil
			}
			search, page := searchTool(nil).Name, bridgeFetchTool(nil).Name
			round, told, answered := 0, 0, 0
			ask := func(_ context.Context, req *Request) (<-chan Event, int, string) {
				round++
				out := make(chan Event, 2*(tc.searches+tc.pages)+4)
				defer close(out)
				out <- Event{Kind: KStart, MsgID: "m"}
				if round > 1 {
					for _, p := range req.Messages[len(req.Messages)-1].Parts {
						if p.Kind == ToolResult && p.CallID != "" && p.Text != "" {
							answered++
						}
						if p.IsError {
							told++
						}
					}
					out <- Event{Kind: KText, Text: "Answered."}
					out <- Event{Kind: KStop, Stop: "stop"}
					return out, 200, ""
				}
				for i := range tc.searches {
					out <- Event{Kind: KToolStart, ID: fmt.Sprintf("s%d", i), Name: search}
					out <- Event{Kind: KToolArgs, Text: fmt.Sprintf(`{"query":"release %d"}`, i)}
				}
				for i := range tc.pages {
					out <- Event{Kind: KToolStart, ID: fmt.Sprintf("p%d", i), Name: page}
					out <- Event{Kind: KToolArgs, Text: fmt.Sprintf(`{"url":"https://go.dev/%d"}`, i)}
				}
				out <- Event{Kind: KStop, Stop: "tool"}
				return out, 200, ""
			}
			req := &Request{Model: "local-test/neon", Stream: true, WebSearch: true,
				Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "Research the Go releases"}}}}}
			rec := httptest.NewRecorder()
			New().searchReplyWith(rec, httptest.NewRequest(http.MethodPost, "/v1/responses", nil),
				provider.Responses, provider.PluginForTest("local-test", "other"), req, &Usage{}, ask, true, fetch)
			api.mu.Lock()
			ran := len(api.asked) + int(read.Load())
			api.mu.Unlock()
			all := tc.searches + tc.pages
			if ran != tc.most {
				t.Errorf("%d of %d run, want %d", ran, all, tc.most)
			}
			if answered != all || told != all-tc.most {
				t.Errorf("%d of %d calls answered, %d told they weren't run, want %d", answered, all, told, all-tc.most)
			}
			if round != 2 || !strings.Contains(rec.Body.String(), "Answered.") {
				t.Errorf("the reply didn't go on: %d rounds, %d", round, rec.Code)
			}
		})
	}
}

// TestWebRunOfManyQueriesSearchesFew is the same for Codex's web.run on a
// model no ChatGPT account serves: its list is searched up to a hundred,
// and the model told how many were left.
func TestWebRunOfManyQueriesSearchesFew(t *testing.T) {
	fresh(t)
	api := newSearchAPIs(t)
	if err := provider.SetSearchAPI(api.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	var qs []map[string]any
	for i := range 400 {
		qs = append(qs, map[string]any{"q": fmt.Sprintf("release %d", i)})
	}
	body, _ := json.Marshal(map[string]any{"id": "s", "model": "deepseek/deepseek-v4", "commands": map[string]any{"search_query": qs}})
	got := readSearchReply(t, codexSearchPost(New().Handler(), "/v1/alpha/search", string(body)))
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.asked) != 100 {
		t.Errorf("%d searches, want 100", len(api.asked))
	}
	if !strings.Contains(got.Output, "first 100 of these 400") {
		t.Errorf("the model isn't told what was left: %.200q", got.Output)
	}
}

// chatOfManyCalls is a model whose first reply holds n calls of tool, args
// made of each one's number, and whose next says "Done."; told is how many
// of the calls' results in the next request hold the words why.
func chatOfManyCalls(t *testing.T, n int, tool string, args func(int) string, why string, told *atomic.Int32) *httptest.Server {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(string(b), `"role":"tool"`) {
			told.Store(int32(strings.Count(string(b), why)))
			io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":"Done."}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":40,"completion_tokens":4}}`,
				`data: [DONE]`))
			return
		}
		for i := range n {
			a, _ := json.Marshal(args(i))
			fmt.Fprintf(w, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":\"call_%d\",\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%s}}]}}]}\n\n", i, i, tool, a)
		}
		io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":20,"completion_tokens":2}}`,
			`data: [DONE]`))
	}))
	t.Cleanup(model.Close)
	if err := provider.Save(provider.Provider{ID: "deep", Name: "Deep", Key: "k", Chat: model.URL, Models: []string{"deepseek-v4.1-flash"}}); err != nil {
		t.Fatal(err)
	}
	return model
}

func chatPageAsk(h http.Handler) *httptest.ResponseRecorder {
	body := `{"model":"deepseek-flash","system":"` + chatDemoSystem + `","thinking":{"type":"disabled"},
		"tools":[{"type":"deepseek_read_url","name":"deepseek_read_url"}],
		"messages":[{"role":"user","content":"Go on"}]}`
	req := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "magpie-deepseek-chat")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestChatPageReplyOfManyLinksReadsFew has the chat page's model ask for 300
// links in one round: a hundred are read, the model is told of the rest, and
// answers.
func TestChatPageReplyOfManyLinksReadsFew(t *testing.T) {
	fresh(t)
	var read, told atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		read.Add(1)
		io.WriteString(w, "a page")
	}))
	defer site.Close()
	was := webFetchClient
	webFetchClient = site.Client()
	defer func() { webFetchClient = was }()
	chatOfManyCalls(t, 300, "read_url", func(i int) string { return fmt.Sprintf(`{"url":"%s/%d"}`, site.URL, i) }, "Not read", &told)
	rec := chatPageAsk(New().Handler())
	if read.Load() != 100 || told.Load() != 200 {
		t.Errorf("%d links read, the model told of %d not read, want 100 and 200", read.Load(), told.Load())
	}
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Done.") {
		t.Errorf("the reply didn't go on: %d %.300s", rec.Code, rec.Body)
	}
}

// TestChatPageReplyOfManyDrawingsDrawsFew is the same for pictures, which
// the user pays for: twenty are drawn.
func TestChatPageReplyOfManyDrawingsDrawsFew(t *testing.T) {
	s, e := easeled(t)
	t.Cleanup(s.imageStore.running.Wait)
	var told atomic.Int32
	chatOfManyCalls(t, 60, "generate_image", func(i int) string { return fmt.Sprintf(`{"prompt":"magpie %d"}`, i) }, "Not drawn", &told)
	rec := chatPageAsk(s.Handler())
	if n := len(e.got("/v1/images/generations")); n != 20 || told.Load() != 40 {
		t.Errorf("%d drawn, the model told of %d not drawn, want 20 and 40", n, told.Load())
	}
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Done.") {
		t.Errorf("the reply didn't go on: %d %.300s", rec.Code, rec.Body)
	}
}
