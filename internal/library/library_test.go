package library

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// sandbox is a home with every agent magpie can give the library to, and
// nothing on PATH, so only these are found.
// agyHere sets Antigravity CLI up in home h: its folder, and agy where
// its installer puts it, ~/.gemini/bin, on no PATH. The folder alone is
// what an uninstall leaves (King_ FuFu on Discord), no target of the
// library's.
func agyHere(t *testing.T, h string) {
	t.Helper()
	write(t, filepath.Join(h, ".gemini", "antigravity-cli", "settings.json"), "{}")
	testenv.Program(t, filepath.Join(h, ".gemini", "bin", "agy"), "#!/bin/sh\n")
	write(t, filepath.Join(h, ".gemini", "bin", "agy.exe"), "")
}

// zcodeAppHere installs ZCode's app in home h, where magpie looks for it
// on macOS and Windows; there ~/.zcode alone is what an uninstall leaves.
func zcodeAppHere(t *testing.T, h string) {
	t.Helper()
	write(t, filepath.Join(h, "Applications", "ZCode.app", "Contents", "Info.plist"),
		"<plist><dict><key>CFBundleIdentifier</key><string>dev.zcode.app</string><key>CFBundleShortVersionString</key><string>4.2.0</string></dict></plist>")
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	write(t, filepath.Join(h, "AppData", "Local", "Programs", "ZCode", "ZCode.exe"), "MZ")
}

func sandbox(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	// Gemini CLI is found by its binary alone
	bin := filepath.Join(h, "bin")
	testenv.Program(t, filepath.Join(bin, "gemini"), "#!/bin/sh\n")
	write(t, filepath.Join(bin, "gemini.exe"), "")
	// the other fixture agents' CLIs beside their folders, as on a machine
	// where they are really installed: with the folder alone each would be
	// gone (CLIMissing, #2177) and no target of the library's. Only these:
	// a stand-in for an agent no folder here keeps would have it detected
	// by its binary alone in every test.
	for _, name := range []string{
		"claude", "codex", "opencode", "mimo", "deveco", "pi", "goose",
		"cursor-agent", "copilot", "crush", "dsh",
	} {
		testenv.Program(t, filepath.Join(bin, name), "#!/bin/sh\n")
		write(t, filepath.Join(bin, name+".exe"), "")
	}
	t.Setenv("PATH", bin)
	// never the machine's global node_modules
	roots := piGlobalRoots
	piGlobalRoots = func() []string { return nil }
	t.Cleanup(func() { piGlobalRoots = roots })
	// a terminal's PATH is the test's, never the developer's login shell's
	up := userPath
	userPath = func() []string { return filepath.SplitList(os.Getenv("PATH")) }
	t.Cleanup(func() { userPath = up })
	for _, k := range agentenv.Vars {
		t.Setenv(k, "")
	}
	t.Setenv("APPDATA", "")
	t.Setenv("LOCALAPPDATA", "")
	// never the developer's own GitHub token, sent to a fake GitHub
	for _, k := range GitHubTokenEnv {
		t.Setenv(k, "")
	}
	for _, f := range []string{
		".claude/settings.json", ".codex/config.toml", ".gemini/settings.json",
		".config/opencode/opencode.json", ".config/mimocode/mimocode.json", ".config/deveco/deveco.jsonc", ".pi/agent/settings.json", ".config/goose/config.yaml",
		".cursor/cli-config.json", ".copilot/settings.json", ".config/crush/crush.json", ".dsh/profiles/web/cordis.patch.yml",
	} {
		write(t, filepath.Join(h, f), "")
	}
	// each server is written as the library has it: the telemetry
	// opt-outs, on by default, are turned on by the tests about them
	// (mcp_notrack_test.go, TestServerEveryFormat)
	if err := settings.SetMCPTelemetry(true); err != nil {
		t.Fatal(err)
	}
	// a sync the test set going in the background (resync) ends before
	// the folder and the environment above go: one still writing into
	// .config/magpie fails the folder's removal (#9117)
	t.Cleanup(resyncs.Wait)
	return h
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// holdCLI puts a CLI of the given name in the sandbox's bin, beside the
// agent folder the test wrote: the folder alone is an uninstall that left
// it behind (#2177), and no target of the library's. An empty name is
// nothing, for an agent with no install command, which is never gone.
func holdCLI(t *testing.T, h, bin string) {
	t.Helper()
	if bin == "" {
		return
	}
	testenv.Program(t, filepath.Join(h, "bin", bin), "#!/bin/sh\n")
	write(t, filepath.Join(h, "bin", bin+".exe"), "")
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// ok fails the test on an error or a problem: ok(t)(SaveServer(…)).
func ok(t *testing.T) func(*Result, error) *Result {
	return func(r *Result, err error) *Result {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Problems) > 0 {
			t.Fatalf("problems: %+v", r.Problems)
		}
		return r
	}
}

func ids(ts []*Target) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Agent.ID)
	}
	return out
}

func TestTargets(t *testing.T) {
	sandbox(t)
	got := ids(Targets())
	for _, id := range []string{"claude", "codex", "gemini", "opencode", "mimocode", "deveco", "pi", "goose", "cursor", "copilot", "crush", "dsh"} {
		if !slices.Contains(got, id) {
			t.Errorf("%s not a target: %v", id, got)
		}
	}
}

// On Windows Crush's crush.json is in %LOCALAPPDATA%\crush, but its CRUSH.md
// is read from ~/.config/crush, as everywhere else; one beside crush.json is
// never read.
func TestCrushInstructionsWhereCrushReadsThem(t *testing.T) {
	h := sandbox(t)
	app := filepath.Join(h, "AppData", "Local")
	t.Setenv("LOCALAPPDATA", app)
	write(t, filepath.Join(app, "crush", "crush.json"), "")
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"crush"}}))
	if s := read(t, filepath.Join(h, ".config", "crush", "CRUSH.md")); s != blockBegin+"\nUse tabs.\n"+blockEnd+"\n" {
		t.Errorf("~/.config/crush/CRUSH.md:\n%q", s)
	}
	if _, err := os.Stat(filepath.Join(app, "crush", "CRUSH.md")); !os.IsNotExist(err) {
		t.Error("a CRUSH.md Crush doesn't read was written beside crush.json")
	}
}

// Alma takes skills, in ~/.config/alma/skills (#824), MCP servers, in
// ~/.config/alma/mcp.json (#1292), and instructions, in
// ~/.config/alma/USER.md, which its main chat reads into its system
// prompt (#2315).
func TestTakesAlma(t *testing.T) {
	sandbox(t)
	for _, kind := range []string{"instructions", "skills", "mcp"} {
		if id, err := Takes("alma", kind); err != nil || id != "alma" {
			t.Errorf("%s: %q %v", kind, id, err)
		}
	}
}

// almaHere makes Alma's data folder, which is what has it detected, and
// returns its USER.md.
func almaHere(t *testing.T, h string) string {
	t.Helper()
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(cfg, "alma"), 0o755)
	return filepath.Join(h, ".config", "alma", "USER.md")
}

// almaFront is how Alma reads its owner from USER.md (getOwnerInfo in
// 0.4.164's out/main/index.js): the YAML front matter, from the file's
// first line, unanchored otherwise.
var almaFront = regexp.MustCompile(`^---\n([\s\S]*?)\n---`)

