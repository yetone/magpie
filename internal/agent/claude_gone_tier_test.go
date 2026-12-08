package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// A full Claude id reaches its tier before ordinary unknown-model fallback
// A deleted tier provider must still let that request reach the main model
func TestClaudeGoneTierFallsBackThroughGateway(t *testing.T) {
	home := syncHome(t)
	type call struct{ path, model string }
	var mu sync.Mutex
	var calls []call
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode upstream request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		calls = append(calls, call{r.URL.Path, body.Model})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/count_tokens") {
			io.WriteString(w, `{"input_tokens":7}`)
			return
		}
		io.WriteString(w, `{"id":"msg","type":"message","role":"assistant","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	t.Cleanup(upstream.Close)
	mustSave(t, provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: upstream.URL, Models: []string{"main"}})
	small := provider.Provider{ID: "tier", Name: "Tier", Key: "k", Anthropic: upstream.URL, Models: []string{"tiny"}}
	path := filepath.Join(home, ".claude", "settings.json")
	was := gateway.StandIn
	gateway.StandIn = StandIn
	t.Cleanup(func() { gateway.StandIn = was })
	handler := gateway.New().Handler()
	for _, c := range []struct{ env, asked string }{
		{"ANTHROPIC_DEFAULT_HAIKU_MODEL", "claude-haiku-4-5-20251001"},
		{"ANTHROPIC_DEFAULT_OPUS_MODEL", "claude-opus-5-5"},
		{"ANTHROPIC_DEFAULT_SONNET_MODEL", "claude-sonnet-5-5"},
		{"ANTHROPIC_DEFAULT_FABLE_MODEL", "claude-fable-5-1"},
		{"ANTHROPIC_SMALL_FAST_MODEL", "claude-haiku-4-5-20251001"},
	} {
		t.Run(c.env, func(t *testing.T) {
			writeFile(t, path, `{"env":{"ANTHROPIC_BASE_URL":"`+gateway.URL()+`","ANTHROPIC_MODEL":"relay/main","`+c.env+`":"tier/tiny:low[1m]"}}`)
			check := func(want string) {
				t.Helper()
				for _, endpoint := range []string{"/v1/messages", "/v1/messages/count_tokens"} {
					mu.Lock()
					before := len(calls)
					mu.Unlock()
					rec := httptest.NewRecorder()
					req := httptest.NewRequest("POST", endpoint, strings.NewReader(`{"model":"`+c.asked+`","max_tokens":5,"messages":[{"role":"user","content":"hi"}]}`))
					req.Header.Set("User-Agent", "claude-cli/2.1.316 (external, cli)")
					req.Header.Set("x-api-key", gateway.TokenFor("claude"))
					handler.ServeHTTP(rec, req)
					mu.Lock()
					got := append([]call(nil), calls[before:]...)
					mu.Unlock()
					if rec.Code != http.StatusOK || len(got) != 1 || got[0] != (call{endpoint, want}) {
						t.Errorf("%s, want %s: status %d, body %s, upstream %+v", endpoint, want, rec.Code, rec.Body.String(), got)
					}
				}
			}
			mustSave(t, small)
			check("tiny")
			if err := provider.Delete("tier"); err != nil {
				t.Fatal(err)
			}
			check("main")
			mustSave(t, small)
			check("tiny")
			off := small
			off.Off = true
			mustSave(t, off)
			check("main")
		})
	}
}
