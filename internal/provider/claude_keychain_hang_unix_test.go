//go:build !windows

package provider

// #9846 (comicchang): with the screen or the login keychain locked,
// macOS' `security` waits on a prompt nobody can answer, for over an hour.
// A read of Claude Code's sign-in ran so under logins.json.lock, which
// every gateway request takes through Accounts, and every request stood
// behind it until it was stopped with 504. A fake `security` on PATH,
// never the real one: it waits until the test lets it go.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// fakeSecurity is a `security` that does what the file mode in its folder
// says: ok prints item for a -w read, hang waits until release is made
// (two minutes at most) and then says the keychain can't be asked
// (exit 36), locked says so at once. Each run's arguments go into log; a
// hang makes started, and ended once it is over.
type fakeSecurity struct{ dir string }

func newFakeSecurity(t *testing.T, item string) fakeSecurity {
	t.Helper()
	f := fakeSecurity{dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(f.dir, "item"), []byte(item), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	testenv.Program(t, filepath.Join(bin, "security"), `#!/bin/sh
[ "$1" = -i ] && { read -r l; eval "set -- $l"; }
d='`+f.dir+`'
echo "$*" >> "$d/log"
case "$(cat "$d/mode" 2>/dev/null)" in
ok)
  for a in "$@"; do
    if [ "$a" = "-w" ]; then cat "$d/item"; exit 0; fi
  done
  exit 0 ;;
hang)
  : > "$d/started"
  i=0
  while [ ! -e "$d/release" ] && [ $i -lt 2400 ]; do /bin/sleep 0.05; i=$((i+1)); done
  : > "$d/ended"
  exit 36 ;;
locked) exit 36 ;;
esac
exit 44
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	claudeKeychain = true // isolate puts it back
	return f
}

// mode has the runs from now on do m, and logs them afresh.
func (f fakeSecurity) mode(t *testing.T, m string) {
	t.Helper()
	_ = os.Remove(filepath.Join(f.dir, "log"))
	if err := os.WriteFile(filepath.Join(f.dir, "mode"), []byte(m), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f fakeSecurity) has(name string) bool {
	_, err := os.Stat(filepath.Join(f.dir, name))
	return err == nil
}

// release lets a read that waits go, and waits for every keychain read
// to end: before the test's folders go, release among them.
func (f fakeSecurity) release(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, "release"), nil, 0o600); err != nil {
		t.Error(err)
	}
	endKeychainRuns(t)
}

// claudeReads is each read of Claude Code's own keychain item.
func (f fakeSecurity) claudeReads() []string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "log"))
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "find-generic-password") && strings.Contains(l, claudeHomeService()) {
			out = append(out, l)
		}
	}
	return out
}

// heldClaudeLogin signs Claude Code in to own@example.com through a
// keychain that answers, and gives logins.json as that read left it.
func heldClaudeLogin(t *testing.T) (fakeSecurity, []byte) {
	t.Helper()
	home := claudeHome(t)
	noAnthropic(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	writeFile(t, filepath.Join(home, ".claude.json"), map[string]any{
		"oauthAccount": map[string]any{"emailAddress": "own@example.com"},
	})
	item := string(mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": "sk-ant-oat01-own", "refreshToken": "sk-ant-ort01-own",
		"expiresAt": time.Now().Add(time.Hour).UnixMilli(), "subscriptionType": "max",
		"scopes": []string{"user:inference", "user:profile"},
	}}))
	f := newFakeSecurity(t, item)
	f.mode(t, "ok")
	ForgetAccounts()
	rememberLogins(true)
	held := false
	for _, l := range readLogins() {
		held = held || l.Agent == "claude" && l.User == "own@example.com" && l.Held && strings.Contains(string(l.Auth), "sk-ant-ort01-own")
	}
	if !held {
		t.Fatalf("Claude Code's account not held from the keychain: %+v", readLogins())
	}
	was, err := os.ReadFile(loginsPath())
	if err != nil {
		t.Fatal(err)
	}
	return f, was
}

// renewedElsewhere has logins.json hold a newer sign-in for Claude Code's
// account than this process read, seen an hour ago: as another magpie
// (the CLI, the TUI) leaves it after renewing the account. A look that
// took the read this process kept for Claude Code's now would write it
// back over the newer one.
func renewedElsewhere(t *testing.T) []byte {
	t.Helper()
	ls := readLogins()
	for i := range ls {
		if ls[i].Agent == "claude" {
			ls[i].Auth = mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{
				"accessToken": "sk-ant-oat01-newer", "refreshToken": "sk-ant-ort01-newer",
				"expiresAt": time.Now().Add(2 * time.Hour).UnixMilli(), "subscriptionType": "max",
			}})
			ls[i].Seen = time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
		}
	}
	writeFile(t, loginsPath(), ls)
	was, err := os.ReadFile(loginsPath())
	if err != nil {
		t.Fatal(err)
	}
	return was
}

func sameLogins(t *testing.T, was []byte, when string) {
	t.Helper()
	now, err := os.ReadFile(loginsPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(was, now) {
		t.Errorf("logins.json changed %s:\nwas %s\nnow %s", when, was, now)
	}
	if l := claudeLapseOf("own@example.com"); l != "" {
		t.Errorf("Claude Code's account marked lapsed %s: %q", when, l)
	}
}

// The reporter's case: the read never ends. The accounts are read while
// it waits, and nothing Claude Code held is changed.
func TestClaudeKeychainHangHoldsNoRequest(t *testing.T) {
	f, was := heldClaudeLogin(t)
	f.mode(t, "hang")
	// a reader waits this long at most for a read that waits on a prompt
	keychainHold = 100 * time.Millisecond
	ForgetAccounts()
	done := make(chan []Provider, 1)
	t.Cleanup(func() { <-done })
	t.Cleanup(func() { f.release(t) }) // first: the read ends, then Accounts
	go func() { done <- Accounts() }()
	var got []Provider
	select {
	case got = <-done:
		done <- got
	case <-time.After(time.Minute):
		t.Fatal("Accounts waited on a keychain read that gets no answer")
	}
	// Accounts goes on after keychainHold, on a busy machine before the
	// `security` it started has run a line (#9925)
	for by := time.Now().Add(time.Minute); !f.has("started"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(by) {
			t.Fatal("the keychain was never asked")
		}
	}
	if f.has("ended") {
		t.Fatal("the read ended before the accounts were read: nothing was held")
	}
	if p, ok := find(got, "claude"); !ok || p.Account == nil || p.Account.User != "own@example.com" {
		t.Errorf("Claude Code's account while its keychain can't be read: %+v", p.Account)
	}
	sameLogins(t, was, "while the keychain read waits")
	// another look while it still waits takes no lock it holds either
	ForgetAccounts()
	again := make(chan struct{})
	go func() { rememberLogins(true); close(again) }()
	select {
	case <-again:
	case <-time.After(time.Minute):
		t.Fatal("a look at the accounts waited on the keychain read")
	}
	sameLogins(t, was, "at a second look")
	reads := f.claudeReads()
	if len(reads) != 1 || !strings.Contains(reads[0], "-a ") {
		t.Errorf("Claude Code's item read %d times, want once, under its account: %q", len(reads), reads)
	}
}

// A read still waiting for one home's keychain is not taken for another
// home's (#9878): that one is asked itself.
func TestKeychainReadWaitingIsItsHomesOnly(t *testing.T) {
	isolate(t)
	f := newFakeSecurity(t, "the item")
	f.mode(t, "hang")
	t.Cleanup(func() { f.release(t) })
	keychainHold = 100 * time.Millisecond // isolate puts it back
	read := func() (string, error) {
		out, err := keychainHeld(time.Minute, "find-generic-password", "-s", "a-service", "-w")
		return string(out), err
	}
	if out, err := read(); !errors.Is(err, errKeychainWaiting) {
		t.Fatalf("a read that hangs gave %q, %v", out, err)
	}
	for by := time.Now().Add(time.Minute); !f.has("started"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(by) {
			t.Fatal("the keychain was never asked")
		}
	}
	f.mode(t, "ok")
	if out, err := read(); !errors.Is(err, errKeychainWaiting) {
		t.Errorf("this home's read, which still waits, gave %q, %v: asked a second time", out, err)
	}
	keychainHold = time.Minute
	t.Setenv("HOME", t.TempDir())
	if out, err := read(); err != nil || out != "the item" {
		t.Errorf("another home's read gave %q, %v", out, err)
	}
}

// A read ended for getting no answer is unknown, not a sign-out: the
// account stays Claude Code's, nothing is read by service alone, and the
// keychain isn't asked again at the next look.
func TestClaudeKeychainNoAnswerIsNotASignOut(t *testing.T) {
	f, was := heldClaudeLogin(t)
	f.mode(t, "hang")
	t.Cleanup(func() { f.release(t) })
	defer func(a time.Duration) { keychainAsk = a }(keychainAsk)
	// a busy machine can end the ask before `security` has run a line of
	// it (#10065): it gets longer until the read was under way
	for keychainAsk = 200 * time.Millisecond; ; keychainAsk *= 12 {
		ForgetAccounts()
		rememberLogins(true)
		if f.has("started") {
			break
		}
		if keychainAsk > 20*time.Second {
			t.Fatal("the keychain was never asked")
		}
		endKeychainRuns(t)
		f.mode(t, "hang")
	}
	if !claudeSignInUnsure() {
		t.Error("a keychain that got no answer reads as known")
	}
	sameLogins(t, was, "after a read that got no answer")
	ForgetAccounts()
	rememberLogins(true)
	sameLogins(t, was, "at the next look")
	reads := f.claudeReads()
	if len(reads) != 1 || !strings.Contains(reads[0], "-a ") {
		t.Errorf("Claude Code's item read %d times, want once, under its account: %q", len(reads), reads)
	}
}

// A keychain that refuses at once (locked, asked from ssh: exit 36) with
// no file beside it is unknown too. It used to mark the account Claude
// Code held lapsed, as signed out.
func TestClaudeKeychainLockedIsNotASignOut(t *testing.T) {
	f, _ := heldClaudeLogin(t)
	was := renewedElsewhere(t)
	f.mode(t, "locked")
	ForgetAccounts()
	rememberLogins(true)
	sameLogins(t, was, "after a locked keychain")
	for _, r := range f.claudeReads() {
		if !strings.Contains(r, "-a ") {
			t.Errorf("read by service alone after a locked keychain: %q", r)
		}
	}
	// once it answers again, what it holds is read
	f.mode(t, "ok")
	forgetClaudeCredential()
	if _, _, ok := claudeCredential(); !ok || claudeKeychainUnknown() {
		t.Errorf("an answering keychain still unknown: ok %v", ok)
	}
}
