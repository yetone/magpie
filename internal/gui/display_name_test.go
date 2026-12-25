package gui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// provider/save takes a subscription's display name (VIDDsys39 on X); a
// save that leaves it out, an older page's or another setting's, keeps it,
// and the list says both it and the vendor's name.
func TestDisplayNameRoute(t *testing.T) {
	home := sandboxHome(t)
	jwt := func(claims any) string {
		b, _ := json.Marshal(claims)
		return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
	}
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":     jwt(map[string]any{"email": "me@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus", "chatgpt_account_id": "acct-1"}}),
		"access_token": jwt(map[string]any{"exp": time.Now().Add(24 * time.Hour).Unix()}), "refresh_token": "r", "account_id": "acct-1",
	}})
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	save := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		return w
	}
	listed := func() providerJSON {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil)
	}
	vendor := listed().Name
	for _, c := range []struct{ body, name, display, vendor string }{
		{`{"id":"codex","name":"Codex","displayName":"CX"}`, "CX", "CX", vendor},
		{`{"id":"codex","name":"Codex","affinity":"session"}`, "CX", "CX", vendor},
		{`{"id":"codex","name":"Codex","displayName":""}`, vendor, "", ""},
	} {
		if w := save(c.body); w.Code != 200 {
			t.Fatalf("%s: %d %s", c.body, w.Code, w.Body)
		}
		if p := listed(); p.Name != c.name || p.DisplayName != c.display || p.VendorName != c.vendor || p.ID != "codex" {
			t.Fatalf("%s: listed as %q, display name %q, vendor %q", c.body, p.Name, p.DisplayName, p.VendorName)
		}
	}
	if w := save(`{"id":"relay","name":"Relay","key":"k","chat":"https://relay.example.invalid/v1","new":true}`); w.Code != 200 {
		t.Fatalf("relay: %d %s", w.Code, w.Body)
	}
	if w := save(`{"id":"codex","name":"Codex","displayName":"relay"}`); w.Code == 200 || !strings.Contains(w.Body.String(), "That name is taken") {
		t.Fatalf("a name taken: %d %s", w.Code, w.Body)
	}
	if p := listed(); p.Name != vendor {
		t.Fatalf("a refused name is shown: %q", p.Name)
	}
}
