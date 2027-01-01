package testenv

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestAllocsPerRunWaitsForTheWarmUps: a count starts once the stand-ins'
// first runs are over, so what they allocate isn't in it (#12121).
func TestAllocsPerRunWaitsForTheWarmUps(t *testing.T) {
	var over, early atomic.Bool
	release := make(chan struct{})
	warming.Add(1)
	go func() {
		<-release
		over.Store(true)
		warming.Done()
	}()
	time.AfterFunc(20*time.Millisecond, func() { close(release) })
	AllocsPerRun(1, func() {
		if !over.Load() {
			early.Store(true)
		}
	})
	if early.Load() {
		t.Error("counted while a first run was still under way")
	}
}

// allocsApart are the files that name testing.AllocsPerRun themselves,
// each with why, and how many times.
var allocsApart = map[string]int{
	// the one that waits for the warm-ups
	"internal/testenv/allocs.go": 1,
	// testenv imports netguard, so the package's own tests can't import
	// testenv: its TestMain, outside the package, swaps this var for
	// AllocsPerRun
	"internal/netguard/hold_test.go": 1,
}

// TestNoAllocsCountedWithTheWarmUps: a test counts allocations through
// AllocsPerRun, never testing.AllocsPerRun itself. That one counts every
// goroutine, the stand-ins' warm-ups too, and a test that wants 0 or 1
// was red now and then on macOS for it (#12121, #12122).
func TestNoAllocsCountedWithTheWarmUps(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(b, []byte("AllocsPerRun")) {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, b, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		name := ""
		for _, im := range f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == "testing" {
				name = "testing"
				if im.Name != nil {
					name = im.Name.Name
				}
			}
		}
		if name == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "AllocsPerRun" {
				if x, ok := s.X.(*ast.Ident); ok && x.Name == name {
					seen[rel]++
					if _, ok := allocsApart[rel]; !ok {
						t.Errorf("%s:%d: testing.AllocsPerRun counts the stand-ins' warm-ups; use testenv.AllocsPerRun", rel, fset.Position(s.Pos()).Line)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range allocsApart {
		if seen[file] != want {
			t.Errorf("%s names testing.AllocsPerRun %d times, want %d", file, seen[file], want)
		}
	}
	// netguard's var is only as good as the TestMain that swaps it
	if b, err := os.ReadFile(filepath.Join(root, "internal", "netguard", "main_test.go")); err != nil || !bytes.Contains(b, []byte("netguard.AllocsPerRun = testenv.AllocsPerRun")) {
		t.Errorf("internal/netguard/main_test.go no longer sets netguard.AllocsPerRun to testenv.AllocsPerRun (read: %v)", err)
	}
}
