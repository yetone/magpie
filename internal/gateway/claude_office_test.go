package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Claude for Microsoft 365 is a page at ClaudeOfficeOrigin that sends its
// token in x-api-key (#2692). Listed, as its row on the Agents page lists
// it, and with a gateway key, its model list and its calls are answered;
// not listed, or with no key or an app's own, they are refused, as any
// page's are.
func TestClaudeOfficeIsAPageLikeAnother(t *testing.T) {
	fresh(t)
	asked := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Anthropic: up.URL, Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	secret, err := access.Update("add-key", access.Change{Name: "Claude for Microsoft 365"})
	if err != nil {
		t.Fatal(err)
	}
	srv := lanGuard(New().Handler())
	ask := func(method, path, key string) *httptest.ResponseRecorder {
		t.Helper()
		body := ""
		if method == "POST" {
			body = `{"model":"plan/m1","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr, r.Host = "127.0.0.1:50123", "127.0.0.1:3425"
		r.Header.Set("Origin", ClaudeOfficeOrigin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Anthropic-Version", "2023-06-01")
		if key != "" {
			r.Header.Set("X-Api-Key", key)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		return w
	}
	for _, listed := range []bool{false, true} {
		if listed {
			if err := settings.Edit(func(s *settings.Settings) error {
				s.CORSOrigins = []string{ClaudeOfficeOrigin}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		for _, k := range []struct {
			name, key string
			answered  bool
		}{
			{"its gateway key", secret, listed},
			{"no key", "", false},
			{"a wrong key", secret + "x", false},
			{"an app's own key", "magpie-" + ClaudeOfficeID, false},
		} {
			for _, c := range [][2]string{{"GET", "/v1/models"}, {"POST", "/v1/messages"}} {
				before := asked
				w := ask(c[0], c[1], k.key)
				if ok := w.Code == http.StatusOK; ok != k.answered {
					t.Errorf("listed %v, %s, %s %s: %d %s", listed, k.name, c[0], c[1], w.Code, w.Body)
				}
				if !k.answered && asked != before {
					t.Errorf("listed %v, %s, %s %s reached the provider", listed, k.name, c[0], c[1])
				}
				if k.answered && w.Header().Get("Access-Control-Allow-Origin") != ClaudeOfficeOrigin {
					t.Errorf("%s %s: the page can't read the answer: %v", c[0], c[1], w.Header())
				}
			}
		}
	}
	if asked != 1 {
		t.Errorf("the provider was asked %d times, want 1", asked)
	}
}

// A call from the add-in's page is its agent's, whatever browser view
// Office shows it in; one from another page isn't.
func TestClaudeOfficeCallsAreItsOwn(t *testing.T) {
	for origin, want := range map[string]bool{
		ClaudeOfficeOrigin:                true,
		"https://pivot.claude.ai.example": false,
		"http://pivot.claude.ai":          false,
		"https://claude.ai":               false,
		"":                                false,
	} {
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko)")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if got := agentOf(r); (got == ClaudeOfficeID) != want {
			t.Errorf("a call from %q is %q's", origin, got)
		}
	}
}
