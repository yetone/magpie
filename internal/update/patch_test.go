package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/yetone/magpie/internal/update/delta"
)

// noise is n bytes that don't compress, the same each run.
func noise(seed byte, n int) []byte {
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

func sumOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// makePatch is a patch from base to target as release CI makes them (a
// zstd frame with base as its raw dictionary), by Go's encoder.
func makePatch(t *testing.T, base, target []byte) []byte {
	t.Helper()
	e, err := zstd.NewWriter(nil, zstd.WithEncoderDictRaw(0, base), zstd.WithWindowSize(1<<22))
	if err != nil {
		t.Fatal(err)
	}
	return e.EncodeAll(target, nil)
}

// files is a release's files on a server of its own, which counts what
// was asked for.
type files struct {
	srv  *httptest.Server
	mu   sync.Mutex
	body map[string][]byte
	hits map[string]int
}

func newFiles(t *testing.T) *files {
	f := &files{body: map[string][]byte{}, hits: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		f.mu.Lock()
		f.hits[name]++
		b, ok := f.body[name]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// put serves b as name, listed in rel with b's checksum.
func (f *files) put(rel *Release, name string, b []byte) {
	f.mu.Lock()
	f.body[name] = b
	f.mu.Unlock()
	rel.Assets[name] = Asset{URL: f.srv.URL + "/" + name, Size: int64(len(b)), SHA256: sumOf(b)}
}

func (f *files) asked(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[name]
}

// putManifest lists ps as rel's patches.
func (f *files) putManifest(t *testing.T, rel *Release, ps ...delta.Patch) {
	t.Helper()
	b, err := json.Marshal(delta.Manifest{Version: rel.Version, Patches: ps})
	if err != nil {
		t.Fatal(err)
	}
	f.put(rel, delta.ManifestName, b)
}

// binaryRelease is version 2.0 of a program, exe its version 1.0, with
// the whole file and a patch from 1.0 on f.
type binaryRelease struct {
	f           *files
	rel         *Release
	exe, name   string
	old, target []byte
	patch       delta.Patch
}

func newBinaryRelease(t *testing.T) *binaryRelease {
	t.Helper()
	b := &binaryRelease{f: newFiles(t), name: "magpie-linux-amd64"}
	b.old = noise(1, 512<<10)
	b.target = append(append(bytes.Clone(b.old[:100<<10]), noise(2, 3000)...), b.old[120<<10:]...)
	dir := t.TempDir()
	b.exe = filepath.Join(dir, "magpie")
	if err := os.WriteFile(b.exe, b.old, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "cache")
	was := stageCache
	t.Cleanup(func() { stageCache = was })
	stageCache = func() (string, error) { return cache, nil }
	b.rel = &Release{Version: "2.0", Assets: map[string]Asset{}}
	b.f.put(b.rel, b.name, b.target)
	pb := makePatch(t, b.old, b.target)
	b.patch = delta.Patch{Asset: b.name, From: "1.0", File: delta.FileName(b.name, "1.0"), Base: sumOf(b.old), Target: sumOf(b.target), Size: int64(len(pb))}
	b.f.put(b.rel, b.patch.File, pb)
	b.f.putManifest(t, b.rel, b.patch)
	return b
}

func (b *binaryRelease) stage(t *testing.T, ctx context.Context) string {
	t.Helper()
	staged, err := stageBinaryFrom(ctx, b.rel, b.name, b.rel.Assets[b.name], b.exe)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(staged)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, b.target) {
		t.Fatalf("staged %d bytes that aren't 2.0's %d", len(got), len(b.target))
	}
	if fi, err := os.Stat(staged); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("staged %v, %v: not a program", fi, err)
	}
	// nothing of the patch is left beside the download
	es, _ := os.ReadDir(filepath.Dir(staged))
	for _, e := range es {
		if e.Name() != filepath.Base(staged) {
			t.Errorf("left beside the download: %s", e.Name())
		}
	}
	return staged
}

// An update from the version a release has a patch from downloads the
// patch, not the whole file, and makes the whole file out of the program
// and the patch (gandli on X).
func TestUpdateTakesThePatch(t *testing.T) {
	b := newBinaryRelease(t)
	b.stage(t, context.Background())
	if n := b.f.asked(b.patch.File); n != 1 {
		t.Errorf("the patch was asked for %d times", n)
	}
	if n := b.f.asked(b.name); n != 0 {
		t.Errorf("the whole file was downloaded too (%d times)", n)
	}
}

// A program that isn't the version a patch is from (another version, or
// a build of its own) downloads the whole file, and not the patch.
func TestUpdateFromAnotherVersionDownloadsTheWholeFile(t *testing.T) {
	b := newBinaryRelease(t)
	if err := os.WriteFile(b.exe, noise(9, 512<<10), 0o755); err != nil {
		t.Fatal(err)
	}
	b.stage(t, context.Background())
	if n := b.f.asked(delta.ManifestName); n != 1 {
		t.Errorf("the manifest was asked for %d times", n)
	}
	if n := b.f.asked(b.patch.File); n != 0 {
		t.Errorf("a patch from another version was downloaded (%d times)", n)
	}
	if n := b.f.asked(b.name); n != 1 {
		t.Errorf("the whole file was asked for %d times", n)
	}
}

// Whatever is wrong with the patch, the update downloads the whole file,
// and installs nothing the patch made.
func TestBrokenPatchFallsBackToTheWholeFile(t *testing.T) {
	cases := map[string]func(t *testing.T, b *binaryRelease){
		// bytes that aren't a zstd frame, under their own checksum
		"corrupt": func(t *testing.T, b *binaryRelease) {
			p := b.f.body[b.patch.File]
			p = bytes.Clone(p)
			p[len(p)/2] ^= 0xff
			b.f.put(b.rel, b.patch.File, p)
		},
		"cut short": func(t *testing.T, b *binaryRelease) {
			p := b.f.body[b.patch.File]
			b.f.put(b.rel, b.patch.File, bytes.Clone(p[:len(p)/2]))
		},
		// a sound patch that makes something else than the release's file
		"another target": func(t *testing.T, b *binaryRelease) {
			b.f.put(b.rel, b.patch.File, makePatch(t, b.old, noise(7, 1000)))
		},
		// a patch made from another file than the manifest says (here
		// the target itself), whose matches point at bytes the program
		// doesn't have there
		"another base": func(t *testing.T, b *binaryRelease) {
			b.f.put(b.rel, b.patch.File, makePatch(t, b.target, b.target))
		},
		// bytes that aren't the ones the release's checksum names
		"not the signed bytes": func(t *testing.T, b *binaryRelease) {
			b.f.body[b.patch.File] = makePatch(t, b.old, noise(7, 1000))
		},
		"gone": func(t *testing.T, b *binaryRelease) {
			delete(b.f.body, b.patch.File)
		},
		"not in the release": func(t *testing.T, b *binaryRelease) {
			delete(b.rel.Assets, b.patch.File)
		},
		"manifest of another version": func(t *testing.T, b *binaryRelease) {
			m, _ := json.Marshal(delta.Manifest{Version: "1.9", Patches: []delta.Patch{b.patch}})
			b.f.put(b.rel, delta.ManifestName, m)
		},
		"manifest not json": func(t *testing.T, b *binaryRelease) {
			b.f.put(b.rel, delta.ManifestName, []byte("<html>"))
		},
		"patch file outside the folder": func(t *testing.T, b *binaryRelease) {
			p := b.patch
			p.File = "../" + p.File
			b.rel.Assets[p.File] = b.rel.Assets[b.patch.File]
			b.f.putManifest(t, b.rel, p)
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			b := newBinaryRelease(t)
			breakIt(t, b)
			old := retryWaits
			retryWaits = []time.Duration{time.Millisecond}
			t.Cleanup(func() { retryWaits = old })
			b.stage(t, context.Background())
			if n := b.f.asked(delta.ManifestName); n == 0 {
				t.Error("the manifest wasn't asked for: no patch was tried")
			}
			if n := b.f.asked(b.name); n != 1 {
				t.Errorf("the whole file was asked for %d times", n)
			}
		})
	}
}

