package agent

import (
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What a plugin's connect is told of the decision models looks up every
// routing group's members in the catalog (Group.Decides), and with
// nothing holding it each group built it again. It is built once for all
// of them, or again when a loaded machine's pause outlives what is held;
// one build a group is what must not come back.
func TestPluggedDecisionModelsBuildsNoCatalogPerGroup(t *testing.T) {
	pluggedHome(t)
	// no request reaches it: connect is only told of it
	if err := provider.Save(provider.Provider{ID: "mixed", Name: "Mixed", Key: "k", Chat: "http://127.0.0.1:9/v1", Decide: "http://127.0.0.1:9/v1", Models: []string{"deepseek-v4.1-flash", "typesafe/jev"}}); err != nil {
		t.Fatal(err)
	}
	const groups = 20
	for i := range groups {
		id := fmt.Sprintf("judges%d", i)
		if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: []string{"mixed/typesafe/jev"}}); err != nil {
			t.Fatal(err)
		}
	}
	provider.Changed()
	before := provider.EntriesBuilt()
	out := pluggedDecisionModels("judged")
	n := provider.EntriesBuilt() - before
	if listed := len(out); listed < groups+1 {
		t.Fatalf("%d decision models listed, want the model and its %d groups", listed, groups)
	}
	if n >= groups {
		t.Errorf("%d catalog builds for %d groups: one a group again", n, groups)
	}
	t.Logf("%d catalog builds for %d groups", n, groups)
}
