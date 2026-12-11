package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// `magpie accounts apart claude [on|off]` (#9811) takes no flag or other
// word as on or off: each is refused with its usage and nothing is
// written; with no Claude account it can't be turned on, and asked
// without on or off it says it is off.
func TestAccountsApartTakesOnlyOnOrOff(t *testing.T) {
	agyCLIHome(t, false)
	for _, args := range [][]string{{"--help"}, {"claude", "--help"}, {"claude", "yes"}, {"codex", "on"}, {"claude", "on", "now"}} {
		_, err := said(t, func() error { return accountsCmd(append([]string{"accounts", "apart"}, args...)) })
		if err == nil || !strings.Contains(err.Error(), "usage: magpie accounts apart claude [on|off]") {
			t.Fatalf("accounts apart %v: %v", args, err)
		}
	}
	if _, err := said(t, func() error { return accountsCmd([]string{"accounts", "apart", "claude", "on"}) }); err == nil {
		t.Fatal("turned on with no Claude account")
	}
	if _, err := os.Stat(provider.Path()); !os.IsNotExist(err) {
		t.Fatalf("providers.json written: %v", err)
	}
	out, err := said(t, func() error { return accountsCmd([]string{"accounts", "apart", "claude"}) })
	if err != nil || !strings.HasPrefix(out, "off ·") || provider.ClaudeIsolated() {
		t.Fatalf("accounts apart claude: %q, %v", out, err)
	}
}
