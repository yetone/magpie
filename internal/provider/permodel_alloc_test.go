package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The Providers page asks each of these of every model of every list on
// each poll. None of them puts anything on the heap for a model whose
// answer it doesn't keep: the names a model is disabled or priced by, and
// the protocols a provider speaks, were each a slice made per model.
func TestPerModelLooksAllocateNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocations are counted without -race")
	}
	disabledHome(t)
	off := DisabledPattern()
	if n := testenv.AllocsPerRun(50, func() { off("a", "claude-fable-5") }); n != 0 {
		t.Errorf("DisabledPattern with nothing disabled allocated %v times a model", n)
	}
	if err := DisableModels("*mythos*"); err != nil {
		t.Fatal(err)
	}
	off = DisabledPattern()
	if got := off("a", "claude-mythos-5"); got != "*mythos*" {
		t.Fatalf("claude-mythos-5 disabled by %q, want *mythos*", got)
	}
	if got := off("a", "a/vendor/claude-mythos-5"); got != "*mythos*" {
		t.Fatalf("a model named with a vendor disabled by %q, want *mythos*", got)
	}
	// the provider's own name of the model ("a/claude-fable-5"), which a
	// pattern may name, and nothing else
	if n := testenv.AllocsPerRun(50, func() { off("a", "claude-fable-5") }); n > 1 {
		t.Errorf("DisabledPattern allocated %v times for a model it leaves on, want 1", n)
	}

	// models no list prices: the names looked up stay on the stack
	for _, id := range []string{"gpt-5.5", "unknown-model-9"} {
		if n := testenv.AllocsPerRun(50, func() { MakerPrice(id) }); n != 0 {
			t.Errorf("MakerPrice(%q) allocated %v times", id, n)
		}
	}

	p := Provider{ID: "r", Chat: "https://relay.invalid/v1", Anthropic: "https://relay.invalid"}
	if got := p.ModelTest(); got != "" {
		t.Fatalf("a relay's model test: %q", got)
	}
	if n := testenv.AllocsPerRun(50, func() { p.ModelTest() }); n != 0 {
		t.Errorf("ModelTest allocated %v times", n)
	}
}
