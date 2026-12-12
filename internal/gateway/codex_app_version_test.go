package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Fawsxie on X: with magpie on, the Codex app's picker had no GPT-6.3
// Astra, which the app showed with magpie off. The backend lists a model
// only to a Codex at least its minimal_client_version (0.177.0 for Astra),
// and the app (ChatGPT 26.1209) carries codex 0.177.0-alpha.2.1 while
// npm's latest was 0.176.1, so magpie, asking for the list it names for
// the app as the newest Codex it knew, asked as an older Codex than the
// app is. The app's own codex is asked as now.
func TestCodexDesktopListAskedAsTheAppsCodex(t *testing.T) {
	codexSignedIn(t)
	codexDeskReset(t)
	was := provider.CodexAppVersions
	t.Cleanup(func() { provider.CodexAppVersions = was })
	provider.CodexAppVersions = func() []string { return []string{"0.177.0-alpha.2.1"} }
	provider.ForgetCodexClientsForTest()
	t.Cleanup(provider.ForgetCodexClientsForTest)
	var asked atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("client_version")
		asked.Store(v)
		// as the backend does: a model is listed to a client at least its
		// minimal_client_version (models-manager/models.json)
		ms := `{"slug":"gpt-6.2-astra","priority":3,"visibility":"list","minimal_client_version":"0.166.0"}`
		if !provider.CodexVersionBehind(v, "0.177.0") {
			ms = `{"slug":"gpt-6.3-astra","priority":1,"visibility":"list","minimal_client_version":"0.177.0"},` + ms
		}
		io.WriteString(w, `{"models":[`+ms+`]}`)
	}))
	defer up.Close()
	wasBase := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = wasBase }()
	CodexDesktopChanged = func() {}

	CodexDesktopCatalog()
	codexDeskAsked(t)
	b, ok := CodexDesktopCatalog()
	if !ok {
		t.Fatal("no list after the backend answered")
	}
	var got struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, m := range got.Models {
		if !strings.Contains(m.Slug, "/") {
			slugs = append(slugs, m.Slug)
		}
	}
	if v, _ := asked.Load().(string); v != "0.177.0" {
		t.Errorf("asked as Codex %q, not the app's 0.177.0", v)
	}
	if !strings.Contains(strings.Join(slugs, " "), "gpt-6.3-astra") {
		t.Errorf("the app's list has no gpt-6.3-astra: %v", slugs)
	}
}
