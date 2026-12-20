package agent

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/plugin"
)

func TestReferralURL(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"https://code.claude.com", "https://code.claude.com/?utm_source=magpie&utm_medium=app&utm_campaign=agents"},
		{"https://openai.com/codex", "https://openai.com/codex?utm_source=magpie&utm_medium=app&utm_campaign=agents"},
		{"https://example.com/app?plan=pro", "https://example.com/app?plan=pro&utm_source=magpie&utm_medium=app&utm_campaign=agents"},
		{"https://example.com/app?utm_source=vendor#install", "https://example.com/app?utm_source=vendor&utm_medium=app&utm_campaign=agents#install"},
		{"https://example.com/docs#agents", "https://example.com/docs?utm_source=magpie&utm_medium=app&utm_campaign=agents#agents"},
		{"http://localhost:8080/agent", "http://localhost:8080/agent?utm_source=magpie&utm_medium=app&utm_campaign=agents"},
		{"", ""},
		{"   ", ""},
		{"javascript:alert(1)", ""},
		{"data:text/html,hi", ""},
		{"file:///etc/passwd", ""},
		{"not-a-url", ""},
		{"https://", ""},
	} {
		if got := ReferralURL(tc.in); got != tc.want {
			t.Errorf("ReferralURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEveryAgentHasAbout(t *testing.T) {
	h := t.TempDir()
	seen := map[string]bool{}
	for _, a := range onMachineAll(h, filepath.Join(h, ".config")) {
		if a.WSL != "" || a.Plugin != "" || strings.Contains(a.ID, "#") {
			continue
		}
		seen[a.ID] = true
		ab := a.About()
		if ab.Description == "" {
			t.Errorf("%s (%s): missing description in agentAbouts", a.ID, a.Name)
		}
		if !strings.HasPrefix(ab.Website, "https://") {
			t.Errorf("%s (%s): website %q must start with https://", a.ID, a.Name, ab.Website)
			continue
		}
		u, err := url.Parse(ab.Website)
		if err != nil || u.Host == "" {
			t.Errorf("%s (%s): invalid website %q", a.ID, a.Name, ab.Website)
			continue
		}
		q := u.Query()
		if q.Get("utm_source") != "magpie" || q.Get("utm_medium") != "app" || q.Get("utm_campaign") != "agents" {
			t.Errorf("%s (%s): website %q missing referral params", a.ID, a.Name, ab.Website)
		}
	}
	if len(seen) < 100 {
		t.Fatalf("expected >=100 built-in agents, saw %d", len(seen))
	}
	for id := range agentAbouts() {
		if !seen[id] {
			t.Errorf("agentAbouts has unused id %q not in onMachineAll", id)
		}
	}
	// WSL twins and extra profiles inherit their base agent's About.
	for _, id := range []string{"codex@wsl:Ubuntu", "claude#work", "omp#fast", "claude-desktop#magpie", "hermes#dev@wsl:Debian"} {
		ab := (&Agent{ID: id}).About()
		base := (&Agent{ID: aboutID(id)}).About()
		if ab.Website == "" || ab.Website != base.Website || ab.Description != base.Description {
			t.Errorf("%q About() = %+v, want %+v", id, ab, base)
		}
	}
}

func TestInstallsAndCatalogCarryAbout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	here := &Agent{ID: "codex", Name: "Codex", Path: filepath.Join(home, "codex.toml"), Dir: home}
	cliGone := &Agent{ID: "gemini", Name: "Gemini CLI", Icon: "gemini", Path: filepath.Join(home, "nope", "settings.json"), Bin: "gemini"}
	appGone := &Agent{ID: "zed", Name: "Zed", Icon: "zed", Path: filepath.Join(home, "nope", "zed.json")}
	wsl := &Agent{ID: "zed@wsl:Ubuntu", Name: "Zed", WSL: "Ubuntu", Path: filepath.Join(home, "nope", "w")}
	nested := &Agent{ID: "hermes#dev", Name: "Hermes (dev)", Nested: true, Path: filepath.Join(home, "nope", "n")}
	all := []*Agent{here, cliGone, appGone, wsl, nested}

	inst := installsOf(all, "darwin", "")
	if len(inst) != 1 || inst[0].ID != "gemini" {
		t.Fatalf("installsOf = %+v, want [gemini]", inst)
	}
	if !strings.Contains(inst[0].Website, "utm_source=magpie") || inst[0].Description == "" {
		t.Errorf("install missing about: %+v", inst[0])
	}

	cat := catalogOf(all, "darwin")
	if len(cat) != 1 || cat[0].ID != "zed" {
		t.Fatalf("catalogOf = %+v, want [zed]", cat)
	}
	if !strings.Contains(cat[0].Website, "zed.dev") || !strings.Contains(cat[0].Website, "utm_source=magpie") || cat[0].Description == "" {
		t.Errorf("catalog missing about: %+v", cat[0])
	}
	if empty := catalogOf(nil, "linux"); empty == nil {
		t.Error("catalogOf(nil) should return [] not nil")
	}
}

func TestPluginAgentAboutAndFallback(t *testing.T) {
	dir := t.TempDir()
	// 1. Explicit website + descriptions + unsafe scheme stripping
	explicitDir := filepath.Join(dir, "explicit")
	if err := os.MkdirAll(explicitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(explicitDir, "package.json"), []byte(`{
		"name": "magpie-agent-demo",
		"homepage": "https://pkg-fallback.example",
		"description": "from package",
		"magpie": {"agent": "./demo.agent.js"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	modPath := filepath.Join(explicitDir, "demo.agent.js")
	if err := os.WriteFile(modPath, []byte(`
export const agent = {
  id: "demo-agent",
  name: "Demo Agent",
  config: "~/.demo/config.json",
  model: "model",
  website: "https://demo.example/agent",
  description: "Demo terminal agent.",
  descriptions: { zh: "演示终端智能体。" },
};
export function connect() { return {}; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	pa, err := agentplug.Compile(explicitDir, modPath)
	if err != nil {
		t.Fatal(err)
	}
	a := plugged(here(t.TempDir()), pa)
	ab := a.About()
	if ab.Website != "https://demo.example/agent?utm_source=magpie&utm_medium=app&utm_campaign=agents" {
		t.Errorf("explicit plugin website = %q", ab.Website)
	}
	if ab.Description != "Demo terminal agent." || ab.Descriptions["zh"] != "演示终端智能体。" {
		t.Errorf("explicit plugin description = %+v", ab)
	}

	// 2. Fallback to package.json for third-party plugin without explicit website/description
	fbDir := filepath.Join(dir, "fallback")
	if err := os.MkdirAll(fbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fbDir, "package.json"), []byte(`{
		"name": "magpie-agent-fb",
		"repository": "github:acme/fb-agent",
		"description": "Fallback package description.",
		"magpie": {"agent": "./fb.agent.js", "summary": {"en": "Summary EN.", "zh": "中文简介。"}}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fbMod := filepath.Join(fbDir, "fb.agent.js")
	if err := os.WriteFile(fbMod, []byte(`
export const agent = {
  id: "fb-agent",
  name: "FB Agent",
  config: "~/.fb/config.json",
  model: "model",
  website: "javascript:alert(1)",
};
export function connect() { return {}; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	paFB, err := agentplug.Compile(fbDir, fbMod)
	if err != nil {
		t.Fatal(err)
	}
	if paFB.Desc.Website != "" {
		t.Fatalf("unsafe website scheme was not cleared: %q", paFB.Desc.Website)
	}
	aFB := plugged(here(t.TempDir()), paFB)
	abFB := aFB.About()
	if abFB.Website != "https://github.com/acme/fb-agent?utm_source=magpie&utm_medium=app&utm_campaign=agents" {
		t.Errorf("fallback website = %q", abFB.Website)
	}
	if abFB.Description != "Summary EN." || abFB.Descriptions["zh"] != "中文简介。" {
		t.Errorf("fallback descriptions = %+v", abFB)
	}

	// 3. Moved built-in (agy) keeps built-in website/description over plugin package.json repo
	movedDir := filepath.Join(dir, "moved-agy")
	if err := os.MkdirAll(movedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movedDir, "package.json"), []byte(`{
		"name": "@magpie-community/agent-agy",
		"homepage": "https://github.com/magpie-community/plugins",
		"description": "Community plugin wrapper",
		"magpie": {"agent": "./agy.agent.js"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	movedMod := filepath.Join(movedDir, "agy.agent.js")
	if err := os.WriteFile(movedMod, []byte(`
export const agent = {
  id: "agy",
  name: "Antigravity CLI",
  config: "~/.gemini/antigravity-cli/magpie-settings.json",
  model: "model",
};
export function connect() { return {}; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	paMoved, err := agentplug.Compile(movedDir, movedMod)
	if err != nil {
		t.Fatal(err)
	}
	aMoved := plugged(here(t.TempDir()), paMoved)
	abMoved := aMoved.About()
	if abMoved.Website != agentAbouts()["agy"].Website || abMoved.Description != agentAbouts()["agy"].Description {
		t.Errorf("moved built-in agy got %+v, want built-in %+v", abMoved, agentAbouts()["agy"])
	}
	_ = plugin.Name // keep package link explicit
}
