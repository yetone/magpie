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

// The editor's Save says nothing of the weights set beside each key and
// account: they stay as they were, one with a decimal too, which is kept
// in a field of its own (provider/weight.go).
func TestProviderSaveKeepsWeights(t *testing.T) {
	home := sandboxHome(t)
	codexHome := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codexHome)
	jwt := func(c any) string {
		b, _ := json.Marshal(c)
		return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
	}
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":     jwt(map[string]any{"email": "a@x.y", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus", "chatgpt_account_id": "acc"}}),
		"access_token": jwt(map[string]any{"exp": time.Now().Add(24 * time.Hour).Unix()}), "refresh_token": "r", "account_id": "acc"}})
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "auth.json"), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	find := func(id string) *provider.Provider {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sk-one", Keys: []provider.KeyAccount{{Name: "two", Key: "sk-two"}}}); err != nil {
		t.Fatal(err)
	}
	post("/api/keys/weight", `{"id":"relay","ref":"`+provider.KeyID("sk-one")+`","weight":0.5}`)
	post("/api/keys/weight", `{"id":"relay","ref":"`+provider.KeyID("sk-two")+`","weight":2.5}`)
	post("/api/provider/save", `{"id":"relay","from":"relay","name":"Relay 2","key":"","chat":"http://127.0.0.1:1/v1"}`)
	if p := find("relay"); p.Name != "Relay 2" || p.FirstKeyWeight() != 0.5 || p.Keys[0].WeightOf() != 2.5 {
		t.Errorf("after the editor's Save %s's keys weigh %v and %v, want 0.5 and 2.5", p.Name, p.FirstKeyWeight(), p.Keys[0].WeightOf())
	}

	post("/api/provider/accountweight", `{"id":"codex","account":"a@x.y","weight":0.5}`)
	if w := find("codex").AccountWeight("a@x.y"); w != 0.5 {
		t.Fatalf("the account weighs %v, want 0.5", w)
	}
	post("/api/provider/save", `{"id":"codex","from":"codex","name":"ChatGPT","priceRate":2}`)
	if p := find("codex"); p.PriceRate != 2 || p.AccountWeight("a@x.y") != 0.5 {
		t.Errorf("after the editor's Save (rate %v) the account weighs %v, want 0.5", p.PriceRate, p.AccountWeight("a@x.y"))
	}
}
