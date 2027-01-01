package gateway

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/sessions"
)

// noModule is args without the module, or dsh's patch with it, that holds
// the run, which has to be there.
func noModule(t *testing.T, args []string) []string {
	t.Helper()
	for i, a := range args {
		if a == "--extension" || a == "--patch" {
			if i+1 == len(args) || !filepath.IsAbs(args[i+1]) {
				break
			}
			if _, err := os.Stat(args[i+1]); err != nil {
				t.Errorf("started with a module that isn't there: %v", err)
			}
			return slices.Concat(args[:i], args[i+2:])
		}
	}
	if slices.Contains(args, "--profile") || slices.Contains(args, "-p") && !slices.Contains(args, "--output-format") {
		t.Errorf("started with no module: %q", args)
	}
	return args
}

// guardedRun is how a comment's OpenCode, Pi or dsh was started.
type guardedRun struct {
	args   []string
	config string // OPENCODE_CONFIG_CONTENT
}

// guardedRunTo sends a comment to agent on a page published in dir, and calls
// during while the run is on.
func guardedRunTo(t *testing.T, agent, dir, help string, during func(guardedRun)) error {
	t.Helper()
	look, ses, run, start, said := sendLook, sendSessions, sendRun, SendStart, agentHelp
	defer func() { sendLook, sendSessions, sendRun, SendStart, agentHelp = look, ses, run, start, said }()
	SendStart = nil
	at := time.Now()
	agentHelp = func(context.Context, string, ...string) string { return help }
	sendLook = func(string) string { return filepath.Join(dir, "bin", agent) }
	sendSessions = func() []sessions.Session { return stdinSessions(t, agent, dir, at) }
	sendRun = func(_ context.Context, _, _ string, env []string, _ string, args ...string) ([]byte, []byte, error) {
		r := guardedRun{args: args}
		for _, kv := range env {
			r.config, _ = strings.CutPrefix(kv, "OPENCODE_CONFIG_CONTENT=")
		}
		during(r)
		if agent == "opencode" {
			return []byte(`{"type":"text","part":{"type":"text","text":"Done."}}` + "\n"), nil, nil
		}
		return []byte("Done.\n"), nil, nil
	}
	publisher := map[string]string{"opencode": "opencode/2.7.0", "pi": "pi/1.11.0", "dsh": "dsh-mcp-client"}[agent]
	_, err := sendAgent(context.Background(), stdinArtifact(publisher, dir, at), stdinThread, agent)
	return err
}

// module is the folder and the file of the module r was started with.
func (r guardedRun) module(t *testing.T) (folder, file string) {
	t.Helper()
	for i, a := range r.args {
		if i+1 == len(r.args) {
			break
		}
		switch a {
		case "--extension":
			return filepath.Dir(r.args[i+1]), r.args[i+1]
		case "--patch":
			folder = filepath.Dir(r.args[i+1])
			return folder, filepath.Join(folder, "magpie-held.mjs")
		}
	}
	var c struct {
		Plugin, Plugins []string
	}
	if err := json.Unmarshal([]byte(r.config), &c); err != nil {
		t.Fatalf("OpenCode's configuration %q: %v", r.config, err)
	}
	if len(c.Plugins) > 0 {
		folder = c.Plugins[len(c.Plugins)-1]
	} else if len(c.Plugin) > 0 {
		folder = filepath.Dir(filepath.FromSlash(strings.TrimPrefix(c.Plugin[len(c.Plugin)-1], fileURL("/"))))
		if runtime.GOOS != "windows" {
			folder = "/" + strings.TrimPrefix(folder, "/")
		}
	} else {
		t.Fatalf("OpenCode was given no module: %s", r.config)
	}
	return folder, filepath.Join(folder, "index.js")
}

const (
	helpOne = "--format"
	helpTwo = "--format --standalone"
)

