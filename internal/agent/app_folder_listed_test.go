package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Every desktop app asked of every app folder, and of each folder in it,
// for each of its names, and each path it was given was stat'ed: ~120
// stats a window's state poll for bundles that aren't there. A path its
// folder's listing has no entry for is left out now, a folder that isn't
// there gives none, and in a hold a folder is looked at once.
func TestAppFoldersGiveOnlyWhatIsThere(t *testing.T) {
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	for _, d := range []string{"Foo.app/Contents", "AI/Bar.app/Contents", "Utilities"} {
		if err := os.MkdirAll(filepath.Join(apps, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(root, "home", "Applications")
	dirs := []string{apps, missing}

	got := inAppFolders(dirs, "Foo.app", "Bar.app", "Baz.app")
	want := []string{filepath.Join(apps, "Foo.app"), filepath.Join(apps, "AI", "Bar.app")}
	if !slices.Equal(got, want) {
		t.Fatalf("inAppFolders = %q, want %q", got, want)
	}

	// a volume that matches any case: the name as asked, which a stat finds
	if got := inAppFolders(dirs, "foo.APP"); !slices.Equal(got, []string{filepath.Join(apps, "foo.APP")}) {
		t.Errorf("another case: %q", got)
	}
	// another normal form of a name that isn't ASCII is no listed name
	if got := inAppFolders(dirs, "Foé.app"); len(got) != 3 {
		t.Errorf("a name that isn't ASCII: %q, want one in each listed folder", got)
	}

	// added later: found once its folder's time can tell it apart
	if err := os.MkdirAll(filepath.Join(apps, "Baz.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := inAppFolders(dirs, "Baz.app"); !slices.Equal(got, []string{filepath.Join(apps, "Baz.app")}) {
		t.Errorf("after Baz.app was added: %q", got)
	}

	// in a hold each folder is looked at once
	release := provider.Hold()
	before := appFolderLooks.Load()
	for range 10 {
		inAppFolders(dirs, "Foo.app", "Bar.app")
	}
	release()
	// Applications, its AI and Utilities, the missing one
	if n := appFolderLooks.Load() - before; n != 4 {
		t.Errorf("10 asks in a hold looked at folders %d times, want 4", n)
	}

	// a folder that can't be listed: everything may be there
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		locked := filepath.Join(apps, "Locked")
		if err := os.Mkdir(locked, 0o311); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(locked, 0o755) })
		got := inAppFolders([]string{apps}, "Qux.app")
		if !slices.Contains(got, filepath.Join(locked, "Qux.app")) {
			t.Errorf("an unlistable folder: %q, want Locked/Qux.app among them", got)
		}
	}
}
