package usageapi

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// Puremilk_chun on X: a pay-as-you-go DashScope key has no balance to
// read, so the Overview had no card for it at all. The summary now sums
// the period's calls by provider for it: every model of a provider set
// up and switched on, one group each; a provider switched off, one with
// no call in the period and one no longer set up are left out.
func TestSummarySumsCallsByProvider(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, p := range []provider.Provider{
		{ID: "qwen", Name: "Qwen (China)", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"qwen3-max", "qwen-plus"}},
		{ID: "paused", Name: "Paused", Key: "k2", Chat: "http://127.0.0.1:2/v1", Models: []string{"m"}, Off: true},
		{ID: "idle", Name: "Idle", Key: "k3", Chat: "http://127.0.0.1:3/v1", Models: []string{"m"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for i, r := range []usage.Record{
		{Provider: "qwen", Model: "qwen/qwen3-max", Input: 100, Output: 20},
		{Provider: "qwen", Model: "qwen/qwen3-max", Input: 50, Output: 5},
		{Provider: "qwen", Model: "qwen/qwen-plus", Input: 10, Output: 1},
		{Provider: "paused", Model: "paused/m", Input: 10, Output: 1},
		{Provider: "gone", Model: "gone/m", Input: 10, Output: 1},
	} {
		r.Time, r.Agent, r.Status = now.Add(-time.Duration(i+1)*time.Minute), "codex", 200
		usage.Append(r)
	}

	ps := State(usage.All).Providers
	if len(ps) != 1 {
		t.Fatalf("providers: %+v", ps)
	}
	q := ps[0]
	if q.ID != "qwen" || q.Name != "Qwen (China)" || q.Icon == "" {
		t.Fatalf("named %q %q icon %q", q.ID, q.Name, q.Icon)
	}
	if q.Calls != 3 || q.Input != 160 || q.Output != 26 {
		t.Fatalf("summed calls %d input %d output %d, want 3, 160, 26", q.Calls, q.Input, q.Output)
	}
}
