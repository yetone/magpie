package gateway

import (
	"bytes"
	"testing"
)

// TestSpoolReadsAtItsSize: a spool gives back what it kept, in a buffer of
// just that size; ReadAll's doubling made one of up to twice it.
func TestSpoolReadsAtItsSize(t *testing.T) {
	for _, tc := range []struct {
		limit int64
		parts []int
	}{
		{-1, []int{1}},
		{-1, []int{511, 1, 4096, 70000}},
		{-1, []int{300000}},
		{1000, []int{600, 600}}, // cut at its limit
		{1000, []int{1000, 5}},
	} {
		s := &spool{limit: tc.limit, pattern: "magpie-spooltest-*"}
		var all []byte
		for i, n := range tc.parts {
			p := bytes.Repeat([]byte{byte('a' + i)}, n)
			s.add(p)
			all = append(all, p...)
		}
		want := all
		if tc.limit >= 0 && int64(len(want)) > tc.limit {
			want = want[:tc.limit]
		}
		name := s.f.Name()
		got, err := s.read()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%v: %d bytes, %v; want %d", tc, len(got), err, len(want))
		}
		if cap(got) != len(want) {
			t.Fatalf("%v: a buffer of %d for %d bytes", tc, cap(got), len(want))
		}
		if s.f != nil {
			t.Fatalf("%v: %s still open", tc, name)
		}
	}
	if got, err := (&spool{}).read(); got != nil || err != nil {
		t.Fatalf("an empty spool: %q %v", got, err)
	}
}
