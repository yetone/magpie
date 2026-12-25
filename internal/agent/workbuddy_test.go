package agent

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func TestWorkBuddy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".workbuddy", "models.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	// WorkBuddy's own local model, which stays
	os.WriteFile(path, []byte(`[{"id":"qwen-local","local":true,"url":"http://127.0.0.1:8080/v1/chat/completions"}]`), 0o600)
	read := func() []map[string]any {
		var ms []map[string]any
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &ms); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return ms
	}

	// found by its folder, as off a Mac (TestWorkBuddyOnMacIsItsApp)
	notOnMac(t)
	a := workbuddy(home)
	if !a.Detected() {
		t.Fatal("not detected")
	}
	f := a.Field("provider")
	if f.Get() != "" {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set("magpie"); err != nil {
		t.Fatal(err)
	}
	ms := read()
	if len(ms) != 2 || ms[0]["id"] != "qwen-local" || ms[0]["local"] != true {
		t.Fatalf("models: %v", ms)
	}
	pro := ms[1]
	if pro["id"] != "deepseek/pro" || pro["vendor"] != "magpie" || pro["apiKey"] != "magpie-workbuddy" ||
		pro["url"] != gatewayV1()+"/chat/completions" || pro["supportsToolCall"] != true || pro["maxInputTokens"] == nil {
		t.Fatalf("magpie model: %v", pro)
	}
	if f.Get() != "magpie" {
		t.Fatalf("get: %q", f.Get())
	}

	// turned off in WorkBuddy, it stays off through a sync
	ms[1]["disabled"] = true
	b, _ := json.Marshal(ms)
	os.WriteFile(path, b, 0o600)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if ms = read(); len(ms) != 2 || ms[1]["disabled"] != true {
		t.Fatalf("after sync: %v", ms)
	}

	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if ms = read(); len(ms) != 1 || ms[0]["id"] != "qwen-local" {
		t.Fatalf("after off: %v", ms)
	}
	if f.Get() != "" {
		t.Fatalf("get: %q", f.Get())
	}
	// off, a sync leaves it off
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if len(read()) != 1 {
		t.Fatal("sync put magpie back")
	}

	// the CLI's object form, with a list of the models to show
	os.WriteFile(path, []byte(`{"models":[{"id":"mine","url":"https://x/v1/chat/completions"}],"availableModels":["mine"],"other":1}`), 0o600)
	if err := f.Set("magpie"); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Models    []map[string]any `json:"models"`
		Available []string         `json:"availableModels"`
		Other     int              `json:"other"`
	}
	b, _ = os.ReadFile(path)
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Models) != 2 || doc.Other != 1 || len(doc.Available) != 2 || doc.Available[1] != "deepseek/pro" {
		t.Fatalf("object form: %s", b)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	doc.Available = nil
	json.Unmarshal(b, &doc)
	if len(doc.Models) != 1 || len(doc.Available) != 1 {
		t.Fatalf("object form off: %s", b)
	}
}

func TestWorkBuddyEfforts(t *testing.T) {
	e := buddyModel("workbuddy", "x/y", "Y", 0, 500000, true, []string{"none", "low", "high"})
	r, _ := e["reasoning"].(map[string]any)
	if e["maxInputTokens"] != 200000 || e["maxOutputTokens"] != 500000 || e["supportsReasoning"] != true ||
		r["canDisableThinking"] != true || r["defaultEffort"] != "high" || len(r["supportedEfforts"].([]string)) != 2 {
		t.Fatalf("%v", e)
	}
	if e := buddyModel("workbuddy", "x/z", "Z", 1000, 0, false, nil); e["reasoning"] != nil || e["supportsReasoning"] != false || e["maxOutputTokens"] != nil {
		t.Fatalf("%v", e)
	}
}

// A model with more than 200K of context gets WorkBuddy's context menu,
// set to its whole window (xiao9could on X: no context button for Opus).
func TestWorkBuddyContextChoice(t *testing.T) {
	e := buddyModel("workbuddy", "claude/claude-opus-5-5", "Opus", 1000000, 128000, true, nil)
	cw, _ := e["contextWindow"].(map[string]any)
	if l, _ := cw["supportedLengths"].([]int); len(l) != 2 || l[0] != 200000 || l[1] != 1000000 || cw["defaultLength"] != 1000000 || e["maxInputTokens"] != 1000000 {
		t.Fatalf("%v", e)
	}
	for _, c := range []int{0, 128000, 200000} {
		if e := buddyModel("workbuddy", "x/y", "Y", c, 0, false, nil); e["contextWindow"] != nil {
			t.Fatalf("%d: %v", c, e)
		}
	}
}

