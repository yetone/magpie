package applog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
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
	case "nil":
		// a fault: the signal it came from is written after the reason
		var p *[4]int
		go func() { p[len(os.Args)%4]++ }()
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
	in := ", in github.com/yetone/magpie/internal/applog."
	fatal := func(reason string) string {
		if runtime.GOOS == "windows" {
			return "it crashed: fatal error: " + reason + in
		}
		return "it crashed: a fatal error, whose reason went to stderr" + in
	}
	for _, c := range []struct {
		how, want string
	}{
		{"panic", "it crashed: panic: a panic nothing recovered" + in + "TestRunChild.func"},
		{"nil", "it crashed: panic: runtime error: invalid memory address or nil pointer dereference [signal "},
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
			saying.Wait()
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
				crash := strings.HasPrefix(c.want, "it crashed: ")
				if !strings.Contains(line, head) || !strings.Contains(line, c.want) ||
					crash && !regexp.MustCompile(`, in \S+/internal/applog\.\S+ \(run_test\.go:\d+\) \(its trace is above\)`).MatchString(line) {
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
			saying.Wait()
			if n := strings.Count(read(t, Path()), "pid "+itoa(pid)+", started"); c.want != "" && n != 1 {
				t.Errorf("said %d times, want once", n)
			}
		})
	}
}

