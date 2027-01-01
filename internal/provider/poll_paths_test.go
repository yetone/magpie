package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// The files a Providers refresh reads or stats are named on every
// refresh, for every provider that asks: each name was joined again,
// ~370 strings a refresh. Named through appdir.Join, a name asked for
// again is the one made before, and the same file as before.
func TestPollPathsNamedOnce(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GROK_HOME", "")
	t.Setenv("CODEX_HOME", "")
	home, _ := os.UserHomeDir()
	for _, c := range []struct {
		name string
		got  func() string
		want string
	}{
		{"claudeProfilePath", claudeProfilePath, filepath.Join(home, ".claude.json")},
		{"keyRatesPath", keyRatesPath, filepath.Join(filepath.Dir(Path()), "key-rates.json")},
		{"remoteSelfPath", remoteSelfPath, filepath.Join(settings.Dir(), "remote-self.json")},
		{"GrokHome", GrokHome, filepath.Join(home, ".grok")},
		{"CodexHome", appdir.CodexHome, filepath.Join(home, ".codex")},
		{"CodexModelsCache", catalog.CodexModelsCache, filepath.Join(home, ".codex", "models_cache.json")},
	} {
		if got := c.got(); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
		if raceOn {
			continue
		}
		if n := testenv.AllocsPerRun(50, func() { c.got() }); n != 0 {
			t.Errorf("%s asked again: %v allocations, want none", c.name, n)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude-x"))
	if got, want := claudeProfilePath(), filepath.Join(home, "claude-x", ".claude.json"); got != want {
		t.Errorf("claudeProfilePath under CLAUDE_CONFIG_DIR = %q, want %q", got, want)
	}
}
