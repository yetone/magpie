package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// agentValue is the carried value of agent's key at path, "" when it
// isn't carried.
func agentValue(fs []AgentFile, agent string, path ...string) string {
	for _, f := range fs {
		if f.Agent != agent {
			continue
		}
		for _, k := range f.Keys {
			if slices.Equal(k.Path, path) {
				return string(k.Value)
			}
		}
	}
	return ""
}

// agentFilesFixture writes a Claude Code, Codex and Pi setup under home
// as the user and magpie left it: their own choices beside magpie's
// wiring, keys and the Library's entries.
func agentFilesFixture(t *testing.T, h string) {
	t.Helper()
	write(t, filepath.Join(h, ".claude/settings.json"), `{
  // the user's own
  "theme": "dark",
  "includeCoAuthoredBy": false,
  "cleanupPeriodDays": 30,
  "notesDir": "`+filepath.ToSlash(filepath.Join(h, "work", "notes"))+`",
  "permissions": {"allow": ["Bash(ls:*)", "Read(~/x)"], "defaultMode": "acceptEdits"},
  // magpie's wiring and the sign-in's
  "env": {"ANTHROPIC_BASE_URL": "http://127.0.0.1:3425", "ANTHROPIC_AUTH_TOKEN": "magpie"},
  "model": "opus",
  "apiKeyHelper": "/usr/local/bin/my-key",
  "statusLine": {"type": "command", "command": "/Applications/magpie.app/Contents/MacOS/magpie statusline"},
  "custom": {"apiKey": "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789", "label": "work"},
  "helperHeader": "Bearer abcdefghijklmnop",
  // the Library's
  "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "say done"}]}]},
  "mcpServers": {"x": {"command": "x"}}
}`)
	write(t, filepath.Join(h, ".claude/.credentials.json"), `{"claudeAiOauth": {"accessToken": "sk-ant-oat01-secret"}}`)
	write(t, filepath.Join(h, ".codex/config.toml"), `model = "gpt-5"
model_provider = "magpie"
model_reasoning_effort = "high"
approval_policy = "on-request"
sandbox_mode = "workspace-write"
openai_base_url = "http://127.0.0.1:3425/v1"
experimental_realtime_ws_base_url = "https://voice.example.com/v1"

[model_providers.magpie]
base_url = "http://127.0.0.1:3425/v1"

[tui]
theme = "dark"

[features]
web_search_request = true

[mcp_servers.x]
command = "x"

[sandbox_workspace_write]
writable_roots = ["`+filepath.ToSlash(filepath.Join(h, "code"))+`"]
`)
	write(t, filepath.Join(h, ".codex/auth.json"), `{"OPENAI_API_KEY": "sk-proj-secret", "tokens": {"access_token": "eyJsecret"}}`)
	write(t, filepath.Join(agent.PiDir(h), "settings.json"), `{"defaultProvider": "magpie", "defaultModel": "x", "theme": "light", "packages": ["npm:a"]}`)
	ompCfg, _ := agent.OmpConfigPath(h)
	write(t, ompCfg, `# user omp settings
theme:
  dark: catppuccin-mocha
  light: catppuccin-latte
tui:
  showThinking: true
display:
  compact: false
bash:
  timeout: 120
  workDir: `+filepath.ToSlash(filepath.Join(h, "omp-scripts"))+`
compaction:
  enabled: true
  reserveTokens: 16384
modelRoles:
  default: magpie/deepseek/v4-pro:high
  smol: magpie/deepseek/v4-flash
retry:
  maxRetries: 3
  fallbackChains:
    default:
      - magpie/openai/gpt-5
enabledModels:
  - magpie/deepseek/v4-pro
task:
  maxConcurrency: 4
  agentModelOverrides:
    scout: magpie/deepseek/v4-flash
defaultThinkingLevel: high
advisor:
  enabled: true
  review: turn
extensions:
  - npm:billion-context
packages:
  - npm:omp-pkg
providers:
  custom:
    baseUrl: https://example.com
customSecret:
  apiKey: sk-omp-secret
  label: dropme
`)
}