// Jie211's USER.md, as Alma's own setup writes one, keeps its front matter
// first and its profile whole when Alma is given the shared instructions:
// magpie's part goes after it, and turning Alma off leaves the file as it
// was (#2315).
func TestAlmaInstructionsKeepTheProfile(t *testing.T) {
	h := sandbox(t)
	user := almaHere(t, h)
	if tg := targetByID("alma"); tg == nil || tg.Instructions != user || !tg.Profile {
		t.Fatalf("alma: %+v", tg)
	}
	mine := "---\nname: \"Jie\"\ntelegram_id: \"123456789\"\ndiscord_id: \"\"\n---\n# About My Human\n- Name: Jie\n- Language: 中文\n"
	write(t, user, mine)
	shared := "交流用中文，代码注释和文档默认用英文。"
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"alma"}}))
	got := read(t, user)
	if want := mine + "\n" + blockBegin + "\n" + shared + "\n" + blockEnd + "\n"; got != want {
		t.Errorf("USER.md:\n%q\nwant\n%q", got, want)
	}
	if m := almaFront.FindStringSubmatch(got); m == nil || !strings.Contains(m[1], `telegram_id: "123456789"`) {
		t.Errorf("Alma no longer reads its owner from USER.md:\n%s", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
	if got := read(t, user); got != mine {
		t.Errorf("USER.md after Alma is off:\n%q", got)
	}
}

// Alma with no USER.md gets one with magpie's part alone, taken away again
// when Alma is turned off.
func TestAlmaInstructionsWithoutUserMD(t *testing.T) {
	h := sandbox(t)
	user := almaHere(t, h)
	shared := "Reply in English."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"alma"}}))
	if got := read(t, user); got != blockBegin+"\n"+shared+"\n"+blockEnd+"\n" {
		t.Errorf("USER.md:\n%q", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
	if _, err := os.Stat(user); !os.IsNotExist(err) {
		t.Errorf("USER.md left behind: %v", err)
	}
}

// Moving Alma's own lines into the shared text would take its owner's
// profile out of USER.md, and the telegram_id Alma knows its owner by,
// into every agent's file: it is refused and nothing changes (#2315).
func TestAlmaProfileIsNotImported(t *testing.T) {
	h := sandbox(t)
	user := almaHere(t, h)
	mine := "---\nname: \"Jie\"\ntelegram_id: \"123456789\"\n---\n# About My Human\n- Name: Jie\n"
	write(t, user, mine)
	if _, err := ImportInstructions("alma"); err == nil || !strings.Contains(err.Error(), "profile") {
		t.Errorf("import: %v", err)
	}
	if got := read(t, user); got != mine {
		t.Errorf("USER.md:\n%q", got)
	}
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	if v.Shared != "" {
		t.Errorf("shared text: %q", v.Shared)
	}
	i := slices.IndexFunc(v.Agents, func(a AgentInstructions) bool { return a.Agent == "alma" })
	if i < 0 || !v.Agents[i].Profile || v.Agents[i].On {
		t.Errorf("alma on the page: %+v", v.Agents)
	}
}

// Claude Desktop keeps its instructions in its own settings and OpenChamber
// reads OpenCode's: the refusal says where they go instead, and lists the
// agents here that take that kind (MOMO on Discord: "has no user-wide
// place" said neither).
func TestTakesSaysWhereInstead(t *testing.T) {
	sandbox(t)
	_, err := Takes("claude-desktop", "instructions")
	if err == nil || !strings.Contains(err.Error(), "give them to claude") || !strings.Contains(err.Error(), "agents here that take instructions: ") || !strings.Contains(err.Error(), "gemini") {
		t.Errorf("claude-desktop instructions: %v", err)
	}
	for _, kind := range []string{"instructions", "mcp", "skills"} {
		if _, err := Takes("openchamber", kind); err == nil || !strings.Contains(err.Error(), "give them to opencode") {
			t.Errorf("openchamber %s: %v", kind, err)
		}
	}
}

// Every format writes a server so that reading it back gives it again, and
// taking it out leaves the file as the user had it.
func TestServerEveryFormat(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"numStartups": 3, "mcpServers": {"mine": {"command": "x"}}}`)
	write(t, filepath.Join(h, ".codex/config.toml"), "model = \"gpt-5\"\n\n[mcp_servers.mine]\ncommand = \"x\"\n\n[profiles.a]\nmodel = \"o3\"\n")
	write(t, filepath.Join(h, ".config/goose/config.yaml"), "GOOSE_MODEL: x\nextensions:\n  developer:\n    enabled: true\n    type: builtin\n    name: developer\n")
	write(t, filepath.Join(h, ".config/opencode/opencode.json"), "{\n  // mine\n  \"theme\": \"x\"\n}\n")
	before := map[string]string{}
	for _, tg := range Targets() {
		if tg.MCP != nil {
			before[tg.Agent.ID] = read(t, tg.MCP.Path)
		}
	}
	all := ids(Targets())
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs", "/tmp/a b"},
		Env: map[string]string{"TOKEN": "t\"q"}, Agents: all}
	// with the telemetry opt-outs, as by default: every format writes them
	ok(t)(SetMCPNoTrack(true))
	ok(t)(SaveServer("", stdio))
	remote := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer x"}, Agents: all}
	ok(t)(SaveServer("", remote))

	for _, tg := range Targets() {
		if tg.MCP == nil {
			continue
		}
		got, err := tg.MCP.read()
		if err != nil {
			t.Fatalf("%s: %v", tg.Agent.ID, err)
		}
		for _, want := range []Server{*withOptOuts(&stdio), remote} {
			s := got[want.Name]
			if s == nil || !s.same(&want) {
				t.Errorf("%s: %s read back as %+v\n%s", tg.Agent.ID, want.Name, s, read(t, tg.MCP.Path))
			}
		}
		if got["mine"] == nil && strings.Contains(before[tg.Agent.ID], `"mine"`) {
			t.Errorf("%s lost the user's server", tg.Agent.ID)
		}
	}
	if s := read(t, filepath.Join(h, ".codex/config.toml")); !strings.HasPrefix(s, "model = \"gpt-5\"") || !strings.Contains(s, "[profiles.a]") {
		t.Errorf("codex config lost the user's:\n%s", s)
	}
	if s := read(t, filepath.Join(h, ".config/opencode/opencode.json")); !strings.Contains(s, "// mine") {
		t.Errorf("opencode lost its comment:\n%s", s)
	}

	ok(t)(RemoveServer("fs"))
	ok(t)(RemoveServer("web"))
	for _, tg := range Targets() {
		if tg.MCP == nil {
			continue
		}
		got, _ := tg.MCP.read()
		if got["fs"] != nil || got["web"] != nil {
			t.Errorf("%s still has them:\n%s", tg.Agent.ID, read(t, tg.MCP.Path))
		}
	}
	for _, id := range []string{"codex", "goose"} {
		tg := targetByID(id)
		if a, b := strings.TrimSpace(before[id]), strings.TrimSpace(read(t, tg.MCP.Path)); a != b {
			t.Errorf("%s isn't as it was:\n%s\n---\n%s", id, a, b)
		}
	}
}

func TestServerKeepsUsersKeys(t *testing.T) {
	h := sandbox(t)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"codex", "copilot", "gemini"}}))
	cfg := filepath.Join(h, ".codex/config.toml")
	write(t, cfg, strings.Replace(read(t, cfg), "command = ", "startup_timeout_sec = 30\ncommand = ", 1))
	cp := filepath.Join(h, ".copilot/mcp-config.json")
	write(t, cp, strings.Replace(read(t, cp), `"*"`, `"read"`, 1))
	gm := filepath.Join(h, ".gemini/settings.json")
	var g map[string]any
	json.Unmarshal(jsonc.ToJSON([]byte(read(t, gm))), &g)
	g["mcpServers"].(map[string]any)["fs"].(map[string]any)["trust"] = true
	b, _ := json.Marshal(g)
	write(t, gm, string(b))

	ok(t)(SaveServer("fs", Server{Name: "fs", Transport: "stdio", Command: "uvx", Agents: []string{"codex", "copilot", "gemini"}}))
	if s := read(t, cfg); !strings.Contains(s, "startup_timeout_sec = 30") || !strings.Contains(s, `"uvx"`) {
		t.Errorf("codex:\n%s", s)
	}
	if s := read(t, cp); !strings.Contains(s, `"read"`) || !strings.Contains(s, `"uvx"`) {
		t.Errorf("copilot:\n%s", s)
	}
	if s := read(t, gm); !strings.Contains(s, `"trust":true`) || !strings.Contains(s, `"uvx"`) {
		t.Errorf("gemini:\n%s", s)
	}
}

func TestDelCodexRemovesServerSubtables(t *testing.T) {
	const before = `[user]
note = '''
[mcp_servers.x.fake]
'''

`
	const server = "[mcp_servers.x]\ncommand = \"runner\"\n\n"
	const env = "[mcp_servers.x.env]\nTOKEN = \"value\"\n\n"
	const arrays = `[[mcp_servers.x.env_vars]]
name = "FIRST"
source = "local"

[[mcp_servers.x.env_vars]]
name = "SECOND"
source = "local"

`
	const after = `[[skills.config]]
path = "/keep-the-skill"

[mcp_servers.xy]
command = "same prefix but another server"

[mcp_servers.y]
command = "keep"
`
	for _, self := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "config.toml")
		write(t, path, before+server+env+arrays+after)
		if err := delCodex(path, "x", self); err != nil {
			t.Fatal(err)
		}
		want := before + after
		if !self {
			want = before + server + after
		}
		if got := read(t, path); got != want {
			t.Fatalf("self=%v, got:\n%s\nwant:\n%s", self, got, want)
		}
		var document map[string]any
		if err := toml.Unmarshal([]byte(read(t, path)), &document); err != nil {
			t.Fatal(err)
		}
		if self && document["mcp_servers"].(map[string]any)["x"] != nil {
			t.Fatal("removed server was implicitly recreated by a child table")
		}
	}
}

func TestDelCodexParseErrorLeavesFileUntouched(t *testing.T) {
	const input = "[mcp_servers.x]\ncommand = \"runner\"\n\n[mcp_servers.x.env]\nTOKEN = \"value\"\n\n[other]\ninvalid = [\n"
	for _, self := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "config.toml")
		write(t, path, input)
		if err := delCodex(path, "x", self); err == nil || !strings.HasPrefix(err.Error(), path+": ") {
			t.Fatalf("expected a parse error naming the file, got %v", err)
		}
		if got := read(t, path); got != input {
			t.Fatalf("changed file after a parse error:\n%s", got)
		}
	}
}

func TestPutCodexPreservesChildArrayValues(t *testing.T) {
	const other = "[mcp_servers.other]\ncommand = \"keep\"\n"
	const input = `[mcp_servers.x]
command = "old"

[[mcp_servers.x.env_vars]]
name = "FIRST"
source = "local"

[[mcp_servers.x.env_vars]]
name = "SECOND"
source = "local"

`
	path := filepath.Join(t.TempDir(), "config.toml")
	write(t, path, input+other)
	f := &mcpFile{Path: path, Format: fmtCodex}
	before, err := f.entries()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.put(&Server{Name: "x", Transport: "stdio", Command: "new"}, before["x"]); err != nil {
		t.Fatal(err)
	}
	after, err := f.entries()
	if err != nil {
		t.Fatal(err)
	}
	if after["x"]["command"] != "new" || !reflect.DeepEqual(after["x"]["env_vars"], before["x"]["env_vars"]) {
		t.Fatalf("lost the user's array values while saving: %v", after["x"])
	}
	if !strings.HasSuffix(read(t, path), other) {
		t.Fatal("changed the other server")
	}
	if err := f.del("x"); err != nil {
		t.Fatal(err)
	}
	after, err = f.entries()
	if err != nil || after["x"] != nil || read(t, path) != other {
		t.Fatalf("server was not completely removed: %v, %v\n%s", after, err, read(t, path))
	}
}

// Every key Codex reads for a server (codex-rs/config/src/mcp_types.rs,
// RawMcpServerConfig) is as the user wrote it after the server is taken
// into the library and saved again for Codex and Claude Code: the value and
// its TOML type, a float written as one among them.
func TestCodexServerKeysSurviveTheLibrary(t *testing.T) {
	h := sandbox(t)
	cfg := filepath.Join(h, ".codex/config.toml")
	write(t, cfg, `model = "gpt-5"

[mcp_servers.inner]
command = "node"
args = ["/srv/mcp.js", "--tool-args", "{\"strict\":true}", "a b"]
cwd = "/srv"
env_vars = ["HOME", { name = "TOKEN", source = "local" }]
startup_timeout_sec = 20.5
startup_timeout_ms = 30000
tool_timeout_sec = 120.0
enabled = true
required = false
supports_parallel_tool_calls = true
tool_input_schema_max_bytes = 50000
default_tools_approval_mode = "approve"
enabled_tools = ["search", "fetch"]
disabled_tools = ["drop"]
startup_readiness = "cached"
omit_tools_from = ["code_mode"]
environment_id = "local"
name = "Inner"

[mcp_servers.inner.env]
API_KEY = "k"
PORT = "8080"

[mcp_servers.inner.tools.search]
approval_mode = "approve"
output_token_limit = 4000

[mcp_servers.web]
url = "https://x.example/mcp"
bearer_token = "b"
bearer_token_env_var = "WEB_TOKEN"
http_headers = { "X-Team" = "a" }
env_http_headers = { "X-Key" = "WEB_KEY" }
http_headers_helper = "/bin/helper"
auth = "oauth"
scopes = ["read", "write"]
oauth_resource = "https://x.example"
startup_timeout_sec = 1e1

[mcp_servers.web.oauth]
client_id = "cid"
client_secret = "s"
callback_url = "http://127.0.0.1:8765/cb"
callback_port = 8765
authorization_server_issuer = "https://id.example"
`)
	f := &mcpFile{Path: cfg, Format: fmtCodex}
	before, err := f.entries()
	if err != nil {
		t.Fatal(err)
	}
	ok(t)(ImportServer("inner"))
	ok(t)(ImportServer("web"))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"inner", "web"} {
		s := *l.server(name)
		if !s.Remote() {
			s.Args = append(slices.Clone(s.Args), "--more")
		}
		s.Agents = []string{"claude", "codex"}
		ok(t)(SaveServer(name, s))
	}
	after, err := f.entries()
	if err != nil {
		t.Fatal(err)
	}
	for name, m := range before {
		for k, v := range m {
			if k == "args" {
				continue
			}
			if got := after[name][k]; !reflect.DeepEqual(got, v) {
				t.Errorf("%s.%s: %#v (%T) came back %#v (%T)", name, k, v, v, got, got)
			}
		}
	}
	if a := after["inner"]["args"]; !reflect.DeepEqual(a, []any{"/srv/mcp.js", "--tool-args", `{"strict":true}`, "a b", "--more"}) {
		t.Errorf("args: %#v", a)
	}
	if t.Failed() {
		t.Log(read(t, cfg))
	}
}

// What a TOML value magpie keeps reads back as the same value and type.
func TestTOMLValueKeepsTypes(t *testing.T) {
	src := "f = 120.0\ng = 1e21\nh = -0.5\ni = 7\nd = 2026-10-06\nlt = 07:32:00.5\nldt = 2026-10-06T07:32:00\nodt = 2026-10-06T07:32:00.123+08:00\ninf = inf\n"
	var want map[string]any
	if err := toml.Unmarshal([]byte(src), &want); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(want)) {
		b.WriteString(k + " = " + tomlValue(want[k]) + "\n")
	}
	var got map[string]any
	if err := toml.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v\n%s", got, want, b.String())
	}
}

func TestServerRenameAndAgents(t *testing.T) {
	h := sandbox(t)
	ok(t)(SaveServer("", Server{Name: "a", Transport: "stdio", Command: "x", Agents: []string{"claude", "cursor"}}))
	ok(t)(SaveServer("a", Server{Name: "b", Transport: "stdio", Command: "x", Agents: []string{"claude", "cursor"}}))
	c := read(t, filepath.Join(h, ".claude.json"))
	if strings.Contains(c, `"a"`) || !strings.Contains(c, `"b"`) {
		t.Errorf("rename:\n%s", c)
	}
	ok(t)(ServerAgents("b", []string{"claude"}))
	if s := read(t, filepath.Join(h, ".cursor/mcp.json")); strings.Contains(s, `"b"`) {
		t.Errorf("cursor still has it:\n%s", s)
	}
	if _, err := SaveServer("", Server{Name: "b", Transport: "stdio", Command: "y"}); err == nil {
		t.Error("a second server by the same name")
	}
	if _, err := SaveServer("", Server{Name: "../x", Transport: "stdio", Command: "y"}); err == nil {
		t.Error("a name that isn't one")
	}
}

// Codex and Goose can't reach a server over SSE: they're told so, the
// others get it.
func TestServerSSE(t *testing.T) {
	sandbox(t)
	r, err := SaveServer("", Server{Name: "s", Transport: "sse", URL: "http://localhost:9/sse", Agents: []string{"claude", "codex", "goose"}})
	if err != nil {
		t.Fatal(err)
	}
	var who []string
	for _, p := range r.Problems {
		who = append(who, p.Agent)
	}
	slices.Sort(who)
	if !slices.Equal(who, []string{"codex", "goose"}) {
		t.Errorf("problems: %+v", r.Problems)
	}
	got, _ := targetByID("claude").MCP.read()
	if got["s"] == nil || got["s"].Transport != "sse" {
		t.Errorf("claude: %+v", got["s"])
	}
}

func TestImportServer(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers": {"gh": {"type": "stdio", "command": "gh-mcp", "args": ["serve"]}}}`)
	write(t, filepath.Join(h, ".cursor/mcp.json"), `{"mcpServers": {"gh": {"command": "gh-mcp", "args": ["serve"]}}}`)
	write(t, filepath.Join(h, ".gemini/settings.json"), `{"mcpServers": {"gh": {"command": "other"}}}`)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.FoundServers) != 1 || v.FoundServers[0].Server.Name != "gh" {
		t.Fatalf("found: %+v", v.FoundServers)
	}
	f := v.FoundServers[0]
	if !slices.Equal(f.Server.Agents, []string{"claude", "cursor"}) || !slices.Equal(f.Others, []string{"gemini"}) {
		t.Errorf("found: %+v", f)
	}
	ok(t)(ImportServer("gh"))
	v, _ = Read(nil)
	if len(v.FoundServers) != 0 || len(v.Servers) != 1 {
		t.Errorf("after: %+v %+v", v.FoundServers, v.Servers)
	}
	ok(t)(RemoveServer("gh"))
	if s := read(t, filepath.Join(h, ".gemini/settings.json")); !strings.Contains(s, "other") {
		t.Errorf("gemini's own went:\n%s", s)
	}
	if s := read(t, filepath.Join(h, ".cursor/mcp.json")); strings.Contains(s, "gh-mcp") {
		t.Errorf("cursor kept it:\n%s", s)
	}
}

