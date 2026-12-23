package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// A key's minutes of Skydive a day are set, shown with what is used of
// them and turned off from the CLI; a value that isn't a whole number of
// a day's minutes is refused and changes nothing, and --help names it.
func TestGatewayKeySkydiveCLI(t *testing.T) {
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
	is := func(want string, args ...string) {
		t.Helper()
		if got, err := call(args...); err != nil || got != want+"\n" {
			t.Errorf("%v: %q, %v; want %q", args, got, err, want)
		}
	}
	if _, err := call("add", "Team"); err != nil {
		t.Fatal(err)
	}
	keys, _ := access.List()
	id := keys[0].ID
	is("Team: no limit on Skydive", "skydive", id)
	is("Team: 30 min of Skydive a day, 0 used today", "skydive", id, "30")
	access.SkydiveSpend(access.Identity{KeyID: id}, 125*time.Second, true)
	is("Team: 30 min of Skydive a day, 2 used today", "skydive", id)
	for _, args := range [][]string{{"skydive"}, {"skydive", id, "0"}, {"skydive", id, "-1"}, {"skydive", id, "1441"},
		{"skydive", id, "2.5"}, {"skydive", id, "two"}, {"skydive", id, "--help"}, {"skydive", id, "3", "4"},
		{"skydive", "missing", "3"}, {"skydive", "missing"}} {
		if _, err := call(args...); err == nil {
			t.Error("accepted", args)
		}
	}
	if keys, _ = access.List(); keys[0].SkydiveMinutes != 30 {
		t.Fatalf("a refused call changed it: %d", keys[0].SkydiveMinutes)
	}
	is("Team: no limit on Skydive", "skydive", id, "off")
	if _, err := access.Update("limit-key", access.Change{Key: id, Limit: &access.Limit{Tokens: 1000, Period: "day"}}); err != nil {
		t.Fatal(err)
	}
	is("Team: no Skydive, as the key has a limit and no Skydive minutes", "skydive", id)
	if help := helpFor([]string{"gateway-key", "skydive", "--help"}); !strings.Contains(help, "gateway-key skydive <id> [<minutes>|off]") {
		t.Fatal(help)
	}
}
