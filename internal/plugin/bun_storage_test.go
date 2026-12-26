package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// On an installed Linux or macOS, Bun and its state move out of the cache
// into magpie's config folder and stay found after the cache is emptied
// (#8376, #11615). The system is named, so both moves are checked here
// whichever one runs the test.
func TestBunPersistentStorage(t *testing.T) {
	for _, tc := range []struct {
		name, goos, arch string
		musl             bool
	}{{"glibc", "linux", "amd64", false}, {"musl", "linux", "amd64", true}, {"macOS", "darwin", "arm64", false}} {
		t.Run(tc.name, func(t *testing.T) { checkBunPersistentStorage(t, tc.goos, tc.arch, tc.musl) })
	}
}

func checkBunPersistentStorage(t *testing.T, goos, arch string, musl bool) {
	t.Helper()
	t.Cleanup(appdir.UseRuntimesOS(goos))
	bunHome(t, "", time.Time{})
	stubPlatform(t, goos, arch, musl)
	old := filepath.Join(appdir.Cache(), "bun")
	if musl {
		old = filepath.Join(old, "musl")
	}
	exe := filepath.Join(old, BunVersion, magpieBun())
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("saved runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "state.json"), []byte(`{"current":"`+BunVersion+`","bad":["9.9.9"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(appdir.Config(), "runtimes", "bun", BunVersion, magpieBun())
	if musl {
		want = filepath.Join(appdir.Config(), "runtimes", "bun", "musl", BunVersion, magpieBun())
	}
	got, err := Bun(context.Background())
	if err != nil || got != want {
		t.Fatalf("Bun = %q, %v, want %q", got, err, want)
	}
	if b, err := os.ReadFile(got); err != nil || string(b) != "saved runtime" {
		t.Fatalf("runtime = %q, %v", b, err)
	}
	if s := readBunState(); s.Current != BunVersion || len(s.Bad) != 1 || s.Bad[0] != "9.9.9" {
		t.Fatalf("state lost: %+v", s)
	}
	if err := os.RemoveAll(appdir.Cache()); err != nil {
		t.Fatal(err)
	}
	if !HasBun() {
		t.Fatal("clearing the cache lost the runtime")
	}
	if got, err := Bun(context.Background()); err != nil || got != want {
		t.Fatalf("Bun after cache clear = %q, %v, want %q", got, err, want)
	}
}
