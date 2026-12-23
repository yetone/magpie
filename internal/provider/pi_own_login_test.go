package provider

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// piSignsIn is /login in pi: its auth.json holds email's ChatGPT login in
// workspace ws with the refresh token rt.
func piSignsIn(t *testing.T, path, email, ws, rt string) {
	t.Helper()
	exp := time.Now().Add(48 * time.Hour)
	m := readPi(t, path)
	m[piProvider], _ = json.Marshal(map[string]any{"type": "oauth", "refresh": rt, "expires": exp.UnixMilli(), "accountId": ws,
		"access": fakeJWT(map[string]any{"exp": float64(exp.Unix()),
			"https://api.openai.com/auth":    map[string]any{"chatgpt_account_id": ws, "chatgpt_plan_type": "plus", "chatgpt_user_id": "u-" + email},
			"https://api.openai.com/profile": map[string]any{"email": email}})})
	if err := writePiAuth(path, m); err != nil {
		t.Fatal(err)
	}
}

// piSignsOut is /logout in pi.
func piSignsOut(t *testing.T, path string) {
	t.Helper()
	m := readPi(t, path)
	delete(m, piProvider)
	if err := writePiAuth(path, m); err != nil {
		t.Fatal(err)
	}
}

func savedCodexRow(user string) (Login, bool) {
	ls := Logins("codex")
	i := slices.IndexFunc(ls, func(l Login) bool { return l.User == user })
	if i < 0 {
		return Login{}, false
	}
	return ls[i], true
}

// ErEbus on Discord: the ChatGPT account the user signed Pi in to
// themselves joins magpie's list, as Pi's, with nothing asked of OpenAI
// and Pi's file as it was.
func TestPiOwnLoginListed(t *testing.T) {
	_, path, refreshes := piFakes(t)
	piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
	was := mustRead(t, path)
	rememberLogins(true)
	l, ok := savedCodexRow("own@example.com")
	if !ok || !l.Pi || l.Plan != "plus" {
		t.Fatalf("Pi's own account: listed %v, %+v", ok, l)
	}
	if l.On {
		t.Fatal("on for magpie's requests beside Codex's own account, which nobody asked for")
	}
	if _, a := piSavedOf(t, "own@example.com"); a.Tokens.RefreshToken != "r-own" || a.Tokens.AccountID != "acct-own" {
		t.Fatalf("saved %+v", a.Tokens)
	}
	if !bytes.Equal(mustRead(t, path), was) {
		t.Fatal("Pi's auth.json was written")
	}
	if len(refreshes()) != 0 {
		t.Fatalf("renewed %v to list it", refreshes())
	}

	// signed in to another account in Pi: the first stays, the second joins
	piSignsIn(t, path, "two@example.com", "acct-two", "r-two")
	rememberLogins(true)
	first, ok1 := savedCodexRow("own@example.com")
	second, ok2 := savedCodexRow("two@example.com")
	if !ok1 || first.Pi || !ok2 || !second.Pi {
		t.Fatalf("after another /login: own@ %v %+v, two@ %v %+v", ok1, first, ok2, second)
	}
}

// With no ChatGPT account of Codex's or magpie's, Pi's own is on, and
// serves the Codex provider; with one on, it isn't turned on.
func TestPiOwnLoginOnWhenAlone(t *testing.T) {
	home, path, _ := piFakes(t)
	if err := os.Remove(filepath.Join(home, ".codex", "auth.json")); err != nil {
		t.Fatal(err)
	}
	if err := writeLogins(nil); err != nil {
		t.Fatal(err)
	}
	piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
	rememberLogins(true)
	if l, ok := savedCodexRow("own@example.com"); !ok || !l.On {
		t.Fatalf("the only ChatGPT account: listed %v, %+v", ok, l)
	}
	if p, ok := codexAccount(home); !ok || p.Account == nil || p.Account.User != "own@example.com" {
		t.Fatalf("Codex provider: %v %+v", ok, p.Account)
	}

	// Codex's auth.json half-written: whether it is signed in is unknown
	if err := writeLogins(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(`{"tokens":`), 0o600); err != nil {
		t.Fatal(err)
	}
	rememberLogins(true)
	if l, ok := savedCodexRow("own@example.com"); !ok || l.On {
		t.Fatalf("beside an auth.json that doesn't read: listed %v, %+v", ok, l)
	}
}

