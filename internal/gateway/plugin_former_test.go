package gateway

import (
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

// A plugin that lists as one model, with its efforts as variants, what it
// listed before as one model for each (agy-tui's claude-opus-5-5-low and
// -high, baranwang on X) says the ids it was listed by (m.former). The
// user's picks of them are the model's, the old ids aren't listed, and an
// agent or routing group left on one is served: the request reaches the
// plugin under that id, which it takes for the variant it was. The model
// asked by its own id takes the agent's effort.
func TestPluginFormerIDsServed(t *testing.T) {
	t.Setenv("FAKE_FORMER", "1")
	var mu sync.Mutex
	var sent []map[string]any
	pid := besideFake(t, "formerco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &q)
		mu.Lock()
		sent = append(sent, q)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))
	// picked when the plugin listed a model for each effort
	if err := provider.Save(provider.Provider{ID: pid, Models: []string{"fake-think-low", "fake-think-high", "fake-1"}}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"fake-think", "fake-1"}; !slices.Equal(p.Models, want) {
		t.Fatalf("picks %v, want %v", p.Models, want)
	}

	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
	var listed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range listed.Data {
		if strings.HasPrefix(m.ID, pid+"/") {
			ids = append(ids, m.ID)
		}
	}
	if !slices.Contains(ids, pid+"/fake-think") || slices.Contains(ids, pid+"/fake-think-low") || slices.Contains(ids, pid+"/fake-think-high") {
		t.Fatalf("/v1/models lists %v", ids)
	}

	if err := provider.SaveGroup(provider.Group{ID: "thinkers", Name: "Thinkers", Members: []string{pid + "/fake-think-low"}}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, body, model string
		effort            any
	}{
		{"old id", `{"model":"` + pid + `/fake-think-high","messages":[{"role":"user","content":"hi"}]}`, "fake-think-high", nil},
		{"old id, bare", `{"model":"fake-think-low","messages":[{"role":"user","content":"hi"}]}`, "fake-think-low", nil},
		{"group of an old id", `{"model":"group/thinkers","messages":[{"role":"user","content":"hi"}]}`, "fake-think-low", nil},
		{"the model, low", `{"model":"` + pid + `/fake-think","reasoning_effort":"low","messages":[{"role":"user","content":"hi"}]}`, "fake-think", "low"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mu.Lock()
			sent = nil
			mu.Unlock()
			postProto(t, New(), "/v1/chat/completions", tt.body)
			mu.Lock()
			defer mu.Unlock()
			if len(sent) != 1 || sent[0]["model"] != tt.model || sent[0]["reasoning_effort"] != tt.effort {
				t.Fatalf("sent %v, want model %s, effort %v", sent, tt.model, tt.effort)
			}
		})
	}

	// disabled, or unticked, it is so by the ids it was listed by before:
	// the user sees and turns off the one it has now
	refused := func(what string, ids ...string) {
		t.Helper()
		for _, id := range ids {
			mu.Lock()
			sent = nil
			mu.Unlock()
			code, body := askAt(t, "/v1/chat/completions", `{"model":"`+id+`","messages":[{"role":"user","content":"hi"}]}`)
			mu.Lock()
			if code < 400 || len(sent) != 0 {
				t.Errorf("%s, asked as %s: %d %.200s, sent %v", what, id, code, body, sent)
			}
			mu.Unlock()
		}
	}
	if err := provider.DisableModels(pid + "/fake-think"); err != nil {
		t.Fatal(err)
	}
	refused("disabled", pid+"/fake-think", pid+"/fake-think-high", "fake-think-low", "group/thinkers")
	if _, err := provider.EnableModels(pid + "/fake-think"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModels(pid, []string{"fake-1"}); err != nil {
		t.Fatal(err)
	}
	refused("unticked", pid+"/fake-think", pid+"/fake-think-high")
}
