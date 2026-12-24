package agent

import (
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// An omp before 15.10.11 has no thinking.efforts: its models.yml asks for
// minLevel and maxLevel, and one without them is turned away whole, the
// user's own providers with it. omp 15.0.0 and 15.10.10 run on such a file
// listed neither (found on #11351).
func TestOmpLevelsBeforeEfforts(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"astra", "plain"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("a/astra", []string{"low", "high", "max"}); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]string{
		"13.12.0":  "mode: effort\nefforts: [low, high, xhigh]\nminLevel: low\nmaxLevel: xhigh\n",
		"15.10.10": "mode: effort\nefforts: [low, high, xhigh]\nminLevel: low\nmaxLevel: xhigh\n",
		// it could be any of them
		"":         "mode: effort\nefforts: [low, high, xhigh]\nminLevel: low\nmaxLevel: xhigh\n",
		"15.10.11": "mode: effort\nefforts: [low, high, xhigh]\n",
		"16.4.0":   "mode: effort\nefforts: [low, high, max]\n",
	} {
		seen := 0
		for _, m := range ompProviderAt("http://127.0.0.1:1", v).Models {
			switch m.ID {
			case "a/plain":
				seen++
				if m.Thinking != nil {
					t.Errorf("omp %q: a model with no levels says %+v", v, m.Thinking)
				}
			case "a/astra":
				seen++
				got, err := yaml.Marshal(m.Thinking)
				if err != nil {
					t.Fatal(err)
				}
				var a, b any
				if yaml.Unmarshal(got, &a) != nil || yaml.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
					t.Errorf("omp %q is told\n%swant\n%s", v, got, want)
				}
			}
		}
		if seen != 2 {
			t.Fatalf("omp %q: %d of 2 models", v, seen)
		}
	}
}
