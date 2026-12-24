package awake

import (
	"os/exec"
	"syscall"

	"github.com/yetone/magpie/internal/presence"
	"github.com/yetone/magpie/internal/proc"
)

// watchPresence tells who is at the computer; a test stands in for it.
var watchPresence = presence.Watch

// takeHold holds idle off for as long as it is asked to, and sleep while
// nobody is at the computer. The idle inhibitor is all logind has for the
// display as well, so display asks for nothing more: whether the screen
// stays on is the desktop's to say.
//
// Only the one against sleep stops a desktop's own timer: GNOME and dms
// suspend by asking logind, as the power key does, and KDE looks for it
// first. logind's block-weak would let the power key by, and every such
// timer with it: both are the same call from the same user.
func takeHold(display bool) (func(), error) {
	path, err := exec.LookPath("systemd-inhibit")
	if err != nil {
		return nil, err
	}
	idle, err := inhibit(path, "idle")
	if err != nil {
		return nil, err
	}
	sleep, err := whileAway(func() (func(), error) { return inhibit(path, "sleep") }, watchPresence)
	if err != nil {
		idle()
		return nil, err
	}
	return func() {
		sleep()
		idle()
	}, nil
}

// inhibit runs systemd-inhibit holding what off around a sleep that never
// ends; the inhibitor goes with the process, which goes with magpie
// (Pdeathsig) should magpie end without letting go.
func inhibit(path, what string) (func(), error) {
	cmd := proc.Command(path, "--what="+what, "--who=magpie", "--why=Agents are working through magpie", "--mode=block", "sleep", "infinity")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	return holdHelper(cmd, func() error { return cmd.Process.Signal(syscall.SIGTERM) })
}
