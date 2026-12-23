package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// With Codex never signed in here, a saved ChatGPT account magpie renews
// itself serves the Codex provider (ErEbus on Discord: the pool given to
// Pi and other agents, Codex itself never signed in). It is renewed in
// magpie's own copy, nothing written where Codex keeps its sign-in, and
// one with no refresh token is never the one serving, and one Pi's login is
// on only with no other.
func TestCodexSavedStandInWithoutLocalLogin(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CODEX_HOME", "")

	var refreshes atomic.Int32
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshes.Add(1)
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":  fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())}),
			"refresh_token": body["refresh_token"] + "-2",
		})
	}))
	defer tokenSrv.Close()
	defer CodexTokenURLForTest(tokenSrv.URL)()

	auth := func(email, acctID, refresh string, exp time.Time) []byte {
		idTok := fakeJWT(map[string]any{
			"email": email,
			"https://api.openai.com/auth": map[string]any{
				"chatgpt_plan_type":  "plus",
				"chatgpt_account_id": acctID,
			},
		})
		b, err := json.Marshal(map[string]any{
			"auth_mode": "chatgpt",
			"tokens": map[string]any{
				"id_token":      idTok,
				"access_token":  fakeJWT(map[string]any{"exp": float64(exp.Unix()), "sub": email}),
				"refresh_token": refresh,
				"account_id":    acctID,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	soon := time.Now().Add(time.Minute) // inside the renewal window
	later := time.Now().Add(48 * time.Hour)

	// one with nothing to renew it by, and one off: still signed out
	if err := writeLogins([]savedLogin{
		{Agent: "codex", User: "bare@example.com", On: true, Auth: auth("bare@example.com", "acct-bare", "", later)},
		{Agent: "codex", User: "off@example.com", On: false, Auth: auth("off@example.com", "acct-off", "r-off", later)},
	}); err != nil {
		t.Fatal(err)
	}
	if p, ok := codexAccount(home); ok {
		t.Fatalf("served by %+v with only an unrenewable and an off account", p.Account)
	}
	signedOut := func() bool {
		for _, x := range Excluded() {
			if x.Agent == "codex" && x.SignedOut {
				return true
			}
		}
		return false
	}
	if !signedOut() {
		t.Fatal("Codex signed out with no account to serve it isn't said")
	}

	// Pi's own login alone: it serves, renewed in Pi's file (piRenew)
	if err := writeLogins([]savedLogin{
		{Agent: "codex", User: "bare@example.com", On: true, Auth: auth("bare@example.com", "acct-bare", "", later)},
		{Agent: "codex", User: "pi@example.com", On: true, Pi: true, Auth: auth("pi@example.com", "acct-pi", "r-pi", later)},
	}); err != nil {
		t.Fatal(err)
	}
	if p, ok := codexAccount(home); !ok || p.Account == nil || p.Account.User != "pi@example.com" || signedOut() {
		t.Fatalf("with Pi's login alone: served %v by %+v, signed out %v", ok, p.Account, signedOut())
	}

	// two accounts magpie renews: the first on serves, the second behind it
	if err := writeLogins([]savedLogin{
		{Agent: "codex", User: "pi@example.com", On: true, Pi: true, Auth: auth("pi@example.com", "acct-pi", "r-pi", later)},
		{Agent: "codex", User: "me@example.com", On: true, Auth: auth("me@example.com", "acct-me", "r-me", soon)},
		{Agent: "codex", User: "work@example.com", On: true, Auth: auth("work@example.com", "acct-work", "r-work", later)},
	}); err != nil {
		t.Fatal(err)
	}
	p, ok := codexAccount(home)
	if !ok {
		t.Fatal("Codex signed out, its saved accounts serve nothing")
	}
	if p.Account == nil || p.Account.User != "me@example.com" || !p.Account.StandIn() || p.Account.AgentsOwn() {
		t.Fatalf("served by %+v", p.Account)
	}
	if signedOut() {
		t.Fatal("still said to be signed out")
	}
	var behind []string
	for _, q := range p.AlsoOn() {
		behind = append(behind, q.Account.User)
	}
	// Pi's stays behind it as it does behind Codex's own (renewed in Pi's
	// file); the one serving isn't there twice
	if strings.Join(behind, ",") != "pi@example.com,work@example.com" {
		t.Fatalf("behind it: %v, want Pi's and work@ (not me@ twice)", behind)
	}

	// its token runs out within minutes: magpie renews it in its own copy
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, CodexBase+"/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Account.sign(context.Background(), req, nil); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if refreshes.Load() != 1 {
		t.Fatalf("%d refreshes, want 1", refreshes.Load())
	}
	if req.Header.Get("Authorization") == "" || req.Header.Get("ChatGPT-Account-Id") != "acct-me" {
		t.Fatalf("signed as %q / %q", req.Header.Get("Authorization"), req.Header.Get("ChatGPT-Account-Id"))
	}
	renewed := false
	for _, l := range readLogins() {
		if l.User == "me@example.com" {
			renewed = strings.Contains(string(l.Auth), `"r-me-2"`)
		}
	}
	if !renewed {
		t.Fatal("the rotated refresh token wasn't kept")
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "auth.json")); !os.IsNotExist(err) {
		t.Fatalf("Codex's auth.json was written (stat: %v)", err)
	}
}
