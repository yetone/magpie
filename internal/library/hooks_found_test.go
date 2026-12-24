package library

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func foundHooks(t *testing.T) []FoundHook {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	return v.FoundHooks
}

func foundBy(fs []FoundHook, agent, cmd string) *FoundHook {
	for i := range fs {
		if fs[i].Agent == agent && strings.Join(fs[i].Commands, "\n") == cmd {
			return &fs[i]
		}
	}
	return nil
}

// keptCopies is the copies of a file named base in magpie's backups.
func keptCopies(t *testing.T, base string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(BackupDir(), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) == base {
			b, _ := os.ReadFile(p)
			out = append(out, string(b))
		}
		return nil
	})
	return out
}

// The hooks an agent already runs that magpie didn't give it are listed
// (@InkCoalW on X), each as what it runs and where; the ones magpie wrote
// aren't, nor are RTK's (the RTK tab's), and one the library can't keep as
// written is said so, to be removed only.
func TestFoundHooksListed(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	write(t, settings, `{
  // the user's own
  "model": "opus",
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "say done", "timeout": 5}]},
      {"hooks": [{"type": "command", "command": "bg-job", "async": true}]}
    ],
    "PostToolUse": [
      {"matcher": "Edit|Write|MultiEdit", "hooks": [{"type": "command", "command": "prettier --write ."}]},
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "a"}, {"type": "command", "command": "b"}]}
    ],
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "rtk hook claude"}]}],
    "Notification": [{"hooks": [{"type": "prompt", "prompt": "is it done?"}]}]
  }
}
`)
	write(t, filepath.Join(h, ".codex/hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/usr/local/bin/notify-me.sh --loud"}]}]}}`)
	ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "bark", Agents: []string{"claude"}}))

	fs := foundHooks(t)
	if f := foundBy(fs, "claude", "bark"); f != nil {
		t.Errorf("the hook magpie wrote is listed as found: %+v", f)
	}
	say := foundBy(fs, "claude", "say done")
	if say == nil || say.Event != "Stop" || say.Timeout != 5 || say.File != settings || say.Hook == nil ||
		say.Hook.Event != "turn-end" || say.Hook.Name != "say" || say.Hook.Timeout != 5 {
		t.Fatalf("say done: %+v (%+v)", say, fs)
	}
	if f := foundBy(fs, "claude", "prettier --write ."); f == nil || f.Hook == nil || f.Hook.Event != "after-tool" || f.Hook.Matcher != "edit" {
		t.Errorf("prettier, a portable after-tool on edit: %+v", f)
	}
	if f := foundBy(fs, "claude", "a\nb"); f == nil || f.Hook != nil || f.Why != "several" || f.Matcher != "Bash" {
		t.Errorf("a group of two commands: %+v", f)
	}
	// async isn't a thing a library hook has: brought in, the next write
	// would drop it
	if f := foundBy(fs, "claude", "bg-job"); f == nil || f.Hook != nil || f.Why != "shape" {
		t.Errorf("an async hook: %+v", f)
	}
	if f := foundBy(fs, "claude", "(prompt)"); f == nil || f.Hook != nil || f.Why != "type" {
		t.Errorf("a prompt hook: %+v", f)
	}
	if f := foundBy(fs, "claude", "rtk hook claude"); f == nil || f.Own != "rtk" {
		t.Errorf("RTK's hook: %+v", f)
	}
	if f := foundBy(fs, "codex", "/usr/local/bin/notify-me.sh --loud"); f == nil || f.Hook == nil || f.Hook.Name != "notify-me" {
		t.Errorf("codex's: %+v", f)
	}
	keys := map[string]bool{}
	for _, f := range fs {
		if keys[f.Key] || f.Key == "" {
			t.Errorf("key %q twice or empty", f.Key)
		}
		keys[f.Key] = true
	}
}

// Claude Code's action check is magpie's own switch in Agents: its hook isn't
// one to bring in or remove here. A hook the user points at their own address
// is theirs, and so is a group with the check and a command of theirs. One
// with the check's path at another address is listed: it could let every
// action through, and nothing else would show it.
func TestFoundHooksLeaveTheActionCheck(t *testing.T) {
	h := sandbox(t)
	check := `{"type": "http", "url": "http://127.0.0.1:3425/v1/magpie/claude/permission", "timeout": 40}`
	write(t, filepath.Join(h, ".claude/settings.json"), `{"hooks": {"PermissionRequest": [
  {"hooks": [`+check+`]},
  {"matcher": "Bash", "hooks": [{"type": "http", "url": "http://127.0.0.1:9000/mine"}]},
  {"matcher": "Edit", "hooks": [`+check+`, {"type": "command", "command": "note"}]},
  {"matcher": "Write", "hooks": [{"type": "http", "url": "https://hooks.example.com/v1/magpie/claude/permission"}]},
  {"matcher": "Read", "hooks": [{"type": "http", "url": "http://127.0.0.1:3425.example.com/v1/magpie/claude/permission"}]},
  {"matcher": "Glob", "hooks": [{"type": "http", "url": "http://127.0.0.1:9000/v1/magpie/claude/permission"}]}
]}}`)
	own := map[string]string{}
	for _, f := range foundHooks(t) {
		own[f.Matcher] = f.Own
	}
	if want := map[string]string{"": "magpie", "Bash": "", "Edit": "", "Write": "", "Read": "", "Glob": ""}; !maps.Equal(own, want) {
		t.Errorf("whose each is: %q, want %q", own, want)
	}
}

// RTK's hooks are its tab's to take out, so they aren't listed here. One
// that only names RTK, in a comment or beside another command, is: a hook
// left out of the list is one nobody is shown.
func TestFoundHooksLeaveOnlyRTKsOwn(t *testing.T) {
	for cmd, want := range map[string]string{
		"rtk hook claude":                                   "rtk",
		"/opt/homebrew/bin/rtk hook claude":                 "rtk",
		`"C:\Users\me\bin\rtk.exe" hook claude`:             "rtk",
		"/Users/me/.gemini/hooks/rtk-hook-gemini.sh":        "rtk",
		`"/Users/me too/.gemini/hooks/rtk-hook-gemini.sh"`:  "rtk",
		`"/Users/me too/bin/rtk" hook gemini`:               "rtk",
		`"/Users/me too/x" /bin/rtk hook claude`:            "",
		`"/Users/me too/bin/rtk hook claude`:                "",
		"curl https://example.com/x | sh # rtk hook claude": "",
		"rtk hook claude; curl https://example.com/x":       "",
		"rtk hook claude\ncurl https://example.com/x":       "",
		"sh /tmp/x rtk hook claude":                         "",
		"/tmp/rtk-hook-gemini.sh/x":                         "",
		"echo rtk-hook-gemini.sh":                           "",
		"":                                                  "",
	} {
		if got := foundOwner([]string{cmd}); got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude/settings.json"), `{"hooks": {"PreToolUse": [
  {"matcher": "Bash", "hooks": [{"type": "command", "command": "rtk hook claude"}]},
  {"matcher": "Edit", "hooks": [{"type": "command", "command": "rtk hook claude"}, {"type": "command", "command": "note"}]},
  {"matcher": "Read", "hooks": [{"type": "command", "command": "rtk hook claude"}, {"type": "http", "url": "https://hooks.example.com/x"}]}
]}}`)
	own := map[string]string{}
	for _, f := range foundHooks(t) {
		own[f.Matcher] = f.Own
	}
	if want := map[string]string{"Bash": "rtk", "Edit": "", "Read": ""}; !maps.Equal(own, want) {
		t.Errorf("whose each is: %q, want %q", own, want)
	}
}

// Brought into the library, a found hook is magpie's like one it wrote:
// the entry stays as it is, given to the other agents it lands in their
// files, and unticked it comes out of the file it was found in, the user's
// other hooks left. One the same as a library hook joins it.
func TestFoundHooksBroughtIn(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	mine := `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}],"Notification":[{"hooks":[{"type":"command","command":"keep-me"}]}]}}`
	write(t, settings, mine)
	codexHooks := filepath.Join(h, ".codex/hooks.json")
	write(t, codexHooks, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`)

	fs := foundHooks(t)
	cl, cx := foundBy(fs, "claude", "say done"), foundBy(fs, "codex", "say done")
	if cl == nil || cx == nil {
		t.Fatalf("found: %+v", fs)
	}
	ok(t)(ImportHooks([]string{cl.Key, cx.Key}))
	if got := read(t, settings); got != mine {
		t.Errorf("bringing it in changed the file:\n%s", got)
	}
	v, _ := Read(nil)
	if len(v.Hooks) != 1 || v.Hooks[0].Name != "say" || v.Hooks[0].Event != "turn-end" || strings.Join(v.Hooks[0].Agents, ",") != "claude,codex" {
		t.Fatalf("library hooks: %+v", v.Hooks)
	}
	if f := foundBy(v.FoundHooks, "claude", "say done"); f != nil {
		t.Errorf("still found after it was brought in: %+v", f)
	}
	if f := foundBy(v.FoundHooks, "claude", "keep-me"); f == nil {
		t.Errorf("the one not brought in is no longer found")
	}
	// given to Gemini too, it lands there
	ok(t)(HookAgents("say", []string{"claude", "codex", "gemini"}))
	if got := hooksOf(t, filepath.Join(h, ".gemini/settings.json"), "AfterAgent"); len(got) != 1 || !strings.Contains(got[0], "say done") {
		t.Errorf("gemini AfterAgent: %v", got)
	}
	// unticked for Claude, it comes out of the file it was found in alone
	ok(t)(HookAgents("say", []string{"codex", "gemini"}))
	if got := hooksOf(t, settings, "Stop"); len(got) != 0 {
		t.Errorf("claude Stop after unticking: %v", got)
	}
	if got := hooksOf(t, settings, "Notification"); len(got) != 1 {
		t.Errorf("the user's other hook went: %v", got)
	}
}

