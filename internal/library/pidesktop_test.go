package library

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
)

// piDesktopHere installs PI-Desktop in the sandbox: its app, and its data
// folder as the app opened once leaves it.
func piDesktopHere(t *testing.T, h string) {
	t.Helper()
	holdApp(t, h, "PI-Desktop.app", "net.aiuo.pi-desktop")
	if err := os.MkdirAll(filepath.Join(h, ".pi-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readPIDesktopServer(t *testing.T, p string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(read(t, p)), &m); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return m
}

// connor_yang on Discord: PI-Desktop was in none of the Library's pickers.
// Its host reads servers and skills in ~/.agents ($PI_DESKTOP_AGENTS_DIR)
// and Pi's ~/.pi/agent/AGENTS.md as its instructions (PI-Desktop v0.23.0).
func TestPIDesktopTarget(t *testing.T) {
	h := sandbox(t)
	piDesktopHere(t, h)
	tg := targetByID("pi-desktop")
	if tg == nil {
		t.Fatalf("pi-desktop is not a target: %v", ids(Targets()))
	}
	agents := filepath.Join(h, ".agents")
	if tg.MCP == nil || tg.MCP.Path != filepath.Join(agents, "servers") || tg.MCP.Format != fmtPIDesktop {
		t.Errorf("mcp: %+v", tg.MCP)
	}
	if tg.Skills != filepath.Join(agents, "skills") || tg.Copy {
		t.Errorf("skills: %q copy %v", tg.Skills, tg.Copy)
	}
	pi := filepath.Join(h, ".pi", "agent")
	if tg.Instructions != filepath.Join(pi, "AGENTS.md") || tg.Override != "" {
		t.Errorf("instructions: %q override %q", tg.Instructions, tg.Override)
	}
	for _, kind := range []string{"mcp", "skills", "instructions"} {
		if id, err := Takes("pi-desktop", kind); id != "pi-desktop" || err != nil {
			t.Errorf("Takes(pi-desktop, %s): %q %v", kind, id, err)
		}
	}

	other := filepath.Join(h, "elsewhere")
	t.Setenv("PI_DESKTOP_AGENTS_DIR", " "+other+" ")
	if tg := targetByID("pi-desktop"); tg == nil || tg.MCP.Path != filepath.Join(other, "servers") || tg.Skills != filepath.Join(other, "skills") {
		t.Errorf("$PI_DESKTOP_AGENTS_DIR: %+v", tg)
	}
	// relative: read from where PI-Desktop was started, which magpie
	// doesn't know
	t.Setenv("PI_DESKTOP_AGENTS_DIR", "rel/agents")
	if tg := targetByID("pi-desktop"); tg == nil || tg.MCP != nil || tg.Skills != "" || tg.Instructions == "" {
		t.Errorf("a relative $PI_DESKTOP_AGENTS_DIR: %+v", tg)
	}
	t.Setenv("PI_DESKTOP_AGENTS_DIR", "")

	// Pi reads a CLAUDE.md of the user's there: an AGENTS.md of magpie's
	// would come first to Pi, so PI-Desktop gets none
	write(t, filepath.Join(pi, "CLAUDE.md"), "# mine\n")
	if tg := targetByID("pi-desktop"); tg == nil || tg.Instructions != "" {
		t.Errorf("with Pi's CLAUDE.md: %+v", tg)
	}
	// unless Pi reads another folder
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(h, "pi-elsewhere"))
	if tg := targetByID("pi-desktop"); tg == nil || tg.Instructions != filepath.Join(pi, "AGENTS.md") {
		t.Errorf("with Pi elsewhere: %+v", tg)
	}
	t.Setenv("PI_CODING_AGENT_DIR", "")
	// and once there is an AGENTS.md it is PI-Desktop's file
	write(t, filepath.Join(pi, "AGENTS.md"), "# mine too\n")
	if tg := targetByID("pi-desktop"); tg == nil || tg.Instructions != filepath.Join(pi, "AGENTS.md") {
		t.Errorf("with an AGENTS.md: %+v", tg)
	}
}

// A server is a file of PI-Desktop's McpConfig in servers, by its id:
// stdio or http, the user's own files, a label or description of theirs
// and the file they named themselves left as they are.
func TestPIDesktopMCP(t *testing.T) {
	h := sandbox(t)
	piDesktopHere(t, h)
	dir := filepath.Join(h, ".agents", "servers")
	write(t, filepath.Join(dir, "my-github.json"), `{
  "id": "gh",
  "label": "GitHub",
  "description": "mine",
  "transport": "stdio",
  "command": "gh-mcp",
  "args": [],
  "env": {},
  "headers": {}
}`)
	// a file PI-Desktop can't parse (no label) is none of its servers
	write(t, filepath.Join(dir, "half.json"), `{"id": "half", "transport": "stdio", "command": "x"}`)

	agents := []string{"pi-desktop"}
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"K": "V"}, CallTimeout: 300, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer abc"}, Agents: agents}
	for _, s := range []Server{stdio, web} {
		ok(t)(SaveServer("", s))
	}
	fs := filepath.Join(dir, "fs.json")
	if got := read(t, fs); got != `{
  "id": "fs",
  "label": "fs",
  "transport": "stdio",
  "command": "npx",
  "args": [
    "-y",
    "@mcp/fs"
  ],
  "env": {
    "K": "V"
  },
  "timeoutSeconds": 300
}` {
		t.Errorf("fs.json:\n%s", got)
	}
	w := readPIDesktopServer(t, filepath.Join(dir, "web.json"))
	if w["id"] != "web" || w["label"] != "web" || w["transport"] != "http" || w["url"] != "https://example.com/mcp" {
		t.Errorf("web.json: %v", w)
	} else if hd, _ := w["headers"].(map[string]any); hd["Authorization"] != "Bearer abc" {
		t.Errorf("web headers: %v", w)
	}
	for _, k := range []string{"command", "args", "env", "timeoutSeconds", "enabled", "type"} {
		if _, ok := w[k]; ok {
			t.Errorf("web.json has %s: %v", k, w)
		}
	}
	if st, err := os.Stat(fs); err != nil || os.PathSeparator == '/' && st.Mode().Perm() != 0o600 {
		t.Errorf("a new server file is the user's alone: %v %v", st, err)
	}
	if got := read(t, filepath.Join(dir, "my-github.json")); !strings.Contains(got, `"description": "mine"`) {
		t.Errorf("the user's server changed:\n%s", got)
	}

	// the user names magpie's server in PI-Desktop and describes it, and
	// its timeout is theirs: a sync keeps all three
	m := readPIDesktopServer(t, fs)
	m["label"], m["description"], m["timeoutSeconds"] = "Files", "my files", 45
	b, _ := json.MarshalIndent(m, "", "  ")
	write(t, fs, string(b))
	ok(t)(Sync())
	if m := readPIDesktopServer(t, fs); m["label"] != "Files" || m["description"] != "my files" || m["timeoutSeconds"] != float64(45) {
		t.Errorf("a sync undid the user's label, description or timeout: %v", m)
	}

	tg := targetByID("pi-desktop")
	got, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	if s := got["web"]; s == nil || !s.same(&web) {
		t.Errorf("web read back as %+v", s)
	}
	if s := got["fs"]; s == nil || s.Command != "npx" || s.Env["K"] != "V" {
		t.Errorf("fs read back as %+v", s)
	}
	if got["gh"] == nil || got["gh"].Command != "gh-mcp" || got["half"] != nil {
		t.Errorf("the user's read back as %+v, half as %+v", got["gh"], got["half"])
	}
	before := read(t, fs)
	ok(t)(Sync())
	if read(t, fs) != before {
		t.Errorf("a sync rewrote a server that is as the library has it:\n%s", read(t, fs))
	}

	// what PI-Desktop can't take
	for _, c := range []struct {
		s    Server
		want error
	}{
		{Server{Name: "s", Transport: "sse", URL: "https://example.com/sse"}, errNoSSE},
		{Server{Name: "1st", Transport: "stdio", Command: "npx"}, errPIDesktopName},
		{Server{Name: "a.b", Transport: "stdio", Command: "npx"}, errPIDesktopName},
		{Server{Name: "rel", Transport: "stdio", Command: "bin/server"}, errPIDesktopCommand},
		{Server{Name: "up", Transport: "stdio", Command: h + string(filepath.Separator) + ".." + string(filepath.Separator) + "server"}, errPIDesktopCommand},
	} {
		if err := tg.MCP.supports(&c.s); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, want %v", c.s, err, c.want)
		}
	}
	// a ${NAME}: PI-Desktop gives env and headers as written
	if err := tg.MCP.supports(&Server{Name: "ref", Transport: "http", URL: "https://example.com", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}}); err == nil {
		t.Errorf("a ${TOKEN} header is taken")
	}
	if err := tg.MCP.supports(&Server{Name: "abs", Transport: "stdio", Command: filepath.Join(h, "bin", "server")}); err != nil {
		t.Errorf("a full path: %v", err)
	}

	for _, s := range []string{"fs", "web"} {
		ok(t)(RemoveServer(s))
	}
	es, _ := os.ReadDir(dir)
	var left []string
	for _, e := range es {
		left = append(left, e.Name())
	}
	if strings.Join(left, " ") != "half.json my-github.json" {
		t.Errorf("after: %v", left)
	}
}

