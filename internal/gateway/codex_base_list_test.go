package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Codex Desktop's "custom model provider" writes a model_providers entry
// with only name, base_url and wire_api, and Codex asks that base_url for
// its model list, GET /models?client_version=0.179.0 with its own
// User-Agent, decoding codex-rs's ModelsResponse ({"models":[…]}).
// OpenAI's list failed it on every refresh: "failed to decode models
// response: Data at line 1 column 1542 (body: 1543 bytes)" (Dx25 on
// Discord). Asked from this computer, without a gateway key, as Codex asks
// it, /models and /v1/models answer Codex's shape, each entry with what
// ModelInfo can't do without.
func TestCodexListAtItsProvidersBaseURL(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	plan := &fake{t: t, ctype: "application/json", reply: `{}`}
	spare := &fake{t: t, ctype: "application/json", reply: `{}`}
	twoProviders(t, plan, spare)
	gw := httptest.NewServer(lanGuard(New().Handler()))
	t.Cleanup(gw.Close)
	for _, path := range []string{"/models", "/v1/models"} {
		for _, ua := range []string{"codex_cli_rs/0.179.0 (Windows 10.0.26200; x86_64) unknown", "Codex Desktop/0.179.0"} {
			req, _ := http.NewRequest("GET", gw.URL+path+"?client_version=0.179.0", nil)
			req.Header.Set("User-Agent", ua)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != 200 {
				t.Fatalf("%s (%s): %d %s", path, ua, res.StatusCode, b)
			}
			// strict, as serde reads it: a body without "models" is the
			// reporter's "Data" error
			var list struct {
				Models *[]codexModelInfo `json:"models"`
			}
			if err := json.Unmarshal(b, &list); err != nil || list.Models == nil {
				t.Fatalf("%s (%s): not Codex's ModelsResponse (%v): %.300s", path, ua, err, b)
			}
			var slugs []string
			for _, m := range *list.Models {
				if m.Slug == nil || m.DisplayName == nil || m.Levels == nil || m.ShellType == nil || m.Visibility == nil ||
					m.SupportedInAPI == nil || m.Priority == nil || m.Verbosity == nil || m.Truncation == nil || m.Tools == nil {
					t.Fatalf("%s: an entry Codex can't read: %.600s", path, b)
				}
				slugs = append(slugs, *m.Slug)
			}
			if !slices.Contains(slugs, "plan/m1") || !slices.Contains(slugs, "spare/m2") {
				t.Fatalf("%s: %v", path, slugs)
			}
		}
	}
}

// Every other client keeps OpenAI's list on /models and /v1/models: one
// without Codex's User-Agent, and Codex's own asks that send no
// client_version (its LM Studio and Ollama providers read OpenAI's list
// there). A Codex on another computer with no gateway key is refused as
// before.
func TestModelsListStaysOpenAIsForOthers(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	plan := &fake{t: t, ctype: "application/json", reply: `{}`}
	spare := &fake{t: t, ctype: "application/json", reply: `{}`}
	twoProviders(t, plan, spare)
	h := lanGuard(New().Handler())
	gw := httptest.NewServer(h)
	t.Cleanup(gw.Close)
	for _, c := range []struct{ path, ua string }{
		{"/v1/models", "OpenAI/Python 2.8.1"},
		{"/v1/models?client_version=0.179.0", "OpenAI/Python 2.8.1"},
		{"/models?client_version=0.179.0", "curl/8.7.1"},
		{"/models", "codex_cli_rs/0.179.0 (Mac OS 26.2.0; arm64) unknown"},
		{"/v1/models", "codex_cli_rs/0.179.0 (Mac OS 26.2.0; arm64) unknown"},
	} {
		req, _ := http.NewRequest("GET", gw.URL+c.path, nil)
		req.Header.Set("User-Agent", c.ua)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		var l struct {
			Object string `json:"object"`
			Data   []struct {
				ID string `json:"id"`
			} `json:"data"`
			Models any `json:"models"`
		}
		if json.Unmarshal(b, &l); res.StatusCode != 200 || l.Object != "list" || len(l.Data) == 0 || l.Models != nil {
			t.Fatalf("%s (%s): %d %.300s", c.path, c.ua, res.StatusCode, b)
		}
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.1.9:5000" // another computer
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(remote.Close)
	refused := func(ua string) int {
		t.Helper()
		req, _ := http.NewRequest("GET", remote.URL+"/models?client_version=0.179.0", nil)
		req.Header.Set("User-Agent", ua)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if codex, other := refused("codex_cli_rs/0.179.0"), refused("curl/8.7.1"); codex < 400 || codex != other {
		t.Fatalf("another computer with no key: Codex %d, another client %d", codex, other)
	}
}

// Codex reads the list at an https base_url (a provider catalog with no
// model_catalog_url, models_endpoint.rs) up to 1 MiB and at an http one
// whole: asked on plain http at a loopback name the list is whole, and
// asked through https, or at a name that may be behind it, it is kept to
// what Codex reads.
func TestCodexBaseListFitsHTTPS(t *testing.T) {
	fresh(t)
	var ms []string
	for i := range 300 {
		ms = append(ms, fmt.Sprintf("model-%03d", i))
	}
	if err := provider.Save(provider.Provider{ID: "many", Name: "Many", Key: "k", Chat: "http://127.0.0.1:9/v1", Models: ms}); err != nil {
		t.Fatal(err)
	}
	ask := func(host string, https bool) (int, int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/models?client_version=0.179.0", nil)
		req.Host = host
		req.Header.Set("User-Agent", "codex_cli_rs/0.179.0")
		if https {
			req.Header.Set("X-Forwarded-Proto", "https")
		}
		w := httptest.NewRecorder()
		New().Handler().ServeHTTP(w, req)
		var list struct {
			Models []codexModelInfo `json:"models"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		out, _ := strconv.Atoi(w.Header().Get("X-Magpie-Left-Out"))
		return len(list.Models), out
	}
	if n, out := ask("127.0.0.1:3425", false); n != 300 || out != 0 {
		t.Errorf("plain http at 127.0.0.1: %d listed, %d left out", n, out)
	}
	for _, c := range []struct {
		host  string
		https bool
	}{{"127.0.0.1:3425", true}, {"hq.tail1234.ts.net", false}} {
		if n, out := ask(c.host, c.https); n+out != 300 || out == 0 {
			t.Errorf("%s (https %v): %d listed, %d left out", c.host, c.https, n, out)
		}
	}
}
