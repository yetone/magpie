package clientapp

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestBundleOf(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Cherry Studio.app/Contents/MacOS/Cherry Studio":                                                     "/Applications/Cherry Studio.app",
		"/Applications/Cherry Studio.app/Contents/Frameworks/Cherry Studio Helper.app/Contents/MacOS/Cherry Studio Helper": "/Applications/Cherry Studio.app",
		"/opt/homebrew/bin/node": "",
		"/Users/a/x.app":         "/Users/a/x.app",
	} {
		if got := bundleOf(exe); got != filepath.FromSlash(want) {
			t.Errorf("bundleOf(%q) = %q, want %q", exe, got, want)
		}
	}
}

// icns is an .icns holding one PNG picture of size pixels.
func icns(t *testing.T, size int) []byte {
	t.Helper()
	var p bytes.Buffer
	if err := png.Encode(&p, image.NewNRGBA(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	b.WriteString("icns")
	binary.Write(&b, binary.BigEndian, uint32(8+8+p.Len()))
	b.WriteString("ic08")
	binary.Write(&b, binary.BigEndian, uint32(8+p.Len()))
	b.Write(p.Bytes())
	return b.Bytes()
}

func bundle(t *testing.T, name, plist string, icon []byte, iconFile string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name+".app")
	res := filepath.Join(dir, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if icon != nil {
		if err := os.WriteFile(filepath.Join(res, iconFile), icon, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBundleApp(t *testing.T) {
	xml := func(pairs string) string {
		return `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` + pairs + `</dict></plist>`
	}
	b := bundle(t, "Cherry Studio", xml(`<key>CFBundleName</key><string>Cherry</string>
	<key>CFBundleDisplayName</key>
	<string>Cherry Studio &amp; Co</string><key>CFBundleIconFile</key><string>icon</string>`), icns(t, 512), "icon.icns")
	a, ok := bundleApp(b)
	if !ok || a.Name != "Cherry Studio & Co" {
		t.Fatalf("bundleApp = %q, %v; want the display name", a.Name, ok)
	}
	img, err := png.Decode(bytes.NewReader(a.Icon))
	if err != nil || img.Bounds().Dx() != 128 {
		t.Fatalf("icon: %v, %v; want a 128px PNG", err, img)
	}

	b = bundle(t, "Chatbox", xml(`<key>CFBundleDisplayName</key><string>$(PRODUCT_NAME)</string><key>CFBundleName</key><string>Chatbox CE</string>`), icns(t, 64), "Chatbox.icns")
	if a, ok := bundleApp(b); !ok || a.Name != "Chatbox CE" || a.Icon == nil {
		t.Errorf("an unexpanded display name: %q, %v, icon %d bytes; want CFBundleName and the bundle-named icon", a.Name, ok, len(a.Icon))
	}

	b = bundle(t, "Binary App", "bplist00\x00\x01", nil, "")
	if a, ok := bundleApp(b); !ok || a.Name != "Binary App" || a.Icon != nil {
		t.Errorf("a binary plist: %q, %v; want the folder's name", a.Name, ok)
	}

	if _, ok := bundleApp(filepath.Join(t.TempDir(), "Gone.app")); ok {
		t.Error("a bundle with no Info.plist named an app")
	}
}
