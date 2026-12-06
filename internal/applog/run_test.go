package applog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// childEnv has the test binary, started again by an unended-run test,
// run the app's log and end as it names.
const childEnv = "MAGPIE_APPLOG_CHILD"

// TestRunChild is the child: it starts the log as the app does, then
// ends the way childEnv says. Not a test of its own.
func TestRunChild(t *testing.T) {
	how := os.Getenv(childEnv)
	if how == "" {
		t.Skip("started by the unended-run tests")
	}
	if _, err := Start("0.1.child", "app"); err != nil {
		t.Fatal(err)
	}
	if how == "second" {
		// a second launch, which Wails ends before it runs
		os.Exit(0)
	}
	Running()
	switch how {
	case "panic":
		// nothing the panic's deferred calls release may end this run:
		// they run before its trace is written, and an os.Exit then
		// would leave no trace in the log (#8846)
		go func() { panic("a panic nothing recovered") }()
		time.Sleep(time.Minute)
	case "fatal":
		// a fatal error of the runtime's, as concurrent map writes or
		// running out of memory are: no deferred function runs
		debug.SetMaxStack(1 << 20)
		var deep func(int) int
		deep = func(n int) int { return deep(n+1) + 1 }
		deep(0)
	case "maps":
		m := map[int]int{}
		for i := range 4 {
			go func() {
				for j := 0; ; j++ {
					m[j%64+i] = j
				}
			}()
		}
		time.Sleep(time.Minute)
	case "quit":
		Quitting()
		Ended("quit")
		os.Exit(0)
	case "hang-quitting":
		Quitting()
		os.Stdout.WriteString("ready\n")
		time.Sleep(time.Minute)
	case "hang":
		os.Stdout.WriteString("ready\n")
		time.Sleep(time.Minute)
	}
	os.Exit(3)
}

