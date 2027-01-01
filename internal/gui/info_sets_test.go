package gui

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

func infoSetsHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
}

func infoModels(prefix string, n int) []catalog.Model {
	out := make([]catalog.Model, n)
	for i := range out {
		out[i] = catalog.Model{ID: fmt.Sprintf("%s-%d", prefix, i)}
	}
	return out
}

func infoJSON(t *testing.T, info providerJSON) string {
	t.Helper()
	b, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A provider's info is the same whether the sets it is built in were
// used for another provider first or are new: nothing of the one before
// (its exposed models, its newest, the ids it listed) is carried over.
func TestInfoSetsCarryNothingOver(t *testing.T) {
	infoSetsHome(t)
	a := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1"}
	b := provider.Provider{ID: "other", Name: "Other", Chat: "https://other.example/v1"}
	// both list "same" and "b-0": what a has exposed and its newest must
	// not show as b's
	aAvail := append(infoModels("a", 5), catalog.Model{ID: "same"}, catalog.Model{ID: "b-0"})
	la := provider.Listing{Available: aAvail, Exposed: append(aAvail[:3:3], catalog.Model{ID: "picked-only"}, catalog.Model{ID: "same"}, catalog.Model{ID: "b-0"}), Newest: aAvail[:2]}
	bAvail := append(infoModels("b", 3), catalog.Model{ID: "same"})
	lb := provider.Listing{Available: bAvail, Exposed: bAvail[1:2]}
	alone := map[string]string{
		"a": infoJSON(t, providerInfoWith(a, la, nil, nil)),
		"b": infoJSON(t, providerInfoWith(b, lb, nil, nil)),
	}
	var sets infoSets
	for i, step := range []struct {
		name string
		p    provider.Provider
		l    provider.Listing
	}{{"a", a, la}, {"b", b, lb}, {"a", a, la}, {"b", b, lb}} {
		if got := infoJSON(t, providerInfoIn(step.p, step.l, nil, nil, &sets)); got != alone[step.name] {
			t.Fatalf("step %d (%s) in shared sets:\n%s\nwant, as built alone:\n%s", i, step.name, got, alone[step.name])
		}
	}
}

// A refresh's sets are made once: a provider built in sets used before
// makes none of its three maps again.
func TestInfoSetsMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	infoSetsHome(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1"}
	avail := infoModels("m", 200)
	l := provider.Listing{Available: avail, Exposed: avail[:150], Newest: avail[:40]}
	fresh := testenv.AllocsPerRun(20, func() { _ = providerInfoIn(p, l, nil, nil, &infoSets{}) })
	var sets infoSets
	providerInfoIn(p, l, nil, nil, &sets)
	shared := testenv.AllocsPerRun(20, func() { _ = providerInfoIn(p, l, nil, nil, &sets) })
	if shared > fresh-3 {
		t.Fatalf("%v allocations in sets used before, %v in new ones: want at least 3 fewer", shared, fresh)
	}
}
