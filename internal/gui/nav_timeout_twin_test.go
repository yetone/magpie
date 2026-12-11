package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestGUITestPagesLoadWithAMinute is tests/nav-timeout.test.cjs again, in
// the Go package an asset change runs. A page given a short default
// timeout gets a navigation timeout of at least a minute too, or its first
// page.goto times out on a busy machine. The node guard reads every file in
// tests/, but a commit that adds a GUI test file runs that file and
// `go test ./internal/gui`, not the guard, and CI's cli job went red after
// the push: fc3ab6ac3 (12-03), 257285d337 and be5f4dca76 (12-09), and
// 618218c831 (12-11). fc3ab6ac3 and 618218c831 ran this package.
func TestGUITestPagesLoadWithAMinute(t *testing.T) {
	const load = 60000
	short := regexp.MustCompile(`(\w+)\.setDefaultTimeout\(([\d_]+)\)`)
	num := func(s string) int {
		n, err := strconv.Atoi(strings.ReplaceAll(s, "_", ""))
		if err != nil {
			t.Fatalf("timeout %q: %v", s, err)
		}
		return n
	}
	dir := "tests"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	read := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".cjs") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		read++
		src := string(b)
		for _, m := range short.FindAllStringSubmatch(src, -1) {
			if num(m[2]) >= load {
				continue
			}
			nav := regexp.MustCompile(`\b`+regexp.QuoteMeta(m[1])+`\.setDefaultNavigationTimeout\(([\d_]+)\)`).FindAllStringSubmatch(src, -1)
			ok := len(nav) > 0
			for _, n := range nav {
				if num(n[1]) < load {
					ok = false
				}
			}
			if !ok {
				bad = append(bad, e.Name()+": "+m[1]+".setDefaultTimeout("+m[2]+")")
			}
		}
	}
	if read < 100 {
		t.Fatalf("read %d GUI test files; the folder has far more, so the walk missed them", read)
	}
	slices.Sort(bad)
	bad = slices.Compact(bad)
	if len(bad) > 0 {
		t.Errorf("a page with a short default timeout needs setDefaultNavigationTimeout(60000) beside it (see tests/nav-timeout.test.cjs):\n  %s", strings.Join(bad, "\n  "))
	}
}
