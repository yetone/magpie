package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func editFile(t *testing.T, path, old, new string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		t.Fatalf("%s has no %q:\n%s", path, old, b)
	}
	write(t, path, strings.Replace(string(b), old, new, 1))
}

func fsFor(agents ...string) Server {
	return Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: agents}
}

// What the user added to a server's entry in Codex's config.toml, its
// approval mode and a tool's, is there again once the entry magpie took
// out is written back: the router's, switched off and on (huipeng on
// Discord), and a server's own.
func TestOwnFieldsComeBackWithTheEntry(t *testing.T) {
	h := hubSandbox(t)
	cfg := filepath.Join(h, ".codex/config.toml")
	const own = "default_tools_approval_mode = \"approve\"\nstartup_timeout_ms = 45000\n"
	const tool = "\n[mcp_servers.%s.tools.search]\napproval_mode = \"prompt\"\noutput_token_limit = 4000\n"
	add := func(name string) map[string]any {
		t.Helper()
		editFile(t, cfg, "[mcp_servers."+name+"]\n", "[mcp_servers."+name+"]\n"+own)
		b, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		write(t, cfg, strings.TrimRight(string(b), "\n")+"\n"+strings.ReplaceAll(tool, "%s", name))
		return entryOf(t, "codex", name)
	}
	check := func(when, name string, want map[string]any) {
		t.Helper()
		got := entryOf(t, "codex", name)
		if got["default_tools_approval_mode"] != "approve" || !reflect.DeepEqual(got["tools"], want["tools"]) || got["startup_timeout_ms"] != want["startup_timeout_ms"] {
			t.Errorf("%s, %s's entry:\n got %v\nwant %v", when, name, got, want)
		}
	}

	ok(t)(SaveServer("", fsFor("codex")))
	ok(t)(SetMCPHub(true))
	router := add(HubEntry)
	ok(t)(Sync())
	check("synced", HubEntry, router)
	for range 2 {
		ok(t)(SetMCPHub(false))
		if e := entryOf(t, "codex", HubEntry); e != nil {
			t.Fatalf("off, the router is still there: %v", e)
		}
		ok(t)(SetMCPHub(true))
		check("off and on", HubEntry, router)
	}
	ok(t)(SetMCPHub(false))

	fs := add("fs")
	ok(t)(SaveServer("fs", fsFor()))
	if e := entryOf(t, "codex", "fs"); e != nil {
		t.Fatalf("off, fs is still there: %v", e)
	}
	ok(t)(SaveServer("fs", fsFor("codex")))
	check("off and on", "fs", fs)

	// a change of the server while it was off is the one written
	ok(t)(SaveServer("fs", fsFor()))
	changed := fsFor("codex")
	changed.Args = []string{"-y", "fs@2"}
	ok(t)(SaveServer("fs", changed))
	check("changed while off", "fs", fs)
	if got := entryOf(t, "codex", "fs")["args"]; !reflect.DeepEqual(got, []any{"-y", "fs@2"}) {
		t.Errorf("changed while off, args %v", got)
	}

	// nothing stays behind of one that is on, or gone from the Library
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if own := l.Applied["codex"].Own; own["fs"] != nil {
		t.Errorf("fs is on, still kept: %v", own)
	}
	ok(t)(SaveServer("fs", fsFor()))
	ok(t)(RemoveServer("fs"))
	if l, err = load(); err != nil {
		t.Fatal(err)
	}
	if a := l.Applied["codex"]; a != nil && a.Own["fs"] != nil {
		t.Errorf("fs is gone, still kept: %v", a.Own)
	}
	ok(t)(SaveServer("", fsFor("codex")))
	if e := entryOf(t, "codex", "fs"); e["default_tools_approval_mode"] != nil || e["tools"] != nil {
		t.Errorf("a new server by an old name took the old one's fields: %v", e)
	}
}

