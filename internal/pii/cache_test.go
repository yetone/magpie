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

// A score written to the file and read back reaches the same thresholds as
// before: the file has a float32 of it (#12081).
func TestCacheFileScoresReachTheSameThreshold(t *testing.T) {
	at := []float64{0.5, 0.55, 0.6, 0.65, 0.7, 0.75, 0.8, 0.85, 0.9, 0.95}
	c := newLRU(1)
	var fs []redact.Found
	for i, score := range at {
		fs = append(fs, redact.Found{Start: i, End: i + 1, Label: "private_person", Score: score})
	}
	c.put(sumOf("text"), fs)
	es, err := decodeCache(encodeCache(c))
	if err != nil || len(es) != 1 || len(es[0].fs) != len(at) {
		t.Fatalf("read back %v, %v", es, err)
	}
	for i, f := range es[0].fs {
		for _, least := range at {
			if was, is := redact.AtLeast(at[i], least), redact.AtLeast(f.Score, least); was != is || was != (at[i] >= least) {
				t.Errorf("%v under a threshold of %v: %v as answered, %v from the file", at[i], least, was, is)
			}
		}
	}
}
