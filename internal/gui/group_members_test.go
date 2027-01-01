package gui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

func groupMembersOf(n int) []provider.Member {
	ps := []provider.Provider{{ID: "relay", Name: "Relay", Icon: "r.png"}, {ID: "kimi", Name: "Kimi", Icon: "k.png"}, {ID: "open", Name: "Open", Icon: "o.png"}}
	var ms []provider.Member
	for i := range n {
		ms = append(ms, provider.Member{Provider: ps[i%len(ps)], Model: fmt.Sprintf("m-%d", i/2)})
	}
	return ms
}

// TestGroupMembersEachOnce: a group's members are its models'
// provider/model ids, each once in their order, and its providers' names
// (and a decision group's icons) each once, as they were written one id
// at a time.
func TestGroupMembersEachOnce(t *testing.T) {
	ms := groupMembersOf(12)
	ms = append(ms, ms[3], provider.Member{Provider: provider.Provider{ID: "relay/x", Name: "Relay"}, Model: "m"}, provider.Member{Provider: provider.Provider{ID: "relay", Name: "Relay"}, Model: "x/m"})
	var wantMembers, wantProviders, wantIcons []string
	for _, m := range ms {
		if id := m.Provider.ID + "/" + m.Model; !slices.Contains(wantMembers, id) {
			wantMembers = append(wantMembers, id)
		}
		if !slices.Contains(wantProviders, m.Provider.Name) {
			wantProviders = append(wantProviders, m.Provider.Name)
			wantIcons = append(wantIcons, m.Provider.Icon)
		}
	}
	g := gwGroupJSON{Icons: []string{}, Providers: []string{}}
	g.addMembers(ms, true)
	if !slices.Equal(g.Members, wantMembers) || !slices.Equal(g.Providers, wantProviders) || !slices.Equal(g.Icons, wantIcons) {
		t.Fatalf("members %q providers %q icons %q\nwant %q %q %q", g.Members, g.Providers, g.Icons, wantMembers, wantProviders, wantIcons)
	}
	chat := gwGroupJSON{Icons: []string{"a.png"}, Providers: []string{}}
	chat.addMembers(ms, false)
	if !slices.Equal(chat.Members, wantMembers) || !slices.Equal(chat.Providers, wantProviders) || !slices.Equal(chat.Icons, []string{"a.png"}) {
		t.Fatalf("chat group: %q %q %q", chat.Members, chat.Providers, chat.Icons)
	}
	empty := gwGroupJSON{Icons: []string{}, Providers: []string{}}
	empty.addMembers(nil, true)
	if empty.Members != nil || empty.Providers == nil || len(empty.Providers) != 0 || empty.Icons == nil {
		t.Fatalf("no members: %#v", empty)
	}
}

// TestGroupMembersMadeOnce: a group of 24 models from three providers
// takes one allocation for its ids, one for the list of them and one
// each for its providers and icons, not a string a member.
func TestGroupMembersMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	ms := groupMembersOf(24)
	n := testenv.AllocsPerRun(50, func() {
		g := gwGroupJSON{Icons: []string{}, Providers: []string{}}
		g.addMembers(ms, true)
	})
	if n > 4 {
		t.Fatalf("%v allocations for a group of %d, want at most 4", n, len(ms))
	}
}
