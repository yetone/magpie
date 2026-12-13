package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// onlyReasoningEffort is a Chat upstream that reads a request's level from
// reasoning_effort alone, as OpenAI's API and most that copy it do, and
// with needs set turns a request without one away as needing it.
type onlyReasoningEffort struct {
	mu    sync.Mutex
	needs bool
	got   []map[string]any
}

func (f *onlyReasoningEffort) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	b, _ := io.ReadAll(r.Body)
	json.Unmarshal(b, &body)
	f.mu.Lock()
	f.got = append(f.got, body)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if e, _ := body["reasoning_effort"].(string); e == "" && f.needs {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, effortRequiredBody)
		return
	}
	io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
}

func (f *onlyReasoningEffort) bodies() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.got...)
}

func onlyReasoningEffortOn(t *testing.T, needs bool) *onlyReasoningEffort {
	t.Helper()
	f := &onlyReasoningEffort{needs: needs}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fx", Name: "FX", Key: "sk-fx", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	return f
}

const highInReasoning = `{"model":"fx/m1","messages":[{"role":"user","content":"hi"}],"reasoning":{"effort":"high"}}`

// IcyLiqu1d on X: a Chat client asking high in reasoning.effort, as
// OpenRouter takes it, was read as asking for no level. A model that needs
// one, on an upstream reading reasoning_effort alone, was asked again at
// its lowest, so high went out as low; and the request log said no level.
// Asked again, it goes at the client's own level, and the log says high.
func TestChatReasoningEffortObjectWinsOverLow(t *testing.T) {
	fresh(t)
	up := onlyReasoningEffortOn(t, true)
	s := New()
	rt := postFrom(t, s, "amp", "/v1/chat/completions", highInReasoning)
	got := up.bodies()
	if len(got) != 2 {
		t.Fatalf("asked %d times: %v", len(got), got)
	}
	if e := got[1]["reasoning_effort"]; e != "high" {
		t.Errorf("asked again at %v; the client asked high", e)
	}
	if r, _ := got[1]["reasoning"].(map[string]any); r["effort"] != "high" {
		t.Errorf("the client's reasoning went as %v", got[1]["reasoning"])
	}
	if rt.Effort != "high" {
		t.Errorf("logged at %q; the client asked high", rt.Effort)
	}
}

// The level in reasoning.effort is read as asked: logged, and fitted to
// the model's own levels in the place it was asked, with no second level
// beside it.
func TestChatReasoningEffortObjectReadAndFitted(t *testing.T) {
	fresh(t)
	up := onlyReasoningEffortOn(t, false)
	if err := provider.SetModelEfforts("fx/m1", []string{"low", "medium", "high"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	rt := postFrom(t, s, "amp", "/v1/chat/completions", highInReasoning)
	if rt.Effort != "high" || len(rt.Tries) == 0 || rt.Tries[0].Effort != "high" {
		t.Errorf("logged at %q, tries %+v; the client asked high", rt.Effort, rt.Tries)
	}
	postFrom(t, s, "amp", "/v1/chat/completions", `{"model":"fx/m1","messages":[{"role":"user","content":"hi"}],"reasoning":{"effort":"xhigh"}}`)
	got := up.bodies()
	if len(got) != 2 {
		t.Fatalf("asked %d times", len(got))
	}
	if r, _ := got[1]["reasoning"].(map[string]any); r["effort"] != "high" {
		t.Errorf("xhigh went as %v; the model's highest is high", got[1]["reasoning"])
	}
	if e, ok := got[1]["reasoning_effort"]; ok {
		t.Errorf("a second level beside it: reasoning_effort %v", e)
	}
}

// Every writer of a Chat level writes it where the client named it, so a
// body never names two.
func TestChatEffortWrittenWhereAsked(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"reasoning_effort", `{"reasoning_effort":"high"}`, `{"reasoning_effort":"low"}`},
		{"reasoning.effort", `{"reasoning":{"effort":"high","summary":"auto"}}`, `{"reasoning":{"effort":"low","summary":"auto"}}`},
		{"output_config", `{"output_config":{"effort":"high"}}`, `{"output_config":{"effort":"low"}}`},
		{"none named", `{}`, `{"reasoning_effort":"low"}`},
	} {
		for name, write := range map[string]func([]byte) []byte{
			"withBodyEffort":  func(b []byte) []byte { return withBodyEffort(provider.Chat, b, "low") },
			"withFixedEffort": func(b []byte) []byte { return withFixedEffort(provider.Chat, b, "low") },
		} {
			if got := string(write([]byte(c.body))); got != c.want {
				t.Errorf("%s, %s: %s, want %s", c.name, name, got, c.want)
			}
		}
		if got := bodyEffort(provider.Chat, []byte(c.body)); c.name != "none named" && got != "high" {
			t.Errorf("%s: read as %q", c.name, got)
		}
	}
	if got := string(withEffort(provider.Chat, []byte(`{"reasoning":{"effort":"high"}}`), "low")); got != `{"reasoning":{"effort":"low"}}` {
		t.Errorf("withEffort: %s", got)
	}
}
