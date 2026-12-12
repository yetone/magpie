package delta

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// stream is n bytes that don't compress, the same on every run: SHA-256
// of seed and a counter, one after the other.
func stream(seed byte, n int) []byte {
	var out []byte
	for i := uint32(0); len(out) < n; i++ {
		var b [5]byte
		b[0] = seed
		binary.LittleEndian.PutUint32(b[1:], i)
		s := sha256.Sum256(b[:])
		out = append(out, s[:]...)
	}
	return out[:n]
}

// the files testdata/cli-patch.zst goes between, made by
//
//	zstd -19 --patch-from=base target -o testdata/cli-patch.zst
//
// (zstd 1.5.7), as magpie-releases makes a release's patches
func cliPair() (base, target []byte) {
	base = stream(1, 256*1024)
	target = append(append(append([]byte{}, base[:4096]...), stream(2, 1000)...), base[4096:200000]...)
	target = append(target, base[210000:]...)
	return base, target
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// A patch the zstd command makes with --patch-from, as release CI does,
// is applied by Go's decoder to the very file it was made for.
func TestApplyZstdCommandsPatch(t *testing.T) {
	base, target := cliPair()
	if got := hexSum(target); got != "7e4c16d716894b22aca85234208aa01e37d7c93df4635cb29d238c7a7dba3ed5" {
		t.Fatalf("the fixture's target is %s, not the file the patch was made for", got)
	}
	p, err := os.ReadFile(filepath.Join("testdata", "cli-patch.zst"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Apply(base, bytes.NewReader(p), &out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), target) {
		t.Fatalf("the patch made %d bytes that aren't the target's %d", out.Len(), len(target))
	}
	if len(p)*50 > len(target) {
		t.Errorf("the patch is %d bytes for %d", len(p), len(target))
	}
}

// Applied to another file than the one it was made from, a patch makes
// an error or something else than its target, never the target.
func TestApplyToAnotherBase(t *testing.T) {
	_, target := cliPair()
	p, err := os.ReadFile(filepath.Join("testdata", "cli-patch.zst"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = Apply(stream(3, 256*1024), bytes.NewReader(p), &out)
	if err == nil && bytes.Equal(out.Bytes(), target) {
		t.Fatal("a patch applied to another file made its target")
	}
}

// A patch cut short, or with a byte changed, is an error.
func TestApplyBrokenPatch(t *testing.T) {
	base, _ := cliPair()
	p, err := os.ReadFile(filepath.Join("testdata", "cli-patch.zst"))
	if err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(p)
	flipped[len(flipped)/2] ^= 0xff
	for name, b := range map[string][]byte{"cut": p[:len(p)/2], "flipped": flipped, "not zstd": []byte("hello")} {
		if err := Apply(base, bytes.NewReader(b), io.Discard); err == nil {
			t.Errorf("%s: applied", name)
		}
	}
}

// Go's encoder with the old file as a raw dictionary makes what Apply
// takes, which the updater's tests use in place of the zstd command.
func TestApplyGoEncodersPatch(t *testing.T) {
	base, target := cliPair()
	e, err := zstd.NewWriter(nil, zstd.WithEncoderDictRaw(0, base), zstd.WithWindowSize(1<<20))
	if err != nil {
		t.Fatal(err)
	}
	p := e.EncodeAll(target, nil)
	var out bytes.Buffer
	if err := Apply(base, bytes.NewReader(p), &out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), target) {
		t.Fatal("not the target")
	}
}

func writeApp(t *testing.T, app string, links bool) {
	t.Helper()
	files := map[string]struct {
		body string
		mode fs.FileMode
	}{
		"Contents/Info.plist":                          {"<plist/>", 0o644},
		"Contents/MacOS/magpie":                        {"#!/bin/sh\nexit 0\n", 0o755},
		"Contents/Resources/a/b/c.txt":                 {"deep", 0o644},
		"Contents/_CodeSignature/CodeResources":        {"sig", 0o644},
		"Contents/Resources/empty":                     {"", 0o644},
		"Contents/Frameworks/X.framework/Versions/A/X": {"lib", 0o755},
	}
	for name, f := range files {
		p := filepath.Join(app, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, f.mode); err != nil {
			t.Fatal(err)
		}
	}
	if links {
		v := filepath.Join(app, "Contents", "Frameworks", "X.framework", "Versions")
		if err := os.Symlink("A", filepath.Join(v, "Current")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("Versions/Current/X", filepath.Join(app, "Contents", "Frameworks", "X.framework", "X")); err != nil {
			t.Fatal(err)
		}
	}
}

// An app's Tree unpacks to the same app: each file's bytes, whether it
// runs, and its symlinks.
func TestTreeRoundTrip(t *testing.T) {
	links := runtime.GOOS != "windows"
	root := t.TempDir()
	app := filepath.Join(root, "magpie.app")
	writeApp(t, app, links)
	tr, err := TreeOf(app)
	if err != nil {
		t.Fatal(err)
	}
	again := filepath.Join(root, "again", "magpie.app")
	if err := os.MkdirAll(filepath.Dir(again), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Unpack(bytes.NewReader(tr), again); err != nil {
		t.Fatal(err)
	}
	tr2, err := TreeOf(again)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tr, tr2) {
		t.Fatal("the unpacked app's Tree differs")
	}
	if b, _ := os.ReadFile(filepath.Join(again, "Contents", "Resources", "a", "b", "c.txt")); string(b) != "deep" {
		t.Errorf("c.txt: %q", b)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(again, "Contents", "MacOS", "magpie"))
		if err != nil || fi.Mode().Perm() != 0o755 {
			t.Errorf("the program unpacked as %v, %v", fi, err)
		}
		fi, err = os.Stat(filepath.Join(again, "Contents", "Info.plist"))
		if err != nil || fi.Mode().Perm() != 0o644 {
			t.Errorf("Info.plist unpacked as %v, %v", fi, err)
		}
	}
	if links {
		if to, err := os.Readlink(filepath.Join(again, "Contents", "Frameworks", "X.framework", "X")); err != nil || to != "Versions/Current/X" {
			t.Errorf("the framework's link: %q, %v", to, err)
		}
	}
	// a file changed is another Tree
	os.WriteFile(filepath.Join(again, "Contents", "Info.plist"), []byte("<plist></plist>"), 0o644)
	if tr3, _ := TreeOf(again); bytes.Equal(tr3, tr) {
		t.Error("a changed file left the Tree the same")
	}
}

// The Tree of the app in a release's zip (ditto -c -k --keepParent: the
// app's folder, then its files, with their modes) is the Tree of the app
// it unpacks to, which is what a Mac's patch is made from in CI and
// applied to on the Mac.
func TestTreeOfZipIsTheApps(t *testing.T) {
	links := runtime.GOOS != "windows"
	root := t.TempDir()
	app := filepath.Join(root, "magpie.app")
	writeApp(t, app, links)
	want, err := TreeOf(app)
	if err != nil {
		t.Fatal(err)
	}
	zp := filepath.Join(root, "magpie.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	err = filepath.WalkDir(app, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			h.Name += "/"
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			to, _ := os.Readlink(p)
			_, err = io.WriteString(w, to)
		case info.Mode().IsRegular():
			b, _ := os.ReadFile(p)
			_, err = w.Write(b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	got, err := TreeOfZip(zp)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// Windows has no exec bit to read back from the folder
		return
	}
	if !bytes.Equal(got, want) {
		t.Fatal("the zip's Tree is not its app's")
	}
}

// tree is a Tree made by hand, of (kind, path, body) entries.
func handTree(entries ...[3]string) []byte {
	var b bytes.Buffer
	b.WriteString(treeHeader)
	var n [binary.MaxVarintLen64]byte
	for _, e := range entries {
		b.WriteByte(e[0][0])
		b.Write(n[:binary.PutUvarint(n[:], uint64(len(e[1])))])
		b.WriteString(e[1])
		b.Write(n[:binary.PutUvarint(n[:], uint64(len(e[2])))])
		b.WriteString(e[2])
	}
	return b.Bytes()
}

// A Tree never writes outside its folder, nor through a symlink of its
// own, and one cut short is an error.
func TestUnpackStaysInItsFolder(t *testing.T) {
	cases := map[string][]byte{
		"up":            handTree([3]string{"f", "../x", "a"}),
		"up inside":     handTree([3]string{"f", "Contents/../../x", "a"}),
		"absolute":      handTree([3]string{"f", "/tmp/x", "a"}),
		"dot":           handTree([3]string{"f", ".", "a"}),
		"through link":  handTree([3]string{"l", "Contents", "/tmp"}, [3]string{"f", "Contents/x", "a"}),
		"unknown kind":  handTree([3]string{"z", "x", "a"}),
		"cut short":     handTree([3]string{"f", "x", "abcdef"})[:len(treeHeader)+6],
		"no header":     []byte("f\x01x\x01a"),
		"twice":         handTree([3]string{"f", "x", "a"}, [3]string{"f", "x", "b"}),
		"backslash dir": handTree([3]string{"f", `..\x`, "a"}),
		"drive":         handTree([3]string{"f", `C:x`, "a"}),
	}
	for name, tr := range cases {
		root := t.TempDir()
		dir := filepath.Join(root, "in", "magpie.app")
		os.MkdirAll(filepath.Dir(dir), 0o755)
		if err := Unpack(bytes.NewReader(tr), dir); err == nil {
			t.Errorf("%s: unpacked", name)
		}
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !strings.HasPrefix(p, filepath.Dir(dir)) && p != root {
				t.Errorf("%s: wrote %s", name, p)
			}
			return nil
		})
	}
}
