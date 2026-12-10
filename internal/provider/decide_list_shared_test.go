package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/catalog"
)

// decideListHome saves OpenRouter's lists as large as a real account's
// (485 chat models, 48 decision models), fetched an hour ago, and is the
// provider they're of.
func decideListHome(t testing.TB) Provider {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	save := func(id string, n int, prefix string) {
		var ms []catalog.Model
		for i := range n {
			ms = append(ms, catalog.Model{ID: fmt.Sprintf("%s/model-%d", prefix, i), Context: 128000})
		}
		if err := catalog.SaveLive(id, "https://openrouter.ai/api/v1", ms); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(catalog.LivePath(id), old, old); err != nil {
			t.Fatal(err)
		}
	}
	save("openrouter", 485, "vendor")
	save(decisionsID("openrouter"), 48, "decide")
	return Provider{ID: "openrouter", Key: "sk-or-test", Chat: "https://openrouter.ai/api/v1", Decide: "https://openrouter.ai/api/v1"}
}

// The looks at a provider's fetched lists that only read them, the
// decision list's every minute (KeepNewListed) and the chat list's for
// whether it marks decision models, read the list as kept, not a copy:
// each costs less than a tenth of a copy of the list.
func TestDecideLooksCopyNoList(t *testing.T) {
	p := decideListHome(t)
	if !p.On() || !p.listsDecisions() {
		t.Fatal("not a provider on that lists its decision models")
	}
	if p.decideListDue() {
		t.Fatal("decideListDue with a list of windows fetched: want false")
	}
	if p.liveMarksDecisions() {
		t.Fatal("liveMarksDecisions with no model marked: want false")
	}
	model := uint64(unsafe.Sizeof(catalog.Model{}))
	if got, list := bytesPer(func() { p.decideListDue() }), 48*model; got > list/10 {
		t.Fatalf("decideListDue allocated %d bytes a call; a copy of the list is %d", got, list)
	}
	if got, list := bytesPer(func() { p.liveMarksDecisions() }), 485*model; got > list/10 {
		t.Fatalf("liveMarksDecisions allocated %d bytes a call; a copy of the list is %d", got, list)
	}
}

// BenchmarkDecideListDue is KeepNewListed's minute look at OpenRouter's
// decision list, with liveMarksDecisions' look at its chat list.
func BenchmarkDecideListDue(b *testing.B) {
	p := decideListHome(b)
	p.decideListDue()
	b.ReportAllocs()
	for b.Loop() {
		p.decideListDue()
		p.liveMarksDecisions()
	}
}
