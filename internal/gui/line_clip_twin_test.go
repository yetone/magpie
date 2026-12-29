package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestLabelsClipAtTheirSidesOnly is the last test of
// tests/label-ink.test.cjs again, in the Go package an asset change runs. A
// rule that cuts one line of words short (text-overflow: ellipsis, or
// white-space: nowrap) with a plain overflow: hidden clips up and down too,
// and a font whose glyphs reach past the line loses their tops (KDE). The
// GUI file needs a browser, so CI never runs it: the check was red on main
// from 0daa978199 (12-16), two rules (#10400), to 12-29, fourteen.
func TestLabelsClipAtTheirSidesOnly(t *testing.T) {
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	rule := regexp.MustCompile(`([^{}@;]+)\{([^{}]*)\}`)
	ellipsis := regexp.MustCompile(`text-overflow:\s*ellipsis`)
	nowrap := regexp.MustCompile(`white-space:\s*nowrap`)
	// a box with a height of its own, or cut to N lines, holds whole lines
	whole := regexp.MustCompile(`line-clamp|clip-path|(^|[;\s])(max-)?height:`)
	clips := regexp.MustCompile(`(^|[;\s])overflow:\s*(hidden|clip)\s*(!|;|$)`)
	var bad []string
	cut := 0
	err := filepath.WalkDir("assets", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".css") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// a comment goes, its lines stay, so a rule keeps its line's number
		css := comment.ReplaceAllStringFunc(string(b), func(c string) string {
			return strings.Repeat("\n", strings.Count(c, "\n"))
		})
		for _, m := range rule.FindAllStringSubmatchIndex(css, -1) {
			sel, body := css[m[2]:m[3]], css[m[4]:m[5]]
			if ellipsis.MatchString(body) {
				cut++
			} else if !nowrap.MatchString(body) {
				continue
			}
			if whole.MatchString(body) || !clips.MatchString(body) {
				continue
			}
			name := strings.TrimSpace(sel)
			at := m[2] + strings.Index(sel, name)
			bad = append(bad, filepath.ToSlash(path)+":"+strconv.Itoa(1+strings.Count(css[:at], "\n"))+": "+name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if cut <= 300 {
		t.Fatalf("only %d rules with text-overflow: ellipsis were found", cut)
	}
	if len(bad) > 0 {
		t.Errorf("these rules clip their words' tops: use overflow: var(--line-clip, hidden) and min-width: 0 (see tests/label-ink.test.cjs):\n  %s", strings.Join(bad, "\n  "))
	}
}
