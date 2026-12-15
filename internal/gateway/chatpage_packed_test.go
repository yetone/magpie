//go:build packedassets

package gateway

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path"
	"regexp"
	"testing"

	"github.com/yetone/magpie/internal/zipzstd"
)

// chatDemoRelease is the release's zip, from the tree: a release build
// embeds it packed (build/chatpack).
func chatDemoRelease(t *testing.T) []byte {
	b, err := os.ReadFile("chatpage/chat-demo-v0.1.1.zip")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func chatZipFiles(t *testing.T, b []byte) map[string][]byte {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	zipzstd.Register(zr)
	files := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name], err = io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}
	return files
}

// The packed page is the release's files, each as published, less only
// .woff and .ttf fonts with a .woff2 of the same font beside them, and
// smaller than the release.
func TestChatPagePackedIsTheRelease(t *testing.T) {
	rel := chatDemoRelease(t)
	want, got := chatZipFiles(t, rel), chatZipFiles(t, chatDemoZip)
	font := regexp.MustCompile(`^(.+)\.[0-9a-f]{8}\.(woff|ttf)$`)
	woff2 := map[string]bool{}
	for n := range want {
		if m := regexp.MustCompile(`^(.+)\.[0-9a-f]{8}\.woff2$`).FindStringSubmatch(n); m != nil {
			woff2[m[1]] = true
		}
	}
	left := 0
	for n, b := range want {
		g, ok := got[n]
		if !ok {
			if m := font.FindStringSubmatch(n); m == nil || !woff2[m[1]] {
				t.Errorf("left out %s, not a font with a woff2", n)
			}
			left++
			continue
		}
		if !bytes.Equal(g, b) {
			t.Errorf("%s: %d bytes, the release has %d", n, len(g), len(b))
		}
	}
	if len(got)+left != len(want) {
		t.Fatalf("packed %d files and left out %d, the release has %d", len(got), left, len(want))
	}
	if left == 0 || len(chatDemoZip) >= len(rel) {
		t.Fatalf("left out %d files, %d bytes against the release's %d", left, len(chatDemoZip), len(rel))
	}
	files, err := chatPageFiles()
	if err != nil {
		t.Fatal(err)
	}
	for n := range files {
		if path.Ext(n) == ".woff2" {
			return
		}
	}
	t.Fatal("no woff2 is served")
}
