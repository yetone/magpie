package appdir

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// magpie's folders and the files named from them are joined once, not on
// every read of a file, and a folder changed since is seen at once.
func TestFoldersJoinedOnce(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	r := root(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r, "cfg"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(r, "cache"))
	t.Cleanup(func() { UseExecutable("") })
	UseExecutable("")

	for name, f := range map[string]func(){
		"Config":   func() { Config() },
		"Cache":    func() { Cache() },
		"JoinFile": func() { JoinFile(Cache(), "openai", ".json") },
	} {
		f()
		if n := testenv.AllocsPerRun(20, f); n > 0 {
			t.Errorf("%s with the folders unchanged: %.0f allocations", name, n)
		}
	}
	if got, want := JoinFile(Join(Cache(), "models"), "openai", ".json"), filepath.Join(r, "cache", "magpie", "models", "openai.json"); got != want {
		t.Errorf("JoinFile = %q, want %q", got, want)
	}

	t.Setenv("XDG_CACHE_HOME", filepath.Join(r, "other"))
	if got, want := Cache(), filepath.Join(r, "other", "magpie"); got != want {
		t.Errorf("a cache folder changed since: %q, want %q", got, want)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv(homeVar(), filepath.Join(r, "home"))
	if got, want := Config(), filepath.Join(r, "home", ".config", "magpie"); got != want {
		t.Errorf("under the home folder: %q, want %q", got, want)
	}
}
