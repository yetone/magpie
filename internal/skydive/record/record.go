// Package record is what a report of a problem with Skydive needs: what happened
// and when, in lines a person can read before they send them on. It has no
// picture, nothing typed, said or heard, nothing the model wrote, no point it
// clicked or key it pressed, and no name of an app, a display, a file or an
// account. What would bring one of these is a line without it.
package record

import (
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/redact"
)

// kept is how many lines the record has room for: an hour of work is
// some two thousand. The oldest go.
const kept = 6000

// Line is one of them.
type Line struct {
	At   time.Time
	Text string
}

// Log is the lines, held in memory only. The zero one is ready.
type Log struct {
	mu    sync.Mutex
	lines []Line
}

// Add puts a line at the end.
func (r *Log) Add(format string, a ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) >= kept+kept/4 {
		r.lines = slices.Clone(r.lines[len(r.lines)-kept+1:])
	}
	r.lines = append(r.lines, Line{time.Now(), fmt.Sprintf(format, a...)})
}

// Lines are the ones there are, the oldest first.
func (r *Log) Lines() []Line {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lines[max(0, len(r.lines)-kept):])
}

var (
	codeWord = lazyre.New(`^[a-zA-Z][a-zA-Z0-9_.\-]{0,47}$`)
	quoted   = lazyre.New("\"[^\"]*\"|“[^”]*”|`[^`]*`|(^|[\\s(:])'[^']*'")
	mail     = lazyre.New(`[^\s<>"'(),;:]+@[^\s<>"'(),;:]+`)
	link     = lazyre.New(`(?i)\b[a-z][a-z0-9+.\-]*://[^\s"'<>]+`)
	path     = lazyre.New(`(^|[\s"'(=:])(~|/[^/\s:]+)/[^"'):]*`)
	id       = lazyre.New(`[A-Za-z0-9_\-]{16,}`)
	address  = lazyre.New(`\[?[0-9a-fA-F]*[:.][0-9a-fA-F:.]+(%[a-zA-Z0-9]+)?\]?(:\d+)?`)
)

// Word is a code or a name of the protocol as it stands in the record. What
// doesn't look like one isn't repeated.
func Word(s string) string {
	if s == "" || codeWord.MatchString(s) {
		return s
	}
	return "(not a code)"
}

// Plain is an error's message as it stands in the record: without what it
// quotes, which may be what was asked for, and without secrets, addresses,
// links, paths, and what this computer and its user are called.
func Plain(s string) string {
	s = redact.Scrub(s)
	s = quoted.ReplaceAllString(s, "$1(…)")
	s = link.ReplaceAllString(s, "(link)")
	s = mail.ReplaceAllString(s, "(address)")
	s = path.ReplaceAllString(s, "$1(path)")
	s = address.ReplaceAllStringFunc(s, func(m string) string {
		bare := strings.TrimRight(m, ".:")
		end := m[len(bare):]
		if _, err := netip.ParseAddr(strings.Trim(bare, "[]")); err == nil {
			return "(address)" + end
		}
		if _, err := netip.ParseAddrPort(bare); err == nil {
			return "(address)" + end
		}
		return m
	})
	s = id.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsAny(m, "0123456789") {
			return "(id)"
		}
		return m
	})
	for _, n := range ownNames() {
		s = n.ReplaceAllString(s, "(name)")
	}
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return strings.Join(strings.Fields(s), " ")
}

// ownNames find what this computer and its user are called.
var ownNames = sync.OnceValue(func() []*regexp.Regexp {
	host, _ := os.Hostname()
	home, _ := os.UserHomeDir()
	return namesOf(host, os.Getenv("USER"), home, os.Getenv("USERNAME"))()
})

func namesOf(host, user, home, other string) func() []*regexp.Regexp {
	short, _, _ := strings.Cut(host, ".")
	var out []*regexp.Regexp
	for _, n := range []string{host, short, user, home[strings.LastIndexAny(home, `/\`)+1:], other} {
		if len(n) < 3 || slices.Contains([]string{"localhost", "root", "user"}, strings.ToLower(n)) {
			continue
		}
		word := regexp.QuoteMeta(n)
		if ascii(n[0]) && ascii(n[len(n)-1]) { // where it is a word, not in the middle of one
			word = `\b` + word + `\b`
		}
		out = append(out, regexp.MustCompile(`(?i)`+word))
	}
	return func() []*regexp.Regexp { return out }
}

func ascii(b byte) bool { return b < 0x80 }

// Because is a reason and what was said of it, after a colon.
func Because(reason, said string) string {
	s := Word(reason)
	if said = Plain(said); said != "" {
		s = strings.TrimSpace(s + " (" + said + ")")
	}
	if s == "" {
		return ""
	}
	return ": " + s
}
