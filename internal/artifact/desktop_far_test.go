package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/uncpath"
)

// onWindows has a path judged as it is on Windows.
func onWindows(t *testing.T) {
	was := uncpath.GOOS
	uncpath.GOOS = "windows"
	t.Cleanup(func() { uncpath.GOOS = was })
}

// Windows signs the user in to the computer a path is on as it follows the
// path's links, and a page needs no permission to ask: below Full Computer
// Access, a path on another computer is refused by its name.
func TestDesktopPathOnAnotherComputerIsRefusedByName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	onWindows(t)
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Desk</title><p>x</p>"), Capabilities: Capabilities{"desktop": json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	id := a.ID
	appDir, err := DesktopAppDataDir(id)
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(home, "proj")
	for _, dir := range []string{appDir, proj} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	far := []string{`//evil.example/share/x`, `\\evil.example\share\x`, `/\evil.example\share`, `//?/UNC/evil.example/share/x`, `\\?\UNC\evil.example\share\x`,
		`\??\UNC\evil.example\share\x`, `//./pipe/x`, `//nas/photos/x`}
	if runtime.GOOS != "windows" {
		// the page's own folders, by a name that reads as another computer's:
		// followed, it is found to be in them
		far = append(far, "/"+filepath.Join(appDir, "x"), "/"+filepath.Join(proj, "x"))
	}
	for _, tier := range []DesktopTier{DesktopTierDefault, DesktopTierApp} {
		for _, p := range far {
			if got, need, err := ResolveDesktopPath(id, proj, tier, p); err == nil || need != DesktopTierFull {
				t.Errorf("%s: %s is %q, needs %q, %v", tier, p, got, need, err)
			}
		}
	}
	if got, _, err := ResolveDesktopPath(id, proj, DesktopTierFull, far[0]); err != nil || got == "" {
		t.Errorf("full: %q %v", got, err)
	}
	for p, tier := range map[string]DesktopTier{"notes/x.json": DesktopTierDefault, filepath.Join(appDir, "x"): DesktopTierDefault, filepath.Join(proj, "x"): DesktopTierApp} {
		if got, need, err := ResolveDesktopPath(id, proj, tier, p); err != nil || need != tier || got == "" {
			t.Errorf("%s: %s is %q, needs %q, %v", tier, p, got, need, err)
		}
	}
	if runtime.GOOS == "windows" {
		return // no share to have a project on
	}
	// a project that is on a share is read there, the user's own doing
	share := "/" + proj
	if got, _, err := ResolveDesktopPath(id, share, DesktopTierApp, share+"/x"); err != nil || got == "" {
		t.Errorf("a project on a share: %q %v", got, err)
	}
	if got, _, err := ResolveDesktopPath(id, share, DesktopTierApp, "//evil.example/share/x"); err == nil {
		t.Errorf("another computer than the project's: %q", got)
	}
}

// The folder a version names is a model's words too: one on a stranger's
// computer isn't looked at, unless the agent itself works there.
func TestFilesDirLooksAtNoStrangersComputer(t *testing.T) {
	onWindows(t)
	caps := func(dir string) Capabilities {
		b, _ := json.Marshal(map[string]string{"project": dir})
		return Capabilities{"files": b}
	}
	far := `//evil.example/share/proj`
	if runtime.GOOS == "windows" {
		far = `\\evil.example\share\proj`
	}
	if dir, err := FilesDir(caps(far), t.TempDir()); err == nil || !strings.Contains(err.Error(), "opens nothing on evil.example") {
		t.Errorf("%q %v", dir, err)
	}
	if runtime.GOOS == "windows" {
		return // it would go there
	}
	for _, cwd := range []string{far, "//EVIL.example/other"} {
		if dir, err := FilesDir(caps(far), cwd); err == nil || !strings.Contains(err.Error(), "isn't a folder") {
			t.Errorf("an agent at work in %s: %q %v", cwd, dir, err)
		}
	}
}
