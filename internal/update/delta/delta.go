// Package delta is what an update's patches are made of and applied with:
// a release carries, besides each file whole, a binary patch per file from
// the release before it (zstd's --patch-from), and a magpie that runs that
// release's file as it came downloads the patch, a few MB, in place of the
// whole file, 50 to 115 MB.
//
// A patch is a zstd frame whose dictionary is the old file, raw: zstd -19
// --long --patch-from=<old> <new> makes it, in magpie-releases' publish job
// (build/delta), and Apply decodes it. A Mac's app is a folder, and its zip
// changes almost whole between two versions (each file deflated apart), so
// its patch is between two Trees, the app's files laid end to end in one
// stream; Unpack writes a Tree back as the folder.
//
// The patches are listed in the release's Manifest (ManifestName), which,
// as every file of the release, is in its signed SHA256SUMS: the manifest
// names each patch's file, the SHA-256 of what it applies to and of what it
// makes. Nothing in here is trusted by itself; internal/update checks the
// manifest's and the patch's signed checksums before using them and what a
// patch makes against the checksum it must have before installing it.
package delta

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// ManifestName is the release file that lists its patches.
const ManifestName = "DELTAS.json"

// Manifest lists a release's patches.
type Manifest struct {
	Version string  `json:"version"`
	Patches []Patch `json:"patches"`
}

// Patch is one patch of a release: it makes Asset's file (or, with Tree,
// the Tree of the app in that zip) out of From's.
type Patch struct {
	Asset string `json:"asset"`
	From  string `json:"from"`
	// File is the release file the patch is in.
	File string `json:"file"`
	// Base and Target are the SHA-256, in hex, of what the patch applies
	// to and of what it makes: From's file and this release's, or their
	// apps' Trees.
	Base   string `json:"base"`
	Target string `json:"target"`
	Size   int64  `json:"size"`
	Tree   bool   `json:"tree,omitempty"`
}

// FileName is the name of the release file holding the patch from from's
// asset to this release's.
func FileName(asset, from string) string { return asset + ".from-" + from + ".zst" }

// Find is the patch in m that makes asset out of a file whose SHA-256 is
// base.
func (m *Manifest) Find(asset, base string) (Patch, bool) {
	for _, p := range m.Patches {
		if p.Asset == asset && strings.EqualFold(p.Base, base) && p.File != "" {
			return p, true
		}
	}
	return Patch{}, false
}

// MaxWindow bounds the window a patch may ask Apply to keep, which is
// about the size of the file it makes; 1 GiB is ten times a release's
// largest.
const MaxWindow = 1 << 30

// Apply writes what patch makes out of base to w.
func Apply(base []byte, patch io.Reader, w io.Writer) error {
	d, err := zstd.NewReader(patch,
		zstd.WithDecoderDictRaw(0, base),
		zstd.WithDecoderMaxWindow(MaxWindow),
		zstd.WithDecoderConcurrency(1))
	if err != nil {
		return err
	}
	defer d.Close()
	_, err = io.Copy(w, d)
	return err
}

// A Tree is an app folder's files in one stream: a header line, then for
// each file, in byte order of its path under the app, a kind byte, the
// path's length (uvarint) and the path ('/'-separated), the size of what
// follows (uvarint) and that: a file's bytes, or a symlink's target.
// Folders aren't in it; a file's are made for it. A file's mode is only
// whether it runs: 'x' (0755) or 'f' (0644).
const treeHeader = "magpie tree 1\n"

const (
	kindFile = 'f'
	kindExec = 'x'
	kindLink = 'l'
)

type entry struct {
	path string
	kind byte
	size int64
	open func() (io.ReadCloser, error)
	link string
}

// TreeOf is the Tree of the app folder dir.
func TreeOf(dir string) ([]byte, error) {
	var es []entry
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		e := entry{path: filepath.ToSlash(rel)}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			e.kind, e.link = kindLink, t
		case info.Mode().IsRegular():
			e.kind, e.size = kindFile, info.Size()
			if info.Mode()&0o111 != 0 {
				e.kind = kindExec
			}
			e.open = func() (io.ReadCloser, error) { return os.Open(p) }
		default:
			return fmt.Errorf("%s is neither a file nor a symlink", e.path)
		}
		es = append(es, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tree(es)
}

