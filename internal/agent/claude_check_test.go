package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// checkHome is a sandbox HOME whose Claude Code, its settings.json holding
// body, runs on v/gpt-x with v/gpt-y as its auto mode model.
func checkHome(t *testing.T, body string) (home, path string) {
	t.Helper()
	claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Hour), "2.1.357")
	home, path = localCheckHome(t, body)
	a := claude(home)
	for _, f := range [][2]string{{"model", "v/gpt-x"}, {"auto_mode", "v/gpt-y"}} {
		if err := a.Apply(f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	return home, path
}

func readAll(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func checkSettings(t *testing.T, path string) gjson.Result {
	t.Helper()
	b := jsonc.ToJSON([]byte(readAll(t, path)))
	if !gjson.ValidBytes(b) {
		t.Fatalf("%s isn't JSON any more:\n%s", path, readAll(t, path))
	}
	return gjson.ParseBytes(b)
}

func setCheck(t *testing.T, home, v string) {
	t.Helper()
	if err := claude(home).Apply("action_check", v); err != nil {
		t.Fatal(err)
	}
}

// settings.json as people keep it, for each of which the check goes in and
// comes out
var checkLayouts = map[string]string{
	"nothing": `{}`,
	"no hooks": `{
  "theme": "dark",
  "permissions": {"allow": ["Bash(ls:*)"], "defaultMode": "acceptEdits"}
}
`,
	"other events": `{
    "hooks": {
        "Stop": [ { "hooks": [ { "type": "command", "command": "say done" } ] } ]
    },
    "permissions": { "deny": ["Read(.env)"] }
}`,
	"a hook of the user's for it": `{
  // mine
  "hooks": {
    "PermissionRequest": [
      {
        "matcher": "Bash", // only shell
        "hooks": [ {"type":"command","command":"ask-me <&> \"x\""}, ],
      },
    ],
  },
  "permissions": {
    "ask": ["Bash(git push:*)"], /* always */
  },
}`,
	"empty lists":    `{"hooks":{"PermissionRequest":[]},"permissions":{},"env":{"A":"1"}}`,
	"manual already": `{"permissions":{"defaultMode":"default"}}`,
	"tabs and CRLF":  "{\r\n\t\"hooks\": {\r\n\t\t\"PermissionRequest\": [\r\n\t\t\t{\"hooks\": [{\"type\": \"http\", \"url\": \"http://127.0.0.1:9/mine\"}]}\r\n\t\t]\r\n\t}\r\n}\r\n",
}

// Turned on, the check is one more PermissionRequest hook after the user's
// own, and Claude Code starts in Manual mode; every other line is as it was.
// Turned off, settings.json is what it was byte for byte; Disconnect leaves
// what it leaves where the check was never on.
func TestClaudeCheckOnAndOff(t *testing.T) {
	for name, body := range checkLayouts {
		t.Run(name, func(t *testing.T) {
			home, path := checkHome(t, body)
			before, was := readAll(t, path), checkSettings(t, path)
			setCheck(t, home, "on")
			on := checkSettings(t, path)
			if got := claude(home).Field("action_check").Get(); got != "on" {
				t.Fatalf("turned on, it reads %q", got)
			}
			mine, now := was.Get(claudeCheckHooks).Array(), on.Get(claudeCheckHooks).Array()
			if len(now) != len(mine)+1 {
				t.Fatalf("%d groups, want the user's %d and magpie's:\n%s", len(now), len(mine), readAll(t, path))
			}
			for i, g := range mine {
				if now[i].Raw != g.Raw {
					t.Errorf("the user's hook changed: %s, was %s", now[i].Raw, g.Raw)
				}
			}
			h := now[len(mine)].Get("hooks.0")
			if !claudeCheckOurs(h) || h.Get("url").Str != gateway.URL()+gateway.ClaudeCheckPath || h.Get("timeout").Int() != gateway.ClaudeCheckTimeout || now[len(mine)].Get("matcher").Exists() {
				t.Errorf("magpie's hook is %s", now[len(mine)].Raw)
			}
			if m := on.Get(claudeModePath).Str; m != "default" {
				t.Errorf("it starts in %q, want Manual (default)", m)
			}
			for _, k := range []string{"permissions.allow", "permissions.deny", "permissions.ask", "hooks.Stop", "theme", "env", "model"} {
				if on.Get(k).Raw != was.Get(k).Raw {
					t.Errorf("%s is %s, was %s", k, on.Get(k).Raw, was.Get(k).Raw)
				}
			}
			for _, c := range []string{"// mine", "// only shell", "/* always */"} {
				if strings.Contains(before, c) && !strings.Contains(readAll(t, path), c) {
					t.Errorf("the comment %s is gone", c)
				}
			}
			// once more changes nothing, nor does a Sync
			onText := readAll(t, path)
			setCheck(t, home, "on")
			if err := claude(home).Sync(); err != nil {
				t.Fatal(err)
			}
			if got := readAll(t, path); got != onText {
				t.Errorf("on again:\n%s\nwas\n%s", got, onText)
			}
			setCheck(t, home, "")
			if got := readAll(t, path); got != before {
				t.Errorf("off again:\n%s\nwas\n%s", got, before)
			}
			for k := range stashLoad() {
				if strings.Contains(k, "check_was") {
					t.Errorf("off, the stash still keeps %s", k)
				}
			}

			// Disconnect without the check, and with it
			if err := claude(home).Disconnect(); err != nil {
				t.Fatal(err)
			}
			want := readAll(t, path)
			home, path = checkHome(t, body)
			setCheck(t, home, "on")
			if err := claude(home).Disconnect(); err != nil {
				t.Fatal(err)
			}
			if got := readAll(t, path); got != want {
				t.Errorf("Disconnect with the check on:\n%s\nwithout it:\n%s", got, want)
			}
		})
	}
}

// What the user changes while it is on stays: a mode of their own, a rule,
// a hook beside magpie's or in its group.
func TestClaudeCheckOffKeepsWhatChangedSince(t *testing.T) {
	home, path := checkHome(t, `{"permissions":{"defaultMode":"plan","allow":["Read"]}}`)
	setCheck(t, home, "on")
	if err := edit.SetJSON(path, edit.KV{Path: claudeModePath, Value: "acceptEdits"},
		edit.KV{Path: "permissions.allow", Value: []string{"Read", "Glob"}},
		edit.KV{Path: "hooks.Stop", Value: []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "x"}}}}}); err != nil {
		t.Fatal(err)
	}
	group, _ := edit.GetJSONRaw(path, claudeCheckHooks+".0.hooks.0")
	if err := edit.SetJSON(path, edit.KV{Path: claudeCheckHooks + ".0.hooks", Value: []any{
		map[string]any{"type": "command", "command": "mine"}, gjson.Parse(group).Value()}}); err != nil {
		t.Fatal(err)
	}
	setCheck(t, home, "off")
	s := checkSettings(t, path)
	if s.Get(claudeModePath).Str != "acceptEdits" || s.Get("permissions.allow").Raw != `["Read","Glob"]` && len(s.Get("permissions.allow").Array()) != 2 {
		t.Errorf("permissions are %s", s.Get("permissions").Raw)
	}
	if hs := s.Get(claudeCheckHooks + ".0.hooks").Array(); len(hs) != 1 || hs[0].Get("command").Str != "mine" {
		t.Errorf("the user's hook in magpie's group: %s", s.Get("hooks").Raw)
	}
	if s.Get("hooks.Stop.0.hooks.0.command").Str != "x" {
		t.Errorf("hooks are %s", s.Get("hooks").Raw)
	}

	// the hook taken out by hand is the check turned off; what the user
	// has there now is theirs
	home, path = checkHome(t, `{"permissions":{"defaultMode":"plan"}}`)
	setCheck(t, home, "on")
	if err := edit.DelJSON(path, "hooks"); err != nil {
		t.Fatal(err)
	}
	if got := claude(home).Field("action_check").Get(); got != "" {
		t.Fatalf("without its hook it reads %q", got)
	}
	setCheck(t, home, "")
	if m := checkSettings(t, path).Get(claudeModePath).Str; m != "default" {
		t.Errorf("the mode is %q, want the file as the user left it", m)
	}
}

