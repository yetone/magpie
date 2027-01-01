package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// Speaks is what speaking yields, in its order, as the caller's own
// list, and nothing (nil) for a provider that speaks nothing.
func TestSpeaksAsSpeaking(t *testing.T) {
	for _, p := range []Provider{
		{},
		{Chat: "https://relay.example/v1"},
		{Chat: "https://relay.example/v1", Responses: "https://relay.example/v1", Anthropic: "https://relay.example", Gemini: "https://relay.example/gemini"},
		{Anthropic: "https://relay.example"},
	} {
		var want []Protocol
		for pr := range p.speaking {
			want = append(want, pr)
		}
		got := p.Speaks()
		if !slices.Equal(got, want) || (got == nil) != (want == nil) {
			t.Fatalf("Speaks() = %#v, want %#v", got, want)
		}
		if len(got) > 0 {
			got[0] = "changed"
			if again := p.Speaks(); again[0] != want[0] {
				t.Fatalf("a caller's change to Speaks reached the next call: %v", again)
			}
		}
	}
}

// A provider's protocols are one list made once, not one grown a
// protocol at a time.
func TestSpeaksMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("allocations are counted without -race")
	}
	p := Provider{Chat: "https://relay.example/v1", Responses: "https://relay.example/v1", Anthropic: "https://relay.example", Gemini: "https://relay.example/gemini"}
	if n := testenv.AllocsPerRun(100, func() { _ = p.Speaks() }); n != 1 {
		t.Errorf("Speaks of a provider of four protocols: %v allocations, want 1", n)
	}
	if n := testenv.AllocsPerRun(100, func() { _ = (&Provider{}).Speaks() }); n != 0 {
		t.Errorf("Speaks of a provider of none: %v allocations, want none", n)
	}
}
