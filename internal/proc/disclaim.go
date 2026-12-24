package proc

import (
	"context"
	"os"
	"os/exec"
)

// On macOS, a privacy prompt (Desktop, Documents, Downloads, a removable
// volume…) names the process responsible for the one asking, and a child
// is the responsibility of whoever started it, down through every process
// it starts in turn. So a long-lived process magpie starts for an agent —
// Codex's app-server daemon, which every codex run in a terminal attaches
// to and works in the folder it was run in — asks in magpie's name: the
// first `codex` in ~/Desktop had macOS say magpie wants the Desktop
// folder (reformed9448 on Discord). CombinedOutputOwn starts such a
// command as its own responsible process instead, as a terminal's would
// be asked about under the terminal's name rather than magpie's.

// CombinedOutputOwn runs cmd, as made by Command or CommandContext with
// ctx, to its end and returns its output, stdout and stderr together, as
// cmd.CombinedOutput does; stdin is the null device. On macOS (built with
// cgo) the command, and what it starts, answer for themselves to macOS's
// privacy prompts rather than to magpie. Elsewhere it is
// cmd.CombinedOutput.
func CombinedOutputOwn(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	return combinedOutputOwn(ctx, cmd)
}

// StartOwn starts cmd, as made by Command, as its own responsible process:
// it has the grants its own program was given, and none of magpie's. s is
// its stdin and its stdout; what it writes to stderr is dropped. It is given
// no other file, and isn't started at all where it can't be made to answer
// for itself. Its Env is as cmd has it; the caller waits for the process.
func StartOwn(cmd *exec.Cmd, s *os.File) (*os.Process, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	return startOwn(cmd, s)
}

// ChildrenAnswerToStarter reports whether a child started the plain way
// answers to macOS's privacy prompts for the same process this one does,
// as one started from a terminal or an app does. A process with no
// responsible one to pass on (started under nohup from an ssh session
// that has since ended) has every process it starts answer for itself,
// so there a child's answer says nothing about how it was started (#4795).
// Always false where Responsible can't tell.
func ChildrenAnswerToStarter() bool {
	self := Responsible(os.Getpid())
	if self == 0 {
		return false
	}
	cmd := Command("/bin/sleep", "30")
	if cmd.Start() != nil {
		return false
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	return Responsible(cmd.Process.Pid) == self
}

// AnswersForItself reports whether macOS holds this process responsible for
// itself, so that a grant it uses is one given to its own program: an app
// opened from the Finder, or anything one has macOS open. A child started
// the plain way answers to its starter, and has only what that was given.
// True as well where Responsible can't tell.
func AnswersForItself() bool {
	r := Responsible(os.Getpid())
	return r == 0 || r == os.Getpid()
}
