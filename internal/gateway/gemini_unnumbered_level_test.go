package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// unnumberedCatalog is models.dev's google entry on 2026-12-23 for the
// Gemini models Google names with no generation: Gemini 4 Helium and two
// aliases, their levels as it lists them. gemini-robotics-er-1.6-preview is
// asked a budget there, and nothing is said of gemini-deep-research.
const unnumberedCatalog = `{"google":{"models":{
	"gemini-helium":{"id":"gemini-helium","reasoning":true,"reasoning_options":[{"type":"effort","values":["minimal","low","medium","high","xhigh"]}]},
	"gemini-pro-latest":{"id":"gemini-pro-latest","reasoning":true,"reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
	"gemini-flash-latest":{"id":"gemini-flash-latest","reasoning":true,"reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
	"gemini-robotics-er-1.6-preview":{"id":"gemini-robotics-er-1.6-preview","reasoning":true,"reasoning_options":[{"type":"toggle"},{"type":"budget_tokens","min":0}]},
	"gemini-deep-research":{"id":"gemini-deep-research","reasoning":true,"reasoning_options":[]},
	"gemini-2.5-flash":{"id":"gemini-2.5-flash","reasoning":true,"reasoning_options":[{"type":"toggle"},{"type":"budget_tokens","min":0,"max":24576}]}}}}`

func unnumberedServe(t *testing.T, u *budgetUp) *Server {
	t.Helper()
	fresh(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(unnumberedCatalog), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "gv", Name: "Google", Key: "k", Catalog: "google", Gemini: up.URL + "/v1beta",
		Models: []string{"gemini-helium", "gemini-pro-latest", "gemini-flash-latest", "gemini-robotics-er-1.6-preview", "gemini-deep-research", "gemini-2.5-flash"}}); err != nil {
		t.Fatal(err)
	}
	return New()
}

// shikihane on Discord, #10702: Gemini 4 Helium is gemini-helium, an id
// that names no generation, so it was asked a thinkingBudget, which it
// turns away with a 400. It is asked the level the client named from its
// first request on, whichever API the client speaks; so are the aliases,
// a Pro's medium as medium. A model models.dev gives a budget's range, or
// says nothing of, keeps its budget, and 2.5 is asked one as before.
func TestGeminiNamedWithNoGenerationToldALevel(t *testing.T) {
	u := &budgetUp{refusing: map[string]bool{"gemini-helium": true}}
	s := unnumberedServe(t, u)
	level := func(l string) map[string]any { return map[string]any{"includeThoughts": true, "thinkingLevel": l} }
	budget := func(n float64) map[string]any { return map[string]any{"includeThoughts": true, "thinkingBudget": n} }
	chat := func(model, effort string) (string, string) {
		return "/v1/chat/completions", `{"model":"gv/` + model + `","stream":true,"reasoning_effort":"` + effort + `","messages":[{"role":"user","content":"hi"}]}`
	}
	responses := func(model, effort string) (string, string) {
		return "/v1/responses", `{"model":"gv/` + model + `","stream":true,"reasoning":{"effort":"` + effort + `"},"input":"hi"}`
	}
	messages := func(model, effort string) (string, string) {
		return "/v1/messages", `{"model":"gv/` + model + `","stream":true,"max_tokens":32000,"thinking":{"type":"adaptive"},"output_config":{"effort":"` + effort + `"},"messages":[{"role":"user","content":"hi"}]}`
	}
	for _, c := range []struct {
		name   string
		ask    func(model, effort string) (string, string)
		model  string
		effort string
		want   map[string]any
	}{
		{"chat", chat, "gemini-helium", "low", level("low")},
		{"chat", chat, "gemini-helium", "medium", level("medium")},
		{"chat", chat, "gemini-helium", "high", level("high")},
		{"chat", chat, "gemini-helium", "xhigh", level("xhigh")},
		{"responses", responses, "gemini-helium", "xhigh", level("xhigh")},
		{"messages", messages, "gemini-helium", "medium", level("medium")},
		{"chat", chat, "gemini-pro-latest", "medium", level("medium")},
		{"chat", chat, "gemini-pro-latest", "high", level("high")},
		{"chat", chat, "gemini-flash-latest", "medium", level("medium")},
		{"chat", chat, "gemini-robotics-er-1.6-preview", "high", budget(24000)},
		{"chat", chat, "gemini-deep-research", "high", budget(24000)},
		{"chat", chat, "gemini-2.5-flash", "high", budget(24000)},
	} {
		before := u.count()
		path, body := c.ask(c.model, c.effort)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
			t.Errorf("%s %s at %s: %d %s", c.name, c.model, c.effort, rec.Code, rec.Body)
			continue
		}
		if n := u.count() - before; n != 1 {
			t.Errorf("%s %s at %s: asked %d times, want once: a budget went first", c.name, c.model, c.effort, n)
		}
		if got := gemini4Thinking(u.last(t).body); !sameThinking(got, c.want) {
			t.Errorf("%s %s at %s: thinkingConfig %v, want %v", c.name, c.model, c.effort, got, c.want)
		}
	}
}

