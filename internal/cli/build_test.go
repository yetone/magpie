package cli

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/ownenv"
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

// What opens or updates magpie itself, and telemetry's login, is out of its
// environment before anything it starts can inherit it (#12057).
func TestMainTakesItsOwnEnvironment(t *testing.T) {
	v, build, args := version, catalog.Build, os.Args
	t.Cleanup(func() {
		version, catalog.Build, os.Args = v, build, args
		for _, name := range ownenv.Names {
			ownenv.Drop(name)
		}
	})
	for _, home := range []string{"HOME", "USERPROFILE", "home"} {
		t.Setenv(home, "")
	}
	for _, name := range ownenv.Names {
		t.Setenv(name, "kept from what it starts")
	}
	os.Args = []string{"magpie", "version"}
	printed(t, func() error { Main("v0.1.4242"); return nil })
	for _, name := range ownenv.Names {
		if _, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is still in the environment", name)
		}
		if ownenv.Get(name) == "" {
			t.Errorf("magpie itself lost %s", name)
		}
	}
}

// A command that writes no app.log (`magpie serve`, the CLI) logs to stderr,
// often a terminal: what a vendor said is quoted there without its control
// characters, and a key is masked, as in app.log.
func TestMainScrubsWhatItLogs(t *testing.T) {
	v, build, args, out, stderr := version, catalog.Build, os.Args, log.Writer(), os.Stderr
	t.Cleanup(func() {
		version, catalog.Build, os.Args, os.Stderr = v, build, args, stderr
		log.SetOutput(out)
	})
	for _, home := range []string{"HOME", "USERPROFILE", "home"} {
		t.Setenv(home, "")
	}
	p := filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stderr, os.Args = f, []string{"magpie", "version"}
	log.SetOutput(f) // the standard logger's own default
	printed(t, func() error { Main("v0.1.4242"); return nil })
	log.Print("relay: \x1b]52;c;cm0=\x07 key sk-ant-api03-abcdefghijklmnopqrstuv")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, "relay: ]52;c;cm0= key sk-ant-…") {
		t.Errorf("stderr got %q", got)
	}
}
