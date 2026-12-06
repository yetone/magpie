package agent

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// desktopFollowing sets Claude Desktop on magpie with v/a picked for sonnet,
// in a sandbox, and gives a look at the names its profile lists and the
// name a catalog ref is listed by.
func desktopFollowing(t *testing.T) (names func() []string, id func(ref string) string) {
	t.Helper()
	home, p := desktopSandbox(t)
	if err := provider.Save(provider.Provider{ID: "v", Name: "V", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	d := claudeDesktop(home)
	for _, kv := range [][2]string{{"provider", "magpie"}, {"sonnet", "v/a"}} {
		if err := d.Field(kv[0]).Set(kv[1]); err != nil {
			t.Fatal(err)
		}
	}
	names = func() []string {
		raw, ok := edit.GetJSONRaw(p.prof, "inferenceModels")
		if !ok {
			return nil
		}
		var list []map[string]any
		if json.Unmarshal([]byte(raw), &list) != nil {
			return nil
		}
		var out []string
		for _, e := range list {
			s, _ := e["name"].(string)
			out = append(out, s)
		}
		return out
	}
	id = func(ref string) string {
		t.Helper()
		for _, e := range provider.Catalog() {
			if e.ID == ref {
				return gateway.DesktopID(e)
			}
		}
		t.Fatalf("%s not in the catalog", ref)
		return ""
	}
	if n := names(); len(n) != 1 {
		t.Fatalf("v/a picked for sonnet, Desktop's list: %v", n)
	}
	return names, id
}

// withAgentFirst has the rounds sync a before every other agent.
func withAgentFirst(t *testing.T, a *Agent) {
	was := syncAgents
	syncAgents = func() []*Agent { return append([]*Agent{a}, All()...) }
	t.Cleanup(func() { syncAgents = was })
	stall := syncStall
	syncStall = 200 * time.Millisecond
	t.Cleanup(func() { syncStall = stall })
}

// listed waits for Desktop's list to name want, up to a bound far past
// what a round takes.
func listed(names func() []string, want string) bool {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if slices.Contains(names(), want) {
			return true
		}
	}
	return false
}

// An agent's sync that never ends (a file another program holds, a
// wsl.exe or a plugin's host that doesn't answer) held its round, and with
// it every round asked for after: models added in magpie never reached
// Claude Desktop's profile until magpie was restarted. The rounds go on
// without it now, the next one too, while it still hasn't ended.
func TestSyncCatalogGoesOnPastAStuckAgent(t *testing.T) {
	names, id := desktopFollowing(t)
	held := make(chan struct{})
	t.Cleanup(func() {
		close(held)
		SyncCatalogSettled()
	})
	// through synced, as a real agent's sync is: it is in edit.Filtered
	// for as long as it hangs
	withAgentFirst(t, &Agent{ID: "stuck", Name: "Stuck", Sync: func() error { <-held; return nil }})
	catalog.Changed = SyncCatalogSoon
	t.Cleanup(func() { catalog.Changed = nil })

	if err := provider.Save(provider.Provider{ID: "v", Name: "V", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if want := id("v/b"); !listed(names, want) {
		t.Fatalf("v/b added past a stuck agent, Desktop's list: %v", names())
	}
	// a round while it is still stuck
	if err := provider.Save(provider.Provider{ID: "w", Name: "W", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"c"}}); err != nil {
		t.Fatal(err)
	}
	if want := id("w/c"); !listed(names, want) {
		t.Fatalf("w added while an agent is still stuck, Desktop's list: %v", names())
	}
}

// An agent's sync that panicked in a round a request ran (net/http
// recovers it) left SyncCatalog running for good: every later change only
// asked for another round, and nothing ran one.
func TestSyncCatalogGoesOnPastAPanic(t *testing.T) {
	names, id := desktopFollowing(t)
	withAgentFirst(t, &Agent{ID: "panics", Name: "Panics", Sync: func() error { panic("a sync's bug") }})
	func() {
		defer func() { recover() }() // as net/http does
		SyncCatalog()
	}()
	catalog.Changed = SyncCatalog
	t.Cleanup(func() { catalog.Changed = nil })
	if err := provider.Save(provider.Provider{ID: "v", Name: "V", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if want := id("v/b"); !slices.Contains(names(), want) {
		t.Fatalf("v/b added after a sync panicked, Desktop's list: %v", names())
	}
}
