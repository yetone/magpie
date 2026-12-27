package heaprate_test

import (
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"testing"

	"github.com/yetone/magpie/internal/heaprate"
)

func TestRateIsSetAtInit(t *testing.T) {
	if runtime.MemProfileRate != heaprate.Rate {
		t.Fatalf("the heap is sampled once in %d bytes, want %d", runtime.MemProfileRate, heaprate.Rate)
	}
}

// It imports runtime only, so its init doesn't wait for another package's,
// and package main imports it, so the binary has it at all.
func TestRunsFirstInTheBinary(t *testing.T) {
	imports := func(file string) map[string]bool {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			got[p] = true
		}
		return got
	}
	if got := imports("heaprate.go"); len(got) != 1 || !got["runtime"] {
		t.Errorf("heaprate imports %v: its init would wait for theirs", got)
	}
	if !imports("../../main.go")["github.com/yetone/magpie/internal/heaprate"] {
		t.Error("main.go doesn't import internal/heaprate: the heap is sampled once in 512 KB")
	}
}

// Every build of magpie links the same limit on a sampled stack's frames:
// the Makefile's (the releases') and the Dockerfile's.
func TestStackDepthLinked(t *testing.T) {
	set := regexp.MustCompile(`-X runtime\.godebugDefault=profstackdepth=(\d+)`)
	for _, file := range []string{"../../Makefile", "../../Dockerfile"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if m := set.FindSubmatch(b); m == nil || string(m[1]) != "20" {
			t.Errorf("%s doesn't link profstackdepth=20: %q", file, m)
		}
	}
}
