package provider

import (
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
)

// A provider's decision models are filled in with their vendor's facts in
// the list built for the call, not a copy of it, and a provider that
// decides copies its chat list only when a decision model is among it:
// the deciders are listed twice a load of the Routing page, and each
// copied lists nothing needed.
func TestDecideListsCopiedOnce(t *testing.T) {
	p := decideListHome(t) // OpenRouter: 485 chat models, 48 decision ones
	one := uint64(unsafe.Sizeof(catalog.Model{}))

	ms := p.decideModels()
	if len(ms) != 48 || ms[0].ID != "decide/model-0" {
		t.Fatalf("decision models: %d, first %+v", len(ms), ms[0])
	}
	ms[0].Name = "changed"
	if again := p.decideModels(); again[0].Name == "changed" {
		t.Fatal("a change to one call's decision models reached the next call's")
	}
	listed := bytesPer(func() { p.decideListed() })
	facts := bytesPer(func() { p.decideModels() })
	t.Logf("decision list %d B, with facts %d B (a copy is %d B)", listed, facts, 48*one)
	if facts >= listed+48*one/2 {
		t.Errorf("filling in the facts took %d B over the list's %d B: a copy of it (%d B)", facts-listed, listed, 48*one)
	}

	// no Jev among the chat models: the list as built, uncopied
	chat := p
	chat.Decide = ""
	for _, m := range p.Available() {
		if p.isDecision(m) && !p.ChatsToo(m.ID) {
			t.Fatalf("%s is a decision model among the chat ones", m.ID)
		}
	}
	// as a request reads them: its reads held (provider.Hold, filememo)
	held := func(f func()) func() {
		return func() {
			defer Hold()()
			defer filememo.Hold()()
			f()
		}
	}
	plain := bytesPer(held(func() { chat.Available() }))
	deciding := bytesPer(held(func() { p.Available() }))
	t.Logf("chat list %d B; of a provider that decides %d B (a copy is %d B)", plain, deciding, 485*one)
	if deciding >= plain+485*one/2 {
		t.Fatalf("a provider that decides took %d B more for its chat list (%d B): a copy of it (%d B)", deciding-plain, plain, 485*one)
	}
}
