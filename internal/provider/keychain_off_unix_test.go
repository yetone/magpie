//go:build !windows

package provider

// MAGPIE_NO_KEYCHAIN (settings.KeychainOff, #9859, LoneFireBlossom): an
// instance kept apart from the host's, to try Codex, read the host's
// "Claude Code-credentials" item. With it set no `security` runs at all,
// Claude Code's sign-in kept in the keychain reads as unknown (not
// signed out), and one kept in its file is still read.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// keychainWithSignIn puts a `security` first on PATH that holds a Claude
// sign-in and notes every run in the file it returns.
func keychainWithSignIn(t *testing.T, home string) string {
	t.Helper()
	bin := filepath.Join(home, "bin")
	os.MkdirAll(bin, 0o755)
	runs := filepath.Join(home, "security-runs")
	testenv.Program(t, filepath.Join(bin, "security"), `#!/bin/sh
[ "$1" = -i ] && { read -r l; eval "set -- $l"; }
echo "$1" >> '`+runs+`'
case "$1" in
find-generic-password) printf '%s' '{"claudeAiOauth":{"accessToken":"host-live","refreshToken":"host-refresh","expiresAt":0,"subscriptionType":"max"}}' ;;
*) exit 0 ;;
esac
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return runs
}

func securityRuns(t *testing.T, runs string) string {
	t.Helper()
	b, err := os.ReadFile(runs)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestKeychainOffReadsNoClaudeItem(t *testing.T) {
	shellFakes(t)
	home := claudeHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("USER", "tester")
	runs := keychainWithSignIn(t, home)
	old := claudeKeychain
	claudeKeychain = true
	t.Cleanup(func() { claudeKeychain = old })

	// the stand-in answers: read with the switch off, it is the sign-in
	forgetClaudeCredential()
	if c, _, ok := claudeCredential(); !ok || c.OAuth.AccessToken != "host-live" {
		t.Fatalf("the stand-in keychain wasn't read with the switch off: %v %+v", ok, c.OAuth)
	}
	if securityRuns(t, runs) == "" {
		t.Fatal("no `security` ran with the switch off: the test reads nothing")
	}
	os.Remove(runs)

	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	// as a process started with it set: nothing read before to go by
	forgetClaudeCredential()
	claudeCacheMu.Lock()
	claudeCacheC, claudeCacheLoc, claudeCacheOK = claudeCredentials{}, claudeCredentialLocation{}, false
	claudeCacheMu.Unlock()
	claudeKeychainUnread.Store(false)
	c, _, ok, err := readClaudeCredentialErr()
	if ok || c.OAuth.AccessToken != "" {
		t.Fatalf("Claude Code's keychain sign-in read with MAGPIE_NO_KEYCHAIN set: %+v", c.OAuth)
	}
	if !errors.Is(err, errClaudeKeychainUnread) || !strings.Contains(err.Error(), "MAGPIE_NO_KEYCHAIN") {
		t.Fatalf("a keychain left alone reads as %v, not unknown", err)
	}
	if _, _, ok := claudeCredential(); ok || !claudeKeychainUnknown() {
		t.Fatalf("Claude Code's sign-in is %v, unknown %v: a keychain left alone is unknown, not signed out", ok, claudeKeychainUnknown())
	}
	// written and deleted no more than read
	if err := writeClaudeCredential(claudeCredentialLocation{keychain: true, account: "tester"}, claudeCredentials{OAuth: claudeAuth{AccessToken: "x"}}); err == nil {
		t.Fatal("a sign-in written to the keychain left alone")
	}
	clearClaudeDir(claudeAccountDir("someone@example.com"))
	if got := securityRuns(t, runs); got != "" {
		t.Fatalf("`security` ran with MAGPIE_NO_KEYCHAIN set: %q", got)
	}

	// a sign-in in Claude Code's file is still read
	writeFile(t, claudeCredentialsPath(), map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": "file-live", "refreshToken": "file-refresh", "expiresAt": 0, "subscriptionType": "max",
	}})
	forgetClaudeCredential()
	if c, loc, ok := claudeCredential(); !ok || c.OAuth.AccessToken != "file-live" || loc.keychain {
		t.Fatalf("the file's sign-in with the keychain left alone: %v %+v %+v", ok, c.OAuth, loc)
	}
	// nor is Claude Code asked who it is: it reads its keychain item itself
	claude := filepath.Join(home, "bin", "claude")
	testenv.Program(t, claude, "#!/bin/sh\necho claude >> '"+runs+"'\necho '{\"loggedIn\":true,\"email\":\"host@example.com\"}'\n")
	defer ClaudeExecutableForTest(func() string { return claude })()
	forgetClaudeStatus()
	t.Cleanup(forgetClaudeStatus)
	if user, _, _, ok := askClaudeStatus(); ok || user != "" {
		t.Fatalf("`claude auth status` asked with the keychain left alone: %q", user)
	}
	if got := securityRuns(t, runs); got != "" {
		t.Fatalf("`security` ran with MAGPIE_NO_KEYCHAIN set: %q", got)
	}
}

// A saved Claude account's folder: its file is read, and with none there
// the sign-in is unknown, not gone, with the keychain left alone.
func TestKeychainOffClaudeDirReadsTheFileOnly(t *testing.T) {
	shellFakes(t)
	home := claudeHome(t)
	t.Setenv("USER", "tester")
	runs := keychainWithSignIn(t, home)
	old := claudeKeychain
	claudeKeychain = true
	t.Cleanup(func() { claudeKeychain = old })
	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	forgetKeychainRuns()

	dir := claudeAccountDir("someone@example.com")
	if _, ok, err := readClaudeDirErr(dir); ok || !errors.Is(err, errClaudeKeychainUnread) {
		t.Fatalf("no file and the keychain left alone: %v %v, not unknown", ok, err)
	}
	writeClaudeDirCredentials(t, "someone@example.com", "dir-live", "dir-refresh")
	if c, ok, err := readClaudeDirErr(dir); !ok || err != nil || c.OAuth.AccessToken != "dir-live" {
		t.Fatalf("the folder's file with the keychain left alone: %v %v %+v", ok, err, c.OAuth)
	}
	if got := securityRuns(t, runs); got != "" {
		t.Fatalf("`security` ran with MAGPIE_NO_KEYCHAIN set: %q", got)
	}
}

// Codex's and agy's keychain items, and the reads apart from a caller
// (keychainHeld) Copilot's and Cursor's go through, are left alone too.
func TestKeychainOffLeavesEveryItem(t *testing.T) {
	shellFakes(t)
	home := claudeHome(t)
	runs := keychainWithSignIn(t, home)
	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	forgetKeychainRuns()

	if _, err := (securityKeychain{}).Find(codexKeychainService, "cli|x"); !errors.Is(err, errKeychainOff) {
		t.Fatalf("Codex's item read: %v", err)
	}
	if _, err := (securityKeychain{}).Stat(codexKeychainService, "cli|x"); !errors.Is(err, errKeychainOff) {
		t.Fatalf("Codex's item stat: %v", err)
	}
	if err := (securityKeychain{}).Put(codexKeychainService, "cli|x", []byte("{}")); !errors.Is(err, errKeychainOff) {
		t.Fatalf("Codex's item written: %v", err)
	}
	if err := (securityKeychain{}).Remove(codexKeychainService, "cli|x"); !errors.Is(err, errKeychainOff) {
		t.Fatalf("Codex's item removed: %v", err)
	}
	if _, err := keychainHeld(keychainAsk, "find-generic-password", "-s", "cursor-access-token", "-w"); !errors.Is(err, errKeychainOff) {
		t.Fatalf("a held read ran: %v", err)
	}
	if keychainItemMissing(errKeychainOff) {
		t.Fatal("a keychain left alone reads as an item not there")
	}
	t.Setenv("WSL_DISTRO_NAME", "")
	t.Setenv("WSL_INTEROP", "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	if _, err := agySystemKeyring(); !errors.Is(err, errKeychainOff) && !agyLinuxUsesFile() {
		t.Fatalf("agy's keyring opened: %v", err)
	}
	if got := securityRuns(t, runs); got != "" {
		t.Fatalf("`security` ran with MAGPIE_NO_KEYCHAIN set: %q", got)
	}
}