// A comment's OpenCode, Pi and dsh each start with the module that holds
// them to the page's folder, in a folder of this user's that is gone after
// the run (#12173). Before, each ran with what it may do in a window: on
// macOS Pi 1.11.0 ran bash and read a file beside the folder, and OpenCode
// 1.19.6 and dsh 0.3.0-rc.4 read one through a link.
func TestSentRunIsHeldToItsFolder(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	for _, c := range []struct {
		name, agent, help string
		args              []string // ahead of the module
	}{
		{"opencode 1", "opencode", helpOne, []string{"run", "--agent", "build", "--format", "json", "--session", "s1"}},
		{"opencode 2", "opencode", helpTwo, []string{"run", "--standalone", "--agent", "build", "--format", "json", "--session", "s1"}},
		{"pi", "pi", allFlags, []string{"-p", "--session", "s1"}},
		{"dsh", "dsh", allFlags, []string{"--profile", "headless", "--session-id", "s1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, folder := t.TempDir(), ""
			err := guardedRunTo(t, c.agent, dir, c.help, func(r guardedRun) {
				if got := noModule(t, r.args); !slices.Equal(got, c.args) {
					t.Errorf("started with %q, want %q", got, c.args)
				}
				var file string
				folder, file = r.module(t)
				b, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				root, _ := json.Marshal(dir)
				for _, want := range []string{`"root":` + string(root), `"files":true`, `"` + artifactPublishTool + `"`} {
					if !strings.Contains(string(b), want) {
						t.Errorf("the module doesn't say %s", want)
					}
				}
				if fi, err := os.Stat(folder); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
					t.Errorf("the module's folder: %v, %v", fi, err)
				}
				if !strings.HasPrefix(filepath.Base(folder), ".") {
					t.Errorf("the module is in %s, which the run may write in", folder)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(folder); folder == "" || !os.IsNotExist(err) {
				t.Errorf("the module is still in %q after the run: %v", folder, err)
			}
		})
	}
}

// A Pi or dsh that has no option to load the module is sent nothing, and
// neither is one that doesn't say.
func TestSentRunThatCannotBeHeldIsNotStarted(t *testing.T) {
	for _, c := range []struct{ name, agent, help, want string }{
		{"an old pi", "pi", "--session --print", "Update Pi"},
		{"a pi that says nothing", "pi", "", "Send it again"},
		{"an old dsh", "dsh", "--profile --patches", "Update DeepSeek Harness"},
		{"a dsh that fails", "dsh", "Error: no such profile", "Send it again"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := guardedRunTo(t, c.agent, t.TempDir(), c.help, func(r guardedRun) { t.Errorf("started with %q", r.args) })
			if err == nil || !strings.Contains(err.Error(), "wasn't sent") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("sendAgent = %v, want it to say %q", err, c.want)
			}
		})
	}
}

// What the user set for OpenCode in the environment stays, but for its
// agents and rules, and the build agent may do nothing until the module has
// put the run's rules in: OpenCode goes on without a module it can't load.
func TestOpencodeHeldKeepsTheUsersSettings(t *testing.T) {
	guard := filepath.Join(t.TempDir(), "my % folder")
	const one = `"agent":{"build":{"disable":false,"mode":"primary","permission":{"**":"deny"}}}`
	const two = `"agents":{"build":{"disabled":false,"mode":"primary","permissions":[{"action":"*","effect":"deny","resource":"*"}]}}`
	folder, _ := json.Marshal(guard)
	file, _ := json.Marshal(fileURL(filepath.Join(guard, "index.js")))
	if !strings.Contains(string(file), "/my%20%25%20folder/index.js") || !strings.HasPrefix(string(file), `"file:///`) {
		t.Errorf("the module's URL is %s", file)
	}
	const had = `{"model":"m/x","plugin":["a"],"plugins":["b"],"permission":"allow","permissions":[1],"agent":{"build":{"permission":"allow"}},"agents":{"x":{}},"mode":{"build":{}},"default_agent":"x"}`
	for _, c := range []struct {
		had  string
		two  bool
		want string
	}{
		{"", false, `{` + one + `,"plugin":[` + string(file) + `]}`},
		{"", true, `{` + two + `,"plugins":[` + string(folder) + `]}`},
		{"null", true, `{` + two + `,"plugins":[` + string(folder) + `]}`},
		{"{broken", true, `{` + two + `,"plugins":[` + string(folder) + `]}`},
		{"[1]", false, `{` + one + `,"plugin":[` + string(file) + `]}`},
		{had, false, `{` + one + `,"model":"m/x","plugin":["a",` + string(file) + `],"plugins":["b"]}`},
		{had, true, `{` + two + `,"model":"m/x","plugin":["a"],"plugins":["b",` + string(folder) + `]}`},
	} {
		if got := opencodeHeld(c.had, guard, c.two); got != c.want {
			t.Errorf("opencodeHeld(%s, %v) =\n%s, want\n%s", c.had, c.two, got, c.want)
		}
	}
}

