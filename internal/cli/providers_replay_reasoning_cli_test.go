package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderSetReplayReasoning(t *testing.T) {
	p := provider.Provider{ID: "local", Name: "Local", Key: "k", Chat: "http://127.0.0.1:18080/v1"}
	for _, c := range []struct {
		v    string
		want bool
	}{{"on", true}, {"yes", true}, {"off", false}, {"default", false}} {
		if err := applyPairs(&p, []string{"replay-reasoning=" + c.v}); err != nil || p.ReplayReasoning != c.want {
			t.Fatalf("replay-reasoning=%s: %v, got %v", c.v, err, p.ReplayReasoning)
		}
	}
	p.ReplayReasoning = true
	if err := applyPairs(&p, []string{"replay-reasoning=maybe"}); err == nil || !p.ReplayReasoning {
		t.Fatalf("replay-reasoning=maybe taken: %v, got %v", err, p.ReplayReasoning)
	}
}