// runChild runs the test binary as an app run that ends as how says, and
// answers its pid once it has ended; a run that hangs is killed, as Task
// Manager would.
func runChild(t *testing.T, how string) int {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestRunChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), childEnv+"="+how)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if strings.HasPrefix(how, "hang") {
		sc := bufio.NewScanner(out)
		for sc.Scan() && !strings.Contains(sc.Text(), "ready") {
		}
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
	}
	go func() { _, _ = bufio.NewReader(out).WriteTo(discard{}) }()
	_ = cmd.Wait()
	return cmd.Process.Pid
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// A run that ended without quitting is said so by the next start, with
// how it ended as far as anything recorded it: a crash of Go's own by its
// trace's first line, a quit that never finished, and one killed from
// outside by having left nothing. A run that quit leaves no such line.
// Each is a real process, ended as the app would be (Yuanshennbon32 on X:
// magpie "quits by itself" on Windows, and app.log had nothing).
func TestUnendedRunSaidByNextStart(t *testing.T) {
	// a fatal error's reason goes to stderr alone, which the child, as an
	// app opened from its launcher, has none of: on Windows stderr is
	// pointed at the log (crash_windows.go), elsewhere the trace is named
	fatal := func(reason string) string {
		if runtime.GOOS == "windows" {
			return "it crashed: fatal error: " + reason + " (its trace is above)"
		}
		return "it crashed: a fatal error, whose reason went to stderr (its trace is above)"
	}
	for _, c := range []struct {
		how, want string
	}{
		{"panic", "it crashed: panic: a panic nothing recovered (its trace is above)"},
		{"fatal", fatal("stack overflow")},
		{"maps", fatal("concurrent map writes")},
		{"hang", "nothing of its own was recorded, so it was ended from outside"},
		{"hang-quitting", "it began to quit at"},
		{"quit", ""},
		{"second", ""},
	} {
		t.Run(c.how, func(t *testing.T) {
			t.Cleanup(Stop)
			_ = os.Remove(Path())
			pid := runChild(t, c.how)
			if _, err := Start("0.1.test", "app"); err != nil {
				t.Fatal(err)
			}
			got := read(t, Path())
			line := ""
			for l := range strings.Lines(got) {
				if strings.Contains(l, " ended without quitting") {
					line = l
				}
			}
			if c.want == "" {
				quit := strings.Contains(got, "magpie 0.1.child (pid ") && strings.Contains(got, "ended: quit")
				if line != "" || c.how == "quit" && !quit {
					t.Fatalf("a run that quit, or a second launch:\n%s", got)
				}
			} else {
				head := "magpie 0.1.child (app, pid " + itoa(pid) + ", started "
				if !strings.Contains(line, head) || !strings.Contains(line, c.want) {
					t.Fatalf("want a line with %q and %q; the log:\n%s", head, c.want, got)
				}
			}
			if _, err := os.Stat(markPath(appdir.Logs(), pid)); !os.IsNotExist(err) {
				t.Errorf("the ended run's marker is still there: %v", err)
			}
			// said once: the start after says nothing of it again
			Stop()
			if _, err := Start("0.1.test", "app"); err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(read(t, Path()), "pid "+itoa(pid)+", started"); c.want != "" && n != 1 {
				t.Errorf("said %d times, want once", n)
			}
		})
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// A marker whose process still runs (another magpie beside this one: an
// update's new process, the panel's launch) is left alone, and so is one
// whose process can't be looked into. A pid used again since by a
// process that started after the run did is the run gone.
func TestRunningMarkerLeft(t *testing.T) {
	started := time.Now().Add(-time.Hour)
	for pid, c := range map[int]struct {
		state int
		at    time.Time
		said  bool
	}{
		101: {procRuns, started.Add(-time.Second), false},
		102: {procUnknown, time.Time{}, false},
		103: {procRuns, started.Add(time.Minute), true},
		104: {procGone, time.Time{}, true},
	} {
		t.Run(itoa(pid), func(t *testing.T) {
			was, wasAt := procState, procStarted
			t.Cleanup(func() { procState, procStarted = was, wasAt })
			procState = func(int) int { return c.state }
			procStarted = func(int) (time.Time, error) { return c.at, nil }
			if got := !running(runMark{PID: pid, Started: started}); got != c.said {
				t.Errorf("gone %v, want %v", got, c.said)
			}
		})
	}
}

// The first line of a crash is found after the run's own start line, not
// before it: a crash of a run before it is that run's.
func TestCrashIn(t *testing.T) {
	log := strings.Join([]string{
		"2026/12/03 10:00:00 magpie 0.1.1 started (app, pid 7, windows/amd64); this log: x",
		"panic: an earlier run's",
		"2026/12/03 10:01:00 magpie 0.1.2 started (app, pid 8, windows/amd64); this log: x",
		"2026/12/03 10:01:01 gateway: a line",
		"Exception 0xc0000005 0x0 0x0 0x7ffb1c2d3e4f",
		"PC=0x7ffb1c2d3e4f",
		"signal arrived during external code execution",
		"",
	}, "\n")
	if got := crashIn([]byte(log), 8); got != "Exception 0xc0000005 0x0 0x0 0x7ffb1c2d3e4f" {
		t.Errorf("pid 8: %q", got)
	}
	if got := crashIn([]byte(log), 9); got != "" {
		t.Errorf("pid 9, never started here: %q", got)
	}
	// a fatal error's trace without its reason; a stack the app logged
	// is no crash
	logged := "2026/12/03 10:02:00 magpie 0.1.2 started (app, pid 10, darwin/arm64); this log: x\n" +
		"2026/12/03 10:02:01 gui: recovered: boom\ngoroutine 31 [running]:\nruntime/debug.Stack()\n\t/go/src/runtime/debug/stack.go:26 +0x5e\n"
	if got := crashIn([]byte(logged), 10); got != "" {
		t.Errorf("a logged stack: %q", got)
	}
	trace := logged + "\ngoroutine 12 [running]:\ninternal/runtime/maps.fatal({0x104ac8cdb?, 0x0?})\n"
	if got := crashIn([]byte(trace), 10); got != "a fatal error, whose reason went to stderr" {
		t.Errorf("a trace without its reason: %q", got)
	}
}

// What Windows' Application log recorded of a crash is read from
// wevtutil's own XML: testdata/application-error.xml is two real
// Application Error events of Windows 11 (26100), as `wevtutil qe
// Application /f:xml /rd:true` wrote them, the computer's name replaced.
func TestEventsOf(t *testing.T) {
	b, err := os.ReadFile("testdata/application-error.xml")
	if err != nil {
		t.Fatal(err)
	}
	want := "Windows recorded a crash: exception 0xc0000374 in ntdll.dll 10.0.26100.9974, at offset 0000000000112fc5 (Application Error)"
	if got := eventsOf(bytes.NewReader(b), 0x4b5c); got != want {
		t.Errorf("the second event's pid:\n got %q\nwant %q", got, want)
	}
	if got := eventsOf(bytes.NewReader(b), 0x4b5d); got != "" {
		t.Errorf("a pid with no event: %q", got)
	}
	if got := eventsOf(strings.NewReader("<Event><System>"), 0x4b5c); got != "" {
		t.Errorf("cut short: %q", got)
	}
}
