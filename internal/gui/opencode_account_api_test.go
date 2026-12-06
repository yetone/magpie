package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The OpenCode account (CorrectRoad on X) is shown on the OpenCode Zen
// and Go providers' editors alone, by whose account and org it is and
// never by a token; Sign out forgets it, and a test never starts a
// sign-in at the real Console.
func TestOpenCodeAccountRoutes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "zen", Name: "OpenCode Zen", Preset: "opencode-zen", Key: "sk-1", Chat: "https://opencode.ai/zen/v1"},
		{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Key: "sk-2", Chat: provider.OpenCodeGoChat},
		{ID: "ds", Name: "DeepSeek", Preset: "deepseek", Key: "sk-3", Chat: "https://api.deepseek.com/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "opencode-account.json"),
		[]byte(`{"access":"oc-secret-access","refresh":"oc-secret-refresh","expires":0,"email":"a@example.com","orgId":"org_1","orgName":"Alpha"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	accounts := func() (map[string]string, string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var got struct {
			Providers []struct {
				ID              string
				OpencodeAccount *struct {
					SignedIn   bool
					Email, Org string
				}
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, p := range got.Providers {
			if a := p.OpencodeAccount; a != nil {
				out[p.ID] = "out"
				if a.SignedIn {
					out[p.ID] = "in " + a.Email + " " + a.Org
				}
			}
		}
		return out, w.Body.String()
	}
	got, body := accounts()
	if got["zen"] != "in a@example.com Alpha" || got["go"] != "in a@example.com Alpha" || len(got) != 2 {
		t.Fatalf("before: %v", got)
	}
	if strings.Contains(body, "oc-secret") {
		t.Fatal("a token went to the page")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/opencode/signin", strings.NewReader("{}")))
	if w.Code == http.StatusOK {
		t.Fatalf("a test started a sign-in at the real Console: %s", w.Body)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/opencode/signout", strings.NewReader("{}")))
	if w.Code != http.StatusOK {
		t.Fatalf("signout: %d %s", w.Code, w.Body)
	}
	if got, _ := accounts(); got["zen"] != "out" || got["go"] != "out" {
		t.Fatalf("after: %v", got)
	}
}
