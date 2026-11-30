package library

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.NRGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// a 1×1 lossless WebP
const webp1x1 = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

// A picture is kept as a PNG no longer than 256 on a side, whatever it
// came as, so nothing but its pixels is kept.
func TestServerIconPictureScaled(t *testing.T) {
	big := pngOf(t, 1024, 512)
	// text after the picture's end goes with the rewrite
	big = append(big, []byte("<script>alert(1)</script>")...)
	var jp bytes.Buffer
	if err := jpeg.Encode(&jp, image.NewRGBA(image.Rect(0, 0, 300, 600)), nil); err != nil {
		t.Fatal(err)
	}
	wp, _ := base64.StdEncoding.DecodeString(webp1x1)
	for _, c := range []struct {
		name string
		in   []byte
		w, h int
	}{{"png", big, 256, 128}, {"jpeg", jp.Bytes(), 128, 256}, {"webp", wp, 1, 1}, {"small png", pngOf(t, 40, 30), 40, 30}} {
		out, ext, err := ownIconPicture(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if ext != "png" || http0(out) != "png" {
			t.Fatalf("%s: kept as %q", c.name, ext)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != c.w || cfg.Height != c.h {
			t.Fatalf("%s: kept at %dx%d (%v), want %dx%d", c.name, cfg.Width, cfg.Height, err, c.w, c.h)
		}
		if bytes.Contains(out, []byte("script")) {
			t.Fatalf("%s: what followed the picture was kept", c.name)
		}
	}
}

func http0(b []byte) string {
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return "png"
	}
	return ""
}

// An SVG that would run script or reach out is cleaned before it is kept.
func TestServerIconHostileSVG(t *testing.T) {
	in := `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 10 10" onload="alert(1)">
<script>alert(2)</script>
<foreignObject><iframe xmlns="http://www.w3.org/1999/xhtml" src="https://evil.example/"></iframe></foreignObject>
<style>@import url(https://evil.example/x.css);</style>
<a href="java&#9;script:alert(3)"><rect width="10" height="10" fill="red" onclick="alert(4)"/></a>
<use xlink:href="https://evil.example/s.svg#x"/>
<image href="data:image/svg+xml;base64,PHN2Zz48c2NyaXB0PmFsZXJ0KDUpPC9zY3JpcHQ+PC9zdmc+"/>
<circle cx="5" cy="5" r="3" fill="blue"/>
</svg>`
	out, ext, err := ownIconPicture([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if ext != "svg" {
		t.Fatalf("kept as %q", ext)
	}
	low := strings.ToLower(string(out))
	for _, bad := range []string{"script", "onload", "onclick", "foreignobject", "iframe", "evil.example", "data:", "<style"} {
		if strings.Contains(low, bad) {
			t.Errorf("the kept SVG still has %q:\n%s", bad, out)
		}
	}
	if !strings.Contains(low, "<circle") {
		t.Errorf("the drawing itself was lost:\n%s", out)
	}
	// one that isn't an SVG at all under its <svg is refused
	if _, _, err := ownIconPicture([]byte("<svg><unclosed")); err == nil {
		t.Error("a broken SVG was kept")
	}
}

// pngClaiming is a PNG whose header says w×h, with no pixels behind it.
func pngClaiming(t *testing.T, w, h uint32) []byte {
	t.Helper()
	b := pngOf(t, 1, 1)
	// the IHDR chunk follows the 8-byte signature: length, type, data, crc
	binary.BigEndian.PutUint32(b[16:], w)
	binary.BigEndian.PutUint32(b[20:], h)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

// What is too big, or not a picture magpie takes, is refused.
func TestServerIconRefused(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	over := append(pngOf(t, 8, 8), make([]byte, MaxServerIcon)...)
	bigSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><desc>` + strings.Repeat("a", maxServerIconSVG) + `</desc></svg>`)
	for name, b := range map[string][]byte{
		"empty":        nil,
		"over 4 MB":    over,
		"SVG over cap": bigSVG,
		"gif":          gif,
		"text":         []byte("hello, not a picture"),
		"html":         []byte("<html><body><script>alert(1)</script></body></html>"),
		"pixel bomb":   pngClaiming(t, 100000, 100000),
		"no pixels":    pngClaiming(t, 0, 10),
	} {
		if out, _, err := ownIconPicture(b); err == nil {
			t.Errorf("%s: kept (%d bytes)", name, len(out))
		}
	}
	sandbox(t)
	if _, err := SetServerIcon("nobody", pngOf(t, 4, 4)); err == nil {
		t.Error("an icon was given to a server the library doesn't have")
	}
	ok(t)(SaveServer("", Server{Name: "mine", Transport: "stdio", Command: "/opt/mine/mcp", Agents: []string{"claude"}}))
	if _, err := SetServerIcon("mine", over); err == nil {
		t.Error("an oversize picture was taken")
	}
	if s := serverIn(t, "mine"); s.OwnIcon != "" {
		t.Errorf("a refused picture was set: %q", s.OwnIcon)
	}
	for _, n := range []string{"../library.json", "0123456789abcdef.gif", "0123456789ABCDEF.png", "0123456789abcdef.png/", "x.png", ""} {
		if p, _ := ServerIconFile(n); p != "" {
			t.Errorf("%q reaches %s", n, p)
		}
	}
}

func iconOf(t *testing.T, name string) string {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Servers {
		if s.Name == name {
			return s.Icon
		}
	}
	t.Fatalf("no server %s", name)
	return ""
}

func iconFiles(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(ServerIconDir())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// A server's own icon wins over the one found for it; taken away, that one
// shows again; replaced or with its server removed, its file is deleted.
// Saving the server from its editor keeps it.
func TestServerOwnIcon(t *testing.T) {
	sandbox(t)
	var m MarketServer
	for _, f := range featured {
		if f.ID == "context7" {
			m = f
		}
	}
	ok(t)(SaveServer("", Server{Name: m.ID, Transport: "stdio", Command: "/opt/mine/mcp", Agents: []string{"claude"}}))
	found := iconOf(t, m.ID)
	if found == "" || strings.HasPrefix(found, ownIconPrefix) {
		t.Fatalf("the icon found for %s: %q", m.ID, found)
	}
	ok(t)(SetServerIcon(m.ID, pngOf(t, 512, 512)))
	s := serverIn(t, m.ID)
	if s.OwnIcon == "" || iconOf(t, m.ID) != ownIconPrefix+s.OwnIcon {
		t.Fatalf("own icon %q, shown %q", s.OwnIcon, iconOf(t, m.ID))
	}
	if p, ct := ServerIconFile(s.OwnIcon); p == "" || ct != "image/png" || filepath.Dir(p) != ServerIconDir() {
		t.Fatalf("the kept file: %q %q", p, ct)
	}
	first := s.OwnIcon

	// the editor's Save keeps it, whatever the form sent
	e := *s
	e.OwnIcon = ""
	e.Note = "edited"
	ok(t)(SaveServer(m.ID, e))
	if got := serverIn(t, m.ID).OwnIcon; got != first {
		t.Fatalf("Save lost the own icon: %q", got)
	}
	// renamed, it goes with the server
	e.Name = "renamed"
	ok(t)(SaveServer(m.ID, e))
	if got := serverIn(t, "renamed").OwnIcon; got != first {
		t.Fatalf("a rename lost the own icon: %q", got)
	}
	e.Name = m.ID
	ok(t)(SaveServer("renamed", e))
	// a new server can't name a file it didn't pick
	ok(t)(SaveServer("", Server{Name: "new", Transport: "stdio", Command: "x", OwnIcon: first}))
	if got := serverIn(t, "new").OwnIcon; got != "" {
		t.Fatalf("a new server took an own icon from its form: %q", got)
	}

	// replaced: the old picture is deleted
	ok(t)(SetServerIcon(m.ID, []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="4" height="4"/></svg>`)))
	second := serverIn(t, m.ID).OwnIcon
	if !strings.HasSuffix(second, ".svg") || second == first {
		t.Fatalf("replaced by %q", second)
	}
	if got := iconFiles(t); len(got) != 1 || got[0] != second {
		t.Fatalf("the folder after a replace: %v", got)
	}

	// taken away: the icon found shows again, and the file goes
	ok(t)(SetServerIcon(m.ID, nil))
	if got := iconOf(t, m.ID); got != found {
		t.Fatalf("after Remove Custom Icon: %q, want %q", got, found)
	}
	if got := iconFiles(t); len(got) != 0 {
		t.Fatalf("the folder after a remove: %v", got)
	}

	// the server removed: so is its picture
	ok(t)(SetServerIcon(m.ID, pngOf(t, 8, 8)))
	if len(iconFiles(t)) != 1 {
		t.Fatal("no file kept")
	}
	ok(t)(RemoveServers([]string{m.ID}))
	if got := iconFiles(t); len(got) != 0 {
		t.Fatalf("the folder after the server was removed: %v", got)
	}
}

// A server's own icon is this computer's: a sync carries neither the field
// nor the picture, one coming in keeps what is here, and no agent's file
// names it.
func TestServerOwnIconStaysHere(t *testing.T) {
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "fs-mcp", Agents: []string{"claude"}}))
	theirs := carry(t)
	for _, s := range theirs.MCP {
		s.OwnIcon = "fedcba9876543210.png" // what another computer's would say, were it carried
	}

	h := sandbox(t)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "fs-mcp", Agents: []string{"claude", "codex"}}))
	ok(t)(SetServerIcon("fs", pngOf(t, 16, 16)))
	mine := serverIn(t, "fs").OwnIcon
	if mine == "" {
		t.Fatal("no own icon")
	}
	if b := mustJSON(t, carry(t)); strings.Contains(b, mine) || strings.Contains(b, "ownIcon") {
		t.Fatalf("a sync carries the own icon: %s", b)
	}
	ok(t)(Put(&theirs))
	if got := serverIn(t, "fs").OwnIcon; got != mine {
		t.Fatalf("a sync from another computer changed the icon here: %q, want %q", got, mine)
	}
	// and a server new from there brings none
	theirs.MCP = append(theirs.MCP, &Server{Name: "gh", Transport: "stdio", Command: "gh-mcp", Agents: []string{"claude"}, OwnIcon: "fedcba9876543210.png"})
	ok(t)(Put(&theirs))
	if got := serverIn(t, "gh"); got == nil || got.OwnIcon != "" {
		t.Fatalf("an incoming server's icon was taken: %+v", got)
	}
	stem := strings.TrimSuffix(mine, ".png")
	own := filepath.Clean(settings.Dir())
	filepath.WalkDir(h, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && filepath.Clean(p) == own {
			return filepath.SkipDir // magpie's own: library.json, the icons
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && (bytes.Contains(b, []byte(stem)) || bytes.Contains(b, []byte("ownIcon"))) {
			t.Errorf("%s names the own icon", p)
		}
		return nil
	})
}
