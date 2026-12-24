package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Count actual HTTP calls: pruning the tail after failing the last
// empty reply can ask that member again (#11019).
func TestEmptyMemberLimit(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		limit, answer, calls int
		busy                 bool
	}{
		{"default", 0, 3, 3, false},
		{"default all empty", 0, 0, 4, false},
		{"first", 1, 3, 1, false},
		{"second", 2, 3, 2, false},
		{"answer", 2, 2, 2, false},
		{"third", 3, 3, 3, false},
		{"all empty", 2, 0, 2, false},
		{"503 breaks the run", 2, 4, 4, true},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				fresh(t)
				if err := settings.Edit(func(s *settings.Settings) error { s.EmptyMemberLimit = tc.limit; return nil }); err != nil {
					t.Fatal(err)
				}
				const model = "claude-opus-5-5"
				var mu sync.Mutex
				var hits []string
				for _, id := range []string{"a", "b", "c", "d"} {
					up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						mu.Lock()
						hits = append(hits, id)
						n := len(hits)
						ok := n == tc.answer
						mu.Unlock()
						if tc.busy && n == 2 {
							http.Error(w, "unavailable", http.StatusServiceUnavailable)
							return
						}
						block := `{"type":"thinking","thinking":"","display":"omitted","signature":"sig"}`
						if ok {
							block = `{"type":"text","text":"answer"}`
						}
						if !stream {
							w.Header().Set("Content-Type", "application/json")
							fmt.Fprintf(w, `{"id":"msg_%s","type":"message","role":"assistant","model":%q,"content":[%s],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":2}}`, id, model, block)
							return
						}
						w.Header().Set("Content-Type", "text/event-stream")
						send := func(ev, fields string) { fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", ev, ev, fields) }
						send("message_start", fmt.Sprintf(`,"message":{"id":"msg_%s","type":"message","role":"assistant","model":%q,"content":[],"stop_reason":null,"usage":{"input_tokens":10,"output_tokens":0}}`, id, model))
						if ok {
							block = `{"type":"text","text":""}`
						}
						send("content_block_start", `,"index":0,"content_block":`+block)
						if ok {
							send("content_block_delta", `,"index":0,"delta":{"type":"text_delta","text":"answer"}`)
						}
						send("content_block_stop", `,"index":0`)
						send("message_delta", `,"delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":2}`)
						send("message_stop", "")
					}))
					t.Cleanup(up.Close)
					if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "fake", Anthropic: up.URL + "/v1", Models: []string{model}}); err != nil {
						t.Fatal(err)
					}
				}
				w := httptest.NewRecorder()
				body := fmt.Sprintf(`{"model":"group/%s","stream":%t,"max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`, provider.AutoGroupID(model), stream)
				New().Handler().ServeHTTP(w, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
				mu.Lock()
				defer mu.Unlock()
				seen := map[string]bool{}
				for _, id := range hits {
					seen[id] = true
				}
				if len(hits) != tc.calls || len(seen) != tc.calls {
					t.Fatalf("calls %v, want %d distinct members", hits, tc.calls)
				}
				got := w.Body.String()
				if w.Code != 200 || !strings.Contains(got, "msg_"+hits[len(hits)-1]) || !strings.Contains(got, "end_turn") || strings.Contains(got, "answer") != (tc.answer == tc.calls) {
					t.Fatalf("calls %v: %d %s", hits, w.Code, got)
				}
			})
		}
	}
}

func TestEmptyMemberRun(t *testing.T) {
	ms := []provider.Member{{Model: "m"}, {Model: "m"}, {Model: "m"}}
	e := emptyMembersFor(provider.Group{}, ms, 2)
	e.note("a", true)
	e.note("a", true)
	if e.last("a") || !e.last("b") {
		t.Fatal("two accounts of a should count as one provider")
	}
	e.note("b", false)
	if e.last("c") {
		t.Fatal("an intervening error must break the run")
	}
	ms[2].Model = "other"
	e = emptyMembersFor(provider.Group{}, ms, 2)
	e.note("a", true)
	if e.last("b") {
		t.Fatal("a mixed group must still reach the other model")
	}
}
