package fasttools

import (
	"bytes"
	"math/rand"
	"testing"
	"time"
)

// A file of a project is as its author wrote it. Text looked for in any
// case was looked for in each case of its first letter from every place
// anew, so a file of 2 MB of capitals took 24 s and held a processor.
func TestFoldSearchReadsOnce(t *testing.T) {
	for _, c := range []byte("Aa") {
		b, best := bytes.Repeat([]byte{c}, maxSearchFile), time.Hour
		for range 3 {
			at := time.Now()
			if containsFoldASCII(b, []byte("api")) {
				t.Fatal("found where it isn't")
			}
			if best = min(best, time.Since(at)); best < 3*time.Second {
				break
			}
		}
		if best >= 3*time.Second {
			t.Errorf("2 MB of %c took %v", c, best)
		}
	}
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		b := make([]byte, r.Intn(24))
		for i := range b {
			b[i] = "abAB_"[r.Intn(5)]
		}
		w := make([]byte, 1+r.Intn(4))
		for i := range w {
			w[i] = "ab_"[r.Intn(3)]
		}
		if got, want := containsFoldASCII(b, w), bytes.Contains(bytes.ToLower(b), w); got != want {
			t.Fatalf("%q in %q: %v, want %v", w, b, got, want)
		}
	}
}
