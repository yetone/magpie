package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// localIDHome is two relays of the user's own (zeewell on X): relay-a lists
// deepseek-v4.1-flash-1017 and both grok-4.6 and grok-4.6@500k, relay-b
// deepseek-v4.1-flash.
func localIDHome(t *testing.T) {
	t.Helper()
	azureHome(t)
	for _, r := range []struct {
		id  string
		ids []string
	}{
		{"relay-a", []string{"deepseek-v4.1-flash-1017", "grok-4.6", "grok-4.6@500k"}},
		{"relay-b", []string{"deepseek-v4.1-flash"}},
	} {
		base := "https://" + r.id + ".example.invalid/v1"
		if err := Save(Provider{ID: r.id, Name: r.id, Key: "sk-" + r.id, Chat: base}); err != nil {
			t.Fatal(err)
		}
		var ms []catalog.Model
		for _, id := range r.ids {
			ms = append(ms, catalog.Model{ID: id})
		}
		if err := catalog.SaveLive(r.id, base, ms); err != nil {
			t.Fatal(err)
		}
	}
}

func findProvider(t *testing.T, id string) Provider {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

func modelIDList(ms []catalog.Model) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

func setID(t *testing.T, ref, id string) string {
	t.Helper()
	replaced, changed, err := SetModelID(ref, id)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatalf("SetModelID(%q, %q) changed nothing", ref, id)
	}
	return replaced
}

// A model given an id is listed, resolved, found in a group with the
// other relay's model of that id, and asked for by its own id.
func TestModelIDListedAndAskedForByOwn(t *testing.T) {
	localIDHome(t)
	setID(t, "relay-a/deepseek-v4.1-flash-1017", "deepseek-v4.1-flash")
	setID(t, "relay-a/grok-4.6@500k", "grok-4.6")

	a := findProvider(t, "relay-a")
	// grok-4.6 of relay-a's own is not listed while @500k is listed by it
	if got, want := modelIDList(a.Available()), []string{"deepseek-v4.1-flash", "grok-4.6"}; !slices.Equal(got, want) {
		t.Fatalf("relay-a lists %v, want %v", got, want)
	}
	for local, own := range map[string]string{"deepseek-v4.1-flash": "deepseek-v4.1-flash-1017", "grok-4.6": "grok-4.6@500k"} {
		if got := a.OwnModelID(local); got != own {
			t.Errorf("OwnModelID(%s) = %s, want %s", local, got, own)
		}
		if got := UpstreamName(a, local); got != own {
			t.Errorf("UpstreamName(%s) = %s, want %s: the vendor is asked for its own id", local, got, own)
		}
		p, model, ok := Resolve("relay-a/" + local)
		if !ok || p.ID != "relay-a" || model != local {
			t.Errorf("Resolve(relay-a/%s) = %s %s %v", local, p.ID, model, ok)
		}
	}
	// an agent's old ref to the own id still resolves, asked for as is
	if p, model, ok := Resolve("relay-a/deepseek-v4.1-flash-1017"); !ok || p.ID != "relay-a" || UpstreamName(p, model) != "deepseek-v4.1-flash-1017" {
		t.Errorf("old ref: %s %s %v", p.ID, model, ok)
	}
	// relay-b's model of its own id is unchanged
	if got := UpstreamName(findProvider(t, "relay-b"), "deepseek-v4.1-flash"); got != "deepseek-v4.1-flash" {
		t.Errorf("relay-b asked for %s", got)
	}

	// the found group has both relays under the one id
	gid, ok := GroupFor("deepseek-v4.1-flash")
	if !ok {
		t.Fatal("no found group for deepseek-v4.1-flash")
	}
	_, ms, ok := FindGroup(gid)
	if !ok {
		t.Fatalf("FindGroup(%s)", gid)
	}
	var members []string
	for _, m := range ms {
		members = append(members, m.Provider.ID+"/"+m.Model)
	}
	slices.Sort(members)
	if want := []string{"relay-a/deepseek-v4.1-flash", "relay-b/deepseek-v4.1-flash"}; !slices.Equal(members, want) {
		t.Fatalf("%s has %v, want %v", gid, members, want)
	}

	// reset: listed by its own id again, nothing left in the settings
	if _, changed, err := SetModelID("relay-a/deepseek-v4.1-flash", ""); err != nil || !changed {
		t.Fatalf("reset: %v %v", changed, err)
	}
	if _, changed, err := SetModelID("relay-a/grok-4.6", "--reset"); err == nil || changed {
		t.Fatalf("a flag taken as an id: %v %v", changed, err)
	}
	setID(t, "relay-a/grok-4.6", "grok-4.6@500k")
	if got := modelIDList(ptrTo(findProvider(t, "relay-a")).Available()); !slices.Equal(got, []string{"deepseek-v4.1-flash-1017", "grok-4.6", "grok-4.6@500k"}) {
		t.Fatalf("after reset relay-a lists %v", got)
	}
	if ids := settings.Load().ModelIDs; len(ids) != 0 {
		t.Fatalf("after reset ModelIDs = %v", ids)
	}
}

