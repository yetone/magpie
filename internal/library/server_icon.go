package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
)

// A server's own icon (@qingnianxiaozhe on X: a local server with no icon
// of its own) is a picture the user picked on this computer. It is kept in
// magpie's own folder, named after its content, and Server.OwnIcon names
// it. It wins over the icon found for the server (serverIcon); taken away,
// that one shows again. It is this computer's alone: a sync or a backup
// never carries it, one coming in keeps it, and it is never given to an
// agent or sent anywhere. A picture no server names any more is deleted
// after each change (pruneServerIcons).

// MaxServerIcon is the largest picture taken for a server's icon.
const MaxServerIcon = 4 << 20

// maxServerIconSVG is the largest SVG taken: it is kept as it comes,
// cleaned, so it is held to less than a picture that is scaled down.
const maxServerIconSVG = 512 << 10

// serverIconSide is the longest side, in pixels, a picture is kept at:
// the page draws a server's icon at 20 to 40 points, so 256 is sharp at a
// 250% display.
const serverIconSide = 256

// serverIconPixels is the most pixels a picture may hold to be decoded: a
// small file can hold a huge PNG.
const serverIconPixels = 64 << 20

// ownIconPrefix marks a server's own icon in the Icon the page is given.
const ownIconPrefix = "own:"

var ownIconName = lazyre.New(`^[0-9a-f]{16}\.(png|svg)$`)

// ServerIconDir is where servers' own icons are kept.
func ServerIconDir() string { return filepath.Join(settings.Dir(), "mcp-icons") }

// ServerIconFile is the path of a server's own icon by its name, and its
// type; "" for a name ownIconPicture didn't make, or one not on disk, so
// a request can't reach outside the folder.
func ServerIconFile(name string) (path, ctype string) {
	if !ownIconName.MatchString(name) {
		return "", ""
	}
	p := filepath.Join(ServerIconDir(), name)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return "", ""
	}
	if strings.HasSuffix(name, ".svg") {
		return p, "image/svg+xml"
	}
	return p, "image/png"
}

// ownIconPicture is b as it is kept for a server's icon, and the file's
// extension. A PNG, JPEG or WebP is decoded and written again as a PNG no
// longer than serverIconSide on a side, so nothing in the file but its
// pixels is kept. An SVG is cleaned of all that runs or reaches out
// (artifact.SanitizeSVG). Anything else is refused.
func ownIconPicture(b []byte) ([]byte, string, error) {
	if len(b) == 0 {
		return nil, "", errors.New("the picture is empty")
	}
	if len(b) > MaxServerIcon {
		return nil, "", fmt.Errorf("the picture is over %d MB; pick a smaller one", MaxServerIcon>>20)
	}
	switch http.DetectContentType(b) {
	case "image/png", "image/jpeg", "image/webp":
		return ownIconRaster(b)
	}
	if isSVG(b) {
		if len(b) > maxServerIconSVG {
			return nil, "", fmt.Errorf("the SVG is over %d KB; pick a smaller one", maxServerIconSVG>>10)
		}
		out, err := artifact.SanitizeSVG(b)
		if err != nil {
			return nil, "", fmt.Errorf("the SVG can't be used: %w", err)
		}
		return out, "svg", nil
	}
	return nil, "", errors.New("not a picture magpie takes for an icon: use PNG, JPEG, WebP or SVG")
}

// isSVG: an XML document whose first element is <svg>, by its head.
func isSVG(b []byte) bool {
	head := bytes.ToLower(bytes.TrimSpace(bytes.TrimPrefix(b[:min(len(b), 4096)], []byte("\xef\xbb\xbf"))))
	return bytes.HasPrefix(head, []byte("<")) && bytes.Contains(head, []byte("<svg"))
}

func ownIconRaster(b []byte) ([]byte, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, "", fmt.Errorf("the picture can't be read: %w", err)
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 || w > serverIconPixels/max(h, 1) {
		return nil, "", errors.New("the picture is too large to read; pick a smaller one")
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, "", fmt.Errorf("the picture can't be read: %w", err)
	}
	sw, sh := w, h
	if max(w, h) > serverIconSide {
		sw, sh = serverIconSide, max(1, h*serverIconSide/w)
		if h > w {
			sw, sh = max(1, w*serverIconSide/h), serverIconSide
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, "", err
	}
	return out.Bytes(), "png", nil
}

// keepServerIcon writes a picture ownIconPicture made into the icons'
// folder, through a temporary file renamed in, and returns its name.
func keepServerIcon(data []byte, ext string) (string, error) {
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:8]) + "." + ext
	dir := ServerIconDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
		return name, nil
	}
	tmp, err := os.CreateTemp(dir, ".icon-*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return "", werr
	}
	return name, nil
}

// SetServerIcon gives the server name the picture b as its own icon, in
// place of the one found for it; with no b it goes back to that one.
func SetServerIcon(name string, b []byte) (*Result, error) {
	var data []byte
	var ext string
	if len(b) > 0 {
		var err error
		if data, ext, err = ownIconPicture(b); err != nil {
			return nil, err
		}
	}
	return changeMCP(func(l *Library) error {
		s := l.server(name)
		if s == nil {
			return fmt.Errorf("no server called %s", name)
		}
		if data == nil {
			s.OwnIcon = ""
			return nil
		}
		f, err := keepServerIcon(data, ext)
		if err != nil {
			return err
		}
		s.OwnIcon = f
		return nil
	})
}

// ownIcon is the Icon the page is given for a server's own icon, "" when
// it has none or its file is gone.
func ownIcon(s *Server) string {
	if s.OwnIcon == "" {
		return ""
	}
	if p, _ := ServerIconFile(s.OwnIcon); p == "" {
		return ""
	}
	return ownIconPrefix + s.OwnIcon
}

// pruneServerIcons deletes the pictures no server here names any more:
// the server was removed, or its icon changed or taken away. A temporary
// file an hour old, left by a write that didn't finish, goes too.
func pruneServerIcons(l *Library) {
	ents, err := os.ReadDir(ServerIconDir())
	if err != nil {
		return
	}
	var used []string
	for _, s := range append(slices.Clone(l.MCP), l.Away...) {
		if s.OwnIcon != "" {
			used = append(used, s.OwnIcon)
		}
	}
	for _, e := range ents {
		n := e.Name()
		switch {
		case ownIconName.MatchString(n) && !slices.Contains(used, n):
		case strings.HasPrefix(n, ".icon-"):
			if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < time.Hour {
				continue
			}
		default:
			continue
		}
		os.Remove(filepath.Join(ServerIconDir(), n))
	}
}
