package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/steady"
)

// models.dev's three files are asked for again every day, and every 45
// minutes while Claude Code runs (Asked). Each time they came whole, were
// held whole, parsed whole and held against the whole of the file kept
// before, for bytes that were the same more often than not.
//
// models.dev names what it serves by an ETag. The one a file came with is
// kept beside it (<file>.tag) with the sum of the bytes it names, and the
// next ask gives it back: 304 says the file is still what is served, and
// all that is left to do is date it. An answer that does come goes straight
// to a file, is read a piece at a time and takes the old one's place by its
// name.

// servedFile is one of the files models.dev serves, or the scores
// usemagpie.ai does (scores.go).
type servedFile struct {
	name string // what an error calls it
	url  string
	path string // where it is kept
	// holds is whether the file at path is such a catalog, with something
	// in it.
	holds func(path string) bool
	// settled is whether all else that a whole answer of the bytes kept
	// already would put right is right.
	settled func() bool
	// before runs once the answer, whose sum is given, is known for a
	// catalog and before it takes the kept one's place.
	before func(sum string)
}

// fetch has the file at f.path be what f.url serves, and says whether it is
// another than before. An answer that fails, or is no catalog, leaves the
// one kept.
func (f servedFile) fetch(ctx context.Context) (changed bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "magpie")
	tag := f.tag()
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if tag != "" && resp.StatusCode == http.StatusNotModified {
		return false, dateNow(f.path)
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("%s: %s", f.name, resp.Status)
	}
	return f.keep(resp)
}

func dateNow(p string) error {
	now := time.Now()
	return os.Chtimes(p, now, now)
}

// keep reads an answer into a file beside f.path and renames it over that,
// or only dates the one there when it holds the same bytes: a reader never
// sees it half written, and what is read from the catalog isn't forgotten
// for nothing changed. Like writeWhole it flushes nothing to the disk.
func (f servedFile) keep(resp *http.Response) (changed bool, err error) {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), "."+filepath.Base(f.path)+"-*")
	if err != nil {
		return false, err
	}
	defer func() {
		tmp.Close()
		if !changed {
			os.Remove(tmp.Name())
		}
	}()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, 64<<20)); err != nil {
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if !f.holds(tmp.Name()) {
		return false, fmt.Errorf("%s: unexpected payload", f.name)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if f.before != nil {
		f.before(sum)
	}
	if fileKey(f.path) == sum {
		if err := dateNow(f.path); err != nil {
			return false, err
		}
	} else {
		if err := os.Chmod(tmp.Name(), 0o644); err != nil {
			return false, err
		}
		if err := os.Rename(tmp.Name(), f.path); err != nil {
			return false, err
		}
		changed = true
	}
	if fileKey(lastgood.Bak(f.path)) != sum {
		keepCopyOf(f.path)
	}
	f.keepTag(sum, resp.Header.Get("ETag"))
	return changed, nil
}

// tagHead starts a file that keeps an ETag; the address asked, the sum of
// the bytes it named and the ETag follow, a line each.
const tagHead = "magpie-etag 1"

func (f servedFile) tagPath() string { return f.path + ".tag" }

// tag is the ETag to ask with: that of the bytes at f.path, given for this
// very address, with their copy beside them. Anything else, and the file is
// asked for whole, which puts it right.
func (f servedFile) tag() string {
	b, err := os.ReadFile(f.tagPath())
	if err != nil {
		return ""
	}
	l := strings.Split(string(b), "\n")
	if len(l) != 5 || l[0] != tagHead || l[1] != f.url || len(l[2]) != sha256.Size*2 || !isTag(l[3]) {
		return ""
	}
	if fileKey(f.path) != l[2] || fileKey(lastgood.Bak(f.path)) != l[2] {
		return ""
	}
	if f.settled != nil && !f.settled() {
		return ""
	}
	return l[3]
}

// keepTag keeps the ETag the bytes at f.path, whose sum is sum, came with.
// One that isn't kept only has them come whole once more.
func (f servedFile) keepTag(sum, tag string) {
	if !isTag(tag) {
		os.Remove(f.tagPath())
		return
	}
	b := strings.Join([]string{tagHead, f.url, sum, tag, ""}, "\n")
	if was, err := os.ReadFile(f.tagPath()); err == nil && string(was) == b {
		return
	}
	if err := writeWhole(f.tagPath(), []byte(b), time.Time{}); err != nil {
		log.Println("catalog: keeping an ETag:", err)
	}
}

// isTag is whether s is an ETag (RFC 9110: quoted, W/ before a weak one),
// and so one a header can carry: a file that says otherwise was damaged,
// and asking with that would fail each time.
func isTag(s string) bool {
	q, ok := strings.CutPrefix(strings.TrimPrefix(s, "W/"), `"`)
	if !ok || len(s) > 256 {
		return false
	}
	q, ok = strings.CutSuffix(q, `"`)
	return ok && !strings.ContainsFunc(q, func(r rune) bool { return r <= ' ' || r == '"' || r >= 0x7f })
}

// keepCopyOf is keepCopy for the file at p, which is a catalog, read a
// piece at a time.
func keepCopyOf(p string) {
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	if err := steady.WriteFrom(lastgood.Bak(p), f, 0o644); err != nil {
		log.Println("catalog: keeping a copy:", err)
	}
}

// parsesAt is parses for the file at p, read a piece at a time.
func parsesAt(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var d jsonPieces
	d.reset(f)
	n := 0
	if d.peek() == '{' {
		d.object(func([]byte) {
			d.skip(0)
			n++
		})
		if d.end(); !d.bad {
			return n > 0
		}
	}
	b, err := os.ReadFile(p)
	return err == nil && parses(b)
}
