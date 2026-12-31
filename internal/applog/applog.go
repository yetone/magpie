// Package applog writes the desktop app's log to a file, as well as to
// stderr. The app opened from the Finder, the Dock, the Start menu or a
// desktop launcher has no terminal: what it logged went nowhere, so a user
// asked for magpie's log had none to send (rayem1w on X, a Codex "hit a
// snag" through the gateway, 0.1.2330). Only the launch agent
// (`magpie daemon install`, serve.log) and a `magpie tui` that left the
// gateway running (serve.log in magpie's cache) kept one.
//
// The file is app.log in appdir.Logs. It is the app's alone: the launch
// agent's serve.log, in the same folder on a Mac, is written by launchd for
// `magpie serve`, a process of its own. At 5 MiB app.log becomes
// app.old.log, over the one before, so two files at most are kept. A
// panic or fatal error's trace goes to the file too (debug.SetCrashOutput,
// or on Windows with no stderr, stderr itself: crash_windows.go), so a
// crash is in it, and a run that ended without quitting is said so by the
// next start (run.go).
//
// What is logged names no key or token (the gateway logs header names,
// never values, and paths without their query); scrub masks what looks
// like one anyway, in case a vendor's error carries it.
package applog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/termsafe"
)

const (
	// Name is the log's file name in appdir.Logs.
	Name = "app.log"
	// OldName is the log before the last rotation, kept beside it.
	OldName = "app.old.log"
	// Limit is the size at which the log is rotated.
	Limit = 5 << 20
)

// Path is where the desktop app writes its log.
func Path() string { return filepath.Join(appdir.Logs(), Name) }

// current is the log this process writes, "" when it writes none, and
// active its file.
var (
	current atomic.Pointer[string]
	active  atomic.Pointer[file]
)

// Current is the log this process writes, or "" when it writes none (the
// TUI, `magpie serve`, a command).
func Current() string {
	if p := current.Load(); p != nil {
		return *p
	}
	return ""
}

// Start sends the standard logger's output, and a crash's trace, to the
// log as well as to stderr, and logs that this magpie started. It answers
// the log's path; when the file can't be opened, the error, and the log
// goes to stderr alone as before.
func Start(version, how string) (string, error) {
	path := Path()
	w, err := open(path, Limit)
	if err != nil {
		return "", err
	}
	log.SetOutput(scrubbed{io.MultiWriter(quiet{os.Stderr}, w)})
	if was := active.Swap(w); was != nil {
		was.Close()
	}
	current.Store(&path)
	log.Printf("magpie %s started (%s, pid %d, %s/%s); this log: %s", version, how, os.Getpid(), runtime.GOOS, runtime.GOARCH, path)
	// a run before that ended without a word is said so (run.go)
	dir, self := filepath.Dir(path), os.Getpid()
	mineMu.Lock()
	next = runMark{PID: self, Version: version, How: how, Started: time.Now(), dir: dir}
	mineMu.Unlock()
	unendedRuns(dir, path, self)
	return path, nil
}

// Stop sends the log to stderr alone again and closes the file: for
// tests, whose home is removed after them (Windows removes no folder with
// a file open in it).
func Stop() {
	saying.Wait()
	Ended("stopped")
	log.SetOutput(Stderr())
	crashTo(nil)
	current.Store(nil)
	if w := active.Swap(nil); w != nil {
		w.Close()
	}
}

// file is a log file rotated at limit bytes.
type file struct {
	mu    sync.Mutex
	path  string
	old   string
	limit int64
	f     *os.File
	size  int64
}

// open opens the log at path to append to, making its folder, readable by
// the user alone.
func open(path string, limit int64) (*file, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	w := &file{path: path, old: filepath.Join(filepath.Dir(path), OldName), limit: limit}
	if err := w.reopen(false); err != nil {
		return nil, err
	}
	return w, nil
}

// reopen opens the file at w.path, emptied when truncate is set, and
// hands it to the runtime for a crash's trace.
func (w *file) reopen(truncate bool) error {
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if truncate {
		flag |= os.O_TRUNC
	}
	f, err := os.OpenFile(w.path, flag, 0o600)
	if err != nil {
		return err
	}
	w.f, w.size = f, 0
	if fi, err := f.Stat(); err == nil {
		w.size = fi.Size()
	}
	crashTo(f)
	return nil
}

// Write writes p to the log, rotating it first when p would take it past
// its limit. What the log says comes to it scrubbed (Start).
func (w *file) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, errors.New("applog: the log is closed")
	}
	if w.size > 0 && w.size+int64(len(p)) > w.limit {
		w.rotate()
	}
	m, err := w.f.Write(p)
	w.size += int64(m)
	return m, err
}

