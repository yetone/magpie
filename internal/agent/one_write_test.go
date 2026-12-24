package agent

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// severalWrites are the agents whose change is still several writes of one
// file (#11288). An agent comes off this list when its change is made one
// with edit.Once, and none goes on it without a reason why the file in
// between does no harm.
var severalWrites = []string{
	// magpie's provider goes in before the default that names it, and the
	// default out before the provider: in between is a provider nobody uses.
	"bub",
	"deveco",
	"mimocode",
	"mothx",
	"omp",
	"opencode",
	// All of it goes in one write, and what is left empty by it in the next.
	"morph",
	"openmausbot",
	"paimon",
	// Each of T3 Code's instances is a whole of its own.
	"t3code",
	// Read as the app starts, not while it runs. Claude Desktop's switch to
	// magpie goes on after what it points at, and off before.
	"antigravity",
	"claude-desktop",
}

// ownConfigs are configs of the user's own, with a model of theirs, for
// the agents whose way back to it is written differently from the way back
// to nothing. The rest are tried from no file alone.
var ownConfigs = map[string]string{
	"muse": `{
  "schema_version": 1,
  "theme": "dark",
  "endpoint_transport": {"base_url": "https://llm.example/v1", "auth": "bearer"},
  "model": "muse-spark-1.1"
}
`,
	"qoder": `{
  "model": {"name": "own-1", "reasoningEffort": "high", "preferences": {"own-1": {"reasoning": {"effort": "high"}}}},
  "providers": {"mine": {"baseUrl": "https://llm.example/v1"}}
}
`,
	"hermes": "# mine\nmodel:\n  provider: mine\n  default: glm-4.6\nproviders:\n  mine:\n    base_url: https://llm.example/v1\nagent:\n  reasoning_effort: high\n",
	"zed": `{
  // mine
  "theme": "One Dark",
  "agent": {"default_model": {"provider": "zed.dev", "model": "claude-sonnet-4"}},
  "language_models": {"openai_compatible": {"mine": {"api_url": "https://llm.example/v1", "available_models": []}}}
}
`,
	"dsh":         dshOwnConfig,
	"dsh-desktop": dshOwnConfig,
	"ds-bot":      dshOwnConfig,
	"oi": `{
  "model": "mine/m",
  "providers": {"mine": {"base_url": "https://llm.example/v1"}}
}
`,
	"claude": `{
  "model": "opus[1m]",
  "effortLevel": "high",
  "autoCompactWindow": 400000,
  "permissions": {"allow": ["Bash(ls:*)"]},
  "env": {
    "ANTHROPIC_BASE_URL": "https://llm.example/anthropic",
    "ANTHROPIC_AUTH_TOKEN": "sk-mine",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "claude-haiku-4-5"
  }
}
`,
	"empryo": `{
  // mine
  "theme": "dark",
  "providers": [{"id": "mine", "name": "Mine", "baseURL": "https://llm.example/v1", "envVar": "MINE_KEY"}],
  "defaultModel": "mine/glm-4.6"
}
`,
	"grok-app": "[models]\ndefault = \"mine\"\n\n[model.mine]\nmodel = \"glm-4.6\"\nbase_url = \"https://llm.example/v1\"\nname = \"Mine\"\n\n[ui]\ntheme = \"dark\"\n",
	"jcode":    jcodeConfig,
	"kimi": `default_model = "kimi-code/kimi-for-coding"
default_thinking = true

[models."kimi-code/kimi-for-coding"]
provider = "managed:kimi-code"
model = "kimi-for-coding"
max_context_size = 262144

[providers."managed:kimi-code"]
type = "kimi"
base_url = "https://api.kimi.com/coding/v1"
api_key = ""

[loop_control]
max_steps_per_turn = 100
`,
	"openclaw": openClawConfig,
	"grok":     "# mine\n[ui]\ntheme = \"dark\"\n\n[model.my-own]\nmodel = \"x\"\nbase_url = \"https://x/v1\"\n\n[models]\ndefault = \"my-own\"\n",
	"kigi":     "# mine\n[model.my-own]\nmodel = \"k3\"\nbase_url = \"https://api.kimi.com/coding/v1\"\n\n[models]\ndefault = \"k3\"\n",
	"atomcode": `default_provider = "AtomGit-qwen3.8-27b"
default_model = "AtomGit-glm5.3-flash"

[provider_accounts.AtomGit]
provider = "openai"
base_url = "https://llm-api.atomgit.com/v1"

[models."AtomGit-glm5.3-flash"]
account = "AtomGit"
model = "glm5.3-flash"
context_window = 512000
`,
	"vibe":             vibeConfig,
	"minimax-code":     miniMaxConfig,
	"open-code-review": ocrOwnConfig,
	"nanobot": `{
  "agents": {"defaults": {"workspace": "~/.nanobot/workspace", "model": "relay/glm-4.6", "provider": "relay", "context_window_tokens": 65536, "modelPreset": "fast"}},
  "providers": {"relay": {"apiKey": "sk-relay", "apiBase": "https://relay.example/v1"}},
  "channels": {"telegram": {"enabled": true}}
}
`,
}

