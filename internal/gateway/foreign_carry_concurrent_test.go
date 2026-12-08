package gateway

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Both requests have already sent the seal when the first refusal is
// remembered, so each needs its own retry (#8664, zane668)
func TestConcurrentForeignCarriedReasoningRetriesEachRequest(t *testing.T) {
	for _, from := range []provider.Protocol{provider.Chat, provider.Anthropic} {
		t.Run(string(from), func(t *testing.T) {
			fresh(t)
			source := &carrySealer{name: "source", refusal: xaiUndecryptable}
			target := &carrySealer{name: "target", refusal: xaiUndecryptable}
			arrived := make(chan int, 2)
			release := []chan struct{}{make(chan struct{}), make(chan struct{})}
			var mu sync.Mutex
			var n int
			blocked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				if bytes.Contains(body, []byte(`"encrypted_content":"sealed-by-source#`)) {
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
				target.ServeHTTP(w, r)
			})
			for _, up := range []struct {
				id string
				h  http.Handler
			}{{"source", source}, {"target", blocked}} {
				server := httptest.NewServer(up.h)
				t.Cleanup(server.Close)
				if err := provider.Save(provider.Provider{ID: up.id, Key: "k-" + up.id, Models: []string{"m"}, Responses: server.URL + "/v1"}); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			path := "/v1/messages"
			if from == provider.Chat {
				path = "/v1/chat/completions"
			}
			ask := func(model, id string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", path, strings.NewReader(grokAsk(from, model, id, false)))
				r.Header.Set("session_id", "concurrent-carried-seal")
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, r)
				return rec
			}
			first := ask("source/m", "")
			if first.Code != http.StatusOK {
				t.Fatalf("first turn: %d %s", first.Code, first.Body)
			}
			id := askedCallID(t, from, first.Body.Bytes(), false)
			results := make(chan *httptest.ResponseRecorder, 2)
			for range 2 {
				go func() { results <- ask("target/m", id) }()
			}
			// Cleanup releases either held request even if an assertion fails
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
					t.Fatal("both requests must send their carried seal before either refusal")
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
				if seals, _ := target.taken(); fmt.Sprint(seals) != "[[source] []]" {
					t.Fatalf("concurrent request %d sent reasoning %v, want the foreign seal then none", i+1, seals)
				}
			}
		})
	}
}
