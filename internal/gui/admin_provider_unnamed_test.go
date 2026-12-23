package gui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A save through the management API that leaves the id out goes to the
// saved provider its preset or its name falls on, whose key a blank one
// keeps: it is held to where that provider's keys go, as one that gives
// the id is. A preset's key still changes, and one more is still added
// beside it.
func TestAdminAPISaveWithNoIDKeepsWhereKeysGo(t *testing.T) {
	sandboxHome(t)
	const canary = "sk-canary-0123456789abcdef"
	for _, body := range []string{
		`{"preset":"deepseek","key":"` + canary + `"}`,
		`{"id":"relay","name":"Relay","chat":"https://relay.example/v1","key":"` + canary + `"}`,
		`{"id":"other","name":"Shown","chat":"https://other.example/v1","key":"` + canary + `"}`,
	} {
		if w := adminDo(t, "POST", "/provider/save", body); w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	saved := func() string {
		t.Helper()
		var out []*provider.Provider
		for _, id := range []string{"deepseek", "relay", "other"} {
			p, err := provider.Find(id)
			if err != nil || p.ID != id || p.Key != canary {
				t.Fatalf("%s: %+v %v", id, p, err)
			}
			out = append(out, p)
		}
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	before := saved()
	const there = "https://caller.example/v1"
	for _, body := range []string{
		`{"preset":"deepseek","mediaURL":"` + there + `"}`,
		`{"preset":"deepseek","decisions":"` + there + `"}`,
		`{"preset":"deepseek","proxy":"http://caller.example:1"}`,
		`{"preset":"deepseek","headers":{"X-To":"me"}}`,
		`{"PRESET":"deepseek","Proxy":"http://caller.example:1"}`,
		`{"preset":"deepseek","new":false,"proxy":"http://caller.example:1"}`,
		`{"preset":"deepseek","id":"","proxy":"http://caller.example:1"}`,
		`{"preset":"deepseek","id":" ","key":"sk-own","proxy":"http://caller.example:1"}`,
		`{"preset":"deepseek","id":"new","from":" ","key":"sk-own","proxy":"http://caller.example:1"}`,
		`{"name":"Relay","chat":"` + there + `","key":"sk-own"}`,
		`{"name":" relay ","id":" ","chat":"` + there + `","key":"sk-own"}`,
		`{"name":"Relay","id":"new","from":" ","chat":"` + there + `","key":"sk-own"}`,
	} {
		if w := adminDo(t, "POST", "/provider/save", body); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403 (%.200s)", body, w.Code, w.Body)
		}
	}
	if t.Failed() {
		return
	}
	if now := saved(); now != before {
		t.Errorf("a saved provider changed:\n%s\n%s", before, now)
	}

	for _, body := range []string{
		`{"preset":"deepseek","key":"sk-next"}`,
		`{"preset":"deepseek","new":true,"key":"sk-second","proxy":"http://127.0.0.1:1"}`,
		`{"name":"Relay","new":true,"chat":"` + there + `","key":"sk-own"}`,
		// the name of a provider under another id: one more, as before
		`{"name":"Shown","chat":"` + there + `","key":"sk-own"}`,
	} {
		if w := adminDo(t, "POST", "/provider/save", body); w.Code != 200 {
			t.Errorf("%s: %d, want 200 (%.200s)", body, w.Code, w.Body)
		}
	}
	if p, err := provider.Find("deepseek"); err != nil || p.Key != "sk-next" || p.Proxy != "" {
		t.Errorf("the preset's key didn't change alone: %+v %v", p, err)
	}
	for _, id := range []string{"relay", "other"} {
		if p, err := provider.Find(id); err != nil || p.Key != canary {
			t.Errorf("%s was replaced: %+v %v", id, p, err)
		}
	}
	if p, err := provider.Find("shown"); err != nil || p.ID != "shown" || p.Key != "sk-own" {
		t.Errorf("the one of that name wasn't added: %+v %v", p, err)
	}
}

// An account removed from magpie keeps its settings for when it is added
// again, so the management API doesn't set its proxy meanwhile, nor drop
// the one it has.
func TestAdminAPILeavesARemovedAccount(t *testing.T) {
	home := sandboxHome(t)
	dir := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"removed-test","account_id":"acct-removed"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Proxy = "http://127.0.0.1:7890"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := provider.Delete("codex"); err != nil {
		t.Fatal(err)
	}
	if p, _ := provider.Find("codex"); p != nil {
		t.Fatal("the account wasn't removed")
	}
	for _, body := range []string{
		`{"id":"codex","proxy":"http://caller.example:1"}`,
		`{"id":" Codex ","proxy":"http://caller.example:1"}`,
		`{"name":"codex","proxy":"http://caller.example:1"}`,
		`{"id":"codex","models":[]}`,
	} {
		if w := adminDo(t, "POST", "/provider/save", body); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403 (%.200s)", body, w.Code, w.Body)
		}
	}
	if err := provider.ShowAccount("codex"); err != nil {
		t.Fatal(err)
	}
	if p, err := provider.Find("codex"); err != nil || p.Proxy != "http://127.0.0.1:7890" {
		t.Errorf("the account's proxy changed: %+v %v", p, err)
	}
}
