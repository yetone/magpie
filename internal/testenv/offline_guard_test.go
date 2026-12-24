package testenv

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every package with tests holds them off the network before the first one
// runs: its TestMain is testenv's (Main, Run or RunIn) or calls Offline
// itself, as internal/gateway's does, on every system the package has tests
// for. Without it a test can ask a vendor, or read the machine's own files,
// and pass or fail by what they answer (#2661).
func TestEveryPackageStaysOffTheNetwork(t *testing.T) {
	root := filepath.Join("..", "..")
	dirs := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if n := d.Name(); path != root {
			if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || n == "testdata" || n == "node_modules" || n == "third_party" || n == "site" {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir // another module
			}
		}
		had, bad := unheldOn(t, path)
		if had {
			dirs++
		}
		rel, _ := filepath.Rel(root, path)
		for _, b := range bad {
			t.Errorf("%s: %s", filepath.ToSlash(rel), b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if dirs < 100 {
		t.Fatalf("read the tests of %d packages: this looks in the wrong place", dirs)
	}
}

// The guard sees each way a package can come without the hold, and none
// where there is one.
func TestUnheldPackages(t *testing.T) {
	const imp = "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n\n\t\"github.com/yetone/magpie/internal/testenv\"\n)\n\n"
	const a = "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n"
	for name, c := range map[string]struct {
		files map[string]string
		want  string // in what is said of it, "" for nothing
	}{
		"no TestMain": {map[string]string{"a_test.go": a}, "no TestMain"},
		"testenv's":   {map[string]string{"a_test.go": a, "main_test.go": imp + "func TestMain(m *testing.M) { testenv.Main(m) }\n"}, ""},
		"with a setup": {map[string]string{"a_test.go": a, "main_test.go": imp +
			"func TestMain(m *testing.M) { os.Exit(testenv.RunIn(m, func(string) {})) }\n"}, ""},
		"one of its own": {map[string]string{"a_test.go": a, "main_test.go": imp + "func TestMain(m *testing.M) { os.Exit(m.Run()) }\n"}, "before it runs them"},
		"held too late": {map[string]string{"a_test.go": a, "main_test.go": imp +
			"func TestMain(m *testing.M) {\n\tc := m.Run()\n\ttestenv.Offline()\n\tos.Exit(c)\n}\n"}, "before it runs them"},
		"held in a function it calls": {map[string]string{"a_test.go": a, "main_test.go": imp +
			"func TestMain(m *testing.M) { os.Exit(isolated(m)) }\n\nfunc isolated(m *testing.M) int {\n\ttestenv.Offline()\n\treturn m.Run()\n}\n"}, ""},
		"plays a program first": {map[string]string{"a_test.go": a, "main_test.go": imp +
			"func TestMain(m *testing.M) {\n\tif os.Getenv(\"FAKE\") != \"\" {\n\t\tfake()\n\t}\n\ttestenv.Main(m)\n}\n\nfunc fake() { exec.Command(\"sh\").Run() }\n"}, ""},
		"run in a function it calls": {map[string]string{"a_test.go": a, "main_test.go": imp +
			"func TestMain(m *testing.M) {\n\tc := all(m)\n\ttestenv.Offline()\n\tos.Exit(c)\n}\n\nfunc all(tests *testing.M) int { return tests.Run() }\n"}, "before it runs them"},
		"only named in a comment": {map[string]string{"a_test.go": a, "main_test.go": imp +
			"// not testenv.Offline()\nfunc TestMain(m *testing.M) { os.Exit(m.Run()) }\n"}, "before it runs them"},
		"held on macOS alone": {map[string]string{"a_test.go": a, "main_test.go": "//go:build darwin\n\n" + imp +
			"func TestMain(m *testing.M) { testenv.Main(m) }\n"}, "on linux, windows"},
		"both on macOS alone": {map[string]string{"a_darwin_test.go": a, "main_darwin_test.go": imp +
			"func TestMain(m *testing.M) { testenv.Main(m) }\n"}, ""},
		"no tests": {map[string]string{"a.go": "package x\n"}, ""},
	} {
		dir := t.TempDir()
		for f, src := range c.files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, bad := unheldOn(t, dir)
		got := strings.Join(bad, "; ")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: said %q, want %q in it", name, got, c.want)
		}
	}
}

// unheldOn is whether dir has tests at all, and what is missing for them to
// be held off the network, with the systems it is missing on.
func unheldOn(t *testing.T, dir string) (had bool, bad []string) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		return false, nil
	}
	parsed := map[string]*ast.File{}
	fset := token.NewFileSet()
	for _, n := range names {
		if parsed[n], err = parser.ParseFile(fset, n, nil, parser.SkipObjectResolution); err != nil {
			t.Fatal(err)
		}
	}
	missing, late := []string{}, []string{}
	for _, on := range []build.Context{
		{GOOS: "darwin", GOARCH: "arm64", CgoEnabled: true},
		{GOOS: "linux", GOARCH: "amd64", CgoEnabled: true},
		{GOOS: "windows", GOARCH: "amd64"},
		{GOOS: "linux", GOARCH: "amd64", BuildTags: []string{"nogui"}},
	} {
		on.Compiler, on.ReleaseTags = "gc", build.Default.ReleaseTags
		name := strings.Join(append([]string{on.GOOS}, on.BuildTags...), " with ")
		fns, tests := map[string]*ast.FuncDecl{}, false
		ours := false // the package is testenv itself
		for n, f := range parsed {
			ok, err := on.MatchFile(filepath.Split(n))
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				continue
			}
			tests = true
			ours = ours || f.Name.Name == "testenv"
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Body != nil {
					fns[fn.Name.Name] = fn
				}
			}
		}
		switch {
		case !tests:
		case fns["TestMain"] == nil:
			missing = append(missing, name)
		case firstOf(fns, "TestMain", ours, map[string]bool{}) != "held":
			late = append(late, name)
		}
	}
	if len(missing) > 0 {
		bad = append(bad, "its tests have no TestMain on "+strings.Join(missing, ", ")+", so they can reach the network: add func TestMain(m *testing.M) { testenv.Main(m) }")
	}
	if len(late) > 0 {
		bad = append(bad, "its TestMain doesn't hold the tests off the network before it runs them on "+strings.Join(late, ", ")+": call testenv.Main, Run, RunIn or Offline")
	}
	return true, bad
}

