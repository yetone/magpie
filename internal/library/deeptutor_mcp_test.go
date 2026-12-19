package library

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// deeptutorWorkspace is Open DeepTutor's runtime home in the sandbox h,
// as agent.deeptutorHome finds it on this system.
func deeptutorWorkspace(h string) string {
	base := filepath.Join(h, ".config") // sandbox's XDG_CONFIG_HOME
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(h, "Library", "Application Support")
	case "windows":
		base = filepath.Join(h, "AppData", "Local") // LOCALAPPDATA unset
	}
	return filepath.Join(base, "Open DeepTutor", "workspace")
}

// deeptutorMCPFile is DeepTutor's mcp.json, read as its servers.
func deeptutorMCPFile(t *testing.T, p string) map[string]map[string]any {
	t.Helper()
	var f struct {
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatalf("%v:\n%s", err, read(t, p))
	}
	return f.Servers
}

// theirs is a server of the user's as DeepTutor's own settings page
// saves it: the model dumped whole (services/mcp/config.py
// save_mcp_config), every field there.
const deeptutorTheirs = `{
  "servers": {
    "mine": {
      "type": "stdio",
      "command": "uvx",
      "args": ["mcp-server-time"],
      "env": {},
      "cwd": "",
      "url": "",
      "headers": {},
      "tool_timeout": 120,
      "enabled_tools": ["get_current_time"],
      "disabled_tools": [],
      "enabled": true,
      "allow_private_network": false,
      "auth": "",
      "catalog_entry": ""
    }
  }
}`

// Library → MCP reaches DeepTutor (TJHHHH on Discord): its servers go
// into data/user/settings/mcp.json in Open DeepTutor's runtime home,
// under servers, in its own shape: a type of stdio, sse or
// streamableHttp, command/args/env or url/headers, a call's timeout in
// seconds held to 600, never a null or a name its model refuses (either
// empties the whole file for DeepTutor), and the user's own entries and
// fields kept (DeepTutor v1.7.7 services/mcp/config.py).
func TestDeepTutorMCP(t *testing.T) {
	h := sandbox(t)
	ws := deeptutorWorkspace(h)
	p := filepath.Join(ws, "data", "user", "settings", "mcp.json")
	write(t, p, deeptutorTheirs)
	tg := targetByID("deeptutor")
	if tg == nil || tg.MCP == nil {
		t.Fatalf("deeptutor has no MCP target: %+v", tg)
	}
	if tg.MCP.Path != p || tg.MCP.Format != fmtDeepTutor {
		t.Errorf("mcp: %+v, want %s", tg.MCP, p)
	}
	if id, err := Takes("deeptutor", "mcp"); id != "deeptutor" || err != nil {
		t.Errorf("Takes(deeptutor, mcp): %q %v", id, err)
	}

	agents := []string{"deeptutor"}
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"ROOT": "/tmp"}, CallTimeout: 900, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer abc"}, Agents: agents}
	events := Server{Name: "events_1", Transport: "sse", URL: "https://example.com/events", Agents: agents}
	for _, s := range []Server{stdio, web, events} {
		ok(t)(SaveServer("", s))
	}

	f := deeptutorMCPFile(t, p)
	for name, s := range f {
		if !deeptutorServerName.MatchString(name) {
			t.Errorf("a name DeepTutor refuses, which empties its file: %q", name)
		}
		for k, v := range s {
			if v == nil {
				t.Errorf("%s.%s is null, which DeepTutor's model refuses:\n%s", name, k, read(t, p))
			}
		}
	}
	if fs := f["fs"]; fs["type"] != "stdio" || fs["command"] != "npx" || fs["tool_timeout"] != float64(600) {
		t.Errorf("fs (900s held to DeepTutor's 600): %v", fs)
	} else if e, _ := fs["env"].(map[string]any); e["ROOT"] != "/tmp" {
		t.Errorf("fs env: %v", fs)
	}
	if w := f["web"]; w["type"] != "streamableHttp" || w["url"] != "https://example.com/mcp" {
		t.Errorf("web: %v", w)
	} else if hd, _ := w["headers"].(map[string]any); hd["Authorization"] != "Bearer abc" {
		t.Errorf("web headers: %v", w)
	} else if _, ok := w["tool_timeout"]; ok {
		t.Errorf("web, with no call timeout, was given one: %v", w)
	}
	if e := f["events_1"]; e["type"] != "sse" || e["url"] != "https://example.com/events" {
		t.Errorf("events_1, SSE, which DeepTutor speaks: %v", e)
	}
	if m := f["mine"]; m["command"] != "uvx" || m["tool_timeout"] != float64(120) || m["enabled_tools"] == nil || m["catalog_entry"] != "" {
		t.Errorf("the user's entry kept: %v", m)
	}

	// read back, and left as they are by a sync that changes nothing
	read1, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{stdio, web, events} {
		if s := read1[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote servers that are as the library has them:\n%s", read(t, p))
	}

	// DeepTutor's own save writes every field of the model, magpie's
	// entries too: they still read as magpie's, and a sync leaves them
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	for name, e := range doc["servers"] {
		for k, v := range map[string]any{"cwd": "", "url": "", "headers": map[string]any{}, "env": map[string]any{}, "args": []any{}, "command": "", "tool_timeout": float64(30), "enabled_tools": []any{"*"}, "disabled_tools": []any{}, "enabled": true, "allow_private_network": false, "auth": "", "catalog_entry": ""} {
			if _, ok := e[k]; !ok {
				e[k] = v
			}
		}
		doc["servers"][name] = e
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	write(t, p, string(raw))
	resaved, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{stdio, web, events} {
		if s := resaved[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s, saved by DeepTutor, read back as %+v", want.Name, s)
		}
	}

	// a type left out is the one DeepTutor works out (resolved_type)
	for _, c := range []struct {
		m    map[string]any
		want string
	}{
		{map[string]any{"command": "npx"}, "stdio"},
		{map[string]any{"url": "https://example.com/sse/"}, "sse"},
		{map[string]any{"url": "https://example.com/mcp"}, "http"},
		{map[string]any{"type": "sse", "url": "https://example.com/mcp"}, "sse"},
	} {
		if s, _ := tg.MCP.decode("x", c.m); s == nil || s.Transport != c.want {
			t.Errorf("%v read as %+v, want %s", c.m, s, c.want)
		}
	}

	// what DeepTutor can't take isn't written: a name its model refuses
	// (the Library's own names all pass; one from elsewhere might not),
	// and a ${NAME}, which it would send as written
	if err := tg.MCP.supports(&Server{Name: "my.server", Transport: "stdio", Command: "x"}); !errors.Is(err, errDeepTutorName) {
		t.Errorf("my.server: %v", err)
	}
	if err := tg.MCP.supports(&Server{Name: "-x", Transport: "stdio", Command: "x"}); !errors.Is(err, errDeepTutorName) {
		t.Errorf("-x: %v", err)
	}
	if err := tg.MCP.supports(&Server{Name: "gh", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}}); !errors.Is(err, errNoEnvRef) {
		t.Errorf("a ${NAME} header: %v", err)
	}

	// turned off for DeepTutor, or removed: magpie's entries go, the
	// user's stay with every field
	off := stdio
	off.Agents = []string{"gemini"}
	ok(t)(SaveServer("fs", off))
	if f := deeptutorMCPFile(t, p); f["fs"] != nil || f["web"] == nil {
		t.Errorf("fs turned off for DeepTutor:\n%s", read(t, p))
	}
	for _, s := range []string{"web", "events_1"} {
		ok(t)(RemoveServer(s))
	}
	after, _ := tg.MCP.read()
	if len(after) != 1 || after["mine"] == nil {
		t.Errorf("after: %+v\n%s", after, read(t, p))
	}
	if m := deeptutorMCPFile(t, p)["mine"]; m["tool_timeout"] != float64(120) || m["enabled_tools"] == nil || m["auth"] != "" {
		t.Errorf("lost the user's fields: %v", m)
	}
}