func TestInstructions(t *testing.T) {
	h := sandbox(t)
	cl := filepath.Join(h, ".claude/CLAUDE.md")
	write(t, cl, "# Mine\n\nBe brief.\n")
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"claude", "codex"}}))
	s := read(t, cl)
	if !strings.HasPrefix(s, "# Mine\n\nBe brief.\n\n"+blockBegin+"\nUse tabs.\n"+blockEnd) {
		t.Errorf("claude:\n%s", s)
	}
	cx := filepath.Join(h, ".codex/AGENTS.md")
	if s := read(t, cx); s != blockBegin+"\nUse tabs.\n"+blockEnd+"\n" {
		t.Errorf("codex:\n%q", s)
	}
	extra := "Codex only."
	ok(t)(SaveInstructions(InstructionsChange{Extra: map[string]*string{"codex": &extra}}))
	if s := read(t, cx); !strings.Contains(s, "Use tabs.\n\nCodex only.") {
		t.Errorf("codex extra:\n%s", s)
	}

	// edited in the file: left alone until the library changes
	write(t, cl, strings.Replace(read(t, cl), "Use tabs.", "Use spaces.", 1))
	ok(t)(Sync())
	if !strings.Contains(read(t, cl), "Use spaces.") {
		t.Error("an edit in the file was undone")
	}
	iv, _ := ReadInstructions()
	for _, a := range iv.Agents {
		if a.Agent == "claude" && (!a.Edited || a.Own != 3) {
			t.Errorf("claude: %+v", a)
		}
	}
	ok(t)(SaveInstructions(InstructionsChange{Rewrite: []string{"claude"}}))
	if !strings.Contains(read(t, cl), "Use tabs.") {
		t.Error("rewrite didn't")
	}

	// off: magpie's part goes, the user's stays; a file only magpie wrote goes
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
	if s := read(t, cl); s != "# Mine\n\nBe brief.\n" {
		t.Errorf("claude after:\n%q", s)
	}
	if _, err := os.Stat(cx); !os.IsNotExist(err) {
		t.Error("codex's AGENTS.md, only magpie's, is still there")
	}
	if es, _ := os.ReadDir(BackupDir()); len(es) == 0 {
		t.Error("nothing was backed up")
	}
}

