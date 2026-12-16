package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// traeLocalSrc is magpie-agent-trae's agent module as its author sent it
// (#10378): an agent for TRAE CN, by an id of its own, whose
// agent.library names TRAE CN's skills folder and, on Windows, its
// mcp.json.
const traeLocalSrc = `
// Magpie runs this descriptor in moejs. Node APIs belong in the Bun companion.
export const agent = {
  id: 'trae-local',
  name: 'Trae CN',
  icon: "data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCIgZmlsbD0iIzI0RERBMyI+PHRpdGxlPlRSQUU8L3RpdGxlPjxwYXRoIGQ9Ik0yNCAyMC41NDFIMy40Mjh2LTMuNDI2SDBWMy40aDI0VjIwLjU0ek0zLjQyOCAxNy4xMTVoMTcuMTQ0VjYuODI3SDMuNDI4djEwLjI4OHptOC41NzMtNS4xOTZsLTIuNDI1IDIuNDI0LTIuNDI0LTIuNDI0IDIuNDI0LTIuNDI0IDIuNDI1IDIuNDI0em02Ljg1Ny0uMDAxbC0yLjQyNCAyLjQyMy0yLjQyNS0yLjQyMyAyLjQyNS0yLjQyNSAyLjQyNCAyLjQyNXoiLz48L3N2Zz4K",
  dir: '~/.trae-cn',
  config: '~/.config/magpie-trae/connection.json',
  format: 'json',
  ua: ['trae-local'],
  library: {
    instructions: '~/.trae-cn/user_rules/magpie.md',
    mcp: '$APPDATA/Trae CN/User/mcp.json',
    mcpFormat: 'claude',
    skills: '~/.trae-cn/skills',
  },
  notice: '已验证的 Windows 安装和 macOS 标准安装支持自动同步。添加或移除模型后，请重新打开模型菜单、切换项目或重启 Trae CN。手动接入请运行 magpie-trae setup 和 magpie-trae models。',
};

export function connect({ gateway, models }) {
  if (!gateway?.v1 || !gateway?.key) throw new Error('Configure a Magpie gateway first.');
  return {
    version: 2,
    baseURL: gateway.v1,
    gatewayKey: gateway.key,
    models: (models || []).map(m => ({
      id: m.id, name: m.name || m.id,
      context: m.context || 0, output: m.output || 0,
      images: !!m.images, efforts: m.efforts || [],
    })),
  };
}
`

// olderLibrary changes the saved library as f says, with no sync: a
// library an older magpie left.
func olderLibrary(t *testing.T, f func(l *Library)) {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	f(l)
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
}

