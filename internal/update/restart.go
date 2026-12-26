package update

import (
	"log"
	"os"
	"time"
)

// How long Restart waits for what this magpie started to end, longer than
// a plugin host renewing a sign-in is given (plugin.StopRenewing), and
// then for the new version to be started, which macOS may check on its
// first run. Vars for the tests.
var (
	restartEnds   = time.Minute
	restartStarts = 3 * time.Minute
	restartInto   = Reexec
	restartExit   = os.Exit
)

// Restart runs exe in this process's place (Reexec) after end, which ends
// what this one started. By now nothing is served, so a restart that can't
// go on must not wait in silence for good (#6244): an end that takes too
// long is left behind, and a new version that doesn't start ends this
// process with an error in the log, for the service manager or the user to
// start it again. An error means the new version isn't running.
func Restart(exe string, args, env []string, end func()) error {
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		end()
	}()
	late := time.NewTimer(restartEnds)
	defer late.Stop()
	select {
	case <-ended:
	case <-late.C:
		log.Printf("update: the plugins haven't ended after %s; restarting into %s without waiting for them", restartEnds, exe)
	}
	stuck := time.AfterFunc(restartStarts, func() {
		log.Printf("update: %s hasn't started after %s; ending, so magpie can be started again", exe, restartStarts)
		restartExit(1)
	})
	defer stuck.Stop()
	return restartInto(exe, args, env)
}