// TestInstructionsSetLinkedToAgentsFile is #2349: instructions.md linked to
// the file Claude Code reads. The set was read with magpie's part in it, so
// each sync wrote the whole file into its own part again and it doubled.
func TestInstructionsSetLinkedToAgentsFile(t *testing.T) {
	h := sandbox(t)
	cl := filepath.Join(h, ".claude/CLAUDE.md")
	write(t, cl, "# Mine\n\nBe brief.\n")
	set := filepath.Join(Dir(), "instructions.md")
	if err := os.MkdirAll(filepath.Dir(set), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cl, set); err != nil {
		t.Skip("no symlinks here:", err)
	}
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude", "codex"}}))
	for range 3 {
		ok(t)(Sync())
	}
	if s := read(t, cl); s != "# Mine\n\nBe brief.\n" {
		t.Errorf("claude's file, the set's own, was written into:\n%q", s)
	}
	cx := filepath.Join(h, ".codex/AGENTS.md")
	if s := read(t, cx); s != blockBegin+"\n# Mine\n\nBe brief.\n"+blockEnd+"\n" {
		t.Errorf("codex:\n%q", s)
	}
	iv, _ := ReadInstructions()
	if iv.Shared != "# Mine\n\nBe brief." {
		t.Errorf("shared: %q", iv.Shared)
	}

	// a file grown before: every part magpie wrote into itself comes out
	grown := "# Mine\n\nBe brief.\n"
	for range 4 {
		grown = withBlock(grown, strings.TrimSpace(grown))
	}
	write(t, cl, grown)
	ok(t)(Sync())
	if s := read(t, cl); s != "# Mine\n\nBe brief.\n" {
		t.Errorf("grown file after a sync:\n%q", s)
	}
	if s := read(t, cx); s != blockBegin+"\n# Mine\n\nBe brief.\n"+blockEnd+"\n" {
		t.Errorf("codex after:\n%q", s)
	}
}

func TestImportInstructions(t *testing.T) {
	h := sandbox(t)
	gm := filepath.Join(h, ".gemini/GEMINI.md")
	write(t, gm, "Always answer in French.\n")
	ok(t)(ImportInstructions("gemini"))
	iv, _ := ReadInstructions()
	if iv.Shared != "Always answer in French." {
		t.Errorf("shared: %q", iv.Shared)
	}
	if s := read(t, gm); s != blockBegin+"\nAlways answer in French.\n"+blockEnd+"\n" {
		t.Errorf("gemini:\n%q", s)
	}
}

func skill(t *testing.T, dir, name, desc string) {
	write(t, filepath.Join(dir, "SKILL.md"), "---\nname: "+name+"\ndescription: "+desc+"\n---\n\n# "+name+"\n")
	write(t, filepath.Join(dir, "scripts/run.sh"), "echo hi\n")
}

func TestSkillsFromFolder(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "nested/xlsx"), "xlsx", "Sheets")
	p, err := ProbeSkills(src)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range p.Candidates {
		paths = append(paths, c.Path)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"nested/xlsx", "pdf"}) {
		t.Fatalf("candidates: %+v", p.Candidates)
	}
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude", "codex", "opencode"}))
	for _, d := range []string{".claude/skills/pdf", ".codex/skills/pdf", ".config/opencode/skills/pdf"} {
		if _, err := os.Stat(filepath.Join(h, d, "SKILL.md")); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	// editing the folder is editing the skill
	write(t, filepath.Join(src, "pdf/SKILL.md"), "---\nname: pdf\ndescription: Changed\n---\n")
	v, _ := Read(nil)
	if len(v.Skills) != 1 || v.Skills[0].Description != "Changed" || v.Skills[0].Kind != "folder" {
		t.Errorf("skills: %+v", v.Skills)
	}
	ok(t)(SkillAgents("pdf", []string{"claude"}))
	if _, err := os.Lstat(filepath.Join(h, ".codex/skills/pdf")); !os.IsNotExist(err) {
		t.Error("codex still has it")
	}
	ok(t)(RemoveSkill("pdf"))
	if _, err := os.Lstat(filepath.Join(h, ".claude/skills/pdf")); !os.IsNotExist(err) {
		t.Error("claude still has it")
	}
	if _, err := os.Stat(filepath.Join(src, "pdf/SKILL.md")); err != nil {
		t.Error("the user's folder went with it")
	}
}

