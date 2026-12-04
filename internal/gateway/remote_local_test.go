package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Another magpie's list names, of each model a server on its user's
// computer runs, that server's logo (magpie_local): this magpie's own
// Ollama's, and a Remote magpie's Ollama's, which its list said, through
// the chain. A vendor's, a relay's or a routing group's says none, and an
// agent's list is told none (maohy915 on X: 远程magpie中Ollama的还没有单独列出).
func TestListTellsLocalServer(t *testing.T) {
	fresh(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"ollama/qwen3:8b","object":"model","magpie_by":"Ollama","magpie_local":"ollama","native_endpoints":["/v1/chat/completions"]},`+
			`{"id":"relaya/deepseek-chat","object":"model","magpie_by":"Relay A","native_endpoints":["/v1/chat/completions"]},`+
			`{"id":"group/fast","object":"model","magpie_by":"routing group","magpie_local":"ollama"}]}`)
	}))
	t.Cleanup(remote.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Key: "magpie", Preset: provider.RemoteMagpiePreset, Chat: remote.URL})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find(id)
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	ollama := provider.Provider{ID: "ollama", Name: "Ollama", Preset: "ollama", Icon: "ollama", Chat: "http://127.0.0.1:1/v1"}
	if err := catalog.SaveLive(ollama.ID, ollama.Chat, []catalog.Model{{ID: "llama3.3"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(ollama); err != nil {
		t.Fatal(err)
	}
	list := func(asMagpie bool) map[string]string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/models", nil)
		if asMagpie {
			req.Header.Set(provider.DrawersHeader, "1")
		}
		New().Handler().ServeHTTP(rec, req)
		var out struct {
			Data []struct {
				ID    string  `json:"id"`
				Local *string `json:"magpie_local"`
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, m := range out.Data {
			if m.Local != nil {
				got[m.ID] = *m.Local
			} else {
				got[m.ID] = "-"
			}
		}
		return got
	}
	got := list(true)
	for id, want := range map[string]string{
		"ollama/llama3.3":             "ollama",
		"office/ollama/qwen3:8b":      "ollama",
		"office/relaya/deepseek-chat": "-",
		"office/group/fast":           "-",
	} {
		if got[id] != want {
			t.Errorf("%s: magpie_local %q, want %q (list %v)", id, got[id], want, got)
		}
	}
	for id, v := range list(false) {
		if v != "-" {
			t.Errorf("an agent's list has magpie_local %q on %s", v, id)
		}
	}
}
