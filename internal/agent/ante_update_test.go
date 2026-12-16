package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// Ante's update on the Agents page (taktoshilite on X): install.sh's
// binary in ~/.ante/bin shows the newest of its channel, from the
// manifest ante update reads, and is updated with ante update; a brew one
// from antigmalabs/tap/ante with brew; one in another folder (an AUR
// package's /usr/bin/ante) has no updater; on nightly the newest is left
// unknown.
func TestAnteUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Ante ships for macOS and Linux only")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("ANTE_HOME", "")
	binDir := filepath.Join(home, ".ante", "bin")
	t.Setenv("PATH", binDir)
	bin := file(t, filepath.Join(binDir, "ante"), "#!/bin/sh\n# 0.4.8\n")

	served := map[string]string{
		"/stable/manifest.json":  `{"version":"v0.4.9","binary_name":"ante","binaries":{}}`,
		"/nightly/manifest.json": `{"version":"v20261215-0724-014006c","binary_name":"ante","binaries":{}}`,
	}
	rel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, ok := served[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(v))
	}))
	defer rel.Close()
	says := "ante 0.4.8"
	oldRel, oldVer, oldRun, oldBrew := anteReleases, runVersion, runUpdate, brewLatest
	anteReleases = rel.URL + "/"
	runVersion = func(string) string { return says }
	versions, latests = memo{}, memo{}
	var ran [][]string
	runUpdate = func(_ context.Context, u *updater) ([]byte, error) {
		ran = append(ran, u.cmd)
		file(t, bin, "#!/bin/sh\n# 0.4.9, a bigger binary\n")
		says = "ante 0.4.9"
		return []byte("Updated to v0.4.9"), nil
	}
	t.Cleanup(func() {
		anteReleases, runVersion, runUpdate, brewLatest = oldRel, oldVer, oldRun, oldBrew
		versions, latests = memo{}, memo{}
	})

	a := ante(home)
	c, ok := a.CLI()
	if !ok || c.Version != "0.4.8" || c.Latest != "0.4.9" || !c.Update || c.Via != "self" || c.Command != "ante update" {
		t.Fatalf("before: %+v %v", c, ok)
	}
	if c, err := a.UpdateCLI(); err != nil || c.Version != "0.4.9" || c.Update {
		t.Fatalf("after: %+v, %v", c, err)
	}
	if len(ran) != 1 || !reflect.DeepEqual(ran[0], []string{bin, "update"}) {
		t.Errorf("ran %q", ran)
	}

	// on nightly the newest is a build, not a version to compare
	file(t, filepath.Join(home, ".ante", "settings.json"), `{"channel":"nightly"}`)
	latests = memo{}
	if c, _ := a.CLI(); c.Latest != "" || c.Update {
		t.Errorf("nightly: %+v", c)
	}
	// the retired "latest" is stable
	file(t, filepath.Join(home, ".ante", "settings.json"), `{"channel":"latest"}`)
	served["/stable/manifest.json"] = `{"version":"v0.5.0"}`
	latests = memo{}
	if c, _ := a.CLI(); c.Latest != "0.5.0" || !c.Update {
		t.Errorf("latest channel: %+v", c)
	}

	// Homebrew's, from the tap's ante formula
	os.RemoveAll(binDir)
	brewDir := filepath.Join(home, "homebrew")
	t.Setenv("PATH", filepath.Join(brewDir, "bin"))
	file(t, filepath.Join(brewDir, "bin/brew"), "#!/bin/sh\n")
	file(t, filepath.Join(brewDir, "Cellar/ante/0.4.8/bin/ante"), "#!/bin/sh\n# brew 0.4.8\n")
	link(t, "../Cellar/ante/0.4.8/bin/ante", filepath.Join(brewDir, "bin/ante"))
	says = "ante 0.4.8"
	brewLatest = func(u *updater) (string, error) { return "0.4.9", nil }
	versions, latests = memo{}, memo{}
	if c, _ := a.CLI(); c.Via != "brew" || c.Command != "brew upgrade ante" || c.Latest != "0.4.9" || !c.Update {
		t.Errorf("brew: %+v", c)
	}

	// a package manager's, in a folder ante update leaves to it
	other := filepath.Join(home, "usr", "bin")
	t.Setenv("PATH", other)
	file(t, filepath.Join(other, "ante"), "#!/bin/sh\n# aur\n")
	versions, latests = memo{}, memo{}
	if c, ok := a.CLI(); !ok || c.Version != "0.4.8" || c.Via != "" || c.Update {
		t.Errorf("another folder's: %+v %v", c, ok)
	}
}
