//go:build !windows

package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// came is all a caller learns of a command it ran.
type came struct {
	out, err, stderr           string
	code                       int
	exit, cut, late, not, done bool
}

func cameOf(cmd *exec.Cmd, out []byte, err error) came {
	c := came{out: string(out), done: cmd.ProcessState != nil,
		cut: errors.Is(err, context.Canceled), late: errors.Is(err, exec.ErrWaitDelay), not: errors.Is(err, os.ErrNotExist)}
	if err != nil {
		c.err = err.Error()
	}
	if e, ok := err.(*exec.ExitError); ok {
		c.exit, c.code, c.stderr = true, e.ExitCode(), string(e.Stderr)
	}
	return c
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("the disk is full") }

// ranCases are commands to run once through os/exec and once through
// RunOf, OutputOf and CombinedOutputOf. forked are the ones os/exec keeps
// on macOS too, as nothing can be started.
func ranCases(t *testing.T) []struct {
	name   string
	cmd    func() *exec.Cmd
	forked bool
} {
	dir := t.TempDir()
	// written before anything runs beside it: a child forked while it is open
	// for writing holds it, and Linux won't run it then (text file busy)
	bare := filepath.Join(dir, "bare")
	if err := os.WriteFile(bare, []byte("echo ran\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	sh := func(script string) *exec.Cmd { return Command("/bin/sh", "-c", script) }
	with := func(cmd *exec.Cmd, set func(*exec.Cmd)) *exec.Cmd { set(cmd); return cmd }
	// cut is a script whose context ends once it has made the file $1
	cut := func(script string) *exec.Cmd {
		return endsOnceReady(t, CommandContext, script)
	}
	// goOn is what a Cancel that kills nothing does: the script waits for it
	goOn := func(cmd *exec.Cmd) {
		if err := os.WriteFile(cmd.Args[len(cmd.Args)-1]+".on", nil, 0o600); err != nil {
			t.Error(err)
		}
	}
	// endsKept ends the child a script wrote the pid of beside $1
	endsKept := func(cmd *exec.Cmd) {
		t.Cleanup(func() {
			b, _ := os.ReadFile(cmd.Args[len(cmd.Args)-1] + ".pid")
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				syscall.Kill(pid, syscall.SIGKILL)
			}
		})
	}
	const waits = `echo out; : > "$1"; while [ ! -e "$1.on" ]; do sleep 0.02; done`
	// keeps leaves a child that holds stdout until the test is over, half a
	// minute at most
	const keeps = `echo out; (i=0; while [ -d "$1" ] && [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done) & `
	left := func(code string) *exec.Cmd {
		cmd := Command("/bin/sh", "-c", keeps+code, "sh", t.TempDir())
		cmd.WaitDelay = 200 * time.Millisecond
		return cmd
	}
	return []struct {
		name   string
		cmd    func() *exec.Cmd
		forked bool
	}{
		{name: "both streams and a code", cmd: func() *exec.Cmd { return sh("echo out; echo err >&2; exit 3") }},
		{name: "a program found on PATH", cmd: func() *exec.Cmd { return Command("echo", "a b", "", "c") }},
		{name: "a signal", cmd: func() *exec.Cmd { return sh("echo out; kill -TERM $$") }},
		{name: "a megabyte", cmd: func() *exec.Cmd { return sh("head -c 1000000 /dev/zero | tr '\\0' x") }},
		{name: "a long stderr", cmd: func() *exec.Cmd {
			return sh("for i in 1 2 3 4 5 6 7 8 9; do head -c 12345 /dev/zero | tr '\\0' $i; done >&2; exit 1")
		}},
		{name: "a stderr a little too long", cmd: func() *exec.Cmd { return sh("head -c 65537 /dev/zero | tr '\\0' x >&2; exit 1") }},
		{name: "a folder", cmd: func() *exec.Cmd {
			return with(sh("pwd; echo $PWD"), func(c *exec.Cmd) { c.Dir = dir })
		}},
		{name: "a folder and an environment", cmd: func() *exec.Cmd {
			return with(sh("echo $PWD $A $B; env | wc -l"), func(c *exec.Cmd) { c.Dir, c.Env = dir, []string{"A=1", "B=2", "A=3"} })
		}},
		{name: "an empty environment", cmd: func() *exec.Cmd {
			return with(Command("/usr/bin/env"), func(c *exec.Cmd) { c.Env = []string{} })
		}},
		{name: "a given stdin", cmd: func() *exec.Cmd {
			return with(sh("wc -c; [ -p /dev/stdin ] && echo pipe"), func(c *exec.Cmd) { c.Stdin = strings.NewReader(strings.Repeat("x", 1<<20)) })
		}},
		{name: "a stdin nobody reads", cmd: func() *exec.Cmd {
			return with(sh("exec true"), func(c *exec.Cmd) { c.Stdin = strings.NewReader(strings.Repeat("x", 1<<20)) })
		}},
		{name: "a stdin that fails", cmd: func() *exec.Cmd {
			return with(sh("cat"), func(c *exec.Cmd) {
				c.Stdin = io.MultiReader(strings.NewReader("some"), readFails{})
			})
		}},
		{name: "no stdin", cmd: func() *exec.Cmd { return sh("[ -c /dev/stdin ] && echo device; read x || echo ended") }},
		{name: "a file as stdin", cmd: func() *exec.Cmd {
			return with(sh("cat"), func(c *exec.Cmd) {
				p := filepath.Join(dir, "in")
				if err := os.WriteFile(p, []byte("from a file"), 0o600); err != nil {
					t.Fatal(err)
				}
				f, err := os.Open(p)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { f.Close() })
				c.Stdin = f
			})
		}},
		{name: "stopped by its context", cmd: func() *exec.Cmd { return cut(`echo out; : > "$1"; exec sleep 30`) }},
		{name: "ended after its context, well", cmd: func() *exec.Cmd {
			return with(cut(`trap 'exit 0' TERM; echo out; : > "$1"; i=0; while [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done; exit 5`), func(c *exec.Cmd) {
				c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) }
				c.WaitDelay = 20 * time.Second
			})
		}},
		{name: "a Cancel that fails", cmd: func() *exec.Cmd {
			return with(cut(waits), func(c *exec.Cmd) {
				c.Cancel = func() error { goOn(c); return errors.New("not now") }
				c.WaitDelay = 20 * time.Second
			})
		}},
		{name: "a Cancel for one that is done", cmd: func() *exec.Cmd {
			return with(cut(waits), func(c *exec.Cmd) {
				c.Cancel = func() error { goOn(c); return os.ErrProcessDone }
				c.WaitDelay = 20 * time.Second
			})
		}},
		{name: "killed WaitDelay after a Cancel it ignored", cmd: func() *exec.Cmd {
			return with(cut(`trap '' TERM; echo out; : > "$1"; i=0; while [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done`), func(c *exec.Cmd) {
				c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) }
				c.WaitDelay = 300 * time.Millisecond
			})
		}},
		{name: "killed so, and a child keeps its stdout", cmd: func() *exec.Cmd {
			return with(cut(`trap '' TERM; sleep 120 & echo out; echo $! > "$1.pid"; : > "$1"; wait`), func(c *exec.Cmd) {
				c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) }
				c.WaitDelay = 300 * time.Millisecond
				endsKept(c)
			})
		}},
		{name: "a child that keeps its stdout", cmd: func() *exec.Cmd { return left("exit 0") }},
		{name: "a child that keeps it, and a code", cmd: func() *exec.Cmd { return left("exit 4") }},
		{name: "a child that keeps it past its context", cmd: func() *exec.Cmd {
			return with(cut(`sleep 120 & echo out; echo $! > "$1.pid"; : > "$1"; wait`), func(c *exec.Cmd) {
				c.WaitDelay = 200 * time.Millisecond
				endsKept(c)
			})
		}},
		{name: "a session of its own", cmd: func() *exec.Cmd {
			return with(sh("[ $(ps -o pgid= -p $$) = $$ ] && echo leads || echo follows"), ownGroup)
		}},
		{name: "the group it is in", cmd: func() *exec.Cmd {
			return sh("[ $(ps -o pgid= -p $$) = $$ ] && echo leads || echo follows")
		}},
		{name: "no such program", forked: true, cmd: func() *exec.Cmd { return Command(filepath.Join(dir, "nothing"), "x") }},
		{name: "no such command", forked: true, cmd: func() *exec.Cmd { return Command("magpie-no-such-command") }},
		{name: "no such folder", forked: true, cmd: func() *exec.Cmd {
			return with(sh("pwd"), func(c *exec.Cmd) { c.Dir = filepath.Join(dir, "nowhere") })
		}},
		{name: "a file that can't be run", forked: true, cmd: func() *exec.Cmd {
			p := filepath.Join(dir, "plain")
			if err := os.WriteFile(p, []byte("text"), 0o600); err != nil {
				t.Fatal(err)
			}
			return &exec.Cmd{Path: p, Args: []string{p}}
		}},
		{name: "a context that is over", forked: true, cmd: func() *exec.Cmd {
			ctx, stop := context.WithCancel(context.Background())
			stop()
			return CommandContext(ctx, "/bin/echo", "x")
		}},
		{name: "a NUL byte", forked: true, cmd: func() *exec.Cmd { return Command("/bin/echo", "a\x00b") }},
		{name: "a script with no first line", forked: true, cmd: func() *exec.Cmd { return Command(bare) }},
	}
}