// The same in a JSON file and a YAML one; and what magpie wrote itself, or
// an entry switched off by hand, isn't the user's to come back.
func TestOwnFieldsComeBackInEveryFormat(t *testing.T) {
	h := hubSandbox(t)
	ok(t)(SaveServer("", fsFor("claude", "goose")))
	claude := filepath.Join(h, ".claude.json")
	b, err := os.ReadFile(claude)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	e := doc["mcpServers"].(map[string]any)["fs"].(map[string]any)
	e["alwaysLoad"] = true
	e["note"] = map[string]any{"n": 3, "list": []any{"a", 1.5}}
	if b, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	write(t, claude, string(b))
	goose := filepath.Join(h, ".config/goose/config.yaml")
	g := entryOf(t, "goose", "fs")
	if g == nil {
		t.Fatal("Goose has no fs")
	}
	editFile(t, goose, "\n  fs:\n", "\n  fs:\n    available_tools: [read, list]\n")

	ok(t)(SaveServer("fs", fsFor()))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][]string{"claude": {"alwaysLoad", "note"}, "goose": {"available_tools"}} {
		own := l.Applied[id].Own["fs"]
		if len(own) != len(want) {
			t.Errorf("%s: kept %v, want only %v", id, own, want)
		}
		for _, k := range want {
			if own[k] == nil {
				t.Errorf("%s: %s isn't kept: %v", id, k, own)
			}
		}
	}

	ok(t)(SaveServer("fs", fsFor("claude", "goose")))
	got := entryOf(t, "claude", "fs")
	if s, _ := json.Marshal(got["note"]); got["alwaysLoad"] != true || string(s) != `{"list":["a",1.5],"n":3}` {
		t.Errorf("Claude Code's fs: %v", got)
	}
	if s, _ := json.Marshal(entryOf(t, "goose", "fs")["available_tools"]); string(s) != `["read","list"]` {
		t.Errorf("Goose's fs: %v", entryOf(t, "goose", "fs"))
	}

	// a new name is the same server: on in one agent, off in the other
	ok(t)(SaveServer("fs", fsFor("claude")))
	files := fsFor("claude")
	files.Name = "files"
	ok(t)(SaveServer("fs", files))
	if got := entryOf(t, "claude", "files"); got["alwaysLoad"] != true || got["note"] == nil {
		t.Errorf("Claude Code's fs under its new name: %v", got)
	}
	files = fsFor("claude", "goose")
	files.Name = "files"
	ok(t)(SaveServer("files", files))
	if got := entryOf(t, "goose", "files"); got["available_tools"] == nil {
		t.Errorf("Goose's fs under its new name: %v", got)
	}
}

// The tools turned off in the Library and the timeouts set there are
// magpie's own words in the entry: not kept, while a tool the user turned
// off there by hand is.
func TestOwnFieldsLeaveOutWhatMagpieWrote(t *testing.T) {
	h := hubSandbox(t)
	s := fsFor("codex")
	s.DisabledTools = []string{"delete"}
	s.StartupTimeout, s.CallTimeout = 40, 90
	ok(t)(SaveServer("", s))
	e := entryOf(t, "codex", "fs")
	if e["disabled_tools"] == nil || e["startup_timeout_sec"] == nil || e["tool_timeout_sec"] == nil {
		t.Fatalf("Codex's fs: %v", e)
	}
	editFile(t, filepath.Join(h, ".codex/config.toml"), "disabled_tools = [", "disabled_tools = [\"mine\", ")
	// the Library's own say changes in the same save that turns it off
	off := fsFor()
	off.DisabledTools = []string{}
	off.StartupTimeout, off.CallTimeout = 50, 100
	ok(t)(SaveServer("fs", off))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(l.Applied["codex"].Own["fs"]); string(b) != `{"disabled_tools":["mine"]}` {
		t.Errorf("kept %s, want only the tool turned off by hand", b)
	}
	on := fsFor("codex")
	on.DisabledTools = []string{}
	on.StartupTimeout, on.CallTimeout = 50, 100
	ok(t)(SaveServer("fs", on))
	e = entryOf(t, "codex", "fs")
	if b, _ := json.Marshal([]any{e["disabled_tools"], e["startup_timeout_sec"], e["tool_timeout_sec"]}); string(b) != `[["mine"],50,100]` {
		t.Errorf("back on: %s in %v", b, e)
	}
}
