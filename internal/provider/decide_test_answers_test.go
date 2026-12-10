package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// decisionTest, what a list of a provider's models is asked with, answers
// as isDecision does for each model: one on the decision list, a variant
// of one (…:free), one the user set to be asked on System One, a chat
// model, and ids a variant can't be read from.
func TestDecisionTestAnswersAsIsDecision(t *testing.T) {
	p := decideListHome(t)
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if err := SetModelAPI("openrouter/vendor/model-7", "decide"); err != nil {
		t.Fatal(err)
	}
	found, err := Find("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	p = *found
	if !p.listsDecisions() || p.IsPlugin() || p.DecideOnly() {
		t.Fatalf("not a provider that lists its decision models apart: %+v", p)
	}
	test := p.decisionTest()
	n := 0
	for _, id := range []string{
		"decide/model-0", "decide/model-47", "decide/model-3:free", "decide/model-3:nitro",
		"decide/model-3:", ":free", "decide/model-3:x/y", "vendor/model-7",
		"vendor/model-1", "vendor/model-1:free", OpenRouterJev, "nope",
	} {
		m := catalog.Model{ID: id}
		got, want := test(m), p.isDecision(m)
		if got != want {
			t.Errorf("%s: decisionTest %v, isDecision %v", id, got, want)
		}
		if want {
			n++
		}
	}
	if n != 5 {
		t.Fatalf("%d of the ids are decision models, want 5", n)
	}
}