func TestSkillConflictAndImport(t *testing.T) {
	h := sandbox(t)
	skill(t, filepath.Join(h, ".claude/skills/notes"), "notes", "Mine")
	ext := filepath.Join(h, "elsewhere/lint")
	skill(t, ext, "lint", "Linked")
	os.MkdirAll(filepath.Join(h, ".codex/skills"), 0o755)
	dirLink(ext, filepath.Join(h, ".codex/skills/lint"))
	os.MkdirAll(filepath.Join(h, ".gemini/skills"), 0o755)
	dirLink(ext, filepath.Join(h, ".gemini/skills/lint"))

	v, _ := Read(nil)
	byName := map[string]FoundSkill{}
	for _, f := range v.FoundSkills {
		byName[f.Name] = f
	}
	if f := byName["lint"]; !slices.Equal(f.Agents, []string{"codex", "gemini"}) || f.Link == "" {
		t.Errorf("lint: %+v", f)
	}
	ok(t)(ImportSkill("notes"))
	ok(t)(ImportSkill("lint"))
	if fi, err := os.Lstat(filepath.Join(h, ".claude/skills/notes")); err != nil || !linkEntry(fi) {
		t.Errorf("notes isn't linked from the library now: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ext, "SKILL.md")); err != nil {
		t.Error("the folder a link pointed to went")
	}
	for _, d := range []string{".codex/skills/lint", ".gemini/skills/lint"} {
		if !ours(filepath.Join(h, d), "lint") {
			t.Errorf("%s isn't the library's", d)
		}
	}

	// the user's own by a name the library has: not overwritten
	skill(t, filepath.Join(h, ".cursor/skills/notes"), "notes", "Cursor's")
	r, err := SkillAgents("notes", []string{"claude", "cursor"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != "cursor" {
		t.Errorf("problems: %+v", r.Problems)
	}
	if !strings.Contains(read(t, filepath.Join(h, ".cursor/skills/notes/SKILL.md")), "Cursor's") {
		t.Error("cursor's own was overwritten")
	}
}

func tarball(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: "owner-repo-abc123/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.WriteHeader(&tar.Header{Name: "owner-repo-abc123/../evil", Mode: 0o644, Typeflag: tar.TypeReg})
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestSkillsFromGitHub(t *testing.T) {
	h := sandbox(t)
	version := "one"
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if strings.Contains(r.URL.Path, "missing") {
			http.NotFound(w, r)
			return
		}
		w.Write(tarball(t, map[string]string{
			"README.md":            "hi",
			"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: PDFs " + version + "\n---\n",
			"skills/pdf/forms.md":  "forms",
			"skills/docx/SKILL.md": "---\nname: docx\ndescription: Word\n---\n",
			"template/SKILL.md":    "---\nname: template\n---\n",
		}))
	}))
	defer srv.Close()
	old := tarballURL
	tarballURL = func(repo, ref string) string { return srv.URL + "/" + repo + "/" + ref }
	defer func() { tarballURL = old }()

	if _, err := ProbeSkills("owner/missing"); err == nil || !strings.Contains(err.Error(), "no repository") {
		t.Errorf("missing: %v", err)
	}
	in := "https://github.com/owner/repo/tree/main/skills"
	p, err := ProbeSkills(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Candidates) != 2 {
		t.Fatalf("candidates: %+v", p.Candidates)
	}
	if asked[len(asked)-1] != "/owner/repo/main" {
		t.Errorf("asked %v", asked)
	}
	ok(t)(InstallSkills(in, []string{"skills/pdf"}, []string{"claude"}))
	if s := read(t, filepath.Join(h, ".claude/skills/pdf/forms.md")); s != "forms" {
		t.Errorf("forms: %q", s)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p.root), "evil")); err == nil {
		t.Error("the tarball wrote outside its folder")
	}
	version = "two"
	ok(t)(UpdateSkill("pdf", false))
	v, _ := Read(nil)
	if v.Skills[0].Description != "PDFs two" || v.Skills[0].Source != in+"/pdf" {
		t.Errorf("after update: %+v", v.Skills[0])
	}
	if !ours(filepath.Join(h, ".claude/skills/pdf"), "pdf") {
		t.Error("claude's link went in the update")
	}
	// installed again, it is had already: not copied a second time
	if r := ok(t)(InstallSkills(in, []string{"skills/pdf"}, nil)); len(r.Installed) != 0 || !slices.Equal(r.Had, []string{"pdf"}) {
		t.Errorf("installed twice: %v, had %v", r.Installed, r.Had)
	}
}

func TestUpdateEverySkill(t *testing.T) {
	h := sandbox(t)
	version, gone := "one", false
	asked := map[string]int{}
	var amu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		amu.Lock()
		asked[r.URL.Path]++
		amu.Unlock()
		if gone && strings.Contains(r.URL.Path, "other") {
			http.NotFound(w, r)
			return
		}
		w.Write(tarball(t, map[string]string{
			"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: PDFs " + version + "\n---\n",
			"skills/docx/SKILL.md": "---\nname: docx\ndescription: Word " + version + "\n---\n",
			"x/SKILL.md":           "---\nname: x\ndescription: X " + version + "\n---\n",
		}))
	}))
	defer srv.Close()
	old := tarballURL
	tarballURL = func(repo, ref string) string { return srv.URL + "/" + repo + "/" + ref }
	defer func() { tarballURL = old }()

	ok(t)(InstallSkills("owner/repo", []string{"skills/pdf", "skills/docx"}, []string{"claude"}))
	ok(t)(InstallSkills("owner/other", []string{"x"}, []string{"claude"}))
	version, gone = "two", true
	clear(asked)
	res, err := UpdateSkills()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Updated, []string{"docx", "pdf"}) {
		t.Errorf("updated %v", res.Updated)
	}
	if len(res.Unupdated) != 1 || res.Unupdated[0].What != "skill:x" || !strings.Contains(res.Unupdated[0].Error, "no repository") {
		t.Errorf("unupdated %+v", res.Unupdated)
	}
	if asked["/owner/repo/"] != 1 {
		t.Errorf("owner/repo fetched %d times, not once", asked["/owner/repo/"])
	}
	v, _ := Read(nil)
	for _, s := range v.Skills {
		want := map[string]string{"pdf": "PDFs two", "docx": "Word two", "x": "X one"}[s.Name]
		if s.Description != want {
			t.Errorf("%s: %q, want %q", s.Name, s.Description, want)
		}
	}
	if !ours(filepath.Join(h, ".claude/skills/docx"), "docx") {
		t.Error("claude's link went in the update")
	}
}

func TestGitHubSource(t *testing.T) {
	for in, want := range map[string]Source{
		"owner/repo":                                           {Kind: "github", Repo: "owner/repo"},
		"https://github.com/owner/repo":                        {Kind: "github", Repo: "owner/repo"},
		"github.com/owner/repo.git":                            {Kind: "github", Repo: "owner/repo"},
		"https://github.com/o/r/tree/v1/skills/pdf":            {Kind: "github", Repo: "o/r", Ref: "v1", Path: "skills/pdf"},
		"https://github.com/o/r/blob/main/skills/pdf/SKILL.md": {Kind: "github", Repo: "o/r", Ref: "main", Path: "skills/pdf"},
	} {
		got, ok := githubSource(in)
		if !ok || got != want {
			t.Errorf("%s: %+v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "not a repo", "https://gitlab.com/o/r", "/abs/path"} {
		if _, ok := githubSource(in); ok {
			t.Errorf("%q taken for GitHub", in)
		}
	}
}

// A skills CLI command pasted whole installs from its source
// (RockyShowlle on X: the npx line a skill's page gives), whatever runs
// it and wherever its flags are; anything else is left as it is.
func TestSkillsCommand(t *testing.T) {
	for in, want := range map[string]string{
		"npx skills add vercel-labs/agent-skills":                     "vercel-labs/agent-skills",
		"  npx -y skills@latest add owner/repo --skill pdf ":          "owner/repo",
		"npx skills add --skill pdf -a claude-code owner/repo":        "owner/repo",
		"bunx skills add https://github.com/o/r/tree/main/skills/pdf": "https://github.com/o/r/tree/main/skills/pdf",
		"pnpm dlx skills add o/r":                                     "o/r",
		"bun x skills add o/r -y":                                     "o/r",
		"owner/repo":                                                  "owner/repo",
		"npx skills find pdf":                                         "npx skills find pdf",
		"npx other add o/r":                                           "npx other add o/r",
		"npx skills add --skill pdf":                                  "npx skills add --skill pdf",
		"~/skills/pdf":                                                "~/skills/pdf",
	} {
		if got := skillsCommand(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	sandbox(t)
	newFakeGitHub(t)
	p, err := ProbeSkills("npx skills add someone/cli --skill pdf")
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != "github" || p.Source != "someone/cli" || len(p.Candidates) != 1 || p.Candidates[0].Name != "pdf" {
		t.Fatalf("probe: %+v", p)
	}
	ok(t)(InstallSkills("npx skills add someone/cli --skill pdf", []string{p.Candidates[0].Path}, nil))
	if l := mustLoad(t); l.skill("pdf") == nil || l.skill("pdf").Source.Repo != "someone/cli" {
		t.Fatalf("installed: %+v", l.skill("pdf"))
	}
}

// A server or skill on no agent is listed with none, not null: the page
// looks in the list, and a null blanked the whole Library.
func TestReadNoAgents(t *testing.T) {
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "lone", Transport: "stdio", Command: "lone-mcp"}))
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v.Servers)
	if !strings.Contains(string(b), `"agents":[]`) {
		t.Errorf("servers: %s", b)
	}
}