// One id is one model of a provider: the latest given it has it, and the
// one before is listed by its own id again.
func TestModelIDLatestWins(t *testing.T) {
	localIDHome(t)
	setID(t, "relay-a/grok-4.6@500k", "grok")
	if replaced := setID(t, "relay-a/deepseek-v4.1-flash-1017", "grok"); replaced != "grok-4.6@500k" {
		t.Fatalf("replaced %q, want grok-4.6@500k", replaced)
	}
	a := findProvider(t, "relay-a")
	if got, want := modelIDList(a.Available()), []string{"grok", "grok-4.6", "grok-4.6@500k"}; !slices.Equal(got, want) {
		t.Fatalf("relay-a lists %v, want %v", got, want)
	}
	if got := a.OwnModelID("grok"); got != "deepseek-v4.1-flash-1017" {
		t.Fatalf("grok is %s", got)
	}

	// two rows of one save can't take one id
	if err := SetModelPrefs("relay-a", map[string]ModelPref{
		"grok-4.6":      {ID: refOf("x")},
		"grok-4.6@500k": {ID: refOf("x")},
	}); err == nil || !strings.Contains(err.Error(), "can't both be listed as x") {
		t.Fatalf("SetModelPrefs with one id twice: %v", err)
	}
}

func refOf[T any](v T) *T { return &v }