// A file by the server's name that PI-Desktop doesn't read as that server
// is the user's: never written over.
func TestPIDesktopMCPNotOurs(t *testing.T) {
	h := sandbox(t)
	piDesktopHere(t, h)
	p := filepath.Join(h, ".agents", "servers", "fs.json")
	write(t, p, `{"id": "fs", `)
	SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"pi-desktop"}})
	if got := read(t, p); got != `{"id": "fs", ` {
		t.Errorf("wrote over a file PI-Desktop can't read:\n%s", got)
	}
	// one that has another id
	write(t, p, `{"id": "other", "label": "o", "transport": "stdio", "command": "x"}`)
	SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"pi-desktop"}})
	if got := read(t, p); !strings.Contains(got, `"other"`) {
		t.Errorf("wrote over another server's file:\n%s", got)
	}
}

// A server whose id is in a file the user named is written there, not as
// a second file PI-Desktop would pass over for the same id.
func TestPIDesktopMCPInUsersFile(t *testing.T) {
	h := sandbox(t)
	piDesktopHere(t, h)
	dir := filepath.Join(h, ".agents", "servers")
	p := filepath.Join(dir, "a-fs.json")
	write(t, p, `{"id": "fs", "label": "Files", "transport": "stdio", "command": "old"}`)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"pi-desktop"}}))
	if m := readPIDesktopServer(t, p); m["command"] != "npx" || m["label"] != "Files" {
		t.Errorf("a-fs.json: %v", m)
	}
	if _, err := os.Stat(filepath.Join(dir, "fs.json")); !os.IsNotExist(err) {
		t.Errorf("fs.json written beside it: %v", err)
	}
}

