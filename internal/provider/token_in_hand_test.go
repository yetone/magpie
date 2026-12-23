package provider

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// One account's refresh is a round trip to OpenAI, held here for as long as
// the test likes. A request of another saved account, and one of the
// account Codex itself is on, goes with the token it has meanwhile: each
// waited for the lock of the refresh, one for all the accounts, before it
// was routed (#11204).
func TestTokenWithTimeLeftWaitsForNoRefresh(t *testing.T) {
	due := fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Minute).Unix()), "of": "the one refreshed"})
	savedCodexAccount(t, due)
	if err := againCodex("other@example.com", "acct-other"); err != nil {
		t.Fatal(err)
	}
	type got struct {
		tok string
		err error
	}
	out, back := make(chan struct{}), make(chan struct{})
	letGo := sync.OnceFunc(func() { close(back) })
	defer letGo()
	h := holdRefresh(t, false, func() { close(out); <-back })
	refreshed := make(chan got, 1)
	go func() {
		tok, _, err := renewSavedLogin(context.Background(), "codex", "old@example.com", false)
		refreshed <- got{tok, err}
	}()
	select {
	case <-out:
	case r := <-refreshed:
		t.Fatalf("no refresh was asked for: %+v", r)
	case <-time.After(30 * time.Second):
		t.Fatal("no refresh was asked for in 30s")
	}

	saved := make(chan got, 1)
	go func() {
		tok, id, err := renewSavedLogin(context.Background(), "codex", "other@example.com", false)
		if id != "acct-other" {
			t.Errorf("the request names account %q", id)
		}
		saved <- got{tok, err}
	}()
	select {
	case r := <-saved:
		if r.err != nil || r.tok != againAccess {
			t.Errorf("the other account's request goes with %q (%v), not its own token", r.tok, r.err)
		}
	case <-time.After(20 * time.Second):
		t.Error("another account's request waits for this one's refresh")
	}
	letGo()
	r := <-refreshed
	if r.err != nil || r.tok == due || r.tok == "" {
		t.Errorf("the refreshed account's request goes with %q (%v)", r.tok, r.err)
	}
	if h.asked() != "r-old" {
		t.Errorf("refreshes asked with %q, want r-old alone", h.asked())
	}
}

// Codex's own account likewise: a token with time left is taken with no
// lock, so a refresh of it that is out (in this magpie, or another holding
// the lock's file) keeps no request waiting.
func TestCodexTokenWithTimeLeftTakesNoLock(t *testing.T) {
	signIn(t)
	done := make(chan struct{})
	codexMu.Lock() // a refresh is out
	defer func() { codexMu.Unlock(); <-done }()
	go func() {
		defer close(done)
		tok, id, err := codexTokenRenewing(context.Background(), codexHome(), "")
		if err != nil || tok == "" || id != "acct-1" {
			t.Errorf("token %q of account %q (%v)", tok, id, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Error("a request with a good token waits for the refresh's lock")
	}
}

// Only a token with time left is taken as it is: one about to run out, one
// asked for afresh and one the backend turned down go through the refresh,
// a kept access token and one renewed elsewhere are left to renewSaved, and
// an account signed out has none.
func TestTokenInHandIsOnlyAGoodOne(t *testing.T) {
	good := fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())})
	due := fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Minute).Unix())})
	savedCodexAccount(t, good)
	set := func(change func(l *savedLogin)) {
		t.Helper()
		loginsMu.Lock()
		defer loginsMu.Unlock()
		ls := readLogins()
		for i := range ls {
			if ls[i].User == "old@example.com" {
				change(&ls[i])
			}
		}
		if err := writeLogins(ls); err != nil {
			t.Fatal(err)
		}
	}
	access := func() string {
		var a codexAuth
		json.Unmarshal(loginOf(t, readLogins(), "codex", "old@example.com").Auth, &a)
		return a.Tokens.AccessToken
	}
	has := func(want bool, what string) {
		t.Helper()
		tok, id, ok := savedTokenInHand("codex", "OLD@example.com")
		if ok != want || ok && (tok != good || id != "acct-old") {
			t.Errorf("%s: %v, account %q, want %v", what, ok, id, want)
		}
	}
	has(true, "a token with an hour left")
	set(func(l *savedLogin) { l.AccessOnly = true })
	has(false, "an access token kept alone")
	set(func(l *savedLogin) { l.AccessOnly, l.Pi = false, true })
	has(false, "the account Pi renews")
	set(func(l *savedLogin) { l.Pi = false })
	has(true, "its own again")
	auth := loginOf(t, readLogins(), "codex", "old@example.com").Auth
	set(func(l *savedLogin) { l.Auth = json.RawMessage(strings.Replace(string(l.Auth), good, due, 1)) })
	if access() != due {
		t.Fatal("the token wasn't changed")
	}
	has(false, "a token with a minute left")
	set(func(l *savedLogin) { l.Auth = auth })
	has(true, "renewed")

	h := holdRefresh(t, false, nil)
	for _, x := range []struct {
		what  string
		renew func() (string, string, error)
	}{
		{"asked for afresh", func() (string, string, error) {
			return renewSavedLogin(context.Background(), "codex", "old@example.com", true)
		}},
		{"turned down by the backend", func() (string, string, error) {
			return renewSavedLoginFrom(context.Background(), "codex", "old@example.com", access())
		}},
	} {
		before := len(h.asked())
		if _, _, err := x.renew(); err != nil || len(h.asked()) == before {
			t.Errorf("%s: not refreshed (%v)", x.what, err)
		}
	}

	if err := ForgetLogin("codex", "old@example.com"); err != nil {
		t.Fatal(err)
	}
	has(false, "signed out")
	// Codex's own now: its auth.json is what renews it
	if _, _, ok := savedTokenInHand("codex", "work@example.com"); ok {
		t.Error("the account Codex is on is served from the saved copy")
	}
}