// A Gemini client's own budget to Helium goes as a level at once, not once
// as it came and a 400 (#9964's rule for Gemini 4); one to an alias of a
// Gemini 3, which takes both, goes as it came.
func TestGeminiClientsBudgetToHeliumAsLevel(t *testing.T) {
	u := &budgetUp{refusing: map[string]bool{"gemini-helium": true}}
	s := unnumberedServe(t, u)
	for _, c := range []struct {
		model string
		want  map[string]any
	}{
		{"gemini-helium", map[string]any{"includeThoughts": true, "thinkingLevel": "medium"}},
		{"gemini-flash-latest", map[string]any{"includeThoughts": true, "thinkingBudget": 8192.0}},
	} {
		before := u.count()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1beta/models/gv/"+c.model+":streamGenerateContent?alt=sse",
			strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"includeThoughts":true,"thinkingBudget":8192}}}`)))
		if rec.Code != http.StatusOK || u.count()-before != 1 {
			t.Errorf("%s: %d after %d tries, want 200 after one: %s", c.model, rec.Code, u.count()-before, rec.Body)
			continue
		}
		if got := gemini4Thinking(u.last(t).body); !sameThinking(got, c.want) {
			t.Errorf("%s: thinkingConfig %v, want %v", c.model, got, c.want)
		}
	}
}

// Every other rule that asks a Gemini's generation reads Helium's too: a
// relay serving it is asked a level, not a budget (#2083), an agent asks it
// adaptively, and its output limit leaves room for the thinking it does
// unasked.
func TestGeminiHeliumIsAGemini4(t *testing.T) {
	unnumberedServe(t, &budgetUp{})
	for id, want := range map[string]int{
		"gemini-helium": 4, "models/gemini-helium": 4, "google/gemini-helium": 4, "gemini-pro-latest": 3, "gemini-flash-latest": 3,
		"gemini-robotics-er-1.6-preview": 0, "gemini-deep-research": 0, "gemini-no-such": 0, "argon-gemini-3": 0, "gemini-2.5-flash": 2,
	} {
		if got := geminiGeneration(id); got != want {
			t.Errorf("%s: generation %d, want %d", id, got, want)
		}
	}
	relay := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: "https://relay.example.com", Models: []string{"gemini-helium"}}
	out := geminiLevelBody(relay, provider.Anthropic, "gemini-helium",
		[]byte(`{"model":"gemini-helium","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":24000},"messages":[{"role":"user","content":"hi"}]}`))
	if got := gjson.GetBytes(out, "thinking.type").String(); got != "adaptive" {
		t.Errorf("a relay is sent thinking %q, want adaptive: %s", got, out)
	}
	if got := gjson.GetBytes(out, "output_config.effort").String(); got != "high" {
		t.Errorf("a relay is sent effort %q, want high: %s", got, out)
	}
	if !AsksAdaptively("gemini-helium") {
		t.Error("an agent asks gemini-helium by a budget")
	}
	if !geminiThinksByDefault("gemini-helium") {
		t.Error("gemini-helium is taken for a model that doesn't think unasked")
	}
}
