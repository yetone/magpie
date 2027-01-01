//go:build darwin || linux

package mcpnap

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/yetone/magpie/internal/proc"
)

func init() { child = serveChild }

// counter is a server that numbers the lines it is sent, and stays up
// between "busy" and "free".
type counter struct {
	n    int
	busy bool
}

func (c *counter) Keep() (string, bool) { return strconv.Itoa(c.n), !c.busy }
func (c *counter) Restore(s string)     { c.n, _ = strconv.Atoi(s) }

// serveChild is the program under test: counter on stdin and stdout, a line in
// log for each time it starts.
func serveChild(log string) int {
	f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return 2
	}
	fmt.Fprintln(f, "up", os.Getenv(envOf) != "")
	f.Close()
	c := &counter{}
	r := Input(os.Stdin, func() string { return os.Getenv("MAGPIE_NAP_TEST_SMALL") }, proc.Exec, c).(*input)
	r.wait = 50 * time.Millisecond
	in := bufio.NewScanner(r)
	for in.Scan() {
		c.n++
		c.busy = in.Text() == "busy"
		fmt.Println(c.n, os.Getpid(), in.Text(), os.Getenv(envOf)+os.Getenv(envKept))
	}
	return 0
}

type running struct {
	t     *testing.T
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	log   string
	small string
}

func start(t *testing.T, small string, in func(*testing.T) (io.WriteCloser, *os.File)) *running {
	return startAs(t, small, in, func(*exec.Cmd) {})
}

func startAs(t *testing.T, small string, in func(*testing.T) (io.WriteCloser, *os.File), change func(*exec.Cmd)) *running {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := &running{t: t, log: filepath.Join(t.TempDir(), "log"), small: small}
	r.cmd = exec.Command(exe, "serve")
	r.cmd.Env = append(os.Environ(), childLog+"="+r.log, "MAGPIE_NAP_TEST_SMALL="+small)
	if in == nil {
		r.in, _ = r.cmd.StdinPipe()
	} else {
		r.in, r.cmd.Stdin = in(t)
	}
	out, _ := r.cmd.StdoutPipe()
	r.out = bufio.NewReader(out)
	change(r.cmd)
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if f, ok := r.cmd.Stdin.(*os.File); ok {
		f.Close() // the child's alone now, or its end would never come
	}
	t.Cleanup(func() { r.cmd.Process.Kill(); r.cmd.Wait() })
	return r
}

// says sends text and wants the answer to the n-th line, line.
func (r *running) says(text string, n int, line string) {
	r.t.Helper()
	io.WriteString(r.in, text)
	got, err := r.out.ReadString('\n')
	if want := fmt.Sprintln(n, r.cmd.Process.Pid, line, ""); got != want {
		r.t.Fatalf("%q answered %q (%v), want %q", text, got, err, want)
	}
}

// asleep is whether the process is the helper program now.
func (r *running) asleep() bool {
	out, _ := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(r.cmd.Process.Pid)).Output()
	exe, _ := exec.Command("ps", "-o", "ucomm=", "-p", strconv.Itoa(r.cmd.Process.Pid)).Output()
	if strings.HasPrefix(string(out), "[") {
		return false // on Linux it has no command line in the middle of an exec
	}
	if !strings.Contains(string(out), "serve") {
		r.t.Fatalf("its command line is %q", out)
	}
	return strings.HasSuffix(strings.TrimSpace(string(exe)), filepath.Base(r.small))
}

func (r *running) sleeps() {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); !r.asleep(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatal("it didn't nap")
		}
	}
}

func (r *running) staysUp() {
	r.t.Helper()
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if r.asleep() {
			r.t.Fatal("it naps")
		}
	}
}

func (r *running) starts() int {
	b, _ := os.ReadFile(r.log)
	return strings.Count(string(b), "up")
}

func smallProgram(t *testing.T) string {
	small := filepath.Join(t.TempDir(), "zzz")
	build := exec.Command("go", "build", "-o", small, "../helperexe/cmd")
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return small
}

// A server naps between two messages and goes on where it was, in the same
// process; no message is lost, cut or answered twice.
func TestNapsBetweenMessages(t *testing.T) {
	small := smallProgram(t)
	t.Run("pipe", func(t *testing.T) { napsBetweenMessages(t, start(t, small, nil)) })
	t.Run("socket", func(t *testing.T) { napsBetweenMessages(t, start(t, small, socket)) })
}

