package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spentCodex has Codex signed in to work@example.com, with me@example.com
// first and spare@example.com in line; used is each account's share used,
// by its ChatGPT account id. switched has the switch look once.
func spentCodex(t *testing.T) (home string, used map[string]float64, switched func() string) {
	t.Helper()
	home = signIn(t) // me@example.com, acct-1
	rememberLogins(true)
	codexSignIn(t, home, "spare@example.com", "r-spare")
	rememberLogins(true)
	codexSignIn(t, home, "work@example.com", "r-work")
	rememberLogins(true)
	if err := SetLoginOn("codex", "spare@example.com", true); err != nil {
		t.Fatal(err)
	}
	used = map[string]float64{"acct-work@example.com": 100, "acct-1": 100, "acct-spare@example.com": 20}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window": map[string]any{"used_percent": used[r.Header.Get("chatgpt-account-id")], "limit_window_seconds": 18000}}})
	}))
	t.Cleanup(fake.Close)
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	switched = func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		to, err := SwitchWhenSpent(context.Background(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		return to
	}
	return home, used, switched
}

// Codex signed in by the user to an account that is out of its allowance
// stays signed in to it: magpie's switch moved it off at the next look, and
// the user's sign-in was gone a minute after they made it, again and again
// (hey_akie on X). Once a look finds it with room, it is moved off as any
// other when it runs out; with the switch turned on again, at once. The
// switch magpie makes itself still moves on.
func TestOwnSignInToASpentAccountStays(t *testing.T) {
	home, used, switched := spentCodex(t)
	signedIn := func() string {
		t.Helper()
		var live codexAuth
		readJSON(filepath.Join(home, ".codex", "auth.json"), &live)
		return live.Tokens.RefreshToken
	}

	// the first look: magpie can't tell who signed it in, and moves on
	if to := switched(); to != "spare@example.com" {
		t.Fatalf("switched to %q off a used-up account", to)
	}
	// the user signs Codex in to work again themselves (codex login)
	codexSignIn(t, home, "work@example.com", "r-work-again")
	rememberLogins(true)
	for range 3 {
		if to := switched(); to != "" {
			t.Fatalf("the user's own sign-in was moved off, to %s", to)
		}
	}
	if signedIn() != "r-work-again" {
		t.Fatalf("Codex is signed in with %s, not the user's sign-in", signedIn())
	}

	// Use in magpie is the user's too: on me, spent, it stays
	if err := SwitchLogin("codex", "me@example.com"); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "" {
		t.Fatalf("the account the user switched to was moved off, to %s", to)
	}
	// a reading that fails is nothing to go by: it stays
	base := CodexBase
	CodexBase = "http://127.0.0.1:1/backend-api/codex"
	if to := switched(); to != "" {
		t.Fatalf("switched to %s, not knowing", to)
	}
	CodexBase = base

	// found with room, it is any other account: run out, it is moved off
	used["acct-1"] = 10
	if to := switched(); to != "" {
		t.Fatalf("switched to %s off an account with room", to)
	}
	used["acct-1"] = 100
	if to := switched(); to != "spare@example.com" {
		t.Fatalf("switched to %q once the user's account ran out after having room", to)
	}

	// the user signs in to work, spent, then turns the switch on again:
	// that asks for the sign-in to be moved on
	if err := SwitchLogin("codex", "work@example.com"); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "" {
		t.Fatalf("the user's own sign-in was moved off, to %s", to)
	}
	if err := SetKeepLogin("codex", false); err != nil {
		t.Fatal(err)
	}
	// in line again: the one the user moved Codex off took work's place,
	// off as codex login added it
	if err := SetLoginOn("codex", "spare@example.com", true); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "spare@example.com" {
		t.Fatalf("switched to %q with the switch turned on again", to)
	}
}

// Keeping Codex on an account signs it in there, and letting go signs it
// in to the first (signInToFirst): magpie's doing, asked for by turning the
// switch on, so where it is then is moved off when spent, as any account
// magpie signed in to.
func TestSwitchOnAgainMovesOffTheFirst(t *testing.T) {
	_, used, switched := spentCodex(t)
	if to := switched(); to != "spare@example.com" {
		t.Fatalf("switched to %q off a used-up account", to)
	}
	// kept on me, then let go before a look: magpie signed Codex in to
	// me and then to the first, the user to none
	if err := SetKeepLoginAs("codex", "me@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := SetKeepLogin("codex", false); err != nil {
		t.Fatal(err)
	}
	// on the first, whichever that is, used up; another has room
	on := signedInTo("codex")
	if on == "" {
		t.Fatal("let go, Codex is signed in to none")
	}
	id := map[string]string{"me@example.com": "acct-1", "spare@example.com": "acct-spare@example.com", "work@example.com": "acct-work@example.com"}
	next := "spare@example.com"
	if on == next {
		next = "work@example.com"
	}
	for u, a := range id {
		used[a] = 100
		if u == next {
			used[a] = 20
		}
	}
	if err := SetLoginOn("codex", next, true); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != next {
		t.Fatalf("switched to %q off the used-up first, %s", to, on)
	}
}

