package mcpauth_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// The MCP hub asks for a server's sign-in on each request it passes: while
// the file is the same, the ask is answered from what was read, not by
// parsing the file again.
func TestSignInAskedAgainReadsNothing(t *testing.T) {
	home(t)
	f := mcpauthtest.New(t)
	f.SignIn(t, "neon")
	// written a while ago, as a sign-in being used is: one written just
	// now is read again to be compared
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(filepath.Join(settings.Dir(), "mcp-signins.json"), old, old); err != nil {
		t.Fatal(err)
	}
	ask := func() {
		if !mcpauth.SignedIn("neon", f.URL) || mcpauth.InUse("neon") == "" {
			t.Fatal("not signed in")
		}
	}
	ask()
	if n := testenv.AllocsPerRun(50, ask); n > 24 {
		t.Fatalf("asking for a sign-in again took %.0f allocations", n)
	}
	// a change is seen at once
	if err := mcpauth.SignOut("neon"); err != nil {
		t.Fatal(err)
	}
	if mcpauth.SignedIn("neon", f.URL) || mcpauth.InUse("neon") != "" {
		t.Fatal("still signed in after signing out")
	}
}