// rotate makes the log app.old.log and starts a new one. When another
// magpie rotated it already (an update's new process beside the old one),
// the log at w.path is already new and is only opened. When it can't be
// moved (Windows, while another process has it open), it is emptied, so
// it stays bounded either way.
func (w *file) rotate() {
	if at, err := os.Stat(w.path); err == nil {
		if mine, err := w.f.Stat(); err == nil && !os.SameFile(at, mine) {
			w.f.Close()
			if w.reopen(false) == nil {
				return
			}
		}
	}
	// the runtime holds a copy of the file for a crash's trace, and
	// Windows moves no file with a handle open
	crashTo(nil)
	w.f.Close()
	moved := os.Rename(w.path, w.old)
	if err := w.reopen(moved != nil); err != nil {
		w.f = nil
		return
	}
	if moved != nil {
		n, _ := fmt.Fprintf(w.f, "applog: %s couldn't be kept as %s (%v): emptied instead\n", Name, OldName, moved)
		w.size += int64(n)
	}
}

// Close closes the log; for tests.
func (w *file) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// quiet is stderr that never fails a write: the app opened from Windows
// Explorer has no stderr at all, and io.MultiWriter stops at the first
// writer that fails.
type quiet struct{ w io.Writer }

func (q quiet) Write(p []byte) (int, error) {
	_, _ = q.w.Write(p)
	return len(p), nil
}

// start is where a key in a line of text starts: at a word, or after an
// escape, since much of the log quotes what a vendor or a tool said: in
// "…\nsk-…" the n is the escape's and no letter of a word before the key.
const start = `(?:\\(?:[nrtbf]|[xu][0-9a-fA-F]{2,4})|%[0-9a-fA-F]{2}|\b)`

