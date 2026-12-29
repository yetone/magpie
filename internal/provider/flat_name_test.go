package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"math/rand"
	"strings"
	"testing"
)

// A tool is offered under the same name on every request of a
// conversation, whichever version of magpie sends it: a namespace of any
// length a real one has keeps the name it always had, and long ones that
// differ anywhere an API could tell them apart have names of their own.
func TestFlatNameStays(t *testing.T) {
	was := func(namespace, name string) string {
		flat := namespace + "__" + name
		if len(flat) <= 64 {
			return flat
		}
		sum := sha256.Sum256([]byte(namespace + "\x00" + name))
		return flat[:55] + "_" + hex.EncodeToString(sum[:4])
	}
	r := rand.New(rand.NewSource(1))
	word := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "abcdefgh_"[r.Intn(9)]
		}
		return string(b)
	}
	for range 20000 {
		space, name := word(r.Intn(80)), word(r.Intn(80))
		if got, want := FlatName(space, name), was(space, name); got != want {
			t.Fatalf("%q %q is %q, was %q", space, name, got, want)
		}
	}
	for _, n := range []int{61, 62, 63, 64, 512, 1023, 1024} {
		space := word(n)
		if got, want := FlatName(space, "read"), was(space, "read"); got != want {
			t.Errorf("a namespace of %d: %q, was %q", n, got, want)
		}
	}

	long := strings.Repeat("n", 5000)
	seen := map[string]string{}
	for what, q := range map[string][2]string{
		"one":              {long, "read"},
		"another tool":     {long, "write"},
		"a longer space":   {long + "n", "read"},
		"another end":      {long[1:] + "m", "read"},
		"a long tool name": {long, "read" + long},
		"one longer":       {long, "read" + long + "n"},
	} {
		got := FlatName(q[0], q[1])
		if len(got) != 64 {
			t.Errorf("%s: %q is %d long", what, got, len(got))
		}
		if o := seen[got]; o != "" {
			t.Errorf("%s and %s are both %q", what, o, got)
		}
		seen[got] = what
	}
}