// endsOnceReady is a shell script run with the path of a file, $1, and a
// context that ends once the script has made it.
func endsOnceReady(t *testing.T, command func(context.Context, string, ...string) *exec.Cmd, script string) *exec.Cmd {
	ready := filepath.Join(t.TempDir(), "ready")
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go func() {
		defer stop()
		for ctx.Err() == nil {
			if _, err := os.Stat(ready); err == nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return command(ctx, "/bin/sh", "-c", script, "sh", ready)
}

type readFails struct{}

func (readFails) Read([]byte) (int, error) { return 0, errors.New("the read failed") }

// A command comes to the same through RunOf, OutputOf and CombinedOutputOf
// as through os/exec: what it said, how it ended, and the words of the
// error.
func TestRunOfAsOSExec(t *testing.T) {
	runs := []struct {
		name     string
		old, new func(*exec.Cmd) ([]byte, error)
	}{
		{"Output", (*exec.Cmd).Output, OutputOf},
		{"CombinedOutput", (*exec.Cmd).CombinedOutput, CombinedOutputOf},
		{"Run", func(c *exec.Cmd) ([]byte, error) { return nil, c.Run() }, func(c *exec.Cmd) ([]byte, error) { return nil, RunOf(c) }},
		{"Run to files", func(c *exec.Cmd) ([]byte, error) { return toFiles(t, c, (*exec.Cmd).Run) }, func(c *exec.Cmd) ([]byte, error) { return toFiles(t, c, RunOf) }},
	}
	for _, c := range ranCases(t) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, r := range runs {
				old, now := c.cmd(), c.cmd()
				out, err := r.old(old)
				want := cameOf(old, out, err)
				start := time.Now()
				out, err = r.new(now)
				got := cameOf(now, out, err)
				if got != want {
					t.Errorf("%s: %s\nas os/exec has it: %s", r.name, clipped(got), clipped(want))
				}
				// nothing here takes a second; what is left running would two minutes
				if took := time.Since(start); took > time.Minute {
					t.Errorf("%s took %v", r.name, took)
				}
			}
		})
	}
}

