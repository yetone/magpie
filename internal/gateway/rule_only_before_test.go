package gateway

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A group that keeps no model for its rules (Group.RuleOnly) goes as it did
// before there was one: this test was run on 56b98c782a too, which had none,
// with the same answers. Each letter is the model that answered, "-" an
// error.
func TestRuleOnlyUnsetRoutesAsBefore(t *testing.T) {
	const low = `,"reasoning_effort":"low"`
	want := map[string]string{
		"":                       "bab-a-ba",
		provider.AffinityTurn:    "bab-a-ba",
		provider.AffinityStrict:  "bbb--bb-",
		provider.AffinityOff:     "bab-a-ba",
		provider.AffinitySession: "baaaa--a",
	}
	for affinity, answers := range want {
		t.Run("affinity "+affinity, func(t *testing.T) {
			s, a, b := ruled(t, provider.Rule{Use: "a/small", Effort: "low"})
			gs := provider.Groups()
			g := gs[slices.IndexFunc(gs, func(g provider.Group) bool { return g.ID == "r" })]
			g.Affinity = affinity
			g.Members = []string{"b/big", "a/small"}
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
			got, turns := "", []string{}
			ask := func(extra string) {
				before := [2]int{a.n(), b.n()}
				code, _ := postAs(t, s, "s", chat("start", turns, 0, extra))
				switch {
				case code != 200:
					got += "-"
				case a.n() > before[0]:
					got += "a"
				case b.n() > before[1]:
					got += "b"
				}
				turns = append(turns, "go on")
			}
			ask("")
			ask(low)
			ask("")
			b.fail = 400 // refused, and not asked again
			ask("")
			ask(low)
			b.fail = 0
			a.fail = 400
			ask(low)
			ask("")
			a.fail = 0
			b.fail = 500 // down: the other takes it, rule or none
			ask("")
			if got != answers {
				t.Fatalf("%q, want %q", got, answers)
			}
		})
	}
}
