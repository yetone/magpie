package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// On an installed Linux, Bun and its state move out of the cache into
// magpie's config folder and stay found after a cleaner empties the cache
// (#8376). Linux is taken on every system, so the move is checked here
// whichever one runs the test.
func TestBunPersistentStorage(t *testing.T) {
	t.Cleanup(appdir.UseRuntimesOS("linux"))
	for _, tc := range []struct {
		name string
		musl bool
	}{{"glibc", false}, {"musl", true}} {
		t.Run(tc.name, func(t *testing.T) { checkBunPersistentStorage(t, tc.musl) })
	}
}

func checkBunPersistentStorage(t *testing.T, musl bool) {
	t.Helper()
	bunHome(t, "", time.Time{})
	stubPlatform(t, "linux", "amd64", musl)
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
