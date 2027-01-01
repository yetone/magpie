package applog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// A run that ended without a word in the log. A panic or a fatal error of
// Go's own is in app.log (SetCrashOutput), but a magpie ended from outside
// (Task Manager, an installer, Windows shutting down or ending an app that
// stopped answering) or crashed in a system library (WebView2's, a
// driver's) left nothing: the log stopped mid-run and the next start began
// below it, and a user whose magpie "quits by itself" (Yuanshennbon32 on
// X, 0.1.5471 on Windows 11) had nothing to send. Each run of the app
// keeps a marker beside the log while it runs (app.<pid>.run, from
// Running), which a quit removes; the next start that finds one whose process is gone says
// so in the log, with what is known of how it ended.

// runMark is what a running app's marker holds.
type runMark struct {
	PID      int       `json:"pid"`
	Version  string    `json:"version"`
	How      string    `json:"how"`
	Started  time.Time `json:"started"`
	Quitting time.Time `json:"quitting,omitzero"`

	dir string // the folder it is kept in
}

const (
	markPrefix = "app."
	markSuffix = ".run"
	saidSuffix = ".said" // beside a marker while its line is said (sayOnce)
)

// markPath is where pid's marker is, in dir.
func markPath(dir string, pid int) string {
	return filepath.Join(dir, markPrefix+strconv.Itoa(pid)+markSuffix)
}

// next is the run Start began, which Running marks; mine is this
// process's marker, nil when it keeps none; ended is set once its end was
// logged.
var (
	mineMu sync.Mutex
	next   runMark
	mine   *runMark
	ended  bool
)

// Running marks this run as the app's, once it is the one that runs: a
// second launch hands its arguments to the running app and exits inside
// Wails (os.Exit, no quit), so a marker written before would read as a
// run that ended without quitting.
func Running() {
	mineMu.Lock()
	m := next
	mineMu.Unlock()
	if m.PID == 0 {
		return
	}
	markRun(m.dir, m)
}

// markRun writes this run's marker in dir.
func markRun(dir string, m runMark) {
	m.dir = dir
	b, _ := json.Marshal(m)
	if err := edit.WriteAtomic(markPath(dir, m.PID), b); err != nil {
		log.Println("log: this run's marker:", err)
		return
	}
	mineMu.Lock()
	mine, ended = &m, false
	mineMu.Unlock()
}

// Quitting logs that the app has begun to quit, and notes it in its
// marker: a quit that never finishes (a step that hangs, then Windows
// ending it at shutdown) is told apart from one that never began.
func Quitting() {
	mineMu.Lock()
	m := mine
	if m == nil || ended || !m.Quitting.IsZero() {
		mineMu.Unlock()
		return
	}
	m.Quitting = time.Now()
	c := *m
	mineMu.Unlock()
	log.Printf("magpie %s (pid %d) quitting", c.Version, c.PID)
	b, _ := json.Marshal(c)
	_ = edit.WriteAtomic(markPath(c.dir, c.PID), b)
}

// Ended logs that this run ends, and why, and removes its marker; once a
// run.
func Ended(why string) {
	mineMu.Lock()
	m := mine
	if m == nil || ended {
		mineMu.Unlock()
		return
	}
	ended = true
	c := *m
	mineMu.Unlock()
	log.Printf("magpie %s (pid %d) ended: %s, after %s", c.Version, c.PID, why, time.Since(c.Started).Round(time.Second))
	_ = os.Remove(markPath(c.dir, c.PID))
}

// saying is the lines unendedRuns has yet to write.
var saying sync.WaitGroup

// unendedRuns logs each run whose marker is in dir but whose process is
// gone, and removes its marker. The log at logPath is read for what the
// runtime wrote of its crash, before it returns (CrashedIn). The lines
// come later: Windows is asked what it recorded by a child process, 0.1 s
// and up to 5 for each, and the app's window waited for it. A marker goes
// with its line, so a run that ends before the answer leaves it to the
// next start.
func unendedRuns(dir, logPath string, self int) {
	names, err := filepath.Glob(filepath.Join(dir, markPrefix+"*"+markSuffix))
	if err != nil {
		return
	}
	type goneRun struct {
		runMark
		marker, crash string
	}
	var gone []goneRun
	var tail []byte
	for _, name := range names {
		pid, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(name), markPrefix), markSuffix))
		if err != nil || pid == self {
			continue
		}
		var m runMark
		b, err := os.ReadFile(name)
		if err != nil {
			continue // unknown, not gone: looked at again next start
		}
		if json.Unmarshal(b, &m) != nil || m.PID != pid {
			m = runMark{PID: pid}
		}
		if running(m) {
			continue
		}
		if tail == nil {
			tail = logTail(logPath, tailRead)
		}
		crash := crashIn(tail, pid)
		if crash != "" {
			crashedMu.Lock()
			crashed = append(crashed, crashTrace(tail, pid))
			crashedMu.Unlock()
			crash += crashWhere(tail, pid)
		}
		gone = append(gone, goneRun{m, name, crash})
	}
	leftSaid(dir)
	if len(gone) == 0 {
		return
	}
	saying.Go(func() {
		for _, r := range gone {
			system := endRecord(r.runMark)
			if sayOnce(r.marker) {
				log.Print(unendedLine(r.runMark, r.crash, system))
			}
		}
	})
}

