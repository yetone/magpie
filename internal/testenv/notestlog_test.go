package testenv

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// heavyLogs are the packages whose tests write a go test test log big
// enough to hold up the run after they finish (#8401), measured on mica
// with a cacheable go test (library at e84206cc2, the rest at 63408343a):
// lines of log, and the seconds go took after the test binary exited. Under 30s and 1 GB a package is left
// to the cache: usage (1.6M lines, 11s), plugin (0.3M, 3s), claudetui
// (1K, 1s), sessions (1.2M, 7s), redact and update.
var heavyLogs = map[string]string{
	"library":  "32.3M lines, 2.7 GB, 426s",
	"agent":    "24.1M lines, 1.8 GB, 109s",
	"cli":      "19.9M lines, 1.2 GB, 205s",
	"gui":      "12.8M lines, 0.75 GB, 70s",
	"davsync":  "12.6M lines, 0.88 GB, 114s",
	"provider": "10.9M lines, 0.79 GB, 59s",
}

// Each package with a heavy test log turns it off in its TestMain.
func TestHeavyLogsAreOff(t *testing.T) {
	for pkg, size := range heavyLogs {
		if !callsNoTestLog(t, filepath.Join("..", pkg)) {
			t.Errorf("internal/%s's TestMain doesn't call testenv.NoTestLog before the tests start; its tests write a test log of %s", pkg, size)
		}
	}
}

// callsNoTestLog is whether a TestMain in dir's tests calls
// testenv.NoTestLog before it starts the tests (m.Run, or testenv's Main,
// Run or RunIn).
func callsNoTestLog(t *testing.T, dir string) bool {
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no tests in %s: %v", dir, err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "TestMain" || fn.Body == nil {
				continue
			}
			var off, run token.Pos // the first NoTestLog, the first start
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				s, ok := c.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, ok := s.X.(*ast.Ident)
				if !ok {
					return true
				}
				first := func(p *token.Pos) {
					if !p.IsValid() || c.Pos() < *p {
						*p = c.Pos()
					}
				}
				switch {
				case x.Name == "testenv" && s.Sel.Name == "NoTestLog":
					first(&off)
				case x.Name == "testenv" && (s.Sel.Name == "Main" || s.Sel.Name == "Run" || s.Sel.Name == "RunIn"),
					s.Sel.Name == "Run" && len(c.Args) == 0:
					first(&run)
				}
				return true
			})
			if off.IsValid() && run.IsValid() && off < run {
				return true
			}
		}
	}
	return false
}

// NoTestLog takes back the -test.testlogfile go test passes a cacheable
// run, as it would before the tests start, and leaves the one a test gives
// a binary it starts again.
func TestNoTestLog(t *testing.T) {
	f := flag.Lookup("test.testlogfile")
	was := f.Value.String()
	t.Cleanup(func() { f.Value.Set(was) })
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	log := filepath.Join(t.TempDir(), "testlog.txt")
	os.Args = []string{args[0], "-test.testlogfile=" + log}

	t.Setenv(Marker, "")
	os.Unsetenv(Marker)
	NoTestLog()
	if v := f.Value.String(); v != "" {
		t.Fatalf("-test.testlogfile is %q after NoTestLog", v)
	}

	// started again by a test, which asked for the log
	t.Setenv(Marker, t.TempDir())
	f.Value.Set(log)
	NoTestLog()
	if v := f.Value.String(); v != log {
		t.Fatalf("a child's -test.testlogfile is %q after NoTestLog, want %q", v, log)
	}
}
