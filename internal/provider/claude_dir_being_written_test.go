package provider

// k0255947 on X: a Claude account signed in through magpie had to be
// signed in again every two or three days. Claude Code refreshes a saved
// account's sign-in in that account's config directory, and each refresh
// spends the refresh token before it. On Windows its rename of the new
// .credentials.json over the old gets EPERM or EBUSY while magpie has the
// file open, and it truncates and writes the file in place instead (its
// fallback for EXDEV, EPERM, EEXIST and EBUSY), so a read between the two
// finds it empty or cut short. magpie took that for "no sign-in there" and
// made the directory again from logins.json, whose refresh token that
// refresh had just spent: the next refresh there was refused, and the
// account was signed out. A file being written is unknown, not none.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// claudeMaxDir is claudeThree's max account saved, Claude Code switched to
// the team one, and max's config directory made from the saved sign-in.
func claudeMaxDir(t *testing.T) (user, cred string) {
	t.Helper()
	claudeThree(t)
	if err := SwitchLogin("claude", "team@x.com · Acme"); err != nil {
		t.Fatal(err)
	}
	for _, l := range readLogins() {
		if strings.HasPrefix(l.User, "max@") {
			user = l.User
		}
	}
	if user == "" {
		t.Fatal("no saved max account")
	}
	if _, err := claudeSavedDir(user); err != nil {
		t.Fatal(err)
	}
	return user, filepath.Join(claudeAccountDir(user), ".credentials.json")
}

func savedClaudeToken(t *testing.T, user string) string {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	for _, l := range readLogins() {
		if l.User == user {
			c, _ := parseClaudeCredentials(l.Auth)
			return c.OAuth.RefreshToken
		}
	}
	t.Fatalf("no saved %s", user)
	return ""
}

func TestClaudeDirBeingWrittenKeepsTheRefresh(t *testing.T) {
	user, cred := claudeMaxDir(t)
	// Claude Code refreshed in the directory: the saved refresh token is
	// spent, the rotated one is what the file is being written with
	rotated := []byte(`{"claudeAiOauth":{"accessToken":"tok-max-rot","refreshToken":"r-max-rot","expiresAt":` +
		strconv.FormatInt(time.Now().Add(2*time.Hour).UnixMilli(), 10) + `,"subscriptionType":"max"}}` + "\n")
	for _, half := range [][]byte{nil, rotated[:len(rotated)/2]} {
		if err := os.WriteFile(cred, half, 0o600); err != nil {
			t.Fatal(err)
		}
		forgetAccountCaches()
		// the next request on the account, while the file is written
		dir, err := claudeSavedDir(user)
		if b, _ := os.ReadFile(cred); string(b) != string(half) {
			t.Fatalf("%d bytes being written: written over with the saved, spent sign-in: %s", len(half), b)
		}
		if !errors.Is(err, errClaudeDirUnread) {
			t.Fatalf("%d bytes being written: dir %q, err %v", len(half), dir, err)
		}
		if got := savedClaudeToken(t, user); got != "r-max@x.com" {
			t.Fatalf("logins.json changed to %s", got)
		}
		for _, l := range Logins("claude") {
			if l.User == user && l.Lapsed != "" {
				t.Fatalf("taken for a sign-out: %+v", l)
			}
		}
	}
	// the write done: the rotated sign-in is the account's
	if err := os.WriteFile(cred, rotated, 0o600); err != nil {
		t.Fatal(err)
	}
	forgetAccountCaches()
	if _, err := claudeSavedDir(user); err != nil {
		t.Fatal(err)
	}
	if got := savedClaudeToken(t, user); got != "r-max-rot" {
		t.Fatalf("logins.json has %s, not the rotated r-max-rot", got)
	}
	if c, ok := readClaudeDir(filepath.Dir(cred)); !ok || c.OAuth.RefreshToken != "r-max-rot" {
		t.Fatalf("the directory runs on %s", c.OAuth.RefreshToken)
	}
}

// A file that can't be read at all (Windows: a sharing violation) is
// unknown too, and one left broken for longer than a write takes is made
// again from the saved sign-in, as before.
func TestClaudeDirUnreadableThenBroken(t *testing.T) {
	user, cred := claudeMaxDir(t)
	if err := os.Remove(cred); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cred, 0o700); err != nil { // read fails, not "not there"
		t.Fatal(err)
	}
	if _, err := claudeSavedDir(user); !errors.Is(err, errClaudeDirUnread) {
		t.Fatalf("an unreadable file: %v", err)
	}
	if fi, err := os.Stat(cred); err != nil || !fi.IsDir() {
		t.Fatalf("the unreadable file was replaced: %v", err)
	}
	if err := os.Remove(cred); err != nil {
		t.Fatal(err)
	}

	old := claudeUnsureGrace
	claudeUnsureGrace = 0
	t.Cleanup(func() { claudeUnsureGrace = old })
	if err := os.WriteFile(cred, []byte(`{"claudeAiOauth":{"acc`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := claudeSavedDir(user); err != nil {
		t.Fatalf("left broken: %v", err)
	}
	if c, ok := readClaudeDir(filepath.Dir(cred)); !ok || c.OAuth.RefreshToken != "r-max@x.com" {
		t.Fatalf("left broken: not made again from the saved sign-in: %s", c.OAuth.RefreshToken)
	}
}

// An import of the account while its directory's file is being written
// keeps what magpie has: the directory's sign-in may be newer than the
// file's, and replacing the saved one would spend neither.
func TestClaudeImportWaitsForADirBeingWritten(t *testing.T) {
	now := time.Now()
	home := claudeHome(t)
	claudeSignIn(t, home, now.Add(time.Hour))
	writeFile(t, filepath.Join(home, ".claude.json"), map[string]any{"oauthAccount": map[string]any{
		"emailAddress": "max@x.com", "accountUuid": "acct-max", "organizationUuid": "org-max"}})
	forgetClaudeCredential()
	rememberLogins(true)
	c := claudeCredentials{raw: map[string]any{}, OAuth: claudeAuth{AccessToken: "sk-ant-oat01-acc-team", RefreshToken: "sk-ant-ort01-ref-team",
		ExpiresAt: now.Add(time.Hour).UnixMilli(), Scopes: claudeImportScopes}}
	l, err := claudeLogin(c, map[string]any{"emailAddress": "team@x.com", "accountUuid": "acct-team", "organizationUuid": "org-acme"})
	if err != nil {
		t.Fatal(err)
	}
	loginsMu.Lock()
	err = writeLogins(upsertLogin(readLogins(), l))
	loginsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	dir := claudeAccountDir(l.User)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"sk-ant-oat01-ro`), 0o600); err != nil {
		t.Fatal(err)
	}
	newer := strings.ReplaceAll(cswapWith(t, map[string]int64{"team@x.com": now.Add(2 * time.Hour).UnixMilli()}), "ref-team", "ref-team-file")
	rs, err := ImportLogins(context.Background(), "claude", []string{newer})
	if err != nil {
		t.Fatal(err)
	}
	if got := importStatuses(rs); !strings.Contains(got, "team@x.com:exists") {
		t.Fatalf("got %s", got)
	}
	if got := savedClaudeToken(t, l.User); got != "sk-ant-ort01-ref-team" {
		t.Fatalf("team's saved sign-in replaced while its directory was written: %s", got)
	}
}
