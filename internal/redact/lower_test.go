package redact

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// lowerASCII reads eight bytes at a time: every byte, in each of the eight
// places and beside every other kind of byte, comes out as it does alone.
func TestLowerASCIIKnowsEachByte(t *testing.T) {
	alone := func(s string) string {
		b := []byte(s)
		for i, c := range b {
			if 'A' <= c && c <= 'Z' {
				b[i] = c + 'a' - 'A'
			}
		}
		return string(b)
	}
	for c := range 256 {
		for n := range 20 {
			for at := 0; at <= n; at++ {
				for _, by := range []string{"a", "Z", "@", "[", "\x00", "\x7f", "\xc1", "\xff"} {
					s := strings.Repeat(by, at) + string([]byte{byte(c)}) + strings.Repeat(by, n-at)
					if got := lowerASCII(s); got != alone(s) {
						t.Fatalf("lowerASCII(%q) = %q, want %q", s, got, alone(s))
					}
				}
			}
		}
	}
	for _, s := range spotTexts(t) {
		if lowerASCII(s) != alone(s) {
			t.Fatalf("lowerASCII of a text of %d bytes differs from its bytes one by one", len(s))
		}
	}
	small := strings.Repeat("no capital here, ", 9)
	if n := testenv.AllocsPerRun(20, func() { lowerASCII(small) }); n != 0 {
		t.Errorf("a text with no capital was copied: %v allocations", n)
	}
}
