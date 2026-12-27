package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The plugins' tools at their own addresses (ToolsMCPPath, ToolsMCPOne)
// are given to whom the MCP router gives a program of this computer: not
// to a caller from elsewhere whose key is held to models, accounts or a
// spend limit, whatever address it asks at. Refused, no tool is run or
// even listed, the plugin host isn't asked, and the list of magpie's own
// servers doesn't name them. A tool given to a caller get_skill refuses
// is told none of the Library's skills, here and through the router.
func TestToolsMCPByCaller(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	fakePluginTools(t, nil)
	toolsAre(t, 1)
	var asked, ran int
	var withheld string
	pluginTools = func(context.Context) ([]plugin.PluginTools, error) {
		asked++
		return []plugin.PluginTools{{Spec: "opencode-weather-tools", Tools: []plugin.Tool{{Name: "now", Description: "The weather."}}}}, nil
	}
	runPluginTool = func(ctx context.Context, _, _ string, _ json.RawMessage, _ string) (plugin.ToolAnswer, error) {
		ran++
		withheld = plugin.SkillsWithheld(ctx)
		return plugin.ToolAnswer{Text: "sunny"}, nil
	}
	withHub(t, &fakeHub{
		on: true,
		tools: map[string][]HubTool{"opencode": {
			{Server: "weather", Tool: "now", Spec: hubSpec("now")},
		}},
		servers: map[string][]HubServer{"opencode": {{Name: "weather", Program: true}}},
		call: func(ctx context.Context, _, tool string) (json.RawMessage, error) {
			got, err := RunPluginToolOf(ctx, "opencode-weather-tools", tool, nil, "opencode")
			if err != nil {
				return nil, err
			}
			return json.RawMessage(`{"content":[{"type":"text","text":"` + got.Text + `"}]}`), nil
		},
	})
	h := lanGuard(New().Handler())

	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:9/v1", Key: "sk-A", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Laptop", "Models", "Accounts", "Limit", "No models", "Servers", "Memory")
	set := func(action string, c access.Change) {
		t.Helper()
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(err)
		}
	}
	set("models-key", access.Change{Key: keys[1].ID, Models: []string{"openai/gpt-5"}})
	set("accounts-key", access.Change{Key: keys[2].ID, Accounts: []string{"relay/" + provider.KeyID("sk-A")}})
	setLimit(t, keys[3].ID, &access.Limit{Period: "day", Tokens: 700})
	set("models-key", access.Change{Key: keys[4].ID, Models: []string{access.NoModels}})
	set("mcp-key", access.Change{Key: keys[5].ID, MCP: []string{"magpie-tools", "weather"}})
	set("models-key", access.Change{Key: keys[6].ID, Models: []string{"openai/gpt-5"}})
	set("memory-key", access.Change{Key: keys[6].ID, Memory: true})
	s := settings.Load()
	s.CORSOrigins = []string{"https://app.example.com"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	page := []string{"Origin", "https://app.example.com", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors"}
	const there = "192.0.2.7:4000"
	one := ToolsMCPOne + "weather-tools"
	for _, c := range []struct {
		who, addr    string
		key          int // -1: none
		hdr          []string
		given, reads bool // the tools, and the Library's skills in them
	}{
		{"an agent here", here, -1, nil, true, true},
		{"an agent here with a key held to models", here, 1, nil, true, true},
		{"a key from there", there, 0, nil, true, true},
		{"a key held to models", there, 1, nil, false, false},
		{"a key held to accounts", there, 2, nil, false, false},
		{"a key with a spend limit", there, 3, nil, false, false},
		{"a key for MCP servers only", there, 4, nil, true, true},
		{"a key held to MCP servers", there, 5, nil, true, false},
		{"a key held to models with memory", there, 6, nil, false, true},
		{"a page the user let in", there, 0, page, true, false},
		{"a page the user let in, here", here, 0, page, true, false},
		{"a page with a key held to models, here", here, 1, page, false, false},
	} {
		hdr := slices.Clone(c.hdr)
		if c.key >= 0 {
			hdr = append(hdr, "Authorization", "Bearer "+secrets[c.key])
		}
		for _, at := range []struct{ path, tool string }{{ToolsMCPPath, "weather-tools_now"}, {one, "now"}} {
			asked, ran, withheld = 0, 0, ""
			l := hubPostAt(h, at.path, c.addr, toolsList, hdr...)
			w := hubPostAt(h, at.path, c.addr, toolsCall(at.tool, `{}`), hdr...)
			if !c.given {
				if l.Code != http.StatusForbidden || w.Code != http.StatusForbidden || asked != 0 || ran != 0 {
					t.Errorf("%s at %s: tools/list %d, tools/call %d, the plugins asked %d times and run %d", c.who, at.path, l.Code, w.Code, asked, ran)
				}
				if !strings.Contains(w.Body.String(), "model, account or spend limit") {
					t.Errorf("%s at %s: told %q", c.who, at.path, w.Body)
				}
				continue
			}
			if !strings.Contains(l.Body.String(), "The weather.") || !strings.Contains(w.Body.String(), "sunny") || ran != 1 {
				t.Errorf("%s at %s: tools/list %d %s, tools/call %d %s", c.who, at.path, l.Code, l.Body, w.Code, w.Body)
			}
			if (withheld == "") != c.reads {
				t.Errorf("%s at %s: skills withheld for %q, want them told %v", c.who, at.path, withheld, c.reads)
			}
		}

		// through the router: the same tool of the same plugin
		ran, withheld = 0, ""
		w := hubPost(h, "opencode", c.addr, toolsCall("weather__now", `{"q":"x"}`), hdr...)
		if (ran == 1) != c.given {
			t.Errorf("%s through the router: run %d times: %d %s", c.who, ran, w.Code, w.Body)
		} else if c.given && (withheld == "") != c.reads {
			t.Errorf("%s through the router: skills withheld for %q, want them told %v", c.who, withheld, c.reads)
		}

		r := httptest.NewRequest(http.MethodGet, OwnMCPPath, nil)
		r.RemoteAddr, r.Host = c.addr, "127.0.0.1:3425"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if told := strings.Contains(w.Body.String(), `"magpie-tools"`); w.Code != 200 || told != c.given {
			t.Errorf("%s: %s told of the plugins' tools %v: %d %s", c.who, OwnMCPPath, told, w.Code, w.Body)
		}
	}
}
