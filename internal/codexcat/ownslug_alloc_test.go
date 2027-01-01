package codexcat

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestOwnSlugWithoutCopies: the slug of Codex's own entry for a model,
// asked for every model of the Providers page, is read off its id
// without a copy, dated or not, where taking the date off through a
// regexp copied it each time.
func TestOwnSlugWithoutCopies(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	for _, id := range []string{"gpt-6-sol", "openai/gpt-6-sol-2026-05-01", "relay/gpt-6.1-sol-20260929"} {
		var got string
		if n := testenv.AllocsPerRun(100, func() { got = ownSlug(id) }); n != 0 {
			t.Errorf("ownSlug(%q): %v allocations, want none", id, n)
		}
		if got != "gpt-6-sol" && got != "gpt-6.1-sol" {
			t.Errorf("ownSlug(%q) = %q", id, got)
		}
	}
}
