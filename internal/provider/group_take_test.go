package provider

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// takeHome is a computer with two providers the user added, one preset and
// the group "ours", which names them all: a member by hand, patterns, a
// rule by folder between two others, a note and an account of its own.
func takeHome(t *testing.T) {
	t.Helper()
	shareHome(t,
		Provider{ID: "work", Name: "Work", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small", "same"}},
		Provider{ID: "home", Name: "Home", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"tiny", "same"}},
		Provider{ID: "ds", Name: "DS", Preset: "deepseek", Key: "k", Chat: "https://api.deepseek.com", Models: []string{"deepseek-v4", "deepseek-v5"}},
	)
	if err := SaveGroup(Group{ID: "ours", Name: "Ours", Routing: Weighted, Members: []string{"work/big", "ds/deepseek-v4"}, Match: []string{"home/t*"},
		Weights: map[string]int{"work/big": 3}, Note: "for the night runs", Disabled: true,
		Rules: []Rule{
			{Use: "work/big", Tokens: 50000},
			{Use: "work/big", Folders: []string{"/repo/ours"}},
			{Use: "home/tiny", Images: true},
		}}); err != nil {
		t.Fatal(err)
	}
	if err := SwitchGroup("ours", false); err != nil {
		t.Fatal(err)
	}
}

// oursNow is "ours" as it is saved, switched off as it is.
func oursNow(t *testing.T) Group {
	t.Helper()
	all := Groups()
	i := slices.IndexFunc(all, func(g Group) bool { return g.ID == "ours" })
	if i < 0 {
		t.Fatal("no group ours")
	}
	return all[i]
}

// newerOf is the version another computer shares of "ours": edit of it as
// it is shared.
func newerOf(t *testing.T, edit func(g *Group)) SharedGroup {
	t.Helper()
	s, err := PublicGroup("ours")
	if err != nil {
		t.Fatal(err)
	}
	edit(&s.Group)
	return s
}

// A version taken with nobody asked (groupshare.TakeNewer) is the group as
// the other computer has it, under this one's own provider ids, and what a
// share leaves out stays as it is here.
func TestTakeSharedKeepsWhatAShareLeavesOut(t *testing.T) {
	takeHome(t)
	s := newerOf(t, func(g *Group) {
		g.Routing = Ordered
		g.Members = []string{"deepseek/deepseek-v5", "custom/small", "custom/big"}
		g.Weights = nil
		g.Off = []string{"custom/small"}
		g.Rules[1].Images, g.Rules[1].Tokens = false, 900
		g.Name, g.Note = "Ours", "as the caller settled it" // groupshare.Worded
	})
	said, _ := json.Marshal(s)
	var got string
	if err := TakeShared("ours", s, func(was, is SharedGroup) bool {
		raw, _ := json.Marshal(is)
		got = string(raw)
		return slices.Equal(was.Group.Members, []string{"custom/big", "deepseek/deepseek-v4"})
	}); err != nil {
		t.Fatal(err)
	}
	g := oursNow(t)
	if g.Routing != Ordered || !slices.Equal(g.Members[:3], []string{"ds/deepseek-v5", "work/small", "work/big"}) || !slices.Equal(g.Match, []string{"home/t*"}) || !slices.Equal(g.Off, []string{"work/small"}) {
		t.Errorf("not the other computer's: routing %q, members %v, match %v, off %v", g.Routing, g.Members, g.Match, g.Off)
	}
	if len(g.Rules) != 3 || g.Rules[0].Use != "work/big" || !g.Rules[1].ByFolder() || g.Rules[2].Use != "home/tiny" || g.Rules[2].Tokens != 900 {
		t.Errorf("rules: %+v", g.Rules)
	}
	if g.Name != "Ours" || g.Note != "as the caller settled it" || !g.Disabled {
		t.Errorf("called %q, the note %q, switched off %v, which no share says", g.Name, g.Note, g.Disabled)
	}
	if strings.Contains(string(said), "work/") || !strings.Contains(got, "custom/small") {
		t.Errorf("compared by names a share doesn't use: %s", got)
	}
}

// What can't be the other computer's version as it is, is taken by nobody:
// ErrNotTaken, and the group as it was.
func TestTakeSharedLeavesWhatNeedsALook(t *testing.T) {
	yes := func(SharedGroup, SharedGroup) bool { return true }
	add := func(ref string) func(g *Group) {
		return func(g *Group) { g.Members = append(g.Members, ref) }
	}
	for name, c := range map[string]struct {
		here func(t *testing.T)
		edit func(g *Group)
		same func(was, is SharedGroup) bool
	}{
		"a model of no provider here":             {edit: add("custom/none")},
		"a model two providers here have":         {edit: add("custom/same")},
		"a new pattern over the user's providers": {edit: func(g *Group) { g.Match = append(g.Match, "custom/s*") }},
		"the model of a rule by folder is gone": {edit: func(g *Group) {
			g.Members, g.Weights, g.Rules = []string{"custom/small", "deepseek/deepseek-v4"}, nil, g.Rules[1:]
		}},
		"changed here": {same: func(SharedGroup, SharedGroup) bool { return false }},
		"two of the group's go by one name": {here: func(t *testing.T) {
			change(t, func(g *Group) { g.Members = append(g.Members, "work/same", "home/same") })
		}},
	} {
		t.Run(name, func(t *testing.T) {
			takeHome(t)
			if c.here != nil {
				c.here(t)
			}
			if c.edit == nil {
				c.edit = func(g *Group) { g.Routing = Ordered }
			}
			if c.same == nil {
				c.same = yes
			}
			before, _ := json.Marshal(oursNow(t))
			if err := TakeShared("ours", newerOf(t, c.edit), c.same); !errors.Is(err, ErrNotTaken) {
				t.Errorf("err %v, want ErrNotTaken", err)
			}
			if after, _ := json.Marshal(oursNow(t)); string(after) != string(before) {
				t.Errorf("the group was changed:\n%s\n%s", before, after)
			}
		})
	}
	takeHome(t)
	if err := TakeShared("gone", newerOf(t, func(*Group) {}), yes); !errors.Is(err, ErrNotTaken) {
		t.Errorf("no such group: %v", err)
	}

	// one that follows a template picks its models here
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	g, err := AddTemplate(TemplateSmart, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := PublicGroup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := TakeShared(g.ID, s, yes); !errors.Is(err, ErrNotTaken) || storedGroup(t, g.ID).Template != TemplateSmart {
		t.Errorf("a group following a template: %v", err)
	}
}

func change(t *testing.T, edit func(g *Group)) {
	t.Helper()
	g := oursNow(t)
	edit(&g)
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}
