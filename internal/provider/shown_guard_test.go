package provider

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// quentin_hsu on X: a key or account the user named still read as its
// mask or the vendor's name in places, each a copy of "the name, else the
// mask" that a fix to one never reached. Every place shows one through
// KeyShown, KeyInfo.Shown, KeyShownOf, SubscriptionQuota.Shown or
// AccountShown; a new copy of the rule fails here.
func TestNoCopiedNameOrMask(t *testing.T) {
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		up := filepath.Dir(root)
		if up == root {
			t.Fatal("no go.mod above the package")
		}
		root = up
	}
	copies := []*regexp.Regexp{
		regexp.MustCompile(`cmp\.Or\([^)]*Name, *(provider\.)?Mask\(`),
		regexp.MustCompile(`cmpOr\([^)]*Name, *Mask\(`),
		regexp.MustCompile(`cmp\.Or\(\w+\.Name, \w+\.Masked\)`),
		regexp.MustCompile(`== "" \{\s*\w+ = (provider\.)?Mask\(`),
		regexp.MustCompile(`if \w+ = \w+\.Name; \w+ == ""`),
	}
	var found []string
	walked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (n == "testdata" || n == "node_modules" || n == "site" || strings.HasPrefix(n, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		walked++
		for _, re := range copies {
			for _, at := range re.FindAllIndex(b, -1) {
				rel, _ := filepath.Rel(root, path)
				line := 1 + strings.Count(string(b[:at[0]]), "\n")
				found = append(found, rel+":"+strconv.Itoa(line)+": "+string(b[at[0]:at[1]]))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if walked < 100 {
		t.Fatalf("read %d files: not the module's", walked)
	}
	if len(found) > 0 {
		t.Fatalf("a key or account shown by a copy of its rule; use KeyShown, KeyInfo.Shown, KeyShownOf, SubscriptionQuota.Shown or AccountShown:\n%s", strings.Join(found, "\n"))
	}
}
