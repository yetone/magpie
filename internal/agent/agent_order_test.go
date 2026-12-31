package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// A User-Agent an agent says is its own names that agent, or one that sends
// the very same: never one whose shorter UA only begins it, as OpenCode's
// begins Open Code Review's.
func TestEveryAgentsUANamesIt(t *testing.T) {
	syncHome(t)
	known := usage.Agents()
	sends := func(id, ua string) bool {
		return slices.ContainsFunc(known, func(k usage.Known) bool { return k.ID == id && slices.Contains(k.UA, ua) })
	}
	for _, k := range known {
		for _, ua := range k.UA {
			name := strings.TrimSuffix(ua, "/")
			alone, after := name+"/1.2.3", "OpenAI/JS 6.1.0 "+name+"/1.2.3"
			if k.ID == "curl" {
				after = alone // a library too: after another's name it names nobody
			}
			for _, sent := range []string{alone, after} {
				got := usage.AgentOf(sent)
				if got != k.ID && !sends(got, ua) {
					t.Errorf("%q is counted as %q, want %q", sent, got, k.ID)
				}
			}
		}
	}
}

// Only an agent whose UA goes on from another's moves, to right before it.
func TestLongerUAFirstKeepsTheRest(t *testing.T) {
	in := []usage.Known{
		{ID: "a", UA: []string{"alpha"}}, {ID: "open", UA: []string{"open"}}, {ID: "none"},
		{ID: "open#two", UA: []string{"open"}}, {ID: "review", UA: []string{"rev", "open-review"}},
		{ID: "rev", UA: []string{"re"}}, {ID: "z", UA: []string{"zed"}},
	}
	var got []string
	for _, k := range longerUAFirst(in) {
		got = append(got, k.ID)
	}
	if want := []string{"a", "review", "open", "none", "open#two", "rev", "z"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}
