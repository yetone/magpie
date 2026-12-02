package library

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// Feynman runs its bundled Pi 1.7.0 on its own agent folder
// (Companion-Inc/feynman): its instructions, MCP servers (Pi's own
// mcp.json) and skills are there, FEYNMAN_HOME moves all three, and it
// reads ~/.agents/skills as Pi does. Pi's own folder is left alone.
func TestFeynmanTarget(t *testing.T) {
	h := sandbox(t)
	d := filepath.Join(h, ".feynman", "agent")
	write(t, filepath.Join(d, "settings.json"), "{}")
	// npm's shims: feynman, and feynman.cmd on Windows
	testenv.Program(t, filepath.Join(h, "bin", "feynman"), "#!/bin/sh\nexit 0\n")
	write(t, filepath.Join(h, "bin", "feynman.cmd"), "@exit /b 0\r\n")
	tg := targetByID("feynman")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != filepath.Join(d, "mcp.json") || tg.MCP.Format != fmtPiNative ||
		tg.Instructions != filepath.Join(d, "AGENTS.md") || tg.Override != filepath.Join(d, "AGENTS.override.md") ||
		tg.Skills != filepath.Join(d, "skills") || !tg.readsSharedDir() {
		t.Fatalf("%+v", tg)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"feynman"}}))
	if got := piServers(t, tg.MCP.Path); got["fs"]["command"] != "npx" {
		t.Fatalf("mcp.json: %s", read(t, tg.MCP.Path))
	}
	if exists(filepath.Join(h, ".pi", "agent", "mcp.json")) {
		t.Error("Pi's mcp.json written")
	}

	own := filepath.Join(h, "research")
	t.Setenv("FEYNMAN_HOME", own)
	od := filepath.Join(own, ".feynman", "agent")
	write(t, filepath.Join(od, "settings.json"), "{}")
	if tg := targetByID("feynman"); tg == nil || tg.MCP.Path != filepath.Join(od, "mcp.json") || tg.Skills != filepath.Join(od, "skills") {
		t.Fatalf("FEYNMAN_HOME: %+v", tg)
	}
	if !slices.Contains(readsShared, "feynman") {
		t.Fatal("Feynman's Pi reads ~/.agents/skills")
	}
}
