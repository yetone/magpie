package claudecode

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// loadingBuild is a stand-in for a Claude Code that loads the script
// BUN_OPTIONS names with --preload, as 2.1.337 does: it runs only the
// console.log of the probe's script (preload.go), which exits.
func loadingBuild(v string) string {
	return "#!/bin/sh\n" +
		"case \"$BUN_OPTIONS\" in *--preload*) sed -n 's/^console.log(\"\\(.*\\)\");$/\\1/p' \"${BUN_OPTIONS##*--preload }\"; exit 0;; esac\n" +
		"echo " + v + " '(Claude Code)'\n"
}

// ignoringBuild is a stand-in for one that ignores BUN_OPTIONS, as 2.1.339
// to 2.1.341 do (#9445): it says its version whatever is preloaded.
func ignoringBuild(v string) string { return "#!/bin/sh\necho " + v + " '(Claude Code)'\n" }

// builds serves releases as downloads.claude.ai does: latest, and each
// version's manifest and build; it counts each build's downloads, and as
// "latest" how often the newest was asked for.
func builds(t *testing.T, latestV string, bodies map[string]string) func(v string) int {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in builds are sh scripts")
	}
	platform := thisPlatform(t)
	var mu sync.Mutex
	got := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			mu.Lock()
			got["latest"]++
			mu.Unlock()
			fmt.Fprint(w, latestV)
			return
		}
		for v, body := range bodies {
			switch r.URL.Path {
			case "/" + v + "/manifest.json":
				fmt.Fprint(w, manifest(platform, body))
				return
			case "/" + v + "/" + platform + "/" + exeName(runtime.GOOS):
				mu.Lock()
				got[v]++
				mu.Unlock()
				fmt.Fprint(w, body)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	oldBase, oldKeep := Base, keep
	Base = srv.URL
	keep.own = func() string { return "" }
	keep.latest = func(ctx context.Context) (Release, error) {
		return latest(ctx, runtime.GOOS, runtime.GOARCH, false)
	}
	t.Cleanup(func() { Base, keep = oldBase, oldKeep })
	t.Cleanup(func() { _ = Remove() })
	t.Setenv("DISABLE_AUTOUPDATER", "")
	return func(v string) int {
		mu.Lock()
		defer mu.Unlock()
		return got[v]
	}
}

// downloadedBuild puts body where magpie keeps its Claude Code v.
func downloadedBuild(t *testing.T, v, body string) {
	t.Helper()
	dir := filepath.Join(Root(), v)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, exeName(runtime.GOOS)), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestPreloadProbeTellsTheBuildsApart(t *testing.T) {
	builds(t, "2.1.341", nil)
	downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))
	downloadedBuild(t, "2.1.341", ignoringBuild("2.1.341"))
	downloadedBuild(t, "2.1.100", "not a program")
	for v, want := range map[string][2]bool{"2.1.337": {true, true}, "2.1.341": {false, true}, "2.1.100": {false, false}} {
		loads, known := probePreload(filepath.Join(Root(), v, exeName(runtime.GOOS)))
		if [2]bool{loads, known} != want {
			t.Errorf("%s: loads %v, known %v; want %v", v, loads, known, want)
		}
	}
}

// The reporter's case: a container's download was kept current up to
// 2.1.341, which ignores the tap, so every reply came whole.
func TestKeepCurrentReplacesADownloadThatIgnoresThePreload(t *testing.T) {
	downloads := builds(t, "2.1.341", map[string]string{"2.1.341": ignoringBuild("2.1.341"), "2.1.337": loadingBuild("2.1.337")})
	downloadedBuild(t, "2.1.341", ignoringBuild("2.1.341"))

	said, err := keepOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "2.1.341 doesn't load magpie's tap") || !strings.Contains(said, "replaced by 2.1.337") {
		t.Errorf("said %q", said)
	}
	if _, v := Downloaded(); v != "2.1.337" {
		t.Fatalf("Downloaded() is %q; want 2.1.337, which loads the tap", v)
	}
	if !slices.Contains(refused(), "2.1.341") {
		t.Errorf("2.1.341 isn't listed: %q", refused())
	}

	// the next look removes it and downloads nothing
	if said, err := keepOnce(context.Background()); err != nil || said != "" {
		t.Fatalf("second look: %q, %v", said, err)
	}
	if _, err := os.Stat(filepath.Join(Root(), "2.1.341")); !os.IsNotExist(err) {
		t.Errorf("2.1.341 is still there on the next look: %v", err)
	}
	if downloads("2.1.337") != 1 || downloads("2.1.341") != 0 {
		t.Errorf("downloaded 2.1.337 %d times and 2.1.341 %d; want 1 and 0", downloads("2.1.337"), downloads("2.1.341"))
	}
	if _, v := Downloaded(); v != "2.1.337" {
		t.Errorf("Downloaded() is %q after the next look", v)
	}
}

