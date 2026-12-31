package library

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// A MiniMax Code profile (~/.minimax-<name>) reads its skills, its MCP
// servers and its AGENTS.md from its own folder, as the default one does
// from ~/.minimax.
func TestMiniMaxProfileTarget(t *testing.T) {
	h := miniMaxHome(t)
	dir := filepath.Join(h, ".minimax-acp-workers")
	write(t, filepath.Join(dir, "config.yaml"), "")
	for id, dir := range map[string]string{"minimax-code": filepath.Join(h, ".minimax"), "minimax-code#acp-workers": dir} {
		a, err := agent.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		g := targetOf(a)
		if g == nil || g.MCP == nil {
			t.Fatalf("%s: no target: %+v", id, g)
		}
		if g.Skills != filepath.Join(dir, "skills") || g.Instructions != filepath.Join(dir, "AGENTS.md") ||
			g.MCP.Path != filepath.Join(dir, "mcp.json") || g.MCP.Format != fmtClaude || !g.MCP.Literal {
			t.Errorf("%s: skills %q, instructions %q, mcp %+v", id, g.Skills, g.Instructions, *g.MCP)
		}
	}
}
