package gateway

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin's tool the user turned off in the Library, or a plugin hidden
// from agents, is neither listed to nor run for another computer at the
// plugin tools' own addresses, as it isn't at the MCP router; the tools
// left on keep their names. A caller on this computer, whose agent has
// the Library's word in its own config, is served as before. With the
// Library unreadable another computer is given none.
func TestToolsMCPHoldsAnotherComputerToTheLibrary(t *testing.T) {
	fresh(t)
	ran := fakePluginTools(t, []plugin.PluginTools{
		{Spec: "opencode-box", Tools: []plugin.Tool{{Name: "look"}, {Name: "wipe"}}},
		{Spec: "opencode-mail", Tools: []plugin.Tool{{Name: "send"}}},
	})
	hidden := map[string]bool{"opencode-box wipe": true, "opencode-mail send": true}
	var unread error
	old := PluginToolsOff
	PluginToolsOff = func() (func(string, string) bool, error) {
		return func(plugin, tool string) bool { return hidden[plugin+" "+tool] }, unread
	}
	t.Cleanup(func() { PluginToolsOff = old })
	_, secrets := newCaller(t, "Laptop")
	h := lanGuard(New().Handler())
	ask := func(from, path, body string) string {
		t.Helper()
		w := relayCall(h, from, http.MethodPost, path, secrets[0], body)
		if w.Code != http.StatusOK {
			t.Fatalf("%s from %s: %d %s", path, from, w.Code, w.Body)
		}
		return w.Body.String()
	}
	names := func(from, path string) []string {
		t.Helper()
		var out []string
		for _, n := range []string{"box_look", "box_wipe", "mail_send", "look", "wipe", "send"} {
			if strings.Contains(ask(from, path, toolsList), `"name":"`+n+`"`) {
				out = append(out, n)
			}
		}
		return out
	}

	all, box, mail := ToolsMCPPath, ToolsMCPOne+"box", ToolsMCPOne+"mail"
	for path, want := range map[string][]string{all: {"box_look"}, box: {"look"}, mail: nil} {
		if got := names(relayAway, path); !slices.Equal(got, want) {
			t.Errorf("%s lists another computer %q, want %q", path, got, want)
		}
	}
	for path, want := range map[string][]string{all: {"box_look", "box_wipe", "mail_send"}, box: {"look", "wipe"}, mail: {"send"}} {
		if got := names(here, path); !slices.Equal(got, want) {
			t.Errorf("%s lists this computer %q, want %q", path, got, want)
		}
	}
	for path, name := range map[string]string{all: "box_wipe", box: "wipe", mail: "send"} {
		if said := ask(relayAway, path, toolsCall(name, `{}`)); !strings.Contains(said, "turned off in magpie's Library") {
			t.Errorf("%s ran %s for another computer: %s", path, name, said)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("ran what is turned off: %q", *ran)
	}
	ask(relayAway, all, toolsCall("box_look", `{}`))
	ask(here, box, toolsCall("wipe", `{}`))
	if len(*ran) != 2 {
		t.Errorf("ran %q, want look for the other computer and wipe for this one", *ran)
	}

	*ran, unread = nil, errors.New("library.json is cut short")
	for path, name := range map[string]string{all: "box_look", box: "look"} {
		if got := names(relayAway, path); got != nil {
			t.Errorf("the Library unreadable: %s lists another computer %q", path, got)
		}
		if said := ask(relayAway, path, toolsCall(name, `{}`)); !strings.Contains(said, "can't be read") {
			t.Errorf("the Library unreadable: %s answered %s", path, said)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("the Library unreadable: ran %q", *ran)
	}
	if ask(here, box, toolsCall("look", `{}`)); len(*ran) != 1 {
		t.Errorf("the Library unreadable: this computer's own call ran %q", *ran)
	}
}
