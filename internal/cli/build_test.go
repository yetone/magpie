package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Main names the build for the catalog: usage asks what its saved sums
// hold once more for each one (catalog.Build), so a magpie that prices what
// the one before couldn't counts finished days again. Left at "dev", every
// release would take the last one's sums for its own.
func TestMainNamesTheBuildForPrices(t *testing.T) {
	v, build, args := version, catalog.Build, os.Args
	t.Cleanup(func() { version, catalog.Build, os.Args = v, build, args })
	// with no home, magpie version prints and returns: it doesn't exit
	for _, home := range []string{"HOME", "USERPROFILE", "home"} {
		t.Setenv(home, "")
	}
	os.Args = []string{"magpie", "version"}
	out, _ := printed(t, func() error { Main("v0.1.4242"); return nil })
	if !strings.Contains(out, "v0.1.4242") {
		t.Fatalf("printed %q", out)
	}
	if key := catalog.DiskKey(); !strings.HasSuffix(key, "|v0.1.4242") {
		t.Errorf("the catalog is named %s, without the build", key)
	}
}
