package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// equinox0253 on Discord: the accounts a key can be held to list a
// Remote magpie's own accounts, as it lists them to its key here, each
// "<remote>/<provider>/<id>" under the remote; one that doesn't hold a
// request to them (a magpie from before) lists none, nor one off.
func TestCallerKeyModelsListRemoteAccounts(t *testing.T) {
	sandboxHome(t)
	remote := func(holds bool) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if holds && r.Header.Get(provider.RemoteHeldHeader) != "" {
				w.Header().Set(provider.RemoteHoldsHeader, "1")
			}
			if !strings.HasSuffix(r.URL.Path, provider.RemoteAccountsPath) {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, `{"data":[{"provider":"codex","providerName":"Codex","id":"acct-a1","kind":"account","label":"a1@example.com","plan":"pro","on":true},`+
				`{"provider":"openai","providerName":"OpenAI","id":"k-1","kind":"key","label":"k-1"}]}`)
		}))
		t.Cleanup(s.Close)
		return s
	}
	newer, older, off := remote(true), remote(false), remote(true)
	for _, p := range []provider.Provider{
		{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-a", Chat: newer.URL + "/v1", Models: []string{"codex/gpt-5.5"}},
		{ID: "old", Name: "Old", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-b", Chat: older.URL + "/v1", Models: []string{"codex/gpt-5.5"}},
		{ID: "away", Name: "Away", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-c", Chat: off.URL + "/v1", Models: []string{"codex/gpt-5.5"}, Off: true},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/caller-keys/models", nil))
	var l struct{ Accounts []keyModelJSON }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
		t.Fatal(w.Code, w.Body)
	}
	var listed []keyModelJSON
	for _, a := range l.Accounts {
		if a.Remote != "" {
			listed = append(listed, a)
		}
		if strings.HasPrefix(a.ID, "old/codex/") || strings.HasPrefix(a.ID, "away/") && strings.Count(a.ID, "/") > 1 {
			t.Fatalf("listed the accounts of a remote that doesn't hold, or is off: %+v", a)
		}
	}
	want := []keyModelJSON{
		{ID: "office/codex/acct-a1", Name: "a1@example.com", Provider: "office/codex", ProviderName: "Office · Codex", Account: true, Plan: "pro", Remote: "office"},
		{ID: "office/openai/k-1", Name: "k-1", Provider: "office/openai", ProviderName: "Office · OpenAI", Key: true, Remote: "office"},
	}
	if len(listed) != len(want) {
		t.Fatalf("remote accounts %+v", listed)
	}
	for i := range want {
		if !reflect.DeepEqual(listed[i], want[i]) {
			t.Fatalf("remote account %d: %+v, want %+v", i, listed[i], want[i])
		}
	}
	// their names, for a key's badge, once read
	names := provider.AccountNames()
	if names["office/codex/acct-a1"] != "office/codex/a1@example.com" {
		t.Fatalf("names %v", names)
	}
}
