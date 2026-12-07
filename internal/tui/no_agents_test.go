package tui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/settings"
)

// A computer with no agent for magpie to set (a server, a container: sppp
// on Discord) opens the terminal on Providers instead of quitting, with
// every page a key away and none of them panicking on the empty list. In
// gateway mode the Agents page is left out, as magpie web leaves it out;
// with gateway mode turned off, the Agents page says in one line where
// other computers' agents connect.
func TestNoAgentsOpensOnProviders(t *testing.T) {
	home(t)
	wasD, wasG := detectedAgents, gatewayOn
	t.Cleanup(func() { detectedAgents, gatewayOn = wasD, wasG })
	detectedAgents = func() []*agent.Agent { return nil }

	for _, gw := range []bool{true, false} {
		t.Run("gateway="+strconv.FormatBool(gw), func(t *testing.T) {
			gatewayOn = func() bool { return gw }
			m := newModel()
			m.w, m.h = 160, 40
			if m.page != pageProviders {
				t.Fatalf("opened on page %v (%s), not Providers", m.page, pageNames[m.page])
			}
			if !strings.Contains(m.View(), "▸ A") {
				t.Fatalf("the Providers page doesn't list the providers:\n%s", m.View())
			}
			want := []page{pageProviders, pageGroups, pageUsage, pageSessions, pageLibrary}
			if !gw {
				want = append([]page{pageAgents}, want...)
			}
			if tabs := m.header(); strings.Contains(tabs, "agents") == gw {
				t.Fatalf("gateway mode %v, and the tabs are %q", gw, tabs)
			}
			if keys := m.pagesKeys(); keys != "1–"+strconv.Itoa(len(want)) {
				t.Fatalf("the hints say %q for %d pages", keys, len(want))
			}
			// each page by its number, its view drawn
			for i, p := range want {
				m = press(t, m, strconv.Itoa(i+1))
				if m.page != p {
					t.Fatalf("%d went to %s, not %s", i+1, pageNames[m.page], pageNames[p])
				}
				_ = m.View()
			}
			if _, ok := m.pageKey(strconv.Itoa(len(want) + 1)); ok {
				t.Fatalf("%d goes to a page, with %d shown", len(want)+1, len(want))
			}
			// ] goes round the pages shown, back to the first
			m = press(t, m, "1")
			for i := range want {
				m = press(t, m, "]")
				if p := want[(i+1)%len(want)]; m.page != p {
					t.Fatalf("] %d times went to %s, not %s", i+1, pageNames[m.page], pageNames[p])
				}
			}
			m = press(t, m, "[")
			if m.page != want[len(want)-1] {
				t.Fatalf("[ from %s went to %s", pageNames[want[0]], pageNames[m.page])
			}
			if gw {
				return
			}
			// the Agents page with no agent: one line, and a row's keys
			// do nothing
			m = press(t, m, "1")
			if v := m.View(); !strings.Contains(v, "agents on other computers connect through Remote magpie or magpie agent config") {
				t.Fatalf("the empty Agents page says:\n%s", v)
			}
			m = press(t, m, "j", "k", "down", "up", "l", "h", "tab", "shift+tab", "enter", " ")
			if m.page != pageAgents || m.mode != modeList {
				t.Fatalf("a row's key on no agents moved to page %s, mode %v", pageNames[m.page], m.mode)
			}
		})
	}
}

// Gateway mode in the terminal is decided as magpie web's is
// (gatewaymode.Decide): Settings' On and Off win over every other input.
func TestTUIGatewayModeFollowsSettings(t *testing.T) {
	home(t)
	for _, c := range []struct {
		mode string
		on   bool
	}{{"on", true}, {"off", false}} {
		s := settings.Load()
		s.GatewayMode = c.mode
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		if m := newModel(); m.gateway != c.on {
			t.Fatalf("Settings say gateway mode %q, and the terminal's is %v", c.mode, m.gateway)
		}
	}
}