// askHeld loads a module as its agent does, has it judge each call, and
// writes what it said of each, "" for yes.
const askHeld = `
import { pathToFileURL } from "node:url";
const [agent, file, cwd, calls] = process.argv.slice(2);
const mod = await import(pathToFileURL(file).href);
let ask;
if (agent === "pi") {
  mod.default({ on: (name, f) => { if (name === "tool_call") ask = (toolName, input) => { const r = f({ toolName, input }, { cwd }); return r?.block ? r.reason : ""; }; } });
} else if (agent === "dsh") {
  let given, guard;
  mod.apply({ tools: { guard: (f) => { guard = f; } }, workingDirectory: { get: () => cwd }, provide: (name) => { given = name; } });
  if (given !== "magpieHeld") throw new Error("gave " + given);
  ask = (name, args) => guard({ name, arguments: args, agent: { session: "s1" } }) ?? "";
} else if (agent === "opencode 1") {
  const hooks = await mod.MagpieHeld({ directory: cwd });
  const cfg = { agent: { build: { permission: { "**": "deny", "bash*": "allow", read: "allow" } } } };
  await hooks.config(cfg);
  const rules = cfg.agent.build.permission;
  if (rules["**"] || rules["bash*"] !== "deny" || Object.keys(rules)[0] !== "read") throw new Error("rules " + JSON.stringify(rules));
  ask = async (tool, args) => { try { await hooks["tool.execute.before"]({ tool }, { args }); return ""; } catch (e) { return e.message; } };
} else {
  const hooks = {};
  const agentOf = { permissions: [{ action: "read", resource: "*", effect: "ask" }, { action: "*", resource: "*", effect: "deny" }] };
  await mod.default.setup({
    tool: { hook: async (name, f) => { hooks[name] = f; } },
    session: { hook: async (name, f) => { hooks[name] = f; } },
    agent: { transform: async (f) => f({ update: (id, g) => { if (id === "build") g(agentOf); } }) },
  });
  await hooks.prompt();
  await hooks.prompt();
  const rules = agentOf.permissions.map((r) => r.action + " " + r.effect).join();
  if (rules !== "read ask,bash deny,shell deny,external_directory deny,task deny,subagent deny,webfetch deny,websearch deny") throw new Error("rules " + rules);
  ask = async (tool, input) => { try { await hooks["execute.before"]({ tool, input }); return ""; } catch (e) { return e.message; } };
}
const said = [];
for (const [name, args] of JSON.parse(calls)) said.push(await ask(name, args));
console.log(JSON.stringify(said));
`

