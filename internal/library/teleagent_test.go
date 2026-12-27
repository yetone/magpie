package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

func teleAgentLibraryAgent(t *testing.T, home, uid string) (*agent.Agent, string) {
	t.Helper()
	id := "teleagent#" + uid
	path := filepath.Join(home, ".config", "TeleAgent", "users", uid, "TeleAgent.jsonc")
	write(t, path, `{"model":"mine/model","enabled_providers":[]}`)
	a, err := agent.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return a, path
}

func TestTeleAgentLibraryTargetsAndSkillHow(t *testing.T) {
	h := sandbox(t)
	a, path := teleAgentLibraryAgent(t, h, "uid")
	tg := targetOf(a)
	if tg == nil {
		t.Fatal("no TeleAgent target")
	}
	dir := filepath.Dir(path)
	if tg.Instructions != filepath.Join(dir, "AGENTS.md") || tg.Skills != filepath.Join(dir, "skills") || tg.MCP == nil || tg.MCP.Path != path || tg.MCP.Format != fmtOpenCode {
		t.Fatalf("target: %+v", tg)
	}
	ok(t)(CreateSkill("teleagent-demo", "A synthetic skill", []string{a.ID}))
	skillPath := filepath.Join(tg.Skills, "teleagent-demo")
	if isLink(t, skillPath) {
		t.Fatal("TeleAgent's default skill is a link, want a copy")
	}
	if _, err := os.Stat(filepath.Join(skillPath, "SKILL.md")); err != nil {
		t.Fatalf("the default copy has no SKILL.md: %v", err)
	}
	ok(t)(SetSkillHow(a.ID, HowLink))
	if !isLink(t, skillPath) {
		t.Fatal("the full account id's explicit link setting didn't win")
	}
}

func TestTeleAgentMCPAndModelDisconnectLeaveEachOther(t *testing.T) {
	h := sandbox(t)
	a, path := teleAgentLibraryAgent(t, h, "uid")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-4.6"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	ok(t)(SaveServer("", Server{Name: "filesystem", Transport: "http", URL: "https://example.test/mcp", Agents: []string{a.ID}}))
	if !edit.HasJSON(path, "mcp.filesystem") || !edit.HasJSON(path, "provider.magpie") {
		t.Fatalf("MCP and model weren't both written:\n%s", read(t, path))
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if !edit.HasJSON(path, "mcp.filesystem") {
		t.Fatalf("model Disconnect removed the Library's MCP entry:\n%s", read(t, path))
	}
	if edit.HasJSON(path, "provider.magpie") {
		t.Fatalf("the provider absent before the takeover stayed:\n%s", read(t, path))
	}
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	ok(t)(RemoveServer("filesystem"))
	if edit.HasJSON(path, "mcp.filesystem") {
		t.Fatalf("the Library's MCP entry wasn't removed:\n%s", read(t, path))
	}
	if !edit.HasJSON(path, "provider.magpie") || !edit.HasJSON(path, "model") {
		t.Fatalf("removing MCP removed the model wiring:\n%s", read(t, path))
	}
}
