package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// agySubagentFixture is one request Antigravity CLI 1.5.19 sent, on
// magpie's launch (GEMINI_API_KEY, GOOGLE_GEMINI_BASE_URL) with its lead on
// a custom model of magpie's, to a stub in a sandbox: its path and body as
// sent, with the sandbox's folder named /home/u. lead is the lead's own
// turn; flash, pro and flash_lite are invoke_subagent's tiers, swarm a
// worker added on gemini-4-hydrogen-high.
type agySubagentFixture struct {
	Path string          `json:"path"`
	Body json.RawMessage `json:"body"`
}

func agySubagentRead(t *testing.T, name string) agySubagentFixture {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "agy-subagent", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var f agySubagentFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// agySubagentUpstream is a Gemini API that notes the path and
// thinkingConfig of the last request.
type agySubagentUpstream struct {
	mu             sync.Mutex
	path, thinking string
}

func (u *agySubagentUpstream) seen() (string, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.path, u.thinking
}

func agySubagentSetup(t *testing.T) *agySubagentUpstream {
	t.Helper()
	fresh(t)
	noRests()
	t.Cleanup(noRests)
	u := &agySubagentUpstream{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.mu.Lock()
		u.path, u.thinking = r.URL.Path, gjson.GetBytes(b, "generationConfig.thinkingConfig").Raw
		u.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1}}`))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Gemini: up.URL + "/v1beta", Models: []string{"lead", "sub", "other"}}); err != nil {
		t.Fatal(err)
	}
	return u
}

// agySubagentAsk sends f as agent would, on the lead's model at lead when
// f is the lead's own turn, and gives the status.
func agySubagentAsk(t *testing.T, s *Server, agent string, f agySubagentFixture) (int, string) {
	t.Helper()
	path := strings.Replace(f.Path, "/models/deepseek/deepseek-v4-flash:", "/models/relay/lead:", 1)
	r := httptest.NewRequest("POST", path, strings.NewReader(string(f.Body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "google-genai-sdk/1.79.1 gl-go/go1.28-20261102-RC01")
	r.Header.Set("X-Goog-Api-Key", TokenFor(agent))
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// Antigravity CLI's subagents and swarm workers name only agy's own
// Gemini models: invoke_subagent's flash is gemini-3.8-flash, pro
// gemini-4-argon, flash_lite gemini-3.1-flash-lite-preview, and a swarm
// worker on gemini-4-hydrogen-high asks gemini-4-hydrogen at HIGH. With
// nothing serving those names they were a 404 (songlairui on X). With a
// model set for agy's subagents each goes on it, at the level agy asked,
// and the trace keeps the name it asked for; the lead's own turn, on
// magpie's model, stays where it was.
func TestAgySubagentMoved(t *testing.T) {
	u := agySubagentSetup(t)
	s := New()
	cases := []struct{ name, asked, thinking string }{
		{"flash", "gemini-3.8-flash", `"thinkingLevel":"MEDIUM"`},
		{"pro", "gemini-4-argon", `"thinkingLevel":"HIGH"`},
		{"flash_lite", "gemini-3.1-flash-lite-preview", `"thinkingBudget":-1`},
		{"swarm", "gemini-4-hydrogen", `"thinkingLevel":"HIGH"`},
	}
	for _, c := range cases {
		if code, body := agySubagentAsk(t, s, "agy", agySubagentRead(t, c.name)); code != 404 {
			t.Fatalf("%s with no model set: %d %s, want the 404 nothing serving %s gives", c.name, code, body, c.asked)
		}
	}
	if err := provider.SetAgySubagentModel("relay/sub"); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if code, body := agySubagentAsk(t, s, "agy", agySubagentRead(t, c.name)); code != 200 {
			t.Fatalf("%s: %d %s", c.name, code, body)
		}
		path, thinking := u.seen()
		if path != "/v1beta/models/sub:streamGenerateContent" || !strings.Contains(thinking, c.thinking) {
			t.Errorf("%s went to %s with %s, want the model set at %s", c.name, path, thinking, c.thinking)
		}
		if r := lastRoute(s); r.Subagent == nil || *r.Subagent != (SubagentPick{Asked: c.asked, To: "relay/sub"}) || r.Model != c.asked {
			t.Errorf("%s trace: model %q subagent %+v", c.name, r.Model, r.Subagent)
		}
	}
	if code, body := agySubagentAsk(t, s, "agy", agySubagentRead(t, "lead")); code != 200 {
		t.Fatalf("lead: %d %s", code, body)
	}
	if path, _ := u.seen(); path != "/v1beta/models/lead:streamGenerateContent" {
		t.Errorf("the lead's turn went to %s", path)
	}
	if r := lastRoute(s); r.Subagent != nil {
		t.Errorf("the lead's turn has a subagent pick %+v", r.Subagent)
	}
	// another agent asking a Gemini name goes as it asks
	if code, _ := agySubagentAsk(t, s, "opencode", agySubagentRead(t, "flash")); code != 404 {
		t.Errorf("opencode's gemini-3.8-flash: %d, want 404 as before", code)
	}
	// read on each request: taken off, agy's ask is its own again
	if err := provider.SetAgySubagentModel(""); err != nil {
		t.Fatal(err)
	}
	if code, _ := agySubagentAsk(t, s, "agy", agySubagentRead(t, "swarm")); code != 404 {
		t.Errorf("taken off: %d, want 404", code)
	}
}

// A model set that magpie doesn't serve, or that the user disabled, leaves
// agy's subagent on the model it asked for, and the trace says why.
func TestAgySubagentKept(t *testing.T) {
	for _, tc := range []struct{ why, target string }{
		{"magpie doesn't serve it now", "relay/missing"},
		{"it is disabled in magpie", "relay/sub"},
	} {
		t.Run(tc.why, func(t *testing.T) {
			u := agySubagentSetup(t)
			// a provider of the user's serving agy's own name
			if err := provider.Save(provider.Provider{ID: "google", Name: "Google", Key: "k", Gemini: agyRelayURL(t) + "/v1beta", Models: []string{"gemini-3.8-flash"}}); err != nil {
				t.Fatal(err)
			}
			if tc.why == "it is disabled in magpie" {
				if err := provider.DisableModels(tc.target); err != nil {
					t.Fatal(err)
				}
			}
			if err := provider.SetAgySubagentModel(tc.target); err != nil {
				t.Fatal(err)
			}
			s := New()
			if code, body := agySubagentAsk(t, s, "agy", agySubagentRead(t, "flash")); code != 200 {
				t.Fatalf("%d %s", code, body)
			}
			if path, _ := u.seen(); path != "/v1beta/models/gemini-3.8-flash:streamGenerateContent" {
				t.Errorf("kept went to %s", path)
			}
			if r := lastRoute(s); r.Subagent == nil || *r.Subagent != (SubagentPick{Asked: "gemini-3.8-flash", To: tc.target, Kept: tc.why}) {
				t.Errorf("kept trace %+v", r.Subagent)
			}
		})
	}
}

// agyRelayURL is the address of relay's upstream.
func agyRelayURL(t *testing.T) string {
	t.Helper()
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(p.Gemini, "/v1beta")
}

// agyOwnModel takes agy's own names, as its requests send them, and
// never a custom model of magpie's.
func TestAgyOwnModel(t *testing.T) {
	for name, want := range map[string]bool{
		"gemini-3.8-flash":              true,
		"models/gemini-4-argon":         true,
		"gemini-3.1-flash-lite-preview": true,
		"gemini-4-hydrogen":             true,
		"relay/gemini-4-hydrogen":       false,
		"deepseek/deepseek-v4-flash":    false,
		"group/auto-gemini":             false,
		"claude-opus-5":                 false,
		"":                              false,
	} {
		if got := agyOwnModel(name); got != want {
			t.Errorf("agyOwnModel(%q) = %v, want %v", name, got, want)
		}
	}
}
