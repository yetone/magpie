package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// An Office file sent through another magpie, end to end, as
// TestRemoteMagpieForwardsInlinePDFAsChatFile does for a PDF: that
// magpie's /v1/models says which models take one as a Chat file part
// (magpie_chat_office), this one sends it so to those alone, and a mixed
// group that lands on a third-party Chat upstream there has it back as
// the attachment's text, never relayed raw (#934).
func TestRemoteMagpieForwardsInlineOfficeAsChatFile(t *testing.T) {
	const sample = "UEsDBBQABgAIAAAA"
	const mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

	var mu sync.Mutex
	got := map[string][][]byte{}
	keep := func(at string, r *http.Request) []byte {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[at] = append(got[at], b)
		mu.Unlock()
		return b
	}
	answer := func(at string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
				http.NotFound(w, r)
				return
			}
			keep(at, r)
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
				`data: [DONE]`))
		}
	}

	file := filepath.Join(t.TempDir(), "index.mjs")
	if err := os.WriteFile(file, []byte(`const ID = process.env.FAKE_ID || "agy-tui-test";
export const TestOfficePlugin = async () => ({
  config: async (cfg) => {
    cfg.provider = cfg.provider ?? {};
    cfg.provider[ID] = {
      name: "AGY TUI Test",
      npm: "@ai-sdk/openai-compatible",
      api: "https://fake.invalid/v1",
    };
  },
  // the kinds each model takes, said in its capabilities by a models hook,
  // as agy-tui says them (a config's modalities have no word for Office)
  provider: {
    id: ID,
    models: async () => {
      const model = (id, input) => ({
        id, name: id, npm: "@ai-sdk/openai-compatible",
        api: { id, url: "https://fake.invalid/v1", npm: "@ai-sdk/openai-compatible" },
        limit: { context: 200000, output: 16384 },
        capabilities: { attachment: true, input },
      });
      return {
        "gemini-4-neon": model("gemini-4-neon", { text: true, image: true, pdf: true, office: true }),
        "claude-opus-5-5": model("claude-opus-5-5", { text: true, image: true, pdf: false, office: false }),
      };
    },
  },
  auth: {
    provider: ID,
    methods: [{ type: "api", label: "API key" }],
    loader: async () => ({
      apiKey: "k1",
      fetch: async (input, init) => {
        const u = new URL(typeof input === "string" ? input : input.url);
        const root = String(process.env.FAKE_BASE).replace(/\/v1$/, "");
        const headers = new Headers(init?.headers);
        if (process.env.FAKE_RUN) headers.set("X-Fake-Run", process.env.FAKE_RUN);
        return fetch(root + u.pathname + u.search, { ...init, headers });
      },
    }),
  },
});
`), 0o600); err != nil {
		t.Fatal(err)
	}
	pid := besideFakeAt(t, "agy-tui-test", file, answer("plugin"))

	up := httptest.NewServer(answer("plain"))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plain-chat", Name: "Plain Chat", Chat: up.URL + "/v1", Key: "k", Models: []string{"gemini-4-neon"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("plain-chat", up.URL+"/v1", []catalog.Model{
		{ID: "gemini-4-neon", InputModalities: []string{"text", "image", "office"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}
	// the third-party upstream comes first, beside a plugin that takes one
	if err := provider.SaveGroup(provider.Group{
		ID: "mixed-office", Name: "Mixed Office", Routing: provider.Ordered,
		Members: []string{"plain-chat/gemini-4-neon", pid + "/gemini-4-neon"},
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	t.Cleanup(s.client.CloseIdleConnections)
	h := s.Handler()
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions" {
			r.Body = io.NopCloser(strings.NewReader(string(keep("hop", r))))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(far.Close)
	id, err := provider.Add(provider.Provider{ID: "far", Name: "Far", Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(far.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for model, want := range map[string]bool{
		pid + "/gemini-4-neon":     true,
		pid + "/claude-opus-5-5":   false,
		"plain-chat/gemini-4-neon": false,
		"group/mixed-office":       true,
	} {
		if p.RemoteChatOffice(model) != want {
			t.Errorf("RemoteChatOffice(%s) = %v, want %v", model, !want, want)
		}
	}

	asPart := func(b []byte) bool {
		var body struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(b, &body)
		for _, m := range body.Messages {
			var parts []struct {
				Type string `json:"type"`
				File struct {
					Data string `json:"file_data"`
				} `json:"file"`
			}
			if json.Unmarshal(m.Content, &parts) != nil {
				continue
			}
			for _, part := range parts {
				if part.Type == "file" && part.File.Data == "data:"+mime+";base64,"+sample {
					return true
				}
			}
		}
		return false
	}
	asText := func(b []byte) bool {
		return !strings.Contains(string(b), sample) && !strings.Contains(string(b), `"type":"file"`) && strings.Contains(string(b), "[attachment "+mime+"]")
	}
	for _, c := range []struct {
		name, model, at string
		hop, end        func([]byte) bool
	}{
		{"a plugin that takes one", pid + "/gemini-4-neon", "plugin", asPart, asPart},
		{"a plugin model that doesn't", pid + "/claude-opus-5-5", "plugin", asText, asText},
		{"a third-party Chat upstream", "plain-chat/gemini-4-neon", "plain", asText, asText},
		{"a mixed group landing on that upstream", "group/mixed-office", "plain", asPart, asText},
	} {
		mu.Lock()
		clear(got)
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1beta/models/"+id+"/"+c.model+":streamGenerateContent?alt=sse",
			strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"Read it."},{"inlineData":{"mimeType":"`+mime+`","data":"`+sample+`"}}]}]}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		mu.Lock()
		hop, end := got["hop"], got[c.at]
		mu.Unlock()
		if rec.Code != http.StatusOK || len(hop) != 1 || len(end) != 1 {
			t.Errorf("%s: status %d, %d hops, %d at %s, want 200, 1, 1: %s", c.name, rec.Code, len(hop), len(end), c.at, rec.Body.String())
			continue
		}
		if !c.hop(hop[0]) {
			t.Errorf("%s: sent to the other magpie as %s", c.name, hop[0])
		}
		if !c.end(end[0]) {
			t.Errorf("%s: sent on by the other magpie as %s", c.name, end[0])
		}
	}
}
