package usageapi

import (
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Usage › Requests' filters send several picks of one kind, a line break
// apart (yapechan on Discord): the page lists any of them, each menu still
// lists every choice to add, a model's found group name is read per pick,
// and the costs take one provider's currency only when one is picked.
func TestLedgerPageSeveralPicks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, id := range []string{"ds-a", "ds-b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-flash"}}); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(-10 * time.Minute)
	for i, r := range []usage.Record{
		{Agent: "claude", Provider: "anthropic", Model: "claude-x"},
		{Agent: "codex", Provider: "openai", Model: "gpt-x"},
		{Agent: "pi", Provider: "relay", Model: "auto/deepseek-flash", Requested: "auto/deepseek-flash"},
	} {
		r.Time, r.Input, r.Status = at.Add(time.Duration(i)*time.Minute), 10, 200
		usage.Append(r)
	}
	agents := func(l Ledger) []string {
		var out []string
		for _, r := range l.Rows {
			out = append(out, r.Agent)
		}
		slices.Sort(out)
		return out
	}

	l := LedgerPage(usage.All, FilterOf(url.Values{"agent": {"claude\npi"}}), 0, 20)
	if got := agents(l); !slices.Equal(got, []string{"claude", "pi"}) {
		t.Fatalf("agents claude and pi listed %v", got)
	}
	var menu []string
	for _, a := range l.Agents {
		menu = append(menu, a.ID)
	}
	slices.Sort(menu)
	if !slices.Equal(menu, []string{"claude", "codex", "pi"}) {
		t.Fatalf("the agent menu, with two picked, offers %v; want every agent", menu)
	}

	l = LedgerPage(usage.All, FilterOf(url.Values{"model": {"gpt-x\ngroup/auto-deepseek-flash"}}), 0, 20)
	if got := agents(l); !slices.Equal(got, []string{"codex", "pi"}) {
		t.Fatalf("models gpt-x and the group listed %v", got)
	}

	l = LedgerPage(usage.All, FilterOf(url.Values{"provider": {"anthropic\nopenai"}}), 0, 20)
	if got := agents(l); !slices.Equal(got, []string{"claude", "codex"}) {
		t.Fatalf("providers anthropic and openai listed %v", got)
	}
	menu = nil
	for _, p := range l.Providers {
		menu = append(menu, p.ID)
	}
	if !slices.Contains(menu, "relay") {
		t.Fatalf("the provider menu, with two picked, offers %v; want relay to add", menu)
	}
	if l.Provider != "" {
		t.Fatalf("two providers' costs read in %q's currency", l.Provider)
	}
	if l = LedgerPage(usage.All, FilterOf(url.Values{"provider": {"openai"}}), 0, 20); l.Provider != "openai" {
		t.Fatalf("one provider's ledger says provider %q", l.Provider)
	}
}
