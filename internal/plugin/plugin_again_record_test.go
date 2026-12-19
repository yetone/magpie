package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A sign-in again from an account's row hands the plugin a copy of that
// account's saved sign-in (authorize's ctx.account), so a method can change
// one field and keep the rest: Loomy's web session went stale while its
// gateway session still worked, and the only way to give it a new one was
// a whole sign-in by SMS (plugins#2764). Another account's record is never
// handed over, and a sign-in that isn't again gets none.
func TestPluginSignInAgainSeesItsAccount(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	old := map[string]any{
		"fakeco":        map[string]any{"type": "oauth", "refresh": "r-ann", "access": "a-ann", "expires": 0, "accountId": "ann@fake", "uid": "u1", "web": "stale-web"},
		"fakeco#aaaaaa": map[string]any{"type": "oauth", "refresh": "r-bob", "access": "a-bob", "expires": 0, "accountId": "bob@fake", "uid": "u2", "web": "bob-web"},
	}
	b, _ := json.Marshal(old)
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	saved := func() map[string]map[string]any {
		t.Helper()
		var m map[string]map[string]any
		b, _ := os.ReadFile(AuthPath())
		json.Unmarshal(b, &m)
		return m
	}
	keep := map[string]string{"where": "work", "team": "keep"}

	a, err := AuthorizeAgain(ctx, "fakeco", 1, keep, "fakeco#aaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Finish(ctx, a.Session, "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Account != "fakeco#aaaaaa" {
		t.Fatalf("the sign-in again went to %q: %v", s.Account, saved())
	}
	m := saved()
	if len(m) != 2 {
		t.Fatalf("saved %v", m)
	}
	if r := m["fakeco#aaaaaa"]; r["web"] != "fresh-web" || r["refresh"] != "r-bob" || r["access"] != "a-bob" || r["accountId"] != "bob@fake" || r["uid"] != "u2" {
		t.Fatalf("bob's sign-in wasn't kept with only its web session new: %v", r)
	}
	if r := m["fakeco"]; r["web"] != "stale-web" || r["refresh"] != "r-ann" {
		t.Fatalf("ann's account was touched: %v", r)
	}

	// a sign-in that isn't again is handed no account
	a, err = Authorize(ctx, "fakeco", 1, keep, NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Finish(ctx, a.Session, ""); err == nil || !strings.Contains(err.Error(), "no account to keep") {
		t.Fatalf("a new sign-in was handed an account: %v %v", err, saved())
	}
}
