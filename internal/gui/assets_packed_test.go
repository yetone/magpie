//go:build packedassets

package gui

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/jsascii"
	"github.com/yetone/magpie/internal/zipzstd"
)

// The packed UI must be the tree's: every file, byte for byte but for the
// scripts written in ASCII (internal/jsascii), and no other.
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
		a, _ := fs.ReadFile(tree, n)
		if jsascii.Of(n) {
			a = jsascii.Escape(a)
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
