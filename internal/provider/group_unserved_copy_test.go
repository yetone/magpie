package provider

import (
	"fmt"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
)

// The groups an agent's lists leave out are looked for in its catalog as
// kept, not a copy of it: the GUI's state asks for every agent each poll,
// and each copied the agent's whole catalog to read a few groups from it.
func TestUnservedGroupsCopyNoCatalog(t *testing.T) {
	isolate(t)
	unservedHome(t, "deepseek-agents/deepseek-v4.1-flash")
	const chat = "http://box.invalid/v1"
	// a live list this long is offered a few at a time unless the user
	// picked its models: these are all picked
	var ms []catalog.Model
	var ids []string
	for i := range 400 {
		ms = append(ms, catalog.Model{ID: fmt.Sprintf("m%d", i), Context: 128000})
		ids = append(ids, ms[i].ID)
	}
	if err := Save(Provider{ID: "box", Name: "Box", Key: "k", Chat: chat, Models: ids}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("box", chat, ms); err != nil {
		t.Fatal(err)
	}
	fetchedEarlier(t, catalog.LivePath("box"))
	if err := SwitchGroup("x-grok-agent", false); err != nil {
		t.Fatal(err)
	}

	shown, hidden := CatalogFor("codex")
	if len(shown) < 400 {
		t.Fatalf("codex's catalog: %d entries, want the box's 400 among them", len(shown))
	}
	if u, ok := whyOf("codex", "x-grok-agent"); !ok || u.Why != WhyGroupOff {
		t.Fatalf("x-grok-agent: %+v %v, want it said switched off", u, ok)
	}
	if u, ok := whyOf("codex", "deepseek-api-agents"); !ok || u.Why != "" {
		t.Fatalf("deepseek-api-agents: %+v %v, want it offered", u, ok)
	}

	held := func() {
		defer Hold()()
		defer filememo.Hold()()
		UnservedGroups("codex")
	}
	// counted, not measured: TotalAlloc is the whole process's, and in a
	// whole-package run what earlier tests left running allocates in the
	// same window (#9723); the bytes are logged for the record
	n := catalogsCopied.Load()
	held()
	if n := catalogsCopied.Load() - n; n != 0 {
		t.Errorf("UnservedGroups copied codex's catalog %d times, want none", n)
	}
	copied := uint64(len(shown)+len(hidden)) * uint64(unsafe.Sizeof(Entry{}))
	t.Logf("UnservedGroups %d B; a copy of codex's catalog is %d B", bytesPer(held), copied)
}
