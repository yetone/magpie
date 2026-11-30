package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// fakeSettings stands for internal/settingsmcp's tools, which the gateway
// package doesn't import: it records each call.
type fakeSettings struct{ calls []string }

func (f *fakeSettings) Tools() []any {
	return []any{
		map[string]any{"name": "get_config", "inputSchema": map[string]any{"type": "object"}},
		map[string]any{"name": "set_setting", "inputSchema": map[string]any{"type": "object"}},
	}
}

func (f *fakeSettings) Call(_ context.Context, name string, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, name+" "+string(args))
	return "said " + name, nil
}

func withSettingsTools(t *testing.T) *fakeSettings {
	t.Helper()
	f := &fakeSettings{}
	was := SettingsMCP
	SettingsMCP = f
	t.Cleanup(func() { SettingsMCP = was })
	return f
}

// How this computer's magpie is set up, and a change to it, are for its
// own agents alone: another computer, even with a key, a tunnel's page
// and a browser are turned away, and nothing is called.
func TestSettingsMCPOnlyForAgentsHere(t *testing.T) {
	fresh(t)
	f := withSettingsTools(t)
	h := lanGuard(New().Handler())
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	m := readMCP(t, mcpPostTo(h, SettingsMCPPath, "127.0.0.1:50000", list))
	if len(m.Result.Tools) != 2 || m.Result.Tools[0].Name != "get_config" {
		t.Fatalf("tools: %+v", m.Result.Tools)
	}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_setting","arguments":{"key":"vision","value":"off"}}}`
	for _, c := range []struct {
		name, addr string
		hdr        []string
	}{
		{"a page", "127.0.0.1:50000", []string{"Origin", "http://127.0.0.1:3425"}},
		{"a null origin", "127.0.0.1:50000", []string{"Origin", "null"}},
		{"a browser", "127.0.0.1:50000", []string{"User-Agent", "Mozilla/5.0", "Sec-Fetch-Mode", "cors"}},
		{"another computer", "192.0.2.7:4000", nil},
	} {
		for _, body := range []string{list, call} {
			if w := mcpPostTo(h, SettingsMCPPath, c.addr, body, c.hdr...); w.Code == 200 {
				t.Errorf("%s was answered: %s", c.name, w.Body)
			}
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("called %v", f.calls)
	}
	m = readMCP(t, mcpPostTo(h, SettingsMCPPath, "127.0.0.1:50000", call))
	if m.Error != nil || len(m.Result.Content) != 1 || m.Result.Content[0].Text != "said set_setting" || len(f.calls) != 1 {
		t.Fatalf("%+v %v", m, f.calls)
	}
}

// Another computer is turned away while magpie is shared on the local
// network and the request carries its key, as from a Remote magpie.
func TestSettingsMCPNotSharedWithAKey(t *testing.T) {
	fresh(t)
	withSettingsTools(t)
	_, secrets := newCaller(t, "Friend")
	h := lanGuard(New().Handler())
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if w := mcpPostTo(h, SettingsMCPPath, "192.0.2.7:4000", list, "Authorization", "Bearer "+secrets[0]); w.Code == 200 {
		t.Fatalf("a keyed caller elsewhere was answered: %s", w.Body)
	}
}

// A gateway key held to some models is someone else's to use: it isn't
// told the providers, nor moves the agents, even here.
func TestSettingsMCPRefusesAHeldKey(t *testing.T) {
	fresh(t)
	f := withSettingsTools(t)
	keys, secrets := newCaller(t, "Narrow")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"relay/m1"}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_config","arguments":{}}}`
	w := mcpPostTo(h, SettingsMCPPath, "127.0.0.1:50000", call, "Authorization", "Bearer "+secrets[0])
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), provider.KeyHeldCode) || len(f.calls) != 0 {
		t.Fatalf("%d %s, called %v", w.Code, w.Body, f.calls)
	}
}

// A key let use some MCP servers is held to them here as everywhere: one
// let use only the sessions server isn't given the settings one.
func TestSettingsMCPHeldToTheKeysServers(t *testing.T) {
	fresh(t)
	f := withSettingsTools(t)
	keys, secrets := newCaller(t, "Sessions only")
	if _, err := access.Update("mcp-key", access.Change{Key: keys[0].ID, MCP: []string{sessionsServerName}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_config","arguments":{}}}`
	if w := mcpPostTo(h, SettingsMCPPath, "127.0.0.1:50000", call, "Authorization", "Bearer "+secrets[0]); w.Code == 200 && !strings.Contains(w.Body.String(), `"error"`) || len(f.calls) != 0 {
		t.Fatalf("%d %s, called %v", w.Code, w.Body, f.calls)
	}
}

// With no tools in this build the server lists none and its calls say so;
// ownMCP leaves it out.
func TestSettingsMCPWithoutTools(t *testing.T) {
	fresh(t)
	was := SettingsMCP
	SettingsMCP = nil
	t.Cleanup(func() { SettingsMCP = was })
	h := lanGuard(New().Handler())
	m := readMCP(t, mcpPostTo(h, SettingsMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if len(m.Result.Tools) != 0 {
		t.Fatalf("tools: %+v", m.Result.Tools)
	}
	if got := ownMCPNames(t, New()); got[settingsServerName] != "" {
		t.Fatalf("listed %v", got)
	}
	withSettingsTools(t)
	if got := ownMCPNames(t, New()); got[settingsServerName] != SettingsMCPPath {
		t.Fatalf("not listed: %v", got)
	}
}
