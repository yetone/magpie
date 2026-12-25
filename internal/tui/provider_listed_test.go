package tui

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// u on a provider goes round the editor's three choices (#2105): every
// model listed, all but those in a routing group, only through groups.
func TestTUIProviderListedThreeWays(t *testing.T) {
	home(t)
	m := press(t, model{w: 140, h: 40}, "2")
	for _, c := range []struct {
		unlist, hide bool
		flash, note  string
	}{
		{false, true, "lists its models but for those a listed routing group has", "grouped ones hidden"},
		{true, false, "serves only through routing groups", "groups only"},
		{false, false, "its models are listed", ""},
	} {
		m = press(t, m, "u")
		p, err := provider.Find("a")
		if err != nil || p.Unlisted != c.unlist || p.HideGrouped != c.hide {
			t.Fatalf("u saved unlisted %v, hideGrouped %v, %v; want %v, %v", p.Unlisted, p.HideGrouped, err, c.unlist, c.hide)
		}
		if !strings.Contains(m.flash, c.flash) {
			t.Errorf("u said %q, want %q", m.flash, c.flash)
		}
		v := m.View()
		for _, note := range []string{"grouped ones hidden", "groups only"} {
			if has := strings.Contains(strings.ReplaceAll(v, "list/groups only", ""), note); has != (note == c.note) {
				t.Errorf("after %q the row says %q: %v", c.flash, note, has)
			}
		}
	}
}
