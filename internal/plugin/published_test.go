package plugin

import (
	"os"
	"strings"
	"testing"
)

// npmPublished is the list at path (testdata/npm_published.txt): the
// packages npm's own registry was seen to have. provider's tests read it
// too (TestMoversArePublished).
func npmPublished(t *testing.T, path string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out[l] = true
		}
	}
	return out
}

// Every package magpie names for anyone to install is one npm has: its
// built-in list, and what it says to use instead of a withdrawn or
// held-back package. agy-cli, which only the dist branch has, was named
// in place of the withdrawn Antigravity plugin and failed to install
// (iGuangAI on X). A held-back package is one npm doesn't have, and
// none is what to use instead.
func TestNamedPackagesArePublished(t *testing.T) {
	published := npmPublished(t, "testdata/npm_published.txt")
	ls, err := parseMarket(builtinMarket)
	if err != nil || len(ls) == 0 {
		t.Fatalf("the built-in list: %d, %v", len(ls), err)
	}
	for _, l := range ls {
		if !published[l.Package] {
			t.Errorf("the built-in list names %s, which npm doesn't have", l.Package)
		}
		if _, held := heldBack[l.Package]; held {
			t.Errorf("the built-in list names %s, which is held back", l.Package)
		}
	}
	for name := range heldBack {
		if published[name] {
			t.Errorf("%s is held back for not being on npm, and npm has it: let it go", name)
		}
	}
	for _, m := range []map[string]Withdrawal{withdrawn, heldBack} {
		for name, w := range m {
			if !published[w.Package] {
				t.Errorf("%s points to %s, which npm doesn't have", name, w.Package)
			}
			_, wd := withdrawn[w.Package]
			_, hb := heldBack[w.Package]
			if wd || hb {
				t.Errorf("%s points to %s, which magpie gives nobody new", name, w.Package)
			}
		}
	}
}