// socket is a stdin as Node and Bun give their children: one end of a pair
// of sockets, not a pipe.
func socket(t *testing.T) (io.WriteCloser, *os.File) {
	p, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	unix.CloseOnExec(p[0])
	unix.CloseOnExec(p[1])
	ours, theirs := os.NewFile(uintptr(p[0]), "ours"), os.NewFile(uintptr(p[1]), "theirs")
	t.Cleanup(func() { ours.Close() })
	return ours, theirs
}

func napsBetweenMessages(t *testing.T, r *running) {
	r.sleeps() // before the first message too
	r.says("a\n", 1, "a")
	r.sleeps()
	r.says("b\n", 2, "b")
	r.sleeps()
	before := r.starts()

	io.WriteString(r.in, "half ")
	for end := time.Now().Add(30 * time.Second); r.starts() == before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it didn't wake")
		}
	}
	r.staysUp()
	r.says("a line\n", 3, "half a line")

	r.says("busy\n", 4, "busy")
	r.staysUp()
	r.says("free\n", 5, "free")
	r.sleeps()

	io.WriteString(r.in, "x\ny\n")
	r.says("", 6, "x")
	r.says("", 7, "y")
	r.sleeps()
	before = r.starts()
	r.in.Close()
	if err := r.cmd.Wait(); err != nil {
		t.Errorf("it ended with %v", err)
	}
	if n := r.starts(); n != before {
		t.Errorf("it was started %d times to end", n-before)
	}
}

// Where there is no helper program, or it can't be run, the server stays
// the one it is.
func TestStaysWhereItCantNap(t *testing.T) {
	for _, small := range []string{"", filepath.Join(t.TempDir(), "gone")} {
		r := start(t, small, nil)
		r.says("a\n", 1, "a")
		time.Sleep(300 * time.Millisecond)
		r.says("b\n", 2, "b")
		r.in.Close()
		if err := r.cmd.Wait(); err != nil {
			t.Errorf("%q: it ended with %v", small, err)
		}
		if n := r.starts(); n != 1 {
			t.Errorf("%q: started %d times", small, n)
		}
	}
}

// Where it can't nap it tries once, not again and again for as long as
// nothing is asked.
func TestTriesToNapOnce(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	tried := 0
	in := Input(r, func() string { return "/small" }, func(path string, _, _ []string) error {
		if path != "/small" {
			t.Errorf("it turns into %q", path)
		}
		if tried++; tried == 3 {
			io.WriteString(w, "a\n")
		}
		return syscall.EPERM
	}, &counter{}).(*input)
	in.wait = time.Millisecond
	time.AfterFunc(200*time.Millisecond, func() { io.WriteString(w, "a\n") })
	if n, err := in.Read(make([]byte, 9)); n == 0 || err != nil {
		t.Fatal(n, err)
	}
	if tried != 1 {
		t.Errorf("tried %d times", tried)
	}
}

// Woken a moment after it went to sleep, a server knows what it knew, waits
// twice as long this time, and leaves no trace in the environment that the
// commands it runs get.
func TestWokenKnowsAndWaitsLonger(t *testing.T) {
	c := &counter{}
	if in := Input(os.Stdin, nil, nil, c).(*input); in.wait != quiet || c.n != 0 {
		t.Errorf("started by the agent it waits %v and knows %d", in.wait, c.n)
	}
	t.Setenv(envOf, "/magpie")
	t.Setenv(envKept, note{quiet, time.Now(), "7"}.String())
	if in := Input(os.Stdin, nil, nil, c).(*input); in.wait != 2*quiet || c.n != 7 {
		t.Errorf("woken it waits %v and knows %d", in.wait, c.n)
	}
	for _, name := range []string{envOf, envKept} {
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is still %q", name, v)
		}
	}
}

// An update can take the program away that a server napped from, as one that
// keeps each version in a folder of its own does: the next message starts it
// by the path the agent has for it.
func TestWakesWhereTheAgentStartsIt(t *testing.T) {
	old := filepath.Join(t.TempDir(), "old")
	r := startAs(t, smallProgram(t), nil, func(c *exec.Cmd) {
		if out, err := exec.Command("cp", c.Path, old).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		c.Path = old
	})
	r.says("a\n", 1, "a")
	r.sleeps()
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	r.says("b\n", 2, "b")
}
