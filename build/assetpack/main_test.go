package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/zipzstd"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A tree packs to the same bytes twice; its text is Zstandard (method 93),
// what is compressed already is stored, names a go:embed leaves out are
// left out, and each file unpacks to the tree's bytes, a script's without its
// comments and as ASCII (the words' and a vendored library's as they are).
func TestPackZstdRoundTrip(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{
		"app.js":         bytes.Repeat([]byte("a = 'magpie';\n"), 4000),
		"i18n.js":        []byte(strings.Repeat("{\"en\":\"Hello\",\"zh\":\"你好\"},", 3000)),
		"plugins/p.js":   []byte("{ // b → c\n  t(\"a → 你\") /* d */\n}"),
		"vendor/v.js":    []byte("  t(\"a → 你\") // e"),
		"icons/x.svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0h1v1z"/></svg>`),
		"icons/x.png":    {0x89, 'P', 'N', 'G', 1, 2, 3},
		"plugins/v.webm": bytes.Repeat([]byte{0x1a, 0x45, 0xdf, 0xa3}, 100),
		"empty.css":      {},
		".hidden.js":     []byte("left out"),
		"_skipped/a.js":  []byte("left out"),
	}
	for n, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "a.zip")
	if err := pack(dir, out); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(out)
	if err := pack(dir, out); err != nil {
		t.Fatal(err)
	}
	if second, _ := os.ReadFile(out); !bytes.Equal(first, second) {
		t.Fatal("the same tree packed to different bytes")
	}
	if left, _ := filepath.Glob(out + ".tmp"); len(left) != 0 {
		t.Fatalf("temp left: %v", left)
	}
	zr, err := zip.NewReader(bytes.NewReader(first), int64(len(first)))
	if err != nil {
		t.Fatal(err)
	}
	zipzstd.Register(zr)
	seen := 0
	for _, f := range zr.File {
		n := strings.TrimPrefix(f.Name, "assets/")
		want, ok := files[n]
		if !ok || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
			t.Fatalf("packed %s, which the tree's embed leaves out", f.Name)
		}
		seen++
		if n == "plugins/p.js" {
			want = []byte("{\nt(\"a \\u2192 \\u4f60\")\n}")
		}
		wantMethod := uint16(zipzstd.Method)
		if stored[strings.ToLower(filepath.Ext(n))] {
			wantMethod = zip.Store
		}
		if f.Method != wantMethod {
			t.Errorf("%s: method %d, want %d", n, f.Method, wantMethod)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r) // checks the CRC-32 at the end
		r.Close()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: unpacked %d bytes (err %v), the tree has %d", n, len(got), err, len(want))
		}
		if sum := sha256.Sum256(want); f.Comment != string(sum[:]) {
			t.Errorf("%s: comment %x, want its bytes' SHA-256 %x", n, f.Comment, sum)
		}
		if n == "app.js" && f.CompressedSize64*20 > f.UncompressedSize64 {
			t.Errorf("app.js packed to %d of %d bytes", f.CompressedSize64, f.UncompressedSize64)
		}
	}
	if seen != 8 {
		t.Fatalf("packed %d files, want 8", seen)
	}
}
