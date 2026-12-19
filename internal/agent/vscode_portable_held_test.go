package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A state poll asks for a portable VS Code's data folder from several rows
// (the build's own, Zoo Code's, a preview's): its launchers are resolved
// once a build while the request holds, and a data folder gone shows on
// the next poll.
func TestVSCodePortableLookedOnceAPoll(t *testing.T) {
	useVSCodeOS(t, "windows")
	root, err := filepath.EvalSymlinks(t.TempDir()) // the data folder found is the real path (/private/var on a Mac)
	if err != nil {
		t.Fatal(err)
	}
	name := "code"
	if runtime.GOOS == "windows" {
		name += ".cmd"
		t.Setenv("PATHEXT", ".EXE;.CMD")
	}
	vsc := filepath.Join(root, "VSCode")
	writeAt(t, filepath.Join(vsc, "resources", "app", "product.json"), `{"applicationName":"code","nameShort":"Code"}`)
	testenv.Program(t, filepath.Join(vsc, "bin", name), "#!/bin/sh\n# code\n")
	data := filepath.Join(vsc, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(vsc, "bin"))
	inData := filepath.Join(data, "user-data", "User", "settings.json")

	poll := func() (string, bool) {
		defer provider.Hold()()
		d := vscodePortableData(vscodeStable)
		for range 3 {
			if again := vscodePortableData(vscodeStable); again != d {
				t.Fatalf("asked again in one poll: %q, then %q", d, again)
			}
		}
		return d, vscodePortableFile(inData)
	}
	before := vscodePortableLooks.Load()
	d, in := poll()
	if !samePath(d, data) || !in {
		t.Fatalf("data %q, file in it %v; want %s, true", d, in, data)
	}
	// Stable's, once: the file is found in it before the other builds
	if n := vscodePortableLooks.Load() - before; n != 1 {
		t.Fatalf("one poll looked for the builds' data %d times, want 1", n)
	}

	// the data folder gone: the next poll sees an installed build
	if err := os.RemoveAll(data); err != nil {
		t.Fatal(err)
	}
	provider.Changed()
	if d, in := poll(); d != "" || in {
		t.Fatalf("after the data folder went: %q %v, want \"\" false", d, in)
	}

	// outside a hold each ask looks again
	before = vscodePortableLooks.Load()
	for range 3 {
		vscodePortableData(vscodeStable)
	}
	if n := vscodePortableLooks.Load() - before; n != 3 {
		t.Fatalf("unheld asks looked %d times, want 3", n)
	}
}
