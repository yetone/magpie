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
	line    string // the last whole (or erased) line with something on it
	part    []rune // what is being drawn on the current line
	col     int    // cursor column on part (0..liveLineMax)
	rewound bool   // true after \r until text or cursor motion arrives
	esc     escParser
	utf     utf8Stream
}

// liveLineMax bounds what a line keeps, in runes before it ends; a row
// shows its start.
const liveLineMax = 4 << 10

func (l *liveOut) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, b := range p {
		l.esc.feed(b, l)
	}
	return len(p), nil
}

func (l *liveOut) onData(b byte) {
	l.utf.feed(b, l.onRune)
}

func (l *liveOut) onESCStart() {
	l.utf.reset()
}

func (l *liveOut) onRune(r rune) {
	switch {
	case r == '\n' || r == '\v' || r == '\f':
		l.commit()
		l.part = l.part[:0]
		l.col = 0
		l.rewound = false
	case r == '\r':
		// \r rewinds to column 0: a progress line written over itself,
		// or the start of \r\n (whose \n then commits the same line)
		l.commit()
		l.col = 0
		l.rewound = true
	case r == '\b':
		l.rewound = false
		if l.col > 0 {
			l.col--
		}
	case r == '\t':
		l.put(' ')
	case r < ' ' || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		// control characters (BEL, NUL, C1 controls)
	default:
		l.put(r)
	}
}

func (l *liveOut) put(r rune) {
	if l.rewound {
		l.part = l.part[:0]
		l.col = 0
		l.rewound = false
	}
	if l.col >= liveLineMax {
		return
	}
	for len(l.part) < l.col {
		l.part = append(l.part, ' ')
	}
	if l.col < len(l.part) {
		l.part[l.col] = r
	} else {
		l.part = append(l.part, r)
	}
	l.col++
}

func (l *liveOut) onESC(final byte) {
	switch final {
	case 'D', 'E', 'M', 'c':
		l.commit()
		l.part = l.part[:0]
		l.col = 0
		l.rewound = false
	}
}

func (l *liveOut) onCSI(params string, final byte) {
	p0, p1, ok := csiArgs(params)
	if !ok {
		return // private mode (?25l, ?25h, ?2026h) or intermediate sequence
	}
	switch final {
	case 'A', 'B', 'E', 'F', 'd':
		l.commit()
		l.part = l.part[:0]
		l.col = 0
		l.rewound = false
	case 'H', 'f':
		l.commit()
		l.part = l.part[:0]
		l.col = min(csiArg(p1, 1)-1, liveLineMax)
		l.rewound = false
	case 'G', '`':
		l.col = min(csiArg(p0, 1)-1, liveLineMax)
		l.rewound = false
	case 'D':
		// CUB: @clack/prompts's spinner rewinds with \x1b[999D\x1b[J
		l.col = max(l.col-csiArg(p0, 1), 0)
		l.rewound = false
	case 'C', 'a':
		l.col = min(l.col+csiArg(p0, 1), liveLineMax)
		l.rewound = false
	case 'K':
		l.rewound = false
		switch csiArg(p0, 0) {
		case 0:
			if l.col == 0 {
				l.commit()
			}
			if l.col < len(l.part) {
				l.part = l.part[:l.col]
			}
		case 1:
			for i := 0; i <= l.col && i < len(l.part); i++ {
				l.part[i] = ' '
			}
		case 2:
			l.commit()
			l.part = l.part[:0]
		}
	case 'J':
		l.rewound = false
		switch csiArg(p0, 0) {
		case 0:
			if l.col == 0 {
				l.commit()
			}
			if l.col < len(l.part) {
				l.part = l.part[:l.col]
			}
		case 1:
			l.commit()
			for i := 0; i <= l.col && i < len(l.part); i++ {
				l.part[i] = ' '
			}
		case 2, 3:
			l.commit()
			l.part = l.part[:0]
			l.col = 0
		}
	case 'X':
		l.rewound = false
		n := csiArg(p0, 1)
		for i := l.col; i < l.col+n && i < len(l.part); i++ {
			l.part[i] = ' '
		}
	case 'P':
		l.rewound = false
		n := csiArg(p0, 1)
		if l.col < len(l.part) {
			end := min(l.col+n, len(l.part))
			l.part = append(l.part[:l.col], l.part[end:]...)
		}
	case '@':
		l.rewound = false
		n := min(csiArg(p0, 1), liveLineMax-l.col)
		if n > 0 && l.col < len(l.part) {
			tailLen := min(len(l.part)-l.col, liveLineMax-l.col-n)
			out := make([]rune, l.col+n+tailLen)
			copy(out, l.part[:l.col])
			for i := l.col; i < l.col+n; i++ {
				out[i] = ' '
			}
			copy(out[l.col+n:], l.part[l.col:l.col+tailLen])
			l.part = out
		}
	}
}