// The check goes with what it needs: the model that checks, and Claude Code
// on magpie. Another model that can check takes over.
func TestClaudeCheckGoesWithItsModel(t *testing.T) {
	for _, c := range []struct {
		name  string
		apply [][2]string
		on    bool
	}{
		{"another model", [][2]string{{"auto_mode", "v/gpt-x"}}, true},
		{"no model", [][2]string{{"auto_mode", ""}}, false},
		{"a routing group", [][2]string{{"auto_mode", "group/pool"}}, false},
		{"Claude Code off magpie", [][2]string{{"model", ""}}, false},
		{"the main model changed", [][2]string{{"model", "v/gpt-y"}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, path := checkHome(t, `{"permissions":{"defaultMode":"plan"}}`)
			if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"v/gpt-x", "v/gpt-y"}}); err != nil {
				t.Fatal(err)
			}
			setCheck(t, home, "on")
			for _, f := range c.apply {
				if err := claude(home).Apply(f[0], f[1]); err != nil {
					t.Fatal(err)
				}
			}
			if on := claudeCheckAt(path) != ""; on != c.on {
				t.Fatalf("the check is on: %v, want %v\n%s", on, c.on, readAll(t, path))
			}
			want := "plan"
			if c.on {
				want = "default"
			}
			if m := checkSettings(t, path).Get(claudeModePath).Str; m != want {
				t.Errorf("the mode is %q, want %q", m, want)
			}
		})
	}
}