// A release with no patches (one from before them) is downloaded whole.
func TestReleaseWithoutPatches(t *testing.T) {
	b := newBinaryRelease(t)
	delete(b.rel.Assets, delta.ManifestName)
	b.stage(t, context.Background())
	if n := b.f.asked(delta.ManifestName) + b.f.asked(b.patch.File); n != 0 {
		t.Errorf("asked for a patch %d times", n)
	}
	if n := b.f.asked(b.name); n != 1 {
		t.Errorf("the whole file was asked for %d times", n)
	}
}

// An update another magpie pushed is the whole file, and nothing is
// fetched for it.
func TestPushedUpdateTakesNoPatch(t *testing.T) {
	b := newBinaryRelease(t)
	pushed := filepath.Join(t.TempDir(), "pushed")
	if err := os.WriteFile(pushed, b.target, 0o644); err != nil {
		t.Fatal(err)
	}
	b.stage(t, WithPushed(context.Background(), b.rel, b.name, pushed))
	for _, n := range []string{delta.ManifestName, b.patch.File, b.name} {
		if b.f.asked(n) != 0 {
			t.Errorf("%s was fetched", n)
		}
	}
}

// A Mac updated from the app a release has a patch from takes the patch
// of the app's files, unpacks it, and checks its signature as an app from
// the zip; a patch that doesn't make the app falls back to the zip.
func TestAppUpdateTakesThePatch(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ditto and codesign")
	}
	stubUnregister(t)
	for _, broken := range []bool{false, true} {
		root := t.TempDir()
		f := newFiles(t)
		src := filepath.Join(root, "src")
		fakeApp(t, filepath.Join(src, "magpie.app"), "2.0")
		zip := filepath.Join(root, "a.zip")
		cmd := exec.Command("ditto", "-c", "-k", "--keepParent", "magpie.app", zip)
		cmd.Dir = src
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ditto: %v: %s", err, b)
		}
		zb, err := os.ReadFile(zip)
		if err != nil {
			t.Fatal(err)
		}
		bundle := filepath.Join(root, "Applications", "magpie.app")
		fakeApp(t, bundle, "1.0")
		rel := &Release{Version: "2.0", Assets: map[string]Asset{}}
		f.put(rel, AppAsset(), zb)
		// as build/delta makes it: from the Tree of the app installed to
		// the Tree of the app in the zip
		oldTree, err := delta.TreeOf(bundle)
		if err != nil {
			t.Fatal(err)
		}
		newTree, err := delta.TreeOfZip(zip)
		if err != nil {
			t.Fatal(err)
		}
		target := newTree
		if broken {
			target = append(bytes.Clone(newTree), 'x')
		}
		p := delta.Patch{Asset: AppAsset(), From: "1.0", File: delta.FileName(AppAsset(), "1.0"), Base: sumOf(oldTree), Target: sumOf(newTree), Tree: true}
		f.put(rel, p.File, makePatch(t, oldTree, target))
		f.putManifest(t, rel, p)

		staged, err := Stage(context.Background(), rel, bundle)
		if err != nil {
			t.Fatal(err)
		}
		if n := f.asked(p.File); n != 1 {
			t.Errorf("broken %v: the patch was asked for %d times", broken, n)
		}
		if n, want := f.asked(AppAsset()), map[bool]int{false: 0, true: 1}[broken]; n != want {
			t.Errorf("broken %v: the zip was asked for %d times, want %d", broken, n, want)
		}
		got, err := delta.TreeOf(staged)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, newTree) {
			t.Fatalf("broken %v: the staged app isn't the zip's", broken)
		}
		if b, err := exec.Command("codesign", "--verify", "--deep", "--strict", staged).CombinedOutput(); err != nil {
			t.Fatalf("broken %v: the staged app's signature: %v: %s", broken, err, b)
		}
		es, _ := os.ReadDir(filepath.Dir(staged))
		for _, e := range es {
			if e.Name() != stagedName && !(broken && e.Name() == AppAsset()) {
				t.Errorf("broken %v: left beside the app: %s", broken, e.Name())
			}
		}
		if err := Install(staged, bundle); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(bundle, "Contents", "Info.plist")); !strings.Contains(string(b), "<string>2.0</string>") {
			t.Errorf("broken %v: the new app isn't in place", broken)
		}
	}
}