// Removed from magpie, it isn't listed again from Pi while Pi is signed in
// to it, its tokens renewed since or not; signed out and in again, it is.
func TestPiOwnLoginRemovedStays(t *testing.T) {
	_, path, _ := piFakes(t)
	piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
	rememberLogins(true)
	if _, ok := savedCodexRow("own@example.com"); !ok {
		t.Fatal("not listed")
	}
	if err := ForgetLogin("codex", "own@example.com"); err != nil {
		t.Fatal(err)
	}
	for _, rt := range []string{"r-own", "r-own-2"} {
		piSignsIn(t, path, "own@example.com", "acct-own", rt)
		rememberLogins(true)
		if _, ok := savedCodexRow("own@example.com"); ok {
			t.Fatalf("removed, and back from Pi with %s", rt)
		}
	}
	if piOf(t, path).Refresh != "r-own-2" {
		t.Fatal("Pi was signed out")
	}

	// the record doesn't read: whether it was removed is unknown
	rec := mustRead(t, codexAsidePath())
	_ = os.WriteFile(codexAsidePath(), []byte(`{"x`), 0o600)
	rememberLogins(true)
	if _, ok := savedCodexRow("own@example.com"); ok {
		t.Fatal("back with a record that doesn't read")
	}
	_ = os.WriteFile(codexAsidePath(), rec, 0o600)

	piSignsOut(t, path)
	rememberLogins(true)
	piSignsIn(t, path, "own@example.com", "acct-own", "r-own-3")
	rememberLogins(true)
	if l, ok := savedCodexRow("own@example.com"); !ok || !l.Pi {
		t.Fatalf("signed in again in Pi: listed %v, %+v", ok, l)
	}
}

// What isn't known, or was turned off, adds nothing.
func TestPiOwnLoginNotListed(t *testing.T) {
	count := func() int { return len(readLogins()) }
	t.Run("a file Pi is writing", func(t *testing.T) {
		_, path, _ := piFakes(t)
		piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
		rememberLogins(true)
		for _, half := range []string{"", "\n", `{"openai-codex":{"type":"oau`} {
			_ = os.WriteFile(path, []byte(half), 0o600)
			rememberLogins(true)
			if l, ok := savedCodexRow("own@example.com"); !ok || !l.Pi {
				t.Fatalf("Pi's file %q: listed %v, %+v", half, ok, l)
			}
		}
	})
	t.Run("a token that names nobody", func(t *testing.T) {
		_, path, _ := piFakes(t)
		n := count()
		m := readPi(t, path)
		m[piProvider], _ = json.Marshal(map[string]any{"type": "oauth", "access": "opaque", "refresh": "r-x", "accountId": "acct-x"})
		if err := writePiAuth(path, m); err != nil {
			t.Fatal(err)
		}
		rememberLogins(true)
		if count() != n {
			t.Fatalf("%d accounts, had %d", count(), n)
		}
	})
	t.Run("account discovery off", func(t *testing.T) {
		_, path, _ := piFakes(t)
		n := count()
		off := func(v bool) {
			t.Helper()
			if err := settings.Edit(func(s *settings.Settings) error { s.NoAccountDiscovery = v; return nil }); err != nil {
				t.Fatal(err)
			}
		}
		off(true)
		piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
		rememberLogins(true)
		syncPiReadBack()
		off(false) // what was saved is read again, nothing looked for
		if count() != n {
			t.Fatalf("%d accounts, had %d", count(), n)
		}
	})
}

// One refresh token, one holder. An account magpie signed in to itself
// has a refresh token of its own, apart from Pi's: magpie goes on renewing
// that one. The same token in both is Pi's to renew.
func TestPiOwnLoginOneHolder(t *testing.T) {
	_, path, _ := piFakes(t)
	piSignsIn(t, path, "me@example.com", "acct-1", "r-pi")
	rememberLogins(true)
	if l, a := piSavedOf(t, "me@example.com"); l.Pi || a.Tokens.RefreshToken != "r" {
		t.Fatalf("magpie's own sign-in taken for Pi's: Pi %v, %q", l.Pi, a.Tokens.RefreshToken)
	}
	piSignsIn(t, path, "me@example.com", "acct-1", "r")
	rememberLogins(true)
	if l, _ := piSavedOf(t, "me@example.com"); !l.Pi {
		t.Fatal("one refresh token, in Pi's file and magpie's, both to renew it")
	}
}

