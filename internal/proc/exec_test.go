//go:build !windows

package proc

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv/deafthread"
)

// execChild is what the test binary does with MAGPIE_PROC_EXEC set
// (TestMain): it puts another program, itself as a rule, in its place.
func execChild(what string) {
	self, err := os.Executable()
	if err != nil {
		fmt.Println("error", err)
		os.Exit(1)
	}
	next := func(run func(string, []string, []string) error, what string) {
		os.Setenv("MAGPIE_PROC_EXEC", what)
		err := run(self, []string{"the-name"}, os.Environ())
		fmt.Println("error", err)
		os.Exit(1)
	}
	name, n, _ := strings.Cut(what, ":")
	switch name {
	case "go", "magpie": // after a signal Go lost, by its own exec or by Exec
		if err := deafthread.LoseSignal(); err != nil {
			fmt.Println("no signal lost:", err)
			os.Exit(0)
		}
		fmt.Println("lost, pid", os.Getpid())
		run := Exec
		if name == "go" {
			run = syscall.Exec
		}
		next(run, "ran")
	case "ran":
		fmt.Println("ran as", os.Args[0], "pid", os.Getpid())
	case "limit":
		err := Exec("/bin/sh", []string{"sh", "-c", "echo limit $(ulimit -S -n)"}, os.Environ())
		fmt.Println("error", err)
		os.Exit(1)
	case "storm": // over and over, with Go preempting and starting threads
		left, _ := strconv.Atoi(n)
		if left == 0 {
			fmt.Println("the storm is over, pid", os.Getpid())
			return
		}
		for range 2 * runtime.GOMAXPROCS(0) {
			go func() {
				for i := 0; ; i++ {
					_ = make([]byte, 1<<16)
				}
			}()
			go func() {
				runtime.LockOSThread() // ends with its thread
				time.Sleep(time.Millisecond)
			}()
		}
		go func() {
			for {
				runtime.GC()
			}
		}()
		time.Sleep(time.Duration(10+left%10) * time.Millisecond)
		next(Exec, "storm:"+strconv.Itoa(left-1))
	}
}

// execStarted runs the test binary as execChild(what), through the program
// in before when there is one, and gives its lines as they come.
func execStarted(t *testing.T, what string, before ...string) (*exec.Cmd, <-chan string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argv := append(before, self)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "MAGPIE_PROC_EXEC="+what)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	lines := make(chan string, 16)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(out); sc.Scan(); {
			lines <- sc.Text()
		}
	}()
	return cmd, lines
}

// said is the next line of a child, "" when none comes within d.
func said(lines <-chan string, d time.Duration) string {
	select {
	case l := <-lines:
		return l
	case <-time.After(d):
		return ""
	}
}

