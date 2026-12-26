//go:build !windows

package provider

import (
	"encoding/base64"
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
// security reads goes on osascript's. Fakes on PATH log their command
// lines; TestLongSignInInARealKeychain runs the real ones.
func TestKeychainSignInsAreNotOnTheCommandLine(t *testing.T) {
	shellFakes(t)
	home := claudeHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	bin := filepath.Join(home, "bin")
	os.MkdirAll(bin, 0o755)
	argv, item := filepath.Join(bin, "argv"), filepath.Join(bin, "item")
	updates := filepath.Join(bin, "updates") // what each add was told of -U
	testenv.Program(t, filepath.Join(bin, "security"), `#!/bin/sh
printf '%s\n' "$*" >> '`+argv+`'
[ "$1" = -i ] && { read -r l; eval "set -- $l"; }
case "$1" in
add-generic-password)
	echo "$2" >> '`+updates+`'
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

	// a real Codex sign-in is ~4KB compact; one past what the line holds
	// goes on osascript's standard input (securityPutLong, #9894)
	long := "SECRET" + strings.Repeat("x", 4200) + "\né"
	status, tries := filepath.Join(bin, "status"), filepath.Join(bin, "tries")
	script := func(first string) {
		t.Helper()
		os.WriteFile(status, []byte(first), 0o600)
		os.Remove(tries)
	}
	testenv.Program(t, filepath.Join(bin, "osascript"), `#!/bin/sh
printf 'osascript %s\n' "$*" >> '`+argv+`'
in=$(cat)
echo try >> '`+tries+`'
if [ -s '`+status+`' ] && [ "$(wc -l < '`+tries+`')" -eq 1 ]; then cat '`+status+`'; exit 0; fi
printf '%s' "$in" | sed -n 's/.*"secret":"\([^"]*\)".*/\1/p' | base64 -d > '`+item+`'
echo 0
`)
	put := func() error { return k.Put(codexKeychainService, "cli|x", []byte(long)) }
	os.Remove(updates)
	script("")
	if err := put(); err != nil {
		t.Fatal(err)
	}
	check("a long one", long)

	// agy's too, base64-encoded behind go-keyring's prefix
	script("")
	if err := (agyMacKeychain{user: "me"}).Write(long); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(argv); string(got) != "osascript -l JavaScript -\n" {
		t.Fatalf("agy's long sign-in ran %.200q", got)
	}
	check("agy's long one", "go-keyring-base64:"+base64.StdEncoding.EncodeToString([]byte(long)))
	os.Remove(updates)

	// no item yet: security makes it, holding no sign-in, and only if there
	// is still none (no -U)
	script("-25300\n")
	if err := put(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(argv); string(got) != "osascript -l JavaScript -\n-i\nosascript -l JavaScript -\n" {
		t.Fatalf("a new long one ran %q", got)
	}
	if got, _ := os.ReadFile(updates); string(got) != "-s\n" {
		t.Fatalf("the new item was added with %q first, want no -U", got)
	}
	check("a new long one", long)

	// refused, as with the keychain locked: said, and not tried again on a
	// command line, which would only be refused too
	script("-25308\n")
	if err := put(); err == nil {
		t.Fatal("a refused write was taken for written")
	}
	check("a refused one", "")

	// osascript can't run here: the renewed sign-in is still kept
	testenv.Program(t, filepath.Join(bin, "osascript"), "#!/bin/sh\nexit 1\n")
	if err := put(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(item); string(got) != long {
		t.Fatalf("with no osascript, a long sign-in was not written: %d bytes", len(got))
	}
}