// WorkBuddy pointed at a magpie on another machine stays there through a
// sync, with that magpie's key (悠悠哥 on Discord: models moved to the
// magpie on a NAS were put back on this machine's), while one on this
// machine's loopback follows the gateway.
func TestWorkBuddyKeepsRemoteAddress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".workbuddy", "models.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	a := workbuddy(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	read := func() []map[string]any {
		t.Helper()
		var ms []map[string]any
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &ms); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return ms
	}
	point := func(url, key string) {
		t.Helper()
		ms := read()
		for _, m := range ms {
			m["url"], m["apiKey"] = url, key
		}
		b, _ := json.Marshal(ms)
		os.WriteFile(path, b, 0o600)
	}

	const nas = "http://192.168.1.20:3425/v1/chat/completions"
	point(nas, "nas-key")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	ms := read()
	if len(ms) != 2 {
		t.Fatalf("models: %v", ms)
	}
	for _, m := range ms {
		if m["url"] != nas || m["apiKey"] != "nas-key" {
			t.Fatalf("NAS address not kept: %v", m)
		}
	}

	// an address on this machine is magpie's own and follows the gateway
	point("http://localhost:9999/v1/chat/completions", "old")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	for _, m := range read() {
		if m["url"] != gatewayV1()+"/chat/completions" || m["apiKey"] != "magpie-workbuddy" {
			t.Fatalf("local address not followed: %v", m)
		}
	}
}