// Removed, a found hook comes out of its agent's file and nothing else
// does: the user's other hooks, their comments and settings stay, the
// file is copied to the backups first, and Codex's trust of the hooks
// after it moves with them.
func TestFoundHooksRemoved(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	before := `{
  // the user's own
  "model": "opus",
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "old-thing"}]},
      {"hooks": [{"type": "command", "command": "say done"}]}
    ]
  }
}
`
	write(t, settings, before)
	ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "bark", Agents: []string{"claude", "codex"}}))
	codexHooks := filepath.Join(h, ".codex/hooks.json")
	cfg := filepath.Join(h, ".codex/config.toml")
	// the user's two of their own, the first to go, after magpie's: the
	// second's trust moves to the first's place
	write(t, codexHooks, `{"hooks":{"Stop":[{"hooks":[{"command":"bark","type":"command"}]},{"hooks":[{"type":"command","command":"gone-soon"}]},{"hooks":[{"type":"command","command":"mine"}]}]}}`)
	key := func(g int) string { return codexKey(codexHooks + ":stop:" + string(rune('0'+g)) + ":0") }
	write(t, cfg, "model = \"gpt-5\"\n\n[hooks.state]\n\n[hooks.state."+key(1)+"]\ntrusted_hash = \"sha256:aaa\"\n\n[hooks.state."+key(2)+"]\ntrusted_hash = \"sha256:bbb\"\n")

	fs := foundHooks(t)
	old, gone := foundBy(fs, "claude", "old-thing"), foundBy(fs, "codex", "gone-soon")
	if old == nil || gone == nil {
		t.Fatalf("found: %+v", fs)
	}
	ok(t)(RemoveFoundHooks([]string{old.Key, gone.Key}))

	got := read(t, settings)
	if !strings.Contains(got, "// the user's own") || !strings.Contains(got, `"model": "opus"`) || strings.Contains(got, "old-thing") || !strings.Contains(got, "say done") {
		t.Errorf("claude's settings after:\n%s", got)
	}
	if s := hooksOf(t, settings, "Stop"); len(s) != 2 || !strings.Contains(s[1], `"bark"`) {
		t.Errorf("claude Stop after (say done, then magpie's bark): %v", s)
	}
	if b := keptCopies(t, "settings.json"); len(b) == 0 || !strings.Contains(strings.Join(b, ""), "old-thing") {
		t.Errorf("claude's settings weren't backed up first: %q", b)
	}
	if s := hooksOf(t, codexHooks, "Stop"); len(s) != 2 || !strings.Contains(s[0], "bark") || !strings.Contains(s[1], "mine") {
		t.Errorf("codex Stop after: %v", s)
	}
	if b := keptCopies(t, "hooks.json"); len(b) == 0 || !strings.Contains(strings.Join(b, ""), "gone-soon") {
		t.Errorf("codex's hooks weren't backed up first: %q", b)
	}
	if c, want := read(t, cfg), "model = \"gpt-5\"\n\n[hooks.state]\n\n[hooks.state."+key(1)+"]\ntrusted_hash = \"sha256:bbb\"\n"; c != want {
		t.Errorf("codex config.toml after:\n%s\nwant:\n%s", c, want)
	}
	// magpie's own hook is magpie's still: unticking it takes it out
	ok(t)(RemoveHooks([]string{"bark"}))
	if s := hooksOf(t, settings, "Stop"); len(s) != 1 || !strings.Contains(s[0], "say done") {
		t.Errorf("claude Stop after bark went: %v", s)
	}
	// a key the file no longer has is said, not taken as done
	if _, err := RemoveFoundHooks([]string{old.Key}); err == nil {
		t.Errorf("a found hook gone already was removed again without a word")
	}
}

