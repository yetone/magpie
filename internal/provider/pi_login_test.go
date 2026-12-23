package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// piFakes is codexExpiredFakes (me@ saved, work@ Codex's own, the token
// endpoint a fake) with pi's auth.json in the sandbox HOME, holding
// another provider's login and a field magpie doesn't know.
func piFakes(t *testing.T) (home, path string, refreshes func() []string) {
	t.Helper()
	home, refreshes, _ = codexExpiredFakes(t, func(string) (int, string) { return 0, "" }, false)
	path = filepath.Join(home, ".pi", "agent", "auth.json")
	old := PiAuthPath
	PiAuthPath = func() string { return path }
	t.Cleanup(func() { PiAuthPath = old })
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"anthropic":{"type":"api_key","key":"sk-ant-x"},"zz":[1,{"a":2}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return home, path, refreshes
}

func readPi(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	m, err := readPiAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func piOf(t *testing.T, path string) piCred {
	t.Helper()
	c, ok := piLoginOf(readPi(t, path))
	if !ok {
		t.Fatalf("pi has no ChatGPT login: %s", mustRead(t, path))
	}
	return c
}

// piCompact is an entry as written, whitespace aside (pi indents its
// file as magpie does, two spaces).
func piCompact(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(raw)
	}
	return b.String()
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func piSavedOf(t *testing.T, user string) (savedLogin, codexAuth) {
	t.Helper()
	for _, l := range readLogins() {
		if l.Agent == "codex" && l.User == user {
			var a codexAuth
			if err := json.Unmarshal(l.Auth, &a); err != nil {
				t.Fatal(err)
			}
			return l, a
		}
	}
	t.Fatalf("no saved %s", user)
	return savedLogin{}, codexAuth{}
}

// pisOwn writes pi's ChatGPT login as pi renews it: me@'s, by its access
// token's claims, with the refresh token rt, running out in left.
func pisOwn(t *testing.T, path, rt string, left time.Duration) string {
	t.Helper()
	exp := time.Now().Add(left)
	access := fakeJWT(map[string]any{"exp": float64(exp.Unix()),
		"https://api.openai.com/auth":    map[string]any{"chatgpt_account_id": "acct-1"},
		"https://api.openai.com/profile": map[string]any{"email": "me@example.com"}})
	m := readPi(t, path)
	m[piProvider], _ = json.Marshal(map[string]any{"type": "oauth", "access": access, "refresh": rt, "expires": exp.UnixMilli(), "accountId": "acct-1"})
	if err := writePiAuth(path, m); err != nil {
		t.Fatal(err)
	}
	return access
}

// ErEbus on Discord: pi's own ChatGPT login is signed in to the saved
// account picked, in pi's own shape, every other entry of its auth.json
// as it was.
func TestPiLoginWritesOnlyItsEntry(t *testing.T) {
	home, path, refreshes := piFakes(t)
	codexWas := mustRead(t, filepath.Join(home, ".codex", "auth.json"))
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	m := readPi(t, path)
	if piCompact(m["anthropic"]) != `{"type":"api_key","key":"sk-ant-x"}` || piCompact(m["zz"]) != `[1,{"a":2}]` {
		t.Fatalf("pi's other entries changed: %s", mustRead(t, path))
	}
	_, a := piSavedOf(t, "me@example.com")
	c := piOf(t, path)
	exp, _ := jwtClaims(a.Tokens.AccessToken)["exp"].(float64)
	if c.Type != "oauth" || c.Access != a.Tokens.AccessToken || c.Refresh != "r" || c.AccountID != "acct-1" || c.Expires != int64(exp)*1000 {
		t.Fatalf("pi's login %+v", c)
	}
	if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("pi's auth.json: %v %v", fi.Mode(), err)
	}
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("pi's lock left behind: %v", err)
	}
	if !bytes.Equal(mustRead(t, filepath.Join(home, ".codex", "auth.json")), codexWas) {
		t.Fatal("Codex's sign-in was touched")
	}
	i := slices.IndexFunc(Logins("codex"), func(l Login) bool { return l.User == "me@example.com" })
	if i < 0 || !Logins("codex")[i].Pi {
		t.Fatal("the account isn't marked as pi's")
	}
	if u, here := PiLogin(); u != "me@example.com" || !here {
		t.Fatalf("PiLogin %q %v", u, here)
	}
	if len(refreshes()) != 0 {
		t.Fatalf("refreshed: %v", refreshes())
	}

	// the entry's own fields pi may add later stay too
	var e map[string]any
	_ = json.Unmarshal(m[piProvider], &e)
	e["future"] = "kept"
	m[piProvider], _ = json.Marshal(e)
	_ = writePiAuth(path, m)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(readPi(t, path)[piProvider], &e)
	if e["future"] != "kept" {
		t.Fatalf("the entry's unknown field went: %v", e)
	}
}

