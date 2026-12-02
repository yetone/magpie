package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// keys/accesskey gives one key of a Volcengine provider its own
// account's AccessKey ID and Secret, which its plan is read with
// (HeavenZhi on X: keys of several Ark accounts in one provider). The row
// tells the page the key has one and its ID, never the Secret; the
// provider row tells the page its keys take one; a Save of the editor
// keeps it; clear takes it off; a provider not on Ark takes none.
func TestKeysAccessKey(t *testing.T) {
	sandboxHome(t)
	v, err := provider.FromPreset("volcengine")
	if err != nil {
		t.Fatal(err)
	}
	v.Key, v.KeyName = "ark-a", "Mine"
	v.Keys = []provider.KeyAccount{{Name: "Team", Key: "ark-b"}}
	v.AccessKeyID, v.SecretAccessKey = "AK-1", "SK-1"
	if err := provider.Save(v); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sk-a"}); err != nil {
		t.Fatal(err)
	}
	b := provider.KeyID("ark-b")
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	if w := do("POST", "/api/keys/accesskey", `{"id":"volcengine","ref":"`+b+`","accessKeyID":"AK-2","secret":"SK-2-secret"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if p, _ := provider.Find("volcengine"); p.KeyAccessKeys[b] != (provider.KeyAccessKey{ID: "AK-2", Secret: "SK-2-secret"}) || p.SecretAccessKey != "SK-1" {
		t.Fatalf("saved %+v", p)
	}
	w := do("GET", "/api/providers", "")
	if strings.Contains(w.Body.String(), "SK-2-secret") {
		t.Fatal("the key's Secret went to the page")
	}
	var list struct {
		Providers []struct {
			ID           string `json:"id"`
			KeyAccessKey bool   `json:"keyAccessKey"`
			KeyList      []struct {
				ID        string                     `json:"id"`
				AccessKey *provider.KeyAccessKeyInfo `json:"accessKey"`
			} `json:"keyList"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, p := range list.Providers {
		switch p.ID {
		case "volcengine":
			found++
			if !p.KeyAccessKey {
				t.Fatal("the provider row doesn't say its keys take an access key")
			}
			for _, k := range p.KeyList {
				if (k.ID == b) != (k.AccessKey != nil) || k.AccessKey != nil && *k.AccessKey != (provider.KeyAccessKeyInfo{ID: "AK-2", Secret: true}) {
					t.Fatalf("%s: %+v", k.ID, k.AccessKey)
				}
			}
		case "relay":
			found++
			if p.KeyAccessKey {
				t.Fatal("a relay's keys take a Volcengine access key")
			}
		}
	}
	if found != 2 {
		t.Fatalf("providers in %s", w.Body)
	}
	// the editor's Save, which knows nothing of it, keeps it
	p, _ := provider.Find("volcengine")
	if w := do("POST", "/api/provider/save", `{"id":"volcengine","from":"volcengine","name":"Volcengine Ark","preset":"volcengine","key":"","chat":"`+
		p.Chat+`","responses":"`+p.Responses+`","anthropic":"`+p.Anthropic+`","catalog":"volcengine","accessKeyID":"AK-1"}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if p, _ := provider.Find("volcengine"); p.KeyAccessKeys[b].Secret != "SK-2-secret" || p.SecretAccessKey != "SK-1" {
		t.Fatalf("Save dropped it: %+v", p)
	}
	// no Secret for a new ID, no ID, and a relay's key, are refused
	for _, body := range []string{
		`{"id":"volcengine","ref":"` + b + `","accessKeyID":"AK-3"}`,
		`{"id":"volcengine","ref":"Mine","secret":"x"}`,
		`{"id":"relay","ref":"` + provider.KeyID("sk-a") + `","accessKeyID":"AK-3","secret":"x"}`,
	} {
		if w := do("POST", "/api/keys/accesskey", body); w.Code == 200 {
			t.Fatalf("%s taken", body)
		}
	}
	if w := do("POST", "/api/keys/accesskey", `{"id":"volcengine","ref":"Team","clear":true}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if p, _ := provider.Find("volcengine"); p.KeyAccessKeys != nil {
		t.Fatalf("clear left %+v", p.KeyAccessKeys)
	}
}