// Pi's mcp.json is written so both its MCP extensions read the transport,
// and a server written there as the extensions' READMEs have it is read.
func TestPiMCP(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, ".pi/agent/mcp.json")
	write(t, filepath.Join(h, ".pi/agent/settings.json"), `{"packages": ["npm:pi-mcp-adapter@2.9.1"]}`)
	write(t, p, `{"mcpServers": {"supabase": {"transport": "streamable-http", "url": "https://mcp.supabase.com/mcp", "lifecycle": "eager"}}}`)
	tg := targetByID("pi")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != p {
		t.Fatalf("pi target: %+v", tg)
	}
	got, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	if s := got["supabase"]; s == nil || s.Transport != "http" || s.URL != "https://mcp.supabase.com/mcp" {
		t.Fatalf("supabase read as %+v", s)
	}
	ok(t)(SaveServer("", Server{Name: "ev", Transport: "sse", URL: "https://example.com/sse", Agents: []string{"pi"}}))
	ok(t)(SaveServer("", Server{Name: "supabase", Transport: "http", URL: "https://mcp.supabase.com/mcp", Agents: []string{"pi"}}))
	var doc struct{ MCPServers map[string]map[string]any }
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	ev := doc.MCPServers["ev"]
	if ev["transport"] != "sse" || ev["httpTransport"] != "sse" || ev["url"] != "https://example.com/sse" {
		t.Errorf("ev written as %v", ev)
	}
	if sb := doc.MCPServers["supabase"]; sb["lifecycle"] != "eager" || sb["transport"] != "streamable-http" {
		t.Errorf("supabase written as %v", sb)
	}
}

// pi-mcp-adapter 3 reads mcp-adapter.json: with it installed, mcp.json is
// moved there and the servers are written there; before it, mcp.json.
func TestPiMCPAdapter3(t *testing.T) {
	h := sandbox(t)
	d := filepath.Join(h, ".pi/agent")
	old, adapter := filepath.Join(d, "mcp.json"), filepath.Join(d, "mcp-adapter.json")
	pkg := filepath.Join(d, "npm/node_modules/pi-mcp-adapter/package.json")
	write(t, filepath.Join(d, "settings.json"), `{"packages": ["npm:pi-mcp-adapter"]}`)
	write(t, old, `{"mcpServers": {"mine": {"command": "npx", "args": ["x"]}}}`)
	write(t, pkg, `{"name": "pi-mcp-adapter", "version": "2.9.1"}`)
	if tg := targetByID("pi"); tg.MCP.Path != old {
		t.Fatalf("with 2.9.1: %s", tg.MCP.Path)
	}
	write(t, pkg, `{"name": "pi-mcp-adapter", "version": "3.0.0"}`)
	ok(t)(SaveServer("", Server{Name: "ev", Transport: "sse", URL: "https://example.com/sse", Agents: []string{"pi"}}))
	if exists(old) {
		t.Error("mcp.json left beside mcp-adapter.json")
	}
	var doc struct{ MCPServers map[string]map[string]any }
	if err := json.Unmarshal([]byte(read(t, adapter)), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.MCPServers["mine"] == nil || doc.MCPServers["ev"]["url"] != "https://example.com/sse" {
		t.Errorf("mcp-adapter.json: %v", doc.MCPServers)
	}
	// once there, it is the file whatever is installed
	write(t, pkg, `{"name": "pi-mcp-adapter", "version": "2.0.0"}`)
	if tg := targetByID("pi"); tg.MCP.Path != adapter {
		t.Errorf("after the move: %s", tg.MCP.Path)
	}
}

// Claude Desktop is given only the servers it runs itself: a remote one is
// its Connectors', and the page says so.
func TestClaudeDesktopMCP(t *testing.T) {
	h := sandbox(t)
	if targetByID("claude-desktop") != nil {
		t.Fatal("Claude Desktop found without its folder")
	}
	d, _ := os.UserConfigDir()
	p := filepath.Join(d, "Claude", "claude_desktop_config.json")
	if !strings.HasPrefix(p, h) {
		t.Skip("config dir outside the sandbox: " + p)
	}
	write(t, p, `{"globalShortcut": "Alt+Space", "mcpServers": {"mine": {"command": "x"}}}`)
	if runtime.GOOS == "darwin" {
		// on a Mac the folder is what an uninstall leaves; Desktop is here
		// once Claude.app is
		if targetByID("claude-desktop") != nil {
			t.Fatal("Claude Desktop found by its folder alone")
		}
		holdApp(t, h, "Claude.app", "com.anthropic.claudefordesktop")
	}
	tg := targetByID("claude-desktop")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != p || tg.Instructions != "" || tg.Skills != "" {
		t.Fatalf("claude-desktop target: %+v", tg)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude-desktop"}}))
	if r, err := SaveServer("", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{"claude-desktop"}}); err != nil || len(r.Problems) != 1 || r.Problems[0].Error != "no-remote" {
		t.Fatalf("remote server on Claude Desktop: %+v %v", r, err)
	}
	var doc struct {
		GlobalShortcut string
		MCPServers     map[string]map[string]any
	}
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	if fs := doc.MCPServers["fs"]; fs["command"] != "npx" || fs["type"] != nil {
		t.Errorf("fs written as %v", fs)
	}
	if doc.MCPServers["web"] != nil || doc.MCPServers["mine"] == nil || doc.GlobalShortcut != "Alt+Space" {
		t.Errorf("file: %s", read(t, p))
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.ID == "claude-desktop" && !a.NoRemote {
			t.Error("claude-desktop not said to take no remote server")
		}
	}
	for _, s := range v.Servers {
		if s.Name == "web" && s.Problems["claude-desktop"] != "no-remote" {
			t.Errorf("web problems: %v", s.Problems)
		}
	}
}

// The servers Codex's app writes into its config itself are told apart:
// its own, not ones to bring in.
func TestFoundServersAppOwned(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".codex/config.toml"), `[mcp_servers.node_repl]
command = 'C:\Users\u\AppData\Local\OpenAI\Codex\runtimes\cua_node\1.0\node_repl.exe'

[mcp_servers.cua_repl]
command = 'C:\Program Files\WindowsApps\OpenAI.Codex_1.0_x64\ChatGPT.exe'
enabled = false

[mcp_servers.computer-use]
command = "./Codex Computer Use.app/Contents/SharedSupport/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient"

[mcp_servers.gh]
command = "gh-mcp"
`)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]bool{}
	for _, f := range v.FoundServers {
		own[f.Server.Name] = f.Own
	}
	want := map[string]bool{"node_repl": true, "cua_repl": true, "computer-use": true, "gh": false}
	if !maps.Equal(own, want) {
		t.Errorf("own: %v, want %v", own, want)
	}
}

// Another app's server in Codex's config, run from inside that app's
// bundle, is one to bring in, its empty args and inline env table read as
// they are (iomect's #2635, the TOML as the report gave it). Only the
// agent's own app's servers are its own.
func TestFoundServerFromAnotherApp(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".codex/config.toml"), `[mcp_servers.netcatty-external]
command = "/Applications/Netcatty.app/Contents/Resources/app.asar.unpacked/electron/cli/netcatty-external-mcp"
args = []
env = { NETCATTY_EXTERNAL_MCP_DISCOVERY_FILE = "/Users/****/Library/Application Support/netcatty/external-mcp/discovery.json" }

[mcp_servers.computer-use]
command = "/Applications/Codex.app/Contents/Resources/SkyComputerUseClient"
`)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var got *Found
	own := map[string]bool{}
	for i, f := range v.FoundServers {
		own[f.Server.Name] = f.Own
		if f.Server.Name == "netcatty-external" {
			got = &v.FoundServers[i]
		}
	}
	if got == nil || got.Own {
		t.Fatalf("netcatty-external found as %+v; own %v", got, own)
	}
	s := got.Server
	if s.Command != "/Applications/Netcatty.app/Contents/Resources/app.asar.unpacked/electron/cli/netcatty-external-mcp" || len(s.Args) != 0 ||
		s.Env["NETCATTY_EXTERNAL_MCP_DISCOVERY_FILE"] != "/Users/****/Library/Application Support/netcatty/external-mcp/discovery.json" || !slices.Contains(s.Agents, "codex") {
		t.Errorf("netcatty-external read as %+v", s)
	}
	if !own["computer-use"] {
		t.Errorf("the Codex app's own server isn't its own: %v", own)
	}
}

