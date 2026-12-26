package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// codexListing signs Codex in on a list of its own, which list changes.
func codexListing(t *testing.T, ids ...string) (list func(ids ...string)) {
	t.Helper()
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	newFetches.Lock()
	newFetches.m = map[string]time.Time{}
	newFetches.Unlock()
	var has atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			w.WriteHeader(404)
			return
		}
		w.Write(codexListOf(has.Load().([]string)...))
	}))
	t.Cleanup(srv.Close)
	codexListedAt(t, srv.URL)
	codexSignedIn(t, home)
	list = func(ids ...string) {
		t.Helper()
		has.Store(ids)
		if _, err := providerNow(t, "codex").fetch(t.Context()); err != nil {
			t.Fatal(err)
		}
		forgetAccountCaches()
	}
	list(ids...)
	return list
}

func providerNow(t *testing.T, id string) *Provider {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// pickCodex saves the picks as an editor does, typed being those written
// in its add box.
func pickCodex(t *testing.T, picks, typed []string) {
	t.Helper()
	p := providerNow(t, "codex")
	p.Models, p.ByHand = picks, append(slices.Clone(p.ByHand), typed...)
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
}

// sleepy_bin_cat on X: gpt-5.6-sol left ChatGPT's list while its backend
// still answered it, and magpie wouldn't have it on the Codex subscription.
// One typed in while the list lacks it is offered in the catalog and can be
// set up; one picked while it was listed isn't once the list drops it
// (#4772), whatever else is saved after; typed again, it is.
func TestCodexModelTypedByHandOffered(t *testing.T) {
	list := codexListing(t, "gpt-5.5", "gpt-6-sol", "gpt-6-luna")
	offered := func(id string) bool {
		t.Helper()
		in := slices.ContainsFunc(Catalog(), func(e Entry) bool { return e.ID == "codex/"+id })
		if serves := providerNow(t, "codex").serves(id); serves != in {
			t.Errorf("%s: in the catalog %v, takes settings %v", id, in, serves)
		}
		return in
	}

	pickCodex(t, []string{"gpt-5.5", "gpt-6-sol"}, nil)
	list("gpt-6-sol", "gpt-6-luna")
	if offered("gpt-5.5") {
		t.Fatal("a pick the list dropped is offered (#4772)")
	}

	// typed beside it, the old pick still sent by an editor opened before
	pickCodex(t, []string{"gpt-5.5", "gpt-6-sol", "gpt-5.6-sol"}, []string{"gpt-5.6-sol"})
	if !offered("gpt-5.6-sol") {
		t.Error("a model typed in isn't offered")
	}
	if offered("gpt-5.5") {
		t.Error("typing one in brought an old pick back")
	}
	if err := SetModelEfforts("codex/gpt-5.6-sol", []string{"low", "high"}); err != nil {
		t.Errorf("its efforts: %v", err)
	}

	// it outlives a list fetched again and a save that says nothing of it
	list("gpt-6-sol", "gpt-6-luna")
	if err := SetModels("codex", []string{"gpt-6-luna", "gpt-5.5", "gpt-5.6-sol"}); err != nil {
		t.Fatal(err)
	}
	if !offered("gpt-5.6-sol") || offered("gpt-5.5") {
		t.Error("another save changed which are offered")
	}

	// the old pick typed again is the user's own choice now
	pickCodex(t, []string{"gpt-6-sol", "gpt-5.5", "gpt-5.6-sol"}, []string{"gpt-5.5"})
	if !offered("gpt-5.5") {
		t.Error("gpt-5.5 typed again isn't offered")
	}

	// unticked it is gone, and ticked again it is an old pick
	pickCodex(t, []string{"gpt-6-sol"}, nil)
	if p := providerNow(t, "codex"); len(p.ByHand) != 0 {
		t.Errorf("unticked, still kept as typed: %v", p.ByHand)
	}

	// one typed that the list has is a pick like any other
	pickCodex(t, []string{"gpt-6-sol", "gpt-6-luna"}, []string{"gpt-6-luna"})
	list("gpt-6-sol")
	if offered("gpt-6-luna") {
		t.Error("typed while listed and dropped since, it is offered (#4772)")
	}
}

// Another account of the subscription carries the ids typed, as it does
// the picks.
func TestTypedModelsGoWithThePicks(t *testing.T) {
	a := withPicks(Provider{ID: "codex", Account: &Account{listedOnly: true}}, Provider{Models: []string{"m"}, ByHand: []string{"m"}})
	if !a.typedByHand("m") {
		t.Fatal("the ids typed stayed behind")
	}
}

// Copilot is offered only what its list has as well (#371): a model typed
// in is offered there too, also once Copilot refused it, for its answer to
// be the one seen.
func TestCopilotModelTypedByHandOffered(t *testing.T) {
	p, up := student371Provider(t, false)
	p.Models = []string{"gpt-6-luna", "gpt-4.1"}
	if got := modelIDs(p.Exposed()); !slices.Equal(got, []string{"gpt-4.1"}) {
		t.Fatalf("exposed %q", got)
	}
	p.ByHand = []string{"gpt-6-luna"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	p = *providerNow(t, "copilot")
	if got := modelIDs(p.Exposed()); !slices.Equal(got, []string{"gpt-6-luna", "gpt-4.1"}) {
		t.Fatalf("typed in, exposed %q", got)
	}
	if code := up.send(t, context.Background(), p, `{"model":"gpt-6-luna","messages":[]}`); code != 400 || !copilotRefuses("gho_x", "gpt-6-luna") {
		t.Fatalf("Copilot answered %d", code)
	}
	if got := modelIDs(p.Exposed()); !slices.Equal(got, []string{"gpt-6-luna", "gpt-4.1"}) {
		t.Fatalf("refused, exposed %q", got)
	}
}

// Whose refusal goes for whose: ChatGPT accounts on one plan, both lists
// without the model.
func TestRefusedAlike(t *testing.T) {
	codexListing(t, "gpt-6-sol")
	on := func(user, plan string) Provider {
		return Provider{ID: "codex", Account: &Account{Agent: "codex", User: user, Plan: plan, listedOnly: true}}
	}
	keep := func(p Provider) Provider {
		if err := catalog.SaveLive(accountModels("codex", p.Account.User), CodexBase, []catalog.Model{{ID: "gpt-6-sol"}}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := keep(on("a@example.com", "plus")), keep(on("b@example.com", "Plus"))
	if !a.RefusedAlike(&b, "gpt-5.5") {
		t.Error("two Plus accounts whose lists lack the model")
	}
	if a.RefusedAlike(&b, "gpt-6-sol") {
		t.Error("a model their lists have")
	}
	if a.RefusedAlike(ptrTo(keep(on("c@example.com", "pro"))), "gpt-5.5") {
		t.Error("another plan's account")
	}
	if none := on("d@example.com", ""); none.RefusedAlike(ptrTo(keep(on("e@example.com", ""))), "gpt-5.5") {
		t.Error("accounts of no known plan")
	}
	if a.RefusedAlike(ptrTo(on("never-fetched@example.com", "plus")), "gpt-5.5") {
		t.Error("an account whose list was never fetched")
	}
	added := b
	added.AccountAdded = map[string][]string{"b@example.com": {"gpt-5.5"}}
	if a.RefusedAlike(&added, "gpt-5.5") {
		t.Error("an account the user added the model to")
	}
	other := b
	other.Account = &Account{Agent: "copilot", User: "b@example.com", Plan: "plus", unusable: func(string) bool { return false }}
	if a.RefusedAlike(&other, "gpt-5.5") {
		t.Error("a Copilot account")
	}
}