// It says why it can't be turned on, and writes nothing then.
func TestClaudeCheckRefusals(t *testing.T) {
	for _, c := range []struct {
		name, body, model, auto, managed string
		want                             string
	}{
		{name: "off magpie", body: `{}`, want: errClaudeCheckRoute.Error()},
		{name: "no model picked", body: `{}`, model: "v/gpt-x", want: errClaudeCheckModel.Error()},
		{name: "a routing group", body: `{}`, model: "v/gpt-x", auto: "group/pool", want: errClaudeCheckModel.Error()},
		{name: "hooks off", body: `{"disableAllHooks":true}`, model: "v/gpt-x", auto: "v/gpt-y", want: "(disableAllHooks)"},
		{name: "other addresses only", body: `{"allowedHttpHookUrls":["https://hooks.example/*"]}`, model: "v/gpt-x", auto: "v/gpt-y", want: "(allowedHttpHookUrls)"},
		{name: "an administrator's hooks only", body: `{}`, model: "v/gpt-x", auto: "v/gpt-y", managed: `{"allowManagedHooksOnly":true}`, want: "(allowManagedHooksOnly)"},
		{name: "permissions isn't an object", body: `{"permissions":[]}`, model: "v/gpt-x", auto: "v/gpt-y", want: "permissions is not an object"},
		{name: "this address too", body: `{"allowedHttpHookUrls":["http://127.0.0.1:*/v1/magpie/*"]}`, model: "v/gpt-x", auto: "v/gpt-y"},
	} {
		t.Run(c.name, func(t *testing.T) {
			claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Hour), "2.1.357")
			home, path := localCheckHome(t, c.body)
			managed := filepath.Join(t.TempDir(), "managed-settings.json")
			was := claudeManaged
			claudeManaged = func() string { return managed }
			t.Cleanup(func() { claudeManaged = was })
			if c.managed != "" {
				writeFile(t, managed, c.managed)
			}
			if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"v/gpt-x", "v/gpt-y"}}); err != nil {
				t.Fatal(err)
			}
			for _, f := range [][2]string{{"model", c.model}, {"auto_mode", c.auto}} {
				if f[1] != "" {
					if err := claude(home).Apply(f[0], f[1]); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := readAll(t, path)
			err := claude(home).Apply("action_check", "on")
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("turning it on said %v, want %q", err, c.want)
			}
			if got := readAll(t, path); got != before {
				t.Errorf("refused, and it wrote:\n%s\nwas\n%s", got, before)
			}
		})
	}
}

