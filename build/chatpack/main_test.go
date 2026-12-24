package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/zipzstd"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const release = "../../internal/gateway/chatpage/chat-demo-v0.1.1.zip"

// The release packs to the same bytes twice, with every file but KaTeX's
// 20 woff and 20 ttf fonts, each the release's bytes, its text as
// Zstandard; and smaller than the release.
func TestPackTheRelease(t *testing.T) {
	names, files, err := read(release)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "chat.zip")
	if err := pack(release, out); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(out)
	if err := pack(release, out); err != nil {
		t.Fatal(err)
	}
	if second, _ := os.ReadFile(out); !bytes.Equal(first, second) {
		t.Fatal("the release packed to different bytes")
	}
	zr, err := zip.NewReader(bytes.NewReader(first), int64(len(first)))
	if err != nil {
		t.Fatal(err)
	}
	zipzstd.Register(zr)
	packed := map[string]bool{}
	for _, f := range zr.File {
		want, ok := files[f.Name]
		if !ok {
			t.Fatalf("packed %s, which the release hasn't", f.Name)
		}
		packed[f.Name] = true
		if ext := path.Ext(f.Name); (ext == ".js" || ext == ".css" || ext == ".html") && f.Method != zipzstd.Method {
			t.Errorf("%s: method %d, not Zstandard", f.Name, f.Method)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: unpacked %d bytes (err %v), the release has %d", f.Name, len(got), err, len(want))
		}
	}
	var woff, ttf int
	for _, n := range names {
		if packed[n] {
			continue
		}
		switch {
		case strings.HasPrefix(n, "static/media/KaTeX_") && path.Ext(n) == ".woff":
			woff++
		case strings.HasPrefix(n, "static/media/KaTeX_") && path.Ext(n) == ".ttf":
			ttf++
		default:
			t.Errorf("left out %s", n)
		}
	}
	if woff != 20 || ttf != 20 {
		t.Fatalf("left out %d woff and %d ttf, want 20 of each", woff, ttf)
	}
	rel, _ := os.Stat(release)
	if int64(len(first)) > rel.Size()-500_000 {
		t.Fatalf("packed to %d bytes, the release is %d", len(first), rel.Size())
	}
}

// A font a script names, or one a style lists before its woff2, is kept
// out of unloaded: a browser may ask for it.
func TestUnloadedKeepsWhatLoads(t *testing.T) {
	const (
		w2  = "static/media/KaTeX_Main-Bold.aaaaaaaa.woff2"
		w   = "static/media/KaTeX_Main-Bold.bbbbbbbb.woff"
		ttf = "static/media/KaTeX_Main-Bold.cccccccc.ttf"
	)
	face := func(urls ...string) []byte {
		var s []string
		for _, u := range urls {
			f := strings.TrimPrefix(path.Ext(u), ".")
			if f == "ttf" {
				f = "truetype"
			}
			s = append(s, "url(../../../"+u+`)format("`+f+`")`)
		}
		return []byte("@font-face{font-family:KaTeX_Main;src:" + strings.Join(s, ",") + "}")
	}
	fonts := func(css []byte) map[string][]byte {
		return map[string][]byte{w2: {1}, w: {2}, ttf: {3}, "static/css/k.css": css}
	}
	got, err := unloaded(fonts(face(w2, w, ttf)))
	if err != nil || len(got) != 2 || got[0] != w || got[1] != ttf {
		t.Fatalf("woff2 first: unloaded %v, %v; want the woff and ttf", got, err)
	}
	if got, err := unloaded(fonts(face(w, w2, ttf))); err == nil {
		t.Fatalf("woff before woff2: unloaded %v", got)
	}
	f := fonts(face(w2, w, ttf))
	f["static/js/a.js"] = []byte(`new FontFace("x","url(` + path.Base(ttf) + `)")`)
	if got, err := unloaded(f); err == nil {
		t.Fatalf("a script names the ttf: unloaded %v", got)
	}
	f = fonts(append(face(w2, w, ttf), []byte(`.x{background:url(`+path.Base(w)+`)}`)...))
	if got, err := unloaded(f); err == nil {
		t.Fatalf("a style names the woff outside @font-face: unloaded %v", got)
	}
	f = fonts(face(w, ttf))
	delete(f, w2)
	if got, err := unloaded(f); err != nil || len(got) != 0 {
		t.Fatalf("no woff2: unloaded %v, %v", got, err)
	}
}
