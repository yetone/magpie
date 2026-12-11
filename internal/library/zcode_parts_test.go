package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/agent"
)

// zcodeHere makes ZCode an agent of this sandbox: its app, its v2 data
// and the CLI config its MCP servers and hooks are in.
func zcodeHere(t *testing.T, h, cli string) string {
	t.Helper()
	zcodeAppHere(t, h)
	write(t, filepath.Join(h, ".zcode/v2/config.json"), "{}\n")
	cfg := filepath.Join(h, ".zcode/cli/config.json")
	write(t, cfg, cli)
	return cfg
}

// ashu220817 on X: magpie's library didn't reach ZCode past its
// instructions, servers and skills. ZCode 4.1.2 reads slash commands from
// ~/.zcode/commands, with $ARGUMENTS and $1… as magpie's.
func TestZCodeCommands(t *testing.T) {
	h := sandbox(t)
	zcodeHere(t, h, "{}\n")
	ok(t)(SaveCommand("", Command{Name: "review", Description: "Review the diff.", Prompt: "Review $1 against $ARGUMENTS.\n", Agents: []string{"zcode"}}))
	f := filepath.Join(h, ".zcode/commands/review.md")
	if got, want := read(t, f), "---\ndescription: \"Review the diff.\"\n---\n\nReview $1 against $ARGUMENTS.\n"; got != want {
		t.Errorf("zcode's command:\n%s\nwant:\n%s", got, want)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.CommandAgents, func(a CommandAgentView) bool { return a.ID == "zcode" })
	if i < 0 || !v.CommandAgents[i].Args || v.CommandAgents[i].No != "" {
		t.Errorf("zcode's view: %+v", v.CommandAgents)
	}
	ok(t)(CommandAgentsSet("review", nil))
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Errorf("zcode's command after untick: %v", err)
	}
}

// ZCode reads subagents from its storage root's agents folder: ~/.zcode
// unless cli/config.json's storage.dir moves it (resolveZCodeStorageRoot).
func TestZCodeSubagents(t *testing.T) {
	h := sandbox(t)
	cfg := zcodeHere(t, h, "{}\n")
	ok(t)(SaveSubagent("", Subagent{Name: "reviewer", Description: "Reviews diffs.", Prompt: "Review the diff.\n", Agents: []string{"zcode"}}))
	f := filepath.Join(h, ".zcode/agents/reviewer.md")
	if got, want := read(t, f), "---\nname: \"reviewer\"\ndescription: \"Reviews diffs.\"\n---\n\nReview the diff.\n"; got != want {
		t.Errorf("zcode's subagent:\n%s\nwant:\n%s", got, want)
	}

	// moved: the file follows to where ZCode reads it now
	write(t, cfg, `{"storage": {"dir": "~/zc-data"}, "mcp": {"servers": {}}}`)
	ok(t)(SaveSubagent("reviewer", Subagent{Name: "reviewer", Description: "Reviews diffs.", Prompt: "Review it.\n", Agents: []string{"zcode"}}))
	if got := read(t, filepath.Join(h, "zc-data/agents/reviewer.md")); !strings.Contains(got, "Review it.") {
		t.Errorf("zcode's subagent under storage.dir:\n%s", got)
	}

	// a relative storage.dir is where ZCode was started: unknown here
	for _, c := range []string{`{"storage": {"dir": "zc"}}`, `{"storage": `} {
		write(t, cfg, c)
		sp, why := subagentSpecOf(&Target{Agent: zcodeAgent(t)})
		if sp != nil || why == "" {
			t.Errorf("%s: spec %+v, why %q", c, sp, why)
		}
	}
	// one ZCode reads as unset is ~/.zcode
	for _, c := range []string{"", `{"storage": "x"}`, `{"storage": {"dir": 3}}`} {
		write(t, cfg, c)
		sp, why := subagentSpecOf(&Target{Agent: zcodeAgent(t)})
		if sp == nil || sp.dir != filepath.Join(h, ".zcode/agents") {
			t.Errorf("%q: spec %+v, why %q", c, sp, why)
		}
	}
}

func zcodeAgent(t *testing.T) *agent.Agent {
	t.Helper()
	for _, tg := range Targets() {
		if tg.Agent.ID == "zcode" {
			return tg.Agent
		}
	}
	t.Fatal("no zcode target")
	return nil
}