// What the user picked, grouped and set of the model goes to its new id,
// but a value they already have under that id stays theirs.
func TestModelIDMovesTheUsersRefs(t *testing.T) {
	localIDHome(t)
	a := findProvider(t, "relay-a")
	a.Models = []string{"deepseek-v4.1-flash-1017", "grok-4.6"}
	a.Contexts = map[string]int{"deepseek-v4.1-flash-1017": 64000}
	a.RateWindows = []RateWindow{{Start: "09:00", End: "12:00", Rate: 3,
		Models: []string{"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "grok-4.6"}}}
	if err := Save(a); err != nil {
		t.Fatal(err)
	}
	b := findProvider(t, "relay-b")
	b.Fallback = []string{"relay-a/deepseek-v4.1-flash-1017"}
	if err := Save(b); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "flash", Name: "Flash", Members: []string{"relay-b/deepseek-v4.1-flash", "relay-a/deepseek-v4.1-flash-1017"}}); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.HiddenModels = map[string][]string{"codex": {"relay-a/deepseek-v4.1-flash-1017"}}
	s.ModelOutputs = map[string]int{"relay-a/deepseek-v4.1-flash-1017": 8000}
	s.ModelNames = map[string]string{"relay-a/deepseek-v4.1-flash-1017": "old", "relay-a/deepseek-v4.1-flash": "Mine"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	var moved [][2]string
	old := ModelMoved
	ModelMoved = func(from, to string) error { moved = append(moved, [2]string{from, to}); return nil }
	t.Cleanup(func() { ModelMoved = old })

	setID(t, "relay-a/deepseek-v4.1-flash-1017", "deepseek-v4.1-flash")

	a = findProvider(t, "relay-a")
	if !slices.Equal(a.Models, []string{"deepseek-v4.1-flash", "grok-4.6"}) {
		t.Errorf("picks %v", a.Models)
	}
	if a.Contexts["deepseek-v4.1-flash"] != 64000 || len(a.Contexts) != 1 {
		t.Errorf("contexts %v", a.Contexts)
	}
	if got, want := a.RateWindows[0].Models, []string{"deepseek-v4.1-flash", "grok-4.6"}; !slices.Equal(got, want) {
		t.Errorf("rate-window model filters %v, want %v after a local ID rename", got, want)
	}
	if got := a.RateAtModel("deepseek-v4.1-flash", atLocal(2026, 10, 20, 10, 0)); got != 3 {
		t.Errorf("a provider's local model ID after a rename has rate %v, want 3", got)
	}
	if got := a.RateAtModel("deepseek-v4.1-flash-1017", atLocal(2026, 10, 20, 10, 0)); got != 3 {
		t.Errorf("a historical upstream model ID after a rename has rate %v, want 3", got)
	}
	if b := findProvider(t, "relay-b"); !slices.Equal(b.Fallback, []string{"relay-a/deepseek-v4.1-flash"}) {
		t.Errorf("fallback %v", b.Fallback)
	}
	g, _, ok := FindGroup(GroupPrefix + "flash")
	if !ok || !slices.Equal(g.Members, []string{"relay-b/deepseek-v4.1-flash", "relay-a/deepseek-v4.1-flash"}) {
		t.Errorf("group %v %v", g.Members, ok)
	}
	s = settings.Load()
	if got := s.HiddenModels["codex"]; !slices.Equal(got, []string{"relay-a/deepseek-v4.1-flash"}) {
		t.Errorf("hidden %v", got)
	}
	if s.ModelOutputs["relay-a/deepseek-v4.1-flash"] != 8000 {
		t.Errorf("outputs %v", s.ModelOutputs)
	}
	// the user's own value under the new id is never written over
	if s.ModelNames["relay-a/deepseek-v4.1-flash"] != "Mine" {
		t.Errorf("names %v", s.ModelNames)
	}
	if !slices.Equal(moved, [][2]string{{"relay-a/deepseek-v4.1-flash-1017", "relay-a/deepseek-v4.1-flash"}}) {
		t.Errorf("ModelMoved got %v", moved)
	}
}

// Only a provider of the user's own takes an id, and only one a model
// can have.
func TestModelIDRefused(t *testing.T) {
	localIDHome(t)
	for _, id := range []string{"a b", "x*", "-x", "group/flash"} {
		if _, changed, err := SetModelID("relay-a/grok-4.6", id); err == nil || changed {
			t.Errorf("id %q taken: %v", id, changed)
		}
	}
	if _, _, err := SetModelID("relay-a/nope", "x"); err == nil {
		t.Error("an unknown model took an id")
	}
	if !(&Provider{Account: &Account{}}).TakesModelIDs() {
		t.Error("an account takes no ids")
	}
	if (&Provider{Decide: "https://decide.example.invalid"}).TakesModelIDs() {
		t.Error("a provider that only decides takes ids")
	}
	if len(settings.Load().ModelIDs) != 0 {
		t.Fatalf("ModelIDs = %v", settings.Load().ModelIDs)
	}
}

// The picks of a provider's list (liveIDs) and its keys' models
// (Serving) are read by the id the model is listed by.
func TestModelIDServingAndPrice(t *testing.T) {
	localIDHome(t)
	setID(t, "relay-a/deepseek-v4.1-flash-1017", "deepseek-v4.1-flash")
	ids := liveIDs("relay-a")
	if !ids["deepseek-v4.1-flash"] || ids["deepseek-v4.1-flash-1017"] {
		t.Fatalf("liveIDs %v", ids)
	}
	a := findProvider(t, "relay-a")
	if ms := a.liveByID("deepseek-v4.1-flash"); len(ms) != 1 || ms[0].ID != "deepseek-v4.1-flash" {
		t.Fatalf("liveByID %v", ms)
	}
}

// An account's model listed by an id of the user's own (zeewell on X:
// SuperGrok's grok-4.6@500k as grok-4.6) is read by the vendor's id where
// the account's own say of it is: the account's picks kept from before,
// and the variant an Antigravity family goes out as at an effort.
func TestModelIDAtAnAccount(t *testing.T) {
	t.Cleanup(AntigravityBuiltinForTest()) // the retired built-in route
	prefsHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.LivePath("antigravity")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.LivePath("antigravity"), []byte(`{"models":[{"id":"flash-9-low"},{"id":"flash-9-high"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	s := settings.Load()
	s.ModelIDs = map[string]string{"antigravity/my-flash": "flash-9", "grok/grok-4.6": "grok-4.6@500k"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}

	g := Provider{ID: "grok", Account: &Account{Agent: "grok"}, AccountModels: map[string][]string{"a@b.c": {"grok-4.6@500k"}}}
	if own := g.OwnModelID("grok-4.6"); own != "grok-4.6@500k" {
		t.Fatalf("the account is asked for grok-4.6 by %q", own)
	}
	if !g.AccountServes("a@b.c", "grok-4.6") {
		t.Error("the account's pick of grok-4.6@500k doesn't serve it listed as grok-4.6")
	}
	if g.AccountServes("a@b.c", "grok-4.7") {
		t.Error("the account's picks serve a model it didn't pick")
	}

	wires := settings.Load().Wires()
	if got := SentNameOnIn(wires, "antigravity", "antigravity", "my-flash", "low"); got != "flash-9-low" {
		t.Errorf("flash-9 listed as my-flash, at low, goes out as %q; want flash-9-low", got)
	}
	if got, want := SentNameOnIn(wires, "antigravity", "antigravity", "my-flash", ""), AntigravitySentID("flash-9", ""); got != want {
		t.Errorf("flash-9 listed as my-flash, at no effort, goes out as %q; want the family's default %s", got, want)
	}
}

// An id the vendor is asked for is priced as itself when a model's price
// is read off it, even if the user lists another model by it: Grok Build's
// fast variant listed by its model's id, a Factory Fast Mode model by its
// base's, a Mythos by its Fable's, a model by the id of one listed by
// another id in turn, or two each by the other's (a hand-edited file). Read
// as the id the other model is listed by, it was priced as that model: the
// wrong one, or round and round until the stack ran out, as Open Design's
// -eco was (#8962, Lstions).
func TestOwnIDPricedAsItself(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "xai":{"id":"xai","models":{
	    "grok-4.7":{"id":"grok-4.7","cost":{"input":2,"output":6}}}},
	  "anthropic":{"id":"anthropic","models":{
	    "claude-opus-5-5":{"id":"claude-opus-5-5","cost":{"input":4,"output":20}},
	    "claude-opus-5":{"id":"claude-opus-5","cost":{"input":5,"output":25}},
	    "claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8,"output":40}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	s := settings.Load()
	s.ModelIDs = map[string]string{
		"grok/grok-4.7":              "grok-4.7-build-fast",
		"factory/claude-opus-5-5":    "claude-opus-5-5-fast",
		"anthropic/claude-fable-5.2": "claude-mythos-5.2",
		"chain/opus":                 "claude-opus-5-5",
		"chain/claude-opus-5-5":      "claude-opus-5",
		"swap/claude-opus-5-5":       "claude-opus-5",
		"swap/claude-opus-5":         "claude-opus-5-5",
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	type price struct {
		model   string
		in, out float64
	}
	for _, c := range []struct {
		name string
		p    Provider
		want []price
	}{
		// twice grok-4.7's
		{"grok", Provider{ID: "grok", Account: &Account{plugin: &plugin.Provider{ID: "grok"}}},
			[]price{{"grok-4.7", 4, 12}, {"grok-4.7-build-fast", 4, 12}}},
		// twice Opus 5.5's
		{"factory", Provider{ID: "factory", Account: &Account{plugin: &plugin.Provider{ID: "factory"}}},
			[]price{{"claude-opus-5-5", 8, 40}, {"claude-opus-5-5-fast", 8, 40}}},
		// Fable 5.2's
		{"mythos", Provider{ID: "anthropic", Name: "Claude"},
			[]price{{"claude-fable-5.2", 8, 40}, {"claude-mythos-5.2", 8, 40}}},
		{"chain", Provider{ID: "chain", Chat: "https://chain.example.invalid/v1"},
			[]price{{"opus", 4, 20}, {"claude-opus-5-5", 5, 25}}},
		{"swap", Provider{ID: "swap", Chat: "https://swap.example.invalid/v1"},
			[]price{{"claude-opus-5-5", 5, 25}, {"claude-opus-5", 4, 20}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !onSmallStack(t) {
				return
			}
			for _, w := range c.want {
				if pr, ok := c.p.ListPrice(w.model); !ok || pr.Input != w.in || pr.Output != w.out {
					t.Errorf("%s ListPrice(%q) = %+v, %v; want $%v/$%v", c.p.ID, w.model, pr, ok, w.in, w.out)
				}
			}
		})
	}
}

// A price is a model's own after one rename by the user and one by the
// vendor's rules (a fast variant its model's, -eco its flash's, a Mythos
// its Fable's), whatever each is listed by: every pair of the ids below
// listed one by the other, a whole circle of them at a time, on every
// provider that renames a model to price it and one that doesn't. A table
// that led back to where it came from ends too. The five loops of #8962
// (TestOwnIDPricedAsItself, TestOpenDesignEcoListedAsFlashPriced) are some
// of these.
func TestPriceNeverGoesRound(t *testing.T) {
	if !onSmallStack(t) {
		return
	}
	claudeHome(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "xai":{"id":"xai","models":{
	    "grok-4.7":{"id":"grok-4.7","cost":{"input":2,"output":6}}}},
	  "deepseek":{"id":"deepseek","models":{
	    "deepseek-v4.1-flash":{"id":"deepseek-v4.1-flash","cost":{"input":0.15,"output":0.6}}}},
	  "openai":{"id":"openai","models":{
	    "gpt-5.5":{"id":"gpt-5.5","cost":{"input":3,"output":18}}}},
	  "anthropic":{"id":"anthropic","models":{
	    "claude-opus-5-5":{"id":"claude-opus-5-5","cost":{"input":4,"output":20}},
	    "claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8,"output":40}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	at := func(id string) Provider {
		return Provider{ID: id, Account: &Account{plugin: &plugin.Provider{ID: id}}}
	}
	ps := []Provider{at("opendesign"), at("grok"), at("factory"), at("cursor"), at("copilot"), at("kiro"),
		{ID: "anthropic", Name: "Claude"}, {ID: "relay", Chat: "https://relay.example.invalid/v1"}}
	ids := []string{"deepseek-v4.1-flash-eco", "deepseek-v4.1-flash", "grok-4.7-build-fast", "grok-4.7",
		"claude-opus-5-5-fast", "claude-opus-5-5", "gpt-5.5-fast", "gpt-5.5", "claude-mythos-5.2", "claude-fable-5.2"}
	type found struct {
		pr catalog.Price
		ok bool
	}
	unnamed := map[string]found{}
	priced := 0
	for _, p := range ps {
		for _, id := range ids {
			pr, ok := p.ListPrice(id)
			unnamed[p.ID+"/"+id] = found{pr, ok}
			if ok {
				priced++
			}
		}
	}
	if priced < len(ps)*4 {
		t.Fatalf("%d of %d priced by their own ids: the test compares nothing", priced, len(ps)*len(ids))
	}
	check := func(what string, by int) {
		t.Helper()
		s := settings.Load()
		s.ModelIDs = map[string]string{}
		for _, p := range ps {
			for i, id := range ids {
				if by != 0 {
					s.ModelIDs[p.ID+"/"+id] = ids[(i+by)%len(ids)]
				}
			}
		}
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			for i, id := range ids {
				own := ids[(i+by)%len(ids)]
				want := unnamed[p.ID+"/"+own]
				if !want.ok {
					// the id it is listed by is what is left to go by
					want = unnamed[p.ID+"/"+id]
				}
				if pr, ok := p.ListPrice(id); ok != want.ok || !reflect.DeepEqual(pr, want.pr) {
					t.Errorf("%s: %s %s, %s's id here: %+v, %v; want %+v, %v", what, p.ID, id, own, pr, ok, want.pr, want.ok)
				}
				if pr, listed, _ := p.Pricer().Prices(&s, id); want.ok && (!listed || pr.Input != want.pr.Input) {
					t.Errorf("%s: %s %s, %s's id here, on the Providers page: %+v, %v; want %+v", what, p.ID, id, own, pr, listed, want.pr)
				}
			}
		}
	}
	for by := 1; by < len(ids); by++ {
		check(fmt.Sprintf("each listed by the id %d before", by), by)
	}
	// a table with a circle in it
	openDesignSame["deepseek-v4.1-flash"] = "deepseek-v4.1-flash-eco"
	t.Cleanup(func() { delete(openDesignSame, "deepseek-v4.1-flash") })
	for by := 0; by < len(ids); by++ {
		check(fmt.Sprintf("a table's circle, each listed by the id %d before", by), by)
	}
}

// What a vendor's own list says of a model's price (a remote magpie's,
// Copilot's, Kilo's and Cline's free marks, a plugin's price or free mark, a
// new-api relay's price page) and the hours it bills double in are read by
// the id the vendor is asked for, one step from the id the user lists the
// model by and never two: with m-a listed as opus and m-b as m-a, opus
// costs what m-a does and m-a what m-b does, and m-a has no price where the
// list gives m-b none, not m-a's (the class of #8962). A price the user set
// for the id they list it by still wins.
func TestOwnIDPricedFromTheVendorsList(t *testing.T) {
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		os.MkdirAll(settings.Dir(), 0o700)
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// what a plugin lists, not a fetched list
	var specs, plugins = []map[string]any{}, []plugin.Provider{}
	auth := map[string]any{}
	for id, list := range map[string]string{
		"acme":   `[{"id": "m-a", "cost": {"input": 1, "output": 2}}, {"id": "m-b", "cost": {"input": 3, "output": 4}}]`,
		"half":   `[{"id": "m-a", "cost": {"input": 1, "output": 2}}, {"id": "m-b"}]`,
		"gratis": `[{"id": "m-a", "free": true}, {"id": "m-b"}]`,
		// m-a is gone from the list since the user listed it as opus
		"gone":     `[{"id": "m-b", "cost": {"input": 3, "output": 4}}]`,
		"gonefree": `[{"id": "m-b", "free": true}]`,
	} {
		spec := "opencode-" + id + "-auth"
		specs = append(specs, map[string]any{"spec": spec})
		auth[id] = map[string]any{"type": "api", "key": id + "-key-1234"}
		plugins = append(plugins, plugin.Provider{ID: id, Spec: spec, Name: id,
			Methods:  []plugin.Method{{Type: "api", Label: "API key"}},
			Accounts: []plugin.Account{{Key: id, Type: "api"}},
			Models:   listedModels(t, list)})
	}
	write("plugins.json", map[string]any{"plugins": specs})
	write("plugin-auth.json", auth)
	plugin.UseCached(plugins)
	t.Cleanup(func() { plugin.UseCached(nil) })

	type want struct {
		in, out float64
		ok      bool
	}
	a, b, none, free := want{1, 2, true}, want{3, 4, true}, want{}, want{0, 0, true}
	priced := []catalog.Model{{ID: "m-a", Price: &catalog.Price{Input: 1, Output: 2}}, {ID: "m-b", Price: &catalog.Price{Input: 3, Output: 4}}}
	halfPriced := []catalog.Model{priced[0], {ID: "m-b"}}
	freeA, freeB := []catalog.Model{{ID: "m-a", Free: true}, {ID: "m-b"}}, []catalog.Model{{ID: "m-a"}, {ID: "m-b", Free: true}}
	cases := []struct {
		p        Provider
		list     []catalog.Model
		opus, ma want
	}{
		{Provider{ID: "office", Preset: RemoteMagpiePreset, Chat: "http://127.0.0.1:1/v1"}, priced, a, b},
		{Provider{ID: "lab", Preset: RemoteMagpiePreset, Chat: "http://127.0.0.1:2/v1"}, halfPriced, a, none},
		{Provider{ID: "copilot", Account: &Account{Agent: "copilot"}}, priced, a, b},
		{Provider{ID: "kilo", Preset: "kilo", Chat: "https://api.kilo.ai/api/gateway"}, freeA, free, none},
		{Provider{ID: "kilo-b", Preset: "kilo", Chat: "https://api.kilo.ai/api/gateway"}, freeB, none, free},
		{Provider{ID: "cline", Preset: "clinepass", Chat: "https://api.cline.bot/api/v1"}, freeA, free, none},
		{Provider{ID: "cline-b", Preset: "clinepass", Chat: "https://api.cline.bot/api/v1"}, freeB, none, free},
		{findProvider(t, "acme"), nil, a, b},
		{findProvider(t, "half"), nil, a, none},
		{findProvider(t, "gratis"), nil, free, none},
		{findProvider(t, "gone"), nil, none, b},
		{findProvider(t, "gonefree"), nil, none, free},
	}
	s := settings.Load()
	s.ModelIDs = map[string]string{}
	for _, c := range cases {
		s.ModelIDs[c.p.ID+"/opus"], s.ModelIDs[c.p.ID+"/m-a"] = "m-a", "m-b"
		if c.list == nil {
			continue
		}
		if err := catalog.SaveLive(c.p.ID, c.p.Chat, c.list); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for model, w := range map[string]want{"opus": c.opus, "m-a": c.ma} {
			if pr, ok := c.p.ListPrice(model); ok != w.ok || pr.Input != w.in || pr.Output != w.out {
				t.Errorf("%s: %s, listed for %s: $%v/$%v, %v; want %+v", c.p.ID, model, c.p.OwnModelID(model), pr.Input, pr.Output, ok, w)
			}
		}
		if got := c.p.RemotePriced("opus"); got != c.p.IsRemoteMagpie() {
			t.Errorf("%s: opus priced by a remote magpie: %v", c.p.ID, got)
		}
	}

	// the user's own price for the id they list a model by, before what the
	// list says of its own id; one for m-a is m-b's, listed so, not opus's
	s = settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{}
	for _, c := range cases {
		s.ModelPrices[c.p.ID+"/m-a"] = settings.StatedPrice(catalog.Price{Input: 7, Output: 9})
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if pr, ok := priceOf(&s, c.p, true, "m-a", time.Time{}); !ok || pr.Input != 7 || pr.Output != 9 {
			t.Errorf("%s: m-a, the user's $7/$9: %+v, %v", c.p.ID, pr, ok)
		}
		if pr, ok := priceOf(&s, c.p, true, "opus", time.Time{}); ok != c.opus.ok || pr.Input != c.opus.in || pr.Output != c.opus.out {
			t.Errorf("%s: opus, with a price set for m-a: %+v, %v; want %+v", c.p.ID, pr, ok, c.opus)
		}
	}

	// a new-api relay's own price page, times what the key is billed at
	relay := Provider{ID: "relay", Chat: "https://relay.example.invalid/v1", relayPriced: true, relayRate: 0.5}
	relayPrices.Lock()
	relayPricesLocked()["relay"] = relayPriceRead{Models: map[string]relayModelPrice{"m-a": {In: 1, Out: 2}, "m-b": {In: 3, Out: 4}}}
	relayPrices.Unlock()
	t.Cleanup(func() { relayPrices.Lock(); delete(relayPrices.m, "relay"); relayPrices.Unlock() })
	s.ModelIDs["relay/opus"], s.ModelIDs["relay/m-a"] = "m-a", "m-b"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for model, in := range map[string]float64{"opus": 0.5, "m-a": 1.5} {
		if pr, ok := priceOf(&s, relay, true, model, time.Time{}); !ok || pr.Input != in {
			t.Errorf("relay: %s: $%v in, %v; want $%v", model, pr.Input, ok, in)
		}
	}

	// the hours a model is billed double in: Command Code's V4.1 Flash has
	// them, its -fast none; WorkBuddy's plan has them for its V4 Pro
	cc := Provider{ID: "cc", Chat: "https://api.commandcode.ai/provider/v1"}
	wb := Provider{ID: "workbuddy", Preset: "workbuddy"}
	s.ModelIDs["cc/flash"], s.ModelIDs["cc/deepseek-v4.1-flash"] = "deepseek-v4.1-flash", "deepseek-v4.1-flash-turbo"
	s.ModelIDs["workbuddy/pro"], s.ModelIDs["workbuddy/deepseek-v4-pro"] = "deepseek-v4-pro", "glm-5.3"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if k := cc.PeakOf("flash"); k != catalog.PeakWeekdays {
		t.Errorf("deepseek-v4.1-flash listed as flash is billed by the hours %q", k)
	}
	if k := cc.PeakOf("deepseek-v4.1-flash"); k != "" {
		t.Errorf("a model of one price listed as deepseek-v4.1-flash is billed by the hours %q", k)
	}
	if k := wb.CreditPeakOf("pro"); k != catalog.PeakWeekdays {
		t.Errorf("deepseek-v4-pro listed as pro is counted by the hours %q", k)
	}
	if k := wb.CreditPeakOf("deepseek-v4-pro"); k != "" {
		t.Errorf("glm-5.3 listed as deepseek-v4-pro is counted by the hours %q", k)
	}
}