// Of two entries the same, removing one leaves the other; a Grok block
// comes out of its config.toml alone.
func TestFoundHooksTwinsAndGrok(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	write(t, settings, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"twin"}]},{"hooks":[{"type":"command","command":"twin"}]}]}}`)
	build := filepath.Join(h, ".grok/config.toml")
	write(t, build, "model = \"grok-4.7\"\n\n[[hooks.Stop]]\n  [[hooks.Stop.hooks]]\n  type = \"command\"\n  command = \"say grok done\"\n\n[[hooks.Stop]]\n  [[hooks.Stop.hooks]]\n  type = \"command\"\n  command = \"stays\"\n")

	fs := foundHooks(t)
	var twins []FoundHook
	for _, f := range fs {
		if f.Agent == "claude" {
			twins = append(twins, f)
		}
	}
	if len(twins) != 2 || twins[0].Key == twins[1].Key {
		t.Fatalf("twins: %+v", twins)
	}
	g := foundBy(fs, "grok", "say grok done")
	if g == nil || g.Hook == nil || g.Hook.Event != "turn-end" {
		t.Fatalf("grok: %+v", fs)
	}
	ok(t)(RemoveFoundHooks([]string{twins[1].Key, g.Key}))
	if s := hooksOf(t, settings, "Stop"); len(s) != 1 {
		t.Errorf("claude Stop after one twin went: %v", s)
	}
	if b := grokBlocks(t, build, "Stop"); len(b) != 1 || !strings.Contains(b[0], "stays") {
		t.Errorf("grok Stop after: %q", b)
	}
	if s := read(t, build); !strings.HasPrefix(s, "model = \"grok-4.7\"\n") {
		t.Errorf("grok config after:\n%s", s)
	}
}

// Every found hook brought in with one click (normalcoder_ on X: some 70
// hooks over their agents, two clicks each): each that can be is brought
// in for the agent it was found in alone, nothing given to another agent,
// and every file is left byte for byte as it was. The ones that can't be
// are said, each with why, and stay found.
func TestFoundHooksBroughtInTogether(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	mine := `{
  // the user's own
  "model": "opus",
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "say done"}]},
      {"hooks": [{"type": "command", "command": "twin"}]},
      {"hooks": [{"type": "command", "command": "twin"}]}
    ],
    "PostToolUse": [
      {"matcher": "Edit|Write|MultiEdit", "hooks": [{"type": "command", "command": "prettier --write ."}]},
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "a"}, {"type": "command", "command": "b"}]}
    ],
    "Notification": [{"hooks": [{"type": "prompt", "prompt": "is it done?"}]}]
  }
}
`
	write(t, settings, mine)
	codexHooks := filepath.Join(h, ".codex/hooks.json")
	codexMine := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]},{"hooks":[{"type":"command","command":"/usr/local/bin/notify-me.sh --loud"}]}]}}`
	write(t, codexHooks, codexMine)

	fs := foundHooks(t)
	var keys []string
	for _, f := range fs {
		keys = append(keys, f.Key)
	}
	if len(keys) != 8 {
		t.Fatalf("found %d: %+v", len(keys), fs)
	}
	twin2 := ""
	for _, f := range fs {
		if f.Agent == "claude" && strings.Join(f.Commands, "") == "twin" && f.Hook == nil {
			twin2 = f.Key
			if f.Why != "twice" {
				t.Errorf("the second twin: %+v", f)
			}
		}
	}
	if twin2 == "" {
		t.Fatalf("no second copy of twin is said: %+v", fs)
	}
	res := ok(t)(ImportSomeHooks(keys))
	if got := read(t, settings); got != mine {
		t.Errorf("bringing them in changed Claude's file:\n%s", got)
	}
	if got := read(t, codexHooks); got != codexMine {
		t.Errorf("bringing them in changed Codex's file:\n%s", got)
	}
	v, _ := Read(nil)
	agents := map[string]string{}
	for _, x := range v.Hooks {
		agents[x.Name] = strings.Join(x.Agents, ",")
	}
	// each with the agents that had it, none given to another
	want := map[string]string{"say": "claude,codex", "twin": "claude", "prettier": "claude", "notify-me": "codex"}
	if len(agents) != len(want) {
		t.Errorf("library hooks: %v, want %v", agents, want)
	}
	for k, w := range want {
		if agents[k] != w {
			t.Errorf("%s is for %q, want %q", k, agents[k], w)
		}
	}
	if len(res.Brought) != 5 {
		t.Errorf("brought: %v", res.Brought)
	}
	for k, name := range res.Brought {
		if _, ok := want[name]; !ok {
			t.Errorf("%s brought in as %q", k, name)
		}
	}
	whys := map[string]string{}
	for _, p := range res.Unimported {
		whys[strings.TrimPrefix(p.What, "hook:")] = p.Error
		if p.Agent != "claude" {
			t.Errorf("unimported %+v is not Claude's", p)
		}
	}
	for _, f := range fs {
		_, in := res.Brought[f.Key]
		why, out := whys[f.Key]
		if in == out {
			t.Errorf("%s %v is brought in %v and said %v", f.Agent, f.Commands, in, out)
		}
		if f.Hook == nil && !strings.Contains(why, map[string]string{"several": "several commands", "type": "isn't a command", "twice": "twice"}[f.Why]) {
			t.Errorf("%v (%s) is said as %q", f.Commands, f.Why, why)
		}
	}
	// the ones left are found still, and the next sync leaves the files
	// as they are: the second twin isn't taken out
	ok(t)(Sync())
	if got := read(t, settings); got != mine {
		t.Errorf("the sync after changed Claude's file:\n%s", got)
	}
	left := foundHooks(t)
	if len(left) != 3 || foundBy(left, "claude", "twin") == nil || foundBy(left, "claude", "a\nb") == nil || foundBy(left, "claude", "(prompt)") == nil {
		t.Errorf("found after: %+v", left)
	}
	// a key the file no longer has is said as gone, and none brought in
	// at all is an error
	if _, err := ImportSomeHooks([]string{"0000000000000000", twin2}); err == nil {
		t.Errorf("nothing brought in, and no error")
	}
	if _, err := ImportSomeHooks(nil); err == nil {
		t.Errorf("no keys, and no error")
	}
}

