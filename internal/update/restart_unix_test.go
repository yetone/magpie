//go:build !windows

package update

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv/deafthread"
)

// #6244, #9087, #6379: magpie serve and magpie web hung for good on a Mac
// as they restarted into an update: nothing listening, nothing logged,
// SIGTERM ignored. Run for real, after a signal lost as FSEvents'
// callback loses it, and with something that doesn't end.
func TestRestartAfterALostSignal(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	switch os.Getenv("MAGPIE_UPDATE_RESTART") {
	case "old":
		if err := deafthread.LoseSignal(); err != nil {
			t.Skip("no signal lost: ", err)
		}
		restartEnds = 50 * time.Millisecond
		os.Setenv("MAGPIE_UPDATE_RESTART", "new")
		t.Fatal(Restart(self, os.Args[1:], os.Environ(), func() { select {} }))
	case "new":
		t.Log("the new version runs")
		return
	}
	cmd := exec.Command(self, "-test.run=^TestRestartAfterALostSignal$", "-test.v")
	cmd.Env = append(os.Environ(), "MAGPIE_UPDATE_RESTART=old")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// only for one that hangs: a busy machine takes long to start it
	hung := time.AfterFunc(2*time.Minute, func() { cmd.Process.Kill() })
	defer hung.Stop()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the restart: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "no signal lost") {
		t.Skip(out.String())
	}
	if !strings.Contains(out.String(), "without waiting for them") {
		t.Fatalf("an end that takes for ever isn't in the log:\n%s", out.String())
	}
}