func (l *liveOut) commit() {
	if s := formatLive(l.part); s != "" {
		l.line = s
	}
}

// setCommand says another command runs now (npm's second try).
func (l *liveOut) setCommand(c string) {
	l.mu.Lock()
	l.command = c
	l.mu.Unlock()
}

func (l *liveOut) current() string {
	if line := formatLive(l.part); line != "" {
		return line
	}
	return l.line
}

func (l *liveOut) run() UpdateRun {
	l.mu.Lock()
	defer l.mu.Unlock()
	return UpdateRun{Command: l.command, Line: l.current(), Elapsed: time.Since(l.started).Milliseconds()}
}

// liveLine is a line as a row shows it: terminal redraws applied, no
// colours or escape sequences, no box drawn around it (pnpm's warnings),
// no leading spinner glyph, its spaces run together, at most 300 characters.
func liveLine(b []byte) string {
	var l liveOut
	_, _ = l.Write(b)
	return l.current()
}

// isSpinnerGlyph is a Braille or geometric-quadrant frame a terminal spinner
// draws in front of its message (@clack/prompts's ◒◐◓◑, ora's ⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏).
func isSpinnerGlyph(r rune) bool {
	return (r >= 0x2800 && r <= 0x28ff) ||
		(r >= 0x25d0 && r <= 0x25d3) ||
		(r >= 0x25f0 && r <= 0x25f7)
}

func formatLive(part []rune) string {
	if len(part) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(part))
	for _, r := range part {
		if r >= 0x2500 && r <= 0x257f || r < ' ' {
			b.WriteByte(' ') // box drawing, and control characters
			continue
		}
		b.WriteRune(r)
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	// drop a leading spinner frame (the row's pill already turns), and
	// ignore a line that is only a spinner frame so it doesn't replace
	// the last line that said something
	for len(s) > 0 {
		r, w := utf8.DecodeRuneInString(s)
		if !isSpinnerGlyph(r) {
			break
		}
		s = strings.TrimLeft(s[w:], " ")
	}
	if s == "-" || s == "\\" || s == "|" || s == "/" {
		return ""
	}
	if utf8.RuneCountInString(s) > 300 {
		s = string([]rune(s)[:300]) + "…"
	}
	return s
}

// ---- terminal escape parser and plain-text screen --------------------------

type escHandler interface {
	onData(byte)
	onESCStart()
	onESC(byte)
	onCSI(params string, final byte)
}

type escState uint8

const (
	escNone escState = iota
	escStart
	escCSI
	escOSC
	escOSCEsc
	escStr
	escStrEsc
	escNF
)

// escParser splits a byte stream into data bytes and ANSI escape sequences
// (CSI, OSC, DCS/SOS/PM/APC, 2- and 3-byte ESC) across arbitrary chunk
// boundaries.
type escParser struct {
	state escState
	buf   []byte
	n     int
}

func (e *escParser) feed(b byte, h escHandler) {
	for {
		switch e.state {
		case escNone:
			if b == 0x1b {
				e.state = escStart
				e.buf = e.buf[:0]
				h.onESCStart()
				return
			}
			h.onData(b)
			return
		case escStart:
			switch {
			case b == '[':
				e.state = escCSI
				e.buf = e.buf[:0]
				e.n = 0
			case b == ']':
				e.state = escOSC
				e.n = 0
			case b == 'P' || b == 'X' || b == '^' || b == '_':
				e.state = escStr
				e.n = 0
			case b == '(' || b == ')' || b == '*' || b == '+' || b == '-' || b == '.' || b == '/' || b == '#' || b == '%' || b == ' ':
				e.state = escNF
			case b >= 0x30 && b <= 0x7e:
				e.state = escNone
				h.onESC(b)
			default:
				e.state = escNone
				continue // reprocess malformed byte
			}
			return
		case escNF:
			e.state = escNone
			if b < 0x20 || b >= 0x7f {
				continue // malformed; reprocess
			}
			return
		case escCSI:
			switch {
			case b >= 0x40 && b <= 0x7e:
				over := e.n > len(e.buf)
				params := string(e.buf)
				e.state = escNone
				e.buf = e.buf[:0]
				if !over {
					h.onCSI(params, b)
				}
				return
			case b >= 0x20 && b <= 0x3f:
				e.n++
				if len(e.buf) < 64 {
					e.buf = append(e.buf, b)
				} else if e.n > 4096 {
					e.state = escNone
					e.buf = e.buf[:0]
				}
				return
			default:
				e.state = escNone
				e.buf = e.buf[:0]
				continue // malformed CSI; reprocess byte
			}
		case escOSC:
			switch b {
			case 0x07:
				e.state = escNone
				return
			case 0x1b:
				e.state = escOSCEsc
				return
			case '\n', '\r':
				e.state = escNone
				continue // unterminated OSC; reprocess line break
			default:
				e.n++
				if e.n > 4096 {
					e.state = escNone
				}
				return
			}
		case escOSCEsc:
			if b == '\\' {
				e.state = escNone
				return
			}
			if b == 0x1b {
				return
			}
			e.state = escStart
			continue // treat ESC+b as a new escape
		case escStr:
			if b == 0x1b {
				e.state = escStrEsc
				return
			}
			e.n++
			if e.n > 4096 {
				e.state = escNone
			}
			return
		case escStrEsc:
			if b == '\\' {
				e.state = escNone
				return
			}
			if b != 0x1b {
				e.state = escStr
			}
			return
		}
	}
}