// ZCode's hooks are in cli/config.json under hooks.events, Claude Code's
// groups, and run only while hooks.enabled is true (false by default).
// magpie turns it on with its first hook, never when the user turned it
// off, and leaves the user's own hooks and servers as they are.
func TestZCodeHooks(t *testing.T) {
	h := sandbox(t)
	own := `{"command": "say mine", "type": "command"}`
	cfg := zcodeHere(t, h, `{"mcp": {"servers": {"fs": {"command": "fs"}}}, "hooks": {"events": {"Stop": [{"hooks": [`+own+`]}]}}}`)
	ok(t)(SaveHook("", Hook{Name: "fmt", Event: "after-tool", Matcher: "edit", Command: "prettier --write .", Timeout: 20, Agents: []string{"zcode"}}))
	ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "bark", Agents: []string{"zcode"}}))
	ok(t)(SaveHook("", Hook{Name: "again", Event: "session-start", Matcher: "compact", Command: "cat NOTES.md", Agents: []string{"zcode"}}))
	doc := jsonc.ToJSON([]byte(read(t, cfg)))
	at := func(p string) []string {
		var out []string
		for _, e := range gjson.GetBytes(doc, p).Array() {
			out = append(out, canonical([]byte(e.Raw)))
		}
		return out
	}
	if got := at("hooks.events.PostToolUse"); len(got) != 1 || got[0] != `{"hooks":[{"command":"prettier --write .","timeout":20,"type":"command"}],"matcher":"Edit|Write"}` {
		t.Errorf("PostToolUse: %v", got)
	}
	if got := at("hooks.events.Stop"); len(got) != 2 || got[1] != `{"hooks":[{"command":"bark","type":"command"}]}` {
		t.Errorf("Stop: %v", got)
	}
	if got := at("hooks.events.SessionStart"); len(got) != 1 || !strings.Contains(got[0], `"matcher":"compact"`) {
		t.Errorf("SessionStart: %v", got)
	}
	if gjson.GetBytes(doc, "hooks.enabled").Raw != "true" || gjson.GetBytes(doc, "mcp.servers.fs.command").String() != "fs" {
		t.Errorf("config:\n%s", doc)
	}
	// nothing at the hooks' root but its switch and its events: ZCode's
	// events object is strict, and so is the root
	for k := range gjson.GetBytes(doc, "hooks").Map() {
		if k != "enabled" && k != "events" {
			t.Errorf("hooks.%s", k)
		}
	}
	for k := range gjson.GetBytes(doc, "hooks.events").Map() {
		if !slices.Contains([]string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse", "PostToolUseFailure", "Stop"}, k) {
			t.Errorf("hooks.events.%s", k)
		}
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	j := slices.IndexFunc(v.HookAgents, func(a HookAgentView) bool { return a.ID == "zcode" })
	if j < 0 || v.HookAgents[j].No != "" || v.HookAgents[j].Off || v.HookAgents[j].File != cfg || !slices.Contains(v.HookAgents[j].Starts, "compact") {
		t.Errorf("zcode's view: %+v", v.HookAgents)
	}
	// the user's own Stop hook is found as theirs, magpie's aren't
	if len(v.FoundHooks) != 1 || v.FoundHooks[0].Agent != "zcode" || v.FoundHooks[0].Event != "Stop" {
		t.Errorf("found: %+v", v.FoundHooks)
	}

	// taken out: the user's hook, servers and switch stay
	ok(t)(HookAgents("fmt", nil))
	ok(t)(HookAgents("bark", nil))
	ok(t)(HookAgents("again", nil))
	doc = jsonc.ToJSON([]byte(read(t, cfg)))
	if got := at("hooks.events.Stop"); len(got) != 1 || got[0] != canonical([]byte(`{"hooks":[`+own+`]}`)) {
		t.Errorf("Stop after: %v\n%s", got, doc)
	}
	if gjson.GetBytes(doc, "hooks.events.PostToolUse").Exists() || gjson.GetBytes(doc, "mcp.servers.fs.command").String() != "fs" {
		t.Errorf("config after:\n%s", doc)
	}

	// turned off by the user: kept off, and said
	write(t, cfg, `{"hooks": {"enabled": false}}`)
	ok(t)(HookAgents("bark", []string{"zcode"}))
	doc = jsonc.ToJSON([]byte(read(t, cfg)))
	if gjson.GetBytes(doc, "hooks.enabled").Raw != "false" || len(at("hooks.events.Stop")) != 1 {
		t.Errorf("config, off:\n%s", doc)
	}
	v, err = Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	j = slices.IndexFunc(v.HookAgents, func(a HookAgentView) bool { return a.ID == "zcode" })
	if j < 0 || !v.HookAgents[j].Off {
		t.Errorf("zcode's view, off: %+v", v.HookAgents)
	}

	// emptied: the events object goes, the user's switch stays
	ok(t)(HookAgents("bark", nil))
	if s := read(t, cfg); strings.Contains(s, "events") || !strings.Contains(s, `"enabled": false`) {
		t.Errorf("config emptied:\n%s", s)
	}
}

// ZCode has no session start called clear.
func TestZCodeHookStarts(t *testing.T) {
	if _, err := startMatcher("zcode", "clear"); err == nil {
		t.Error("zcode was given a clear start")
	}
	if m, err := startMatcher("zcode", "startup|resume|clear|compact|fork"); err != nil || m != "" {
		t.Errorf("every start: %q %v", m, err)
	}
	if m, err := startMatcher("zcode", "resume|fork"); err != nil || m != "resume|fork" {
		t.Errorf("resume|fork: %q %v", m, err)
	}
}
