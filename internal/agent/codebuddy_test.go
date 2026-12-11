package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func codebuddyHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEBUDDY_CONFIG_DIR", "")
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	return home
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	return m
}

// #980: CodeBuddy Code (the China edition's CLI too) uses magpie's models
// through ~/.codebuddy/models.json, its session model in settings.json, and
// the user's own models and settings stay as they were.
func TestCodeBuddyCode(t *testing.T) {
	home := codebuddyHome(t)
	dir := filepath.Join(home, ".codebuddy")
	models, settings := filepath.Join(dir, "models.json"), filepath.Join(dir, "settings.json")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(models, []byte(`{"models":[{"id":"my-model","name":"Mine","vendor":"OpenAI","url":"https://example.com/v1/chat/completions","apiKey":"sk-mine"}],"availableModels":["my-model"]}`), 0o600)
	os.WriteFile(settings, []byte(`{"model":"gpt-5","language":"中文","permissions":{"allow":["Bash(ls)"]}}`), 0o600)

	var a *Agent
	for _, x := range All() {
		if x.ID == "codebuddy" {
			a = x
		}
	}
	if a == nil {
		t.Fatal("no codebuddy agent")
	}
	if !a.Detected() {
		t.Fatal("not detected")
	}
	f := a.Field("model")
	if f.Get() != "gpt-5" {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	m := readJSON(t, models)
	ms, _ := m["models"].([]any)
	if len(ms) != 2 || ms[0].(map[string]any)["id"] != "my-model" || ms[0].(map[string]any)["apiKey"] != "sk-mine" {
		t.Fatalf("models: %v", m)
	}
	pro := ms[1].(map[string]any)
	if pro["id"] != "deepseek/pro" || pro["vendor"] != "magpie" || pro["apiKey"] != "magpie-codebuddy" ||
		pro["url"] != gatewayV1()+"/chat/completions" || pro["supportsToolCall"] != true {
		t.Fatalf("magpie model: %v", pro)
	}
	if av, _ := json.Marshal(m["availableModels"]); string(av) != `["my-model","deepseek/pro"]` {
		t.Fatalf("availableModels: %s", av)
	}
	s := readJSON(t, settings)
	if s["model"] != "deepseek/pro" || s["language"] != "中文" || s["permissions"] == nil {
		t.Fatalf("settings: %v", s)
	}
	if f.Get() != "magpie/deepseek/pro" {
		t.Fatalf("get: %q", f.Get())
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if ms, _ = readJSON(t, models)["models"].([]any); len(ms) != 2 {
		t.Fatalf("after sync: %v", ms)
	}

	// back to one of CodeBuddy's own: the model alone moves, magpie's stay
	// in /model beside it (joined)
	if err := f.Set("gpt-5"); err != nil {
		t.Fatal(err)
	}
	if ms, _ = readJSON(t, models)["models"].([]any); len(ms) != 2 {
		t.Fatalf("after own: %v", ms)
	}
	if s = readJSON(t, settings); s["model"] != "gpt-5" || s["language"] != "中文" {
		t.Fatalf("settings: %v", s)
	}
	// its default: CodeBuddy as installed, magpie's models out
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	m = readJSON(t, models)
	if ms, _ = m["models"].([]any); len(ms) != 1 || ms[0].(map[string]any)["id"] != "my-model" {
		t.Fatalf("after default: %v", m)
	}
	if av, _ := json.Marshal(m["availableModels"]); string(av) != `["my-model"]` {
		t.Fatalf("availableModels: %s", av)
	}
	if s = readJSON(t, settings); s["model"] != nil || s["language"] != "中文" {
		t.Fatalf("settings after default: %v", s)
	}
	// a sync leaves it off
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if ms, _ = readJSON(t, models)["models"].([]any); len(ms) != 1 {
		t.Fatalf("after sync off: %v", ms)
	}
}

// With no models.json, CodeBuddy Code's gets the {"models":[…]} its docs
// give; $CODEBUDDY_CONFIG_DIR is where it is.
func TestCodeBuddyCodeNewFile(t *testing.T) {
	codebuddyHome(t)
	dir := filepath.Join(t.TempDir(), "cb")
	t.Setenv("CODEBUDDY_CONFIG_DIR", dir)
	a := codebuddy(t.TempDir())
	if a.Path != filepath.Join(dir, "models.json") {
		t.Fatalf("path: %s", a.Path)
	}
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	m := readJSON(t, a.Path)
	if ms, _ := m["models"].([]any); len(ms) != 1 || ms[0].(map[string]any)["id"] != "deepseek/pro" {
		t.Fatalf("models: %v", m)
	}
	if s := readJSON(t, filepath.Join(dir, "settings.json")); s["model"] != "deepseek/pro" {
		t.Fatalf("settings: %v", s)
	}
}

// CodeBuddy CN 5.0.0's customModelsUserConfigPath takes models.json from
// WORKBUDDY_CONFIG_DIR before CODEBUDDY_CONFIG_DIR, then ~/.codebuddy
// (#9722, Erfan817); settings.json is CodeBuddy's own, in
// CODEBUDDY_CONFIG_DIR or ~/.codebuddy, never WorkBuddy's. magpie writes and
// reads the same files, keeping the user's own models and keys there.
func TestCodeBuddyConfigDirPrecedence(t *testing.T) {
	for _, c := range []struct {
		name                 string
		workbuddy, codebuddy bool
		blankWorkbuddy       bool
	}{
		{name: "workbuddy before codebuddy", workbuddy: true, codebuddy: true},
		{name: "workbuddy", workbuddy: true},
		{name: "codebuddy", codebuddy: true},
		{name: "default"},
		{name: "blank workbuddy falls back", codebuddy: true, blankWorkbuddy: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := codebuddyHome(t)
			wd, cd := t.TempDir(), t.TempDir()
			own := filepath.Join(home, ".codebuddy")
			if c.codebuddy {
				t.Setenv("CODEBUDDY_CONFIG_DIR", cd)
				own = cd
			}
			dir, writer := own, "codebuddy"
			if c.workbuddy {
				t.Setenv("WORKBUDDY_CONFIG_DIR", wd)
				dir, writer = wd, "workbuddy"
			} else if c.blankWorkbuddy {
				t.Setenv("WORKBUDDY_CONFIG_DIR", " \t ")
			}
			models, settings := filepath.Join(dir, "models.json"), filepath.Join(own, "settings.json")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(models, []byte(`{"models":[{"id":"my-model","name":"Mine","vendor":"OpenAI","url":"https://example.com/v1/chat/completions","apiKey":"sk-mine"}],"availableModels":["my-model"]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			a := codebuddy(home)
			if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
				t.Fatal(err)
			}
			if a.Path != models {
				_, err := os.Stat(a.Path)
				t.Fatalf("path: got %s, want %s; magpie's write exists at its path: %v", a.Path, models, err == nil)
			}
			m := readJSON(t, models)
			ms, _ := m["models"].([]any)
			if len(ms) != 2 || ms[0].(map[string]any)["id"] != "my-model" || ms[0].(map[string]any)["apiKey"] != "sk-mine" {
				t.Fatalf("models: %v", m)
			}
			if pro := ms[1].(map[string]any); pro["id"] != "deepseek/pro" || pro["vendor"] != "magpie" || pro["apiKey"] != agentKey(writer) {
				t.Fatalf("magpie model, want %s's key: %v", writer, pro)
			}
			if s := readJSON(t, settings); s["model"] != "deepseek/pro" {
				t.Fatalf("settings: %v", s)
			}
			if got := a.Field("model").Get(); got != "magpie/deepseek/pro" {
				t.Fatalf("model field: %q", got)
			}
			if _, err := os.Stat(filepath.Join(wd, "settings.json")); !os.IsNotExist(err) {
				t.Fatalf("WorkBuddy's settings.json written: %v", err)
			}
			if dir != filepath.Join(home, ".codebuddy") {
				if _, err := os.Stat(filepath.Join(home, ".codebuddy", "models.json")); !os.IsNotExist(err) {
					t.Fatalf("default config written: %v", err)
				}
			}
		})
	}
}

// With WORKBUDDY_CONFIG_DIR set, or CODEBUDDY_CONFIG_DIR at WorkBuddy's
// folder, CodeBuddy and WorkBuddy read one models.json (#9722). Each row's
// sync leaves the file as the other's left it: CodeBuddy writes it as
// WorkBuddy's row does, never its own key and list over WorkBuddy's, and
// its row says the two are on magpie together.
func TestCodeBuddySharesWorkBuddyModels(t *testing.T) {
	for _, name := range []string{"WORKBUDDY_CONFIG_DIR", "CODEBUDDY_CONFIG_DIR at ~/.workbuddy"} {
		t.Run(name, func(t *testing.T) {
			home := codebuddyHome(t)
			wd := filepath.Join(home, ".workbuddy")
			if name == "WORKBUDDY_CONFIG_DIR" {
				wd = t.TempDir()
				t.Setenv("WORKBUDDY_CONFIG_DIR", wd)
			} else {
				t.Setenv("CODEBUDDY_CONFIG_DIR", wd)
			}
			if err := os.MkdirAll(wd, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(wd, "models.json")
			if err := os.WriteFile(path, []byte(`[{"id":"my-model","name":"Mine","vendor":"OpenAI","url":"https://example.com/v1/chat/completions","apiKey":"sk-mine"}]`), 0o600); err != nil {
				t.Fatal(err)
			}
			wb, cb := workbuddy(home), codebuddy(home)
			if wb.Path != path || cb.Path != path {
				t.Fatalf("paths: WorkBuddy %s, CodeBuddy %s, want %s", wb.Path, cb.Path, path)
			}
			if err := wb.Field("provider").Set("magpie"); err != nil {
				t.Fatal(err)
			}
			was, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range []*Agent{cb, wb, cb} {
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
				if now, _ := os.ReadFile(path); string(now) != string(was) {
					t.Fatalf("%s's sync rewrote WorkBuddy's models.json:\n%s\nwas\n%s", a.Name, now, was)
				}
			}
			// picking one of magpie's models in CodeBuddy moves its own
			// settings.json only
			if err := cb.Field("model").Set("magpie/deepseek/pro"); err != nil {
				t.Fatal(err)
			}
			if now, _ := os.ReadFile(path); string(now) != string(was) {
				t.Fatalf("CodeBuddy's pick rewrote WorkBuddy's models.json:\n%s\nwas\n%s", now, was)
			}
			if got := cb.Field("model").Get(); got != "magpie/deepseek/pro" {
				t.Fatalf("model field: %q", got)
			}
			if n := cb.Notice(); !strings.Contains(n, noticeCodebuddyShared.String()) {
				t.Fatalf("notice: %q", n)
			}
		})
	}
}

// CyberCaius on Discord (CodeBuddy Code in WSL): a model picked with the
// CLI's /model left the row Not connected though it was. /model saves a
// model of models.json as "custom-local:<id>" (2.188.1, run in a sandbox
// HOME), which is still magpie's and shows as magpie's model; one of
// CodeBuddy's own leaves magpie's models in /model beside it, so the agent
// stays connected (joined, as dsh and Kimi Code are), and Disconnect then
// takes magpie's models out and leaves the user's pick. Here and in a WSL
// distro.
func TestCodeBuddyModelPickedInCLI(t *testing.T) {
	for _, wsl := range []bool{false, true} {
		home := codebuddyHome(t)
		a := codebuddy(home)
		dir := filepath.Join(home, ".codebuddy")
		if wsl {
			root := t.TempDir()
			dir = filepath.Join(root, "home", "me", ".codebuddy")
			os.MkdirAll(dir, 0o755)
			k := wslKindOf("codebuddy")
			_, has, versions := wslFinds(k)
			a = wslAgent(k, distro{Name: "Debian-Trixie", Root: root, Home: "/home/me", Has: has, Versions: versions,
				Gateway: "172.25.160.1", Running: true})
		}
		models, settings := filepath.Join(dir, "models.json"), filepath.Join(dir, "settings.json")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(settings, []byte(`{"model":"gpt-5","language":"中文"}`), 0o600)
		if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
			t.Fatal(err)
		}
		f := a.Field("model")
		if !a.Wired() || f.Get() != "magpie/deepseek/pro" {
			t.Fatalf("wsl %v: picked in magpie: wired %v, %q", wsl, a.Wired(), f.Get())
		}
		// /model in the CLI, onto magpie's model, as it saves it
		os.WriteFile(settings, []byte(`{"model":"custom-local:deepseek/pro","language":"中文"}`), 0o600)
		if !a.Wired() || f.Get() != "magpie/deepseek/pro" {
			t.Fatalf("wsl %v: /model on magpie's: wired %v, %q", wsl, a.Wired(), f.Get())
		}
		if d := a.Drift(); d != nil {
			t.Fatalf("wsl %v: drift %+v", wsl, d)
		}
		// /model onto one of CodeBuddy's own: connected still, on its own
		os.WriteFile(settings, []byte(`{"model":"glm-4.6","language":"中文"}`), 0o600)
		if !a.Wired() || a.Joined == nil || !a.Joined() || f.Get() != "glm-4.6" {
			t.Fatalf("wsl %v: /model on its own: wired %v, %q", wsl, a.Wired(), f.Get())
		}
		if d := a.Drift(); d != nil && d.Kind == "replaced" {
			t.Fatalf("wsl %v: a pick in the CLI read as changed outside magpie: %+v", wsl, d)
		}
		// a model of the user's own picked on the Agents page moves the
		// model alone, as /model does
		if err := a.Pick("model", "gpt-5"); err != nil {
			t.Fatal(err)
		}
		if !a.Wired() || !workbuddyWired(models) || readJSON(t, settings)["model"] != "gpt-5" {
			t.Fatalf("wsl %v: own picked in magpie: wired %v\n%s", wsl, a.Wired(), readFile(models))
		}
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if s := readJSON(t, settings); a.Wired() || workbuddyWired(models) || s["model"] != "gpt-5" || s["language"] != "中文" {
			t.Fatalf("wsl %v: disconnected: wired %v, settings %v\n%s", wsl, a.Wired(), s, readFile(models))
		}
	}
}