// TestInstructionSets: several sets are kept, Activate switches one on
// alone, and the agents read that one; switching rewrites their files
// (#106).
func TestInstructionSets(t *testing.T) {
	h := sandbox(t)
	cx := filepath.Join(h, ".codex/AGENTS.md")
	first := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &first, Agents: []string{"codex"}}))
	work := "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work}}))
	if s := read(t, cx); !strings.Contains(s, "Use tabs.") || strings.Contains(s, "Company") {
		t.Errorf("a new set was written before it was switched to:\n%s", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{Activate: "work"}))
	if s := read(t, cx); !strings.Contains(s, "Company rules.") || strings.Contains(s, "tabs") {
		t.Errorf("after switching:\n%s", s)
	}
	iv, _ := ReadInstructions()
	if iv.Shared != work || len(iv.Sets) != 2 || iv.Sets[0].Text != first || !iv.Sets[1].On || iv.Sets[1].Name != "Work" {
		t.Errorf("view: %+v", iv)
	}
	// the page's text is the set on's; a profile taken now switches back to it
	snap, _ := Snapshot()
	ok(t)(SaveInstructions(InstructionsChange{Activate: "default", Rename: &InstrSet{ID: "default", Name: "Home"}}))
	if s := read(t, cx); !strings.Contains(s, "Use tabs.") {
		t.Errorf("back to the first:\n%s", s)
	}
	ok(t)(Restore(snap))
	if s := read(t, cx); !strings.Contains(s, "Company rules.") {
		t.Errorf("a profile's set wasn't put back:\n%s", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{Activate: "default"}))
	ok(t)(SaveInstructions(InstructionsChange{Remove: "work"}))
	iv, _ = ReadInstructions()
	if len(iv.Sets) != 1 || iv.Sets[0].Name != "Home" || !iv.Sets[0].On {
		t.Errorf("after removing: %+v", iv.Sets)
	}
	if _, err := os.Stat(setPath("work")); !os.IsNotExist(err) {
		t.Error("a removed set's file stayed")
	}
	if _, err := SaveInstructions(InstructionsChange{Remove: "default"}); err == nil {
		t.Error("the first set was removed")
	}
}

// DeepSeek Harness takes instructions in $DSH_HOME/AGENTS.md, skills in
// $DSH_HOME/skills, and a server as a dsh-mcp-client row an insert of
// magpie's adds to every profile's patch list; the user's own entries,
// rows and !!js values stay as they are.
func TestDsh(t *testing.T) {
	h := sandbox(t)
	d := filepath.Join(h, "dsh-home")
	t.Setenv("DSH_HOME", d)
	web, desk := filepath.Join(d, "profiles/web/cordis.patch.yml"), filepath.Join(d, "profiles/desktop/cordis.patch.yml")
	head := "# Your patch layer for this dsh profile\n"
	user := head + "- id: llm-deepseek\n  config:\n    thinking: enabled\n" +
		"- insert:\n    - id: mcp-engram\n      name: '@deepseek-ai/dsh-mcp-client'\n      config:\n        serverName: engram\n        transport: stdio\n        command: engram\n        args: [mcp]\n        cwd: !!js process.cwd()\n" +
		"    - id: mcp-web\n      name: '@deepseek-ai/dsh-mcp-client'\n      config:\n        serverName: web\n        transport: streamable-http\n        url: http://localhost:3000/mcp\n        toolCallTimeoutMs: 5000\n"
	write(t, web, user)
	write(t, desk, head+"[]\n")
	write(t, filepath.Join(d, "AGENTS.md"), "# Mine\n")

	tg := targetByID("dsh")
	if tg == nil || tg.Instructions != filepath.Join(d, "AGENTS.md") || tg.Skills != filepath.Join(d, "skills") ||
		tg.MCP == nil || tg.MCP.Path != web || !slices.Equal(tg.MCP.Also, []string{desk}) {
		t.Fatalf("dsh target: %+v %+v", tg, tg.MCP)
	}
	got, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	if s := got["engram"]; s == nil || s.Command != "engram" || !slices.Equal(s.Args, []string{"mcp"}) {
		t.Errorf("engram read as %+v", s)
	}
	if s := got["web"]; s == nil || s.Transport != "http" || s.URL != "http://localhost:3000/mcp" {
		t.Errorf("web read as %+v", s)
	}

	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"dsh"}}))
	if s := read(t, filepath.Join(d, "AGENTS.md")); !strings.HasPrefix(s, "# Mine\n\n"+blockBegin+"\nUse tabs.\n"+blockEnd) {
		t.Errorf("AGENTS.md:\n%s", s)
	}

	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"dsh"}))
	if _, err := os.Stat(filepath.Join(d, "skills/pdf/SKILL.md")); err != nil {
		t.Error(err)
	}

	fs := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"TOKEN": "t\"q"}, Agents: []string{"dsh"}}
	ok(t)(SaveServer("", fs))
	// the user's web, now magpie's: out of the user's insert, its timeout kept
	ok(t)(SaveServer("", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer x"}, Agents: []string{"dsh"}}))
	// dsh-mcp-client has no SSE
	if r, err := SaveServer("", Server{Name: "ev", Transport: "sse", URL: "https://example.com/sse", Agents: []string{"dsh"}}); err != nil ||
		len(r.Problems) != 1 || r.Problems[0].Error != errNoSSE.Error() {
		t.Errorf("ev: %+v %v", r, err)
	}
	ok(t)(RemoveServer("ev"))
	for _, p := range []string{web, desk} {
		f := &mcpFile{Path: p, Format: fmtDsh}
		got, err := f.read()
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if s := got["fs"]; s == nil || !s.same(&fs) {
			t.Errorf("%s: fs read back as %+v\n%s", p, s, read(t, p))
		}
		if s := got["web"]; s == nil || s.URL != "https://example.com/mcp" || s.Headers["Authorization"] != "Bearer x" {
			t.Errorf("%s: web read back as %+v\n%s", p, s, read(t, p))
		}
		if got["ev"] != nil {
			t.Errorf("%s has ev over SSE", p)
		}
		if s := read(t, p); !strings.HasPrefix(s, head) {
			t.Errorf("%s lost its head:\n%s", p, s)
		}
	}
	s := read(t, web)
	for _, want := range []string{"- id: llm-deepseek\n  config:\n    thinking: enabled\n", "serverName: engram", "cwd: !!js process.cwd()",
		"toolCallTimeoutMs: 5000", "- insert: # magpie\n    - id: magpie-mcp-fs\n      name: \"@deepseek-ai/dsh-mcp-client\""} {
		if !strings.Contains(s, want) {
			t.Errorf("web profile lacks %q:\n%s", want, s)
		}
	}
	if strings.Count(s, "serverName") != 3 {
		t.Errorf("web profile:\n%s", s)
	}
	if es, _ := os.ReadDir(BackupDir()); len(es) == 0 {
		t.Error("nothing was backed up")
	}

	// off again: magpie's inserts go, the user's stay
	ok(t)(RemoveServer("fs"))
	ok(t)(RemoveServer("web"))
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
	ok(t)(RemoveSkill("pdf"))
	if s := read(t, desk); s != head+"[]\n" {
		t.Errorf("desktop:\n%q", s)
	}
	s = read(t, web)
	if strings.Contains(s, "# magpie") || !strings.Contains(s, "serverName: engram") || !strings.Contains(s, "cwd: !!js process.cwd()") {
		t.Errorf("web:\n%s", s)
	}
	if s := read(t, filepath.Join(d, "AGENTS.md")); s != "# Mine\n" {
		t.Errorf("AGENTS.md after: %q", s)
	}
	if _, err := os.Lstat(filepath.Join(d, "skills/pdf")); !os.IsNotExist(err) {
		t.Error("dsh still has the skill")
	}
}

// A server by a name dsh-mcp-client can't take isn't written.
func TestDshServerName(t *testing.T) {
	sandbox(t)
	r, err := SaveServer("", Server{Name: "a-name-that-is-longer-than-32-characters", Transport: "stdio", Command: "x", Agents: []string{"dsh"}})
	if err != nil || len(r.Problems) != 1 || r.Problems[0].Agent != "dsh" {
		t.Fatalf("%+v %v", r, err)
	}
}

// A server of the user's the library takes in keeps what dsh works out
// itself (!!js) when magpie writes it again.
func TestDshImportKeepsJS(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	write(t, p, "- insert:\n    - id: mcp-engram\n      name: '@deepseek-ai/dsh-mcp-client'\n      config:\n        serverName: engram\n        transport: stdio\n        command: engram\n        cwd: !!js process.cwd()\n        env:\n          HOME: !!js require('os').homedir()\n")
	v, _ := Read(nil)
	if len(v.FoundServers) != 0 {
		t.Errorf("an env dsh works out read as a server: %+v", v.FoundServers)
	}
	// a variable read whole is the library's reference (#1435)
	write(t, p, "- insert:\n    - id: mcp-engram\n      name: '@deepseek-ai/dsh-mcp-client'\n      config:\n        serverName: engram\n        transport: stdio\n        command: engram\n        cwd: !!js process.cwd()\n        env:\n          HOME: !!js process.env.HOME\n")
	v, _ = Read(nil)
	if len(v.FoundServers) != 1 || v.FoundServers[0].Server.Env["HOME"] != "${HOME}" {
		t.Errorf("found: %+v", v.FoundServers)
	}
	write(t, p, "- insert:\n    - id: mcp-engram\n      name: '@deepseek-ai/dsh-mcp-client'\n      config:\n        serverName: engram\n        transport: stdio\n        command: engram\n        cwd: !!js process.cwd()\n")
	ok(t)(ImportServer("engram"))
	ok(t)(SaveServer("engram", Server{Name: "engram", Transport: "stdio", Command: "engram", Args: []string{"mcp"}, Agents: []string{"dsh"}}))
	s := read(t, p)
	if !strings.Contains(s, "- insert: # magpie") || !strings.Contains(s, `cwd: !!js "process.cwd()"`) || strings.Count(s, "serverName") != 1 {
		t.Errorf("patch list:\n%s", s)
	}
}

// Every skill on for the agents named at once, and off again; an agent not
// named keeps what it has (#443).
func TestEverySkillAgents(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "xlsx"), "xlsx", "Sheets")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"gemini"}))
	ok(t)(InstallSkills(src, []string{"xlsx"}, nil))
	has := func(d string) bool { _, err := os.Stat(filepath.Join(h, d, "SKILL.md")); return err == nil }
	ok(t)(EverySkillAgents([]string{"claude", "codex"}, true))
	for _, d := range []string{".claude/skills/pdf", ".codex/skills/pdf", ".gemini/skills/pdf", ".claude/skills/xlsx", ".codex/skills/xlsx"} {
		if !has(d) {
			t.Errorf("%s isn't there", d)
		}
	}
	ok(t)(EverySkillAgents([]string{"claude", "codex"}, false))
	for _, d := range []string{".claude/skills/pdf", ".codex/skills/pdf", ".claude/skills/xlsx", ".codex/skills/xlsx"} {
		if has(d) {
			t.Errorf("%s is still there", d)
		}
	}
	if !has(".gemini/skills/pdf") {
		t.Error("gemini, not named, lost pdf")
	}
	v, _ := Read(nil)
	for _, s := range v.Skills {
		if want := map[string][]string{"pdf": {"gemini"}, "xlsx": {}}[s.Name]; !slices.Equal(s.Agents, want) {
			t.Errorf("%s: %v, want %v", s.Name, s.Agents, want)
		}
	}
	if _, err := EverySkillAgents(nil, true); err == nil {
		t.Error("no agents named was taken")
	}
}