// A plugin's agent for a client the Library lists already is that one
// entry, not a second: with magpie-agent-trae on, the MCP servers,
// Skills and Claude plugins pages listed TRAE CN and the plugin's Trae
// CN beside it (#10378, AXmake110 on X, xuanyi883-sudo), and the two
// wrote links and copies into one skills folder. TRAE CN stays the
// entry, with the plugin's instructions file, and what was ticked for
// the plugin's agent, or written for it, is TRAE CN's from the next
// sync, so unticking it there takes it away.
func TestPluginAgentOfAListedClientIsOneEntry(t *testing.T) {
	h := sandbox(t)
	dir := traeHere(t, h)
	if runtime.GOOS != "windows" {
		// as on the reporter's Mac: no $APPDATA, so the plugin's mcp is
		// /Trae CN/User/mcp.json, and only the skills folder is shared
		t.Setenv("APPDATA", "")
	}
	plugAgents(t, h, traeLocalSrc)
	write(t, filepath.Join(h, ".config", "magpie-trae", "connection.json"), "{}")
	traeSkills := filepath.Join(h, ".trae-cn", "skills")
	if err := os.MkdirAll(traeSkills, 0o755); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(h, ".trae-cn", "user_rules", "magpie.md")

	got := ids(Targets())
	if slices.Contains(got, "trae-local") || !slices.Contains(got, "trae-cn") {
		t.Fatalf("targets %v: want TRAE CN once, the plugin's agent covered by it", got)
	}
	tg := targetByID("trae-cn")
	if !slices.Equal(tg.Covers, []string{"trae-local"}) || tg.Instructions != rules || tg.Skills != traeSkills || tg.MCP == nil || tg.MCP.Path != filepath.Join(dir, "User", "mcp.json") || tg.MCP.Format != fmtTrae {
		t.Fatalf("trae-cn: covers %v, instructions %q, skills %q, mcp %+v", tg.Covers, tg.Instructions, tg.Skills, tg.MCP)
	}
	for _, kind := range []string{"instructions", "mcp", "skills"} {
		if id, err := Takes("trae-local", kind); id != "trae-cn" || err != nil {
			t.Errorf("Takes(trae-local, %s) = %q, %v; want trae-cn", kind, id, err)
		}
	}

	// what an older magpie had for trae-local: a server, a skill (a link
	// it made in the shared folder), the shared instructions, and the
	// agent's own additions to them
	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	if _, err := ProbeSkills(src); err != nil {
		t.Fatal(err)
	}
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{}))
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{}}))
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{}}))
	if err := os.Symlink(skillDir("pdf"), filepath.Join(traeSkills, "pdf")); err != nil {
		t.Fatal(err)
	}
	write(t, extraPath("trae-local"), "Answer in Chinese.")
	olderLibrary(t, func(l *Library) {
		l.skill("pdf").Agents = []string{"trae-local"}
		l.server("fs").Agents = []string{"trae-local"}
		l.Instructions.Agents = []string{"trae-local"}
		l.Applied["trae-local"] = &Applied{Skills: []string{"pdf"}}
	})

	ok(t)(Sync())
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if a := l.skill("pdf").Agents; !slices.Equal(a, []string{"trae-cn"}) {
		t.Errorf("pdf is for %v, want trae-cn", a)
	}
	if a := l.server("fs").Agents; !slices.Equal(a, []string{"trae-cn"}) {
		t.Errorf("fs is for %v, want trae-cn", a)
	}
	if a := l.Instructions.Agents; !slices.Equal(a, []string{"trae-cn"}) {
		t.Errorf("instructions are for %v, want trae-cn", a)
	}
	if l.Applied["trae-local"] != nil || l.Applied["trae-cn"] == nil || !slices.Contains(l.Applied["trae-cn"].Skills, "pdf") {
		t.Errorf("applied: trae-local %+v, trae-cn %+v", l.Applied["trae-local"], l.Applied["trae-cn"])
	}
	mcpJSON := filepath.Join(dir, "User", "mcp.json")
	if s := read(t, mcpJSON); !strings.Contains(s, `"fs"`) {
		t.Errorf("TRAE CN's mcp.json has no fs:\n%s", s)
	}
	p := filepath.Join(traeSkills, "pdf")
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil || isLink(t, p) {
		t.Errorf("pdf in ~/.trae-cn/skills is not TRAE CN's copy: %v, link %v", err, isLink(t, p))
	}
	if s := read(t, rules); !strings.Contains(s, "Use tabs.") || !strings.Contains(s, "Answer in Chinese.") {
		t.Errorf("user_rules/magpie.md:\n%s", s)
	}

	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, a := range v.Agents {
		if strings.HasPrefix(a.ID, "trae") {
			listed = append(listed, a.ID)
			if a.ID == "trae-cn" && !slices.Equal(a.Covers, []string{"trae-local"}) {
				t.Errorf("trae-cn's view covers %v", a.Covers)
			}
		}
	}
	if !slices.Equal(listed, []string{"trae-cn"}) {
		t.Errorf("the page lists %v, want trae-cn alone", listed)
	}

	// unticked on the one entry, it is gone, and stays gone
	ok(t)(SaveServer("fs", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{}}))
	ok(t)(Sync())
	if s := read(t, mcpJSON); strings.Contains(s, `"fs"`) {
		t.Errorf("fs is still in TRAE CN's mcp.json after it was unticked:\n%s", s)
	}
	if l, _ := load(); len(l.server("fs").Agents) != 0 {
		t.Errorf("fs is for %v after it was unticked", l.server("fs").Agents)
	}
}

// A plugin's agent of its own client, or one reading only the folder
// every agent shares, is an entry of its own still.
func TestPluginAgentOfItsOwnClientStaysListed(t *testing.T) {
	h := sandbox(t)
	traeHere(t, h)
	plugAgents(t, h, toySrc,
		`export const agent = { id: "sharer", name: "Sharer", dir: "~/.sharer", config: "~/.sharer/c.json", model: "m", library: { skills: "~/.agents/skills" } };`)
	write(t, filepath.Join(h, ".toy", "config.json"), "{}")
	write(t, filepath.Join(h, ".sharer", "c.json"), "{}")
	got := ids(Targets())
	for _, id := range []string{"toy", "sharer", "trae-cn"} {
		if !slices.Contains(got, id) {
			t.Errorf("%s is not listed: %v", id, got)
		}
	}
	for _, tg := range Targets() {
		if len(tg.Covers) > 0 {
			t.Errorf("%s covers %v", tg.Agent.ID, tg.Covers)
		}
	}
}
