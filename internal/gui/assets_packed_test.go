//go:build packedassets

package gui

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/cssslim"
	"github.com/yetone/magpie/internal/jsascii"
	"github.com/yetone/magpie/internal/jsslim"
	"github.com/yetone/magpie/internal/zipzstd"
)

// The packed UI must be the tree's: every file, byte for byte but for the
// scripts without their comments (internal/jsslim) and in ASCII
// (internal/jsascii), and no other.
// Run after `go run ./build/assetpack internal/gui/assets internal/gui/assets.zip`.
func TestPackedAssetsAreTheTree(t *testing.T) {
	tree := os.DirFS("assets")
	var want []string
	fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			want = append(want, p)
		}
		return nil
	})
	if len(want) < 100 {
		t.Fatalf("only %d files in the tree", len(want))
	}
	var got []string
	fs.WalkDir(assets, "assets", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			got = append(got, p[len("assets/"):])
		}
		return nil
	})
	sort.Strings(want)
	sort.Strings(got)
	if len(got) != len(want) {
		t.Fatalf("packed has %d files, the tree %d", len(got), len(want))
	}
	for i, n := range want {
		if got[i] != n {
			t.Fatalf("file %d: packed %q, tree %q", i, got[i], n)
		}
		a, err := fs.ReadFile(tree, n)
		if err != nil {
			t.Fatal(err)
		}
		if jsascii.Of(n) {
			if a, err = jsslim.Slim(n, a); err != nil {
				t.Fatal(err)
			}
			a = jsascii.Escape(a)
		}
		if cssslim.Of(n) {
			a = cssslim.Slim(a)
		}
		b, err := assets.ReadFile("assets/" + n)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s differs from the tree (err %v)", n, err)
		}
	}
}

// The page is served as the tree's was: index at /, a range of a video, 404.
func TestPackedAssetsServe(t *testing.T) {
	h := http.FileServer(http.FS(staticFS()))
	get := func(path, rng string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	idx, _ := os.ReadFile("assets/index.html")
	if w := get("/", ""); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), idx) {
		t.Fatalf("/ gave %d, %d bytes (index.html is %d)", w.Code, w.Body.Len(), len(idx))
	}
	webm, _ := os.ReadFile("assets/plugins/redact/xq_light.webm")
	w := get("/plugins/redact/xq_light.webm", "bytes=100-199")
	if w.Code != 206 || !bytes.Equal(w.Body.Bytes(), webm[100:200]) {
		t.Fatalf("range of the video gave %d, %d bytes", w.Code, w.Body.Len())
	}
	if w := get("/nope.js", ""); w.Code != 404 {
		t.Fatalf("a missing file gave %d", w.Code)
	}
	if lm := get("/app.js", "").Header().Get("Last-Modified"); lm != "" {
		t.Fatalf("Last-Modified %q: an embedded file has none", lm)
	}
}

// A large file isn't kept once it is read, a small one is, and a 304
// unpacks nothing: the page's scripts held ~10 MB of heap for good.
func TestPackedAssetsKeepOnlySmall(t *testing.T) {
	kept := func(name string) bool {
		assets.mu.Lock()
		defer assets.mu.Unlock()
		_, ok := assets.files[name]
		return ok
	}
	big, small := "assets/i18n.js", "assets/icons/ai21.svg"
	if st, err := fs.Stat(assets, small); err != nil || st.Size() >= keptUnder {
		t.Fatalf("%s isn't a small file here: %v", small, err)
	}
	for _, n := range []string{big, small} {
		if _, err := assets.ReadFile(n); err != nil {
			t.Fatal(err)
		}
	}
	if kept(big) || !kept(small) {
		t.Fatalf("kept: %s %v, %s %v", big, kept(big), small, kept(small))
	}
	h := http.FileServer(http.FS(staticFS()))
	assets.mu.Lock()
	before := assets.unpacked
	assets.mu.Unlock()
	r := httptest.NewRequest("GET", "/i18n.js", nil)
	r.Header.Set("If-None-Match", `"x"`)
	w := httptest.NewRecorder()
	w.Header().Set("ETag", `"x"`)
	h.ServeHTTP(w, r)
	assets.mu.Lock()
	after := assets.unpacked
	assets.mu.Unlock()
	if w.Code != http.StatusNotModified || after != before {
		t.Fatalf("a 304 for i18n.js: code %d, unpacked %d times", w.Code, after-before)
	}
	want, _ := os.ReadFile("assets/i18n.js")
	if w := packedGet(h, "/i18n.js"); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) {
		t.Fatalf("i18n.js gave %d, %d bytes", w.Code, w.Body.Len())
	}
}

// The hash the zip says of a file is that of the bytes the file gives, which
// the page names it by and a browser keeps it by for good.
func TestPackedSumsAreTheFiles(t *testing.T) {
	n := 0
	err := fs.WalkDir(staticFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		b, err := fs.ReadFile(staticFS(), p)
		if err != nil {
			return err
		}
		if sum, ok := packedSum(p); !ok || sum != sha256.Sum256(b) {
			t.Errorf("%s: the zip says %x (%v), its bytes are %x", p, sum, ok, sha256.Sum256(b))
		}
		return nil
	})
	if err != nil || n < 100 {
		t.Fatalf("%d files, %v", n, err)
	}
	for _, name := range []string{"plugins", "no-such.js", "", "."} {
		if sum, ok := packedSum(name); ok {
			t.Errorf("packedSum(%q) = %x, and it isn't a file", name, sum)
		}
	}
}

