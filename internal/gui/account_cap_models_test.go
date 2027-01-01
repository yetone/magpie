package gui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// provider/accountcap takes the models alone an account's caps stop
// (qzcn2 on X), with a cap or by themselves, leaving the cap then; a cap
// that doesn't name them leaves them, as a save of the provider's other
// settings does; none is every model again.
func TestAccountCapModelsRoute(t *testing.T) {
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
	const who = "me@example.com"
	post := func(action, body string) int {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(body)))
		return w.Code
	}
	is := func(when string, cap float64, models ...string) providerJSON {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		in := providerInfo(*p, nil)
		if in.AccountCaps[who] != cap || !slices.Equal(in.AccountCapModels[who], models) {
			t.Fatalf("%s: cap %v for %q, want %v for %q", when, in.AccountCaps[who], in.AccountCapModels[who], cap, models)
		}
		return in
	}
	for _, c := range []struct {
		when, action, body string
		code               int
		cap                float64
		models             []string
	}{
		{"a cap alone, as before", "accountcap", `{"id":"codex","account":"me@example.com","cap":80}`, 200, 80, nil},
		{"the models alone", "accountcap", `{"id":"codex","account":"me@example.com","capModels":["gpt-6.3-astra","gone"]}`, 200, 80, []string{"gpt-6.3-astra", "gone"}},
		{"another cap", "accountcap", `{"id":"codex","account":"me@example.com","cap":60}`, 200, 60, []string{"gpt-6.3-astra", "gone"}},
		{"a window's", "windowcap", `{"id":"codex","account":"me@example.com","window":"Weekly","cap":50}`, 200, 60, []string{"gpt-6.3-astra", "gone"}},
		{"something else saved", "save", `{"id":"codex","name":"Codex","affinity":"session"}`, 200, 60, []string{"gpt-6.3-astra", "gone"}},
		{"both", "accountcap", `{"id":"codex","account":"me@example.com","cap":70.5,"capModels":["gone"]}`, 200, 70.5, []string{"gone"}},
		{"an account it hasn't", "accountcap", `{"id":"codex","account":"nobody@example.com","capModels":["x"]}`, 400, 70.5, []string{"gone"}},
		{"none", "accountcap", `{"id":"codex","account":"me@example.com","capModels":[]}`, 200, 70.5, nil},
		{"the cap left out, off", "accountcap", `{"id":"codex","account":"me@example.com"}`, 200, 0, nil},
	} {
		if code := post(c.action, c.body); code != c.code {
			t.Fatalf("%s: %d, want %d", c.when, code, c.code)
		}
		in := is(c.when, c.cap, c.models...)
		b, _ := json.Marshal(in)
		if strings.Contains(string(b), `"accountCapModels":{"me@example.com":[`) != (len(c.models) > 0) {
			t.Fatalf("%s: sent to the page as %s", c.when, b)
		}
	}
}

// A key whose cap stops chosen models only is held for those, by name, on
// its row; one whose cap stops every model says nothing of any.
func TestKeyCapModelsOnItsRow(t *testing.T) {
	sandboxHome(t)
	now := time.Now()
	old := keyAllowance
	t.Cleanup(func() { keyAllowance = old })
	keyAllowance = func(provider.Provider) (provider.Allowance, bool) {
		return provider.PluginAllowanceForTest([]byte(`{"windows":[{"name":"5 hours","used":85,"span":18000,"resetsAt":"`+now.Add(3*time.Hour).UTC().Format(time.RFC3339)+`"}]}`), now), true
	}
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1", "m2"}, Key: "go-a"}); err != nil {
		t.Fatal(err)
	}
	held := func() *provider.KeyCapState {
		t.Helper()
		p, err := provider.Find("go")
		if err != nil {
			t.Fatal(err)
		}
		in := providerInfo(*p, nil)
		if len(in.KeyList) != 1 {
			t.Fatalf("keys %+v", in.KeyList)
		}
		return in.KeyList[0].CapHeld
	}
	id := provider.KeyID("go-a")
	if err := provider.SetAccountCap("go", id, 80); err != nil {
		t.Fatal(err)
	}
	if h := held(); h == nil || h.Cap != 80 || h.Stops != nil {
		t.Fatalf("for every model: %+v", h)
	}
	if err := provider.SetAccountCapModels("go", id, []string{"m2"}); err != nil {
		t.Fatal(err)
	}
	h := held()
	if h == nil || h.Cap != 80 || h.Used != 85 || !slices.Equal(h.Stops, []string{"m2"}) {
		t.Fatalf("for one: %+v", h)
	}
	if b, _ := json.Marshal(h); !strings.Contains(string(b), `"stops":["m2"]`) {
		t.Fatalf("sent as %s", b)
	}
	if err := provider.SetAccountCap("go", id, 90); err != nil {
		t.Fatal(err)
	}
	if h := held(); h != nil {
		t.Fatalf("under its cap: %+v", h)
	}
}
