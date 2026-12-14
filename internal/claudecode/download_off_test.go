package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// downloadOff saves "Download Claude Code automatically" off, as the
// Claude editor's switch does, and puts it back on when the test ends.
func downloadOff(t *testing.T) {
	t.Helper()
	set := func(off bool) error {
		s, err := settings.LoadChecked()
		if err != nil {
			return err
		}
		s.ClaudeCodeNoDownload = off
		return settings.Save(s)
	}
	if err := set(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = set(false) })
	if !DownloadOff() {
		t.Fatal("saved off, DownloadOff() is false")
	}
}

// Off (Alex on Discord): nothing downloads Claude Code. Install refuses
// before a byte is asked for, KeepCurrent leaves the copy downloaded
// before as it is, and Find runs only the user's own.
func TestNoDownloadWhileOff(t *testing.T) {
	asked, downloads := keepRelease(t, "2.1.287\n")
	r, err := Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	downloadOff(t)

	if p, err := Install(context.Background(), r, nil); !errors.Is(err, ErrDownloadOff) || p != "" {
		t.Fatalf("Install while off = %q, %v; want ErrDownloadOff", p, err)
	}
	if downloads.Load() != 0 {
		t.Fatalf("downloaded %d times while off", downloads.Load())
	}
	if Kept() {
		t.Errorf("magpie's cache holds something after a refused download")
	}

	old := downloaded(t, "2.1.200")
	asked.Store(0)
	if said, err := keepOnce(context.Background()); said != "" || err != nil {
		t.Errorf("keepOnce while off = %q, %v", said, err)
	}
	if asked.Load() != 0 || downloads.Load() != 0 {
		t.Errorf("keepOnce asked %d times and downloaded %d while off", asked.Load(), downloads.Load())
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("the download made before went without the user's delete: %v", err)
	}

	t.Setenv("PATH", t.TempDir())
	if p := Find(); p != "" {
		t.Errorf("with none of the user's own and the download off, Find() = %q, want none", p)
	}
	if runtime.GOOS == "windows" {
		return // a #! script isn't a program there
	}
	own := t.TempDir()
	testenv.Program(t, filepath.Join(own, "claude"), "#!/bin/sh\n")
	t.Setenv("PATH", own)
	if p := Find(); p == "" || p == old {
		t.Errorf("with the user's own on PATH, Find() = %q, want that one", p)
	}
}

// Off, a missing Claude Code is answered with Anthropic's own install
// command, not with magpie's download.
func TestMissingClaudeCodeSaysHowToInstallWhileOff(t *testing.T) {
	if h := Hint(); h != InstallHint {
		t.Errorf("on, Hint() = %q, want %q", h, InstallHint)
	}
	downloadOff(t)
	want := "install it with `curl -fsSL https://claude.ai/install.sh | bash`"
	if runtime.GOOS == "windows" {
		want = "install it with `irm https://claude.ai/install.ps1 | iex`"
	}
	if h := Hint(); h != want {
		t.Errorf("off, Hint() = %q, want %q", h, want)
	}
	if strings.Contains(Hint(), "magpie claude-code install") {
		t.Errorf("off, Hint() offers magpie's download: %q", Hint())
	}
}

// The delete button's Remove takes magpie's cache folder and nothing
// else: a claude the user installed stays.
func TestRemoveDeletesOnlyMagpiesDownload(t *testing.T) {
	old := downloaded(t, "2.1.200")
	// the user's own, where Anthropic's installer puts it, and the rest of
	// magpie's cache beside Claude Code's folder
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(home, ".local", "bin", exeName(runtime.GOOS))
	beside := filepath.Join(filepath.Dir(Root()), "claude-code-beside-test")
	for _, f := range []string{own, beside} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("the user's"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(f) })
	}
	if !Kept() {
		t.Fatal("Kept() is false with a download in the cache")
	}
	if err := Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Root()); !os.IsNotExist(err) {
		t.Errorf("magpie's cache is still there: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the download is still there: %v", err)
	}
	for _, f := range []string{own, beside} {
		if b, err := os.ReadFile(f); err != nil || string(b) != "the user's" {
			t.Errorf("%s: %q, %v", f, b, err)
		}
	}
	if Kept() {
		t.Errorf("Kept() after Remove")
	}
}
