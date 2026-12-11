package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Two turns of one Claude Code conversation (a subagent beside the main
// turn) both carry a thinking block Claude says is bound to another
// conversation, and both are sent before either refusal is read: the
// first refusal records the block, and the second request's refusal is
// read against the body as it was sent, not as a request sent now would
// be. Each is asked again without the refused block alone, and the
// blocks before it stay (the #8664 race, on the thinking_bound.go
// sibling).
func TestConcurrentBoundThinkingRetriesEachRequest(t *testing.T) {
	const said = "messages.%d.content.%d: Invalid signature in thinking block. The block is bound to a different conversation."
	for _, c := range []struct {
		name, body string
		// the thinking each retry, and the next turn, keep
		want []string
	}{
		// ferock's: the blocks before the refused one stay
		{"blocks before", boundConversation("relay/claude-opus-5-5"), []string{"ok-a", "ok-0", "ok-2", "ok-4", "ok-6", "ok-8", "ok-10", "ok-12", "ok-14", "ok-16", "ok-18"}},
		// the refused block is the conversation's only thinking
		{"only block", `{"model":"relay/claude-opus-5-5","max_tokens":4096,"thinking":{"type":"adaptive"},"messages":[` +
			`{"role":"user","content":[{"type":"text","text":"read a.go"}]},` +
			`{"role":"assistant","content":[{"type":"thinking","thinking":"from elsewhere","signature":"other-20"},{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"a.go"}}]},` +
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"package a"}]}]}`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			up := &boundClaude{foreign: []string{"other-20"}, said: said}
			arrived := make(chan int, 2)
			release := []chan struct{}{make(chan struct{}), make(chan struct{})}
			var mu sync.Mutex
			var n int
			held := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				if bytes.Contains(body, []byte(`"signature":"other-20"`)) {
					mu.Lock()
					i := n
					n++
					mu.Unlock()
					if i < len(release) {
						arrived <- i
						select {
						case <-release[i]:
						case <-r.Context().Done():
							return
						}
					}
				}
				up.ServeHTTP(w, r)
			})
			srv := httptest.NewServer(held)
			t.Cleanup(srv.Close)
			if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: srv.URL, Models: []string{"claude-opus-5-5"}}); err != nil {
				t.Fatal(err)
			}
			s := New()
			ask := func() *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(c.body))
				r.Header.Set("anthropic-version", "2023-06-01")
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, r)
				return rec
			}
			results := make(chan *httptest.ResponseRecorder, 2)
			for range 2 {
				go func() { results <- ask() }()
			}
			// a held request is let go even if an assertion fails
			t.Cleanup(func() {
				for _, gate := range release {
					select {
					case <-gate:
					default:
						close(gate)
					}
				}
			})
			for range 2 {
				select {
				case <-arrived:
				case <-time.After(30 * time.Second):
					t.Fatal("both requests must send the bound block before either refusal")
				}
			}
			for i := range 2 {
				close(release[i])
				select {
				case result := <-results:
					if result.Code != http.StatusOK {
						t.Fatalf("concurrent request %d: %d %s", i+1, result.Code, result.Body)
					}
				case <-time.After(30 * time.Second):
					t.Fatalf("concurrent request %d did not finish", i+1)
				}
				sent := up.sent()
				if len(sent) != 2*(i+1) {
					t.Fatalf("after request %d the provider was asked %d times, want %d", i+1, len(sent), 2*(i+1))
				}
				if got := signatures(sent[len(sent)-1]); !slices.Equal(got, c.want) {
					t.Errorf("request %d asked again with %v, want %v", i+1, got, c.want)
				}
			}
			// the next turn goes without the refused block alone, at once
			if rec := ask(); rec.Code != http.StatusOK {
				t.Fatalf("next turn: %d %s", rec.Code, rec.Body)
			}
			sent := up.sent()
			if len(sent) != 5 {
				t.Fatalf("next turn asked %d times, want once", len(sent)-4)
			}
			if got := signatures(sent[4]); !slices.Equal(got, c.want) {
				t.Errorf("next turn sent %v, want %v", got, c.want)
			}
		})
	}
}
