package deskentry

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// TestWord: a plain path stays as it was written before, one the spec has
// quoted is, and each reads back as itself.
func TestWord(t *testing.T) {
	for path, want := range map[string]string{
		"/usr/bin/magpie":            `/usr/bin/magpie`,
		"/home/u/.local/bin/mag-pie": `/home/u/.local/bin/mag-pie`,
		"/home/李/magpie":             `/home/李/magpie`,
		"/home/u/my apps/magpie":     `"/home/u/my apps/magpie"`,
		"/home/u/a (1)/magpie":       `"/home/u/a (1)/magpie"`,
		"/home/u/it's/magpie":        `"/home/u/it's/magpie"`,
		"/home/u/100%/magpie":        `/home/u/100%%/magpie`,
		"/home/u/a %u/magpie":        `"/home/u/a %%u/magpie"`,
		// quoting's own backslash is one of the value's, so it is doubled
		"/home/u/$x/magpie":       `"/home/u/\\$x/magpie"`,
		"/home/u/a\"b/magpie":     `"/home/u/a\\"b/magpie"`,
		"/home/u/a`b/magpie":      "\"/home/u/a\\\\`b/magpie\"",
		`/home/u/a\b/magpie`:      `"/home/u/a\\\\b/magpie"`,
		`/home/u/a\nb/magpie`:     `"/home/u/a\\\\nb/magpie"`,
		"/home/u/a\nExec=x/magpi": `"/home/u/a\nExec=x/magpi"`,
	} {
		got := Word(path)
		if got != want {
			t.Errorf("Word(%q) = %s, want %s", path, got, want)
		}
		if back := Path(got); back != path {
			t.Errorf("Path(%s) = %q, want %q", got, back, path)
		}
		if q := Quoted(path); q[0] != '"' || Path(q) != path || got[0] == '"' && q != got {
			t.Errorf("Quoted(%q) = %s", path, q)
		}
	}
}
