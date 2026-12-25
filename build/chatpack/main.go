// chatpack writes the chat page's zip (internal/gateway/chatpage.go) as a
// release build embeds it (-tags packedassets, chatpage_packed.go): the
// release's files with their scripts, styles and text as Zstandard
// (internal/zipzstd), less each font's .woff and .ttf where the same
// font has a .woff2. KaTeX's @font-face lists the woff2 first, and every
// browser since 2018 takes it and never asks for the other two, so they
// are 0.6MB of every download no page loads. chatpack refuses a font a
// script names, or one a style lists before its woff2. The tree's build
// embeds the release's zip as published.
// Usage: go run ./build/chatpack <release.zip> <out.zip>
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/zipzstd"
)

// compressed already: a zstd frame of one only costs time
var stored = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true, ".woff": true, ".woff2": true}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: chatpack <release.zip> <out.zip>")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "chatpack:", err)
		os.Exit(1)
	}
}

// read is the release's files by name, in its order.
func read(name string) ([]string, map[string][]byte, error) {
	zr, err := zip.OpenReader(name)
	if err != nil {
		return nil, nil, err
	}
	defer zr.Close()
	var names []string
	files := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		names = append(names, f.Name)
		files[f.Name] = b
	}
	return names, files, nil
}

// hashed is a bundler's font name, <font>.<8 hex>.<ext>; fontFace is one
// @font-face rule of a minified style.
var (
	hashed   = lazyre.New(`^(.+)\.[0-9a-f]{8}\.(woff|ttf|woff2)$`)
	fontFace = lazyre.New(`@font-face\{[^}]*\}`)
)

// unloaded lists the .woff and .ttf files no browser that reads woff2
// asks for: a .woff2 of the same font is beside it, every style that
// names it lists that woff2 first in the same @font-face, and no other
// file names it.
func unloaded(files map[string][]byte) ([]string, error) {
	woff2 := map[string]string{}
	for n := range files {
		if m := hashed.FindStringSubmatch(n); m != nil && m[2] == "woff2" {
			woff2[m[1]] = path.Base(n)
		}
	}
	var drop []string
	for n := range files {
		m := hashed.FindStringSubmatch(n)
		if m == nil || m[2] == "woff2" || woff2[m[1]] == "" {
			continue
		}
		base, named := path.Base(n), 0
		for o, b := range files {
			if !bytes.Contains(b, []byte(base)) {
				continue
			}
			if path.Ext(o) != ".css" {
				return nil, fmt.Errorf("%s names %s", o, n)
			}
			for _, face := range fontFace.FindAll(b, -1) {
				at := bytes.Index(face, []byte(base))
				if at < 0 {
					continue
				}
				named++
				w := bytes.Index(face, []byte(woff2[m[1]]))
				if w < 0 || w > at || !bytes.Contains(face[w:at], []byte(`format("woff2")`)) {
					return nil, fmt.Errorf("%s lists %s before %s's woff2", o, n, m[1])
				}
			}
			if bytes.Count(b, []byte(base)) != named {
				return nil, fmt.Errorf("%s names %s outside an @font-face", o, n)
			}
		}
		drop = append(drop, n)
	}
	sort.Strings(drop)
	return drop, nil
}

// pack writes out: the same bytes for the same release, through a temp
// file a failed run leaves behind instead of a half-written zip.
func pack(release, out string) error {
	names, files, err := read(release)
	if err != nil {
		return err
	}
	drop, err := unloaded(files)
	if err != nil {
		return err
	}
	dropped := map[string]bool{}
	for _, n := range drop {
		dropped[n] = true
	}
	enc, err := zipzstd.NewEncoder()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		if dropped[n] {
			continue
		}
		b := files[n]
		if stored[strings.ToLower(path.Ext(n))] {
			w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
			if err == nil {
				_, err = w.Write(b)
			}
			if err != nil {
				return err
			}
			continue
		}
		if err := zipzstd.Write(zw, enc, zip.FileHeader{Name: n}, b); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	tmp := out + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}
