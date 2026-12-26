package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A model left out of Codex's list still answers what Codex asks of it:
// its memories name their model in Codex's own config, so Codex itself
// sends the id (#11568).
func TestCodexMemoriesOnAModelLeftOutOfItsList(t *testing.T) {
	fresh(t)
	session, picked := relayOn(t, "third"), relayOn(t, "fourth")
	if err := provider.SetHiddenModels("codex", []string{"fourth/gpt-6-astra"}); err != nil {
		t.Fatal(err)
	}
	was := CodexSideSet
	CodexSideSet = func(string) bool { return true }
	t.Cleanup(func() { CodexSideSet = was })
	s := New()
	if rec := codexCall(t, s, "third/gpt-6-astra", ""); rec.Code != 200 {
		t.Fatalf("the turn: %d %s", rec.Code, rec.Body.String())
	}
	if rec := codexCall(t, s, "fourth/gpt-6-astra", "memory_consolidation"); rec.Code != 200 {
		t.Fatalf("memories: %d %s", rec.Code, rec.Body.String())
	}
	if r := lastRoute(s); r.Moved != nil {
		t.Errorf("memories moved to %q (%s)", r.Moved.To, r.Moved.Why)
	}
	if a, b := len(session.requests()), len(picked.requests()); a != 1 || b != 1 {
		t.Errorf("the session's provider got %d requests, the one picked %d, want 1 and 1", a, b)
	}
}
