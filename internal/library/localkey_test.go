package library

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

func keyHere(t *testing.T, on bool) string {
	t.Helper()
	k := gateway.LocalKey()
	if k == "" {
		t.Fatal("no local key made")
	}
	if err := settings.SetLocalKey(on); err != nil {
		t.Fatal(err)
	}
	if gateway.KeyHere() != on {
		t.Fatalf("KeyHere %v", gateway.KeyHere())
	}
	return k
}

// While a key is asked of this computer's apps too (Settings → Network and
// sharing → Advanced → Require a key on this computer, mrchi110108 on X),
// what the Library gives an agent through the gateway carries it: the
// hub's entry, a server Codex is given through /mcp/run, and the install
// links for Cursor and VS Code; PI-Desktop's entry keeps the hub key
// beside it. Turned off, every entry is written again without it.
func TestLibraryEntriesCarryTheKeyHere(t *testing.T) {
	h := hubSandbox(t)
	piDesktopHere(t, h)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude", "pi-desktop"}}))
	ok(t)(SetMCPHub(true))
	if e := entryOf(t, "claude", HubEntry); e == nil || e["headers"] != nil {
		t.Fatalf("off, Claude Code's router entry: %v", e)
	}

	k := keyHere(t, true)
	if err := KeyHereChanged(); err != nil {
		t.Fatal(err)
	}
	hdr, _ := entryOf(t, "claude", HubEntry)["headers"].(map[string]any)
	if hdr["Authorization"] != "Bearer "+k {
		t.Errorf("on, Claude Code's router entry: %v", entryOf(t, "claude", HubEntry))
	}
	pd := readPIDesktopServer(t, filepath.Join(h, ".agents", "servers", HubEntry+".json"))
	if hdr, _ := pd["headers"].(map[string]any); hdr["Authorization"] != "Bearer "+k || hdr[gateway.HubKeyHeader] != gateway.HubKey() || len(hdr) != 2 {
		t.Errorf("on, PI-Desktop's router entry: %v", pd)
	}

	link, err := HubLink("cursor")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "cursor://anysphere.cursor-deeplink/mcp/install?name=magpie&config="))
	var c struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.Headers["Authorization"] != "Bearer "+k {
		t.Errorf("on, Cursor's link %s (%v)", raw, err)
	}
	link, err = HubLink("vscode")
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.QueryUnescape(strings.TrimPrefix(link, "vscode:mcp/install?"))
	c.Headers = nil
	if err := json.Unmarshal([]byte(q), &c); err != nil || c.Headers["Authorization"] != "Bearer "+k {
		t.Errorf("on, VS Code's link %s (%v)", q, err)
	}

	keyHere(t, false)
	if err := KeyHereChanged(); err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, "claude", HubEntry); e == nil || e["headers"] != nil {
		t.Errorf("off again, Claude Code's router entry: %v", e)
	}
	pd = readPIDesktopServer(t, filepath.Join(h, ".agents", "servers", HubEntry+".json"))
	if hdr, _ := pd["headers"].(map[string]any); hdr["Authorization"] != nil || hdr[gateway.HubKeyHeader] != gateway.HubKey() {
		t.Errorf("off again, PI-Desktop's router entry: %v", pd)
	}
	link, _ = HubLink("cursor")
	raw, _ = base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "cursor://anysphere.cursor-deeplink/mcp/install?name=magpie&config="))
	if strings.Contains(string(raw), "headers") {
		t.Errorf("off again, Cursor's link %s", raw)
	}
}

// Codex on magpie keeps the servers it is given through the gateway while
// a key is asked here: each entry carries the key, a second sync reads it
// back as magpie's own (nothing changed, nothing found as the user's), and
// turned off it is written without it.
func TestRunCodexEntryKeyHere(t *testing.T) {
	h := sandbox(t)
	resetRuns(t)
	runOn = true
	was := runWired
	runWired = func(a *agent.Agent) bool { return true }
	t.Cleanup(func() { resyncs.Wait(); runOn, runWired = false, was })
	if _, err := SaveServer("", Server{Name: "mem", Transport: "stdio", Command: "node", Args: []string{"server.js"}, Agents: []string{"codex"}}); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(h, ".codex/config.toml")
	if codex := read(t, cfg); !strings.Contains(codex, RunPath+"mem") || strings.Contains(codex, "Authorization") {
		t.Fatalf("off:\n%s", codex)
	}
	k := keyHere(t, true)
	if err := KeyHereChanged(); err != nil {
		t.Fatal(err)
	}
	codex := read(t, cfg)
	if !strings.Contains(codex, RunPath+"mem") || !strings.Contains(codex, "Bearer "+k) || strings.Contains(codex, `"server.js"`) {
		t.Fatalf("on:\n%s", codex)
	}
	if r, err := Sync(); err != nil || len(r.Changed) != 0 || len(r.Problems) != 0 {
		t.Fatalf("on, a second sync: %+v %v", r, err)
	}
	if v, err := Read(nil); err != nil {
		t.Fatal(err)
	} else {
		for _, f := range v.FoundServers {
			t.Errorf("on, found as the user's: %+v", f)
		}
	}
	keyHere(t, false)
	if err := KeyHereChanged(); err != nil {
		t.Fatal(err)
	}
	if codex := read(t, cfg); !strings.Contains(codex, RunPath+"mem") || strings.Contains(codex, k) {
		t.Fatalf("off again:\n%s", codex)
	}
}

// A plugin's tools are a Library server at the gateway's own address
// (pluginURL), which the Library's check asks like any other: while a key
// is asked of this computer's apps too it carries it, or the gateway
// answered 401 and the server showed as failing (mrchi110108 on X,
// #10253). A server at another port, or with a key of its own, is asked
// as it was, and turned off nothing is added.
func TestPluginToolsCheckedWithTheKeyHere(t *testing.T) {
	sandbox(t)
	ctx := context.Background()
	own := &Server{Name: "chat", Transport: "http", URL: pluginURL(gateway.URL(), "@magpie-community/opencode-chat"), Plugin: "@magpie-community/opencode-chat"}
	other := &Server{Name: "mine", Transport: "http", URL: "http://127.0.0.1:1/mcp"}
	theirs := &Server{Name: "keyed", Transport: "http", URL: gateway.URL() + "/mcp/x", Headers: map[string]string{"Authorization": "Bearer sk-magpie-key-0123"}}
	auth := func(s *Server) string {
		t.Helper()
		h, bad := remoteHeaders(ctx, s)
		if bad != nil {
			t.Fatalf("%s: %+v", s.Name, *bad)
		}
		return h.Get("Authorization")
	}
	if got := auth(own); got != "" {
		t.Fatalf("off, the plugin's server was asked with %q", got)
	}
	k := keyHere(t, true)
	if got := auth(own); got != "Bearer "+k {
		t.Errorf("on, the plugin's server was asked with %q", got)
	}
	if got := auth(other); got != "" {
		t.Errorf("on, a server at another port was asked with %q", got)
	}
	if got := auth(theirs); got != "Bearer sk-magpie-key-0123" {
		t.Errorf("on, a server with a key of its own was asked with %q", got)
	}
	keyHere(t, false)
	if got := auth(own); got != "" {
		t.Errorf("off again, the plugin's server was asked with %q", got)
	}
}
