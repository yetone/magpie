package provider

// A Claude sign-in read from the keychain is kept while the files it comes
// from are unchanged: each read spawns `security`, which every 10s was
// more CPU than an idle magpie's own. A write to a keychain or to
// .credentials.json, and the backstop's age, have it read again.

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func TestClaudeReadKeptWhileItsFilesAreUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for security")
	}
	home := signIn(t)
	dir := t.TempDir()
	log := filepath.Join(dir, "asked.log")
	// 44: no such item, so each read asks under the account, then by service
	testenv.Program(t, filepath.Join(dir, "security"), "#!/bin/sh\necho \"$*\" >> "+log+"\nexit 44\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	asks := func() int {
		b, _ := os.ReadFile(log)
		n := 0
		for _, c := range b {
			if c == '\n' {
				n++
			}
		}
		return n
	}
	old := claudeKeychain
	claudeKeychain = true
	defer func() { claudeKeychain = old }()

	kc := filepath.Join(home, "Library", "Keychains", "login.keychain-db")
	if err := os.MkdirAll(filepath.Dir(kc), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kc, []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(kc, past, past); err != nil {
		t.Fatal(err)
	}
	pastTTL := func() {
		claudeCacheMu.Lock()
		claudeCacheAt = time.Now().Add(-claudeCacheTTL - time.Second)
		claudeCacheMu.Unlock()
	}

	forgetClaudeCredential()
	claudeCredential()
	n := asks()
	if n == 0 {
		t.Fatal("the first read never reached the keychain")
	}
	pastTTL()
	claudeCredential()
	if got := asks(); got != n {
		t.Fatalf("read again with its files unchanged: %d asks, then %d", n, got)
	}

	// a keychain written (Claude Code refreshing its token) is read again
	later := past.Add(time.Minute)
	if err := os.Chtimes(kc, later, later); err != nil {
		t.Fatal(err)
	}
	pastTTL()
	claudeCredential()
	if got := asks(); got <= n {
		t.Fatal("a written keychain was not read again")
	}
	n = asks()

	// so is .credentials.json, written now: and while it is that new the
	// stamp isn't trusted, so the next look reads it again too
	cred := claudeCredentialsPath()
	if err := os.MkdirAll(filepath.Dir(cred), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cred, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	pastTTL()
	claudeCredential()
	if got := asks(); got <= n {
		t.Fatal("a written .credentials.json was not read again")
	}
	n = asks()
	if err := os.Chtimes(cred, later, later); err != nil {
		t.Fatal(err)
	}
	pastTTL()
	claudeCredential()
	n = asks()
	pastTTL()
	claudeCredential()
	if got := asks(); got != n {
		t.Fatalf("read again with its files unchanged: %d asks, then %d", n, got)
	}

	// and past the backstop, unchanged or not
	claudeCacheMu.Lock()
	claudeCacheReadAt = time.Now().Add(-claudeKeptFor - time.Second)
	claudeCacheMu.Unlock()
	pastTTL()
	claudeCredential()
	if got := asks(); got <= n {
		t.Fatal("not read again past claudeKeptFor")
	}
	n = asks()

	// the keychain gone from the HOME is a change, read once; from then on
	// it is kept as any other read (TestClaudeReadKeptInAHomeWithNoKeychain)
	if err := os.Remove(kc); err != nil {
		t.Fatal(err)
	}
	pastTTL()
	claudeCredential()
	if got := asks(); got <= n {
		t.Fatal("a keychain gone from the HOME was not read again")
	}
	n = asks()
	pastTTL()
	claudeCredential()
	if got := asks(); got != n {
		t.Fatalf("read again with no keychain in the HOME and nothing changed: %d asks, then %d", n, got)
	}
}

// magpie run under a HOME of its own, with no keychain in it: `security`
// was asked for Claude Code's item on every look past claudeCacheTTL, one
// every 10s for as long as magpie ran (#9859, LoneFireBlossom on Discord: 406
// reads of "Claude Code-credentials" in 66 minutes). It is read once, then
// again on a change to .credentials.json or past claudeKeptFor.
func TestClaudeReadKeptInAHomeWithNoKeychain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for security")
	}
	home := signIn(t)
	if _, err := os.Stat(filepath.Join(home, "Library", "Keychains")); !os.IsNotExist(err) {
		t.Fatalf("the HOME has a keychain folder: %v", err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "asked.log")
	// Claude Code's item, found under the account as it keeps it
	exp := time.Now().Add(time.Hour).UnixMilli()
	testenv.Program(t, filepath.Join(dir, "security"), "#!/bin/sh\necho \"$*\" >> "+log+
		"\necho '{\"claudeAiOauth\":{\"accessToken\":\"at\",\"refreshToken\":\"rt\",\"expiresAt\":"+strconv.FormatInt(exp, 10)+"}}'\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	asks := func() int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "\n")
	}
	old := claudeKeychain
	claudeKeychain = true
	defer func() { claudeKeychain = old }()
	pastTTL := func() {
		claudeCacheMu.Lock()
		claudeCacheAt = time.Now().Add(-claudeCacheTTL - time.Second)
		claudeCacheMu.Unlock()
	}

	forgetClaudeCredential()
	if _, _, ok := claudeCredential(); !ok {
		t.Fatal("the item was not read as a sign-in")
	}
	n := asks()
	if n == 0 {
		t.Fatal("the first read never reached the keychain")
	}
	// an hour of looks, one past each TTL
	for range 360 {
		pastTTL()
		if _, _, ok := claudeCredential(); !ok {
			t.Fatal("the kept sign-in was lost")
		}
	}
	if got := asks(); got != n {
		t.Fatalf("security asked %d times more in an hour with nothing changed", got-n)
	}

	// .credentials.json written: read again
	cred := claudeCredentialsPath()
	if err := os.MkdirAll(filepath.Dir(cred), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cred, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(cred, past, past); err != nil {
		t.Fatal(err)
	}
	pastTTL()
	claudeCredential()
	if got := asks(); got <= n {
		t.Fatal("a written .credentials.json was not read again")
	}
	n = asks()

	// and past the backstop
	claudeCacheMu.Lock()
	claudeCacheReadAt = time.Now().Add(-claudeKeptFor - time.Second)
	claudeCacheMu.Unlock()
	pastTTL()
	claudeCredential()
	if got := asks(); got <= n {
		t.Fatal("not read again past claudeKeptFor")
	}
}
