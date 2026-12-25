//go:build packedassets

package gui

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	_ "embed"

	"github.com/yetone/magpie/internal/zipzstd"
)

// A release build embeds the UI's files as one zip (build/assetpack, run by
// the Makefile before it builds): the scripts and styles are a quarter of
// their size, where the Windows and Linux downloads are the raw binary. A
// small file (an icon the tray draws again and again) is unpacked once and
// kept; a large one, unpacked when it is read and let go after: the page's
// scripts and styles held ~10 MB of heap for as long as magpie ran once a
// window had opened, where a browser keeps them itself (by their hash,
// for good) and seldom asks again.
//
//go:embed assets.zip
var assetsZip []byte

var assets = &packedAssets{}

// keptUnder is the size below which an unpacked file is kept.
const keptUnder = 64 << 10

type packedAssets struct {
	once     sync.Once
	zr       *zip.Reader
	err      error
	mu       sync.Mutex
	files    map[string][]byte
	unpacked int // how many times a file was unpacked, for tests
}

func (p *packedAssets) reader() (*zip.Reader, error) {
	p.once.Do(func() {
		if p.zr, p.err = zip.NewReader(bytes.NewReader(assetsZip), int64(len(assetsZip))); p.err == nil {
			// the scripts, styles and svgs are Zstandard (build/assetpack)
			zipzstd.Register(p.zr)
		}
	})
	return p.zr, p.err
}

// file is name's entry, nil when it names no file. They are packed in their
// names' order. The zip.Reader's own Open makes a decoder for each file it
// opens, one only asked for its size included.
func (p *packedAssets) file(name string) (*zip.File, error) {
	zr, err := p.reader()
	if err != nil {
		return nil, err
	}
	if n, ok := sort.Find(len(zr.File), func(i int) int { return strings.Compare(name, zr.File[i].Name) }); ok {
		return zr.File[n], nil
	}
	return nil, nil
}

// packedSum is the SHA-256 of the file name (as staticFS names it), which
// build/assetpack wrote beside it: nothing is unpacked for it.
func packedSum(name string) (sum [sha256.Size]byte, ok bool) {
	f, err := assets.file("assets/" + name)
	if err != nil || f == nil || len(f.Comment) != len(sum) {
		return sum, false
	}
	copy(sum[:], f.Comment)
	return sum, true
}

// unpack gives the file's bytes: the zip's own of one stored as it is, the
// kept ones of a small file, else unpacked now. kept is true for bytes the
// caller must not change.
func (p *packedAssets) unpack(name string) (b []byte, kept bool, err error) {
	p.mu.Lock()
	b, ok := p.files[name]
	p.mu.Unlock()
	if ok {
		return b, true, nil
	}
	f, err := p.file(name)
	if err != nil {
		return nil, false, err
	}
	if f == nil {
		if _, err := fs.Stat(p.zr, name); err != nil {
			return nil, false, err
		}
		return nil, false, &fs.PathError{Op: "read", Path: name, Err: errors.New("is a directory")}
	}
	at, err := f.DataOffset()
	if err != nil {
		return nil, false, err
	}
	z := assetsZip[at : at+int64(f.CompressedSize64)]
	switch f.Method {
	case zip.Store:
		return z[:len(z):len(z)], true, nil
	case zipzstd.Method:
		b, err = zipzstd.Unpack(z, f.UncompressedSize64, f.CRC32)
	default:
		err = zip.ErrAlgorithm
	}
	if err != nil {
		return nil, false, &fs.PathError{Op: "read", Path: name, Err: err}
	}
	p.mu.Lock()
	p.unpacked++
	if len(b) < keptUnder {
		if p.files == nil {
			p.files = map[string][]byte{}
		}
		p.files[name] = b
		kept = true
	}
	p.mu.Unlock()
	return b, kept, nil
}

// Open gives a file that seeks (a range request for a video needs it) and,
// as an embedded file does, has no modification time. It is unpacked on
// its first read: an answer of 304 reads none of it.
func (p *packedAssets) Open(name string) (fs.File, error) {
	f, err := p.file(name)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return p.zr.Open(name) // a folder, or nothing
	}
	return &packedFile{p: p, name: name, info: packedInfo{f.FileInfo()}}, nil
}

func (p *packedAssets) ReadFile(name string) ([]byte, error) {
	b, kept, err := p.unpack(name)
	if err != nil {
		return nil, err
	}
	if kept {
		return bytes.Clone(b), nil
	}
	return b, nil
}

type packedFile struct {
	p    *packedAssets
	name string
	info packedInfo
	r    *bytes.Reader
	err  error
}

func (f *packedFile) open() error {
	if f.r == nil && f.err == nil {
		var b []byte
		if b, _, f.err = f.p.unpack(f.name); f.err == nil {
			f.r = bytes.NewReader(b)
		}
	}
	return f.err
}

func (f *packedFile) Read(b []byte) (int, error) {
	if err := f.open(); err != nil {
		return 0, err
	}
	return f.r.Read(b)
}

func (f *packedFile) ReadAt(b []byte, off int64) (int, error) {
	if err := f.open(); err != nil {
		return 0, err
	}
	return f.r.ReadAt(b, off)
}

func (f *packedFile) Seek(off int64, whence int) (int64, error) {
	if err := f.open(); err != nil {
		return 0, err
	}
	return f.r.Seek(off, whence)
}

func (f *packedFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *packedFile) Close() error               { return nil }

type packedInfo struct {
	fs.FileInfo
}

func (i packedInfo) ModTime() time.Time { return time.Time{} }

// letGoAssets lets the small files kept unpacked go, and says whether there
// were any: the page that asked them has gone, and keeps its own. One the
// tray draws is unpacked again when it next does.
func letGoAssets() bool {
	assets.mu.Lock()
	defer assets.mu.Unlock()
	n := len(assets.files)
	assets.files = nil
	return n > 0
}
