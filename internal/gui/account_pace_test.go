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

// provider/windowcap takes whether windows are kept to their pace in place
// of a share (chet030714 on X), leaving the share; the providers list gives
// it back, and a save of the provider's other settings, which doesn't name
// it, keeps it.
func TestWindowPaceRoute(t *testing.T) {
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
	post := func(action, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", action, body, w.Code, w.Body)
		}
	}
	listed := func() providerJSON {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil)
	}
	const who = "me@example.com"
	post("windowcap", `{"id":"codex","account":"me@example.com","window":"Weekly","cap":90}`)
	post("windowcap", `{"id":"codex","account":"me@example.com","window":"Weekly","pace":true}`)
	post("windowcap", `{"id":"codex","account":"me@example.com","windows":["5 hours","Opus weekly"],"pace":true}`)
	in := listed()
	if m := in.AccountWindowPaces[who]; len(m) != 3 || !m["weekly"] || !m["5 hours"] || !m["opus weekly"] || in.AccountWindowCaps[who]["weekly"] != 90 {
		t.Fatalf("listed as %v, shares %v", in.AccountWindowPaces, in.AccountWindowCaps)
	}
	if b, _ := json.Marshal(in); !strings.Contains(string(b), `"accountWindowPaces":{"me@example.com":{`) {
		t.Fatalf("sent to the page as %s", b)
	}
	post("save", `{"id":"codex","name":"Codex","affinity":"session"}`)
	if m := listed().AccountWindowPaces[who]; len(m) != 3 {
		t.Fatalf("after a save of something else: %v", m)
	}
	post("windowcap", `{"id":"codex","account":"me@example.com","windows":["weekly","5 hours","opus weekly"],"pace":false}`)
	if in = listed(); len(in.AccountWindowPaces) != 0 || in.AccountWindowCaps[who]["weekly"] != 90 {
		t.Fatalf("turned off: %v, shares %v", in.AccountWindowPaces, in.AccountWindowCaps)
	}
}

// A key held by its pace says so on its row, and in which window, where a
// share says its number alone.
func TestKeyPaceOnItsRow(t *testing.T) {
	sandboxHome(t)
	now := time.Now()
	old := keyAllowance
	t.Cleanup(func() { keyAllowance = old })
	keyAllowance = func(provider.Provider) (provider.Allowance, bool) {
		// 40% of the five hours gone by
		return provider.PluginAllowanceForTest([]byte(`{"windows":[{"name":"5 hours","used":60,"span":18000,"resetsAt":"`+now.Add(3*time.Hour).UTC().Format(time.RFC3339)+`"}]}`), now), true
	}
	p := provider.Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1"}, Key: "go-a"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	held := func() *provider.KeyCapState {
		t.Helper()
		got, err := provider.Find("go")
		if err != nil {
			t.Fatal(err)
		}
		ks := providerInfo(*got, nil).KeyList
		if len(ks) != 1 {
			t.Fatalf("keys %+v", ks)
		}
		return ks[0].CapHeld
	}
	if h := held(); h != nil {
		t.Fatalf("kept to no pace, held as %+v", h)
	}
	if err := provider.SetWindowPace("go", provider.KeyID("go-a"), "5 hours", true); err != nil {
		t.Fatal(err)
	}
	if h := held(); h == nil || !h.Pace || h.Window != "5 hours" || h.Used != 60 || h.Cap != 40 || h.Back.IsZero() {
		t.Fatalf("held as %+v", h)
	}
	if err := provider.SetWindowCap("go", provider.KeyID("go-a"), "5 hours", 50); err != nil {
		t.Fatal(err)
	}
	if h := held(); h == nil || h.Pace || h.Window != "" || h.Cap != 50 {
		t.Fatalf("past its share too, held as %+v", h)
	}
}
