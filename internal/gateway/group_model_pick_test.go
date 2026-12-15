package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// unpickAX is #3911's case (timonwong): providers a (x, y) and b (x),
// and the group made of them, then x unchecked in a's model list.
func unpickAX(t *testing.T, g provider.Group) (a, b *keyed) {
	t.Helper()
	fresh(t)
	a, b = &keyed{}, &keyed{}
	serveOn(t, "a", "ka", []string{"x", "y"}, a)
	serveOn(t, "b", "kb", []string{"x"}, b)
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModels("a", []string{"y"}); err != nil {
		t.Fatal(err)
	}
	return a, b
}

// A model unchecked in its provider's list is no longer a group's to
// route to (#3911): the Routing page strikes it, and no request goes to
// it, whatever the group's routing.
func TestGroupSkipsModelRemovedFromProviderPicks(t *testing.T) {
	for _, routing := range []string{provider.Ordered, provider.Weighted, provider.Rotate} {
		t.Run(routing, func(t *testing.T) {
			g := provider.Group{ID: "mine", Name: "Mine", Members: []string{"a/x", "b/x"}, Routing: routing}
			if routing == provider.Weighted {
				g.Weights = map[string]int{"a/x": 1000} // a/x would take nearly every request
			}
			a, b := unpickAX(t, g)
			for range 4 {
				code, body := postAs(t, New(), "", `{"model":"group/mine","messages":[{"role":"user","content":"hi"}]}`)
				if code != 200 || !strings.Contains(body, "from kb") {
					t.Fatalf("group/mine after a/x was unchecked: %d %s", code, body)
				}
			}
			if len(a.tried) != 0 || len(b.tried) != 4 {
				t.Fatalf("a tried %v, b tried %v", a.tried, b.tried)
			}
		})
	}
}

