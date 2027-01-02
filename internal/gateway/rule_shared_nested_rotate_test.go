package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A nested rule naming a group routed in turn, or by weight, that shares a
// member with an earlier group gives each of its members an equal share of
// the requests: planning that group again for the shared member takes no
// second turn in the request (#12115).
func TestNestedRuleNamingARoundGroupSharingAMemberIsFair(t *testing.T) {
	names := []string{"neon", "sonnet", "haiku", "flash"}
	for _, routing := range []string{provider.Rotate, provider.Weighted} {
		for n := 2; n <= len(names); n++ {
			t.Run(fmt.Sprintf("%s_%d", routing, n), func(t *testing.T) {
				fresh(t)
				rotateModelsUp(t, "po", "opus")
				var members []string
				for _, m := range names[:n] {
					rotateModelsUp(t, "p"+m, m)
					members = append(members, "p"+m+"/"+m)
				}
				for _, g := range []provider.Group{
					{Name: "hard", Members: []string{"po/opus", "pneon/neon"}, Routing: provider.Ordered},
					{Name: "routine", Members: members, Routing: routing},
					{Name: "mid", Members: []string{"group/hard", "group/routine"}, Routing: provider.Ordered,
						Patience: -1, Rules: []provider.Rule{{Use: "group/routine", Tokens: 1}}},
					{Name: "top", Members: []string{"group/mid"}, Routing: provider.Ordered, Patience: -1},
				} {
					if err := provider.SaveGroup(g); err != nil {
						t.Fatal(err)
					}
				}
				s := New()
				got := ""
				for i := range 4 * n {
					_, body := postAs(t, s, fmt.Sprintf("nround-%d", i), `{"model":"group/top","messages":[{"role":"user","content":"hello"}]}`)
					got += servedModel(body)
				}
				for _, m := range names[:n] {
					if c := strings.Count(got, m+" "); c != 4 {
						t.Errorf("%s served %d of %d, want 4: %q", m, c, 4*n, got)
					}
				}
			})
		}
	}
}
