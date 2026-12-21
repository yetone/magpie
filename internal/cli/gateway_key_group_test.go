package cli

import (
	"bytes"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// magpie gateway-key key-group puts a key in a group, shows it, and none
// takes it out (Firefox on Discord); the key joining takes the group's
// settings, and a flag or a key that isn't there is refused.
func TestGatewayKeyGroupCLI(t *testing.T) {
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
	for _, name := range []string{"Alice", "Bob"} {
		if _, err := call("add", name); err != nil {
			t.Fatal(err)
		}
	}
	keys, _ := access.List()
	a, b := keys[0].ID, keys[1].ID
	if got, err := call("key-group", a); err != nil || got != "Alice: in no group\n" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := call("sessions", a, "4"); err != nil {
		t.Fatal(err)
	}
	if got, err := call("key-group", a, "Team"); err != nil || got != "Alice: in group Team, the only key in it\n" {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := call("key-group", b, "Team"); err != nil || got != "Bob: in group Team, with Alice\n" {
		t.Fatalf("%q %v", got, err)
	}
	if keys, _ = access.List(); keys[1].MaxSessions != 4 {
		t.Fatal("joining didn't take the group's settings:", keys[1].MaxSessions)
	}
	for _, args := range [][]string{{"key-group"}, {"key-group", a, "--help"}, {"key-group", a, "x", "y"}, {"key-group", "missing", "Team"}, {"key-group", "missing"}} {
		if _, err := call(args...); err == nil {
			t.Error("accepted", args)
		}
	}
	if got, err := call("key-group", b, "none"); err != nil || got != "Bob: in no group\n" {
		t.Fatalf("%q %v", got, err)
	}
	if keys, _ = access.List(); keys[0].Group != "Team" || keys[1].Group != "" || keys[1].MaxSessions != 4 {
		t.Fatal("after none:", keys[0].Group, keys[1].Group, keys[1].MaxSessions)
	}
}
