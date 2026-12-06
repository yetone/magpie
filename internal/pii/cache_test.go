package pii

import (
	"reflect"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/redact"
)

// A cache file read back holds what was written, and the spans with one
// label share that label's bytes: a full cache has some 180,000 spans
// and a handful of labels.
func TestCacheFileLabelsAreShared(t *testing.T) {
	c := newLRU(10)
	want := map[[32]byte][]redact.Found{}
	for i, text := range []string{"one", "two", "three"} {
		fs := []redact.Found{
			{Start: 0, End: 3 + i, Label: "private_url", Score: 0.5},
			{Start: 4, End: 9, Label: string([]byte("private_person")), Score: 1},
			{Start: 10, End: 12 + i, Label: string([]byte("private_url")), Score: 0.25},
		}
		want[sumOf(text)] = fs
		c.put(sumOf(text), fs)
	}
	c.put(sumOf("none"), nil)
	es, err := decodeCache(encodeCache(c))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 4 {
		t.Fatalf("%d entries, want 4", len(es))
	}
	urls := map[*byte]bool{}
	for _, e := range es {
		if !reflect.DeepEqual(e.fs, want[e.k]) && !(len(e.fs) == 0 && want[e.k] == nil) {
			t.Fatalf("read back %v, want %v", e.fs, want[e.k])
		}
		for _, f := range e.fs {
			if f.Label == "private_url" {
				urls[unsafe.StringData(f.Label)] = true
			}
		}
	}
	if len(urls) != 1 {
		t.Fatalf("private_url is held %d times, want once", len(urls))
	}
}
