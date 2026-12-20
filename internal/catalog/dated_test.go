package catalog

import (
	"math/rand/v2"
	"regexp"
	"testing"
)

// TestTrimDatedAsTheRegexp: TrimDated takes off what the regexp the
// callers used took off, and nothing else, for dated and undated ids,
// near misses, non-ASCII digits, and random ids over the characters a
// date is made of.
func TestTrimDatedAsTheRegexp(t *testing.T) {
	re := regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{8})$`)
	ids := []string{
		"", "-", "gpt-6-astra", "gpt-6-astra-2026-09-14", "gpt-6-astra-20260914",
		"-2026-09-14", "-20260914", "2026-09-14", "20260914", "x2026-09-14",
		"gpt-6-astra-2026-9-14", "gpt-6-astra-2026-09-1", "gpt-6-astra-2026_09_14",
		"gpt-6-astra-2026091", "gpt-6-astra-202609145", "a-123456789",
		"claude-opus-4-5-20251101", "claude-opus-4-5-20251101[1m]",
		"gpt-6-astra-2026-09-14-2026-09-15", "gpt-6-astra-20260914-20260915",
		"gpt-6-astra-1234-56-78", "x-2026-12345678", "x-1234-5678",
		"gpt-6-astra-２０２６０９１４", "gpt-6-astra-2026-09-1٤",
		"openai/gpt-6.1-sol-2026-09-29", "deepseek-v4-1-flash-261214",
	}
	r := rand.New(rand.NewPCG(1, 2))
	const alphabet = "-0123456789ax"
	for range 200000 {
		b := make([]byte, r.IntN(16))
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		ids = append(ids, string(b))
	}
	for _, id := range ids {
		if got, want := TrimDated(id), re.ReplaceAllString(id, ""); got != want {
			t.Fatalf("TrimDated(%q) = %q, the regexp %q", id, got, want)
		}
	}
}
