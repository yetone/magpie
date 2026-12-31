package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// `magpie plugin rm` says when it keeps the plugin's options, and with
// --all, before the name or after it, keeps none and says nothing of them.
func TestPluginRmSaysWhatItKeeps(t *testing.T) {
	const key = "sk-typed-on-the-page"
	for _, c := range []struct {
		name string
		all  []string
		opts map[string]any
		kept bool
	}{
		{"with options", nil, map[string]any{"key": key}, true},
		{"with none", nil, nil, false},
		{"all", []string{"--all"}, map[string]any{"key": key}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			groupsHome(t)
			dir := filepath.Join(os.Getenv("HOME"), "plugins", "mix")
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"mix","magpie":{"page":{"title":"Mix","file":"index.html"}}}`), 0o644)
			os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>hi</p>"), 0o644)
			b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir, Options: c.opts}}})
			os.MkdirAll(settings.Dir(), 0o755)
			list := filepath.Join(settings.Dir(), "plugins.json")
			if err := os.WriteFile(list, b, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := stdoutOf(t, func() error { return run(append(append([]string{"plugin", "rm"}, c.all...), dir)) })
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(out, "options are kept"); got != c.kept {
				t.Fatalf("says they are kept: %v, want %v:\n%s", got, c.kept, out)
			}
			after, err := os.ReadFile(list)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(after), key); got != c.kept {
				t.Fatalf("plugins.json has the key: %v, want %v:\n%s", got, c.kept, after)
			}
			if len(plugin.Load().Plugins) != 0 {
				t.Fatal("still installed")
			}
		})
	}
	if err := run([]string{"plugin", "rm", "--all"}); err == nil || !strings.Contains(err.Error(), "plugin rm [--all] <name>") {
		t.Fatalf("no name given: %v", err)
	}
}