// Off by default: nothing of magpie's, a refresh of the account
// included, writes or makes pi's auth.json.
func TestPiLoginOffByDefault(t *testing.T) {
	_, path, refreshes := piFakes(t)
	was := mustRead(t, path)
	rememberLogins(true)
	if _, _, err := renewSavedLogin(context.Background(), "codex", "me@example.com", true); err != nil {
		t.Fatal(err)
	}
	rememberLogins(true)
	if !bytes.Equal(mustRead(t, path), was) {
		t.Fatalf("pi's auth.json written: %s", mustRead(t, path))
	}
	if got := refreshes(); !slices.Equal(got, []string{"r"}) {
		t.Fatalf("refreshes %v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rememberLogins(true)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("pi's auth.json made")
	}
	if u, _ := PiLogin(); u != "" {
		t.Fatalf("PiLogin %q", u)
	}
}

// Rotation: what pi renewed is read back into magpie's copy, and a
// request through magpie uses it, with no refresh of its own.
func TestPiLoginReadsBackPisRenewal(t *testing.T) {
	_, path, refreshes := piFakes(t)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	access := pisOwn(t, path, "r-pi", time.Hour)
	rememberLogins(true)
	l, a := piSavedOf(t, "me@example.com")
	if a.Tokens.RefreshToken != "r-pi" || a.Tokens.AccessToken != access || !l.Pi {
		t.Fatalf("magpie's copy %+v, pi %v", a.Tokens, l.Pi)
	}
	if a.Tokens.IDToken == "" || a.Tokens.AccountID != "acct-1" {
		t.Fatalf("the copy's own fields went: %+v", a.Tokens)
	}
	tok, ws, err := savedLoginToken(context.Background(), "codex", "me@example.com")
	if err != nil || tok != access || ws != "acct-1" {
		t.Fatalf("token %q %q %v", tok, ws, err)
	}
	if len(refreshes()) != 0 {
		t.Fatalf("refreshed: %v", refreshes())
	}
}

// Renewed in pi's file, with pi's refresh token: magpie's copy's, which
// pi has spent, is never sent.
func TestPiLoginRenewsInPisFile(t *testing.T) {
	_, path, refreshes := piFakes(t)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	pisOwn(t, path, "r-pi", time.Minute) // renewed by pi, near its end again
	tok, _, err := savedLoginToken(context.Background(), "codex", "me@example.com")
	if err != nil || tok != "fresh-r-pi" {
		t.Fatalf("token %q %v", tok, err)
	}
	if got := refreshes(); !slices.Equal(got, []string{"r-pi"}) {
		t.Fatalf("refreshes %v, want pi's own", got)
	}
	if c := piOf(t, path); c.Access != "fresh-r-pi" || c.Refresh != "r-pi-2" || c.AccountID != "acct-1" {
		t.Fatalf("pi's login %+v", c)
	}
	if _, a := piSavedOf(t, "me@example.com"); a.Tokens.RefreshToken != "r-pi-2" || a.Tokens.AccessToken != "fresh-r-pi" {
		t.Fatalf("magpie's copy %+v", a.Tokens)
	}
	if piCompact(readPi(t, path)["anthropic"]) != `{"type":"api_key","key":"sk-ant-x"}` {
		t.Fatal("pi's other entries changed")
	}
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("pi's lock left behind: %v", err)
	}
}

