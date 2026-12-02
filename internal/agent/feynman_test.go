package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
)

// Feynman (Companion-Inc/feynman, Musikrv77852 on X) is Pi in
// ~/.feynman/agent: a model through magpie sets settings.json's
// defaultProvider/defaultModel and magpie's provider in models.json there,
// beside the user's own and Feynman's own keys. Its requests say
// pi/<version>, so the provider's key names it; Disconnect puts both files
// back byte for byte.
func TestFeynman(t *testing.T) {
	home := syncHome(t)
	var a *Agent
	for _, x := range All() {
		if x.ID == "feynman" {
			a = x
		}
	}
	if a == nil {
		t.Fatal("no feynman in All()")
	}
	dir := filepath.Join(home, ".feynman", "agent")
	settings, models := filepath.Join(dir, "settings.json"), filepath.Join(dir, "models.json")
	if a.Name != "Feynman" || a.Icon != "feynman" || a.Bin != "feynman" || a.Dir != dir || a.Path != settings || a.Detected() {
		t.Fatalf("%+v", a)
	}
	// as `feynman setup` and ensureFeynmanSettings leave them, with its
	// memory beside them
	userSettings := "{\n  \"defaultProvider\": \"deepseek\",\n  \"defaultModel\": \"deepseek-v4-flash\",\n  \"defaultThinkingLevel\": \"medium\",\n  \"theme\": \"feynman\",\n  \"quietStartup\": true,\n  \"packages\": [\"npm:pi-subagents\"],\n  \"subagents\": {\"agentExcludeDirs\": [\"~/.agents\"]}\n}\n"
	userModels := "{\n  \"providers\": {\n    \"deepseek\": {\n      \"baseUrl\": \"https://api.deepseek.com/v1\",\n      \"api\": \"openai-completions\",\n      \"apiKey\": \"DEEPSEEK_API_KEY\",\n      \"models\": [{\"id\": \"deepseek-v4-flash\"}]\n    }\n  }\n}\n"
	memory := "# notes\n"
	writeFile(t, settings, userSettings)
	writeFile(t, models, userModels)
	writeFile(t, filepath.Join(home, ".feynman", "memory", "MEMORY.md"), memory)
	if !a.Detected() || a.Field("model").Get() != "deepseek/deepseek-v4-flash" {
		t.Fatalf("detected %v, model %q", a.Detected(), a.Field("model").Get())
	}

	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"defaultProvider": "magpie", "defaultModel": "relay/glm-4.6", "theme": "feynman"} {
		if v, _ := edit.GetJSON(settings, k); v != want {
			t.Fatalf("%s = %q:\n%s", k, v, readFile(settings))
		}
	}
	var file struct {
		Providers map[string]map[string]any `json:"providers"`
	}
	if err := json.Unmarshal([]byte(readFile(models)), &file); err != nil {
		t.Fatal(err)
	}
	if theirs := file.Providers["deepseek"]; theirs == nil || theirs["apiKey"] != "DEEPSEEK_API_KEY" {
		t.Fatalf("their provider:\n%s", readFile(models))
	}
	got := file.Providers["magpie"]
	want := magpieProviderJSON("pi").(map[string]any)
	want["apiKey"] = gateway.TokenFor("feynman")
	wb, _ := json.Marshal(want)
	if b, _ := json.Marshal(got); string(b) != string(wb) || got["apiKey"] != "magpie-feynman" {
		t.Fatalf("not Pi's block with Feynman's key:\n got %s\nwant %s", b, wb)
	}
	if c := a.Check(); c != "" {
		t.Fatal(c)
	}
	edit.SetJSON(models, edit.KV{Path: "providers.magpie.apiKey", Value: gateway.Token})
	if a.Check() == "" {
		t.Fatal("the shared key reads as Feynman's")
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if k, _ := edit.GetJSON(models, "providers.magpie.apiKey"); k != "magpie-feynman" || a.Check() != "" {
		t.Fatalf("sync left %q: %s", k, a.Check())
	}
	for _, other := range []string{".pi", ".omo", ".prime", ".mu"} {
		if _, err := os.Stat(filepath.Join(home, other)); !os.IsNotExist(err) {
			t.Fatalf("~/%s was touched: %v", other, err)
		}
	}
	if usage.AgentOf("feynman") != "feynman" {
		t.Fatalf("usage: %q", usage.AgentOf("feynman"))
	}

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.Wired() {
		t.Fatal("still connected")
	}
	if b := readFile(settings); b != userSettings {
		t.Fatalf("settings.json not as it was:\n%s", b)
	}
	if b := readFile(models); b != userModels {
		t.Fatalf("models.json not as it was:\n%s", b)
	}
	if b := readFile(filepath.Join(home, ".feynman", "memory", "MEMORY.md")); b != memory {
		t.Fatalf("its memory changed:\n%s", b)
	}
}

// Feynman's agent folder is found as getFeynmanAgentDir finds it:
// agent/ in .feynman under $FEYNMAN_HOME ("~" for home), else under home.
// Pi's own PI_CODING_AGENT_DIR doesn't move it: Feynman sets that itself
// for the Pi it starts. A distro's is at ~/.feynman/agent whatever this
// machine's says.
func TestFeynmanDir(t *testing.T) {
	home := syncHome(t)
	def := filepath.Join(home, ".feynman", "agent")
	if a := feynman(home); a.Dir != def {
		t.Fatalf("default %s", a.Dir)
	}
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, "pi-elsewhere"))
	if a := feynman(home); a.Dir != def {
		t.Fatalf("PI_CODING_AGENT_DIR moved it: %s", a.Dir)
	}
	t.Setenv("PI_CODING_AGENT_DIR", "")

	own := filepath.Join(home, "research")
	t.Setenv("FEYNMAN_HOME", own)
	if a := feynman(home); a.Dir != filepath.Join(own, ".feynman", "agent") || a.Path != filepath.Join(own, ".feynman", "agent", "settings.json") {
		t.Fatalf("FEYNMAN_HOME: %s", a.Dir)
	}
	t.Setenv("FEYNMAN_HOME", "~/r")
	if a := feynman(home); a.Dir != filepath.Join(home, "r", ".feynman", "agent") {
		t.Errorf("FEYNMAN_HOME=~/r: %s", a.Dir)
	}
	t.Setenv("FEYNMAN_HOME", "~")
	if a := feynman(home); a.Dir != def {
		t.Errorf("FEYNMAN_HOME=~: %s", a.Dir)
	}
	t.Setenv("FEYNMAN_HOME", "rel/dir")
	if a := feynman(home); a.Dir != def {
		t.Errorf("relative: %s", a.Dir)
	}

	t.Setenv("FEYNMAN_HOME", own)
	root := t.TempDir()
	d := distro{Name: "Ubuntu", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.feynman/agent": true}, Mirrored: true, Running: true}
	k := wslKindOf("feynman")
	if k.bin != "feynman" {
		t.Fatalf("a distro's Feynman command: %q", k.bin)
	}
	a := wslAgent(k, d)
	if a.ID != "feynman@wsl:Ubuntu" || a.Name != "Feynman · WSL Ubuntu" || a.Dir != filepath.Join(root, "home", "me", ".feynman", "agent") {
		t.Fatalf("%+v", a)
	}
}
