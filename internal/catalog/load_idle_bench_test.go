package catalog

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkProviderAfterIdle is what the tray's usage and the window's
// polls cost on an idle magpie: each asks for a provider's models after
// the loaded catalog was let go for idleness (loadIdle). The catalog is
// the copy magpie ships with, written where Sync keeps models.dev's.
func BenchmarkProviderAfterIdle(b *testing.B) {
	zr, err := gzip.NewReader(bytes.NewReader(bundledGz))
	if err != nil {
		b.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	b.Setenv("XDG_CACHE_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "magpie"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(CachePath(), raw, 0o644); err != nil {
		b.Fatal(err)
	}
	Reset()
	b.Cleanup(Reset)
	loadKept.off = false
	b.Cleanup(func() { loadKept.off = true })
	if len(Provider("anthropic")) == 0 || len(Provider("openai")) == 0 {
		b.Fatal("no catalog")
	}
	b.ReportAllocs()
	for b.Loop() {
		loadKept.last.Store(time.Now().Add(-2 * loadIdle).UnixNano())
		dropIdleLoad()
		Provider("anthropic")
		Provider("openai")
	}
}
