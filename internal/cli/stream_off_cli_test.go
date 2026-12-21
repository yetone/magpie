package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// stream= sets whether a keyed provider's replies are asked whole
// (Jacknam23118929 on X: a relay whose Gemini streams hang); a signed-in
// account takes none.
func TestProviderSetStream(t *testing.T) {
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Gemini: "https://x/v1beta"}
	for _, c := range []struct {
		v         string
		off, only bool
	}{
		{"off", true, false},
		{"only", false, true},
		{"stream-only", false, true},
		{"on", false, false},
		{"whole", true, false},
		{"always", false, true},
		{"default", false, false},
	} {
		if err := applyPairs(&p, []string{"stream=" + c.v}); err != nil || p.StreamOff != c.off || p.StreamOnly != c.only {
			t.Fatalf("stream=%s: %v, got off=%v only=%v", c.v, err, p.StreamOff, p.StreamOnly)
		}
	}
	p.StreamOff, p.StreamOnly = true, false
	if err := applyPairs(&p, []string{"stream=sometimes"}); err == nil || !p.StreamOff || p.StreamOnly {
		t.Fatalf("stream=sometimes taken: %v", err)
	}
	if !p.AsksWhole() || p.AsksStreamOnly() {
		t.Fatal("a keyed provider with stream=off doesn't ask whole")
	}
	if err := applyPairs(&p, []string{"stream=only"}); err != nil || p.AsksWhole() || !p.AsksStreamOnly() {
		t.Fatalf("stream=only: %v whole=%v only=%v", err, p.AsksWhole(), p.AsksStreamOnly())
	}
	a := provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{}, Chat: "https://x/v1"}
	for _, v := range []string{"off", "only"} {
		if err := applyPairs(&a, []string{"stream=" + v}); err == nil || a.StreamOff || a.StreamOnly {
			t.Fatalf("an account took stream=%s: %v", v, err)
		}
	}
}
