package gui

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A System One URL typed in the editor as the endpoint itself is tested,
// before a Save, at the root a Save keeps (bbdzdll15 on X: the test of
// OpenRouter's Jev asked …/systemone/systemone, a 404).
func TestTypedDecideIsItsRoot(t *testing.T) {
	saved := provider.Provider{ID: "or", Chat: "https://openrouter.ai/api/v1"}
	for in, want := range map[string]string{
		"https://openrouter.ai/api/v1/systemone": "https://openrouter.ai/api/v1",
		"openrouter.ai/api":                      "https://openrouter.ai/api/v1",
		"https://relay.example/v1/systemone/":    "https://relay.example/v1",
		"":                                       "",
	} {
		if got := typed(saved, provider.Provider{Decide: in}, nil, nil, nil, nil).Decide; got != want {
			t.Errorf("typed %q: asked at %q, want %q", in, got, want)
		}
	}
}