// dshOwnConfig is a profile's patch list of the user's own, and dshOwnFiles
// what else is in that dsh's home: a second profile, a pick saved by dsh
// 0.1.x, keys of the user's.
const dshOwnConfig = "# mine\n" +
	"- id: llm-pi-ai\n  name: \"@deepseek-ai/dsh-llm-pi-ai\"\n  config:\n    providers:\n      mine:\n        displayName: Mine\n        apiKeyEnv: MINE_API_KEY\n        api: openai-completions\n        baseURL: https://llm.example/v1\n        models:\n          - id: glm-4.6\n" +
	"- id: agent-default-model\n  config:\n    provider: mine\n    model: glm-4.6\n    reasoningEffort: high\n"

var dshOwnFiles = map[string]string{
	"profiles/headless/cordis.patch.yml": "# mine too\n- id: llm-deepseek\n  config:\n    apiKeyEnv: DEEPSEEK_API_KEY\n",
	"settings.yaml":                      "ui:\n  theme: dark\nagent-default-model:\n  provider: mine\n  model: glm-4.6\n",
	".credentials.yaml":                  "version: 1\nrefs:\n  MINE_API_KEY: sk-mine\n",
	".env":                               "MINE_API_KEY=sk-mine\n",
}

// Each change magpie makes for an agent is one write of each file it
// touches: connecting it, another model, another value of its other
// fields, magpie's list grown, a model of the user's own, and
// disconnecting. In between two writes the file is one nobody asked for,
// and an agent that saves its config as it runs (Droid) keeps it.
func TestEachChangeIsOneWrite(t *testing.T) {
	tried, still := 0, map[string]bool{}
	eachWired(t, func(t *testing.T, home string, a *Agent) {
		tried++
		// a write says the file's real path. A file taken away is counted
		// under the same one: a Mac's temp folder is behind a link, and
		// counted by its name there, one emptied and then removed was two
		// files changed once each
		real, err := filepath.EvalSymlinks(home)
		if err != nil {
			t.Fatal(err)
		}
		var more []string
		changes(t, a, func(name string, change func() error) error {
			had := agentFiles(t, home)
			n := map[string]int{}
			err := edit.Filtered(func(p string, data []byte) []byte {
				if cur, err := os.ReadFile(p); (err != nil || !bytes.Equal(cur, data)) && !magpieFile(p) {
					n[p]++
				}
				return data
			}, change)
			for p := range had {
				if _, err := os.Lstat(filepath.Join(home, p)); err != nil {
					n[filepath.Join(real, p)]++ // taken away
				}
			}
			for p, n := range n {
				if n > 1 {
					more = append(more, name+": "+filepath.Base(p)+" changed "+strings.Repeat("|", n))
				}
			}
			for _, where := range draftNamed(t, home) {
				t.Errorf("%s: %s names a file that was only in memory (place.real)", name, where)
			}
			return err
		})
		if len(more) == 0 {
			return
		}
		if slices.Contains(severalWrites, a.ID) {
			still[a.ID] = true
			return
		}
		t.Errorf("one change in several writes (put them in edit.Once):\n%s", strings.Join(more, "\n"))
	})
	for _, id := range severalWrites {
		if !still[id] {
			t.Errorf("%s makes each change in one write now: take it off severalWrites", id)
		}
	}
	if tried < 60 {
		t.Errorf("only %d agents and configs tried", tried)
	}
}

