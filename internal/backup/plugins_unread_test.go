package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugins.json that can't be read stops the backup: carried as no
// plugins, a sync took every plugin away on the other side, and the
// backup, put back, had none to install (#8183).
func TestCollectStopsOnUnreadablePlugins(t *testing.T) {
	home(t)
	list := plugin.ListPath()
	if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, []byte(`{"plugins":[{"spec":"@magpie-community/opencode-trae-auth@latest"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := Collect(true, "test"); err != nil || b.Plugins == nil || len(*b.Plugins) != 1 {
		t.Fatalf("collect: %v, %v", b.Plugins, err)
	}
	if err := os.WriteFile(list, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(list + ".bak")
	if b, err := Collect(true, "test"); !errors.Is(err, plugin.ErrListUnreadable) {
		t.Fatalf("Collect with plugins.json unreadable: %v, %v", b.Plugins, err)
	}
}
