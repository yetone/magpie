package provider

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// #10274: OpenAIBase falls back to Responses for an unrestricted key provider
// with no Chat URL, stays empty for Responses-restricted keys and account-backed
// providers (such as ChatGPT/Codex), and Test probes embeddings at that base.
func TestOpenAIBaseResponsesOnlyFallback(t *testing.T) {
	p := Provider{ID: "resp-only", Name: "RespOnly", Responses: "https://up.example/v1", BaseAPI: "responses", Key: "k"}
	if got := p.OpenAIBase(); got != "https://up.example/v1" {
		t.Fatalf("responses-only OpenAIBase = %q, want https://up.example/v1", got)
	}
	both := Provider{ID: "both", Chat: "https://chat.example/v1", Responses: "https://resp.example/v1", Key: "k"}
	if got := both.OpenAIBase(); got != "https://chat.example/v1" {
		t.Fatalf("chat+responses OpenAIBase = %q, want chat base", got)
	}
	restricted := Provider{ID: "restricted", Responses: "https://up.example/v1", Key: "k", KeyProtocol: Responses}
	if got := restricted.OpenAIBase(); got != "" {
		t.Fatalf("responses-restricted key OpenAIBase = %q, want empty", got)
	}
	acct := Provider{ID: "codex", Responses: "https://chatgpt.com/backend-api/codex", Account: &Account{Agent: "codex"}}
	if got := acct.OpenAIBase(); got != "" {
		t.Fatalf("account-backed OpenAIBase = %q, want empty", got)
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/embeddings" {
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer up.Close()

	rp := Provider{ID: "resp-probe", Name: "RespProbe", Responses: up.URL + "/v1", BaseAPI: "responses", Key: "k"}
	if err := catalog.SaveLive(rp.ID, rp.Responses, []catalog.Model{{ID: "text-embedding-3-small", Serves: catalog.ServesEmbedding}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(rp); err != nil {
		t.Fatal(err)
	}
	res := rp.TestModels(t.Context(), []string{"text-embedding-3-small"})
	if len(res) != 1 || !res[0].OK {
		t.Fatalf("TestModels(text-embedding-3-small) failed: %+v (paths=%v)", res, paths)
	}
	if len(paths) != 1 || paths[0] != "/v1/embeddings" {
		t.Fatalf("probe paths = %v, want [/v1/embeddings]", paths)
	}
	if !strings.HasPrefix(rp.OpenAIBase(), up.URL) {
		t.Fatalf("OpenAIBase = %q", rp.OpenAIBase())
	}
}
