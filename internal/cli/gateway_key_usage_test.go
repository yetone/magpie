package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// gateway-key usage (#6211): lets a key show this computer's usage on
// another one, for a computer with no window to do it in. Shown with no
// value; anything but on and off is refused and changes nothing.
func TestGatewayKeyCLIUsage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := gatewayKeysTo(&out, append([]string{"gateway-key"}, args...))
		return strings.TrimSpace(out.String()), err
	}
	secret, err := run("add", "Air")
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := access.List()
	id := keys[len(keys)-1].ID
	is := func(want bool) {
		t.Helper()
		if who, ok := access.Authenticate(secret); !ok || who.Usage != want {
			t.Errorf("the key may see the usage: %v, want %v", who.Usage, want)
		}
		got, err := run("usage", id)
		if err != nil || !strings.HasPrefix(got, "Air: ") || strings.Contains(got, "not shown") == want {
			t.Errorf("shown as %q %v", got, err)
		}
	}
	is(false)
	for _, bad := range [][]string{{"usage"}, {"usage", id, "--help"}, {"usage", id, "yes please"}, {"usage", id, "on", "off"}, {"usage", "no-such-key", "on"}, {"usage", "no-such-key"}} {
		if _, err := run(bad...); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	is(false)
	if _, err := run("usage", id, "on"); err != nil {
		t.Fatal(err)
	}
	is(true)
	if _, err := run("usage", id, "maybe"); err == nil {
		t.Error("maybe was taken")
	}
	is(true)
	if _, err := run("usage", id, "off"); err != nil {
		t.Fatal(err)
	}
	is(false)
}