// eachWired runs fn as a subtest for each agent magpie wires in its own
// files, in a sandbox of its own: with no file there, and with the user's
// own where ownConfigs has one.
func eachWired(t *testing.T, fn func(t *testing.T, home string, a *Agent)) {
	var ids []string
	func() {
		codexHome(t, "", "")
		for _, a := range All() {
			if a.Launch == nil && a.Native == nil && a.WSL == "" && len(a.Fields) > 0 {
				ids = append(ids, a.ID)
			}
		}
	}()
	for id := range ownConfigs {
		if !slices.Contains(ids, id) {
			t.Errorf("no agent %q", id)
		}
	}
	for _, id := range ids {
		for _, had := range []string{"none", "own"} {
			own, ok := ownConfigs[id]
			if id == "penguin" {
				own, ok = penguinFixture(t), true
			}
			if had == "own" && !ok {
				continue
			}
			t.Run(id+"/"+had, func(t *testing.T) {
				home, _ := codexHome(t, "", "")
				managed := claudeManaged
				claudeManaged = func() string { return filepath.Join(home, "managed-settings.json") }
				t.Cleanup(func() { claudeManaged = managed })
				startAlma(t)
				startShelley(t)
				if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
					t.Fatal(err)
				}
				a, err := Find(id)
				if err != nil {
					t.Fatal(err)
				}
				if had == "own" {
					if err := os.MkdirAll(filepath.Dir(a.Path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(a.Path, []byte(own), 0o644); err != nil {
						t.Fatal(err)
					}
					if own == dshOwnConfig {
						dir := filepath.Dir(filepath.Dir(filepath.Dir(a.Path)))
						for p, s := range dshOwnFiles {
							writeFile(t, filepath.Join(dir, filepath.FromSlash(p)), s)
						}
					}
				}
				fn(t, home, a)
			})
		}
	}
}

// changes makes each kind of change to a through do, in the order a user
// would: connect, another model, its other fields (each put back after, as
// Disconnect takes each one it finds set in a step of its own), a sync with
// a longer list, a model of its own, connect again, disconnect.
func changes(t *testing.T, a *Agent, do func(name string, change func() error) error) {
	t.Helper()
	if err := do("connect", a.Connect); err != nil {
		t.Skip("can't be connected here:", err)
	}
	if !a.Wired() {
		t.Skip("not wired by Connect here")
	}
	made := func(name string, change func() error) {
		t.Helper()
		if err := do(name, change); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	pick := func(is func(Option) bool) {
		t.Helper()
		vals := a.Values()
		f, opts := a.pickField(vals, func(o Option) bool { return o.Ref != "" })
		if f == nil {
			return
		}
		i := slices.IndexFunc(opts, func(o Option) bool { return o.Value != "" && o.Value != vals[f.Key] && is(o) })
		if i >= 0 {
			made("model "+opts[i].Value, func() error { return a.Apply(f.Key, opts[i].Value) })
		}
	}
	pick(func(o Option) bool { return o.Ref != "" })
	vals := a.Values()
	model, _ := a.pickField(vals, func(o Option) bool { return o.Ref != "" })
	for i := range a.Fields {
		f := &a.Fields[i]
		if f == model || f.Options == nil {
			continue
		}
		was, tried := f.Get(), 0
		for _, o := range f.Options(vals) {
			if o.Value == f.Get() || tried == 3 {
				continue
			}
			tried++
			// a value refused for this model writes nothing
			_ = do(f.Key+" "+o.Value, func() error { return a.Apply(f.Key, o.Value) })
		}
		if f.Get() != was {
			_ = do(f.Key+" back to "+orDefault(was), func() error { return f.Set(was) })
		}
	}
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2", "m3"}}); err != nil {
		t.Fatal(err)
	}
	if a.Sync != nil {
		made("a longer list", a.Sync)
	}
	pick(func(o Option) bool { return o.Ref == "" })
	made("connect again", a.Connect)
	made("disconnect", a.Disconnect)
}

// draftNamed are the files under home, magpie's own too, that name one a
// change only had in memory (edit.Once): what the stash keeps by a file's
// path, kept by that one's, is never found again.
func draftNamed(t *testing.T, home string) (in []string) {
	t.Helper()
	filepath.WalkDir(home, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("\x00once-")) || bytes.Contains(b, []byte(`\u0000once-`)) {
			in = append(in, p)
		}
		return nil
	})
	return in
}

