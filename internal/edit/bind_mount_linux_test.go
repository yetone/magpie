package edit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Set MAGPIE_TEST_BIND_MOUNT to a disposable file bind-mounted into the
// test container, and MAGPIE_TEST_BIND_MOUNT_RO to a read-only mount of it.
// A file mount, unlike a directory mount, refuses rename with EBUSY (#8820).
func TestWriteAtomicBindMount(t *testing.T) {
	p := os.Getenv("MAGPIE_TEST_BIND_MOUNT")
	if p == "" {
		t.Skip("needs a disposable file bind mount")
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := os.CreateTemp(filepath.Dir(p), ".bind-probe-*")
	if err != nil {
		t.Fatal(err)
	}
	probe.Close()
	t.Cleanup(func() { os.Remove(probe.Name()) })
	if err := os.Rename(probe.Name(), p); !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("fixture is not a file bind mount: rename returned %v", err)
	}
	if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"{\"mcpServers\":{\"docs\":{\"command\":\"docs-server\"}}}\n", "{}\n", ""} {
		if err := WriteAtomic(p, []byte(text)); err != nil {
			t.Fatalf("writing a bind-mounted config: %v", err)
		}
		if got := read(t, p); got != text {
			t.Fatalf("mounted config holds %q, want %q", got, text)
		}
	}
	// A linked config reaches the same mount, retaining its BOM and inode.
	if err := os.WriteFile(p, append(bytes.Clone(bom), []byte("{}\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "claude.json")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	var batch Batch
	if err := batch.WriteAtomic(link, []byte("{\"mcpServers\":{}}\n")); err != nil {
		t.Fatal(err)
	}
	batch.Reap()
	want := append(bytes.Clone(bom), []byte("{\"mcpServers\":{}}\n")...)
	if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("mounted BOM config holds %q, %v, want %q", got, err, want)
	}
	if now, err := os.Stat(p); err != nil || !os.SameFile(before, now) || now.Mode().Perm() != before.Mode().Perm() {
		t.Fatalf("mount identity or mode changed: %v, %v", now, err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("config link lost: %v, %v", st, err)
	}
	if temps, err := filepath.Glob(filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".*.tmp")); err != nil || len(temps) != 0 {
		t.Fatalf("temporary files left beside mount: %v, %v", temps, err)
	}
	if ro := os.Getenv("MAGPIE_TEST_BIND_MOUNT_RO"); ro != "" {
		if err := WriteAtomic(ro, []byte("refused")); !errors.Is(err, syscall.EROFS) {
			t.Fatalf("read-only mount returned %v, want EROFS", err)
		}
		if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("refused write changed the config: %q, %v", got, err)
		}
	}
}