// WorkBuddy AI, the international build, reads ~/.workbuddy-ai/models.json
// (its product.json's dataFolderName), not ~/.workbuddy's (#1494, ysicing):
// magpie's models go there, as a bare list, under its own key, and the
// China build's file is left as it was.
func TestWorkBuddyAIWritesItsOwnFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	cn := filepath.Join(home, ".workbuddy", "models.json")
	os.MkdirAll(filepath.Dir(cn), 0o755)
	os.WriteFile(cn, []byte(`[{"id":"qwen-local","local":true}]`), 0o600)
	// a folder WorkBuddy has started in, with no models.json: argv.json
	// and device-id are among what the China build keeps in ~/.workbuddy
	intl := filepath.Join(home, ".workbuddy-ai", "models.json")
	os.MkdirAll(filepath.Join(home, ".workbuddy-ai", "logs"), 0o755)
	os.WriteFile(filepath.Join(home, ".workbuddy-ai", "argv.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(home, ".workbuddy-ai", "device-id"), []byte("d"), 0o644)

	notOnMac(t)
	a := workbuddyAI(home)
	if a.ID != "workbuddy-ai" || a.Path != intl {
		t.Fatalf("agent: %s at %s", a.ID, a.Path)
	}
	if !a.Detected() {
		t.Fatal("not detected")
	}
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	var ms []map[string]any
	b, _ := os.ReadFile(intl)
	if err := json.Unmarshal(b, &ms); err != nil {
		t.Fatalf("not a bare list: %v\n%s", err, b)
	}
	if len(ms) != 1 || ms[0]["id"] != "deepseek/pro" || ms[0]["apiKey"] != "magpie-workbuddy-ai" {
		t.Fatalf("models: %v", ms)
	}
	if got := a.Field("provider").Get(); got != "magpie" {
		t.Fatalf("get: %q", got)
	}
	if b, _ := os.ReadFile(cn); string(b) != `[{"id":"qwen-local","local":true}]` {
		t.Fatalf("China build's file changed: %s", b)
	}
	if workbuddy(home).Field("provider").Get() != "" {
		t.Fatal("WorkBuddy (China) reads as wired")
	}
	// WORKBUDDY_CONFIG_DIR is the China build's; the international one
	// keeps its own folder
	t.Setenv("WORKBUDDY_CONFIG_DIR", filepath.Join(home, "elsewhere"))
	if workbuddyAI(home).Path != intl {
		t.Fatal("WorkBuddy AI followed WORKBUDDY_CONFIG_DIR")
	}
}

// WorkBuddy shows a custom model as "name:id" whenever the two differ, so
// with the provider left out of the names, the name is the id too, and
// what was set on a model in WorkBuddy stays across the change of its id
// (elis_pina on X: "GLM-5.3:workbuddy/glm-5.3"). CodeBuddy Code, whose
// settings.json names a model by its catalog id, keeps it.
func TestWorkBuddyNamesAreIDsWithoutProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".workbuddy", "models.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"models":[],"availableModels":["x"]}`), 0o600)
	type doc struct {
		Models    []map[string]any `json:"models"`
		Available []string         `json:"availableModels"`
	}
	read := func() doc {
		var d doc
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return d
	}
	write := func(d doc) {
		b, _ := json.Marshal(d)
		os.WriteFile(path, b, 0o600)
	}
	byName := func(d doc, name string) map[string]any {
		for _, m := range d.Models {
			if m["name"] == name {
				return m
			}
		}
		t.Fatalf("no %q in %v", name, d.Models)
		return nil
	}
	notOnMac(t)
	a := workbuddy(home)
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	labels := listLabels("workbuddy")
	pro := labels["deepseek/pro"]
	d := read()
	if m := byName(d, pro); m["id"] != "deepseek/pro" {
		t.Fatalf("with the provider in the names: %v", m)
	}
	byName(d, pro)["disabled"] = true
	write(d)

	for _, mode := range []string{provider.SuffixOff, provider.SuffixOwn} {
		if err := provider.SetAgentSuffix("workbuddy", mode); err != nil {
			t.Fatal(err)
		}
		plain := listLabels("workbuddy")["deepseek/pro"]
		// Own leaves the provider after a name the user did not give
		if plain == "" || mode == provider.SuffixOff && plain == pro {
			t.Fatalf("%s: name %q", mode, plain)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		d = read()
		m := byName(d, plain)
		if m["id"] != plain || m["disabled"] != true {
			t.Fatalf("%s: %v", mode, m)
		}
		if !slices.Contains(d.Available, plain) || slices.Contains(d.Available, "deepseek/pro") {
			t.Fatalf("%s: available %v", mode, d.Available)
		}
		// the gateway takes the name back to the model
		if id, ok := provider.AgentNamed("workbuddy", plain); !ok || id != "deepseek/pro" {
			t.Fatalf("%s: AgentNamed(%q) = %q, %v", mode, plain, id, ok)
		}
		if len(d.Models) != 2 {
			t.Fatalf("%s: %v", mode, d.Models)
		}
	}
	// WorkBuddy AI, the same app, the same
	if err := provider.SetAgentSuffix("workbuddy-ai", provider.SuffixOff); err != nil {
		t.Fatal(err)
	}
	ai := filepath.Join(home, "workbuddy-ai-models.json")
	if err := buddyWrite(ai, "workbuddy-ai", true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ai); strings.Contains(string(b), `"id": "deepseek/pro"`) {
		t.Fatalf("workbuddy-ai: %s", b)
	}
	// CodeBuddy Code's ids stay the catalog's under its own Off
	if err := provider.SetAgentSuffix("codebuddy", provider.SuffixOff); err != nil {
		t.Fatal(err)
	}
	cb := filepath.Join(home, "codebuddy-models.json")
	if err := buddyWrite(cb, "codebuddy", true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(cb)
	if !strings.Contains(string(b), `"id": "deepseek/pro"`) {
		t.Fatalf("codebuddy: %s", b)
	}

	// back on, the catalog ids, and still off in WorkBuddy
	if err := provider.SetAgentSuffix("workbuddy", provider.SuffixOn); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	d = read()
	if m := byName(d, pro); m["id"] != "deepseek/pro" || m["disabled"] != true || len(d.Models) != 2 {
		t.Fatalf("on again: %v", d.Models)
	}
	if _, ok := provider.AgentNamed("workbuddy", "nothing"); ok {
		t.Fatal("a name no model has")
	}
}

// A conversation in WorkBuddy goes on asking for its model by the id it had
// when it began. With the provider left out of the names, or after the ones
// the user didn't give, that id is the model's name, and a name a
// subscription's display name was in (VIDDsys39 on X) is one it was given:
// setting, changing and clearing the display name each leave every id given
// before reaching its model, and what was set on the model in WorkBuddy in
// place. Where the names carry the provider, and in every other agent, the
// ids are the catalog's and don't change at all.
func TestModelIDsKeptThroughDisplayNames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	os.MkdirAll(filepath.Join(home, ".config", "github-copilot"), 0o755)
	os.WriteFile(filepath.Join(home, ".config", "github-copilot", "apps.json"), []byte(`{"github.com:Iv1.x":{"user":"octocat","oauth_token":"gho_x"}}`), 0o600)
	if err := catalog.SaveLive("copilot", "https://api.githubcopilot.com", []catalog.Model{{ID: "gpt-5.5", Name: "GPT-5.5"}, {ID: "gpt-5.4", Name: "GPT-5.4"}}); err != nil {
		t.Fatal(err)
	}
	const ref = "copilot/gpt-5.5"
	path := filepath.Join(home, ".workbuddy", "models.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"models":[]}`), 0o600)
	notOnMac(t)
	a := workbuddy(home)
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	type doc struct {
		Models []map[string]any `json:"models"`
	}
	read := func() (d doc) {
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return d
	}
	ids := func(agent string) (out []string) {
		for _, m := range buildModels(agent) {
			out = append(out, m.ID)
		}
		return out
	}
	others := []string{"codex", "opencode", "pi", "claude", "codebuddy"}
	was := map[string][]string{}
	for _, o := range others {
		if was[o] = ids(o); !slices.Contains(was[o], ref) {
			t.Fatalf("%s isn't given %s: %v", o, ref, was[o])
		}
	}
	call := func(name string) {
		t.Helper()
		p, err := provider.Find("copilot")
		if err != nil {
			t.Fatal(err)
		}
		in := *p
		in.DisplayName = name
		if err := provider.Save(in); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{provider.SuffixOn, provider.SuffixOff, provider.SuffixOwn, provider.SuffixFirst, provider.SuffixID} {
		t.Run(cmp.Or(mode, "on"), func(t *testing.T) {
			if err := provider.SetAgentSuffix("workbuddy", mode); err != nil {
				t.Fatal(err)
			}
			call("")
			// one model switched off in WorkBuddy, by its id then
			d, off := read(), 0
			for _, m := range d.Models {
				delete(m, "disabled")
				if n, _ := m["name"].(string); n == listLabels("workbuddy")[ref] {
					m["disabled"] = true
					off++
				}
			}
			if off != 1 {
				t.Fatalf("%d models are %s: %v", off, ref, d.Models)
			}
			b, _ := json.Marshal(d)
			os.WriteFile(path, b, 0o600)

			given := map[string]string{} // each id it was given, and after which name
			for _, name := range []string{"", "QzA", "QzB", ""} {
				call(name)
				label := listLabels("workbuddy")[ref]
				// a mode with the provider in the names shows the name
				if carries := mode != provider.SuffixOff && mode != provider.SuffixID; name != "" && carries != strings.Contains(label, name) {
					t.Fatalf("named %q, WorkBuddy shows %q", name, label)
				}
				d := read()
				if len(d.Models) != 2 {
					t.Fatalf("named %q: %v", name, d.Models)
				}
				for _, m := range d.Models {
					if m["name"] == label {
						if m["disabled"] != true {
							t.Errorf("named %q: switched on again: %v", name, m)
						}
						given[m["id"].(string)] = name
					}
				}
				for id, under := range given {
					if to, ok := provider.AgentNamed("workbuddy", id); id != ref && (!ok || to != ref) {
						t.Errorf("named %q: the id %q it had as %q reaches %q, %v", name, id, under, to, ok)
					}
				}
				for _, o := range others {
					if got := ids(o); !slices.Equal(got, was[o]) {
						t.Errorf("named %q: %s's ids are %v, were %v", name, o, got, was[o])
					}
				}
			}
			// three names were ids where the name is the id and has the
			// provider in it, else the one all along
			if want := map[bool]int{true: 3, false: 1}[mode == provider.SuffixOwn]; len(given) != want {
				t.Errorf("ids given: %v", given)
			}
		})
	}
}