// writeOrder is the files among names fn wrote, in turn.
func writeOrder(t *testing.T, fn func() error, names ...string) (order []string) {
	t.Helper()
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if n := filepath.Base(p); slices.Contains(names, n) {
			order = append(order, n)
		}
		return data
	}, fn); err != nil {
		t.Fatal(err)
	}
	return order
}

// Claude Code keeps settings.json itself (/model, /config). What it writes
// while magpie makes a change is kept, and the change made on it: the
// change is written as a whole, so an edit of its own no longer finds that
// write by reading the file again.
func TestClaudeWriteDuringAChangeIsKept(t *testing.T) {
	home := syncHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, "{\n  \"model\": \"opus\"\n}\n")
	exe, times := claudeStatusExe, 0
	t.Cleanup(func() { claudeStatusExe = exe })
	claudeStatusExe = func() string {
		if times++; times == 1 {
			writeFile(t, path, "{\n  \"model\": \"sonnet\",\n  \"theme\": \"dark\"\n}\n")
		}
		return "magpie"
	}
	if err := claude(home).Field("statusline").Set("on"); err != nil {
		t.Fatal(err)
	}
	if times != 2 {
		t.Errorf("the change was made %d times, want twice", times)
	}
	for _, k := range [][2]string{{"model", "sonnet"}, {"theme", "dark"}, {"statusLine.command", "magpie statusline"}} {
		if v, _ := edit.GetJSON(path, k[0]); v != k[1] {
			t.Errorf("%s = %q, want %q", k[0], v, k[1])
		}
	}
}

// Each change to a WSL distro's settings.json is one write too, whose agent
// is wrapped once more, Disconnect with it, which gives back what the user
// had there.
func TestWSLClaudeEachChangeIsOneWrite(t *testing.T) {
	root, home := claudeDistroHome(t, ownConfigs["claude"])
	saveDeepseek(t)
	d := distro{Name: "Debian", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.claude": true}, Gateway: "172.20.0.1", Running: true}
	path := filepath.Join(home, ".claude", "settings.json")
	made := map[string]bool{}
	changes(t, wslAgent(wslKindOf("claude"), d), func(name string, change func() error) error {
		n := 0
		err := edit.Filtered(func(p string, data []byte) []byte {
			if cur, _ := os.ReadFile(p); filepath.Base(p) == "settings.json" && !bytes.Equal(cur, data) && !magpieFile(p) {
				n++
			}
			return data
		}, change)
		if n > 1 {
			t.Errorf("%s: settings.json was written %d times, want once", name, n)
		}
		made[name] = n == 1
		return err
	})
	if !made["connect"] || !made["disconnect"] {
		t.Errorf("connect and disconnect wrote settings.json: %v, %v", made["connect"], made["disconnect"])
	}
	for _, k := range [][2]string{{"env.ANTHROPIC_BASE_URL", "https://llm.example/anthropic"},
		{"env.ANTHROPIC_AUTH_TOKEN", "sk-mine"}, {"env.ANTHROPIC_DEFAULT_HAIKU_MODEL", "claude-haiku-4-5"}} {
		if v, _ := edit.GetJSON(path, k[0]); v != k[1] {
			t.Errorf("%s = %q, want %q", k[0], v, k[1])
		}
	}
}

// A connect whose write fails leaves everything as it was: settings.json,
// no original in the stash as if magpie had taken its place, and
// .claude.json not marked as past its first run, which is written only
// once settings.json is.
func TestClaudeConnectFailsWhole(t *testing.T) {
	home := syncHome(t)
	path, global := filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".claude", ".claude.json")
	own := "{\n  \"model\": \"opus\",\n  \"env\": {\"ANTHROPIC_BASE_URL\": \"https://own.example\"}\n}\n"
	writeFile(t, path, own)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	stash(map[string]string{"another.agent": "kept"})
	a := claude(home)
	injected, err := failRestoreOnce(t, path, "ANTHROPIC_AUTH_TOKEN", a.Connect)
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; Connect said %v", injected, err)
	}
	if b, _ := os.ReadFile(path); string(b) != own {
		t.Errorf("settings.json is\n%s", b)
	}
	// but for what the row was on, which every agent's Connect notes first
	st := maps.Clone(stashShared())
	delete(st, "claude.connect.was")
	if !maps.Equal(st, map[string]string{"another.agent": "kept"}) {
		t.Errorf("the stash holds %v", st)
	}
	if b, err := os.ReadFile(global); err == nil {
		t.Errorf(".claude.json was written: %s", b)
	}

	var order []string
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if n := filepath.Base(p); n == "settings.json" || n == ".claude.json" {
			order = append(order, n)
		}
		return data
	}, a.Connect); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(order, []string{"settings.json", ".claude.json"}) {
		t.Errorf("connect wrote %v, want settings.json once and then .claude.json", order)
	}
	if st := stashShared(); st["claude.base_url"] != "https://own.example" {
		t.Errorf("the stash holds %v", st)
	}
}