// Codex, or magpie, signed in to Pi's account later: one account, its row
// not doubled for having come with no ID token.
func TestPiOwnLoginThenCodexs(t *testing.T) {
	home, path, _ := piFakes(t)
	piSignsIn(t, path, "own@example.com", "acct-own@example.com", "r-own")
	rememberLogins(true)
	codexSignIn(t, home, "own@example.com", "r-codex")
	rememberLogins(true)
	n := 0
	for _, l := range readLogins() {
		if l.Agent == "codex" && strings.Contains(l.User, "own@example.com") {
			n++
		}
	}
	l, a := piSavedOf(t, "own@example.com")
	if n != 1 || l.Pi || a.Tokens.RefreshToken != "r-codex" {
		t.Fatalf("%d rows, Pi %v, refresh token %q", n, l.Pi, a.Tokens.RefreshToken)
	}
}

// One email, two workspaces: Codex signed in to the other one is a second
// account, and Pi's, told by its access token, isn't written over.
func TestPiOwnLoginOtherWorkspace(t *testing.T) {
	home, path, _ := piFakes(t)
	piSignsIn(t, path, "own@example.com", "acct-team", "r-own")
	rememberLogins(true)
	codexSignIn(t, home, "own@example.com", "r-codex")
	rememberLogins(true)
	tokens := map[string]bool{}
	for _, l := range readLogins() {
		var a codexAuth
		if l.Agent == "codex" && json.Unmarshal(l.Auth, &a) == nil {
			tokens[a.Tokens.RefreshToken] = l.Pi
		}
	}
	pi, ok := tokens["r-own"]
	if codexs, both := tokens["r-codex"]; !ok || !pi || !both || codexs {
		t.Fatalf("refresh tokens saved (and whether Pi's): %v", tokens)
	}
}

// Another account ticked for Pi: its own login is saved first, magpie's to
// renew from then on, not lost.
func TestPiOwnLoginSavedBeforeAnother(t *testing.T) {
	_, path, _ := piFakes(t)
	piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	if c := piOf(t, path); c.Refresh != "r" {
		t.Fatalf("Pi's login %+v", c)
	}
	l, a := piSavedOf(t, "own@example.com")
	if l.Pi || a.Tokens.RefreshToken != "r-own" {
		t.Fatalf("Pi's own login: Pi %v, %q", l.Pi, a.Tokens.RefreshToken)
	}
	if l, _ := piSavedOf(t, "me@example.com"); !l.Pi {
		t.Fatal("me@ isn't marked as Pi's")
	}
}

// Codex switched to the account once Pi has let go of it: Codex's
// auth.json needs an ID token, which Pi keeps none of, so it is renewed
// first; with none given, Codex stays as it was.
func TestPiOwnLoginSwitchedToCodex(t *testing.T) {
	home, path, _ := piFakes(t)
	piSignsIn(t, path, "own@example.com", "acct-own", "r-own")
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(home, ".codex", "auth.json")
	was := mustRead(t, auth)
	if err := SwitchLogin("codex", "own@example.com"); err == nil || !strings.Contains(err.Error(), "ID token") {
		t.Fatalf("switched with no ID token: %v", err)
	}
	if !bytes.Equal(mustRead(t, auth), was) {
		t.Fatal("Codex's auth.json was written")
	}

	idTok := fakeJWT(map[string]any{"email": "own@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus", "chatgpt_account_id": "acct-own"}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id_token": idTok, "refresh_token": "r-own-3",
			"access_token": fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())})})
	}))
	defer srv.Close()
	defer CodexTokenURLForTest(srv.URL)()
	if err := SwitchLogin("codex", "own@example.com"); err != nil {
		t.Fatal(err)
	}
	var a codexAuth
	if err := json.Unmarshal(mustRead(t, auth), &a); err != nil || a.Tokens.IDToken != idTok || a.Tokens.RefreshToken != "r-own-3" {
		t.Fatalf("Codex's auth.json: %v %+v", err, a.Tokens)
	}
}
