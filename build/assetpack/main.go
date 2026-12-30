// assetpack writes the GUI's assets as one zip, which a release build
// embeds in place of the tree (entries are under assets/, as go:embed names them) (-tags packedassets, internal/gui/assets_packed.go):
// the scripts, styles and svgs shrink to a quarter, where a Windows or Linux
// download is the raw binary. Usage: go run ./build/assetpack <assets dir> <out.zip>
//
// Each file that isn't compressed already is one Zstandard frame
// (internal/zipzstd): 3.0MB for the 12MB of scripts, styles and svgs, where
// deflate made 3.7MB. The packed reader registers its decoder
// (internal/gui/assets_packed.go).
//
// The page's scripts but its words go in without their comments and their
// indentation (internal/jsslim), more than a quarter of them, which WebKit
// would keep for as long as a window is open. A script that wouldn't read as
// the same one stops the build.
//
// They are written in ASCII too (internal/jsascii):
// WebKit then keeps each as the bytes it downloaded, where one … in a script
// made it keep the whole at two bytes a character for as long as a window is
// open. The page's own stylesheets go in without their comments and
// indentation, in ASCII (internal/cssslim).
//
// An entry's comment is the SHA-256 of its bytes, which the page names its
// files by: magpie needn't unpack them all to say it.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/cssslim"
	"github.com/yetone/magpie/internal/jsascii"
	"github.com/yetone/magpie/internal/jsslim"
	"github.com/yetone/magpie/internal/zipzstd"
)

// already compressed: deflating them only costs time
var stored = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webm": true, ".mp3": true, ".mp4": true, ".woff": true, ".woff2": true, ".ico": true}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: assetpack <assets dir> <out.zip>")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "assetpack:", err)
		os.Exit(1)
	}
}

func pack(dir, out string) error {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// go:embed of a folder leaves out names that begin with . or _
		if p != dir && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(names)
	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	enc, err := zipzstd.NewEncoder()
	if err != nil {
		f.Close()
		return err
	}
	zw := zip.NewWriter(f)
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			f.Close()
			return err
		}
		if jsascii.Of(n) {
			if b, err = jsslim.Slim(n, b); err != nil {
				f.Close()
				return err
			}
			b = jsascii.Escape(b)
		}
		if cssslim.Of(n) {
			b = cssslim.Slim(b)
		}
		sum := sha256.Sum256(b)
		h := zip.FileHeader{Name: "assets/" + n, Comment: string(sum[:])}
		var w io.Writer
		if stored[strings.ToLower(path.Ext(n))] {
			h.Method = zip.Store
			w, err = zw.CreateHeader(&h)
			if err == nil {
				_, err = w.Write(b)
			}
		} else {
			err = zipzstd.Write(zw, enc, h, b)
		}
		if err != nil {
			f.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}