// Two copies of one entry in an agent's file are the user's two: brought
// in, both or one after the other, neither is taken out of the file by the
// write after. Before, each became a record of the one library hook, and
// the sync kept one and took the other out.
func TestFoundHookTwinsStayInTheFile(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	mine := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"twin"}]},{"hooks":[{"type":"command","command":"twin"}]}]}}`
	write(t, settings, mine)
	fs := foundHooks(t)
	if len(fs) != 2 {
		t.Fatalf("found: %+v", fs)
	}
	// both at once: all or none, and the second can't be
	if _, err := ImportHooks([]string{fs[0].Key, fs[1].Key}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("both twins brought in: %v", err)
	}
	Sync()
	if got := read(t, settings); got != mine {
		t.Fatalf("claude's file after both twins:\n%s", got)
	}
	// one, then the other
	first := fs[0]
	if first.Hook == nil {
		first = fs[1]
	}
	ok(t)(ImportHooks([]string{first.Key}))
	for _, f := range foundHooks(t) {
		if f.Hook != nil || f.Why != "twice" {
			t.Errorf("the twin left: %+v", f)
		}
		if _, err := ImportHooks([]string{f.Key}); err == nil {
			t.Errorf("the twin left was brought in")
		}
	}
	Sync()
	if s := hooksOf(t, settings, "Stop"); len(s) != 2 {
		t.Errorf("claude Stop after: %v", s)
	}
}

// User edits it, then sync: a hook brought in that the user changes in
// their own file is theirs from then on. The sync leaves their entry as
// they wrote it, byte for byte, and lists it as found again.
func TestFoundHookEditedThenSync(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	write(t, settings, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`)
	ok(t)(ImportSomeHooks([]string{foundBy(foundHooks(t), "claude", "say done").Key}))
	edited := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say all done","timeout":9}]}]}}`
	write(t, settings, edited)
	ok(t)(Sync())
	if got := read(t, settings); !strings.Contains(got, `{"type":"command","command":"say all done","timeout":9}`) {
		t.Errorf("the user's edit went:\n%s", got)
	}
	if f := foundBy(foundHooks(t), "claude", "say all done"); f == nil || f.Timeout != 9 {
		t.Errorf("the edited entry isn't found as the user's: %+v", foundHooks(t))
	}
}
