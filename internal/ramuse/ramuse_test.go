package ramuse

import (
	"os"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

func TestPkgOfFunc(t *testing.T) {
	for fn, want := range map[string]string{
		"github.com/yetone/magpie/internal/sessions.(*reader).state":         "sessions",
		"github.com/yetone/magpie/internal/gateway.(*Server).serve.func3":    "gateway",
		"github.com/yetone/magpie/internal/plugin/host.start":                "plugin/host",
		"github.com/yetone/magpie/internal/usage.read[go.shape.struct {}]":   "usage",
		"github.com/yetone/magpie/cmd/magpie.main":                           "",
		"net/http.(*conn).serve":                                             "",
		"runtime.malg":                                                       "",
		"github.com/yetone/magpie/internal/dirent.Read":                      "dirent",
		"github.com/yetone/magpie/internalx.f":                               "",
		"github.com/other/thing/internal/sessions.(*reader).state":           "",
		"github.com/yetone/magpie/internal/provider.init.0.func1":            "provider",
		"github.com/yetone/magpie/internal/gui.Handler.func12.1":             "gui",
		"github.com/yetone/magpie/internal/redact.(*masker[...]).mask.func2": "redact",
	} {
		if got := pkgOfFunc(fn); got != want {
			t.Errorf("pkgOfFunc(%q) = %q, want %q", fn, got, want)
		}
	}
}

// keep holds what the heap test allocates until it has read the heap.
var keep [][]byte

// What magpie allocates counts for the package that allocated it, scaled
// up from the samples as pprof scales them: 48 MiB held here reads as
// this package's, near 48 MiB. A heap is read from samples, one in 512 KiB:
// of 48 blocks of 1 MiB, 41 are met on average and one run in 280
// read under 40 MiB. These 384 of 128 KiB keep it within ~5 MiB of 48,
// and the bounds are five times that.
func TestHeapByPackage(t *testing.T) {
	for range 384 {
		b := make([]byte, 128<<10)
		b[0] = 1
		keep = append(keep, b)
	}
	// a record's in-use numbers are published by the cycles after it
	runtime.GC()
	runtime.GC()
	uses := HeapByPackage()
	keep = nil
	var mine int64
	for _, p := range uses {
		if p.Kind == "pkg" && p.Name == "ramuse" {
			mine = p.Bytes
		}
	}
	if mine < 24<<20 || mine > 72<<20 {
		t.Fatalf("48 MiB held here read as %d MiB: %+v", mine>>20, uses)
	}
	if len(uses) > shownPackages+1 {
		t.Fatalf("%d parts, more than %d packages and the rest", len(uses), shownPackages)
	}
}

func TestGroup(t *testing.T) {
	const root = 100
	rows := []proc.Held{
		{PID: root, PPID: 1, Name: "magpie", Bytes: 400},
		{PID: 200, PPID: 1, Name: "com.apple.WebKit.WebContent", Bytes: 600},
		{PID: 201, PPID: 1, Name: "com.apple.WebKit.Networking", Bytes: 10},
		{PID: 300, PPID: root, Name: "magpie-bun", Bytes: 250},
		{PID: 301, PPID: 300, Name: "node", Bytes: 50},      // a plugin's own child
		{PID: 400, PPID: root, Name: "magpie", Bytes: 30},   // a helper magpie started
		{PID: 401, PPID: 400, Name: "claude", Bytes: 70},    // what that helper runs
		{PID: 500, PPID: root, Name: "codex.exe", Bytes: 9}, // Windows' name
		{PID: 501, PPID: root, Name: "a", Bytes: 8},
		{PID: 502, PPID: root, Name: "b", Bytes: 7},
		{PID: 503, PPID: root, Name: "c", Bytes: 6},
		{PID: 504, PPID: root, Name: "d", Bytes: 5},
		{PID: 505, PPID: root, Name: "d", Bytes: 5},
		{PID: 600, PPID: root, Name: "msedgewebview2.exe", Bytes: 90},
		{PID: 601, PPID: 600, Name: "msedgewebview2.exe", Bytes: 40},
	}
	got := group(rows, root)
	want := []Part{
		{Kind: "app", Bytes: 430, Count: 2},
		{Kind: "window", Bytes: 740, Count: 4},
		{Kind: "plugins", Bytes: 300, Count: 2},
		{Kind: "other", Name: "claude", Bytes: 70},
		{Kind: "other", Name: "d", Bytes: 10, Count: 2},
		{Kind: "other", Name: "codex", Bytes: 9},
		{Kind: "other", Name: "a", Bytes: 8},
		{Kind: "other", Name: "b", Bytes: 7},
		{Kind: "rest", Bytes: 6},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("part %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A helper package's allocation counts for the magpie package that
// called it; a helper only when no other magpie frame is on the stack.
func TestOwnerOfSkipsHelpers(t *testing.T) {
	seen := map[uintptr]string{1: "", 2: "dirent", 3: "filememo", 4: "sessions", 5: "usage"}
	for _, c := range []struct {
		stack []uintptr
		want  string
	}{
		{[]uintptr{1, 2, 3, 4, 5}, "sessions"},
		{[]uintptr{2, 5}, "usage"},
		{[]uintptr{1, 3, 2}, "filememo"},
		{[]uintptr{1}, ""},
	} {
		if got := ownerOf(c.stack, seen); got != c.want {
			t.Errorf("ownerOf(%v) = %q, want %q", c.stack, got, c.want)
		}
	}
}

// The reading of this process lists it, with a heap, and sums its parts.
func TestRead(t *testing.T) {
	u, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Parts) == 0 || u.Parts[0].Kind != "app" || u.Parts[0].Bytes < 1<<20 {
		t.Fatalf("this process isn't first: %+v (pid %d)", u.Parts, os.Getpid())
	}
	var sum int64
	for _, p := range u.Parts {
		sum += p.Bytes
	}
	if sum != u.Total || u.Heap <= 0 || len(u.Uses) == 0 {
		t.Fatalf("%+v", u)
	}
}