// spentClaude has Claude Code signed in to a@example.com, with
// b@example.com saved beside it; used is each account's share of its five
// hours, noted as Claude Code's reply tells it, and cred its credentials
// file. switched has the switch look once.
func spentClaude(t *testing.T) (cred string, used map[string]float64, switched func() string) {
	t.Helper()
	home := claudeHome(t)
	cred = claudeSignIn(t, home, time.Now().Add(time.Hour))
	writeFile(t, filepath.Join(home, ".claude.json"), map[string]any{"oauthAccount": map[string]any{"emailAddress": "a@example.com", "accountUuid": "u-a"}})
	rememberLogins(true)
	loginsMu.Lock()
	ls := upsertLogin(readLogins(), savedLogin{Agent: "claude", User: "b@example.com", Plan: "max", On: true, Seen: time.Now().UTC(),
		Auth: mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{"accessToken": "sk-ant-oat01-b", "refreshToken": "sk-ant-ort01-b",
			"expiresAt": time.Now().Add(time.Hour).UnixMilli(), "subscriptionType": "max", "scopes": []string{"user:inference", "user:profile"}}}),
		Profile: mustJSONRaw(t, map[string]any{"emailAddress": "b@example.com", "accountUuid": "u-b"})})
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
	loginsMu.Unlock()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("usage endpoint read: %s", r.URL)
	}))
	t.Cleanup(fake.Close)
	claudeBase = fake.URL // isolate puts it back
	used = map[string]float64{"a@example.com": 99, "b@example.com": 10}
	switched = func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		claudeUsage.Lock()
		claudeUsage.m = nil
		claudeUsage.Unlock()
		for user, u := range used {
			NoteClaudeLimits(user, []ClaudeLimit{{Kind: "five_hour", Used: u / 100, ResetsAt: time.Now().Add(time.Hour).Unix()}})
		}
		to, err := SwitchWhenSpent(context.Background(), "claude")
		if err != nil {
			t.Fatal(err)
		}
		return to
	}
	return cred, used, switched
}

// Claude Code too: Claude Code's /login, or Use in magpie, onto a spent
// account is the user's, and it stays there.
func TestClaudeOwnSignInToASpentAccountStays(t *testing.T) {
	cred, _, switched := spentClaude(t)
	if to := switched(); to != "b@example.com" {
		t.Fatalf("switched to %q off a spent account", to)
	}
	if err := SwitchLogin("claude", "a@example.com"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if to := switched(); to != "" {
			t.Fatalf("the user's own sign-in was moved off, to %s", to)
		}
	}
	b, _ := os.ReadFile(cred)
	if strings.Contains(string(b), "sk-ant-ort01-b") {
		t.Fatalf("Claude Code is signed in to b: %s", b)
	}
}

// A Claude account the user signed Claude Code in to that is used up is
// moved on to one with room all the same: Claude Code answers nothing on it
// but "You've hit your limit". The owner signed in to one while every
// account was out, and the switch left Claude Code on it, used up for its
// week, a day after another account had room again. With none that has
// room, it stays.
func TestClaudeOwnSignInUsedUpMovesOn(t *testing.T) {
	_, used, switched := spentClaude(t)
	if to := switched(); to != "b@example.com" {
		t.Fatalf("switched to %q off a spent account", to)
	}
	// every account out: the user signs in to a, and there it stays
	used["a@example.com"], used["b@example.com"] = 100, 100
	if err := SwitchLogin("claude", "a@example.com"); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "" {
		t.Fatalf("switched to %s with no account that has room", to)
	}
	// b has room again: a, used up, is moved off
	used["b@example.com"] = 0
	if to := switched(); to != "b@example.com" {
		t.Fatalf("switched to %q off the user's used-up account while b had room", to)
	}

	// Claude Code said a hit its limit, whatever its last reading says
	used["a@example.com"] = 50
	if err := SwitchLogin("claude", "a@example.com"); err != nil {
		t.Fatal(err)
	}
	NoteClaudeOut("a@example.com", time.Now().Add(time.Hour), "You've hit your limit", true)
	if to := switched(); to != "b@example.com" {
		t.Fatalf("switched to %q off the user's account Claude Code said was out", to)
	}
}

// The record of the sign-in last seen that can't be read is unknown: no
// account counts as the user's own, and the switch goes on as before.
func TestSignInSeenUnreadable(t *testing.T) {
	signIn(t)
	p := signInSeenPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"codex": {"chose": `), 0o600); err != nil {
		t.Fatal(err)
	}
	if choseSignIn("codex", "me@example.com") {
		t.Fatal("an unreadable record read as the user's own sign-in")
	}
	signedInByMagpie("codex", "me@example.com")
	bad, _ := filepath.Glob(p + ".bad-*")
	if len(bad) != 1 {
		t.Fatalf("the unreadable record wasn't kept aside: %v", bad)
	}
}