// Both near the end at once: magpie waits for pi's lock, then finds the
// tokens pi renewed under it and spends nothing.
func TestPiLoginWaitsForPisRenewal(t *testing.T) {
	_, path, refreshes := piFakes(t)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	pisOwn(t, path, "r-pi", time.Minute)
	lock := path + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	var access string
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(300 * time.Millisecond)
		// pi's refresh, under its lock
		exp := time.Now().Add(time.Hour)
		access = fakeJWT(map[string]any{"exp": float64(exp.Unix()), "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-1"},
			"https://api.openai.com/profile": map[string]any{"email": "me@example.com"}})
		m, _ := readPiAuth(path)
		m[piProvider], _ = json.Marshal(map[string]any{"type": "oauth", "access": access, "refresh": "r-pi-pi", "expires": exp.UnixMilli(), "accountId": "acct-1"})
		b, _ := json.Marshal(m)
		_ = os.WriteFile(path, b, 0o600)
		_ = os.Remove(lock)
	}()
	tok, _, err := savedLoginToken(context.Background(), "codex", "me@example.com")
	<-done
	if err != nil || tok != access {
		t.Fatalf("token %q %v, want pi's renewed %q", tok, err, access)
	}
	if len(refreshes()) != 0 {
		t.Fatalf("refreshed under pi: %v", refreshes())
	}
	if _, a := piSavedOf(t, "me@example.com"); a.Tokens.RefreshToken != "r-pi-pi" {
		t.Fatalf("magpie's copy %+v", a.Tokens)
	}
}

