package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DiskKey names the catalog kept on disk, models.dev's provider catalog
// and the lab catalog and v2 embedding and decision models beside it (a
// price one of them gives re-prices the ledger's calls), and what makers
// last charged for the models they dropped (KeptPath), by what the files
// hold, not by when they were written, and the build that reads them
// (Build). A Claude account's model list fetches the catalog again every 45
// minutes (Asked), and usage keyed its whole index on the file's mtime:
// each fetch, the same bytes, had the next usage query read every session
// file again, ~15 s of CPU over a long history.
func DiskKey() string {
	return fileKey(CachePath()) + "|" + fileKey(LabsPath()) + "|" + fileKey(v2Source()) + "|" + fileKey(KeptPath()) + "|" + buildKey()
}

// CacheKey is DiskKey as what counts calls by it is to take it (KeyedBy).
func CacheKey() string {
	key := DiskKey()
	if by := keyedBy.Load(); by != nil {
		return (*by)(key)
	}
	return key
}

var keyedBy atomic.Pointer[func(string) string]

// KeyedBy has CacheKey give by(DiskKey()). Usage names the catalog so while
// it asks a new one's prices behind the page (its prices_aside.go): the key
// is read in catalog_asks.go, a source of its rows' version, so a change
// there has every user's calls read again.
func KeyedBy(by func(string) string) { keyedBy.Store(&by) }

// Unread reports whether a file DiskKey names can't be read now: one that
// is there and doesn't parse, its copy neither, or one that was read for
// the key was and is gone with its copy. What is asked of the catalog then
// is answered by an older one (OpenCode's, the bundled), or not at all.
func Unread(was string) bool {
	had := strings.Split(was, "|")
	// by its place in DiskKey: a key from before KeptPath has the build in
	// its place, which is no file read
	for i, p := range []string{CachePath(), LabsPath(), v2Source(), KeptPath()} {
		b, err := os.ReadFile(p)
		if err == nil && parses(b) {
			continue
		}
		if errors.Is(err, fs.ErrNotExist) && (i >= len(had) || len(had[i]) != sha256.Size*2) {
			continue // never read here
		}
		if b, _ := copyOf(p); b == nil {
			return true
		}
	}
	return false
}

// fileKeySettled is how old a file's mtime must be before its hash is
// kept by its stat: a coarse filesystem clock (Linux and WSL2 stamp files
// from one a few milliseconds coarse) gives two writes of one length
// within a tick the same size and mtime, and the second kept the first's
// key, so a models.dev price changed in one digit kept the old prices in
// Usage (#6572). Many ticks of the coarsest clock, as filememo.settled.
const fileKeySettled = 2 * time.Second

// fileKeys holds each file's last key by the stat it was hashed at, so a
// key costs a stat once the file's mtime has settled.
var fileKeys = struct {
	sync.Mutex
	m map[string]keyedFile
}{m: map[string]keyedFile{}}

type keyedFile struct {
	size int64
	mod  time.Time
	key  string
}

// fileKey is a hash of path's bytes, "missing" when there is no file, and
// its stat when it can't be read: an unknown read is a change each time
// the file is written, as it was before. A file written within
// fileKeySettled (or dated ahead) is hashed again at each ask; the
// catalog is fetched at most every ~45 minutes, so that is seconds of it.
func fileKey(path string) string {
	now := time.Now() // before the stat: settled is judged on what was read
	forget := func() {
		fileKeys.Lock()
		delete(fileKeys.m, path)
		fileKeys.Unlock()
	}
	st, err := os.Stat(path)
	if err != nil {
		forget()
		return "missing"
	}
	if now.Sub(st.ModTime()) >= fileKeySettled {
		fileKeys.Lock()
		k, ok := fileKeys.m[path]
		fileKeys.Unlock()
		if ok && k.size == st.Size() && k.mod.Equal(st.ModTime()) {
			return k.key
		}
	}
	// hashed as it is read: the catalog is ~6 MB, and holding it whole
	// for its sum added that much to the start's peak
	h := sha256.New()
	settled := false
	f, err := os.Open(path)
	if err == nil {
		// stated before and after the read on the open file: a file
		// replaced meanwhile is not kept under the stat of other bytes
		var before, after os.FileInfo
		if before, err = f.Stat(); err == nil {
			st = before
			_, err = io.Copy(h, f)
		}
		if err == nil {
			if after, err = f.Stat(); err == nil {
				st = after
				settled = before.Size() == after.Size() && before.ModTime().Equal(after.ModTime()) && now.Sub(after.ModTime()) >= fileKeySettled
			}
		}
		f.Close()
	}
	if err != nil {
		forget()
		return fmt.Sprintf("stat:%d:%d", st.Size(), st.ModTime().UnixNano())
	}
	key := hex.EncodeToString(h.Sum(nil))
	if !settled {
		forget()
		return key
	}
	fileKeys.Lock()
	fileKeys.m[path] = keyedFile{size: st.Size(), mod: st.ModTime(), key: key}
	fileKeys.Unlock()
	return key
}

// keepFetched writes b to p, unless p holds b already: then only p's time
// is now, which Stale, Missing and Asked read as the fetch. It reports
// whether p's bytes changed. b parsed: it is p's copy too (last_good.go).
func keepFetched(p string, b []byte) (changed bool, err error) {
	defer func() {
		if err == nil {
			keepCopy(p, b)
		}
	}()
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		now := time.Now()
		if err := os.Chtimes(p, now, now); err != nil {
			return false, err
		}
		return false, nil
	}
	return true, writeWhole(p, b, time.Time{})
}
