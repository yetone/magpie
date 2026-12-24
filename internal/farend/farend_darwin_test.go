//go:build darwin && cgo

package farend

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// seen is what a process told who is at the other end of its stdin.
type seen struct {
	Far Far
	Err string
}

// As a child, the test's binary is either the process that wants to know who
// is at the other end of its stdin, or one that was given an end.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "who":
			var s seen
			far, err := Check(0, os.Args[2])
			if s.Far = far; err != nil {
				s.Err = err.Error()
			}
			json.NewEncoder(os.Stdout).Encode(s)
			os.Exit(0)
		case "given":
			fmt.Println("mine") // on its stdin, which its stdout is as well
			io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}
	}
	testenv.Main(m)
}

// itself is the requirement that this very binary meets, and nothing else.
func itself(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/bin/codesign", "-d", "-vvv", exe).CombinedOutput()
	m := regexp.MustCompile(`(?m)^CDHash=([0-9a-f]{40})$`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no signature to ask for: %v\n%s", err, out)
	}
	return `cdhash H"` + string(m[1]) + `"`
}

func read(t *testing.T, out []byte, err error) (s seen) {
	t.Helper()
	if err != nil || json.Unmarshal(out, &s) != nil {
		t.Fatalf("%v, %q", err, out)
	}
	return s
}

// who has a child say who is at the other end of theirs.
func who(t *testing.T, theirs *os.File, want string) seen {
	t.Helper()
	exe, _ := os.Executable()
	c := exec.Command(exe, "who", want)
	c.Stdin, c.Stderr = theirs, os.Stderr
	out, err := c.Output()
	return read(t, out, err)
}

func pair(t *testing.T) (ours, theirs *os.File) {
	t.Helper()
	ours, theirs, err := Pair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ours.Close(); theirs.Close() })
	return ours, theirs
}

func TestThePairThisProcessMade(t *testing.T) {
	_, theirs := pair(t)
	got := who(t, theirs, itself(t))
	if got.Err != "" || got.Far.PID != os.Getpid() {
		t.Fatalf("%+v; want pid %d", got, os.Getpid())
	}
	exe, _ := os.Executable()
	a, _ := os.Stat(got.Far.Path)
	b, _ := os.Stat(exe)
	if !os.SameFile(a, b) {
		t.Errorf("runs %s, want %s", got.Far.Path, exe)
	}
	if got.Far.Hardened {
		t.Error("a test's binary, which anybody can put code into, is said to be hardened")
	}
	if got := who(t, theirs, `cdhash H"`+strings.Repeat("0", 40)+`"`); !strings.HasPrefix(got.Err, ErrNotIt.Error()) {
		t.Errorf("asked for another program: %+v", got)
	}
	if got := who(t, theirs, `this is no requirement`); got.Err == "" {
		t.Error("a requirement that can't be read let it in")
	}
}

// The right program, started by somebody who made the pair and gave it the
// other end: what it writes there isn't for this side to act on.
func TestAnEndHandedOver(t *testing.T) {
	ours, theirs := pair(t)
	// a file of its own in the child, as a program that isn't Go would pass it
	exe, _ := os.Executable()
	c := exec.Command(exe, "given")
	c.Stdin, c.Stdout, c.Stderr = ours, ours, os.Stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	ours.Close()
	b := make([]byte, len("mine\n"))
	if _, err := io.ReadFull(theirs, b); err != nil || string(b) != "mine\n" {
		t.Fatalf("%q, %v", b, err)
	}
	if got := who(t, theirs, itself(t)); got.Err != ErrHandedOver.Error() || got.Far.PID != c.Process.Pid {
		t.Fatalf("%+v; want %q of pid %d", got, ErrHandedOver, c.Process.Pid)
	}
}

// The right program again, which dialled an address, or answered at one, and
// doesn't know who has the other end now.
func TestAConnectionToAnAddress(t *testing.T) {
	dir, err := os.MkdirTemp("", "fe") // short: a socket's path has 104 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "s"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	dialled, err := net.DialUnix("unix", nil, l.Addr().(*net.UnixAddr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dialled.Close() })
	accepted, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { accepted.Close() })
	for name, c := range map[string]*net.UnixConn{"it dialled": accepted, "it answered": dialled} {
		f, err := c.File()
		if err != nil {
			t.Fatal(err)
		}
		if got := who(t, f, itself(t)); got.Err != ErrByAddress.Error() {
			t.Errorf("%s: %+v; want %q", name, got, ErrByAddress)
		}
		f.Close()
	}
}

func TestAnotherProgram(t *testing.T) {
	exe, _ := os.Executable()
	c := exec.Command("/usr/bin/perl", "-MSocket", "-e", `
		socketpair(my $ours, my $theirs, AF_UNIX, SOCK_STREAM, PF_UNSPEC) or die $!;
		my $pid = fork;
		if (!$pid) { open(STDIN, "<&", $theirs) or die $!; exec @ARGV or die $! }
		close $theirs;
		waitpid $pid, 0;`, exe, "who", itself(t))
	c.Stderr = os.Stderr
	out, err := c.Output()
	if got := read(t, out, err); !strings.HasPrefix(got.Err, ErrNotIt.Error()) || got.Far.PID == 0 {
		t.Fatalf("%+v; want %q", got, ErrNotIt)
	}
}

func TestNobody(t *testing.T) {
	ours, theirs := pair(t)
	if _, err := Check(int(theirs.Fd()), itself(t)); err != ErrNobody {
		t.Errorf("this process at both ends: %v", err)
	}
	ours.Close()
	if got := who(t, theirs, itself(t)); got.Err != ErrNobody.Error() {
		t.Errorf("the other end closed: %+v", got)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if got := who(t, r, itself(t)); got.Err != ErrNobody.Error() {
		t.Errorf("a pipe: %+v", got)
	}
}
