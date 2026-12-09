package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// regionCo is a plugin provider whose vendor lists by where it is asked
// from, as Kiro does: from "cn" no Claude model.
func regionCo(region string) []plugin.Provider {
	p := plugin.Provider{ID: "regionco", Spec: "@magpie-community/regionco-auth", Name: "RegionCo", NPM: "@ai-sdk/openai-compatible"}
	if region != "cn" {
		p.Models = append(p.Models, plugin.Model{ID: "claude-sonnet-4.5", Name: "Claude Sonnet 4.5", NPM: "@ai-sdk/anthropic"})
	}
	p.Models = append(p.Models, plugin.Model{ID: "glm-5", Name: "GLM 5", NPM: "@ai-sdk/openai-compatible"})
	return []plugin.Provider{p}
}

// regionSetup installs regionCo, listed from region, picks picks of it,
// and has a read of its list (listPluginAgain) answer as the vendor does
// from *at, counting the reads.
func regionSetup(t *testing.T, region string, picks []string) (at *atomic.Value, reads *atomic.Int64) {
	t.Helper()
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": "@magpie-community/regionco-auth"}}})
	write("plugin-auth.json", map[string]any{"regionco": map[string]any{"type": "api", "key": "k"}})
	plugin.UseCached(regionCo(region))
	if picks != nil {
		if err := Save(Provider{ID: "regionco", Models: picks}); err != nil {
			t.Fatal(err)
		}
	}
	at, reads = &atomic.Value{}, &atomic.Int64{}
	at.Store(region)
	old := listPluginAgain
	listPluginAgain = func(ctx context.Context, p Provider) error {
		reads.Add(1)
		// as Refetch reads a plugin's list (models.go)
		before := plugin.Cached()
		plugin.UseCached(regionCo(at.Load().(string)))
		dropGonePluginPicks(before, plugin.Cached())
		return nil
	}
	t.Cleanup(func() {
		listPluginAgain = old
		plugin.UseCached(nil)
		leftLists.Lock()
		leftLists.of = nil
		leftLists.Unlock()
		missingReads.Lock()
		missingReads.of = nil
		missingReads.Unlock()
	})
	return at, reads
}

// relistFrom lists regionCo again from region, as the hourly relist
// does (KeepPluginsListed).
func relistFrom(region string) {
	before := plugin.Cached()
	plugin.UseCached(regionCo(region))
	dropGonePluginPicks(before, plugin.Cached())
}

// Kiro asked from China lists no Claude model. A relist made while the
// user's VPN was off set the Claude pick aside, and with the VPN on again
// a request for it was refused as an unknown model until the next hourly
// relist (ajyxqo8 on Discord). A request for it now has the list read
// again first, and is served once the vendor lists it; read again
// fruitlessly, the next read waits.
func TestRequestReadsAShortPluginListAgain(t *testing.T) {
	at, reads := regionSetup(t, "us", []string{"claude-sonnet-4.5", "glm-5"})
	if _, _, ok := Resolve("claude-sonnet-4.5"); !ok {
		t.Fatal("claude-sonnet-4.5 isn't served before the list shrank")
	}

	// the VPN off: the hourly relist lists from China
	relistFrom("cn")
	at.Store("cn")
	p, err := Find("regionco")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Models, []string{"glm-5"}) || !slices.Equal(p.Delisted, []string{"claude-sonnet-4.5"}) {
		t.Fatalf("picks %v, set aside %v", p.Models, p.Delisted)
	}
	if _, _, ok := Resolve("claude-sonnet-4.5"); ok {
		t.Fatal("a pick the list left out is still served")
	}

	// still in China: read once, nothing back, and not read again at once
	if !RelistForMissing(context.Background(), "claude-sonnet-4.5") || reads.Load() != 1 {
		t.Fatalf("the list wasn't read for a pick it left out: %d reads", reads.Load())
	}
	if _, _, ok := Resolve("claude-sonnet-4.5"); ok {
		t.Fatal("served though the list still leaves it out")
	}
	if RelistForMissing(context.Background(), "claude-sonnet-4.5") || reads.Load() != 1 {
		t.Fatalf("read again within its gap: %d reads", reads.Load())
	}
	missingReads.Lock()
	gap := missingReads.of["regionco"].gap
	missingReads.Unlock()
	if gap != missingGap {
		t.Fatalf("gap after a first fruitless read %v, want %v", gap, missingGap)
	}
	MissingReadSoonForTest("regionco")
	RelistForMissing(context.Background(), "claude-sonnet-4.5")
	missingReads.Lock()
	gap = missingReads.of["regionco"].gap
	missingReads.Unlock()
	if gap != 2*missingGap {
		t.Fatalf("gap after a second fruitless read %v, want %v", gap, 2*missingGap)
	}

	// a model no list had reads nothing
	if RelistForMissing(context.Background(), "gpt-9") || RelistForMissing(context.Background(), "glm-5") {
		t.Fatal("read for a model the list never left out")
	}
	if reads.Load() != 2 {
		t.Fatalf("%d reads, want 2", reads.Load())
	}

	// the VPN on again: the next request brings it back, spelled as the
	// group magpie finds for it spells it too
	at.Store("us")
	MissingReadSoonForTest("regionco")
	if !RelistForMissing(context.Background(), "claude-sonnet-4-5") {
		t.Fatal("the list wasn't read again")
	}
	got, model, ok := Resolve("claude-sonnet-4.5")
	if !ok || got.ID != "regionco" || model != "claude-sonnet-4.5" {
		t.Fatalf("Resolve after the list was read again: %s %s %v", got.ID, model, ok)
	}
	if p, _ := Find("regionco"); !slices.Contains(p.Models, "claude-sonnet-4.5") || len(p.Delisted) != 0 {
		t.Fatalf("the pick didn't come back: picks %v, set aside %v", p.Models, p.Delisted)
	}
	missingReads.Lock()
	gap = missingReads.of["regionco"].gap
	missingReads.Unlock()
	if gap != missingGap {
		t.Fatalf("gap after a read that brought it back %v, want %v", gap, missingGap)
	}
}

