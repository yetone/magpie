package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// An agent on one computer alone is ticked on another syncing the same
// library (立夏 on Discord: Codex and magpie on Windows, Hermes Agent and
// magpie on Linux, which follows the server): the Library on A lists B's
// Hermes, named for B; a skill and a server ticked for it on A reach it on
// B at B's next sync, and unticked go from it; A writes nothing for it. A
// server kept to A (Local) is never given it, and with the library no
// longer synced A lists it no more.
func TestAgentOnAnotherComputerThroughSync(t *testing.T) {
	agentsSkipped = false
	t.Cleanup(func() { agentsSkipped = true })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse"}
	a, b := newComputer(t), newComputer(t)
	use := func(c computer, name string) {
		t.Helper()
		c.use(t)
		appdir.UseExecutable("")
		provider.ForgetAccounts()
		for _, p := range []string{".claude/settings.json", ".codex/config.toml"} {
			p = filepath.Join(string(c), p)
			os.MkdirAll(filepath.Dir(p), 0o755)
			if _, err := os.Stat(p); err != nil {
				os.WriteFile(p, nil, 0o644)
			}
		}
		// the name the computer goes by, as the Usage page has it
		id, _ := usage.Computer()
		j, _ := json.Marshal(map[string]string{"id": id, "name": name})
		if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "usage-computer.json"), j, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(provider.ForgetAccounts)
	now := func() {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ok := func(_ *library.Result, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	hermesOf := func() library.AgentView {
		t.Helper()
		v, err := library.Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range v.Agents {
			if a.ID == "hermes" {
				return a
			}
		}
		return library.AgentView{}
	}
	hermesHas := func(c computer) bool {
		_, err := os.Lstat(filepath.Join(appdir.HermesHomeIn(string(c)), "skills", "pdf"))
		return err == nil
	}
	hermesConfig := func(c computer) string {
		b, _ := os.ReadFile(filepath.Join(appdir.HermesHomeIn(string(c)), "config.yaml"))
		return string(b)
	}

	// B has Hermes, and syncs first
	use(b, "linux-box")
	testenv.Program(t, filepath.Join(string(b), "bin", "hermes"), "#!/bin/sh\n")
	os.WriteFile(filepath.Join(string(b), "bin", "hermes.exe"), nil, 0o644)
	os.MkdirAll(appdir.HermesHome(), 0o755)
	os.WriteFile(filepath.Join(appdir.HermesHome(), "config.yaml"), []byte("model:\n  default: x\n"), 0o644)
	if h := hermesOf(); h.ID == "" || h.Elsewhere != nil {
		t.Fatalf("Hermes isn't B's own on B: %+v", h)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now()

	// A, without it, has a skill and a server, and one server of its own
	use(a, "windows-box")
	src := filepath.Join(string(a), "src", "pdf")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: pdf\ndescription: Read PDFs\n---\nRead them.\n"), 0o644)
	ok(library.InstallSkills(filepath.Join(string(a), "src"), []string{"pdf"}, []string{"claude"}))
	ok(library.SaveServer("", library.Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{"claude"}}))
	ok(library.SaveServer("", library.Server{Name: "mine", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/mine"}, Local: true}))
	if h := hermesOf(); h.ID != "" {
		t.Fatalf("A lists Hermes before syncing: %+v", h)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now()
	h := hermesOf()
	if !slices.Equal(h.Elsewhere, []string{"linux-box"}) || h.Skills == "" || h.MCP == "" || h.Gone || h.Remote {
		t.Fatalf("A doesn't list B's Hermes as B's: %+v", h)
	}
	if id, err := library.Takes("hermes", "skills"); err != nil || id != "hermes" {
		t.Fatalf("A can't tick a skill for B's Hermes: %q %v", id, err)
	}

	// ticked on A: nothing written there
	ok(library.SkillAgents("pdf", []string{"claude", "hermes"}))
	ok(library.EveryServerAgents([]string{"hermes"}, true))
	if _, err := os.Stat(appdir.HermesHome()); !os.IsNotExist(err) {
		t.Fatalf("A wrote a Hermes folder for B's Hermes: %v", err)
	}
	v, err := library.Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Servers {
		if on := slices.Contains(s.Agents, "hermes"); on != (s.Name == "fs") {
			t.Fatalf("%s given B's Hermes: %v", s.Name, on)
		}
	}
	now()

	// B's next sync gives it them
	use(b, "linux-box")
	now()
	if !hermesHas(b) || !strings.Contains(hermesConfig(b), "@mcp/fs") {
		t.Fatalf("B's Hermes wasn't given what A ticked: skill %v, config %q", hermesHas(b), hermesConfig(b))
	}
	if strings.Contains(hermesConfig(b), "@mcp/mine") {
		t.Fatal("A's own server reached B")
	}

	// unticked on A, gone from it on B
	use(a, "windows-box")
	ok(library.SkillAgents("pdf", []string{"claude"}))
	now()
	use(b, "linux-box")
	now()
	if hermesHas(b) {
		t.Fatal("unticked on A, B's Hermes still has the skill")
	}

	// a part either computer leaves out of the sync is never given
	// across, so B's Hermes isn't offered it (GenevaVelm7852's switches)
	no := false
	use(a, "windows-box")
	noMCP := cfg
	noMCP.MCP = &no
	if err := Configure(noMCP); err != nil {
		t.Fatal(err)
	}
	now()
	if h := hermesOf(); h.MCP != "" || h.Skills == "" {
		t.Fatalf("MCP left out on A, B's Hermes is offered: mcp %q, skills %q", h.MCP, h.Skills)
	}
	// what the page's every-server switch sends: B's Hermes isn't given
	// a server (Takes is #2282's: an agent not here at all passes it)
	ok(library.SaveServer("", library.Server{Name: "web", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/web"}}))
	ok(library.EveryServerAgents([]string{"hermes"}, true))
	if v, err := library.Read(nil); err != nil {
		t.Fatal(err)
	} else {
		for _, s := range v.Servers {
			if s.Name == "web" && slices.Contains(s.Agents, "hermes") {
				t.Fatal("MCP left out on A, a server is ticked for B's Hermes")
			}
		}
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now()
	if h := hermesOf(); h.MCP == "" {
		t.Fatal("MCP synced on A again, B's Hermes isn't offered it")
	}
	use(b, "linux-box")
	noSkills := cfg
	noSkills.Skills = &no
	if err := Configure(noSkills); err != nil {
		t.Fatal(err)
	}
	now()
	// A looks again at its next look (agentsEvery), or a Sync now
	use(a, "windows-box")
	if err := SyncNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h := hermesOf(); h.Skills != "" || h.MCP == "" {
		t.Fatalf("skills left out on B, A offers them to B's Hermes: skills %q, mcp %q", h.Skills, h.MCP)
	}

	// the library no longer synced: A lists B's agents no more
	off := cfg
	off.Library = &no
	if err := Configure(off); err != nil {
		t.Fatal(err)
	}
	now()
	if h := hermesOf(); h.ID != "" {
		t.Fatalf("the library not synced, A still lists B's Hermes: %+v", h)
	}
}