// PI-Desktop's instructions are Pi's ~/.pi/agent/AGENTS.md, written once
// for both.
func TestPIDesktopInstructions(t *testing.T) {
	h := sandbox(t)
	piDesktopHere(t, h)
	pi := filepath.Join(h, ".pi", "agent")
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"pi-desktop"}}))
	want := blockBegin + "\nUse tabs.\n" + blockEnd + "\n"
	if s := read(t, filepath.Join(pi, "AGENTS.md")); s != want {
		t.Fatalf("Pi's AGENTS.md:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"pi-desktop", "pi"}}))
	if s := read(t, filepath.Join(pi, "AGENTS.md")); s != want {
		t.Fatalf("Pi's AGENTS.md, both on:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{}}))
	if b, err := os.ReadFile(filepath.Join(pi, "AGENTS.md")); err == nil && strings.Contains(string(b), "Use tabs.") {
		t.Errorf("still there after both were turned off:\n%s", b)
	}
}

// piDesktopDB makes PI-Desktop's data folder dir as its first start does:
// pi.sqlite with its tables (the agent package's fixture of 0.23.0's) and
// secrets/.machine-key.
func piDesktopDB(t *testing.T, dir string) {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "agent", "testdata", "pidesktop", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secrets", ".machine-key"), bytes.Repeat([]byte{7}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "pi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`PRAGMA journal_mode = WAL`, string(schema)} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// billion-context for PI-Desktop (connor_yang on Discord): bili has no
// plugin for it and its host loads no Pi package, so magpie's row in its
// providers goes through bili's /bili/ prefix as Hermes's provider does:
// switched on, bili start answers and the row's base_url is behind the
// prefix; off, it is on the gateway again and magpie's bili start ends.
// bili's plugin installer never runs for it.
func TestBiliPIDesktopThroughPrefix(t *testing.T) {
	h := sandbox(t)
	f := newFakeBili(t, h)
	dir := filepath.Join(h, "pd-data")
	t.Setenv("PI_DESKTOP_DATA_DIR", dir)
	piDesktopDB(t, dir)
	var pd *agent.Agent
	for _, a := range agent.All() {
		if a.ID == "pi-desktop" {
			pd = a
		}
	}
	if pd == nil {
		t.Fatal("no PI-Desktop")
	}
	if err := pd.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	gw := gateway.URL() + "/v1"
	if u := agent.PIDesktopURL(pd); u != gw {
		t.Fatalf("on magpie: %q", u)
	}

	serving, served, stopped := false, 0, 0
	was := []any{biliServe, biliStop, biliServing}
	biliServe = func(string) error { served++; serving = true; return nil }
	biliStop = func() { stopped++; serving = false }
	biliServing = func() bool { return serving }
	t.Cleanup(func() {
		biliServe = was[0].(func(string) error)
		biliStop = was[1].(func())
		biliServing = was[2].(func() bool)
	})

	if on, ok := biliOnFor(t)["pi-desktop"]; !ok || on {
		t.Fatalf("PI-Desktop offered %v, on %v", ok, on)
	}
	v, err := SetBili("pi-desktop", true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Restart, []string{"pi-desktop"}) || v.Backup == "" {
		t.Fatalf("restart %v, backup %q", v.Restart, v.Backup)
	}
	if u := agent.PIDesktopURL(pd); u != biliPrefix+gw || served != 1 {
		t.Fatalf("served %d, url %q", served, u)
	}
	if !biliOnFor(t)["pi-desktop"] {
		t.Fatal("PI-Desktop isn't shown on")
	}
	// a sync keeps it
	if err := pd.Sync(); err != nil {
		t.Fatal(err)
	}
	if u := agent.PIDesktopURL(pd); u != biliPrefix+gw {
		t.Fatalf("after a sync: %q", u)
	}
	if _, err := SetBili("pi-desktop", false); err != nil {
		t.Fatal(err)
	}
	if u := agent.PIDesktopURL(pd); u != gw || stopped != 1 || biliOnFor(t)["pi-desktop"] {
		t.Fatalf("stopped %d, url %q", stopped, u)
	}
	if len(filter(f.runs, "plugin install", "plugin remove")) != 0 {
		t.Fatalf("ran %v", f.runs)
	}
}

// PI-Desktop's MCP client is Electron's net.fetch, whose requests carry
// Chromium's Mozilla/ agent and Sec-Fetch-Site: none, so the router's
// entry it is given here carries the hub key that tells it apart from a
// web page (#5522); no other agent's entry does, and none with a remote
// gateway, which has its own key.
func TestPIDesktopHubEntryCarriesTheHubKey(t *testing.T) {
	h := hubSandbox(t)
	piDesktopHere(t, h)
	key := gateway.HubKey()
	if key == "" {
		t.Fatal("no hub key")
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude", "pi-desktop"}}))
	ok(t)(SetMCPHub(true))
	m := readPIDesktopServer(t, filepath.Join(h, ".agents", "servers", HubEntry+".json"))
	hdr, _ := m["headers"].(map[string]any)
	if m["url"] != strings.TrimRight(gateway.URL(), "/")+gateway.HubMCPPath+"pi-desktop" || hdr[gateway.HubKeyHeader] != key || len(hdr) != 1 {
		t.Errorf("PI-Desktop's router entry: %v", m)
	}
	if e := entryOf(t, "claude", HubEntry); e == nil || e["headers"] != nil {
		t.Errorf("Claude Code's router entry: %v", e)
	}
	// an entry the magpie before wrote, with no key, is given it at the
	// next sync (the app's start), with nothing for the user to do
	hub := filepath.Join(h, ".agents", "servers", HubEntry+".json")
	write(t, hub, `{"id": "magpie", "label": "magpie", "transport": "http", "url": "`+m["url"].(string)+`", "timeoutSeconds": 60}`)
	ok(t)(Sync())
	if hdr, _ := readPIDesktopServer(t, hub)["headers"].(map[string]any); hdr[gateway.HubKeyHeader] != key {
		t.Errorf("an entry from before, synced: %s", read(t, hub))
	}
	pi := targetByID("pi-desktop")
	remote := *pi
	ag := *pi.Agent
	ag.Gateway = func() string { return "http://172.20.0.1:3425" }
	remote.Agent = &ag
	if e := (&Library{}).hubServerFor(&remote); e.Headers[gateway.HubKeyHeader] != "" {
		t.Errorf("PI-Desktop at a remote gateway: %+v", e)
	}
}
