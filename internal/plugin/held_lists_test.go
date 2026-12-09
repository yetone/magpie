package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// heldTagged is n repositories, each with an icon of size bytes, as the
// workflow's file gives them: most of the list is its data URIs.
func heldTagged(n, size int) []Tagged {
	l := make([]Tagged, n)
	for i := range l {
		r := fmt.Sprintf("o%d/r%d", i, i)
		l[i] = Tagged{Spec: "github:" + r, Repo: r, Package: fmt.Sprintf("p%d", i), Stars: n - i,
			Icon: "data:image/png;base64," + strings.Repeat(string(rune('A'+i%26)), size)}
	}
	return l
}

// taggedSettled is the drop a test armed, waited out: the list's gen
// moved on, so no timer of this test lets go of the next test's list.
func taggedSettled(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		taggedMu.Lock()
		taggedL, taggedAt, taggedWhy, taggedSaved = nil, time.Time{}, nil, false
		taggedGen++
		taggedMu.Unlock()
		_ = os.Remove(taggedCache())
	})
}

// standOnDisk writes l to plugin-github.json dated at, and has
// TaggedRepos read it back as a magpie started again would.
func standOnDisk(t *testing.T, l []Tagged, at time.Time) []Tagged {
	t.Helper()
	b, _ := json.Marshal(l)
	if err := os.MkdirAll(filepath.Dir(taggedCache()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(taggedCache(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(taggedCache(), at, at); err != nil {
		t.Fatal(err)
	}
	got, err := TaggedRepos(context.Background())
	if err != nil || len(got) != len(l) {
		t.Fatalf("read back %d of %d: %v", len(got), len(l), err)
	}
	return got
}

func heapInUse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// A list past its ten minutes is let go once plugin-github.json holds
// it: the ~9MB the day's report had parsed stayed for as long as magpie
// ran. What stands after is the disk's, as it was, stale, with why.
func TestTaggedLetGoPastItsTime(t *testing.T) {
	taggedSettled(t)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "")
	was := taggedDropAfter
	taggedDropAfter = 0
	t.Cleanup(func() { taggedDropAfter = was })

	base := heapInUse()
	want := heldTagged(400, 16<<10)
	// read back 3s before its ten minutes are up: room for a coarse
	// mtime and the measuring below
	standOnDisk(t, want, time.Now().Add(-taggedTTL+3*time.Second))
	want = nil
	taggedMu.Lock()
	stood := taggedL != nil
	taggedMu.Unlock()
	held := int64(heapInUse()) - int64(base)
	if !stood || held < 6<<20 {
		t.Fatalf("the list (stood %v) held %d bytes, not the ~6.4MB of icons it has", stood, held)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		taggedMu.Lock()
		l := taggedL
		taggedMu.Unlock()
		if l == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a list past its ten minutes, saved, wasn't let go")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if after := int64(heapInUse()) - int64(base); after > 1<<20 {
		t.Fatalf("let go, the heap still has %d bytes over before", after)
	}

	// what stands is the disk's, stale, so the Plugins page draws it and
	// asks again; why is still why
	taggedMu.Lock()
	taggedWhy = errors.New("search failed")
	taggedMu.Unlock()
	l, fresh, why := TaggedStanding()
	if len(l) != 400 || fresh || why == nil || why.Error() != "search failed" {
		t.Fatalf("standing after the drop: %d, fresh %v, why %v", len(l), fresh, why)
	}
}

// A list the disk doesn't hold as it is (the write failed) is kept: it
// is what GitHub said last, and nothing else has it.
func TestTaggedUnsavedKept(t *testing.T) {
	taggedSettled(t)
	was := taggedDropAfter
	taggedDropAfter = 0
	t.Cleanup(func() { taggedDropAfter = was })

	l := heldTagged(3, 8)
	taggedMu.Lock()
	standTagged(l, time.Now().Add(-taggedTTL+50*time.Millisecond), nil, false)
	gen := taggedGen
	taggedMu.Unlock()
	time.Sleep(300 * time.Millisecond)
	taggedMu.Lock()
	defer taggedMu.Unlock()
	if len(taggedL) != 3 || taggedGen != gen {
		t.Fatalf("an unsaved list was let go: %d", len(taggedL))
	}
}

// The dist index keeps each package's latest package.json, the one
// distInfo reads, and no other version's: an install takes a version's
// tarball and sha512 alone.
func TestDistKeepsTheLatestManifest(t *testing.T) {
	fakeDist(t, map[string][]string{"@magpie-community/kept": {"0.1.0", "0.1.1", "0.2.0"}}, false)
	info, ok, err := distInfo(context.Background(), "@magpie-community/kept")
	if err != nil || !ok || info.Version != "0.2.0" || info.Description != "from dist" {
		t.Fatalf("distInfo: %+v %v %v", info, ok, err)
	}
	distMu.Lock()
	p := distIdx.Packages["@magpie-community/kept"]
	distMu.Unlock()
	if len(p.Versions) != 3 {
		t.Fatalf("versions %d, not 3", len(p.Versions))
	}
	for v, x := range p.Versions {
		if x.File == "" || x.Integrity == "" {
			t.Fatalf("%s lost its tarball: %+v", v, x)
		}
		if (v == "0.2.0") != (x.Manifest != nil) {
			t.Fatalf("%s manifest %q", v, x.Manifest)
		}
	}
}
