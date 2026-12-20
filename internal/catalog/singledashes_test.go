package catalog

import (
	"math/rand/v2"
	"testing"
	"unicode"
)

// runeDashes is singleDashes as it was: a rune at a time, each asked of
// unicode.Is.
func runeDashes(k string) bool {
	for i, r := range k {
		switch {
		case r == '_' || r == '\t' || r == '\n' || r == '\f' || r == '\r' || unicode.Is(unicode.Zs, r):
			return false
		case r == '-' && i+1 < len(k) && k[i+1] == '-':
			return false
		}
	}
	return true
}

// singleDashes read a byte at a time tells what the rune walk did, for
// every rune alone and beside a dash, and for ids of any bytes, broken
// UTF-8 and no-break or ideographic spaces among them.
func TestSingleDashesBytesAsRunes(t *testing.T) {
	for r := rune(0); r <= 0x10FFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		for _, k := range []string{string(r), "a" + string(r) + "-", "-" + string(r), string(r) + "-"} {
			if got, want := singleDashes(k), runeDashes(k); got != want {
				t.Fatalf("%q: %v, the rune walk %v", k, got, want)
			}
		}
	}
	parts := []string{"a", "gpt", "-", "--", "_", " ", " ", "　", " ", "\xff", "\xe3\x80", "é", "5", ".", "\t", "\v", "/", "​"}
	rnd := rand.New(rand.NewPCG(2, 5))
	for range 200000 {
		k := ""
		for range rnd.IntN(8) {
			k += parts[rnd.IntN(len(parts))]
		}
		if got, want := singleDashes(k), runeDashes(k); got != want {
			t.Fatalf("%q: %v, the rune walk %v", k, got, want)
		}
	}
}
