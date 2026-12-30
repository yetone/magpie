package agent

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// thinkingAlma is an Alma on magpie's think/astra, whose vendor lists
// efforts for it. set edits the overrides Alma has for the model, as its
// Model Options do, and got reads them.
func thinkingAlma(t *testing.T, efforts ...string) (f *fakeAlma, a *Agent, set func(func(map[string]any)), got func(key string) string) {
	t.Helper()
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "think", Name: "Think", Chat: "https://example.test/v1", Key: "key",
		Models: []string{"astra"}}); err != nil {
		t.Fatal(err)
	}
	listThinking(t, 400000, efforts...)
	f, a = startAlma(t), alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("model", "magpie/think/astra"); err != nil {
		t.Fatal(err)
	}
	f.takeWrites()
	model := func() map[string]any {
		t.Helper()
		for _, p := range f.providers {
			av, _ := p["availableModels"].([]any)
			for _, m := range av {
				if o, _ := m.(map[string]any); p["name"] == "magpie" && o["id"] == "think/astra" {
					return o
				}
			}
		}
		t.Fatalf("think/astra not in Alma: %v", f.providers)
		return nil
	}
	set = func(edit func(map[string]any)) {
		t.Helper()
		o, _ := model()["capabilityOverrides"].(map[string]any)
		if o == nil {
			t.Fatal("no overrides")
		}
		edit(o)
	}
	got = func(key string) string {
		t.Helper()
		o, _ := model()["capabilityOverrides"].(map[string]any)
		b, _ := json.Marshal(o[key])
		return string(b)
	}
	return f, a, set, got
}

func listThinking(t *testing.T, context int, efforts ...string) {
	t.Helper()
	if err := catalog.SaveLive("think", "https://example.test/v1", []catalog.Model{{ID: "astra", Efforts: efforts, Context: context}}); err != nil {
		t.Fatal(err)
	}
}

// syncedAlma syncs and reports how many writes Alma got.
func syncedAlma(t *testing.T, f *fakeAlma, a *Agent) int {
	t.Helper()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	return len(f.takeWrites())
}

// What the user set on a model in Alma stays at every sync after, and is no
// difference to write again; what magpie wrote follows the vendor.
func TestAlmaKeepsTheUsersLevels(t *testing.T) {
	f, a, set, got := thinkingAlma(t, "low", "medium", "high")
	set(func(o map[string]any) { o["reasoningLevels"] = []any{"high"} })
	if n := syncedAlma(t, f, a); n != 0 || got("reasoningLevels") != `["high"]` {
		t.Fatalf("%d writes, levels %s", n, got("reasoningLevels"))
	}

	// the vendor lists another window: that is written, the levels stay
	listThinking(t, 500000, "low", "medium", "high", "xhigh")
	if n := syncedAlma(t, f, a); n != 1 || got("reasoningLevels") != `["high"]` || got("contextWindow") != "500000" {
		t.Fatalf("%d writes, levels %s, window %s", n, got("reasoningLevels"), got("contextWindow"))
	}
	if n := syncedAlma(t, f, a); n != 0 || got("reasoningLevels") != `["high"]` {
		t.Fatalf("again: %d writes, levels %s", n, got("reasoningLevels"))
	}

	// a window of the user's too
	set(func(o map[string]any) { o["contextWindow"] = 128000.0 })
	if n := syncedAlma(t, f, a); n != 0 || got("contextWindow") != "128000" {
		t.Fatalf("%d writes, window %s", n, got("contextWindow"))
	}

	// back to automatic in Alma, which takes the override out: magpie's
	// again, and following the vendor from there
	set(func(o map[string]any) { delete(o, "reasoningLevels") })
	if n := syncedAlma(t, f, a); n != 1 || got("reasoningLevels") != `["low","medium","high","xhigh"]` {
		t.Fatalf("automatic: %d writes, levels %s", n, got("reasoningLevels"))
	}
	listThinking(t, 500000, "low", "high")
	if n := syncedAlma(t, f, a); n != 1 || got("reasoningLevels") != `["low","high"]` || got("contextWindow") != "128000" {
		t.Fatalf("vendor's change: %d writes, levels %s, window %s", n, got("reasoningLevels"), got("contextWindow"))
	}
}

// The first sync of a magpie that has nothing on record can't tell its own
// old levels from the user's: levels with persistent are the user's, as no
// magpie had written that one, and any other are magpie's, brought up to
// date. From then on there is a record.
func TestAlmaLevelsWithNoRecord(t *testing.T) {
	f, a, set, got := thinkingAlma(t, "low", "medium", "high")
	forget("alma.wrote")
	set(func(o map[string]any) { o["reasoningLevels"] = []any{"low"} })
	if n := syncedAlma(t, f, a); n != 1 || got("reasoningLevels") != `["low","medium","high"]` {
		t.Fatalf("an older magpie's: %d writes, levels %s", n, got("reasoningLevels"))
	}

	forget("alma.wrote")
	set(func(o map[string]any) { o["reasoningLevels"] = []any{"high", "persistent"} })
	for range 2 {
		if n := syncedAlma(t, f, a); n != 0 || got("reasoningLevels") != `["high","persistent"]` {
			t.Fatalf("the user's: %d writes, levels %s", n, got("reasoningLevels"))
		}
	}

	// nothing to write is put on record too
	forget("alma.wrote")
	set(func(o map[string]any) { o["reasoningLevels"] = []any{"low", "medium", "high"} })
	if n := syncedAlma(t, f, a); n != 0 {
		t.Fatalf("%d writes", n)
	}
	set(func(o map[string]any) { o["reasoningLevels"] = []any{"medium"} })
	if n := syncedAlma(t, f, a); n != 0 || got("reasoningLevels") != `["medium"]` {
		t.Fatalf("set after: %d writes, levels %s", n, got("reasoningLevels"))
	}
}
