package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/library"
)

// Changing a headless library's assignments changes the saved selection
// even when no local agent files need writing (#9047)
func TestLibraryAgentSelectionSavedWithoutLocalWrites(t *testing.T) {
	t.Cleanup(agent.FakeWSL(nil, nil))
	h := t.TempDir()
	for k, v := range map[string]string{"HOME": h, "USERPROFILE": h, "XDG_CONFIG_HOME": filepath.Join(h, ".config"), "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": "", "APPDATA": "", "LOCALAPPDATA": ""} {
		t.Setenv(k, v)
	}
	src := filepath.Join(h, "src", "review")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: review\ndescription: Review code\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := library.InstallSkills(filepath.Dir(src), []string{"review"}, []string{"opencode"}); err != nil {
		t.Fatal(err)
	}
	if _, err := library.SaveServer("", library.Server{Name: "context", Transport: "http", URL: "https://mcp.example.com/mcp", Agents: []string{"opencode"}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kind, name string }{{"skill", "review"}, {"mcp", "context"}} {
		t.Run(tc.kind, func(t *testing.T) {
			before, err := library.Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			agents := func(v *library.View) []string {
				if tc.kind == "skill" {
					return v.Skills[0].Agents
				}
				return v.Servers[0].Agents
			}
			if got := agents(before); len(got) != 1 || got[0] != "opencode" {
				t.Fatalf("initial assignment: %v", got)
			}
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			old := os.Stdout
			os.Stdout = w
			done := make(chan string)
			go func() { b, _ := io.ReadAll(r); done <- string(b) }()
			err = libraryCmd([]string{"library", tc.kind, "agents", tc.name, "none"})
			w.Close()
			os.Stdout = old
			out := <-done
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
			after, err := library.Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := agents(after); len(got) != 0 {
				t.Fatalf("assignment not cleared: %v", got)
			}
			if strings.Contains(out, "already has it") || !strings.Contains(out, "saved") {
				t.Fatalf("saved assignment reported as unchanged: %q", out)
			}
		})
	}
}
