//go:build packedassets

package gui

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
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

// stat says what name is without unpacking it; dir is true for a folder.
func (p *packedAssets) stat(name string) (st fs.FileInfo, dir bool, err error) {
	zr, err := p.reader()
	if err != nil {
		return nil, false, err
	}
	if st, err = fs.Stat(zr, name); err != nil {
		return nil, false, err
	}
	return st, st.IsDir(), nil
}

// unpack gives the file's bytes: the kept ones of a small file, else
// unpacked now. kept is true for bytes the caller must not change.
func (p *packedAssets) unpack(name string) (b []byte, kept bool, err error) {
	p.mu.Lock()
	b, ok := p.files[name]
	p.mu.Unlock()
	if ok {
		return b, true, nil
	}
	zr, err := p.reader()
	if err != nil {
		return nil, false, err
	}
	f, err := zr.Open(name)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if st.IsDir() {
		return nil, false, &fs.PathError{Op: "read", Path: name, Err: errors.New("is a directory")}
	}
	b = make([]byte, st.Size())
	if _, err = io.ReadFull(f, b); err != nil {
		return nil, false, err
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
	st, dir, err := p.stat(name)
	if err != nil {
		return nil, err
	}
	if dir {
		zr, _ := p.reader()
		return zr.Open(name)
	}
	return &packedFile{p: p, name: name, info: packedInfo{st}}, nil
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