// An app whose signature a patch broke is refused as one from a zip is.
func TestPatchedAppSignatureChecked(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ditto and codesign")
	}
	stubUnregister(t)
	root := t.TempDir()
	f := newFiles(t)
	src := filepath.Join(root, "src", "magpie.app")
	fakeApp(t, src, "2.0")
	// changed after it was signed
	if err := os.WriteFile(filepath.Join(src, "Contents", "MacOS", "magpie"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(root, "Applications", "magpie.app")
	fakeApp(t, bundle, "1.0")
	rel := &Release{Version: "2.0", Assets: map[string]Asset{}}
	f.put(rel, AppAsset(), []byte("the zip"))
	oldTree, _ := delta.TreeOf(bundle)
	newTree, err := delta.TreeOf(src)
	if err != nil {
		t.Fatal(err)
	}
	p := delta.Patch{Asset: AppAsset(), From: "1.0", File: delta.FileName(AppAsset(), "1.0"), Base: sumOf(oldTree), Target: sumOf(newTree), Tree: true}
	f.put(rel, p.File, makePatch(t, oldTree, newTree))
	f.putManifest(t, rel, p)
	if _, err := Stage(context.Background(), rel, bundle); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("a patched app with a broken signature was staged: %v", err)
	}
	if f.asked(AppAsset()) != 0 {
		t.Error("the zip was downloaded after the patch made the app")
	}
}
