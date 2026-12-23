package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// severalWrites are the agents whose change is still several writes of one
// file, to be made one with edit.Once (#11288). An agent comes off this
// list with its fix, and none goes on it. Those marked so write the file
// magpie made for them emptied, and then take it away.
var severalWrites = []string{
	"ante",
	"antigravity",
	"bub",
	"cc-haha", // emptied, then removed
	"claude",
	"claude-desktop",
	"cline",
	"codex",
	"deveco",
	"ds-bot",
	"dsh",
	"dsh-desktop",
	"feynman", // emptied, then removed
	"gemini",
	"hermes",
	"mimocode",
	"miniq", // emptied, then removed
	"morph",
	"mothx",
	"mu",                // emptied, then removed
	"nextai-translator", // emptied, then removed
	"oi",
	"omo", // emptied, then removed
	"omp",
	"openchamber",
	"opencode",
	"openmausbot",
	"orca",
	"paimon",
	"penguin",     // emptied, then removed
	"pi",          // emptied, then removed
	"prime-agent", // emptied, then removed
	"qoder",
	"qoder-cn",
	"qwen",
	"raycast", // emptied, then removed
	"reasonix",
	"stepcode",
	"t3code",
	"tuanjie-cowork", // emptied, then removed
	"zed",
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