// secrets are what a key or token looks like in a line of text: a private
// key's block, a bearer or basic credential, a query parameter naming one
// (a signed link's X-Amz-Signature and X-Goog-Credential are two), the
// password of user:password@host, the shapes vendors' keys and tokens
// have, and a long value under a field or header named for a key. Each
// keeps its first characters, for telling which it was, and masks the
// rest. The shapes are those internal/redact masks in what goes to a
// vendor, and TestScrubKnowsWhatMaskingDoes has one of each: a shape added
// there goes here and in that test too.
//
// A key starts a word (start), and the rest of what masking knows, the
// vendors' heads it has in a table, is redact.ScrubKeys'.
//
// has is what a line holds, in lower case, for its expression to be looked
// for at all: most lines hold none, and compile none.
var secrets = []struct {
	has  []string
	re   *lazyre.RE
	keep string
}{
	{[]string{"private key"}, lazyre.New(`(-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----)[^-]*(?:-----END [A-Z0-9 ]*-----)?`), "${1}…"},
	{[]string{"bearer", "basic"}, lazyre.New(`(?i)(` + start + `(?:bearer|basic)\s+)[A-Za-z0-9._~+/=-]{8,}`), "${1}…"},
	{[]string{"="}, lazyre.New(`(?i)([?&#][a-z0-9_.-]*(?:key|token|secret|password|passwd|auth|sig|signature|credential|code)=)[^&\s"'<>]+`), "${1}…"},
	{[]string{"://"}, lazyre.New(`(://[^\s/:@"'<>]*:)[^\s/"'<>]+@`), "${1}…@"},
	{[]string{"sk-"}, lazyre.New(`(` + start + `sk-(?:ant-|proj-)?)[A-Za-z0-9_-]{12,}`), "${1}…"},
	{[]string{"_sk_", "_live_", "nvapi-", "tvly-", "glpat-", "pypi-", "github_pat_", "xox", "mgs_"},
		lazyre.New(`(` + start + `(?:[a-z]{2,4}_sk_|(?:sk|rk)_live_|nvapi-|tvly-|glpat-|pypi-|github_pat_|xox[abposr]-|mgs_[a-z2-7]{12}_))[A-Za-z0-9_-]{20,}`), "${1}…"},
	// no - or _ in what follows these: xai-, pplx- and the like begin the
	// names of models and providers too
	{[]string{"xai-", "gsk_", "hf_", "npm_", "dop_v1_", "pplx-", "csk-"},
		lazyre.New(`(` + start + `(?:xai-|gsk_|hf_|npm_|dop_v1_|pplx-|csk-))[A-Za-z0-9]{30,}`), "${1}…"},
	{[]string{"ark-"}, lazyre.New(`(` + start + `ark-)[A-Za-z0-9_-]{28,}`), "${1}…"},
	{[]string{"cfut_", "cfat_", "cfk_", "cfoat_"}, lazyre.New(`(` + start + `cf(?:ut|at|k|oat)_)[A-Za-z0-9_-]{40,}`), "${1}…"},
	{[]string{"v1.0-"}, lazyre.New(`(` + start + `v1\.0-)[A-Za-z0-9]{16,}-[A-Za-z0-9]{40,}`), "${1}…"},
	{[]string{"sg."}, lazyre.New(`(` + start + `SG\.)[A-Za-z0-9_-]{22}\.[A-Za-z0-9_-]{43}`), "${1}…"},
	{[]string{"aiza"}, lazyre.New(`(` + start + `AIza)[0-9A-Za-z_-]{20,}`), "${1}…"},
	{[]string{"ya29."}, lazyre.New(`(` + start + `ya29\.)[A-Za-z0-9_.-]{20,}`), "${1}…"},
	{[]string{"1//0"}, lazyre.New(`(` + start + `1//0)[A-Za-z0-9_-]{20,}`), "${1}…"},
	{[]string{"aoaaaaa", "aoraaaa"}, lazyre.New(`(` + start + `ao[ar]A{4})[A-Za-z0-9_-]{40,}(?::[A-Za-z0-9+/=]{20,})?`), "${1}…"},
	{[]string{"akia", "asia"}, lazyre.New(`(` + start + `(?:AKIA|ASIA))[0-9A-Z]{16}\b`), "${1}…"},
	{[]string{"gho_", "ghp_", "ghs_", "ghu_", "ghr_"}, lazyre.New(`(` + start + `gh[opsur]_)[A-Za-z0-9]{20,}`), "${1}…"},
	{[]string{"eyj"}, lazyre.New(`(` + start + `eyJ)[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), "${1}…"},
	{[]string{"eyjhijoi"}, lazyre.New(`(` + start + `eyJhIjoi)[A-Za-z0-9+/_-]{40,}={0,2}`), "${1}…"},
	// last, so a key whose shape is known above keeps its first characters
	{[]string{"key", "token", "secret"},
		lazyre.New(`(?i)(` + start + `(?:x-api-key|x-goog-api-key|api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token|session[_-]?token|client[_-]?secret|secret[_-]?access[_-]?key)\\?["']?\s*[:=]\s*\\?["']?)[A-Za-z0-9._~+/=|-]{20,}`), "${1}…"},
}

// maxEntry is how much of one entry the log keeps: whatever an entry quotes
// (a vendor's answer, a plugin's message), it takes a small part of Limit.
// A crash's trace, the longest magpie writes, is cut to crashTraceMax.
const maxEntry = 256 << 10

// scrub is p as the log has it: at most maxEntry, with no control character
// but newline and tab (what a vendor or a plugin said would otherwise drive
// the terminal the log is read in: set its clipboard, its title, move over
// other lines), and whatever looks like a key or token masked. Only an entry's
// first line begins at the line's start; those after it are indented, as
// the runtime indents a panic's own. An entry quotes what others wrote (a
// refused request's path, a vendor's error), and a line break in it would
// otherwise begin a line that reads as magpie's own, or as a crash's
// (crashFirst).
func scrub(p []byte) []byte {
	if n := len(p); n > maxEntry {
		p = fmt.Appendf(bytes.ToValidUTF8(p[:maxEntry:maxEntry], nil), "… (%d more bytes)\n", n-maxEntry)
	}
	text := termsafe.Text(string(p))
	low := strings.ToLower(text)
	for _, s := range secrets {
		if slices.ContainsFunc(s.has, func(m string) bool { return strings.Contains(low, m) }) {
			text = s.re.ReplaceAllString(text, s.keep)
		}
	}
	text = redact.ScrubKeys(text)
	// after the masking, whose shapes know a line break but no indent
	if n := len(text) - 1; n > 0 { // the last byte is the entry's own break
		text = strings.ReplaceAll(text[:n], "\n", "\n\t") + text[n:]
	}
	return []byte(text)
}

// scrubbed hands each entry to w as scrub has it.
type scrubbed struct{ w io.Writer }

func (s scrubbed) Write(p []byte) (int, error) {
	if _, err := s.w.Write(scrub(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Stderr is stderr for the standard logger: the log of `magpie serve`,
// which a terminal, a service's journal or a container's log keeps, with
// what app.log has masked and dropped too. It never fails a write.
func Stderr() io.Writer { return scrubbed{quiet{os.Stderr}} }
