package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestOneWayToNameAccountsAndKeys holds the page's scripts to one way of
// naming an account or a key (quentin_hsu on X: with a note set, some
// places still showed the address or the key). A key is named by keyShown
// (its name, else its mask), an account's card by quotaShown (the user's
// name for it, else the account), both in app.js; a script that picks
// between the name and the raw value itself drifts from them, as the
// places that read a key's name kept when the request was made did.
func TestOneWayToNameAccountsAndKeys(t *testing.T) {
	bad := []*regexp.Regexp{
		regexp.MustCompile(`\.name \|\| [\w$]+\??\.masked\b`),
		regexp.MustCompile(`\.alias \|\| [\w$]+\??\.user\b`),
		regexp.MustCompile(`\.Name \|\| [\w$]+\??\.Masked\b`),
	}
	ifOnly := regexp.MustCompile(`\bif \(\w+\.alias \|\| \w+\.user\)`)
	// the helpers themselves
	allowed := []string{"function keyShown(", "function quotaShown("}
	found := 0
	err := filepath.WalkDir("assets", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".test.cjs") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		found++
	lines:
		for i, line := range strings.Split(string(b), "\n") {
			for _, a := range allowed {
				if strings.Contains(line, a) {
					continue lines
				}
			}
			for _, re := range bad {
				// a test whether there is one (if (q.alias || q.user)) names none
				if re.MatchString(line) && !ifOnly.MatchString(line) {
					t.Errorf("%s:%d names an account or a key itself, not by keyShown or quotaShown:\n\t%s", path, i+1, strings.TrimSpace(line))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 10 {
		t.Fatalf("read %d scripts under assets; the walk is wrong", found)
	}
}