// What the page has to draw the switch from: nothing off magpie, the reason
// where a model has to be picked first, the switch once one is, and what to
// know of it.
func TestClaudeCheckOptions(t *testing.T) {
	now, _ := claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Hour), "2.1.357")
	home, path := localCheckHome(t, `{}`)
	opts := func() []Option { return claude(home).Field("action_check").Options(nil) }
	if o := opts(); len(o) != 0 {
		t.Fatalf("off magpie: %+v", o)
	}
	if err := claude(home).Apply("model", "v/gpt-x"); err != nil {
		t.Fatal(err)
	}
	if o := opts(); len(o) != 1 || o[0].Value != "" || o[0].Note != errClaudeCheckModel.Error() {
		t.Fatalf("no model picked: %+v", o)
	}
	if err := claude(home).Apply("auto_mode", "v/gpt-y"); err != nil {
		t.Fatal(err)
	}
	if o := opts(); len(o) != 1 || o[0].Value != "on" || o[0].Note != "" {
		t.Fatalf("before the date: %+v", o)
	}
	*now = claudeLocalCheckEnds
	if o := opts(); len(o) != 1 || o[0].Value != "on" || o[0].Note != claudeCheckOnlyUse {
		t.Fatalf("off, from the date on: %+v", o)
	}
	setCheck(t, home, "on")
	if o := opts(); len(o) != 1 || o[0].Value != "on" || o[0].Note != "" {
		t.Fatalf("on, from the date on: %+v", o)
	}
	if err := edit.AddJSONItem(path, claudeCheckHooks, map[string]any{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "x"}}}); err != nil {
		t.Fatal(err)
	}
	if o := opts(); len(o) != 1 || o[0].Note != claudeCheckBeside {
		t.Fatalf("beside a hook of the user's: %+v", o)
	}
}

// Only the Claude Code on this computer has it: one in WSL, one made for
// another computer and claude-magpie's launch file don't.
func TestClaudeCheckOnlyHere(t *testing.T) {
	home, _ := checkHome(t, `{}`)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "home", "me", ".claude", "settings.json"), `{}`)
	d := parseProbe("Ubuntu", "home:/home/me\ndir:.claude\nbin:claude /home/me/.local/bin/claude\nver:claude 2.1.357 (Claude Code)\n")
	d.Root, d.Running, d.Mirrored = root, true, true
	if wslAgent(wslKindOf("claude"), *d).Field("action_check") != nil {
		t.Error("offered in a WSL distro, whose transcripts the gateway doesn't read")
	}
	for name, at := range map[string]place{
		"another computer's": {home: home, gen: true},
		"the launch file":    {home: home, id: ClaudeLaunchID},
	} {
		if claudeCheckCan(at) {
			t.Errorf("offered for %s", name)
		}
	}
}

