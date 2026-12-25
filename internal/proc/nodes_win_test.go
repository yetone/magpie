package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// winNodeDirs reads a Windows user's folders on any system: each version
// of each manager, highest first, node.exe in the folder itself.
func TestWinNodeDirs(t *testing.T) {
	home := t.TempDir()
	t.Setenv(sandboxVar, home)
	roaming, local := filepath.Join(home, "AppData", "Roaming"), filepath.Join(home, "AppData", "Local")
	env := map[string]string{"APPDATA": roaming, "LOCALAPPDATA": local, "NVM_HOME": filepath.Join(home, "nvm4w")}
	var want []string
	for _, d := range []string{
		filepath.Join(home, "nvm4w", "v24.15.0"),
		filepath.Join(home, "nvm4w", "v22.22.0"),
		filepath.Join(roaming, "nvm", "v24.1.0"),
		filepath.Join(local, "nvm", "v24.2.0"),
		filepath.Join(roaming, "fnm", "node-versions", "v24.3.0", "installation"),
		filepath.Join(local, "Volta", "tools", "image", "node", "24.4.0"),
		filepath.Join(local, "mise", "installs", "node", "24.5.0"),
		filepath.Join(home, "scoop", "apps", "nodejs-lts", "current"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		want = append(want, d)
	}
	got := winNodeDirs(home, func(k string) string { return env[k] })
	if len(got) != len(want)+1 || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("winNodeDirs = %q\nwant %q and Program Files' nodejs", got, want)
	}
	if last := got[len(want)]; filepath.Base(last) != "nodejs" || runtime.GOOS == "windows" && !filepath.IsLocal(last[len(home)+1:]) {
		t.Fatalf("the installer's folder = %q", last)
	}
}

func TestIsNode(t *testing.T) {
	for p, want := range map[string]bool{
		"node": true, "/usr/local/bin/node": true, "/usr/bin/nodejs": true,
		`C:\Program Files\nodejs\node.exe`: true, `C:/nvm/v24.15.0/NODE.EXE`: true,
		"npx": false, "/x/node/bin/bun": false, "": false, "/usr/bin/node-gyp": false,
	} {
		if got := IsNode(p); got != want {
			t.Errorf("IsNode(%q) = %v", p, got)
		}
	}
}
