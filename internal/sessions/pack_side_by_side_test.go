package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/testenv"
)

// A pack's entries are kept for as long as magpie runs: their paths are
// parts of one string and their refs sit in one array, not two objects a
// session among what else was being read.
func TestPackEntriesSideBySide(t *testing.T) {
	const n = 3000
	want := make([]packEntry, n)
	for i := range want {
		want[i] = packEntry{Path: fmt.Sprintf("/Users/x/.codex/sessions/2026/12/%02d/rollout-%d.jsonl", i%28, i*i), Off: int64(i * 100), N: int64(i % 90)}
	}
	want[7].Path = ""
	raw := appendPackIndexBin(nil, want)
	got, ok := decodePackIndexBin(raw)
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("read back otherwise: ok=%v", ok)
	}
	clear(raw) // the read buffer goes on to other uses
	if !reflect.DeepEqual(got, want) {
		t.Fatal("the paths are the buffer's own bytes")
	}
	raw = appendPackIndexBin(nil, want)
	if !raceOn {
		if a := testenv.AllocsPerRun(20, func() { decodePackIndexBin(raw) }); a > 4 {
			t.Errorf("%v allocations to read %d entries, want at most 4", a, n)
		}
	}
	for cut := range 40 { // a torn one is refused, never read past
		if _, ok := decodePackIndexBin(raw[:len(raw)-1-cut*97]); ok {
			t.Fatalf("read whole though %d bytes short", 1+cut*97)
		}
	}
	small := appendPackIndexBin(nil, want[:3])
	for n := range small { // torn anywhere, inside a path too
		if _, ok := decodePackIndexBin(small[:n]); ok {
			t.Fatalf("read whole with %d of its %d bytes", n, len(small))
		}
	}
}

// The refs of a pack point into one array.
func TestPackRefsInOneArray(t *testing.T) {
	dir := t.TempDir()
	mem := &packRef{mem: []byte("frames")}
	refs := make([]*packRef, 500)
	for i := range refs {
		r := *mem
		r.e = packEntry{Path: fmt.Sprintf("/s/%d.jsonl", i), N: int64(len(mem.mem))}
		refs[i] = &r
	}
	if _, ok := writePack(filepath.Join(dir, "1.pack"), refs); !ok {
		t.Fatal("no pack written")
	}
	callPacks.Lock()
	defer callPacks.Unlock()
	was := struct {
		root   string
		loaded bool
		byPath map[string]*packRef
	}{callPacks.root, callPacks.loaded, callPacks.byPath}
	defer func() { callPacks.root, callPacks.loaded, callPacks.byPath = was.root, was.loaded, was.byPath }()
	callPacks.loaded = false
	packsFor(dir)
	if len(callPacks.byPath) != len(refs) {
		t.Fatalf("%d entries, want %d", len(callPacks.byPath), len(refs))
	}
	first := uintptr(unsafe.Pointer(callPacks.byPath["/s/0.jsonl"]))
	for i := range refs {
		r := callPacks.byPath[fmt.Sprintf("/s/%d.jsonl", i)]
		if r == nil || r.e.Path != refs[i].e.Path || r.e.N != refs[i].e.N {
			t.Fatalf("entry %d is %+v", i, r)
		}
		if uintptr(unsafe.Pointer(r))-first != uintptr(i)*unsafe.Sizeof(packRef{}) {
			t.Fatalf("ref %d has an allocation of its own", i)
		}
	}
}

// A kept folder's names are parts of one string.
func TestKeptNamesInOneString(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps os.ReadDir's entries, which carry their info")
	}
	dir := t.TempDir()
	for i := range 50 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("rollout-%d.jsonl", i*i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var end *byte
	for i, e := range compactEntries(dir, entries) {
		name := e.Name()
		if name != entries[i].Name() {
			t.Fatalf("entry %d is %q, want %q", i, name, entries[i].Name())
		}
		at := unsafe.StringData(name)
		if end != nil && at != end {
			t.Fatalf("%q isn't beside the name before it", name)
		}
		end = (*byte)(unsafe.Add(unsafe.Pointer(at), len(name)))
	}
	if got := compactEntries(dir, nil); len(got) != 0 {
		t.Fatalf("an empty folder has %d entries", len(got))
	}
}
