package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// realOpenCodeVersion is what openCodeVersion is outside the tests, kept
// before TestMain fakes it.
var realOpenCodeVersion func() string

// Each OpenCode-like agent's fields ask which OpenCode is here as a page
// lists them, and each ask looked at opencode on PATH, then at every app
// folder's bundles and the opencode-cli.version in each. While a request
// holds the catalog the answer is looked up once; outside one, and in the
// next request, it is looked up again.
func TestOpenCodeVersionLookedUpOncePerHold(t *testing.T) {
	_, apps := openCodeDesktopMac(t)
	installApp(t, apps, "OpenCode (Rune).app", runeAppPlist)
	version := filepath.Join(apps, "OpenCode (Rune).app", "Contents", "Resources", "opencode-cli.version")
	writeT(t, version, "2.4.4\n")
	if v := realOpenCodeVersion(); v != "2.4.4" {
		t.Fatalf("outside a hold: %q, want 2.4.4", v)
	}

	release := provider.Hold()
	if v := realOpenCodeVersion(); v != "2.4.4" {
		t.Fatalf("in a hold: %q, want 2.4.4", v)
	}
	writeT(t, version, "2.5.0\n")
	if v := realOpenCodeVersion(); v != "2.4.4" {
		t.Errorf("asked again in the same hold: %q, want the answer it was given, 2.4.4", v)
	}
	release()
	provider.Changed() // what is kept past the hold (heldFor) goes too

	if v := realOpenCodeVersion(); v != "2.5.0" {
		t.Fatalf("after the hold: %q, want 2.5.0", v)
	}
}