// What names a model the list left out: its id, provider/model, the group
// magpie finds for it (with an effort too), a group of the user's with it
// as a member; picked or not. A provider that acts only when asked is
// never read for it.
func TestMissingModelNamedEveryWay(t *testing.T) {
	regionSetup(t, "us", nil) // nothing picked: the vendor's whole list served
	if err := SaveGroup(Group{ID: "my-claude", Name: "My Claude", Members: []string{"regionco/claude-sonnet-4.5:high"}}); err != nil {
		t.Fatal(err)
	}
	relistFrom("cn")
	for _, asked := range []string{"claude-sonnet-4.5", "regionco/claude-sonnet-4.5", "group/auto-claude-sonnet-4-5", "group/auto-claude-sonnet-4-5:high", "group/my-claude", "claude-sonnet-4.5[1m]", "regionco/claude-sonnet-4-5"} {
		if got := missingIn(asked); !slices.Equal(got, []string{"regionco"}) {
			t.Errorf("missingIn(%q) = %v", asked, got)
		}
	}
	for _, asked := range []string{"glm-5", "gpt-9", "group/other", "other/claude-sonnet-4.5", ""} {
		if got := missingIn(asked); len(got) != 0 {
			t.Errorf("missingIn(%q) = %v", asked, got)
		}
	}

	askedOnly["regionco"] = true
	t.Cleanup(func() { delete(askedOnly, "regionco") })
	if got := missingIn("claude-sonnet-4.5"); len(got) != 0 {
		t.Errorf("a provider that acts only when asked would be read: %v", got)
	}
	delete(askedOnly, "regionco")

	// listed again, it is no longer missing
	relistFrom("us")
	if got := missingIn("claude-sonnet-4.5"); len(got) != 0 {
		t.Errorf("missingIn after it was listed again = %v", got)
	}
}

// Requests that arrive while a read runs wait for it rather than
// starting another, and a request that goes away doesn't end the read for
// the others.
func TestMissingModelReadOnceForMany(t *testing.T) {
	at, reads := regionSetup(t, "us", []string{"claude-sonnet-4.5", "glm-5"})
	relistFrom("cn")
	at.Store("us")
	held := make(chan struct{})
	started := make(chan struct{}, 1)
	inner := listPluginAgain
	listPluginAgain = func(ctx context.Context, p Provider) error {
		started <- struct{}{}
		select {
		case <-held:
		case <-ctx.Done():
			return ctx.Err()
		}
		return inner(ctx, p)
	}
	missingReads.Lock()
	waitingBefore := missingReads.waiting
	missingReads.Unlock()
	// the first asks and goes away while the read runs
	gone, cancel := context.WithCancel(context.Background())
	first := make(chan bool)
	go func() { first <- RelistForMissing(gone, "claude-sonnet-4.5") }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the list wasn't read")
	}
	var wg sync.WaitGroup
	results := make([]bool, 5)
	for i := range results {
		wg.Add(1)
		go func() { defer wg.Done(); results[i] = RelistForMissing(context.Background(), "claude-sonnet-4.5") }()
	}
	cancel()
	if <-first {
		t.Fatal("a request that went away was told its read was done")
	}
	// the read ends only once all five wait on it: one that came after
	// would find the model listed and rightly not wait
	for deadline := time.Now().Add(10 * time.Second); ; {
		missingReads.Lock()
		n := missingReads.waiting - waitingBefore
		missingReads.Unlock()
		if n == len(results) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d requests waited on the read", n, len(results))
		}
		time.Sleep(time.Millisecond)
	}
	close(held)
	wg.Wait()
	for i, r := range results {
		if !r {
			t.Fatalf("request %d wasn't told of the read it waited for", i)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Fatalf("%d reads for requests that came together, want 1", n)
	}
	if _, _, ok := Resolve("claude-sonnet-4.5"); !ok {
		t.Fatal("not served after the read")
	}
}