func TestKeepCurrentPassesOverANewerReleaseThatIgnoresThePreload(t *testing.T) {
	downloads := builds(t, "2.1.341", map[string]string{"2.1.341": ignoringBuild("2.1.341"), "2.1.337": loadingBuild("2.1.337")})
	downloadedBuild(t, "2.1.337", loadingBuild("2.1.337"))

	said, err := keepOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "stays at 2.1.337") {
		t.Errorf("said %q", said)
	}
	if _, v := Downloaded(); v != "2.1.337" {
		t.Fatalf("Downloaded() is %q; want 2.1.337 kept", v)
	}
	// the Agents card says what it is held back from
	if h := HeldBack("2.1.337"); h != "2.1.341" {
		t.Errorf("HeldBack(2.1.337) is %q; want 2.1.341", h)
	}
	if _, err := os.Stat(filepath.Join(Root(), "2.1.341")); !os.IsNotExist(err) {
		t.Errorf("2.1.341 was kept: %v", err)
	}
	for range 2 {
		if said, err := keepOnce(context.Background()); err != nil || said != "" {
			t.Fatalf("a later look: %q, %v", said, err)
		}
	}
	if downloads("2.1.341") != 1 || downloads("2.1.337") != 0 {
		t.Errorf("downloaded 2.1.341 %d times and 2.1.337 %d; want 1 and 0", downloads("2.1.341"), downloads("2.1.337"))
	}

	// a later release that loads it again is taken
	builds(t, "2.1.342", map[string]string{"2.1.342": loadingBuild("2.1.342")})
	if said, err := keepOnce(context.Background()); err != nil || !strings.Contains(said, "from 2.1.337 to 2.1.342") {
		t.Fatalf("2.1.342: %q, %v", said, err)
	}
	if _, v := Downloaded(); v != "2.1.342" {
		t.Errorf("Downloaded() is %q; want 2.1.342", v)
	}
	if h := HeldBack("2.1.342"); h != "" {
		t.Errorf("HeldBack(2.1.342) is %q; want none", h)
	}
}

// magpie claude-code install, and the sign-in's offer, on a machine with
// none: the newest release ignores the tap, so the one before it is kept.
func TestInstallTakesTheLastReleaseThatLoadsThePreload(t *testing.T) {
	builds(t, "2.1.341", map[string]string{"2.1.341": ignoringBuild("2.1.341"), "2.1.337": loadingBuild("2.1.337")})
	r, err := Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	exe, err := Install(context.Background(), r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(Root(), "2.1.337", exeName(runtime.GOOS)); exe != want {
		t.Errorf("Install = %q; want %q", exe, want)
	}
	if _, v := Downloaded(); v != "2.1.337" {
		t.Errorf("Downloaded() is %q", v)
	}
	if _, err := os.Stat(filepath.Join(Root(), "2.1.341")); !os.IsNotExist(err) {
		t.Errorf("2.1.341 was kept: %v", err)
	}
	// asked again, Latest names the one that loads it
	if r, err := Latest(context.Background()); err != nil || r.Version != "2.1.337" {
		t.Errorf("Latest = %q, %v; want 2.1.337", r.Version, err)
	}
}

// With every build ignoring it, the newest still runs, its replies told
// whole, and nothing is downloaded again and again.
func TestNoBuildLoadsThePreload(t *testing.T) {
	downloads := builds(t, "2.1.341", map[string]string{"2.1.341": ignoringBuild("2.1.341"), "2.1.337": ignoringBuild("2.1.337")})
	downloadedBuild(t, "2.1.341", ignoringBuild("2.1.341"))
	for range 3 {
		if _, err := keepOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if p, v := Downloaded(); p == "" {
			t.Fatalf("no download left (%q)", v)
		}
	}
	if n := downloads("2.1.337"); n != 1 {
		t.Errorf("2.1.337 downloaded %d times; want 1", n)
	}
	if n := downloads("2.1.341"); n != 0 {
		t.Errorf("2.1.341 downloaded %d times; want 0", n)
	}
}
