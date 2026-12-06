package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two accounts of one name that the plugin tells apart by a uid (WorkBuddy's
// nickname and uid) are both kept: the second took the first one's place
// (#413). The same uid again replaces its own sign-in.
func TestPluginSameNameOtherUID(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	signIn := func(team string) Saved {
		t.Helper()
		a, err := Authorize(ctx, "fakeco", 1, map[string]string{"where": "work", "team": team}, NewAccount)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Finish(ctx, a.Session, "good")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	saved := func() map[string]map[string]any {
		t.Helper()
		var m map[string]map[string]any
		b, _ := os.ReadFile(AuthPath())
		json.Unmarshal(b, &m)
		return m
	}
	first, second := signIn("pat/u1"), signIn("pat/u2")
	if first.Account == second.Account {
		t.Fatalf("the second took the first's place: %+v %+v", first, second)
	}
	if m := saved(); len(m) != 2 || m[first.Account]["uid"] != "u1" || m[second.Account]["uid"] != "u2" {
		t.Fatalf("saved %v", m)
	}
	if again := signIn("pat/u1"); again != first {
		t.Fatalf("u1 again as %+v, not %+v", again, first)
	}
	if m := saved(); len(m) != 2 {
		t.Fatalf("after u1 again %v", m)
	}
}

// A sign-in again to an account an earlier version of its plugin named
// another way replaces that account's record (#4473). officeace-auth
// 0.1.14 to 0.1.17 named an account by its masked phone and kept the
// Huawei domain id as its uid; the CodeArts plugin's OfficeAce card names
// a new sign-in by the domain id, uid the same. The record is joined by
// that uid, since the new one is named by it, and keeps the account id the
// user's name, proxy and gateway keys are kept by. Two accounts that only
// share a uid, as Kiro's two Google sign-ins share "google", stay apart.
func TestPluginReSignInJoinsAnOldIDShape(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	const domain = "01a1642ad2ae7f93bf6387ad2fc5f09e"
	// as officeace-auth 0.1.14's callback and credential.mjs left it
	old := map[string]any{
		"fakeco": map[string]any{
			"type":      "oauth",
			"refresh":   "eyJ.dead.refresh",
			"access":    `{"access":"HSTA","securityToken":"hQpj","refreshToken":"eyJ.dead.refresh","accountId":"` + domain + `","user_phone":"189****8051"}`,
			"expires":   1792841892266,
			"accountId": "189****8051",
			"uid":       domain,
		},
	}
	b, _ := json.Marshal(old)
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	signIn := func(team string) Saved {
		t.Helper()
		a, err := Authorize(ctx, "fakeco", 1, map[string]string{"where": "work", "team": team}, NewAccount)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Finish(ctx, a.Session, "good")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	saved := func() map[string]map[string]any {
		t.Helper()
		var m map[string]map[string]any
		b, _ := os.ReadFile(AuthPath())
		json.Unmarshal(b, &m)
		return m
	}
	if s := signIn("=" + domain); s.Account != "fakeco" {
		t.Fatalf("the sign-in again went to %q, beside the old record: %v", s.Account, saved())
	}
	m := saved()
	if len(m) != 1 {
		t.Fatalf("saved %v", m)
	}
	if r := m["fakeco"]; r["refresh"] != "r-="+domain || r["accountId"] != "189****8051" || r["uid"] != domain {
		t.Fatalf("the old record wasn't replaced as that account: %v", r)
	}

	// Kiro keeps how an account was signed in to as its uid: two Google
	// sign-ins share "google" and are two accounts.
	a, b2 := signIn("ann/google"), signIn("bob/google")
	if a.Account == b2.Account || len(saved()) != 3 {
		t.Fatalf("two accounts of one uid were joined: %+v %+v %v", a, b2, saved())
	}
}

// A WorkBuddy account its vendor names by a nickname now, where it was
// named by its phone, was added again by its sign-in again under the new
// name ("31"), and the row the user signed in to again still said to sign
// in again (Yanzhongixuy on X). The plugin says which two sign-ins are one
// account (auth.same, its uid here): the sign-in again from a row goes to
// that row and keeps its name, the account added twice before goes with
// it, a fresh sign-in to another account it knows goes to that one's row,
// and a sign-in again from a row that lands on an account it doesn't know
// leaves the row alone.
func TestPluginSameAccountRenamedByItsVendor(t *testing.T) {
	sandbox(t)
	t.Setenv("FAKE_SAME", "1")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	// as the user's plugin-auth.json had it: two rows by phone, signed
	// out, and the "31" a sign-in again added beside the first
	old := map[string]any{
		"fakeco":        map[string]any{"type": "oauth", "refresh": "r-dead1", "access": "a", "expires": 0, "accountId": "17100571056", "uid": "u1"},
		"fakeco#aaaaaa": map[string]any{"type": "oauth", "refresh": "r-dead2", "access": "a", "expires": 0, "accountId": "17177583016", "uid": "u2"},
		"fakeco#bbbbbb": map[string]any{"type": "oauth", "refresh": "r-31", "access": "a", "expires": 0, "accountId": "31@fake", "uid": "u1"},
	}
	b, _ := json.Marshal(old)
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	signIn := func(team, again string) Saved {
		t.Helper()
		a, err := AuthorizeAgain(ctx, "fakeco", 1, map[string]string{"where": "work", "team": team}, again)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Finish(ctx, a.Session, "good")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	saved := func() map[string]map[string]any {
		t.Helper()
		var m map[string]map[string]any
		b, _ := os.ReadFile(AuthPath())
		json.Unmarshal(b, &m)
		return m
	}

	if s := signIn("31/u1", "fakeco"); s.Account != "fakeco" {
		t.Fatalf("the sign-in again from fakeco went to %q: %v", s.Account, saved())
	}
	m := saved()
	if len(m) != 2 || m["fakeco#bbbbbb"] != nil {
		t.Fatalf("the account added twice wasn't joined: %v", m)
	}
	if r := m["fakeco"]; r["refresh"] != "r-31/u1" || r["accountId"] != "17100571056" || r["uid"] != "u1" {
		t.Fatalf("the row signed in to again: %v", r)
	}

	// a fresh sign-in, from no row, to the other account renamed
	if s := signIn("nick/u2", ""); s.Account != "fakeco#aaaaaa" {
		t.Fatalf("a sign-in to u2 went to %q: %v", s.Account, saved())
	}
	if r := saved()["fakeco#aaaaaa"]; r["refresh"] != "r-nick/u2" || r["accountId"] != "17177583016" {
		t.Fatalf("u2's row: %v", r)
	}

	// signed in to again from fakeco, but as another account: a new row
	s := signIn("other/u3", "fakeco")
	if s.Account == "fakeco" || s.Account == "fakeco#aaaaaa" {
		t.Fatalf("another account went over %q: %v", s.Account, saved())
	}
	m = saved()
	if len(m) != 3 || m["fakeco"]["refresh"] != "r-31/u1" || m[s.Account]["accountId"] != "other@fake" {
		t.Fatalf("after another account %v", m)
	}
}

// Without the plugin's word, one uid is not one account (Kiro's two
// Google sign-ins share "google"): a sign-in again from a row joins it
// only by the host's own rules, and a sign-in of another name stays apart
// even started from that row.
func TestPluginAgainWithoutSameKeepsApart(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	signIn := func(team, again string) Saved {
		t.Helper()
		a, err := AuthorizeAgain(ctx, "fakeco", 1, map[string]string{"where": "work", "team": team}, again)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Finish(ctx, a.Session, "good")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	ann := signIn("ann/google", "")
	if s := signIn("bob/google", ann.Account); s.Account == ann.Account {
		t.Fatalf("bob went over ann: %+v", s)
	}
	if s := signIn("ann/google", ann.Account); s.Account != ann.Account {
		t.Fatalf("ann again went to %q, not %q", s.Account, ann.Account)
	}
	var m map[string]map[string]any
	b, _ := os.ReadFile(AuthPath())
	json.Unmarshal(b, &m)
	if len(m) != 2 {
		t.Fatalf("saved %v", m)
	}
}