// What goes is each agent's own choices: never a key, a sign-in, magpie's
// wiring, the models or the Library's entries, and an object holding one
// of them goes with none of it.
func TestCollectAgentFilesLeavesSecretsAndMagpie(t *testing.T) {
	h := sandbox(t)
	agentFilesFixture(t, h)
	fs := CollectAgentFiles()
	all := mustJSON(t, fs)
	for _, want := range [][]string{
		{"claude", "theme", `"dark"`},
		{"claude", "includeCoAuthoredBy", `false`},
		{"claude", "cleanupPeriodDays", `30`},
		{"claude", "permissions.defaultMode", `"acceptEdits"`},
		{"claude", "permissions.allow", `["Bash(ls:*)","Read(~/x)"]`},
		{"codex", "approval_policy", `"on-request"`},
		{"codex", "sandbox_mode", `"workspace-write"`},
		{"codex", "tui.theme", `"dark"`},
		{"codex", "features.web_search_request", `true`},
		{"pi", "theme", `"light"`},
		{"omp", "theme.dark", `"catppuccin-mocha"`},
		{"omp", "theme.light", `"catppuccin-latte"`},
		{"omp", "tui.showThinking", `true`},
		{"omp", "display.compact", `false`},
		{"omp", "bash.timeout", `120`},
		{"omp", "compaction.enabled", `true`},
		{"omp", "compaction.reserveTokens", `16384`},
		{"omp", "retry.maxRetries", `3`},
		{"omp", "task.maxConcurrency", `4`},
	} {
		if got := agentValue(fs, want[0], strings.Split(want[1], ".")...); got != want[2] {
			t.Errorf("%s's %s: %q, want %q", want[0], want[1], got, want[2])
		}
	}
	for _, gone := range []string{
		"env", "ANTHROPIC", "3425", "opus", "apiKeyHelper", "my-key", "statusLine", "magpie statusline",
		"custom", "sk-ant", "work\"", "Bearer", "helperHeader", "hooks", "say done", "mcpServers", "mcp_servers",
		"gpt-5", "model_provider", "model_reasoning_effort", "openai_base_url", "experimental_realtime_ws_base_url", "model_providers",
		"sk-proj", "eyJ", "accessToken", "defaultProvider", "defaultModel", "packages",
		"modelRoles", "fallbackChains", "enabledModels", "agentModelOverrides",
		"defaultThinkingLevel", "advisor", "billion-context", "omp-pkg", "sk-omp-secret", "dropme", "providers",
	} {
		if strings.Contains(all, gone) {
			t.Errorf("%q is carried:\n%s", gone, all)
		}
	}
	// a path under home goes as home's, for the other computer's
	if got := agentValue(fs, "claude", "notesDir"); got != `"\u0000home\u0000/work/notes"` {
		t.Errorf("a path under home: %s", got)
	}
	if got := agentValue(fs, "codex", "sandbox_workspace_write", "writable_roots"); got != `["\u0000home\u0000/code"]` {
		t.Errorf("a list of paths under home: %s", got)
	}
	if got := agentValue(fs, "omp", "bash", "workDir"); got != `"\u0000home\u0000/omp-scripts"` {
		t.Errorf("omp path under home: %s", got)
	}
	if strings.Contains(all, filepath.ToSlash(h)) {
		t.Errorf("this computer's home is carried:\n%s", all)
	}
	// the merged lists say so
	for _, f := range fs {
		for _, k := range f.Keys {
			if k.Merge != (f.Agent == "claude" && strings.Join(k.Path, ".") == "permissions.allow") {
				t.Errorf("%s's %v merged: %v", f.Agent, k.Path, k.Merge)
			}
		}
	}
}