// sayOnce removes marker for the start that says its line, false when
// another magpie, started beside this one, says it (#12148). Which one
// says it can't be told by who removed the marker: two removes of one
// file at once both succeed on APFS and on NTFS, and so do two renames
// on NTFS. Only making a file that isn't there yet (O_EXCL) has one
// winner, so the marker is removed by whoever makes its .said beside
// it. One left by a start that ended holding it goes after a minute,
// for the start after that (leftSaid, when the marker went too).
func sayOnce(marker string) bool {
	hold := marker + saidSuffix
	f, err := os.OpenFile(hold, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		if fi, err := os.Stat(hold); err == nil && time.Since(fi.ModTime()).Abs() > time.Minute {
			_ = os.Remove(hold)
		}
		return false
	}
	if err == nil {
		f.Close()
		defer os.Remove(hold)
	}
	// with no .said (a folder it can't be made in), the marker is said
	// as before, at each start until it can be removed
	return !errors.Is(os.Remove(marker), fs.ErrNotExist)
}

// leftSaid removes each .said in dir whose marker is gone, a minute
// after it was made: its start ended after removing the marker, and no
// marker brings another start to it.
func leftSaid(dir string) {
	names, _ := filepath.Glob(filepath.Join(dir, markPrefix+"*"+markSuffix+saidSuffix))
	for _, name := range names {
		if _, err := os.Stat(strings.TrimSuffix(name, saidSuffix)); !errors.Is(err, fs.ErrNotExist) {
			continue // sayOnce's, or its start's still saying it
		}
		if fi, err := os.Stat(name); err == nil && time.Since(fi.ModTime()).Abs() > time.Minute {
			_ = os.Remove(name)
		}
	}
}

// running says the run m is still going: its pid is a process that
// started no later than the run did (a pid used again since is another
// process). One that can't be looked into is taken as running: the marker
// stays for a next start.
func running(m runMark) bool {
	switch procState(m.PID) {
	case procGone:
		return false
	case procUnknown:
		return true
	}
	at, err := procStarted(m.PID)
	if err != nil || m.Started.IsZero() {
		return true
	}
	// Linux counts from a boot time in whole seconds
	return !at.After(m.Started.Add(2 * time.Second))
}

// What procState can tell of a pid.
const (
	procRuns = iota
	procGone
	procUnknown
)

// procState, procStarted and endRecord are pidState, proc.Started and
// systemRecord; vars for the tests.
var (
	procState   = pidState
	procStarted = proc.Started
	endRecord   = systemRecord
)

// tailRead is how much of the log's end is read for a crash.
const tailRead = 2 << 20

