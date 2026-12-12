//go:build !windows

package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A sign-in magpie writes to the keychain is never on `security`'s command
// line, which any process on the machine reads (ps): Claude Code's and
// Codex's go on `security -i`'s standard input, and come back byte for
// byte, quotes, backslashes and $(…) included. One too long for the line
// security reads is still written, as before. A fake `security` on PATH
// logs its command line; no test runs the real one.
func TestKeychainSignInsAreNotOnTheCommandLine(t *testing.T) {
	shellFakes(t)
	home := claudeHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	bin := filepath.Join(home, "bin")
	os.MkdirAll(bin, 0o755)
	argv, item := filepath.Join(bin, "argv"), filepath.Join(bin, "item")
	testenv.Program(t, filepath.Join(bin, "security"), `#!/bin/sh
printf '%s\n' "$*" >> '`+argv+`'
[ "$1" = -i ] && { read -r l; eval "set -- $l"; }
case "$1" in
add-generic-password)
	while [ $# -gt 0 ]; do
		if [ "$1" = -w ]; then printf '%s' "$2" > '`+item+`'; fi
		shift
	done ;;
*) exit 1 ;;
esac
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	odd := `REFRESH-SECRET 'q' "d" \b $(id) ` + "`id`" + ` ;|&<>*?[]{}!#~^`
	check := func(what, want string) {
		t.Helper()
		got, _ := os.ReadFile(item)
		if string(got) != want {
			t.Fatalf("%s: the keychain got %q, want %q", what, got, want)
		}
		line, _ := os.ReadFile(argv)
		if strings.Contains(string(line), "SECRET") {
			t.Fatalf("%s: the secret was on the command line: %s", what, line)
		}
		os.Remove(item)
		os.Remove(argv)
	}

	c := claudeCredentials{OAuth: claudeAuth{AccessToken: "at", RefreshToken: odd, SubscriptionType: "max"}}
	if err := writeClaudeCredential(claudeCredentialLocation{keychain: true, account: "tester"}, c); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(item)
	if back, ok := parseClaudeCredentials(got); !ok || back.OAuth.RefreshToken != odd {
		t.Fatalf("Claude Code's sign-in came back as %q", got)
	}
	check("Claude Code", string(got))

	k := securityKeychain{}
	codex := `{"tokens":{"refresh_token":"` + strings.ReplaceAll(odd, `"`, `\"`) + `"}}`
	if err := k.Put(codexKeychainService, "cli|x", []byte(codex)); err != nil {
		t.Fatal(err)
	}
	check("Codex", codex)

	// a real Codex sign-in is ~4KB compact; past what the line holds it
	// is given as an argument, as before, and still written
	long := "SECRET" + strings.Repeat("x", 4200)
	if err := k.Put(codexKeychainService, "cli|x", []byte(long)); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(item); string(got) != long {
		t.Fatalf("a long sign-in was not written: %d bytes", len(got))
	}
}