// firstOf is what name's body comes to first, the package's own functions
// it calls included: "held" (testenv's Main, Run, RunIn or Offline), "run"
// (its *testing.M's Run), or "" for neither.
func firstOf(fns map[string]*ast.FuncDecl, name string, ours bool, seen map[string]bool) string {
	fn := fns[name]
	if fn == nil || seen[name] {
		return ""
	}
	seen[name] = true
	m := map[string]bool{} // what fn calls its *testing.M: another Run is no run of the tests
	for _, p := range fn.Type.Params.List {
		if star, ok := p.Type.(*ast.StarExpr); ok {
			if of, ok := star.X.(*ast.SelectorExpr); ok && of.Sel.Name == "M" {
				for _, n := range p.Names {
					m[n.Name] = true
				}
			}
		}
	}
	holds := map[string]bool{"Main": true, "Run": true, "RunIn": true, "Offline": true}
	first := ""
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if first != "" || !ok {
			return first == ""
		}
		switch f := c.Fun.(type) {
		case *ast.Ident:
			if ours && holds[f.Name] {
				first = "held"
			} else {
				first = firstOf(fns, f.Name, ours, seen)
			}
		case *ast.SelectorExpr:
			x, ok := f.X.(*ast.Ident)
			switch {
			case ok && x.Name == "testenv" && holds[f.Sel.Name]:
				first = "held"
			case ok && m[x.Name] && f.Sel.Name == "Run":
				first = "run"
			}
		}
		return first == ""
	})
	return first
}