// A lock pi keeps holding stops the renewal; one left behind (its time
// not kept fresh) is taken, as pi takes it.
func TestPiLoginLock(t *testing.T) {
	_, path, refreshes := piFakes(t)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	pisOwn(t, path, "r-pi", time.Minute)
	oldWait := piLockWait
	piLockWait = 300 * time.Millisecond
	t.Cleanup(func() { piLockWait = oldWait })
	lock := path + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := savedLoginToken(context.Background(), "codex", "me@example.com"); err == nil || !strings.Contains(err.Error(), "Pi is holding") {
		t.Fatalf("err %v", err)
	}
	if err := SetPiLogin("me@example.com", false); err == nil {
		t.Fatal("pi's file written under pi's lock")
	}
	if len(refreshes()) != 0 {
		t.Fatalf("refreshed under pi's lock: %v", refreshes())
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if tok, _, err := savedLoginToken(context.Background(), "codex", "me@example.com"); err != nil || tok != "fresh-r-pi" {
		t.Fatalf("token %q %v", tok, err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("lock %v", err)
	}
}

// magpie's lock is kept fresh while it is held, so pi doesn't take it
// as left behind, and goes when it is let go.
func TestPiLockKeptFresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	oldFresh := piLockFresh
	piLockFresh = 20 * time.Millisecond
	t.Cleanup(func() { piLockFresh = oldFresh })
	unlock, err := lockPi(path)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(path+".lock", old, old)
	var fi os.FileInfo
	for range 200 {
		if fi, err = os.Stat(path + ".lock"); err == nil && time.Since(fi.ModTime()) < time.Minute {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil || time.Since(fi.ModTime()) > time.Minute {
		t.Fatalf("lock not kept fresh: %v", err)
	}
	unlock()
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("lock %v", err)
	}
}

// One refresh token, one holder: an account pi uses isn't Codex's to
// switch to, nor kept access token only, and the one Codex renews isn't
// pi's to have.
func TestPiLoginRefusals(t *testing.T) {
	home, path, _ := piFakes(t)
	was := mustRead(t, path)
	if err := SetPiLogin("work@example.com", true); err == nil || !strings.Contains(err.Error(), "Codex is signed in") {
		t.Fatalf("err %v", err)
	}
	if !bytes.Equal(mustRead(t, path), was) {
		t.Fatal("pi's auth.json written")
	}

	// pi's own sign-in to an account magpie doesn't list, removed from it
	// by the user, is never lost
	_ = editCodexAside(func(m map[string]string) {
		m[filepath.Clean(path)] = codexGoneHash("other@example.com\x00acct-x")
	})
	m := readPi(t, path)
	m[piProvider], _ = json.Marshal(map[string]any{"type": "oauth", "refresh": "theirs", "accountId": "acct-x",
		"access": fakeJWT(map[string]any{"https://api.openai.com/profile": map[string]any{"email": "other@example.com"}})})
	_ = writePiAuth(path, m)
	was = mustRead(t, path)
	if err := SetPiLogin("me@example.com", true); err == nil || !strings.Contains(err.Error(), "other@example.com") {
		t.Fatalf("err %v", err)
	}
	if !bytes.Equal(mustRead(t, path), was) {
		t.Fatal("pi's own sign-in written over")
	}

	// a file that doesn't read is unknown: left as it is
	_ = os.WriteFile(path, []byte(`{"anthropic":`), 0o600)
	if err := SetPiLogin("me@example.com", true); err == nil {
		t.Fatal("written over a file that doesn't read")
	}
	if string(mustRead(t, path)) != `{"anthropic":` {
		t.Fatal("pi's auth.json written")
	}

	_ = os.WriteFile(path, []byte(`{}`), 0o600)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	codexWas := mustRead(t, filepath.Join(home, ".codex", "auth.json"))
	if err := SwitchLogin("codex", "me@example.com"); err == nil || !strings.Contains(err.Error(), "Pi is signed in") {
		t.Fatalf("switch: %v", err)
	}
	if !bytes.Equal(mustRead(t, filepath.Join(home, ".codex", "auth.json")), codexWas) {
		t.Fatal("Codex switched to pi's account")
	}
	if err := SetLoginAccessOnly("codex", "me@example.com", true); err == nil {
		t.Fatal("pi's account kept access token only")
	}
	if i := slices.IndexFunc(Logins("codex"), func(l Login) bool { return l.User == "me@example.com" }); i < 0 || switchable(Logins("codex")[i]) {
		t.Fatal("pi's account is switchable")
	}
}

// Unticked: pi is signed out of it, its other entries kept, and magpie's
// copy, with pi's last tokens, is the one holder. pi signed in to
// another account by itself takes the mark off.
func TestPiLoginOff(t *testing.T) {
	_, path, _ := piFakes(t)
	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	access := pisOwn(t, path, "r-pi", time.Hour)
	if err := SetPiLogin("me@example.com", false); err != nil {
		t.Fatal(err)
	}
	m := readPi(t, path)
	if _, ok := m[piProvider]; ok || piCompact(m["anthropic"]) != `{"type":"api_key","key":"sk-ant-x"}` {
		t.Fatalf("pi's auth.json: %s", mustRead(t, path))
	}
	l, a := piSavedOf(t, "me@example.com")
	if l.Pi || a.Tokens.RefreshToken != "r-pi" || a.Tokens.AccessToken != access {
		t.Fatalf("magpie's copy %v %+v", l.Pi, a.Tokens)
	}

	if err := SetPiLogin("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	m = readPi(t, path)
	m[piProvider], _ = json.Marshal(map[string]any{"type": "oauth", "refresh": "theirs", "accountId": "acct-x", "access": fakeJWT(map[string]any{"a": 1})})
	_ = writePiAuth(path, m)
	rememberLogins(true)
	if l, _ := piSavedOf(t, "me@example.com"); l.Pi {
		t.Fatal("still marked pi's after pi signed in to another")
	}
	// off then leaves pi's own sign-in alone
	was := mustRead(t, path)
	if err := SetPiLogin("me@example.com", false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mustRead(t, path), was) {
		t.Fatal("pi's own sign-in removed")
	}
}