// What a change does to the stash is seen by the change alone until its
// file is written: what it puts in is saved just before, what it takes out
// goes after, and a change that fails leaves it as it was, but for what
// another wrote there meanwhile.
func TestStashFollowsTheChange(t *testing.T) {
	home := syncHome(t)
	path := filepath.Join(home, "config.json")
	writeFile(t, path, "{}\n")
	before := map[string]string{"was": "1", "out": "1", "peeked": "1", "moved": "1"}
	stash(before)
	at := here(home)
	fail := errors.New("no")
	change := func(end error) error {
		return at.once(func(at place, files []string) error {
			file := files[0]
			at.stash(map[string]string{"new": "2", "was": "2"})
			at.forget("out")
			at.forgetValues(map[string]string{"peeked": "1", "moved": "0"})
			if got := at.peek("new", "was", "out", "peeked", "moved"); !maps.Equal(got, map[string]string{"new": "2", "was": "2", "moved": "1"}) {
				t.Errorf("the change reads %v", got)
			}
			if got := at.stashShared(); got["new"] != "2" || got["out"] != "" {
				t.Errorf("the change reads %v", got)
			}
			if got := stashShared(); !maps.Equal(got, before) {
				t.Errorf("the stash holds %v before the file is written", got)
			}
			if end != nil {
				return end
			}
			return edit.SetJSON(file, edit.KV{Path: "a", Value: "b"})
		}, path)
	}
	if err := change(fail); err != fail {
		t.Fatal(err)
	}
	if got := stashShared(); !maps.Equal(got, before) {
		t.Errorf("a failed change left %v", got)
	}
	// the write fails, the originals saved by then; another writes one of
	// them meanwhile
	injected, err := failRestoreOnce(t, path, `"b"`, func() error {
		return edit.Filtered(func(p string, data []byte) []byte {
			if filepath.Base(p) != "config.json" {
				return data
			}
			if got := stashShared(); got["new"] != "2" || got["was"] != "2" || got["out"] != "1" || got["peeked"] != "1" {
				t.Errorf("the stash holds %v as the file is written", got)
			}
			stash(map[string]string{"new": "3"})
			return data
		}, func() error { return change(nil) })
	})
	if !injected || err == nil {
		t.Fatal("the write didn't fail:", err)
	}
	before["new"] = "3"
	if got := stashShared(); !maps.Equal(got, before) {
		t.Errorf("a failed write left %v", got)
	}
	if err := change(nil); err != nil {
		t.Fatal(err)
	}
	if got := stashShared(); !maps.Equal(got, map[string]string{"new": "2", "was": "2", "moved": "1"}) {
		t.Errorf("the change left %v", got)
	}
}
