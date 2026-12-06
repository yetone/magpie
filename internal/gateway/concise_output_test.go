package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The global switch asks for a compact final answer without changing which
// model or reasoning settings the agent chose. The rule goes after the
// agent's own system prompt on each protocol.
func TestConciseOutputAfterTheAgentsPrompt(t *testing.T) {
	fresh(t)
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	// Raw settings keep the check behavioral when the field is removed: the
	// old code ignores the key and sends the body unchanged.
	if err := os.WriteFile(settings.Path(), []byte(`{"conciseOutput":true,"modelSystemPrompts":{"fake/sol":"MODEL"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "When you give the final answer, be concise"
	for _, c := range []struct {
		name       string
		from       provider.Protocol
		body       string
		systemText func(string) string
	}{
		{"anthropic", provider.Anthropic,
			`{"model":"sol","system":"AGENT","messages":[]}`,
			func(body string) string { return gjson.Get(body, "system").String() }},
		{"chat", provider.Chat,
			`{"model":"sol","messages":[{"role":"system","content":"AGENT"},{"role":"user","content":"hi"}]}`,
			chatSystem},
		{"responses", provider.Responses,
			`{"model":"sol","input":[{"type":"message","role":"developer","content":[{"type":"input_text","text":"AGENT"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`,
			func(body string) string {
				return gjson.Get(body, "input.0.content.0.text").String() + "|" + gjson.Get(body, "input.1.content.0.text").String()
			}},
		{"gemini", provider.Gemini,
			`{"systemInstruction":{"parts":[{"text":"AGENT"}]},"contents":[]}`,
			func(body string) string {
				var parts []string
				for _, part := range gjson.Get(body, "systemInstruction.parts").Array() {
					parts = append(parts, part.Get("text").String())
				}
				return strings.Join(parts, "|")
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := provider.Provider{ID: "fake", Models: []string{"sol"}}
			r := httptest.NewRequest("POST", "/", nil)
			got := string(withModelSystem(agentTurn(r), p, "sol", c.from, []byte(c.body)))
			system := c.systemText(got)
			agent, model, rule := strings.Index(system, "AGENT"), strings.Index(system, "MODEL"), strings.Index(system, want)
			if agent < 0 || model < agent || rule < model {
				t.Fatalf("the system prompt was %q, want AGENT, MODEL, then the concise rule\n%s", system, got)
			}
			if strings.Count(system, want) != 1 {
				t.Fatalf("the concise rule was added %d times\n%s", strings.Count(system, want), got)
			}
		})
	}
	body := `{"model":"sol","messages":[{"role":"system","content":"AGENT"},{"role":"user","content":"hi"}]}`
	r := httptest.NewRequest("POST", "/", nil)
	p := provider.Provider{ID: "fake", Models: []string{"sol"}}
	if got := string(withModelSystem(r.WithContext(ownAsk(r.Context())), p, "sol", provider.Chat, []byte(body))); got != body {
		t.Fatalf("magpie's own ask was sent the concise rule: %s", got)
	}
}

// The switch changes the visible-answer instruction only: the provider,
// model, reply limit, sampling and reasoning effort on the wire stay as the
// agent sent them.
func TestConciseOutputKeepsModelAndReasoning(t *testing.T) {
	fresh(t)
	if err := settings.Save(settings.Settings{ConciseOutput: true}); err != nil {
		t.Fatal(err)
	}
	up := &bodies{}
	vendor := httptest.NewServer(up.vendor(provider.Chat))
	t.Cleanup(vendor.Close)
	if err := provider.Save(provider.Provider{
		ID: "fake", Name: "Fake", Key: "k", Models: []string{"sol"},
		Chat: vendor.URL + "/v1",
	}); err != nil {
		t.Fatal(err)
	}
	body := `{"model":"fake/sol","max_tokens":42,"temperature":0.3,"reasoning":{"effort":"high"},"messages":[{"role":"system","content":"AGENT"},{"role":"user","content":"hi"}]}`
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := up.last()
	for path, want := range map[string]string{
		"model":            "sol",
		"max_tokens":       "42",
		"temperature":      "0.3",
		"reasoning.effort": "high",
	} {
		if value := gjson.Get(got, path).String(); value != want {
			t.Errorf("%s on the wire is %q, want %q\n%s", path, value, want, got)
		}
	}
	if system := chatSystem(got); !strings.Contains(system, "When you give the final answer, be concise") {
		t.Fatalf("the concise rule did not reach the vendor's system prompt: %s", got)
	}
}

// A caller's own verbosity is the output-length instruction. The global
// final-answer rule yields to it, while a model's user-written system prompt
// is still added as usual.
func TestConciseOutputYieldsToCallerVerbosity(t *testing.T) {
	fresh(t)
	if err := settings.Save(settings.Settings{
		ConciseOutput:      true,
		ModelSystemPrompts: map[string]string{"fake/sol": "MODEL"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name       string
		from       provider.Protocol
		body       string
		verbosity  string
		want       string
		format     string
		systemText func(string) string
	}{
		{"responses-low", provider.Responses,
			`{"model":"sol","input":[{"type":"message","role":"developer","content":[{"type":"input_text","text":"AGENT"}]}],"text":{"verbosity":"low","format":{"type":"text"}}}`,
			"text.verbosity", "low", "text",
			func(body string) string { return gjson.Get(body, "input.1.content.0.text").String() }},
		{"responses-high", provider.Responses,
			`{"model":"sol","input":[{"type":"message","role":"developer","content":[{"type":"input_text","text":"AGENT"}]}],"text":{"verbosity":"high"}}`,
			"text.verbosity", "high", "",
			func(body string) string { return gjson.Get(body, "input.1.content.0.text").String() }},
		{"chat-low", provider.Chat,
			`{"model":"sol","verbosity":"low","messages":[{"role":"system","content":"AGENT"},{"role":"user","content":"hi"}]}`,
			"verbosity", "low", "",
			chatSystem},
		{"chat-high", provider.Chat,
			`{"model":"sol","verbosity":"high","messages":[{"role":"system","content":"AGENT"},{"role":"user","content":"hi"}]}`,
			"verbosity", "high", "",
			chatSystem},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", nil)
			p := provider.Provider{ID: "fake", Models: []string{"sol"}}
			got := string(withModelSystem(agentTurn(r), p, "sol", c.from, []byte(c.body)))
			system := c.systemText(got)
			if strings.Contains(system, "When you give the final answer, be concise") {
				t.Fatalf("the concise rule was added beside the caller's verbosity\n%s", got)
			}
			if !strings.Contains(got, "AGENT") || !strings.Contains(system, "MODEL") {
				t.Fatalf("the agent or model's own prompt was changed: %q\n%s", system, got)
			}
			if value := gjson.Get(got, c.verbosity).String(); value != c.want {
				t.Fatalf("%s is %q, want %q\n%s", c.verbosity, value, c.want, got)
			}
			if c.format != "" {
				if value := gjson.Get(got, "text.format.type").String(); value != c.format {
					t.Fatalf("text.format is %q, want %q\n%s", value, c.format, got)
				}
			}
		})
	}
}
