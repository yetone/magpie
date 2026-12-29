package gateway

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// magpie's own tools are named apart from the client's, and a hub's and a
// plugin's from each other. Each number was tried against the whole list,
// or from 2 again for each tool.
func TestFreeNamesAreFoundInOneWalk(t *testing.T) {
	const many = 50_000
	taken := func(name, sep string) []Tool {
		ts := make([]Tool, many)
		for i := range ts {
			ts[i].Name = name + sep + strconv.Itoa(i+1)
		}
		ts[0].Name = name
		return ts
	}
	last := strconv.Itoa(many + 1)
	for _, c := range []struct {
		what, name, sep string
		of              func([]Tool) Tool
	}{
		{"the search tool", "web_search", "_", searchTool},
		{"the fetch tool", fetchMCPTool, "_", bridgeFetchTool},
		{"the answer tool", answerToolName, "", func(ts []Tool) Tool { return answerTool(ts, []byte(`{"type":"object"}`)) }},
	} {
		t.Run(c.what, func(t *testing.T) {
			ts, got := taken(c.name, c.sep), ""
			inOneGo(t, "naming "+c.what, func() { got = c.of(ts).Name })
			if got != c.name+c.sep+last {
				t.Errorf("named %q", got)
			}
		})
	}
	long := strings.Repeat("a", 64) // a name is cut to 64 characters
	t.Run("a hub's tools", func(t *testing.T) {
		ts := make([]HubTool, many)
		for i := range ts {
			ts[i] = HubTool{Server: "s", Tool: long + strconv.Itoa(i)}
		}
		var got []hubTool
		inOneGo(t, "naming a hub's tools", func() { got = hubNamed(ts) })
		if n := got[many-1].name; len(got) != many || len(n) != 64 || !strings.HasSuffix(n, "a_"+strconv.Itoa(many)) {
			t.Errorf("%d tools, the last %q", len(got), n)
		}
	})
	t.Run("a plugin's tools", func(t *testing.T) {
		p := plugin.PluginTools{Spec: "p", Tools: make([]plugin.Tool, many)}
		for i := range p.Tools {
			p.Tools[i].Name = long + strconv.Itoa(i)
		}
		var got []mcpTool
		inOneGo(t, "naming a plugin's tools", func() { got = namedTools([]plugin.PluginTools{p}) })
		if n := got[many-1].name; len(got) != many || len(n) != 64 || !strings.HasSuffix(n, "a_"+strconv.Itoa(many)) {
			t.Errorf("%d tools, the last %q", len(got), n)
		}
	})
}

// The names are what trying every number from 2 for each tool gives: a
// tool's name is in the user's permission rules and chats, and stays.
func TestFreeNamesAreTheFirstFree(t *testing.T) {
	// names of more than 64 bytes, cut where a character begins
	long, wide := strings.Repeat("b", 80), strings.Repeat("é", 40)
	pick := []string{"a", "a_2", "a_3", "a_2_2", long, long + "x", long[:62], long[:60], long[:60] + "_2", long[:58] + "_2",
		wide, wide + "x", "x" + wide, wide[:62], wide[:60] + "_2", wide[:58] + "_2"}
	pre := toolPrefix("p") + "_"
	r := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		p := plugin.PluginTools{Spec: "p", Tools: make([]plugin.Tool, 1+r.IntN(12))}
		var want, got []string
		for i := range p.Tools {
			p.Tools[i].Name = pick[r.IntN(len(pick))]
			base := pre + p.Tools[i].Name
			name := cutName(base, 64)
			for n := 2; slices.Contains(want, name); n++ {
				suf := "_" + strconv.Itoa(n)
				name = cutName(base, 64-len(suf)) + suf
			}
			want = append(want, name)
		}
		for _, m := range namedTools([]plugin.PluginTools{p}) {
			got = append(got, m.name)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	}
}
