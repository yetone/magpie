package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// d on the Routing page moves the agents on the group and names them, and
// keeps a group a setting is on, saying where (QingLong-C, #11568).
func TestRoutingPageRemovesAGroupInUse(t *testing.T) {
	h := home(t)
	if err := provider.Save(provider.Provider{ID: "pa", Name: "pa", Key: "k", Models: []string{"luna"}, Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"pa/luna"}}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(h, ".claude/settings.json")
	if err := os.WriteFile(claude, []byte(`{"model":"group/mine"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(vision string) {
		t.Helper()
		s := settings.Load()
		s.Vision = vision
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	remove := func() model {
		t.Helper()
		m := press(t, model{w: 160, h: 40}, "3")
		m.grow = slices.IndexFunc(m.groups, func(g provider.Group) bool { return g.ID == "mine" })
		if m.grow < 0 {
			t.Fatal("no row for the group")
		}
		return press(t, m, "d", "d")
	}
	set("group/mine")
	wantFlash(t, remove(), false, "Mine is used by Settings › Models › Image recognition: pick another model there first")
	if g := group(t, "mine"); g.Hidden {
		t.Fatal("removed under a setting")
	}
	set("")
	m := remove()
	wantFlash(t, m, true, "removed Mine")
	if !strings.Contains(m.flash, "Claude Code") {
		t.Errorf("the agent moved isn't named: %q", m.flash)
	}
	if b, _ := os.ReadFile(claude); strings.Contains(string(b), "group/mine") {
		t.Errorf("still on it: %s", b)
	}
}

// d on the Providers page keeps a provider a setting is on a model of,
// saying where (#11601).
func TestProvidersPageKeepsAProviderInUse(t *testing.T) {
	home(t)
	if err := provider.Save(provider.Provider{ID: "pa", Name: "Relay", Key: "k", Models: []string{"luna"}, Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	remove := func() model {
		t.Helper()
		m := press(t, model{w: 160, h: 40}, "2")
		m.prow = slices.IndexFunc(m.provs, func(p provider.Provider) bool { return p.ID == "pa" })
		if m.prow < 0 {
			t.Fatal("no row for the provider")
		}
		return press(t, m, "d", "d")
	}
	s := settings.Load()
	s.Vision = "pa/luna"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	wantFlash(t, remove(), false, "Relay is used by Settings › Models › Image recognition: pick another model there first")
	if _, err := provider.Find("pa"); err != nil {
		t.Fatal("removed under a setting")
	}
	s.Vision = ""
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	wantFlash(t, remove(), true, "removed Relay")
	if _, err := provider.Find("pa"); err == nil {
		t.Error("still there")
	}
}