// A group in a group whose only model was unchecked has none left, and
// the outer group goes on to its next.
func TestNestedGroupSkipsModelRemovedFromProviderPicks(t *testing.T) {
	fresh(t)
	a, b := &keyed{}, &keyed{}
	serveOn(t, "a", "ka", []string{"x", "y"}, a)
	serveOn(t, "b", "kb", []string{"x"}, b)
	if err := provider.SaveGroup(provider.Group{ID: "inner", Name: "Inner", Members: []string{"a/x"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "outer", Name: "Outer", Members: []string{"group/inner", "b/x"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModels("a", []string{"y"}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/outer","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 {
		t.Fatalf("group/outer after a/x was unchecked: %d %s, a tried %v, b tried %v", code, body, a.tried, b.tried)
	}
	if _, ms, ok := provider.FindGroup("group/inner"); !ok || len(ms) != 0 {
		t.Fatalf("inner's members: %v %v", ok, ms)
	}
}

// A request naming the unchecked model itself still reaches it when the
// provider's list doesn't have it (here a has no list, so x unchecked has
// no box in its editor): a "provider/model" id goes to a provider that is
// on whether or not its list has the model (resolveIn). One its list has
// is refused (provider.Unticked, TestUntickedModelNotServed).
func TestUncheckedModelNamedDirectlyStillServed(t *testing.T) {
	a, b := unpickAX(t, provider.Group{ID: "mine", Name: "Mine", Members: []string{"a/x", "b/x"}, Routing: provider.Ordered})
	code, body := postAs(t, New(), "", `{"model":"a/x","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from ka") || len(a.tried) != 1 || len(b.tried) != 0 {
		t.Fatalf("a/x named: %d %s, a tried %v, b tried %v", code, body, a.tried, b.tried)
	}
}

// Checked again, the model is the group's again, where it was.
func TestGroupTakesModelCheckedAgain(t *testing.T) {
	a, b := unpickAX(t, provider.Group{ID: "mine", Name: "Mine", Members: []string{"a/x", "b/x"}, Routing: provider.Ordered})
	if err := provider.SetModels("a", []string{"x", "y"}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/mine","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from ka") || len(b.tried) != 0 {
		t.Fatalf("group/mine with a/x checked again: %d %s, a tried %v, b tried %v", code, body, a.tried, b.tried)
	}
}

// A decision model is never in the catalog, picked or not: a decision
// group keeps one whose provider has picks (#3911's check passes it by).
func TestDecisionGroupKeepsAPickedDecider(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "ja", Name: "JA", Key: "ka", Decide: "http://127.0.0.1:1/v1", Models: []string{"jev-latest"}},
		{ID: "jb", Name: "JB", Key: "kb", Decide: "http://127.0.0.1:1/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "jevs", Name: "Jevs", Members: []string{"ja/jev-latest", "jb/jev-latest"}}); err != nil {
		t.Fatal(err)
	}
	if _, ms, ok := provider.FindGroup("group/jevs"); !ok || len(ms) != 2 {
		t.Fatalf("jevs' members: %v %v", ok, ms)
	}
}

// #10239 (wyf9661): a provider with no manual picks whose fetched live model
// list does not contain a group member must be skipped by routing groups and
// ResolveRoute, matching the CLI's "not served now, skipped", while direct
// requests and providers with no fetched live list still route and a future
// refresh that restores the model brings the member back.
func TestGroupSkipsModelDroppedFromLiveList(t *testing.T) {
	writeLive := func(t *testing.T, id string, models ...string) {
		t.Helper()
		p := catalog.LivePath(id)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		b.WriteString(`{"models":[`)
		for i, m := range models {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"id":"` + m + `"}`)
		}
		b.WriteString(`]}`)
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		filememo.Forget()
	}

	for _, routing := range []string{provider.Weighted, provider.Ordered, provider.Rotate} {
		t.Run(routing, func(t *testing.T) {
			fresh(t)
			relayC, relayB := &keyed{}, &keyed{}
			serveOn(t, "relay-c", "kc", nil, relayC)
			serveOn(t, "relay-b", "kb", nil, relayB)
			writeLive(t, "relay-c", "model-x2", "model-x-luna")
			writeLive(t, "relay-b", "model-x")

			g := provider.Group{
				ID:      "auto-model-x",
				Name:    "Model X",
				Members: []string{"relay-c/model-x", "relay-b/model-x"},
				Routing: routing,
			}
			if routing == provider.Weighted {
				g.Weights = map[string]int{"relay-c/model-x": 1000, "relay-b/model-x": 1}
			}
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}

			if _, _, ok := provider.ResolveRoute("relay-c/model-x"); ok {
				t.Fatal("ResolveRoute(relay-c/model-x) = true, want false while live list lacks model-x")
			}
			if _, ms, ok := provider.FindGroup("group/auto-model-x"); !ok || len(ms) != 1 || ms[0].Provider.ID != "relay-b" {
				t.Fatalf("FindGroup = ok=%v ms=%+v, want only relay-b/model-x", ok, ms)
			}
			plan := PlanGroup(g)
			for _, row := range plan.Rows {
				if row.Provider == "relay-c" {
					t.Fatalf("PlanGroup still includes dead member relay-c: %+v", plan.Rows)
				}
			}

			for range 4 {
				code, body := postAs(t, New(), "", `{"model":"group/auto-model-x","messages":[{"role":"user","content":"hi"}]}`)
				if code != 200 || !strings.Contains(body, "from kb") {
					t.Fatalf("group/auto-model-x with relay-c dropped: %d %s", code, body)
				}
			}
			if len(relayC.tried) != 0 || len(relayB.tried) != 4 {
				t.Fatalf("relay-c tried %v, relay-b tried %v", relayC.tried, relayB.tried)
			}

			// Direct explicit request to relay-c/model-x still goes through resolveIn.
			code, body := postAs(t, New(), "", `{"model":"relay-c/model-x","messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "from kc") {
				t.Fatalf("direct relay-c/model-x: %d %s", code, body)
			}

			// When relay-c's live list restores model-x, it rejoins the group automatically.
			writeLive(t, "relay-c", "model-x", "model-x2")
			if _, ms, ok := provider.FindGroup("group/auto-model-x"); !ok || len(ms) != 2 {
				t.Fatalf("after relist, FindGroup = ok=%v len=%d, want 2", ok, len(ms))
			}
			if _, _, ok := provider.ResolveRoute("relay-c/model-x"); !ok {
				t.Fatal("ResolveRoute(relay-c/model-x) = false after live list restored model-x")
			}
		})
	}

	// A provider with no fetched live list (and no picks) still routes unlisted
	// group members (#2642).
	t.Run("no live list keeps unlisted member", func(t *testing.T) {
		fresh(t)
		nolist := &keyed{}
		serveOn(t, "nolist", "kn", nil, nolist)
		if err := provider.SaveGroup(provider.Group{ID: "plain", Name: "Plain", Members: []string{"nolist/unlisted"}}); err != nil {
			t.Fatal(err)
		}
		code, body := postAs(t, New(), "", `{"model":"group/plain","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "from kn") {
			t.Fatalf("group/plain with no live list: %d %s", code, body)
		}
	})
}