// A repository's skills on for an agent at once, and off again, from its
// group's chips; a skill not named, and an agent not named, keep theirs (#787).
func TestSomeSkillsAgents(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src/skills")
	for _, n := range []string{"pdf", "xlsx", "docx"} {
		skill(t, filepath.Join(src, n), n, n)
	}
	ok(t)(InstallSkills(src, []string{"pdf", "xlsx"}, []string{"gemini"}))
	ok(t)(InstallSkills(src, []string{"docx"}, []string{"claude"}))
	has := func(d string) bool { _, err := os.Stat(filepath.Join(h, d, "SKILL.md")); return err == nil }
	agents := func() map[string][]string {
		v, _ := Read(nil)
		m := map[string][]string{}
		for _, s := range v.Skills {
			m[s.Name] = s.Agents
		}
		return m
	}
	ok(t)(SomeSkillsAgents([]string{"pdf", "xlsx"}, []string{"claude"}, true))
	if m := agents(); !slices.Equal(m["pdf"], []string{"claude", "gemini"}) || !slices.Equal(m["xlsx"], []string{"claude", "gemini"}) || !slices.Equal(m["docx"], []string{"claude"}) {
		t.Errorf("on for claude: %v", m)
	}
	if !has(".claude/skills/pdf") || !has(".claude/skills/xlsx") {
		t.Error("claude wasn't given pdf and xlsx")
	}
	ok(t)(SomeSkillsAgents([]string{"pdf", "xlsx"}, []string{"claude", "gemini"}, false))
	if m := agents(); len(m["pdf"]) != 0 || len(m["xlsx"]) != 0 || !slices.Equal(m["docx"], []string{"claude"}) {
		t.Errorf("off: %v", m)
	}
	if has(".claude/skills/pdf") || has(".gemini/skills/xlsx") || !has(".claude/skills/docx") {
		t.Error("the agents' folders don't match")
	}
	if _, err := SomeSkillsAgents([]string{"nope"}, []string{"claude"}, true); err == nil {
		t.Error("a skill not in the library was taken")
	}
	if _, err := SomeSkillsAgents(nil, []string{"claude"}, true); err == nil {
		t.Error("no skills named was taken as every skill")
	}
}

// Every server on for one agent at once, and off again; the others keep
// theirs, and an agent isn't given a server it can't reach (#475).
func TestEveryServerAgents(t *testing.T) {
	h := sandbox(t)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "fs", Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "web", Transport: "sse", URL: "http://localhost:9/sse", Agents: []string{"claude"}}))
	ok(t)(EveryServerAgents([]string{"codex"}, true))
	agents := func() map[string][]string {
		v, _ := Read(nil)
		m := map[string][]string{}
		for _, s := range v.Servers {
			m[s.Name] = s.Agents
		}
		return m
	}
	if m := agents(); !slices.Equal(m["fs"], []string{"claude", "codex"}) || !slices.Equal(m["web"], []string{"claude"}) {
		t.Errorf("on for codex: %v", m)
	}
	if c := read(t, filepath.Join(h, ".codex/config.toml")); !strings.Contains(c, "[mcp_servers.fs]") || strings.Contains(c, "web") {
		t.Errorf("codex's config:\n%s", c)
	}
	ok(t)(EveryServerAgents([]string{"claude"}, false))
	if m := agents(); !slices.Equal(m["fs"], []string{"codex"}) || len(m["web"]) != 0 {
		t.Errorf("off for claude: %v", m)
	}
	if c := read(t, filepath.Join(h, ".claude.json")); strings.Contains(c, `"fs"`) || strings.Contains(c, `"web"`) {
		t.Errorf("claude still has them:\n%s", c)
	}
	if !strings.Contains(read(t, filepath.Join(h, ".codex/config.toml")), "[mcp_servers.fs]") {
		t.Error("codex, not named, lost fs")
	}
	if _, err := EveryServerAgents(nil, false); err == nil {
		t.Error("no agents named was taken")
	}
}

// Fate on Discord: with the Default set empty, a set made and written and
// Claude Code switched on left CLAUDE.md as it was, since the agents read
// the empty Default. A set added, or one given text, while the set in use
// is empty is the one the agents read; one in use with text stays so.
func TestInstructionSetTakesAnEmptyOnesPlace(t *testing.T) {
	h := sandbox(t)
	md := filepath.Join(h, ".claude/CLAUDE.md")
	write(t, md, "# Mine\n")
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}}))
	work := "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"work": &work}}))
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude"}}))
	if s := read(t, md); !strings.HasPrefix(s, "# Mine\n\n"+blockBegin+"\nCompany rules.\n"+blockEnd) {
		t.Errorf("CLAUDE.md:\n%s", s)
	}
	// off: magpie's part out, the user's own as it was
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
	if s := read(t, md); s != "# Mine\n" {
		t.Errorf("switched off:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude"}}))

	// a set in use with text isn't left for a new one
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "home", Name: "Home"}}))
	home := "Home rules."
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"home": &home}}))
	if s := read(t, md); !strings.Contains(s, "Company rules.") || strings.Contains(s, "Home") {
		t.Errorf("a set with text was left for another:\n%s", s)
	}

	// an existing set given text while the set in use is emptied
	empty := ""
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"work": &empty}}))
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"home": &home}}))
	if s := read(t, md); !strings.Contains(s, "Home rules.") {
		t.Errorf("the set given text wasn't read:\n%s", s)
	}
}
