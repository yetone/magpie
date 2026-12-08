package pii

import (
	"context"
	"crypto/sha256"
	"runtime"
	"strings"
	"testing"
)

// convoTexts is an agent's conversation as a request carries it: n texts of
// about size bytes, each a little different.
func convoTexts(n, size int) []string {
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, "turn "+string(rune('A'+i%26))+" Alice "+strings.Repeat("words go here ", size/14))
	}
	return out
}

// Every request looks up each of its texts by its hash, and the texts
// are a whole conversation each time. Hashing one copied it first: that
// was 2.9 GB of a live magpie's 111 GB in 10 hours. A look at texts
// already read copies none of them, and finds what was found.
func TestKnownHashesInPlace(t *testing.T) {
	r := newReader(t, 0)
	texts := convoTexts(40, 20<<10) // 800 KB
	want, err := r.find(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, s := range texts {
		total += len(s)
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	got, miss := r.known(texts, nil)
	runtime.ReadMemStats(&m1)
	if len(miss) != 0 {
		t.Fatalf("%d texts read before not known", len(miss))
	}
	for i := range want {
		if len(got[i]) != len(want[i]) || len(got[i]) == 0 {
			t.Fatalf("text %d: %v, found %v", i, got[i], want[i])
		}
	}
	if n := m1.TotalAlloc - m0.TotalAlloc; n > uint64(total/20) {
		t.Fatalf("a look at %d bytes of texts allocated %d", total, n)
	}
	// and the empty text hashes as it did
	if textSum("") != sha256Of(nil) || textSum("Alice") != sha256Of([]byte("Alice")) {
		t.Fatal("textSum isn't SHA-256")
	}
}

func BenchmarkKnown(b *testing.B) {
	r := newReader(b, 0)
	texts := convoTexts(40, 20<<10)
	if _, err := r.find(context.Background(), texts); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(40 * 20 << 10))
	b.ReportAllocs()
	for b.Loop() {
		r.known(texts, nil)
	}
}

func sha256Of(b []byte) [32]byte { return sha256.Sum256(b) }
