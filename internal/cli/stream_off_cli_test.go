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
		v    string
		want bool
	}{{"off", true}, {"on", false}, {"whole", true}, {"default", false}} {
		if err := applyPairs(&p, []string{"stream=" + c.v}); err != nil || p.StreamOff != c.want {
			t.Fatalf("stream=%s: %v, got %v", c.v, err, p.StreamOff)
		}
	}
	p.StreamOff = true
	if err := applyPairs(&p, []string{"stream=sometimes"}); err == nil || !p.StreamOff {
		t.Fatalf("stream=sometimes taken: %v", err)
	}
	if !p.AsksWhole() {
		t.Fatal("a keyed provider with stream=off doesn't ask whole")
	}
	a := provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{}, Chat: "https://x/v1"}
	if err := applyPairs(&a, []string{"stream=off"}); err == nil || a.StreamOff {
		t.Fatalf("an account took stream=off: %v", err)
	}
}
