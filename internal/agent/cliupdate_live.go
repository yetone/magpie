package agent

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// UpdateRun is an update of an agent's CLI while it runs, for its row on
// the Agents page: what runs, the last line it printed, and for how long.
// An update used to show only "Updating…" for all of its minutes (pota on
// Discord: a download, or Homebrew updating itself, printed nothing until
// the command ended).
type UpdateRun struct {
	// Command is what runs, as a person would type it
	Command string `json:"command"`
	// Line is the last line it printed so far, "" before the first
	Line string `json:"line,omitempty"`
	// Elapsed is how long it has run, in milliseconds
	Elapsed int64 `json:"elapsed"`
}

// runs are the updates running now: agent id → *liveOut.
var runs sync.Map

// UpdatesRunning is every update of an agent's CLI running now, by agent id.
func UpdatesRunning() map[string]UpdateRun {
	out := map[string]UpdateRun{}
	runs.Range(func(k, v any) bool {
		out[k.(string)] = v.(*liveOut).run()
		return true
	})
	return out
}

// startLive says an update of id's CLI runs command, until the func it
// gives back is called; what the command prints goes to the writer.
func startLive(id, command string) (*liveOut, func()) {
	l := &liveOut{command: command, started: time.Now()}
	runs.Store(id, l)
	return l, func() { runs.CompareAndDelete(id, l) }
}

// liveOut keeps the last line an update printed, as it prints it.
type liveOut struct {
	mu      sync.Mutex
	command string
	started time.Time
	line    string // the last whole line with something on it
	part    []byte // what came after it, not ended yet
}

// liveLineMax bounds what a line keeps, in bytes before it ends; a row
// shows its start.
const liveLineMax = 4 << 10

func (l *liveOut) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, b := range p {
		// \r too: a progress line written over itself
		if b == '\n' || b == '\r' {
			if s := liveLine(l.part); s != "" {
				l.line = s
			}
			l.part = l.part[:0]
			continue
		}
		if len(l.part) < liveLineMax {
			l.part = append(l.part, b)
		}
	}
	return len(p), nil
}

// setCommand says another command runs now (npm's second try).
func (l *liveOut) setCommand(c string) {
	l.mu.Lock()
	l.command = c
	l.mu.Unlock()
}

func (l *liveOut) run() UpdateRun {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := liveLine(l.part)
	if line == "" {
		line = l.line
	}
	return UpdateRun{Command: l.command, Line: line, Elapsed: time.Since(l.started).Milliseconds()}
}

// liveLine is a line as a row shows it: no colours, no box drawn around
// it (pnpm's warnings), its spaces run together, at most 300 characters.
func liveLine(b []byte) string {
	s := ansiRe.ReplaceAllString(strings.ToValidUTF8(string(b), ""), "")
	s = strings.Map(func(r rune) rune {
		if r >= 0x2500 && r <= 0x257f || r < ' ' {
			return ' ' // box drawing, and control characters
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 300 {
		s = string([]rune(s)[:300]) + "…"
	}
	return s
}

// UpdateError is an update whose command failed, or ran and left the CLI
// as it was. Command is what ran; Output is what it printed (its last
// part when long), which the row's Details shows whole.
type UpdateError struct {
	Command, Output string
	msg             string
}

func (e *UpdateError) Error() string { return e.msg }
