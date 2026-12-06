package davsync

import (
	"context"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #9123 (ManTouMT): b never arranged its providers or routing groups, and
// a Restore, or a sync, brought in the order a put them in. Undo puts back
// the order b had, which is none, as it puts back the rest.
func TestUndoPutsBackOrdersNeverArranged(t *testing.T) {
	orders := func() (ps, gs []string) {
		ps, _ = provider.StoredOrder()
		gs, _ = provider.StoredGroupOrder()
		return
	}
	for _, how := range []string{"restore", "sync"} {
		t.Run(how, func(t *testing.T) {
			fake, cfg := scopeServer(t)
			ctx := context.Background()
			a, b := newComputer(t), newComputer(t)
			a.use(t)
			for _, id := range []string{"pa", "pb"} {
				if err := provider.Save(provider.Provider{ID: id, Name: id, Chat: "https://" + id + "/v1", Key: "k", Models: []string{"m1"}}); err != nil {
					t.Fatal(err)
				}
			}
			for _, id := range []string{"alpha", "beta"} {
				if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: []string{"pa/m1", "pb/m1"}}); err != nil {
					t.Fatal(err)
				}
			}
			Configure(cfg)
			syncOK(t)
			b.use(t)
			Configure(cfg)
			syncOK(t)
			Dismiss()
			if ps, gs := orders(); len(ps) != 0 || len(gs) != 0 {
				t.Fatalf("b arranged before a did: %v %v", ps, gs)
			}

			a.use(t)
			if err := provider.SetOrder([]string{"pb", "pa"}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SetGroupOrder([]string{"beta", "alpha"}); err != nil {
				t.Fatal(err)
			}
			syncOK(t)
			b.use(t)
			var back []string
			var err error
			if how == "restore" {
				if _, err := Restore(ctx); err != nil {
					t.Fatal(err)
				}
			} else {
				syncOK(t)
			}
			if ps, gs := orders(); !slices.Equal(ps[:2], []string{"pb", "pa"}) || !slices.Equal(gs[:2], []string{"beta", "alpha"}) {
				t.Fatalf("a's order not brought in: %v %v", ps, gs)
			}
			if how == "restore" {
				back, err = Undo()
			} else {
				back, err = UndoSync(false)
			}
			if err != nil || !slices.Contains(back, "providers") {
				t.Fatalf("undone %v: %v", back, err)
			}
			if ps, gs := orders(); len(ps) != 0 || len(gs) != 0 {
				t.Fatalf("after the undo b keeps a's order: providers %v, groups %v", ps, gs)
			}
			_ = fake
		})
	}
}

// A provider kept on this computer alone is in no copy's order: an undo
// to an order never arranged keeps its place, and takes the rest out.
func TestPutBackOrderKeepsThisComputers(t *testing.T) {
	newComputer(t).use(t)
	for _, p := range []provider.Provider{
		{ID: "pa", Name: "pa", Chat: "https://pa/v1", Key: "k"},
		{ID: "mine", Name: "mine", Chat: "https://mine/v1", Key: "k", ThisDevice: true},
		{ID: "pb", Name: "pb", Chat: "https://pb/v1", Key: "k"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetOrder([]string{"pb", "mine", "pa"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.PutBackOrder(nil); err != nil {
		t.Fatal(err)
	}
	if ps, _ := provider.StoredOrder(); !slices.Equal(ps, []string{"mine"}) {
		t.Fatalf("order %v, want this computer's alone", ps)
	}
}
