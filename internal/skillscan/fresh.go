package skillscan

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// What an update brings (Hexguu on X). The skills.sh campaign of 2026 put
// up clean skills first and gave them their instructions by an update, so
// the version fetched is read against the one installed: a warning the
// installed one has already is the user's to have accepted, a new one is
// not.

// NewAll is New for reading two versions of a skill against each other:
// every finding is kept, none left out past a file's or a skill's most,
// each with its whole line.
func NewAll() *Scanner {
	s := New()
	s.all = true
	return s
}

// Fresh is the warnings of now that old doesn't have, in now's order,
// both from a NewAll. A warning is had already when old warns of the same
// kind of the same words, wherever they are: a line moved to another
// file, or a version number raised in it, is no new one. A line only of
// note before that warns now is new.
func Fresh(old, now *Report) []Finding {
	if now == nil {
		return nil
	}
	had := map[string]bool{}
	if old != nil {
		for _, f := range old.Findings {
			if f.Level == Warn {
				had[f.Key()] = true
			}
		}
	}
	var out []Finding
	for _, f := range now.Findings {
		if f.Level == Warn && !had[f.Key()] {
			out = append(out, f)
		}
	}
	return out
}

// Key is what a finding is, whichever file and line it is at: its kind
// and its words, with a version number (1.2.3) as any other. An address
// (10.0.0.1) and a commit stay as they are: what is fetched from another
// is something else.
func (f Finding) Key() string {
	words := f.raw
	if words == "" {
		words = f.Text
	}
	return f.Kind + "\x00" + versionRE.ReplaceAllStringFunc(strings.Join(strings.Fields(words), " "), func(v string) string {
		if strings.Count(v, ".") == 3 {
			return v
		}
		return "#"
	})
}

var versionRE = lazyre.Gated(`\d+(?:\.\d+)+`)
