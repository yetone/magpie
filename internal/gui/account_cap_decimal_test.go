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

// provider/accountcap and windowcap take a cap with one decimal place
// (dzxx on Discord: 99.9), refuse one past 99.9, under 0.1 or with two
// decimals, and the providers list gives it back as set.
func TestAccountCapDecimalRoute(t *testing.T) {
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
	post := func(action, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(body)))
		return w
	}
	if w := post("accountcap", `{"id":"codex","account":"me@example.com","cap":99.9}`); w.Code != 200 {
		t.Fatalf("99.9: %d %s", w.Code, w.Body)
	}
	if w := post("windowcap", `{"id":"codex","account":"me@example.com","window":"Weekly","cap":99.5}`); w.Code != 200 {
		t.Fatalf("the week at 99.5: %d %s", w.Code, w.Body)
	}
	for _, bad := range []string{
		`"cap":0.05`, `"cap":99.95`, `"cap":100`, `"cap":150`, `"cap":12.34`,
	} {
		if w := post("accountcap", `{"id":"codex","account":"me@example.com",`+bad+`}`); w.Code == 200 {
			t.Errorf("account %s taken", bad)
		}
	}
	for _, bad := range []string{`"cap":0.05`, `"cap":99.95`, `"cap":100.5`, `"cap":150`} {
		if w := post("windowcap", `{"id":"codex","account":"me@example.com","window":"Weekly",`+bad+`}`); w.Code == 200 {
			t.Errorf("window %s taken", bad)
		}
	}
	c := provider.AccountCapsOf("codex", "me@example.com")
	if c.All != 99.9 || c.Window("weekly") != 99.5 {
		t.Fatalf("a refused cap changed them: %+v", c)
	}
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	info := providerInfo(*p, nil)
	if info.AccountCaps["me@example.com"] != 99.9 || info.AccountWindowCaps["me@example.com"]["weekly"] != 99.5 {
		t.Fatalf("listed as %v %v", info.AccountCaps, info.AccountWindowCaps)
	}
	b, _ := json.Marshal(info)
	if !strings.Contains(string(b), `"accountCaps":{"me@example.com":99.9}`) || strings.Contains(string(b), "Permille") {
		t.Fatalf("sent to the page as %s", b)
	}
	// a whole cap goes as it went: 70, not 70.0
	if w := post("accountcap", `{"id":"codex","account":"me@example.com","cap":70}`); w.Code != 200 {
		t.Fatalf("70: %d %s", w.Code, w.Body)
	}
	p, _ = provider.Find("codex")
	if b, _ = json.Marshal(providerInfo(*p, nil)); !strings.Contains(string(b), `"accountCaps":{"me@example.com":70}`) {
		t.Fatalf("a whole cap sent as %s", b)
	}
}