// A page load names every script and style by its hash and unpacks none of
// them for it: only the page itself, and the words files it cuts to the
// reader's language. Hashing them unpacked 7.5 MB, most of which the browser
// then asked for again.
func TestPageLoadUnpacksNoScriptToNameIt(t *testing.T) {
	words, scripts := 0, 0
	fs.WalkDir(staticFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && isWords(p) {
			words++
		} else if err == nil && strings.HasSuffix(p, ".js") {
			scripts++
		}
		return nil
	})
	staticSums.Clear()
	letGoAssets()
	assets.mu.Lock()
	before := assets.unpacked
	assets.mu.Unlock()
	w := packedGet(revalidated(http.FileServer(http.FS(staticFS()))), "/")
	assets.mu.Lock()
	n := assets.unpacked - before
	assets.mu.Unlock()
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`src="app.js?v=`)) || scripts < 50 {
		t.Fatalf("the page: %d, %d bytes; %d scripts", w.Code, w.Body.Len(), scripts)
	}
	if n > words+1 {
		t.Fatalf("a page load unpacked %d files, want at most the page and its %d words files", n, words)
	}
}

// An image is stored as it is, and read from the zip itself with no copy
// kept; what a caller does to the bytes ReadFile gave it stays its own.
func TestPackedImageIsTheZipsOwn(t *testing.T) {
	const name = "icons/apple-touch-icon.png"
	want, err := os.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	letGoAssets()
	b, err := assets.ReadFile("assets/" + name)
	if err != nil || !bytes.Equal(b, want) {
		t.Fatalf("%s: %d bytes, want %d; %v", name, len(b), len(want), err)
	}
	clear(b)
	if b, err = assets.ReadFile("assets/" + name); err != nil || !bytes.Equal(b, want) {
		t.Fatalf("%s isn't the tree's after a caller cleared its bytes; %v", name, err)
	}
	if w := packedGet(http.FileServer(http.FS(staticFS())), "/"+name); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) {
		t.Fatalf("%s served: %d, %d bytes", name, w.Code, w.Body.Len())
	}
	assets.mu.Lock()
	defer assets.mu.Unlock()
	if _, ok := assets.files["assets/"+name]; ok {
		t.Errorf("%s is kept beside the zip it is stored in", name)
	}
}

// A folder reads as one, and what isn't there isn't.
func TestPackedFoldersAndMissing(t *testing.T) {
	if es, err := fs.ReadDir(assets, "assets/plugins"); err != nil || len(es) < 5 {
		t.Errorf("assets/plugins: %d entries, %v", len(es), err)
	}
	if st, err := fs.Stat(assets, "assets/plugins"); err != nil || !st.IsDir() {
		t.Errorf("assets/plugins isn't a folder: %v", err)
	}
	if b, err := assets.ReadFile("assets/plugins"); err == nil {
		t.Errorf("a folder read as %d bytes", len(b))
	}
	for _, n := range []string{"assets/no-such.js", "assets/app.js/x", "assets/app.j", "zz"} {
		if _, err := assets.ReadFile(n); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadFile(%q): %v, want not found", n, err)
		}
		if _, err := assets.Open(n); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open(%q): %v, want not found", n, err)
		}
	}
}

// Every script, style and svg is packed as Zstandard (build/assetpack),
// which reader registers: a deflated one is the 0.7MB the release grew by
// before, and a method nothing registers fails only when its page loads.
func TestPackedTextIsZstd(t *testing.T) {
	zr, err := assets.reader()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		switch path.Ext(f.Name) {
		case ".js", ".css", ".svg", ".html", ".json":
			n++
			if f.Method != zipzstd.Method {
				t.Errorf("%s is packed with method %d, not Zstandard", f.Name, f.Method)
			}
		}
	}
	if n < 100 {
		t.Fatalf("only %d scripts, styles and svgs packed", n)
	}
}

func packedGet(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

// The app's page gone, the small files kept unpacked for it go too, and
// each is unpacked again, the same, when it is next asked.
func TestPackedAssetsLetGoWithThePage(t *testing.T) {
	const small = "assets/icons/ai21.svg"
	want, err := assets.ReadFile(small)
	if err != nil {
		t.Fatal(err)
	}
	kept := func() bool {
		assets.mu.Lock()
		defer assets.mu.Unlock()
		return len(assets.files) > 0
	}
	if !kept() {
		t.Fatal("no small file kept")
	}
	old := pageAwayFor
	pageAwayFor = 20 * time.Millisecond
	t.Cleanup(func() { pageAwayFor = old })
	awayPage()
	for deadline := time.Now().Add(10 * time.Second); kept(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("small files still kept after the page went away")
		}
	}
	if got, err := assets.ReadFile(small); err != nil || !bytes.Equal(got, want) || !kept() {
		t.Fatalf("read again: %d bytes, %v", len(got), err)
	}
}
