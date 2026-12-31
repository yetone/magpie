package usage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/sessions"
)

// What the disk index has of the files listed is found by the listing's
// own strings: the index had a copy of each file's path to itself for as
// long as the page was open (#2278).
func TestKnownSourcesShareTheListingsPaths(t *testing.T) {
	least := requestDiskLeast
	requestDiskLeast = 1
	t.Cleanup(func() { requestDiskLeast = least })
	daysHistory(t, 1, 3, 20)
	QueryPage(All, Filter{}, 0, 50)
	requestDiskSaves.Wait()
	requestCache.Lock()
	root, meta := requestCache.root, requestCache.meta
	requestCache.Unlock()
	want := readDiskKnown(root, meta)
	sources := slices.Clone(sessions.ListCallSources().Sources)
	if len(want) < 2 || len(sources) < 2 {
		t.Fatalf("%d files in the index, %d listed, want some of each", len(want), len(sources))
	}
	gone := *sources[0]
	sources = sources[1:] // in the index, no longer listed
	fresh := sessions.CallSource{Path: filepath.Join(t.TempDir(), "fresh.jsonl")}
	sources = append(sources, &fresh) // listed, not in the index

	k := readKnownSources(root, meta, sources)
	own := map[string]*byte{}
	for _, s := range sources {
		own[s.Path] = unsafe.StringData(s.Path)
	}
	for path := range k.at {
		if at, ok := own[path]; ok && unsafe.StringData(path) != at {
			t.Errorf("a copy of %s is held", filepath.Base(path))
		}
	}
	for path, w := range want {
		if got, ok := k.known(path); !ok || got != w {
			t.Errorf("%s: %+v, %v; the index has %+v", filepath.Base(path), got, ok, w)
		}
	}
	if _, ok := want[gone.Path]; !ok {
		t.Fatal("the file no longer listed wasn't in the index")
	}
	if got, ok := k.known(fresh.Path); ok {
		t.Errorf("a file the index hasn't is known: %+v", got)
	}
	if got, ok := k.known("no such file"); ok {
		t.Errorf("a file neither listed nor in the index is known: %+v", got)
	}
	if err := os.Remove(requestDiskPath()); err != nil {
		t.Fatal(err)
	}
	if k := readKnownSources(root, meta, sources); k.at != nil || k.of != nil {
		t.Errorf("no index, and %d files held", len(k.at))
	}
	if _, ok := (knownSources{}).known(fresh.Path); ok {
		t.Error("a file is known before the index is read")
	}
}
