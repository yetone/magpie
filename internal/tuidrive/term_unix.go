//go:build darwin || linux

package tuidrive

import (
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/proc/bare"
	"golang.org/x/sys/unix"
)

// child is the agent, started in a pseudo-terminal.
type child struct{ cmd *exec.Cmd }

// EndSignals are what a driver ends on, its agent with it.
var EndSignals = []os.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP}

// Start runs the program at path with args and the environment env (its
// whole environment, TERM included) in a terminal of its own, and reads
// what it draws.
func (t *Term) Start(path string, args, env []string) error {
	m, name, err := openPTY()
	if err != nil {
		return err
	}
	tty, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return err
	}
	// wide, so a line of the agent's screen is a line
	_ = unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: Rows, Col: Cols})
	cmd := bare.Command(path, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	// its own session, the terminal its controlling one: the driver ending
	// closes the terminal, and the agent is hung up on with it
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		m.Close()
		tty.Close()
		return err
	}
	tty.Close()
	t.pty, t.cmd = m, cmd
	go func() {
		t.Ended(cmd.Wait(), false)
	}()
	go t.read()
	return nil
}

// Stop ends the agent: asked, then made to.
func (t *Term) Stop() {
	if t.cmd == nil || t.cmd.Process == nil {
		return
	}
	select {
	case <-t.exited:
		return
	default:
	}
	_ = t.cmd.Process.Signal(syscall.SIGTERM)
	if t.paused.Swap(false) {
		// a stopped agent takes the SIGTERM once it runs again
		_ = t.cmd.Process.Signal(syscall.SIGCONT)
	}
	select {
	case <-t.exited:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-t.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// Pause holds the agent stopped (on) or lets it run again (off), and
// says whether it changed. A stopped agent draws nothing, so neither it
// nor its driver spends anything: agy waiting on a call's result redraws
// a spinner, ~2% of a core for itself and ~0.6% for tui-helper, for as
// long as the result takes (an hour at most). The terminal and the
// agent's connections stay as they are; its timers fire when it runs.
func (t *Term) Pause(on bool) bool {
	if t.cmd == nil || t.cmd.Process == nil || t.paused.Load() == on {
		return false
	}
	select {
	case <-t.exited:
		return false
	default:
	}
	sig := syscall.SIGCONT
	if on {
		sig = syscall.SIGSTOP
	}
	if t.cmd.Process.Signal(sig) != nil {
		return false
	}
	t.paused.Store(on)
	return true
}

// OldConsole is whether the terminal is Windows' own pseudo console of a
// build whose ConPTY loses parts of a paste: never here.
func OldConsole() bool { return false }
