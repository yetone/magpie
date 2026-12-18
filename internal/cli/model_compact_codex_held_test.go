package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// compactOut runs `magpie model <args>` and returns what it printed.
func compactOut(t *testing.T, args ...string) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	err = modelCmd(args)
	w.Close()
	os.Stdout = old
	out := <-done
	r.Close()
	if err != nil {
		t.Fatalf("model %v: %v", args, err)
	}
	return out
}

// Codex reads a model_auto_compact_token_limit at its config.toml's top
// before Long conversations, so setting Codex's Long conversations here
// says so, with the file, as the app's row does; the user's own value is
// never written over, and goes only on their take-out (gujunxiang, #9079:
// 400K set, 900000 at the top, and Codex went on to 692K with no word).
func TestModelCompactNamesCodexConfigHold(t *testing.T) {
	groupsHome(t)
	catalog.Changed = nil // no agent's files are rewritten here
	ch := t.TempDir()
	t.Setenv("CODEX_HOME", ch)
	cfg := filepath.Join(ch, "config.toml")
	if err := os.WriteFile(cfg, []byte("model_auto_compact_token_limit = 900000\nmodel = \"auto/deepseek-v4.1-flash\"\nmodel_provider = \"magpie\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const hold = "Codex's config.toml sets model_auto_compact_token_limit = 900000, read before Long conversations"
	for _, args := range [][]string{
		{"compact", "codex", "400k"},
		{"compact", "codex"},
		{"compact-pct", "codex", "80"},
		{"compact", "codex", "every"},
		{"compact", "300k"}, // every agent's, which Codex follows now
	} {
		out := compactOut(t, args...)
		if !strings.Contains(out, hold) || !strings.Contains(out, cfg) || !strings.Contains(out, "magpie model compact codex take-out") {
			t.Errorf("model %v doesn't name the limit Codex reads first:\n%s", args, out)
		}
		if b, _ := os.ReadFile(cfg); !strings.Contains(string(b), "model_auto_compact_token_limit = 900000") {
			t.Fatalf("model %v wrote over the user's own limit:\n%s", args, b)
		}
	}
	// with Codex on a Long conversations of its own, every agent's isn't
	// what the line is about
	compactOut(t, "compact", "codex", "400k")
	if out := compactOut(t, "compact", "300k"); strings.Contains(out, hold) {
		t.Errorf("every agent's names Codex's limit while Codex has its own:\n%s", out)
	}
	if got := settings.Load().AgentCompacts["codex"]; got.At != 400000 {
		t.Fatalf("codex's own = %+v, want 400000", got)
	}
	// take-out, on the user's say: the limit goes, the rest of the file stays
	out := compactOut(t, "compact", "codex", "take-out")
	b, _ := os.ReadFile(cfg)
	if strings.Contains(string(b), "model_auto_compact_token_limit") || !strings.Contains(string(b), `model = "auto/deepseek-v4.1-flash"`) {
		t.Fatalf("take-out left:\n%s", b)
	}
	if !strings.Contains(out, "✓") || strings.Contains(compactOut(t, "compact", "codex"), hold) {
		t.Errorf("take-out said:\n%s", out)
	}
	if err := modelCmd([]string{"compact", "claude", "take-out"}); err == nil {
		t.Error("claude took take-out")
	}
}
