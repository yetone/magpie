// datapack gzips the data files a release build embeds packed: each
// `//go:embed <name>.gz` of a Go file built with -tags packedassets gets
// <name>.gz written beside <name>, the file the tree's build embeds as it
// is. A JSON snapshot (the library's market lists, Codex's instructions)
// is a fifth to a tenth of its size gzipped, ~0.9MB of every download.
// The .gz files are not kept in git; the Makefile's assets-pack makes
// them before every release build. Usage: go run ./build/datapack [dir],
// from magpie's root; dir is internal, where the embedding files are.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	root := "internal"
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	names, err := packed(root)
	if err == nil && len(names) == 0 {
		err = fmt.Errorf("no //go:embed of a .gz in a packedassets file under %s", root)
	}
	for _, n := range names {
		if err != nil {
			break
		}
		err = pack(n)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "datapack:", err)
		os.Exit(1)
	}
}

// packed lists the files the packedassets build embeds gzipped, by their
// tree's name (without .gz).
func packed(root string) ([]string, error) {
	var names []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" || d.Name() == "node_modules" || d.Name() == "third_party") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(b, []byte("//go:build packedassets\n")) {
			return nil
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) == 0 || f[0] != "//go:embed" {
				continue
			}
			for _, e := range f[1:] {
				if strings.HasSuffix(e, ".gz") {
					names = append(names, filepath.Join(filepath.Dir(p), strings.TrimSuffix(e, ".gz")))
				}
			}
		}
		return sc.Err()
	})
	sort.Strings(names)
	return names, err
}

// pack writes name.gz: the same bytes every time for the same file (no
// name or time in its header), through a temp file a failed run leaves
// behind instead of a half-written .gz.
func pack(name string) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := zw.Write(b); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	tmp := name + ".gz.tmp"
	if err := os.WriteFile(tmp, out.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name+".gz")
}