// #6244: a restart to update hung for good on a Mac, serving nothing and
// deaf to SIGTERM, once Go had sent a preemption signal macOS refused.
func TestExecAfterALostSignal(t *testing.T) {
	const hung = 2 * time.Minute // a busy machine's start is not a hang

	// Go's own exec, or what follows shows nothing
	if runtime.GOOS == "darwin" {
		cmd, lines := execStarted(t, "go")
		l := said(lines, hung)
		if strings.HasPrefix(l, "no signal lost") {
			t.Skip(l)
		}
		if !strings.HasPrefix(l, "lost, ") {
			t.Fatalf("the child said %q", l)
		}
		if l = said(lines, 3*time.Second); l != "" {
			t.Fatalf("syscall.Exec got through a lost signal (%q): either LoseSignal loses none, or Go no longer waits for it and Exec can be syscall.Exec again", l)
		}
		cmd.Process.Kill()
	}

	cmd, lines := execStarted(t, "magpie")
	if l, want := said(lines, hung), fmt.Sprint("lost, pid ", cmd.Process.Pid); l != want {
		t.Fatalf("the child said %q, want %q", l, want)
	}
	if l, want := said(lines, hung), fmt.Sprint("ran as the-name pid ", cmd.Process.Pid); l != want {
		t.Fatalf("after Exec the process said %q, want %q", l, want)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

// Go raises the open files limit as it starts. What runs in magpie's place
// gets the one magpie was started with, as from syscall.Exec: an agent
// (magpie start) with a high one can misbehave (select's 1024).
func TestExecGivesTheStartsFileLimit(t *testing.T) {
	_, lines := execStarted(t, "limit", "/bin/sh", "-c", `ulimit -S -n 300; exec "$0"`)
	if l := said(lines, 2*time.Minute); l != "limit 300" {
		t.Fatalf("the program run in the process's place said %q, want limit 300", l)
	}
}

// An Exec that fails says why and leaves the process as it was.
func TestExecFails(t *testing.T) {
	files := func() (l syscall.Rlimit) {
		if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	before := files()
	missing := filepath.Join(t.TempDir(), "missing")
	if err := Exec(missing, []string{missing}, os.Environ()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a missing program: %v", err)
	}
	if err := Exec("/bin/sh", []string{"sh", "a\x00b"}, nil); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("an argument with a NUL: %v", err)
	}
	if runtime.GOOS != "darwin" {
		return // syscall.Exec's own way there
	}
	if after := files(); after != before {
		t.Fatalf("the open files limit went from %v to %v", before, after)
	}
}

// golang/go#41702 is why Go waits before an exec: on a Mac a preemption
// signal on its way as the program is replaced can end the new one with
// SIGILL. Exec doesn't wait, so it is run over and over with those signals
// flying and threads starting. One in tens of thousands does die, so a
// second go is given. MAGPIE_EXEC_STORM asks for more execs in a row.
func TestExecUnderPreemption(t *testing.T) {
	n := 40
	if s := os.Getenv("MAGPIE_EXEC_STORM"); s != "" {
		n, _ = strconv.Atoi(s)
	}
	for try := 1; ; try++ {
		cmd, lines := execStarted(t, fmt.Sprint("storm:", n))
		l, err := said(lines, 8*time.Minute), error(nil)
		if l == fmt.Sprint("the storm is over, pid ", cmd.Process.Pid) {
			if err = cmd.Wait(); err == nil {
				return
			}
		} else {
			cmd.Process.Kill() // still there only when nothing came
			err = cmd.Wait()
		}
		if try == 2 {
			t.Fatalf("after %d execs: said %q (%v)", n, l, err)
		}
		t.Logf("said %q (%v); once more", l, err)
	}
}

// execApart are the files with one call of Go's own exec that Exec can't
// take, each with why that call can't hang. One with no such call any more
// is an error too.
var execApart = map[string]string{
	// #12118
	"internal/mcpearly/turn_unix.go": "it turns into the helper program in its init, which imports helperexe alone " +
		"(TestTurnsBeforeMagpieIsSetUp): proc would be set up first. No dispatch queue has called into Go yet, " +
		"and Go's own wait is what keeps the new program from golang/go#41702's SIGILL",
	"internal/ownmcp/ownmcp.go": "it runs in the helper program alone, built with CGO_ENABLED=0 (Makefile's HELPER), " +
		"where Exec is this same call (exec_unix.go), and which links no proc (TestSmallProgramLinksNoApp)",
	"internal/mcpnap/mcpnap_unix.go": "as ownmcp's: Wait runs in the helper program alone",
}

// Nothing in magpie but Exec takes Go's own exec, which can hang a Mac's
// process for good.
func TestNoExecBypassesExec(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	bare := regexp.MustCompile(`\b(syscall|unix)\.Exec\b`)
	seen := map[string]int{}
	defer func() {
		for f := range execApart {
			if seen[f] != 1 {
				t.Errorf("%s has %d calls of Go's own exec, not the one execApart names", f, seen[f])
			}
		}
	}()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") || path == filepath.Join(root, "internal", "proc") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if bare.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				rel, _ := filepath.Rel(root, path)
				if rel = filepath.ToSlash(rel); execApart[rel] != "" {
					seen[rel]++
					continue
				}
				t.Errorf("%s:%d: use proc.Exec: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