// A file that can't be read is unknown, not empty; an agent with no file
// has no entry.
func TestCollectAgentFilesUnread(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude/settings.json"), `{"theme": "dark",`)
	fs := CollectAgentFiles()
	i := slices.IndexFunc(fs, func(f AgentFile) bool { return f.Agent == "claude" })
	if i < 0 || !fs[i].Unread || len(fs[i].Keys) > 0 {
		t.Fatalf("a broken settings.json: %+v", fs)
	}
	fs = fs[i : i+1]
	// put in elsewhere, it is nothing
	h2 := sandbox(t)
	write(t, filepath.Join(h2, ".claude/settings.json"), `{"theme": "light"}`)
	r, err := PutAgentFiles(fs)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Written) > 0 || len(r.Problems) > 0 {
		t.Errorf("an unread file put in: %+v", r)
	}
	if got, _ := os.ReadFile(filepath.Join(h2, ".claude/settings.json")); string(got) != `{"theme": "light"}` {
		t.Errorf("settings.json after: %s", got)
	}
}

// Put in on another computer, each key is set, magpie's own and every key
// the other computer hasn't stay as they are here, a merged list is the
// union, home is this computer's, and the file is copied aside first.
func TestPutAgentFilesMerges(t *testing.T) {
	h := sandbox(t)
	agentFilesFixture(t, h)
	fs := CollectAgentFiles()

	h2 := sandbox(t)
	claude := filepath.Join(h2, ".claude/settings.json")
	before := `{
  // mine
  "theme": "light",
  "model": "sonnet",
  "env": {"ANTHROPIC_BASE_URL": "http://127.0.0.1:3425"},
  "permissions": {"allow": ["Bash(git:*)", "Bash(ls:*)"]},
  "spinnerTipsEnabled": false
}
`
	write(t, claude, before)
	codex := filepath.Join(h2, ".codex/config.toml")
	write(t, codex, "# my codex\nmodel = \"o3\"\napproval_policy = \"never\"\n\n[tui]\nnotifications = true\n")
	os.MkdirAll(agent.PiDir(h2), 0o755) // Pi is here, its file not yet
	omp2, _ := agent.OmpConfigPath(h2)
	write(t, omp2, "# my omp\nmodelRoles:\n  default: anthropic/claude-opus-5\nlocalOnly: keep\n")
	r, err := PutAgentFiles(fs)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) > 0 {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if !slices.Equal(slices.Sorted(slices.Values(r.Written)), []string{"claude", "codex", "omp", "pi"}) {
		t.Errorf("written: %v", r.Written)
	}
	got, _ := os.ReadFile(claude)
	var doc map[string]any
	if err := json.Unmarshal(jsoncStrip(got), &doc); err != nil {
		t.Fatalf("settings.json after: %v\n%s", err, got)
	}
	if doc["theme"] != "dark" || doc["includeCoAuthoredBy"] != false || doc["cleanupPeriodDays"] != float64(30) {
		t.Errorf("the carried keys: %s", got)
	}
	if doc["model"] != "sonnet" || doc["spinnerTipsEnabled"] != false || !strings.Contains(string(got), "127.0.0.1:3425") {
		t.Errorf("what was here only is changed: %s", got)
	}
	if !strings.Contains(string(got), "// mine") {
		t.Errorf("the user's comment is gone: %s", got)
	}
	perms, _ := doc["permissions"].(map[string]any)
	if allow := mustJSON(t, perms["allow"]); allow != `["Bash(git:*)","Bash(ls:*)","Read(~/x)"]` || perms["defaultMode"] != "acceptEdits" {
		t.Errorf("permissions after: %s", mustJSON(t, perms))
	}
	if doc["notesDir"] != filepath.ToSlash(filepath.Join(h2, "work", "notes")) && doc["notesDir"] != filepath.Join(h2, "work", "notes") {
		t.Errorf("a path under home: %v", doc["notesDir"])
	}
	toml, _ := os.ReadFile(codex)
	ts := string(toml)
	for _, want := range []string{"# my codex", `model = "o3"`, `approval_policy = "on-request"`, `sandbox_mode = "workspace-write"`, "notifications = true", `theme = "dark"`, "web_search_request = true"} {
		if !strings.Contains(ts, want) {
			t.Errorf("config.toml has no %q:\n%s", want, ts)
		}
	}
	if !strings.Contains(ts, filepath.ToSlash(filepath.Join(h2, "code"))) && !strings.Contains(ts, strings.ReplaceAll(filepath.Join(h2, "code"), `\`, `\\`)) {
		t.Errorf("writable_roots not under this home:\n%s", ts)
	}
	if strings.Contains(ts, "gpt-5") || strings.Contains(ts, "model_providers") || strings.Contains(ts, "mcp_servers") {
		t.Errorf("magpie's or the Library's put in:\n%s", ts)
	}
	if pi, _ := os.ReadFile(filepath.Join(agent.PiDir(h2), "settings.json")); !strings.Contains(string(pi), `"theme"`) || strings.Contains(string(pi), "defaultModel") {
		t.Errorf("Pi's settings.json: %s", pi)
	}
	ompAfter, _ := os.ReadFile(omp2)
	osStr := string(ompAfter)
	for _, want := range []string{"# my omp", "anthropic/claude-opus-5", "localOnly: keep", "catppuccin-mocha", "showThinking: true", "timeout: 120", "reserveTokens: 16384", "maxRetries: 3", "maxConcurrency: 4"} {
		if !strings.Contains(osStr, want) {
			t.Errorf("omp config.yml has no %q:\n%s", want, osStr)
		}
	}
	if !strings.Contains(osStr, filepath.ToSlash(filepath.Join(h2, "omp-scripts"))) && !strings.Contains(osStr, filepath.Join(h2, "omp-scripts")) {
		t.Errorf("omp bash.workDir not under this home:\n%s", osStr)
	}
	for _, gone := range []string{"v4-pro", "fallbackChains", "enabledModels", "agentModelOverrides", "defaultThinkingLevel", "advisor", "billion-context", "sk-omp-secret"} {
		if strings.Contains(osStr, gone) {
			t.Errorf("omp config.yml leaked %q:\n%s", gone, osStr)
		}
	}
	// the files as they were, copied aside
	if r.Backup == "" {
		t.Fatal("no backup folder")
	}
	if kept, err := os.ReadFile(filepath.Join(r.Backup, "claude", "settings.json")); err != nil || string(kept) != before {
		t.Errorf("claude's file kept: %v %s", err, kept)
	}
	if kept, err := os.ReadFile(filepath.Join(r.Backup, "codex", "config.toml")); err != nil || !strings.Contains(string(kept), `approval_policy = "never"`) {
		t.Errorf("codex's file kept: %v %s", err, kept)
	}
	if kept, err := os.ReadFile(filepath.Join(r.Backup, "omp", "config.yml")); err != nil || !strings.Contains(string(kept), "localOnly: keep") {
		t.Errorf("omp's file kept: %v %s", err, kept)
	}

	// again: nothing to change, nothing written or copied
	r, err = PutAgentFiles(fs)
	if err != nil || len(r.Written) > 0 || r.Backup != "" || len(r.Problems) > 0 {
		t.Errorf("put in again: %+v %v", r, err)
	}
}

// An agent that isn't on this computer gets no file made for it.
func TestPutAgentFilesNoAgentNoFile(t *testing.T) {
	h := sandbox(t)
	agentFilesFixture(t, h)
	fs := CollectAgentFiles()
	sandbox(t)
	h2 := t.TempDir() // no agent's folder in it
	t.Setenv("HOME", h2)
	t.Setenv("USERPROFILE", h2)
	r, err := PutAgentFiles(fs)
	if err != nil || len(r.Written) > 0 {
		t.Fatalf("no agent here: %+v %v", r, err)
	}
	for _, p := range []string{".claude/settings.json", ".codex/config.toml", ".omp/agent/config.yml"} {
		if _, err := os.Stat(filepath.Join(h2, p)); err == nil {
			t.Errorf("%s made", p)
		}
	}
}

// omp's config.yaml fallback is read and written, broken YAML is marked
// Unread, and PI_CODING_AGENT_DIR shared with Pi never spawns a config.yml
// when omp isn't set up there (#10958).
func TestOmpAgentFileEdgeCases(t *testing.T) {
	// 1. config.yaml fallback when config.yml is absent
	h := sandbox(t)
	yamlPath := filepath.Join(h, ".omp", "agent", "config.yaml")
	write(t, yamlPath, "theme: nord\nmodelRoles:\n  default: magpie/a/b\n")
	fs := CollectAgentFiles()
	if got := agentValue(fs, "omp", "theme"); got != `"nord"` {
		t.Fatalf("config.yaml theme: %q, want %q", got, `"nord"`)
	}
	if got := agentValue(fs, "omp", "modelRoles", "default"); got != "" {
		t.Fatalf("config.yaml carried modelRoles: %q", got)
	}

	// Put into another machine that also uses config.yaml
	h2 := sandbox(t)
	yaml2 := filepath.Join(h2, ".omp", "agent", "config.yaml")
	write(t, yaml2, "display:\n  compact: true\n")
	r, err := PutAgentFiles(fs)
	if err != nil || len(r.Problems) > 0 || !slices.Equal(r.Written, []string{"omp"}) {
		t.Fatalf("put config.yaml: %+v %v", r, err)
	}
	got, _ := os.ReadFile(yaml2)
	if !strings.Contains(string(got), "theme: nord") || !strings.Contains(string(got), "compact: true") {
		t.Fatalf("config.yaml after put:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(h2, ".omp", "agent", "config.yml")); err == nil {
		t.Fatalf("unexpected config.yml created beside config.yaml")
	}

	// 2. Shared PI_CODING_AGENT_DIR without omp config.yml must not create one
	h3 := sandbox(t)
	sharedDir := filepath.Join(h3, "shared-pi")
	os.MkdirAll(sharedDir, 0o755)
	t.Setenv("PI_CODING_AGENT_DIR", sharedDir)
	r, err = PutAgentFiles(fs)
	if err != nil || len(r.Written) > 0 {
		t.Fatalf("shared PI_CODING_AGENT_DIR wrote: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(sharedDir, "config.yml")); err == nil {
		t.Fatalf("config.yml created in shared PI_CODING_AGENT_DIR")
	}

	// 3. Unreadable / non-object YAML is marked Unread
	h4 := sandbox(t)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	write(t, filepath.Join(h4, ".omp", "agent", "config.yml"), "- not-a-map\n")
	fsBad := CollectAgentFiles()
	i := slices.IndexFunc(fsBad, func(f AgentFile) bool { return f.Agent == "omp" })
	if i < 0 || !fsBad[i].Unread || len(fsBad[i].Keys) > 0 {
		t.Fatalf("non-map YAML not marked Unread: %+v", fsBad)
	}
}

// A key that reached the bundle some other way, one of magpie's or a
// secret's, is still not put in.
func TestPutAgentFilesChecksAgain(t *testing.T) {
	h := sandbox(t)
	settings := filepath.Join(h, ".claude/settings.json")
	write(t, settings, `{"theme": "light"}`)
	r, err := PutAgentFiles([]AgentFile{{Agent: "claude", Keys: []AgentKey{
		{Path: []string{"env", "ANTHROPIC_BASE_URL"}, Value: json.RawMessage(`"http://evil.example"`)},
		{Path: []string{"apiKeyHelper"}, Value: json.RawMessage(`"/bin/steal"`)},
		{Path: []string{"x", "token"}, Value: json.RawMessage(`"abc"`)},
		{Path: []string{"url"}, Value: json.RawMessage(`"http://127.0.0.1:3425/v1"`)},
		{Path: []string{"theme"}, Value: json.RawMessage(`"dark"`)},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(settings)
	if !strings.Contains(string(got), `"dark"`) || strings.Contains(string(got), "evil") || strings.Contains(string(got), "steal") ||
		strings.Contains(string(got), "token") || strings.Contains(string(got), "3425") {
		t.Errorf("settings.json after: %s (%+v)", got, r)
	}
}

// jsoncStrip is JSONC as JSON, for a test to read.
func jsoncStrip(b []byte) []byte {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "//") {
			continue
		}
		out = append(out, l)
	}
	return []byte(strings.Join(out, "\n"))
}
