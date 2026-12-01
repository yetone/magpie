package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// gakiclin1 on X: a key's limit on conversations at once is set, shown
// and turned off from the CLI; a value that isn't a whole number from 1
// to the most is refused and changes nothing, and --help names it.
func TestGatewayKeySessionsCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := gatewayKeysTo(&out, append([]string{"gateway-key"}, args...))
		return out.String(), err
	}
	if _, err := call("add", "Team"); err != nil {
		t.Fatal(err)
	}
	keys, _ := access.List()
	id := keys[0].ID
	if got, err := call("sessions", id); err != nil || got != "Team: no limit on sessions at once\n" {
		t.Fatal(got, err)
	}
	if got, err := call("sessions", id, "3"); err != nil || got != "Team: at most 3 conversations at once; a new one past them is turned away until one has been idle 30 minutes\n" {
		t.Fatal(got, err)
	}
	if got, err := call("sessions", id, "1"); err != nil || !strings.HasPrefix(got, "Team: at most 1 conversation at once;") {
		t.Fatal(got, err)
	}
	for _, args := range [][]string{{"sessions"}, {"sessions", id, "0"}, {"sessions", id, "-1"}, {"sessions", id, "1001"},
		{"sessions", id, "2.5"}, {"sessions", id, "two"}, {"sessions", id, "--help"}, {"sessions", id, "3", "4"},
		{"sessions", "missing", "3"}, {"sessions", "missing"}} {
		if _, err := call(args...); err == nil {
			t.Error("accepted", args)
		}
	}
	if keys, _ = access.List(); keys[0].MaxSessions != 1 {
		t.Fatalf("a refused call changed it: %d", keys[0].MaxSessions)
	}
	if got, err := call("sessions", id, "off"); err != nil || got != "Team: no limit on sessions at once\n" {
		t.Fatal(got, err)
	}
	if keys, _ = access.List(); keys[0].MaxSessions != 0 {
		t.Fatal("not turned off")
	}
	if help := helpFor([]string{"gateway-key", "sessions", "--help"}); !strings.Contains(help, "gateway-key sessions <id> [<n>|off]") {
		t.Fatal(help)
	}
	if !strings.Contains(providerUsage, "provider sessions <id> [n|off]") {
		t.Fatal("magpie provider's usage doesn't name sessions")
	}
}

// magpie provider sessions sets how many conversations each key serves
// at once (gakiclin1 on X), off for none; a number out of range is an
// error.
func TestProviderSessionsCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	if err := provider.Save(provider.Provider{ID: "or", Name: "OpenRouter", Key: "k1", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	limit := func() int {
		p, err := provider.Find("or")
		if err != nil {
			t.Fatal(err)
		}
		return p.SessionLimit()
	}
	if err := providerCmd([]string{"provider", "sessions", "or", "4"}); err != nil {
		t.Fatal(err)
	}
	if n := limit(); n != 4 {
		t.Fatalf("set: %d, want 4", n)
	}
	if err := providerCmd([]string{"provider", "sessions", "or"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"-3"}, {"20000"}, {"x"}, {"2", "3"}} {
		if err := providerCmd(append([]string{"provider", "sessions", "or"}, bad...)); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	if n := limit(); n != 4 {
		t.Fatalf("after refused ones: %d, want 4", n)
	}
	if err := providerCmd([]string{"provider", "sessions", "or", "off"}); err != nil {
		t.Fatal(err)
	}
	if n := limit(); n != 0 {
		t.Fatalf("off: %d", n)
	}
}