// A writer that fails is the error; a command that goes on writing isn't
// left at it.
func TestRunOfToAWriterThatFails(t *testing.T) {
	for _, said := range []string{"echo out", "exec yes"} {
		old, now := Command("/bin/sh", "-c", said), Command("/bin/sh", "-c", said)
		old.Stdout, now.Stdout = failingWriter{}, failingWriter{}
		want := cameOf(old, nil, old.Run())
		if got := cameOf(now, nil, RunOf(now)); got != want || got.err == "" {
			t.Errorf("%s: %+v\nas os/exec has it: %+v", said, got, want)
		}
	}
}

func clipped(c came) string {
	s := fmt.Sprintf("%+v", c)
	if len(s) > 600 {
		s = s[:400] + " … " + s[len(s)-200:]
	}
	return s
}

// toFiles runs cmd with files as its stdout and stderr, and is what they
// hold after.
func toFiles(t *testing.T, cmd *exec.Cmd, run func(*exec.Cmd) error) ([]byte, error) {
	var both []byte
	files := [2]*os.File{}
	for i := range files {
		f, err := os.CreateTemp(t.TempDir(), "said")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		files[i] = f
	}
	cmd.Stdout, cmd.Stderr = files[0], files[1]
	err := run(cmd)
	for _, f := range files {
		b, readErr := os.ReadFile(f.Name())
		if readErr != nil {
			t.Fatal(readErr)
		}
		both = append(append(both, b...), '|')
	}
	return both, err
}

// A command that has run, or has where its output goes already, is refused
// in os/exec's words.
func TestRunOfRefusesAsOSExec(t *testing.T) {
	twice := func(run func(*exec.Cmd) error) error {
		cmd := Command("/bin/echo", "x")
		if err := run(cmd); err != nil {
			t.Fatal(err)
		}
		return run(cmd)
	}
	if err, want := twice(RunOf), twice((*exec.Cmd).Run); err == nil || err.Error() != want.Error() {
		t.Errorf("a command that ran: %v, os/exec says %v", err, want)
	}
	var b bytes.Buffer
	for name, run := range map[string][2]func(*exec.Cmd) ([]byte, error){
		"Output": {OutputOf, (*exec.Cmd).Output}, "CombinedOutput": {CombinedOutputOf, (*exec.Cmd).CombinedOutput}} {
		one, two := Command("/bin/echo", "x"), Command("/bin/echo", "x")
		one.Stdout, two.Stdout = &b, &b
		_, err := run[0](one)
		if _, want := run[1](two); err == nil || err.Error() != want.Error() {
			t.Errorf("%s with a stdout: %v, os/exec says %v", name, err, want)
		}
	}
}

// A probe that is ended takes what it started with it (#1278), run through
// OutputOf too.
func TestOutputOfEndsAProbesGroup(t *testing.T) {
	cmd := endsOnceReady(t, ProbeContext, `sleep 60 & echo $!; : > "$1"; wait`)
	out, err := OutputOf(cmd)
	if err == nil {
		t.Fatalf("a probe that was ended came to no error, %q", out)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("output %q", out)
	}
	for end := time.Now().Add(10 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("what the probe started runs on")
		}
	}
}

// Many at once each get their own output.
func TestOutputOfAtOnce(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for j := range 5 {
				want := fmt.Sprint(i, "-", j)
				cmd := Command("/bin/cat")
				cmd.Stdin = strings.NewReader(want)
				if out, err := OutputOf(cmd); err != nil || string(out) != want {
					t.Errorf("%q, %v, want %q", out, err, want)
				}
			}
		})
	}
	wg.Wait()
}
