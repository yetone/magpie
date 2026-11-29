package provider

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
)

// kodoList is a relay's model list as OpenKodo's reads (Huarin_Ou on X):
// Claude Opus first, a free model and a cheap DeepSeek one further down.
const kodoList = `{"data":[{"id":"claude-opus-5-5"},{"id":"claude-sonnet-5"},{"id":"claude-haiku-5-5"},{"id":"gpt-6.1-sol"},{"id":"deepseek-v4.1-flash"},{"id":"glm-4.7-flash"}]}`

// writeProbeCatalog writes a catalog pricing kodoList's models as
// models.dev does: Opus at $4/$20, Sonnet and GPT at $2/$10, Haiku at
// $0.1/$0.5, DeepSeek's flash at $0.15/$0.6, and GLM's flash at $0.
func writeProbeCatalog(t *testing.T) {
	t.Helper()
	row := func(id, name, family string, in, out float64) string {
		b, _ := json.Marshal(map[string]any{"id": id, "name": name, "family": family, "tool_call": true,
			"modalities": map[string]any{"input": []string{"text"}, "output": []string{"text"}},
			"limit":      map[string]any{"context": 200000, "output": 32000},
			"cost":       map[string]any{"input": in, "output": out}})
		return `"` + id + `":` + string(b)
	}
	prov := func(id, name string, rows ...string) string {
		return `"` + id + `":{"id":"` + id + `","name":"` + name + `","models":{` + strings.Join(rows, ",") + `}}`
	}
	body := "{" + strings.Join([]string{
		prov("anthropic", "Anthropic",
			row("claude-opus-5-5", "Claude Opus 5.5", "claude-opus", 4, 20),
			row("claude-sonnet-5", "Claude Sonnet 5", "claude-sonnet", 2, 10),
			row("claude-haiku-5-5", "Claude Haiku 5.5", "claude-haiku", 0.1, 0.5)),
		prov("openai", "OpenAI", row("gpt-6.1-sol", "GPT-6.1 Sol", "gpt", 2, 10)),
		prov("deepseek", "DeepSeek", row("deepseek-v4.1-flash", "DeepSeek V4.1 Flash", "deepseek", 0.15, 0.6)),
		prov("zhipuai", "Zhipu AI", row("glm-4.7-flash", "GLM-4.7-Flash", "glm-flash", 0, 0)),
	}, ",") + "}"
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// kodoRelay serves kodoList and answers every API, recording the model
// each probe asked for, by path.
func kodoRelay(t *testing.T) (*httptest.Server, func() map[string]string) {
	var mu sync.Mutex
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, kodoList)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var in struct{ Model string }
		_ = json.Unmarshal(b, &in)
		m := in.Model
		if m == "" { // Gemini names it in the path
			if i := strings.Index(r.URL.Path, "/models/"); i >= 0 {
				m, _, _ = strings.Cut(r.URL.Path[i+len("/models/"):], ":")
			}
		}
		mu.Lock()
		got[r.URL.Path] = m
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			io.WriteString(w, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"length"}]}`)
		case strings.HasSuffix(r.URL.Path, "/messages"):
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"stop_reason":"max_tokens"}`)
		case strings.HasSuffix(r.URL.Path, "/responses"):
			io.WriteString(w, `{"id":"r","object":"response","status":"incomplete","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}]}`)
		default:
			io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"hi"}]}}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]string{}
		for k, v := range got {
			out[k] = v
		}
		return out
	}
}

// A provider's Test asks each endpoint for the cheapest model made for
// it, not the first its list has (Huarin_Ou on X: OpenKodo listed Claude
// Opus 5.5 first, Test asked it on every endpoint and the relay billed
// $0.0028 for "nothing", beside a free DeepSeek model the user meant to
// use). The Anthropic endpoint still gets a Claude model: the cheapest.
func TestTestAsksTheCheapestModel(t *testing.T) {
	detectHome(t)
	writeProbeCatalog(t)
	srv, got := kodoRelay(t)
	p := Provider{ID: "openkodo", Name: "OpenKodo", Key: "sk-kodo",
		Chat: srv.URL + "/v1", Responses: srv.URL + "/v1", Anthropic: srv.URL}
	for _, r := range p.Test(context.Background()) {
		if !r.OK {
			t.Errorf("%s: %+v", r.Protocol, r)
		}
	}
	asked := got()
	if m := asked["/v1/chat/completions"]; m != "glm-4.7-flash" {
		t.Errorf("chat asked %q, want the free glm-4.7-flash (all %v)", m, asked)
	}
	if m := asked["/v1/responses"]; m != "glm-4.7-flash" {
		t.Errorf("responses asked %q, want the free glm-4.7-flash (all %v)", m, asked)
	}
	if m := asked["/v1/messages"]; m != "claude-haiku-5-5" {
		t.Errorf("anthropic asked %q, want the cheapest Claude, claude-haiku-5-5 (all %v)", m, asked)
	}
	for path, m := range asked {
		if m == "claude-opus-5-5" {
			t.Errorf("%s asked Claude Opus", path)
		}
	}
}

// Detect APIs does the same: each API is asked for the cheapest model
// made for it.
func TestDetectAsksTheCheapestModel(t *testing.T) {
	detectHome(t)
	writeProbeCatalog(t)
	srv, got := kodoRelay(t)
	p := Provider{Name: "OpenKodo", Key: "sk-kodo"}
	if _, err := p.Detect(context.Background(), srv.URL, ""); err != nil {
		t.Fatal(err)
	}
	asked := got()
	for path, want := range map[string]string{
		"/v1/chat/completions": "glm-4.7-flash",
		"/v1/messages":         "claude-haiku-5-5",
		"/v1/responses":        "gpt-6.1-sol",
	} {
		if m := asked[path]; m != want {
			t.Errorf("%s asked %q, want %q (all %v)", path, m, want, asked)
		}
	}
	for path, m := range asked {
		if m == "claude-opus-5-5" {
			t.Errorf("%s asked Claude Opus", path)
		}
	}
}

// The order: free, then priced by what a probe costs, then unpriced, in
// the list's order within each.
func TestByProbeCost(t *testing.T) {
	detectHome(t)
	writeProbeCatalog(t)
	p := Provider{ID: "openkodo", Name: "OpenKodo", Key: "sk"}
	ms := []catalog.Model{{ID: "kodo-mystery"}, {ID: "claude-opus-5-5"}, {ID: "claude-haiku-5-5"},
		{ID: "kodo-own-free", Free: true}, {ID: "deepseek-v4.1-flash"}, {ID: "glm-4.7-flash"}, {ID: "kodo-other"}}
	var ids []string
	for _, m := range p.byProbeCost(ms) {
		ids = append(ids, m.ID)
	}
	want := "kodo-own-free glm-4.7-flash claude-haiku-5-5 deepseek-v4.1-flash claude-opus-5-5 kodo-mystery kodo-other"
	if got := strings.Join(ids, " "); got != want {
		t.Errorf("order\n got %s\nwant %s", got, want)
	}
	if ms[0].ID != "kodo-mystery" {
		t.Error("byProbeCost changed the caller's slice")
	}
	if got := p.idsByProbeCost([]string{"claude-opus-5-5", "deepseek-v4.1-flash"}); strings.Join(got, " ") != "deepseek-v4.1-flash claude-opus-5-5" {
		t.Errorf("idsByProbeCost %v", got)
	}
}