// What the system recorded of a run's end takes a child process to ask
// (wevtutil on Windows, 0.1 s and up to 5), and the app's window waited
// for it at every start after a crash or a kill. The start goes on without
// the answer and knows of the crash itself at once; the line comes with
// the answer, once, though another magpie started meanwhile asks too.
func TestStartDoesNotWaitForTheSystemsRecord(t *testing.T) {
	dir := t.TempDir()
	logPath := dir + "/magpie.log"
	if err := os.WriteFile(logPath, []byte("2026/12/31 10:00:00 magpie 0.1.1 started (app, pid 8, windows/amd64); this log: x\npanic: in pii/guard/levelzero\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := markPath(dir, 8)
	if err := os.WriteFile(marker, []byte(`{"pid":8,"version":"0.1.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	answer := make(chan struct{})
	give := sync.OnceFunc(func() { close(answer) })
	wasOut, wasState, wasRecord, wasCrashed := log.Writer(), procState, endRecord, crashed
	t.Cleanup(func() {
		give()
		saying.Wait()
		log.SetOutput(wasOut)
		procState, endRecord, crashed = wasState, wasRecord, wasCrashed
	})
	log.SetOutput(&out)
	procState = func(int) int { return procGone }
	endRecord = func(runMark) string { <-answer; return "Windows recorded a crash: x" }
	crashed = nil

	started := make(chan struct{})
	go func() {
		unendedRuns(dir, logPath, 9)
		unendedRuns(dir, logPath, 10)
		close(started)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		give()
		<-started
		t.Fatal("the start waited for what the system recorded")
	}
	if !CrashedIn("pii/guard/levelzero") {
		t.Error("the crash isn't known before the answer")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the marker went before its line was written: %v", err)
	}
	give()
	saying.Wait()
	want := "ended without quitting: it crashed: panic: in pii/guard/levelzero (its trace is above); Windows recorded a crash: x"
	if n := strings.Count(out.String(), want); n != 1 {
		t.Errorf("said %d times, want once with the answer:\n%s", n, out.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("the marker is still there: %v", err)
	}
	if _, err := os.Stat(marker + saidSuffix); !os.IsNotExist(err) {
		t.Errorf("its .said is still there: %v", err)
	}
}

// A .said is there only while a start says its marker's line (#12148).
// One a start ended holding is left alone for a minute, as another start
// may be saying it now, then goes, and the start after says the line;
// so does one whose marker went too.
func TestSaidLeftByAnEndedStart(t *testing.T) {
	dir := t.TempDir()
	logPath := dir + "/magpie.log"
	if err := os.WriteFile(logPath, []byte("2026/12/31 10:00:00 magpie 0.1.1 started (app, pid 8, windows/amd64); this log: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := markPath(dir, 8)
	if err := os.WriteFile(marker, []byte(`{"pid":8,"version":"0.1.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	said := marker + saidSuffix
	if err := os.WriteFile(said, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	wasOut, wasState, wasRecord, wasCrashed := log.Writer(), procState, endRecord, crashed
	t.Cleanup(func() {
		saying.Wait()
		log.SetOutput(wasOut)
		procState, endRecord, crashed = wasState, wasRecord, wasCrashed
	})
	log.SetOutput(&out)
	procState = func(int) int { return procGone }
	endRecord = func(runMark) string { return "" }
	crashed = nil
	lines := func() int { return strings.Count(out.String(), "(pid 8) ended without quitting") }

	unendedRuns(dir, logPath, 9)
	saying.Wait()
	if n := lines(); n != 0 {
		t.Fatalf("said %d times while another start may be saying it:\n%s", n, out.String())
	}
	if _, err := os.Stat(said); err != nil {
		t.Fatalf("a fresh .said went: %v", err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(said, old, old); err != nil {
		t.Fatal(err)
	}
	unendedRuns(dir, logPath, 10)
	saying.Wait()
	if _, err := os.Stat(said); !os.IsNotExist(err) {
		t.Fatalf("a .said two minutes old is still there: %v", err)
	}
	unendedRuns(dir, logPath, 11)
	saying.Wait()
	if n := lines(); n != 1 {
		t.Errorf("said %d times, want once by the start after:\n%s", n, out.String())
	}
	for _, p := range []string{marker, said} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", p, err)
		}
	}

	// one whose start ended after removing the marker: no marker brings
	// a start to it, so it goes a minute after it was made
	orphan, fresh := markPath(dir, 7)+saidSuffix, markPath(dir, 6)+saidSuffix
	for _, p := range []string{orphan, fresh} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(orphan, old, old); err != nil {
		t.Fatal(err)
	}
	unendedRuns(dir, logPath, 12)
	saying.Wait()
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Errorf("a .said two minutes old with no marker is still there: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a fresh .said with no marker went (its start may be ending): %v", err)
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

// The line says which crash it was: Go's first line is "fatal error:
// fault" for a bad address and for a page of magpie.exe Windows couldn't
// read alike, and the signal and the frame that tell them apart are
// thousands of lines above the next start's line (infiniter on Discord
// sent the log's last 200, which hold neither). The trace is as
// runtime.sigpanic and dopanic_m write it in Go 1.26.
func TestCrashWhere(t *testing.T) {
	start := "2026/12/03 10:02:00 magpie 0.1.2 started (app, pid 10, windows/amd64); this log: x\n"
	logged := "2026/12/03 10:02:01 gui: recovered: boom\ngoroutine 31 [running]:\nruntime/debug.Stack()\n\t/go/src/runtime/debug/stack.go:26 +0x5e\n" +
		"github.com/yetone/magpie/internal/gui.logged()\n\t/src/internal/gui/logged.go:3 +0x1\n\n"
	signal := "[signal 0xc0000006 code=0x8 addr=0x7ff76a4d0be8 pc=0x7ff768e1f0c2]"
	trace := "\ngoroutine 12 gp=0xc000102380 m=7 mp=0xc000100008 [running]:\n" +
		"runtime.throw({0x7ff7694b2c1e?, 0x0?})\n\tC:/go/src/runtime/panic.go:1229 +0x4d fp=0xc0 sp=0xc0 pc=0x7f\n" +
		"runtime.sigpanic()\n\tC:/go/src/runtime/signal_windows.go:406 +0xd0 fp=0xc0 sp=0xc0 pc=0x7f\n" +
		"github.com/yetone/magpie/internal/gui.(*host).watchAlerts.func2({0x7ff76af0d110?, 0x56d76bba140?})\n\tC:/src/internal/gui/alerts.go:88 +0x1f fp=0xc0 sp=0xc0 pc=0x7f\n" +
		"created by github.com/yetone/magpie/internal/gui.(*host).watchAlerts in goroutine 1\n\tC:/src/internal/gui/alerts.go:80 +0x1f\n\n" +
		"goroutine 1 [select]:\ngithub.com/yetone/magpie/internal/gui.Run()\n\tC:/src/internal/gui/run.go:1 +0x1\n"
	in := ", in github.com/yetone/magpie/internal/gui.(*host).watchAlerts.func2 (alerts.go:88)"
	idle := "\ngoroutine 12 [running]:\nruntime.throw({0x1?, 0x0?})\n\t/go/src/runtime/panic.go:1229 +0x4d\n" +
		"created by github.com/yetone/magpie/internal/gui.Run in goroutine 1\n\t/src/internal/gui/run.go:9 +0x1\n"
	for _, c := range []struct{ name, log, want string }{
		{"a fault", "unexpected fault address 0x7ff76a4d0be8\nfatal error: fault\n" + signal + "\n" + trace, " " + signal + in},
		{"a stack logged before it", logged + "fatal error: fault\n" + signal + "\n" + trace, " " + signal + in},
		{"its reason went to stderr", logged + signal + "\n" + trace, " " + signal + in},
		{"a panic has no signal", "panic: boom\n" + trace, in},
		{"only the runtime's frames", "fatal error: fault\n" + signal + "\n" + idle, " " + signal},
		{"cut off after its signal", "fatal error: fault\n" + signal + "\n", " " + signal},
		{"cut off after its first line", "panic: boom", ""},
	} {
		if got := crashWhere([]byte(start+c.log), 10); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if got := crashWhere([]byte(start+"fatal error: fault\n"+signal+"\n"+trace), 11); got != "" {
		t.Errorf("another run's crash: %q", got)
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

// A run found crashed is asked about by what its trace went through
// (#9335: a fault in Level Zero's driver, from its GC cleanup), and only
// its own trace: not the run before it, nor the one after.
func TestCrashedIn(t *testing.T) {
	dir := t.TempDir()
	logPath := dir + "/magpie.log"
	trace := strings.Join([]string{
		"2026/12/03 10:00:00 magpie 0.1.1 started (app, pid 7, windows/amd64); this log: x",
		"panic: an earlier run's, in pii/guard/coreml",
		"2026/12/03 10:01:00 magpie 0.1.5866 started (app, pid 8, windows/amd64); this log: x",
		"Exception 0xc0000005 0x0 0xffffffffffffffff 0x7ffb0776031e",
		"PC=0x7ffb0776031e",
		"signal arrived during external code execution",
		"",
		"runtime.cgocall(0x7ff6d9b3c2a0, 0xc000a3f1c8)",
		"syscall.SyscallN(0x7ffb07712345, {0xc000a3f2a8, 0x1, 0x1})",
		"github.com/yetone/magpie/internal/pii/guard/levelzero.zeCall(0x7ffb07712345, {0xc000a3f2a8, 0x1, 0x1})",
		"\tD:/a/magpie/magpie/internal/pii/guard/levelzero/levelzero_windows.go:35 +0x52",
		"github.com/yetone/magpie/internal/pii/guard/levelzero.handles.close({0x1, 0x2, 0x40000006, 0x4})",
		"\tD:/a/magpie/magpie/internal/pii/guard/levelzero/levelzero_ze.go:563 +0x8d",
		"runtime.callCleanup",
		"2026/12/03 12:00:00 magpie 0.1.5867 started (app, pid 9, windows/amd64); this log: x",
		"2026/12/03 12:00:01 gateway: a line naming internal/redact",
		"",
	}, "\n")
	if err := os.WriteFile(logPath, []byte(trace), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int{7, 8} {
		if err := os.WriteFile(markPath(dir, pid), []byte(`{"pid":`+itoa(pid)+`}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	was, wasCrashed := procState, crashed
	t.Cleanup(func() { procState, crashed = was, wasCrashed })
	procState = func(pid int) int {
		if pid == 7 {
			return procRuns // another magpie beside this one
		}
		return procGone
	}
	crashed = nil
	unendedRuns(dir, logPath, 9)
	saying.Wait()
	if !CrashedIn("pii/guard/levelzero") {
		t.Errorf("the levelzero crash isn't found: %q", crashed)
	}
	for _, other := range []string{"pii/guard/coreml", "internal/redact"} {
		if CrashedIn(other) {
			t.Errorf("CrashedIn(%q): another run's line counted", other)
		}
	}

	// a run that ended without a crash is no crash in anything
	crashed = nil
	quiet := "2026/12/03 10:01:00 magpie 0.1.5866 started (app, pid 8, windows/amd64); this log: x\n" +
		"2026/12/03 10:01:01 pii: guard at internal/pii/guard/levelzero loaded\n"
	if err := os.WriteFile(logPath, []byte(quiet), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(markPath(dir, 8), []byte(`{"pid":8}`), 0o644); err != nil {
		t.Fatal(err)
	}
	unendedRuns(dir, logPath, 9)
	saying.Wait()
	if CrashedIn("pii/guard/levelzero") {
		t.Errorf("a run with no crash counted: %q", crashed)
	}
}