// With the MCP router on, DeepTutor is given the one magpie entry, a
// streamable-HTTP url to the hub's address for deeptutor, and the
// Library's servers' own entries go; its own entries stay. Off again, the
// servers come back.
func TestDeepTutorMCPRouter(t *testing.T) {
	h := hubSandbox(t)
	p := filepath.Join(deeptutorWorkspace(h), "data", "user", "settings", "mcp.json")
	write(t, p, deeptutorTheirs)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"deeptutor"}}))
	r, err := SetMCPHub(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range r.Problems {
		if pr.Agent == "deeptutor" {
			t.Errorf("problem: %+v", pr)
		}
	}
	f := deeptutorMCPFile(t, p)
	m := f["magpie"]
	if u, _ := m["url"].(string); !strings.HasSuffix(u, gateway.HubMCPPath+"deeptutor") || m["type"] != "streamableHttp" || f["fs"] != nil || f["mine"] == nil {
		t.Fatalf("deeptutor with the router on:\n%s", read(t, p))
	}
	if v, ok := m["tool_timeout"].(float64); ok && (v < 1 || v > 600) {
		t.Errorf("the router's tool_timeout %v is past DeepTutor's 1 to 600, which empties its file", v)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.ID == "deeptutor" && a.Hub != "on" {
			t.Errorf("deeptutor's hub %q, want on", a.Hub)
		}
	}
	ok(t)(SetMCPHub(false))
	if got := read(t, p); !strings.Contains(got, `"fs"`) || strings.Contains(got, `"magpie"`) || !strings.Contains(got, `"get_current_time"`) {
		t.Errorf("deeptutor with the router off again:\n%s", got)
	}
}
