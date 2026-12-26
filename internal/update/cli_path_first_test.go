package update

import (
	"strings"
	"testing"
)

// Windows' PATH gets the app's folder first, once, its case and a trailing
// backslash aside (cliPlace).
func TestPathFirst(t *testing.T) {
	for _, c := range [][3]string{
		{"", `C:\M`, `C:\M`},
		{`C:\a;C:\b`, `C:\M`, `C:\M;C:\a;C:\b`},
		{`C:\a;c:\m\;C:\b;`, `C:\M`, `C:\M;C:\a;C:\b`},
		{`C:\M;C:\a`, `C:\M`, `C:\M;C:\a`},
	} {
		if got := pathFirst(c[0], c[1]); got != c[2] {
			t.Errorf("pathFirst(%q) = %q, want %q", c[0], got, c[2])
		}
	}
}

// What is taken off PATH is what drop names, and the rest stays as it was
// written, a %VAR% and an empty part included.
func TestPathWithout(t *testing.T) {
	drop := func(d string) bool { return strings.EqualFold(d, `C:\U\Downloads`) }
	for _, c := range [][2]string{
		{"", ""},
		{`C:\U\Downloads`, ""},
		{`C:\U\Downloads;%A%\b; C:\c ;`, `%A%\b; C:\c ;`},
		{`C:\a; c:\u\downloads ;C:\U\Downloads\tool`, `C:\a;C:\U\Downloads\tool`},
	} {
		if got := pathWithout(c[0], drop); got != c[1] {
			t.Errorf("pathWithout(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}