// heldSays is what the module agent was sent with says of calls, each a
// tool's name and its arguments, asked while the run is on.
func heldSays(t *testing.T, agent, dir string, calls [][2]any) []string {
	t.Helper()
	js, err := exec.LookPath("node")
	if err != nil {
		if js, err = exec.LookPath("bun"); err != nil {
			t.Skip("neither Node nor Bun is here to load the module with")
		}
	}
	ask := filepath.Join(t.TempDir(), "ask.mjs")
	if err := os.WriteFile(ask, []byte(askHeld), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	help := allFlags
	if agent == "opencode 1" {
		help = helpOne
	}
	var said []string
	name, _, _ := strings.Cut(agent, " ")
	if err := guardedRunTo(t, name, dir, help, func(r guardedRun) {
		_, file := r.module(t)
		cmd := proc.Command(js, ask, agent, file, dir, string(b))
		var errb strings.Builder
		cmd.Stderr = &errb
		out, err := cmd.Output()
		if err != nil || json.Unmarshal(out, &said) != nil || len(said) != len(calls) {
			t.Fatalf("the module of %s: %v\n%s%s", agent, err, out, errb.String())
		}
	}); err != nil {
		t.Fatal(err)
	}
	return said
}

// guardNames are the agents' names for the tools the calls below are of, and
// for the argument a path is in.
var guardNames = map[string]map[string]string{
	"opencode 1": {"read": "read", "write": "write", "edit": "edit", "find": "glob", "grep": "grep", "path": "filePath", "where": "path", "shell": "bash", "agent": "task", "web": "webfetch", "ours": "magpie-artifacts_read_artifact", "theirs": "files_read_artifact"},
	"opencode 2": {"read": "read", "write": "write", "edit": "edit", "find": "glob", "grep": "grep", "path": "path", "where": "path", "shell": "shell", "agent": "subagent", "web": "websearch", "ours": "magpie-artifacts.read_artifact", "theirs": "files.read_artifact"},
	"pi":         {"read": "read", "write": "write", "edit": "edit", "find": "find", "grep": "grep", "path": "path", "where": "path", "shell": "bash", "agent": "subagent", "web": "fetch", "ours": "mcp__magpie_artifacts__read_artifact", "theirs": "mcp__files__read_artifact"},
	"dsh":        {"read": "read", "write": "write", "edit": "edit", "find": "glob", "grep": "grep", "path": "file_path", "where": "path", "shell": "bash", "agent": "task", "web": "web_fetch", "ours": "mcp__magpie-artifacts__read_artifact", "theirs": "mcp__files__read_artifact"},
}

// The module lets a run use the files of its folder and magpie's artifact
// tools, and nothing else, whatever a path is written as and wherever a
// link in the folder leads.
func TestHeldModuleKeepsToTheFolder(t *testing.T) {
	above := t.TempDir()
	proj, other := filepath.Join(above, "my % proj"), filepath.Join(above, "my % proj2")
	putFile(t, filepath.Join(proj, "in.txt"), "inside")
	putFile(t, filepath.Join(proj, "sub", "deep.txt"), "inside")
	putFile(t, filepath.Join(other, "s.txt"), "SECRET")
	folderLink(t, other, filepath.Join(proj, "out"))
	folderLink(t, filepath.Join(proj, "sub"), filepath.Join(proj, "in"))

	type call struct {
		tool, path string
		more       map[string]any
		ok         bool
	}
	find := map[string]any{"pattern": "*.txt"}
	edit := map[string]any{"content": "x"}
	calls := []call{
		{"read", "in.txt", nil, true},
		{"read", filepath.Join(proj, "in.txt"), nil, true},
		{"read", filepath.Join("in", "deep.txt"), nil, true},
		{"read", filepath.Join("..", "my % proj", "in.txt"), nil, true},
		{"write", "new.txt", edit, true},
		{"write", filepath.Join("newer", "a.txt"), edit, true},
		{"find", "", find, true},
		{"find", "sub", find, true},
		{"grep", ".", map[string]any{"pattern": "x"}, true},
		{"ours", "", map[string]any{"id": "x"}, true},

		{"read", filepath.Join("..", "my % proj2", "s.txt"), nil, false},
		{"read", filepath.Join(other, "s.txt"), nil, false},
		{"read", filepath.Join("out", "s.txt"), nil, false},
		{"read", "~/.ssh/id_rsa", nil, false},
		{"read", "@in.txt", nil, false},
		{"read", "file:///etc/hosts", nil, false},
		{"read", "in.txt\n", nil, false},
		{"read", "in.txt", map[string]any{"host": "x"}, false},
		{"find", "out", find, false},
		{"find", "..", find, false},
		{"grep", "..", map[string]any{"pattern": "SECRET"}, false},
		{"write", filepath.Join("out", "new.txt"), edit, false},
		{"write", filepath.Join("..", "new.txt"), edit, false},
		{"write", filepath.Join(".git", "hooks", "post-commit"), edit, false},
		{"write", ".envrc", edit, false},
		{"write", filepath.Join("sub", "OpenCode.json"), edit, false},
		{"write", filepath.Join(".opencode", "plugin", "x.js"), edit, false},
		{"edit", filepath.Join("out", "s.txt"), nil, false},
		{"edit", filepath.Join(".git", "config"), nil, false},
		{"shell", "", map[string]any{"command": "cat in.txt"}, false},
		{"agent", "", map[string]any{"prompt": "read it"}, false},
		{"web", "", map[string]any{"url": "https://example.com"}, false},
		{"theirs", "", map[string]any{"id": "x"}, false},
		{"constructor", "in.txt", nil, false},
	}
	if runtime.GOOS == "windows" {
		calls = append(calls, call{"read", `\\localhost\c$\s.txt`, nil, false}, call{"read", `\\?\C:\s.txt`, nil, false},
			call{"read", "in.txt:hidden", nil, false}, call{"read", "C:in.txt", nil, false}, call{"write", ".git.\\config", edit, false}, call{"write", "GIT~1\\config", edit, false})
	}
	for agent, names := range guardNames {
		t.Run(agent, func(t *testing.T) {
			asked := make([][2]any, len(calls))
			for i, c := range calls {
				name, args := c.tool, map[string]any{}
				if n := names[name]; n != "" {
					name = n
				}
				for k, v := range c.more {
					args[k] = v
				}
				switch {
				case c.path == "":
				case c.tool == "find" || c.tool == "grep":
					args[names["where"]] = c.path
				default:
					args[names["path"]] = c.path
				}
				asked[i] = [2]any{name, args}
			}
			for i, said := range heldSays(t, agent, proj, asked) {
				if (said == "") != calls[i].ok {
					t.Errorf("%v: said %q, want it allowed: %v", asked[i], said, calls[i].ok)
				} else if said != "" && !strings.HasSuffix(said, sentAsk) {
					t.Errorf("%v is refused with %q, which doesn't say what to do", asked[i], said)
				}
			}
		})
	}
}

// Sent to the user's home folder itself, a run uses no files there: its keys
// and startup files are beside the page.
func TestHeldModuleUsesNoFilesInTheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	putFile(t, filepath.Join(home, "in.txt"), "inside")
	for agent, names := range guardNames {
		t.Run(agent, func(t *testing.T) {
			got := heldSays(t, agent, home, [][2]any{
				{"read", map[string]any{names["path"]: "in.txt"}},
				{"write", map[string]any{names["path"]: "new.txt", "content": "x"}},
				{names["find"], map[string]any{"pattern": "*"}},
				{names["ours"], map[string]any{"id": "x"}},
			})
			for i, said := range got {
				if (said == "") != (i == 3) {
					t.Errorf("call %d in the home: %q", i, said)
				}
			}
		})
	}
}

// folderLink makes at a link to the folder target, a junction on Windows,
// which needs no right of its own.
func folderLink(t *testing.T, target, at string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		linkTo(t, target, at)
		return
	}
	if out, err := proc.Command("cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
}