// logTail is up to the last n bytes of the file at path.
func logTail(path string, n int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return []byte{}
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > n {
		_, _ = f.Seek(fi.Size()-n, io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	return b
}

// crashFirst is the first line of what the runtime writes as it dies: a
// panic, a fatal error (out of memory, concurrent map writes), and on
// Windows an exception in code outside Go's. traceFirst is where the trace
// begins, for a fatal error whose first line went to stderr alone (the
// runtime writes it there before it counts itself as crashing, and only
// what follows goes to the crash output); a stack the app logged itself
// begins at runtime/debug.Stack and isn't one.
var (
	crashFirst = lazyre.New(`(?m)^(panic: .*|fatal error: .*|runtime: out of memory.*|Exception 0x[0-9a-fA-F]+ .*|unexpected signal .*|SIG[A-Z]+: .*)$`)
	traceFirst = lazyre.New(`(?m)^(runtime stack:|goroutine \d+ .*\[running\]:\n[^\n]*)$`)
	// signalLine is the signal, or Windows' exception, a crash came from,
	// written between its first line and its trace
	signalLine = lazyre.New(`(?m)^\[signal .*\]$`)
	traceHead  = lazyre.New(`(?m)^goroutine \d+ .*:$`)
)

// crashIn is the first line of a crash's trace written after pid's start
// line in the log's tail b, "" when there is none.
func crashIn(b []byte, pid int) string {
	i := bytes.LastIndex(b, []byte(fmt.Sprintf(", pid %d, ", pid)))
	if i < 0 {
		return ""
	}
	after := b[i:]
	if loc := crashFirst.FindIndex(after); loc != nil {
		return strings.TrimSpace(string(after[loc[0]:loc[1]]))
	}
	for _, m := range traceFirst.FindAll(after, -1) {
		if !bytes.Contains(m, []byte("runtime/debug.Stack(")) {
			return "a fatal error, whose reason went to stderr"
		}
	}
	return ""
}

// crashWhere is what the log b has beside the first line of pid's crash
// that tells one crash from another: the signal it came from and the first
// frame outside Go's runtime of the goroutine that crashed. The trace
// itself is thousands of lines, and who sends the log's last 200 sends
// neither (infiniter on Discord). On Windows the signal is the exception's
// code, which tells a bad address (0xc0000005) from a page of magpie.exe
// the system couldn't read (0xc0000006): Go's first line is "fatal error:
// fault" for both.
func crashWhere(b []byte, pid int) string {
	i := bytes.LastIndex(b, []byte(fmt.Sprintf(", pid %d, ", pid)))
	if i < 0 {
		return ""
	}
	t := b[i:]
	if loc := crashFirst.FindIndex(t); loc != nil {
		t = t[loc[1]:]
	}
	var frames []byte
	for _, loc := range traceHead.FindAllIndex(t, -1) {
		if f := t[loc[1]:]; !bytes.HasPrefix(f, []byte("\nruntime/debug.Stack(")) {
			t, frames = t[:loc[0]], f
			break
		}
	}
	where := ""
	if sig := signalLine.Find(t); sig != nil {
		where = " " + string(sig)
	}
	// each frame is two lines: the function with its arguments, and its
	// file, line and offset
	lines := strings.SplitN(strings.TrimPrefix(string(frames[:min(len(frames), crashTraceMax)]), "\n"), "\n", 200)
	for n := 0; n+1 < len(lines) && strings.HasPrefix(lines[n+1], "\t"); n += 2 {
		fn, file := lines[n], strings.Fields(lines[n+1])
		if strings.HasPrefix(fn, "created by ") || len(file) == 0 {
			break
		}
		if strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "internal/runtime/") || strings.HasPrefix(fn, "panic(") {
			continue
		}
		if at := strings.LastIndex(fn, "("); at > 0 && strings.HasSuffix(fn, ")") {
			fn = fn[:at]
		}
		return where + ", in " + fn + " (" + file[0][strings.LastIndexAny(file[0], `/\`)+1:] + ")"
	}
	return where
}

// crashed are the traces of the runs found crashed at this start.
var (
	crashedMu sync.Mutex
	crashed   []string
)

// CrashedIn says a run this start found ended without quitting crashed
// with frag in its trace, as a function's or a file's path: a native
// fault in a driver (#9335, Level Zero's on Windows) ends the whole
// process, and what called it can stop using that driver.
func CrashedIn(frag string) bool {
	crashedMu.Lock()
	defer crashedMu.Unlock()
	for _, t := range crashed {
		if strings.Contains(t, frag) {
			return true
		}
	}
	return false
}

// crashTraceMax is how much of a crash's trace crashTrace keeps: the
// goroutine that crashed is written first.
const crashTraceMax = 64 << 10

// crashTrace is the trace of pid's crash in the log's tail b, from its
// first line (crashIn's) up to the next start's line, at most
// crashTraceMax bytes.
func crashTrace(b []byte, pid int) string {
	i := bytes.LastIndex(b, []byte(fmt.Sprintf(", pid %d, ", pid)))
	if i < 0 {
		return ""
	}
	after := b[i:]
	at := 0
	if loc := crashFirst.FindIndex(after); loc != nil {
		at = loc[0]
	} else if loc := traceFirst.FindIndex(after); loc != nil {
		at = loc[0]
	}
	t := after[at:]
	if j := bytes.Index(t, []byte(" started (")); j >= 0 {
		t = t[:j]
	}
	if len(t) > crashTraceMax {
		t = t[:crashTraceMax]
	}
	return string(t)
}

// unendedLine is what the log says of the run m, which ended without
// quitting: crash is its trace's first line in the log and where it was
// (crashWhere), system what the system recorded of its end.
func unendedLine(m runMark, crash, system string) string {
	var who strings.Builder
	who.WriteString("magpie")
	if m.Version != "" {
		who.WriteString(" " + m.Version)
	}
	fmt.Fprintf(&who, " (")
	if m.How != "" {
		who.WriteString(m.How + ", ")
	}
	fmt.Fprintf(&who, "pid %d", m.PID)
	if !m.Started.IsZero() {
		fmt.Fprintf(&who, ", started %s", m.Started.Local().Format("2006-01-02 15:04:05"))
	}
	who.WriteString(")")
	var why []string
	switch {
	case crash != "":
		why = append(why, "it crashed: "+crash+" (its trace is above)")
	case !m.Quitting.IsZero():
		why = append(why, fmt.Sprintf("it began to quit at %s and never finished", m.Quitting.Local().Format("15:04:05")))
	}
	if system != "" {
		why = append(why, system)
	}
	if len(why) == 0 {
		why = append(why, "nothing of its own was recorded, so it was ended from outside (Task Manager, an installer, the system shutting down or short of memory) or crashed in a system library")
	}
	return who.String() + " ended without quitting: " + strings.Join(why, "; ")
}
