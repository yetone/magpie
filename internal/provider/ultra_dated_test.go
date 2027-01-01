package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestOpenAIUltraWithoutCopies: whether OpenAI's API serves a model at
// Ultra, asked for every model the Providers page and each request look
// at, is answered without a copy of its id, where taking a snapshot's
// date off through a regexp copied it each time.
func TestOpenAIUltraWithoutCopies(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	for id, want := range map[string]bool{"gpt-6-astra": true, "gpt-6-astra-2026-09-14": true, "openai/gpt-6.2-sol-20260914": true, "gpt-6-luna": false, "gpt-6-astra-2026-9-14": false} {
		var got bool
		if n := testenv.AllocsPerRun(100, func() { got = OpenAIUltra(id) }); n != 0 {
			t.Errorf("OpenAIUltra(%q): %v allocations, want none", id, n)
		}
		if got != want {
			t.Errorf("OpenAIUltra(%q) = %v, want %v", id, got, want)
		}
	}
}
