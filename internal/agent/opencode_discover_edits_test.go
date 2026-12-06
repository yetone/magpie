package agent

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// #9121 (ManTouMT): once OpenCode finds magpie's models itself, the file's
// entry for one of them is the user's alone. A name, package, context and
// reply limit they put there stay through the syncs after the move, and a
// Max output they then set in magpie is their word over the file's.
func TestOpenCodeEditsAfterTheMoveStay(t *testing.T) {
	for _, c := range []struct{ old, version, key string }{
		{"1.3.9", "1.19.6", "provider." + magpieID},
		{"2.0.4", "2.3.2", openCodeNativeKey},
	} {
		t.Run(c.version, func(t *testing.T) {
			home, _ := codexHome(t, "", "")
			reasonCatalog(t)
			openCodeAt(t, c.old)
			oc := opencode(home, filepath.Join(home, ".config"))
			mustApply(t, oc, "model", "magpie/think/deep")
			openCodeAt(t, c.version)
			if err := oc.Sync(); err != nil {
				t.Fatal(err)
			}
			if ms := modelsUnder(t, oc.Path, c.key); ms["rsn/plan"] != nil {
				t.Fatalf("the move left rsn/plan: %v", ms["rsn/plan"])
			}
			at := c.key + ".models.rsn/plan."
			kvs := []edit.KV{
				{Path: at + "name", Value: "Mine"},
				{Path: at + "limit.context", Value: 65536},
				{Path: at + "limit.output", Value: 8000},
			}
			two := strings.HasPrefix(c.version, "2.")
			if two {
				kvs = append(kvs, edit.KV{Path: at + "package", Value: "aisdk:@ai-sdk/anthropic"})
			}
			if err := edit.SetJSON(oc.Path, kvs...); err != nil {
				t.Fatal(err)
			}
			check := func(when string, output float64) {
				t.Helper()
				plan, _ := modelsUnder(t, oc.Path, c.key)["rsn/plan"].(map[string]any)
				l, _ := plan["limit"].(map[string]any)
				if plan["name"] != "Mine" || l["context"] != float64(65536) || l["output"] != output ||
					two && plan["package"] != "aisdk:@ai-sdk/anthropic" {
					t.Fatalf("%s: the user's fields on rsn/plan lost, or limit.output not %v:\n%s", when, output, readFile(oc.Path))
				}
			}
			for i := range 2 {
				if err := oc.Sync(); err != nil {
					t.Fatal(err)
				}
				check([]string{"a sync", "the next sync"}[i], 8000)
			}
			if err := provider.SetModelOutputs("rsn", map[string]int{"plan": 5000}); err != nil {
				t.Fatal(err)
			}
			if err := oc.Sync(); err != nil {
				t.Fatal(err)
			}
			check("Max output set in magpie", 5000)
		})
	}
}