func csiArgs(params string) (p0, p1 int, ok bool) {
	if params == "" {
		return 0, 0, true
	}
	part := 0
	for i := 0; i < len(params); i++ {
		c := params[i]
		switch {
		case c >= '0' && c <= '9':
			if part == 0 && p0 < 1e6 {
				p0 = p0*10 + int(c-'0')
			} else if part == 1 && p1 < 1e6 {
				p1 = p1*10 + int(c-'0')
			}
		case c == ';':
			part++
		default:
			return 0, 0, false
		}
	}
	return p0, p1, true
}

func csiArg(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// utf8Stream decodes UTF-8 runes across arbitrary byte boundaries, dropping
// invalid bytes as strings.ToValidUTF8(..., "") does.
type utf8Stream struct {
	buf [4]byte
	n   int
}

func (u *utf8Stream) reset() { u.n = 0 }

func (u *utf8Stream) feed(b byte, emit func(rune)) {
	if b < 0x80 {
		u.n = 0
		emit(rune(b))
		return
	}
	if b >= 0xc2 && b <= 0xf4 && u.n > 0 {
		u.n = 0
	}
	u.buf[u.n] = b
	u.n++
	for u.n > 0 && utf8.FullRune(u.buf[:u.n]) {
		r, w := utf8.DecodeRune(u.buf[:u.n])
		if w < u.n {
			copy(u.buf[:], u.buf[w:u.n])
		}
		u.n -= w
		if r == utf8.RuneError && w == 1 {
			continue
		}
		emit(r)
	}
}

// termJumpMax bounds padding or blank rows created by a single CSI cursor
// move in termPlain so a malformed escape cannot allocate gigabytes.
const termJumpMax = 256

// termPlain is a command's output as a terminal shows it: escape sequences
// stripped and in-place redraws (\r, \b, CSI cursor moves and erases such
// as @clack/prompts's \x1b[999D\x1b[J and ora/pnpm's \x1b[2K\x1b[1A)
// applied so spinner frames don't pile up in error summaries or Details.
func termPlain(b []byte) string {
	plain := true
	for _, c := range b {
		if c == 0x1b || c == '\r' || c == '\b' || (c < ' ' && c != '\n' && c != '\t') || c == 0x7f {
			plain = false
			break
		}
	}
	if plain {
		return strings.ToValidUTF8(string(b), "")
	}
	s := &termScreen{lines: [][]rune{nil}}
	var esc escParser
	for _, c := range b {
		esc.feed(c, s)
	}
	return s.String()
}

type termScreen struct {
	lines   [][]rune
	row     int
	col     int
	rewound bool
	utf     utf8Stream
}

func (s *termScreen) onData(b byte) { s.utf.feed(b, s.onRune) }
func (s *termScreen) onESCStart()   { s.utf.reset() }

func (s *termScreen) moveRow(r int) {
	if r < 0 {
		r = 0
	}
	if r > len(s.lines)+termJumpMax {
		r = len(s.lines) + termJumpMax
	}
	for len(s.lines) <= r {
		s.lines = append(s.lines, nil)
	}
	s.row = r
}

func (s *termScreen) onRune(r rune) {
	switch {
	case r == '\n' || r == '\v' || r == '\f':
		s.rewound = false
		s.col = 0
		s.moveRow(s.row + 1)
	case r == '\r':
		s.col = 0
		s.rewound = true
	case r == '\b':
		s.rewound = false
		if s.col > 0 {
			s.col--
		}
	case r == '\t' || (r >= ' ' && r != 0x7f && !(r >= 0x80 && r <= 0x9f)):
		if s.rewound {
			s.lines[s.row] = s.lines[s.row][:0]
			s.col = 0
			s.rewound = false
		}
		line := s.lines[s.row]
		if s.col > len(line) {
			pad := min(s.col-len(line), termJumpMax)
			for range pad {
				line = append(line, ' ')
			}
			s.col = len(line)
		}
		if s.col < len(line) {
			line[s.col] = r
		} else {
			line = append(line, r)
		}
		s.lines[s.row] = line
		s.col++
	}
}

func (s *termScreen) onESC(final byte) {
	switch final {
	case 'D':
		s.rewound = false
		s.moveRow(s.row + 1)
	case 'E':
		s.rewound = false
		s.col = 0
		s.moveRow(s.row + 1)
	case 'M':
		s.rewound = false
		if s.row > 0 {
			s.row--
		}
	case 'c':
		s.lines = [][]rune{nil}
		s.row, s.col = 0, 0
		s.rewound = false
	}
}

func (s *termScreen) onCSI(params string, final byte) {
	p0, p1, ok := csiArgs(params)
	if !ok {
		return
	}
	switch final {
	case 'A':
		s.rewound = false
		s.row = max(s.row-csiArg(p0, 1), 0)
	case 'B':
		s.rewound = false
		s.moveRow(s.row + min(csiArg(p0, 1), termJumpMax))
	case 'E':
		s.rewound = false
		s.col = 0
		s.moveRow(s.row + min(csiArg(p0, 1), termJumpMax))
	case 'F':
		s.rewound = false
		s.col = 0
		s.row = max(s.row-csiArg(p0, 1), 0)
	case 'C', 'a':
		s.rewound = false
		s.col += min(csiArg(p0, 1), termJumpMax)
	case 'D':
		s.rewound = false
		s.col = max(s.col-csiArg(p0, 1), 0)
	case 'G', '`':
		s.rewound = false
		s.col = csiArg(p0, 1) - 1
	case 'd':
		s.rewound = false
		s.moveRow(csiArg(p0, 1) - 1)
	case 'H', 'f':
		s.rewound = false
		s.moveRow(csiArg(p0, 1) - 1)
		s.col = csiArg(p1, 1) - 1
	case 'K':
		s.rewound = false
		line := s.lines[s.row]
		switch csiArg(p0, 0) {
		case 0:
			if s.col < len(line) {
				s.lines[s.row] = line[:s.col]
			}
		case 1:
			for i := 0; i <= s.col && i < len(line); i++ {
				line[i] = ' '
			}
		case 2:
			s.lines[s.row] = line[:0]
		}
	case 'J':
		s.rewound = false
		switch csiArg(p0, 0) {
		case 0:
			line := s.lines[s.row]
			if s.col < len(line) {
				s.lines[s.row] = line[:s.col]
			}
			s.lines = s.lines[:s.row+1]
		case 1:
			for r := 0; r < s.row; r++ {
				s.lines[r] = nil
			}
			line := s.lines[s.row]
			for i := 0; i <= s.col && i < len(line); i++ {
				line[i] = ' '
			}
		case 2, 3:
			s.lines = [][]rune{nil}
			s.row, s.col = 0, 0
		}
	case 'X':
		s.rewound = false
		n := min(csiArg(p0, 1), termJumpMax)
		line := s.lines[s.row]
		for i := s.col; i < s.col+n && i < len(line); i++ {
			line[i] = ' '
		}
	case 'P':
		s.rewound = false
		n := csiArg(p0, 1)
		line := s.lines[s.row]
		if s.col < len(line) {
			end := min(s.col+n, len(line))
			s.lines[s.row] = append(line[:s.col], line[end:]...)
		}
	}
}

func (s *termScreen) String() string {
	// drop blank rows left behind below the cursor by multi-line erases
	// (\x1b[2K\x1b[1A), while keeping real trailing newlines at or above row
	for len(s.lines)-1 > s.row && len(s.lines[len(s.lines)-1]) == 0 {
		s.lines = s.lines[:len(s.lines)-1]
	}
	var b strings.Builder
	for i, line := range s.lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, r := range line {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// UpdateError is an update whose command failed, or ran and left the CLI
// as it was. Command is what ran; Output is what it printed (its last
// part when long), which the row's Details shows whole.
type UpdateError struct {
	Command, Output string
	msg             string
}

func (e *UpdateError) Error() string { return e.msg }
