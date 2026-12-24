package onep_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/onep"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/tuihelper"
	"github.com/yetone/magpie/internal/tuitools"
)

// The child: the test binary started with a command as its first
// argument, which onep's init reads before the tests run.
func TestMain(m *testing.M) {
	testenv.Offline()
	if os.Getenv("ONEP_CHILD") != "" {
		fmt.Printf("ONEP %d\n", runtime.GOMAXPROCS(0))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A helper's process is on one P from its inits on; magpie's other
// commands keep a P a core.
func TestHelpersStartOnOneP(t *testing.T) {
	if runtime.NumCPU() < 2 {
		t.Skip("one CPU: GOMAXPROCS is 1 anyway")
	}
	for _, c := range []struct {
		cmd  string
		want int
	}{{"mcp", 1}, {"mcp-helper", 1}, {"tui-helper", 1}, {"claude-tui-helper", 1}, {"statusline", 1},
		{"serve", runtime.NumCPU()}, {"gui", runtime.NumCPU()}} {
		cmd := exec.Command(os.Args[0], c.cmd)
		cmd.Env = append(os.Environ(), "ONEP_CHILD=1", "GOMAXPROCS=")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v: %s", c.cmd, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ONEP "+strconv.Itoa(c.want) {
			t.Errorf("magpie %s started with %q, want GOMAXPROCS %d", c.cmd, got, c.want)
		}
	}
}

// The names onep writes out are the helpers' own.
func TestHelperNamesAreTheCommands(t *testing.T) {
	for _, cmd := range []string{tuitools.Command, tuihelper.Command, claudetui.Command, claudetui.MCPCommand, claudetui.StatusCommand} {
		if !onep.Helper(cmd) {
			t.Errorf("%s is a helper onep doesn't name", cmd)
		}
	}
}

// onep imports os and runtime only, so Go inits it right after os,
// before the inits whose goroutines took threads.
func TestImportsOnlyOSAndRuntime(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "onep.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != "os" && p != "runtime" {
			t.Errorf("onep imports %s: its init would wait for that package's", p)
		}
	}
	entries, _ := os.ReadDir(".")
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") && n != "onep.go" {
			t.Errorf("%s: onep is one file, checked above", n)
		}
	}
}

// package main imports onep, so the binary has its init at all.
func TestMainImportsIt(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "../../main.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "github.com/yetone/magpie/internal/onep" {
			return
		}
	}
	t.Fatal("main.go doesn't import internal/onep: every helper starts on a P a core")
}
