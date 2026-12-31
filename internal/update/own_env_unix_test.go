//go:build !windows

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/ownenv"
)

// What magpie took out of its environment as it started (ownenv), so
// that nothing it runs is told its page's key, goes to the magpie it
// starts in its own place: a page kept at one key would else answer with
// another after an update, and telemetry would lose its login (#12057).
func TestTheNextMagpieGetsItsOwnEnvironment(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const say = `printf %s "$MAGPIE_WEB_KEY $MAGPIE_OTEL_HEADERS"`
	const want = "0123456789abcdef x-key=a"
	if os.Getenv("MAGPIE_UPDATE_OWN_ENV") != "" {
		ownenv.Take()
		t.Fatal(Reexec("/bin/sh", []string{"-c", say}, os.Environ()))
	}
	t.Setenv(ownenv.WebKey, "0123456789abcdef")
	t.Setenv(ownenv.OTelHeaders, "x-key=a")

	cmd := exec.Command(self, "-test.run=^TestTheNextMagpieGetsItsOwnEnvironment$")
	cmd.Env = append(os.Environ(), "MAGPIE_UPDATE_OWN_ENV=1")
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
		t.Errorf("restarted in place: %v, told %q", err, out)
	}

	ownenv.Take()
	t.Cleanup(func() { ownenv.Drop(ownenv.WebKey); ownenv.Drop(ownenv.OTelHeaders) })
	dir := t.TempDir()
	told := func(way, file string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if b, _ := os.ReadFile(file); len(b) >= len(want) {
				if string(b) != want {
					t.Errorf("%s: told %q", way, b)
				}
				return
			}
		}
		b, _ := os.ReadFile(file)
		t.Errorf("%s: told %q", way, b)
	}

	started := filepath.Join(dir, "started")
	exited, _, err := launch("/bin/sh", []string{"-c", say + " > '" + started + "'"}, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	<-exited
	told("started beside it", started)

	opened := filepath.Join(dir, "opened")
	if err := startShell(say + " > '" + opened + "'"); err != nil {
		t.Fatal(err)
	}
	told("opened after it quit", opened)

	// and any other program isn't
	cmd = exec.Command("/bin/sh", "-c", "env")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "0123456789abcdef") || strings.Contains(string(out), "x-key=a") {
		t.Error("another program is told")
	}
}
