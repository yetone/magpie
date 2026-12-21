package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// An import through a plugin may run a CLI (agy). Check the proxy the
// child actually sees, without sending a request or returning its URL.
func TestPluginFileImportProxy(t *testing.T) {
	bun := testenv.Bun(t)
	sandboxHome(t)
	// The import reply lists providers. Keep catalog discovery local.
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"importer":{"id":"importer","models":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	const saved = "http://127.0.0.1:8101"
	const own = "http://127.0.0.1:8102"
	if err := settings.Save(settings.Settings{Proxies: []settings.NamedProxy{{ID: "px", Name: "saved", URL: saved}}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	js := `import { execFileSync } from "node:child_process"
export default async () => ({
  auth: { provider: "importer", methods: [{ type: "api", label: "key" }],
    async import([want]) {
      const code = 'process.stdout.write(process.env.HTTPS_PROXY || "direct")'
      const actual = execFileSync(process.execPath, ["-e", code], { encoding: "utf8" })
      if (actual !== want) return { type: "failed", error: "wrong child proxy" }
      return { type: "success", key: "fake", accountId: "ann" }
    }
  }
})`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Add(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(extra, want string, status int) {
		t.Helper()
		body := `{"agent":"importer","files":["` + want + `"]` + extra + `}`
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/signin/import", strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("import %s: HTTP %d, want %d", extra, w.Code, status)
		}
		if status == 200 {
			var out struct{ Results []provider.ImportedAccount }
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Results) != 1 || out.Results[0].User != "ann" || out.Results[0].Status == "failed" {
				t.Fatalf("import %s: %v, results %+v", extra, err, out.Results)
			}
		}
	}
	post(`,"proxy":"@px"`, saved, 200)
	if err := provider.Save(provider.Provider{ID: "importer", Proxy: own}); err != nil {
		t.Fatal(err)
	}
	post(`,"proxy":" direct "`, "direct", 200)
	post(`,"proxy":"http://127.0.0.1:8103"`, "http://127.0.0.1:8103", 200)
	post(`,"proxy":"ftp://bad"`, "", 400)
	post(`,"proxy":"@missing"`, "", 400)
	post(`,"proxy":"direct","target":{"email":"ann","workspace":"ws"}`, "", 400)
	post("", own, 200)
	if provider.ProxyOfLogin("importer", "ann") != own {
		t.Fatal("an import changed the account's proxy")
	}
}