// The hook follows the gateway's key and its port, as the rest of what
// magpie writes does, and stays on while Claude Code is still at the
// address the gateway has just moved from.
func TestClaudeCheckFollowsTheGateway(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, path := checkHome(t, `{"theme":"dark"}`)
	before := readAll(t, path)
	setCheck(t, home, "on")
	same := func(when string) {
		t.Helper()
		h := checkSettings(t, path).Get(claudeCheckHooks + ".0.hooks.0")
		if got := h.Get("headers.Authorization").Str; got != "Bearer "+gateway.OwnKey() {
			t.Errorf("%s: it asks with %q, the gateway takes %q", when, got, gateway.OwnKey())
		}
		if got := h.Get("url").Str; got != gateway.URL()+gateway.ClaudeCheckPath {
			t.Errorf("%s: it asks at %q, the gateway is at %q", when, got, gateway.URL())
		}
	}
	same("turned on")
	t.Cleanup(func() { settings.SetLocalKey(false) })
	if again, err := SetKeyHere(true); err != nil || again != nil {
		t.Fatal(again, err)
	}
	if gateway.OwnKey() == gateway.Token {
		t.Fatal("no key is asked here")
	}
	same("a key asked here")
	if again, err := SetKeyHere(false); err != nil || again != nil {
		t.Fatal(again, err)
	}
	same("no key asked here any more")

	on, was := OnGateway(), gateway.URL()
	setPort(t, 3591)
	if gateway.URL() == was {
		t.Fatal("the gateway didn't move")
	}
	// the hourly look, come between the move and the agents' following it
	if err := claude(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if _, err := Rewire(on); err != nil {
		t.Fatal(err)
	}
	same("the gateway moved")
	setPort(t, 0)
	if _, err := Rewire(on); err != nil {
		t.Fatal(err)
	}
	same("and back")
	setCheck(t, home, "")
	// the moves write env's keys anew, in another order
	for _, k := range []string{"hooks", "permissions"} {
		if got, was := checkSettings(t, path).Get(k).Raw, gjson.Get(before, k).Raw; got != was {
			t.Errorf("turned off, %s is %s, was %s", k, got, was)
		}
	}
}

// Taken off magpie by hand, Claude Code has no use for the check: the next
// look takes it out.
func TestClaudeCheckGoesWithAnEditOffMagpie(t *testing.T) {
	home, path := checkHome(t, `{"permissions":{"defaultMode":"plan"}}`)
	setCheck(t, home, "on")
	if err := edit.DelJSON(path, "env.ANTHROPIC_BASE_URL"); err != nil {
		t.Fatal(err)
	}
	if err := claude(home).Sync(); err != nil {
		t.Fatal(err)
	}
	if s := checkSettings(t, path); claudeCheckAt(path) != "" || s.Get(claudeModePath).Str != "plan" {
		t.Errorf("settings.json is\n%s", s.Raw)
	}
}

// Turning it on is the user's own act: no profile and no restore does it.
func TestClaudeCheckIsTheUsersOwn(t *testing.T) {
	home, _ := checkHome(t, `{}`)
	setCheck(t, home, "on")
	f := claude(home).Field("action_check")
	if !f.Own {
		t.Error("action_check isn't the user's own setting")
	}
	if v, ok := appliedOf("claude").Fields["action_check"]; ok {
		t.Errorf("magpie recorded it as its own: %q", v)
	}
	if d := claude(home).Drift(); d != nil {
		t.Errorf("on, it reads as drift: %+v", d)
	}
}

// Which model answers for a session: the one its Claude Code's settings.json
// names, only while the check is on there and nobody else's hook answers.
func TestClaudeCheckFor(t *testing.T) {
	home, path := checkHome(t, `{}`)
	project := filepath.Join(home, "work", "app")
	session := filepath.Join(home, ".claude", "projects", "-work-app", "s.jsonl")
	writeFile(t, session, "{}\n")
	writeFile(t, filepath.Join(project, "x"), "")
	ask := func(transcript string) (string, string) { return claudeCheckFor(transcript, project, "Bash") }
	if m, why := ask(session); m != "" || why != "the check is off" {
		t.Fatalf("off: %q %q", m, why)
	}
	setCheck(t, home, "on")
	if m, why := ask(session); m != "v/gpt-y" || why != "" {
		t.Fatalf("on: %q %q, want v/gpt-y", m, why)
	}
	// a file anywhere else, one that is a link, one of another kind
	other := filepath.Join(home, "work", "projects", "p", "s.jsonl")
	writeFile(t, other, "{}\n")
	link := filepath.Join(home, ".claude", "projects", "-work-app", "link.jsonl")
	if err := os.Symlink(other, link); err != nil {
		t.Skip(err)
	}
	txt := filepath.Join(home, ".claude", "projects", "-work-app", "s.txt")
	writeFile(t, txt, "{}\n")
	for _, f := range []string{other, link, txt, "s.jsonl", "", filepath.Join(home, ".claude", "projects", "s.jsonl"), session + ".jsonl"} {
		if m, why := ask(f); m != "" || why == "" {
			t.Errorf("%s: answered by %q", f, m)
		}
	}
	// a project whose own settings have a hook that answers
	theirs := filepath.Join(project, ".claude", "settings.json")
	writeFile(t, theirs, `{"hooks":{"PermissionRequest":[{"matcher":"Bash","hooks":[{"type":"command","command":"x"}]}]}}`)
	if m, why := ask(session); m != "" || !strings.HasPrefix(why, "another hook answers") {
		t.Errorf("with a project's own hook: %q %q", m, why)
	}
	if m, _ := claudeCheckFor(session, project, "Edit"); m != "v/gpt-y" {
		t.Errorf("a hook for Bash alone keeps Edit from being checked: %q", m)
	}
	if err := os.Remove(theirs); err != nil {
		t.Fatal(err)
	}
	// off magpie
	if err := edit.DelJSON(path, "env.ANTHROPIC_BASE_URL"); err != nil {
		t.Fatal(err)
	}
	if m, why := ask(session); m != "" || why != "Claude Code isn't on magpie" {
		t.Errorf("off magpie: %q %q", m, why)
	}
}

// A config folder's Claude Code (CLAUDE_CONFIG_DIR) has its own check, on
// its own model.
func TestClaudeCheckOfAConfigFolder(t *testing.T) {
	home, _ := checkHome(t, `{}`)
	work := filepath.Join(home, ".claude-work")
	writeFile(t, filepath.Join(work, "settings.json"), `{}`)
	session := filepath.Join(work, "projects", "p", "s.jsonl")
	writeFile(t, session, "{}\n")
	find := func() *Agent {
		for _, a := range claudeDirAgents(home) {
			if a.ID == "claude#work" {
				return a
			}
		}
		t.Fatal("no claude#work")
		return nil
	}
	setCheck(t, home, "on")
	if m, _ := claudeCheckFor(session, home, "Bash"); m != "" {
		t.Fatalf("~/.claude's check answers for .claude-work: %q", m)
	}
	for _, f := range [][2]string{{"model", "v/gpt-y"}, {"auto_mode", "v/gpt-x"}, {"action_check", "on"}} {
		if err := find().Apply(f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	if m, why := claudeCheckFor(session, home, "Bash"); m != "v/gpt-x" {
		t.Fatalf("its own: %q %q, want v/gpt-x", m, why)
	}
	if err := find().Disconnect(); err != nil {
		t.Fatal(err)
	}
	if b := readAll(t, filepath.Join(work, "settings.json")); strings.Contains(b, gateway.ClaudeCheckPath) || strings.Contains(b, "defaultMode") {
		t.Errorf("Disconnect left:\n%s", b)
	}
	if claude(home).Field("action_check").Get() != "on" {
		t.Error("disconnecting .claude-work turned ~/.claude's off")
	}
}

// Every place a hook of the user's can be: magpie stays out of the tools one
// covers. One that can't be read counts as one that answers.
func TestClaudeAsker(t *testing.T) {
	const hook = `{"hooks":{"PermissionRequest":[{"matcher":"%","hooks":[{"type":"command","command":"x"}]}]}}`
	for _, c := range []struct {
		name  string
		files map[string]string
		tool  string
		asks  bool
	}{
		{name: "none", tool: "Bash"},
		{name: "user settings", files: map[string]string{"cfg/settings.json": hook}, tool: "Bash", asks: true},
		{name: "project settings", files: map[string]string{"repo/app/.claude/settings.json": hook}, tool: "Bash", asks: true},
		{name: "project local settings", files: map[string]string{"repo/app/.claude/settings.local.json": hook}, tool: "Bash", asks: true},
		{name: "a folder above", files: map[string]string{"repo/.claude/settings.local.json": hook}, tool: "Bash", asks: true},
		{name: "a worktree's main checkout", files: map[string]string{"repo/app/.git": "gitdir: %ROOT%/main/.git/worktrees/app\n", "main/.claude/settings.local.json": hook}, tool: "Bash", asks: true},
		{name: "managed settings", files: map[string]string{"managed/managed-settings.json": hook}, tool: "Bash", asks: true},
		{name: "managed settings, a drop-in", files: map[string]string{"managed/managed-settings.d/a.json": hook}, tool: "Bash", asks: true},
		{name: "a plugin", files: map[string]string{"cfg/plugins/installed_plugins.json": `{"plugins":{"p@m":[{"installPath":"%ROOT%/plug"}]}}`, "plug/hooks/hooks.json": hook}, tool: "Bash", asks: true},
		{name: "a plugin turned off", files: map[string]string{"cfg/settings.json": `{"enabledPlugins":{"p@m":false}}`, "cfg/plugins/installed_plugins.json": `{"plugins":{"p@m":[{"installPath":"%ROOT%/plug"}]}}`, "plug/hooks/hooks.json": hook}, tool: "Bash"},
		{name: "a plugin off here and on in the project", files: map[string]string{"cfg/settings.json": `{"enabledPlugins":{"p@m":false}}`, "repo/app/.claude/settings.json": `{"enabledPlugins":{"p@m":true}}`, "cfg/plugins/installed_plugins.json": `{"plugins":{"p@m":[{"installPath":"%ROOT%/plug"}]}}`, "plug/hooks/hooks.json": hook}, tool: "Bash", asks: true},
		{name: "a plugin's manifest", files: map[string]string{"cfg/plugins/installed_plugins.json": `{"plugins":{"p@m":[{"installPath":"%ROOT%/plug"}]}}`, "plug/.claude-plugin/plugin.json": `{"hooks":"./more.json"}`, "plug/more.json": hook}, tool: "Bash", asks: true},
		{name: "a file that can't be read", files: map[string]string{"repo/app/.claude/settings.json": `{"hooks":`}, tool: "Bash", asks: true},
		{name: "a hook for another tool", files: map[string]string{"cfg/settings.json": hook}, tool: "Edit"},
		{name: "Bash's covers Monitor", files: map[string]string{"cfg/settings.json": hook}, tool: "Monitor", asks: true},
		{name: "one that can't answer", files: map[string]string{"cfg/settings.json": strings.ReplaceAll(hook, `"command":"x"`, `"command":"x","async":true`)}, tool: "Bash"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for f, body := range c.files {
				body = strings.ReplaceAll(body, "%ROOT%", filepath.ToSlash(root))
				writeFile(t, filepath.Join(root, filepath.FromSlash(f)), strings.ReplaceAll(body, "%", "Bash"))
			}
			was := claudeManaged
			claudeManaged = func() string { return filepath.Join(root, "managed", "managed-settings.json") }
			t.Cleanup(func() { claudeManaged = was })
			cwd := filepath.Join(root, "repo", "app")
			if err := os.MkdirAll(cwd, 0o755); err != nil {
				t.Fatal(err)
			}
			if by := claudeAsker(filepath.Join(root, "cfg"), cwd, c.tool); (by != "") != c.asks {
				t.Errorf("%s's own hook: %q, want one %v", c.tool, by, c.asks)
			}
		})
	}
	if claudeAsker(t.TempDir(), "app", "Bash") == "" {
		t.Error("a session in no folder magpie knows is answered")
	}
}

func TestClaudeMatcherCovers(t *testing.T) {
	for _, c := range []struct {
		matcher, tool string
		want          bool
	}{
		{"", "Bash", true}, {"*", "Bash", true}, {"Bash", "Bash", true}, {"Edit|Bash", "Bash", true}, {"Edit, Bash", "Bash", true},
		{"Edit", "Bash", false}, {"Edit|Write", "Bash", false},
		{"B.*", "Edit", true}, // an expression: taken for one that covers
		{"Task", "Agent", true}, {"mcp__db", "mcp__db__query", true}, {"mcp__db", "mcp__web__get", false},
	} {
		if got := claudeMatcherCovers(c.matcher, c.tool); got != c.want {
			t.Errorf("matcher %q on %s: %v, want %v", c.matcher, c.tool, got, c.want)
		}
	}
}

// the reasons are told apart where the page is drawn (field's Options)
func TestClaudeCheckCanSaysWhy(t *testing.T) {
	home, path := localCheckHome(t, `{}`)
	c := claudeCheck{at: here(home), path: path, model: func() string { return "v/gpt-y" }, local: func() bool { return true }}
	if err := c.can(); !errors.Is(err, errClaudeCheckRoute) {
		t.Errorf("off magpie: %v", err)
	}
}