// TreeOfZip is the Tree of the app in the zip at name, a release's
// magpie-darwin-*.zip as ditto -c -k --keepParent makes it: the app's
// folder (magpie.app/) holds every entry.
func TreeOfZip(name string) ([]byte, error) {
	r, err := zip.OpenReader(name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var es []entry
	top := ""
	for _, f := range r.File {
		first, rest, _ := strings.Cut(f.Name, "/")
		if top == "" {
			top = first
		}
		if first != top || !strings.HasSuffix(top, ".app") {
			return nil, fmt.Errorf("%s is not in one app's folder", f.Name)
		}
		mode := f.Mode()
		if mode.IsDir() || rest == "" {
			continue
		}
		if strings.HasPrefix(path.Base(rest), "._") || strings.HasPrefix(rest, "__MACOSX") {
			return nil, fmt.Errorf("%s holds a resource fork or attributes, which a Tree doesn't carry", f.Name)
		}
		e := entry{path: rest}
		switch {
		case mode&fs.ModeSymlink != 0:
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			t, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return nil, err
			}
			e.kind, e.link = kindLink, string(t)
		case mode.IsRegular():
			e.kind, e.size = kindFile, int64(f.UncompressedSize64)
			if mode&0o111 != 0 {
				e.kind = kindExec
			}
			f := f
			e.open = func() (io.ReadCloser, error) { return f.Open() }
		default:
			return nil, fmt.Errorf("%s is neither a file nor a symlink", f.Name)
		}
		es = append(es, e)
	}
	if top == "" {
		return nil, errors.New("the zip is empty")
	}
	return tree(es)
}

func tree(es []entry) ([]byte, error) {
	sort.Slice(es, func(i, j int) bool { return es[i].path < es[j].path })
	var b bytes.Buffer
	b.WriteString(treeHeader)
	var n [binary.MaxVarintLen64]byte
	for i, e := range es {
		if i > 0 && es[i-1].path == e.path {
			return nil, fmt.Errorf("%s is there twice", e.path)
		}
		b.WriteByte(e.kind)
		b.Write(n[:binary.PutUvarint(n[:], uint64(len(e.path)))])
		b.WriteString(e.path)
		if e.kind == kindLink {
			b.Write(n[:binary.PutUvarint(n[:], uint64(len(e.link)))])
			b.WriteString(e.link)
			continue
		}
		b.Write(n[:binary.PutUvarint(n[:], uint64(e.size))])
		rc, err := e.open()
		if err != nil {
			return nil, err
		}
		got, err := io.Copy(&b, io.LimitReader(rc, e.size+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if got != e.size {
			return nil, fmt.Errorf("%s changed while it was read", e.path)
		}
	}
	return b.Bytes(), nil
}

// treeMax bounds one path or symlink target in a Tree.
const treeMax = 4096

// Unpack writes the Tree in r as the folder dir, which must not exist yet.
// A path that leaves dir, or goes through a symlink of the Tree, is an
// error, and so is a Tree cut short.
func Unpack(r io.Reader, dir string) error {
	br := bufio.NewReaderSize(r, 1<<16)
	head := make([]byte, len(treeHeader))
	if _, err := io.ReadFull(br, head); err != nil || string(head) != treeHeader {
		return errors.New("not a Tree")
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	links := map[string]bool{}
	for {
		kind, err := br.ReadByte()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name, err := readString(br)
		if err != nil {
			return err
		}
		// a backslash or a drive's colon is a separator to Windows
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, `\:`) {
			return fmt.Errorf("the Tree has a path that leaves its folder: %q", name)
		}
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			if links[p] {
				return fmt.Errorf("the Tree writes %s through a symlink", name)
			}
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		switch kind {
		case kindLink:
			t, err := readString(br)
			if err != nil {
				return err
			}
			if err := os.Symlink(t, to); err != nil {
				return err
			}
			links[name] = true
		case kindFile, kindExec:
			size, err := binary.ReadUvarint(br)
			if err != nil {
				return unexpected(err)
			}
			mode := fs.FileMode(0o644)
			if kind == kindExec {
				mode = 0o755
			}
			f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, err = io.CopyN(f, br, int64(size))
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return unexpected(err)
			}
			// the umask may have taken bits off
			if err := os.Chmod(to, mode); err != nil {
				return err
			}
		default:
			return fmt.Errorf("the Tree has an entry of unknown kind %q", kind)
		}
	}
}

func readString(br *bufio.Reader) (string, error) {
	n, err := binary.ReadUvarint(br)
	if err != nil {
		return "", unexpected(err)
	}
	if n == 0 || n > treeMax {
		return "", fmt.Errorf("the Tree has a name %d bytes long", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(br, b); err != nil {
		return "", unexpected(err)
	}
	return string(b), nil
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
