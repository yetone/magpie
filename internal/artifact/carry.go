package artifact

// What the store does for Sync's Artifacts (internal/davsync/pages.go;
// docs/subsystems/sync-backup.md). Sync carries a page's versions and its
// title, description, icon, folder and session memo. Nothing else a page has
// here goes: not its data, comments, permissions, secrets, shared link or
// the folders its agents worked in.
//
// Each version has a record: what it is, what it was made of and the sha256
// of every file. Its print is the record's own hash, so a version is the
// same one everywhere, or another. A record is written once, by the computer
// that published the version, and kept as it was written:
//
//	<id>/sync.json          the page's line (lines.go), by print
//	<id>/sync/<print>.json  the record
//	.carry.json             what is known of all pages: marks, pages removed,
//	                        addresses given up
//
// A version's file on the server is its record and the files no version
// before it had, so the ones before are needed for it. A version with more
// of those than one may have (PagesHere) is a gap: it stays here, and the
// next holds what only the gap had. One that may have more than MaxCarried
// has them in parts beside its file (CarriedVersion.Parts).

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

const (
	carryName    = ".carry.json"
	pageSyncName = "sync.json"
	recordsDir   = "sync"
	// incomingDir has the parts of versions still on their way here
	incomingDir = ".incoming"
	// mostPart is the most a part can have
	mostPart = 64 << 20
)

// MaxCarried is the most a version's file holds of files no version before
// it had, and the most a version has of them unless more is let through;
// a variable for the tests.
var MaxCarried int64 = 32 << 20

// PartSize is what each part of a version but the last has. It stays what it
// is: two computers that put the same version put the same parts. A server
// that takes a file in a request as base64 (GitHub) gets one of ~14 MB. A variable
// for the tests.
var PartSize int64 = 8 << 20

var printOK = lazyre.New(`^[a-z2-7]{32}$`)

// ValidPrint is whether p is one a version can have.
func ValidPrint(p string) bool { return printOK.MatchString(p) }

func printOf(record []byte) string {
	sum := sha256.Sum256(record)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:20]))
}

// record is what one version is.
type record struct {
	Of     string    `json:"of"`
	Parent string    `json:"parent,omitempty"` // the print of the version before
	N      int       `json:"n"`
	At     time.Time `json:"at"`
	Label  string    `json:"label,omitempty"`
	Agent  string    `json:"agent,omitempty"`
	// Contract, Caps and Left: carriedCapabilities
	Contract string        `json:"contract,omitempty"`
	Page     carriedFile   `json:"page"`
	Files    []carriedFile `json:"files,omitempty"`
	Caps     Capabilities  `json:"caps,omitempty"`
	Left     []string      `json:"left,omitempty"`
	Asked    bool          `json:"asked,omitempty"` // it waits for Update link
}

type carriedFile struct {
	Path string `json:"path,omitempty"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
	// In is the version whose file on the server holds it, "" for this one
	In string `json:"in,omitempty"`
}

// CarriedVersion is a version's file on the server.
type CarriedVersion struct {
	Record []byte            `json:"record"`
	Files  map[string][]byte `json:"files,omitempty"` // by sha256, in hex
	// Parts is how many parts the files are in instead, one file after
	// another as the record has them, and Part what each but the last has
	Parts int   `json:"parts,omitempty"`
	Part  int64 `json:"part,omitempty"`
	// Blob is the file here the parts were put together in (TakeParts)
	Blob string `json:"-"`
}

// PageMeta is what a page is called and filed under. Rev counts its changes:
// the higher one is the newer.
type PageMeta struct {
	Title          string `json:"title"`
	Description    string `json:"description,omitempty"`
	Icon           string `json:"icon,omitempty"`
	Folder         string `json:"folder,omitempty"`
	SessionContext string `json:"sessionContext,omitempty"`
	Rev            int    `json:"rev,omitempty"`
}

func metaOf(a *Artifact) PageMeta {
	return PageMeta{Title: a.Title, Description: a.Description, Icon: a.Icon, Folder: a.Folder, SessionContext: a.SessionContext}
}

func (m PageMeta) sum() string {
	m.Rev = 0
	b, _ := json.Marshal(m)
	return printOf(b)
}

// Newer is whether m is to replace was, the same on every computer.
func (m PageMeta) Newer(was PageMeta) bool {
	if m.Rev != was.Rev {
		return m.Rev > was.Rev
	}
	return m.sum() > was.sum()
}

// carriedCaps are the capabilities a version has on the other computers too,
// each with the settings of it that go. It is a list of what goes, not of
// what doesn't: one magpie serves from now on stays behind until it is put
// here (TestCarriedCapsAreNamed). These are what a page is served anywhere;
// the rest reach something of the one computer, or run on their own.
var carriedCaps = map[string][]string{
	"db":        {"rules"},
	"endpoints": {"openapi", "info", "paths", "entry"},
	"room":      {"topics", "followView"},
	"server":    {"scope", "entry", "computed", "textPaths", "files"},
	"user":      {"scopes"},
}

// carriedOf is what goes of c, and the names of what doesn't: a capability,
// or a setting of one ("endpoints.schedules").
func carriedOf(c Capabilities) (Capabilities, []string) {
	var out Capabilities
	var left []string
	for name, raw := range c {
		keys, ok := carriedCaps[name]
		m := map[string]json.RawMessage{}
		if !ok || json.Unmarshal(raw, &m) != nil {
			left = append(left, name)
			continue
		}
		for k := range m {
			if !slices.Contains(keys, k) {
				left = append(left, name+"."+k)
				delete(m, k)
			}
		}
		b, err := json.Marshal(m)
		if err != nil {
			left = append(left, name)
			continue
		}
		if out == nil {
			out = Capabilities{}
		}
		out[name] = b
	}
	slices.Sort(left)
	return out, left
}

// withOwn is what another computer's version declares, c, with what it was
// said to have been left without that the version before it here has: what
// was given here. left is what is still missing.
func withOwn(c Capabilities, names []string, before *Version) (_ Capabilities, left []string) {
	out := maps.Clone(c)
	for _, n := range names {
		name, key, nested := strings.Cut(n, ".")
		var own json.RawMessage
		if before != nil {
			own = before.Capabilities[name]
		}
		if own == nil {
			left = append(left, n)
			continue
		}
		if !nested {
			if out == nil {
				out = Capabilities{}
			}
			out[name] = own
			continue
		}
		var mine, m map[string]json.RawMessage
		if json.Unmarshal(own, &mine) != nil || mine[key] == nil || json.Unmarshal(out[name], &m) != nil || m == nil {
			left = append(left, n)
			continue
		}
		m[key] = mine[key]
		b, err := json.Marshal(m)
		if err != nil {
			left = append(left, n)
			continue
		}
		out[name] = b
	}
	return out, left
}

// pageSync is sync.json.
type pageSync struct {
	Of   string    `json:"of"` // the id the page was made with
	Rows []pageRow `json:"rows"`
	// Offered is how many rows, from the first, the server may have been
	// given (lines.go)
	Offered int `json:"offered,omitempty"`
	// Rev is the revision of the page's PageMeta, and Meta its sum then
	Rev  int    `json:"rev,omitempty"`
	Meta string `json:"meta,omitempty"`
	// Docs is whether data.db had a document when it was as DataStamp says
	DataStamp string `json:"dataStamp,omitempty"`
	Docs      bool   `json:"docs,omitempty"`
	// DataAt is the computer that has the page's data, when this one has none
	DataAt string `json:"dataAt,omitempty"`
	// Kept is the last version's print when the page was removed on another
	// computer and archived here for what it has of its own
	Kept string `json:"kept,omitempty"`
}

// pageRow is a version of the line. One that isn't here, a gap of another
// computer, has no N.
type pageRow struct {
	Print string    `json:"print"`
	Gap   bool      `json:"gap,omitempty"`
	N     int       `json:"n,omitempty"`
	At    time.Time `json:"at,omitzero"`
	Got   bool      `json:"got,omitempty"` // from another computer
}

func (s *pageSync) line() Line {
	l := Line{Of: s.Of}
	for _, r := range s.Rows {
		l.Prints = append(l.Prints, r.Print)
	}
	return l
}

// away is whether the page was removed on another computer and archived here
// for what it has of its own, with no version since.
func (s *pageSync) away() bool {
	return s.Kept != "" && len(s.Rows) > 0 && s.Kept == s.Rows[len(s.Rows)-1].Print
}

// last is the newest version here that has a row, 0 for none.
func (s *pageSync) last() int {
	for _, r := range slices.Backward(s.Rows) {
		if r.N > 0 {
			return r.N
		}
	}
	return 0
}

func pageSyncPath(id string) string { return filepath.Join(folder(id), pageSyncName) }

func recordPath(id, print string) string {
	return filepath.Join(folder(id), recordsDir, print+".json")
}

// readPageSync is a's sync.json: a row whose version meta.json doesn't have,
// and those after it, are of a magpie that ended before it was written.
func readPageSync(a *Artifact) (*pageSync, error) {
	b, err := os.ReadFile(pageSyncPath(a.ID))
	if errors.Is(err, fs.ErrNotExist) {
		return &pageSync{Of: a.ID}, nil
	}
	if err != nil {
		return nil, err
	}
	s := &pageSync{}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("%s: %w", pageSyncPath(a.ID), err)
	}
	if !ValidID(s.Of) {
		return nil, fmt.Errorf("%s doesn't say what page it is of", pageSyncPath(a.ID))
	}
	for i, r := range s.Rows {
		if v := a.Version(r.N); r.N > 0 && (v == nil || !v.At.Equal(r.At)) {
			s.Rows = s.Rows[:i]
			break
		}
	}
	return s, nil
}

func writePageSync(id string, s *pageSync) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return edit.WriteAtomic(pageSyncPath(id), b)
}

func readRecord(id, print string) ([]byte, *record, error) {
	b, err := os.ReadFile(recordPath(id, print))
	if err != nil {
		return nil, nil, err
	}
	if printOf(b) != print {
		return nil, nil, fmt.Errorf("%s isn't the version's any more", recordPath(id, print))
	}
	r := &record{}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", recordPath(id, print), err)
	}
	return b, r, nil
}

func writeRecord(id, print string, b []byte) error {
	if err := os.MkdirAll(filepath.Join(folder(id), recordsDir), 0o700); err != nil {
		return err
	}
	return edit.WriteAtomic(recordPath(id, print), b)
}

// all are the version's files, the page first.
func (r *record) all() []carriedFile { return append([]carriedFile{r.Page}, r.Files...) }

// own are the files no version before it had, each once, and what they have
// together.
func (r *record) own() (files []carriedFile, size int64) {
	here := map[string]bool{}
	for _, f := range r.all() {
		if f.In == "" && !here[f.SHA] {
			here[f.SHA] = true
			files, size = append(files, f), size+f.Size
		}
	}
	return files, size
}

func (f carriedFile) name() string {
	if f.Path == "" {
		return Page
	}
	return f.Path
}

// PageHere is a page of this computer, as a list on the server has it.
type PageHere struct {
	// LineHere is of every version here; Goes how many of them, from the
	// first, go to the server: all but the newest that are too big
	LineHere
	Goes int
	Gaps map[string]bool // the prints of the ones too big, wherever they are
	Meta PageMeta
	// Data is whether the page keeps anything here that doesn't go
	Data bool
	// DataAt is the computer noted to have the page's data (PageDataAt)
	DataAt string
	// Kept: removed on another computer and archived here since
	Kept bool
}

// Listed is the line as the server is given it.
func (p PageHere) Listed() Line { return Line{Of: p.Of, Prints: p.Prints[:p.Goes]} }

// PageFailed is a page that is here and couldn't be read.
type PageFailed struct {
	ID, Title string
	Err       error
}

// PagesHere are the pages of this computer, the last updated first, each
// version with a record, and the ones that couldn't be read. most is how
// much a version may have of files no version before it had, 0 for
// MaxCarried: one with more is a gap.
func PagesHere(most int64) ([]PageHere, []PageFailed, error) {
	if err := endMoves(); err != nil {
		return nil, nil, err
	}
	ids, err := pageIDs()
	if err != nil {
		return nil, nil, err
	}
	type page struct {
		PageHere
		updated time.Time
	}
	var all []page
	var failed []PageFailed
	for _, id := range ids {
		a, err := readMeta(id)
		var p PageHere
		if err == nil {
			p, err = pageHere(id, cmp.Or(most, MaxCarried))
		}
		switch {
		case err == nil:
			all = append(all, page{p, a.Updated})
		case !errors.Is(err, ErrNotFound): // else half made, or half deleted
			f := PageFailed{ID: id, Err: err}
			if a != nil {
				f.Title = a.Title
			}
			failed = append(failed, f)
		}
	}
	slices.SortStableFunc(all, func(a, b page) int { return b.updated.Compare(a.updated) })
	out := make([]PageHere, len(all))
	for i, p := range all {
		out[i] = p.PageHere
	}
	return out, failed, nil
}

func pageIDs() ([]string, error) {
	ents, err := os.ReadDir(Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var ids []string
	for _, e := range ents {
		if e.IsDir() && ValidID(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	return ids, err
}

// PagesStamp is another one once a page was published, changed or deleted
// here.
func PagesStamp() string {
	ids, _ := pageIDs()
	h := sha256.New()
	for _, p := range append(ids, "") {
		f := carryPath()
		if p != "" {
			f = filepath.Join(folder(p), metaName)
		}
		if fi, err := os.Stat(f); err == nil {
			fmt.Fprintln(h, p, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// ErrPageChanged is a page changed here, or no more here, since it was read.
var ErrPageChanged = errors.New("the page changed meanwhile")

func pageHere(id string, most int64) (p PageHere, err error) {
	for range 3 {
		if p, err = recordPage(id, most); !errors.Is(err, ErrPageChanged) {
			break
		}
	}
	return p, err
}

// lockedPage is the page at id and its line, read together.
func lockedPage(id string) (*Artifact, *pageSync, error) {
	defer lock()()
	a, err := readMeta(id)
	if err != nil {
		return nil, nil, err
	}
	s, err := readPageSync(a)
	return a, s, err
}

func recordPage(id string, most int64) (PageHere, error) {
	a, s, err := lockedPage(id)
	if err != nil {
		return PageHere{}, err
	}
	was, before := len(s.Rows), *s
	judged, err := s.judge(id, most)
	if err != nil {
		return PageHere{}, err
	}
	var records [][]byte
	var known map[string]string
	for i := range a.Versions {
		v := &a.Versions[i]
		if v.N <= s.last() {
			continue
		}
		if known == nil {
			if known, err = filesOf(id, s.Rows); err != nil {
				return PageHere{}, err
			}
		}
		r, fresh, err := recordOf(id, s, v, known)
		if err != nil {
			return PageHere{}, err
		}
		r.Asked = asked(a, s, v)
		b, err := json.Marshal(r)
		if err != nil {
			return PageHere{}, err
		}
		row := pageRow{Print: printOf(b), Gap: fresh > most, N: v.N, At: v.At}
		if !row.Gap {
			for _, f := range r.all() {
				if f.In == "" {
					known[f.SHA] = row.Print
				}
			}
		}
		s.Rows, records = append(s.Rows, row), append(records, b)
	}
	if m := metaOf(a).sum(); m != s.Meta {
		s.Rev, s.Meta = s.Rev+1, m
	}
	if at := dataStamp(id); at != s.DataStamp {
		docs, _, err := dbTotals(id)
		if err != nil {
			return PageHere{}, err
		}
		s.DataStamp, s.Docs = at, docs > 0
	}
	if len(records) > 0 || judged || before.Meta != s.Meta || before.DataStamp != s.DataStamp {
		if err := keepRecords(a, was, s, records); err != nil {
			return PageHere{}, err
		}
	}

	p := PageHere{LineHere: LineHere{Line: s.line(), ID: id, Offered: min(s.Offered, len(s.Rows))}, Gaps: map[string]bool{}, Meta: metaOf(a), Data: s.Docs || ownFiles(id)}
	p.Meta.Rev = s.Rev
	for i, r := range s.Rows {
		if r.Gap {
			p.Gaps[r.Print] = true
		} else {
			p.Goes = i + 1
		}
	}
	p.Kept, p.DataAt = s.away(), s.DataAt
	return p, nil
}

// judge has the versions the server wasn't offered yet be gaps by most, which
// may be another one than when they got their records. A version a later one
// has files of stays no gap. Those offered stay as every list has them.
func (s *pageSync) judge(id string, most int64) (changed bool, err error) {
	rows, needed := slices.Clone(s.Rows), map[string]bool{}
	for i := len(rows) - 1; i >= max(s.Offered, 0); i-- {
		row := &rows[i]
		if row.N == 0 || row.Got {
			continue
		}
		_, r, err := readRecord(id, row.Print)
		if err != nil {
			return false, err
		}
		_, size := r.own()
		if gap := size > most && !needed[row.Print]; gap != row.Gap {
			row.Gap, changed = gap, true
		}
		for _, f := range r.all() {
			needed[f.In] = true
		}
	}
	if changed {
		s.Rows = rows
	}
	return changed, nil
}

// keepRecords writes the page's line s, which has records for its rows from
// was on, unless a changed since it was read.
func keepRecords(a *Artifact, was int, s *pageSync, records [][]byte) error {
	defer lock()()
	now, err := readMeta(a.ID)
	if err != nil {
		return err
	}
	line, err := readPageSync(now)
	if err != nil {
		return err
	}
	if len(line.Rows) != was || line.Offered != s.Offered || line.Rev > s.Rev || len(now.Versions) != len(a.Versions) || metaOf(now) != metaOf(a) {
		return ErrPageChanged
	}
	for i, b := range records {
		if err := writeRecord(a.ID, s.Rows[was+i].Print, b); err != nil {
			return err
		}
	}
	return writePageSync(a.ID, s)
}

// filesOf is the version, by print, whose file on the server holds each
// file of the versions rows, by sha256.
func filesOf(id string, rows []pageRow) (map[string]string, error) {
	known := map[string]string{}
	for _, r := range rows {
		if r.Gap {
			continue
		}
		_, rec, err := readRecord(id, r.Print)
		if err != nil {
			return nil, err
		}
		for _, f := range rec.all() {
			if f.In == "" {
				known[f.SHA] = r.Print
			}
		}
	}
	return known, nil
}

// asked is whether v, the next of the line s, is to wait for Update link
// (Version.Asked) on the other computers: it is what a visitor asked for, or
// has in it one that was and is too big to go there itself.
func asked(a *Artifact, s *pageSync, v *Version) bool {
	if v.Asked {
		return true
	}
	for _, row := range slices.Backward(s.Rows) {
		if !row.Gap {
			break
		}
		if was := a.Version(row.N); row.N > 0 && was != nil && was.Asked {
			return true
		}
	}
	return false
}

// recordOf is the record of version v, the next of the line s, and how much
// its own file on the server would hold; known is filesOf the rows before.
func recordOf(id string, s *pageSync, v *Version, known map[string]string) (*record, int64, error) {
	r := &record{Of: s.Of, N: v.N, At: v.At, Label: v.Label, Agent: v.Agent, Contract: v.Contract}
	if n := len(s.Rows); n > 0 {
		r.Parent = s.Rows[n-1].Print
	}
	r.Caps, r.Left = carriedOf(v.Capabilities)
	r.Left = slices.Compact(slices.Sorted(slices.Values(slices.Concat(r.Left, v.Left))))
	if len(r.Left) == 0 {
		r.Left = nil
	}
	var fresh int64
	here := map[string]bool{}
	add := func(name, path string) (carriedFile, error) {
		sum, size, err := hashFile(filepath.Join(versionDir(id, v.N), filepath.FromSlash(name)))
		if err != nil {
			return carriedFile{}, err
		}
		f := carriedFile{Path: path, SHA: sum, Size: size, In: known[sum]}
		if f.In == "" && !here[sum] {
			here[sum] = true
			fresh += size
		}
		return f, nil
	}
	var err error
	if r.Page, err = add(Page, ""); err != nil {
		return nil, 0, err
	}
	for _, name := range v.Files {
		f, err := add(name, name)
		if err != nil {
			return nil, 0, err
		}
		r.Files = append(r.Files, f)
	}
	return r, fresh, nil
}

func hashFile(p string) (sum string, size int64, err error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	if size, err = io.Copy(h, f); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}

// versionAt is the record of the version print of the page at id, which isn't
// a gap, and the folder it is in here.
func versionAt(id, print string) (b []byte, r *record, dir string, err error) {
	a, s, err := lockedPage(id)
	if err != nil {
		return nil, nil, "", err
	}
	i := slices.IndexFunc(s.Rows, func(r pageRow) bool { return r.Print == print })
	if i < 0 || s.Rows[i].N == 0 || s.Rows[i].Gap {
		return nil, nil, "", fmt.Errorf("%w: %s has no version %s", ErrNotFound, a.ID, print)
	}
	b, r, err = readRecord(id, print)
	return b, r, versionDir(id, s.Rows[i].N), err
}

func notAsPublished(p string) error { return fmt.Errorf("%s isn't as it was published any more", p) }

// VersionFile is the file on the server of the version print of the page at
// id, which isn't a gap. One with more than MaxCarried says how many parts
// hold it (VersionPart).
func VersionFile(id, print string) (CarriedVersion, error) {
	b, r, dir, err := versionAt(id, print)
	if err != nil {
		return CarriedVersion{}, err
	}
	out := CarriedVersion{Record: b}
	own, size := r.own()
	if size > MaxCarried {
		out.Parts, out.Part = int((size+PartSize-1)/PartSize), PartSize
	} else {
		out.Files = map[string][]byte{}
	}
	for _, f := range own {
		p := filepath.Join(dir, filepath.FromSlash(f.name()))
		if out.Parts > 0 {
			if sum, _, err := hashFile(p); err != nil {
				return CarriedVersion{}, err
			} else if sum != f.SHA {
				return CarriedVersion{}, notAsPublished(p)
			}
			continue
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return CarriedVersion{}, err
		}
		if shaOf(body) != f.SHA {
			return CarriedVersion{}, notAsPublished(p)
		}
		out.Files[f.SHA] = body
	}
	return out, nil
}

// VersionPart is the part i, from 0, of the version print of the page at id.
func VersionPart(id, print string, i int) ([]byte, error) {
	_, r, dir, err := versionAt(id, print)
	if err != nil {
		return nil, err
	}
	own, size := r.own()
	from := int64(i) * PartSize
	if i < 0 || from >= size {
		return nil, fmt.Errorf("%w: version %s has no part %d", ErrNotFound, print, i)
	}
	to := min(from+PartSize, size)
	part := make([]byte, 0, to-from)
	var at int64 // where the file begins
	for _, f := range own {
		if a, b := max(from, at), min(to, at+f.Size); a < b {
			p := filepath.Join(dir, filepath.FromSlash(f.name()))
			if part, err = appendSection(part, p, a-at, b-a); errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, notAsPublished(p)
			} else if err != nil {
				return nil, err
			}
		}
		at += f.Size
	}
	return part, nil
}

// appendSection adds the n bytes from off of the file p to b.
func appendSection(b []byte, p string, off, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	had := len(b)
	b = b[:had+int(n)]
	if _, err := io.ReadFull(io.NewSectionReader(f, off, n), b[had:]); errors.Is(err, io.EOF) {
		return nil, io.ErrUnexpectedEOF
	} else if err != nil {
		return nil, err
	}
	return b, nil
}

// partsSize is what the parts of v, the version print, have together.
func (v *CarriedVersion) partsSize(print string) (int64, error) {
	if printOf(v.Record) != print {
		return 0, errors.New("it isn't what its name says")
	}
	r := &record{}
	if err := json.Unmarshal(v.Record, r); err != nil {
		return 0, err
	}
	for _, f := range r.all() {
		if err := fileFits(f.name(), f.Size); err != nil || f.Size < 0 {
			return 0, cmp.Or(err, fmt.Errorf("%s has %d bytes", f.name(), f.Size))
		}
	}
	_, size := r.own()
	if len(r.Files) > MaxFiles || size > MaxVersion {
		return 0, versionTooLarge(size)
	}
	if v.Part <= 0 || v.Part > mostPart || int64(v.Parts) != (size+v.Part-1)/v.Part {
		return 0, fmt.Errorf("its %d bytes can't be in %d parts of %d", size, v.Parts, v.Part)
	}
	return size, nil
}

// TakeParts puts the parts of v, the version print, together in a file here,
// v.Blob: get reads each that isn't here yet. The ones that came stay when it
// fails, for the next time, until the version is taken (TakePage) or no
// longer wanted (DropParts).
func (v *CarriedVersion) TakeParts(print string, get func(i int) ([]byte, error)) error {
	size, err := v.partsSize(print)
	if err != nil {
		return err
	}
	p := filepath.Join(Dir(), incomingDir, print)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	have, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if have != size {
		// magpie may have ended in the middle of one
		have -= have % v.Part
		if have > size {
			have = 0
		}
		if err := f.Truncate(have); err != nil {
			return err
		}
	}
	for have < size {
		i := int(have / v.Part)
		b, err := get(i)
		if err != nil {
			return err
		}
		if want := min(v.Part, size-have); int64(len(b)) != want {
			return fmt.Errorf("its part %d has %d bytes, not %d", i+1, len(b), want)
		}
		if _, err := f.WriteAt(b, have); err != nil {
			return err
		}
		have += int64(len(b))
	}
	v.Blob = p
	return f.Close()
}

// DropParts removes what came of the versions that aren't wanted any more.
func DropParts(wanted func(print string) bool) error {
	dir := filepath.Join(Dir(), incomingDir)
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	left := 0
	for _, e := range ents {
		if wanted(e.Name()) {
			left++
		} else if rerr := os.Remove(filepath.Join(dir, e.Name())); err == nil {
			err = rerr
		}
	}
	if left == 0 && err == nil {
		err = os.Remove(dir)
	}
	return err
}

func shaOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// OfferPage notes that the server may be given the first n versions of the
// page at id, before it is asked to take them.
func OfferPage(id string, n int) error {
	defer lock()()
	a, err := readMeta(id)
	if err != nil {
		return err
	}
	s, err := readPageSync(a)
	if err != nil {
		return err
	}
	if n > len(s.Rows) {
		return ErrPageChanged
	}
	if n <= s.Offered {
		return nil
	}
	s.Offered = n
	return writePageSync(id, s)
}

// TakePage brings the versions of l this computer doesn't have to the page
// at id, or makes the page: gaps are the ones that are on no server, and get
// reads another's file. They are put in one after another, each only once
// it is whole and is what its print says, and the first that isn't ends it:
// the page is then as it was with the ones before. took is how many came.
func TakePage(ctx context.Context, id string, l Line, gaps map[string]bool, meta PageMeta, get func(ctx context.Context, print string) (CarriedVersion, error)) (took int, err error) {
	if !ValidID(id) || !ValidID(l.Of) || slices.ContainsFunc(l.Prints, func(p string) bool { return !ValidPrint(p) }) {
		return 0, errors.New("the list names a page or a version no magpie makes")
	}
	a, s, err := lockedPage(id)
	if errors.Is(err, ErrNotFound) {
		a, s = nil, &pageSync{Of: l.Of}
	} else if err != nil {
		return 0, err
	}
	if !s.line().within(l) {
		return 0, ErrPageChanged
	}
	for i := len(s.Rows); i < len(l.Prints); i++ {
		if gaps[l.Prints[i]] {
			continue
		}
		v, err := get(ctx, l.Prints[i])
		if err != nil {
			return took, err
		}
		a, s, err = takeVersion(id, a, s, l.Prints[:i+1], meta, v)
		if v.Blob != "" && (err == nil || errors.Is(err, errNotPublished)) {
			os.Remove(v.Blob)
		}
		if err != nil {
			return took, fmt.Errorf("version %s: %w", l.Prints[i], err)
		}
		took++
	}
	return took, nil
}

// checkRecord reads the record of the last of prints, a version of the page
// first made as of, and refuses what no magpie publishes.
func checkRecord(b []byte, of string, prints []string) (*record, error) {
	print := prints[len(prints)-1]
	if printOf(b) != print {
		return nil, errors.New("it isn't what its name says")
	}
	r := &record{}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, err
	}
	parent := ""
	if len(prints) > 1 {
		parent = prints[len(prints)-2]
	}
	if r.Of != of || r.Parent != parent {
		return nil, errors.New("it is of another page")
	}
	if len(r.Files) > MaxFiles {
		return nil, &FileLimit{Max: MaxFiles, Would: len(r.Files)}
	}
	if r.Page.Path != "" {
		return nil, errors.New("its page has a name")
	}
	var size int64
	for i, f := range r.all() {
		if i > 0 {
			if c, err := CleanPath(f.Path); err != nil {
				return nil, err
			} else if c != f.Path {
				return nil, fmt.Errorf("%q isn't a published path", f.Path)
			}
			if i > 1 && (r.Files[i-2].Path >= f.Path || strings.HasPrefix(f.Path, r.Files[i-2].Path+"/")) {
				return nil, fmt.Errorf("%s and %s can't both be there", r.Files[i-2].Path, f.Path)
			}
		}
		if f.Size < 0 || f.In != "" && !slices.Contains(prints[:len(prints)-1], f.In) {
			return nil, fmt.Errorf("%s is in no version before it", f.name())
		}
		if err := fileFits(f.name(), f.Size); err != nil {
			return nil, err
		}
		if size += f.Size; size > MaxVersion {
			return nil, versionTooLarge(size)
		}
	}
	return r, nil
}

// errNotPublished ends what a file is said to be when it isn't.
var errNotPublished = errors.New("isn't what was published")

// takeVersion puts v, the last of prints, in the page at id: a with its line
// s, nil for one that isn't here.
func takeVersion(id string, a *Artifact, s *pageSync, prints []string, meta PageMeta, v CarriedVersion) (*Artifact, *pageSync, error) {
	r, err := checkRecord(v.Record, s.Of, prints)
	if err != nil {
		return nil, nil, err
	}
	n := max(r.N, s.last()+1)
	if n > 1<<24 {
		return nil, nil, fmt.Errorf("its number is %d", r.N)
	}
	// where the files of the versions before it are
	from := map[string]string{} // by sha256
	for _, f := range r.all() {
		if f.In == "" || from[f.SHA] != "" {
			continue
		}
		i := slices.IndexFunc(s.Rows, func(row pageRow) bool { return row.Print == f.In && row.N > 0 })
		if i < 0 {
			return nil, nil, fmt.Errorf("%s is in a version that isn't here", f.name())
		}
		_, before, err := readRecord(id, f.In)
		if err != nil {
			return nil, nil, err
		}
		for _, g := range before.all() {
			if g.SHA == f.SHA {
				from[f.SHA] = filepath.Join(versionDir(id, s.Rows[i].N), filepath.FromSlash(g.name()))
			}
		}
		if from[f.SHA] == "" {
			return nil, nil, fmt.Errorf("%s isn't in the version it is said to be in", f.name())
		}
	}

	tmp := filepath.Join(folder(id), fmt.Sprintf(".v%d-%s", n, newID()[:8]))
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, nil, err
	}
	defer func() {
		os.RemoveAll(tmp)
		os.Remove(folder(id)) // only when nothing was put in it
	}()
	var blob *os.File
	inBlob := map[string]int64{} // where each file begins, by sha256
	if v.Blob != "" {
		if blob, err = os.Open(v.Blob); err != nil {
			return nil, nil, err
		}
		defer blob.Close()
		var at int64
		own, _ := r.own()
		for _, f := range own {
			inBlob[f.SHA], at = at, at+f.Size
		}
	}
	ver := Version{N: n, At: r.At.UTC(), Label: oneLine(r.Label, maxLabel), Agent: oneLine(r.Agent, 64), Contract: oneLine(r.Contract, 64), Asked: r.Asked}
	for _, f := range r.all() {
		dst := filepath.Join(tmp, filepath.FromSlash(f.name()))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, nil, err
		}
		if f.In == "" && blob != nil {
			if err := writeFrom(dst, io.NewSectionReader(blob, inBlob[f.SHA], f.Size)); err != nil {
				return nil, nil, sameName(f.name(), err)
			}
		} else if f.In == "" {
			body, ok := v.Files[f.SHA]
			if !ok {
				return nil, nil, fmt.Errorf("%s isn't in its file", f.name())
			}
			if err := writeNew(dst, body); err != nil {
				return nil, nil, sameName(f.name(), err)
			}
		} else if os.Link(from[f.SHA], dst) != nil {
			if _, err := copyIn(from[f.SHA], dst); err != nil {
				return nil, nil, sameName(f.name(), err)
			}
		}
		if sum, size, err := hashFile(dst); err != nil {
			return nil, nil, err
		} else if sum != f.SHA || size != f.Size {
			return nil, nil, fmt.Errorf("%s %w", f.name(), errNotPublished)
		}
		ver.Size += f.Size
		if f.Path != "" {
			ver.Files = append(ver.Files, f.Path)
		}
	}
	if page, err := os.ReadFile(filepath.Join(tmp, Page)); err != nil {
		return nil, nil, err
	} else if !utf8.Valid(page) {
		return nil, nil, errors.New("the page isn't UTF-8 text")
	}

	defer lock()()
	now, err := readMeta(id)
	line := &pageSync{Of: s.Of}
	switch {
	case err == nil:
		if line, err = readPageSync(now); err != nil {
			return nil, nil, err
		}
	case !errors.Is(err, ErrNotFound):
		return nil, nil, err
	}
	if (now == nil) != (a == nil) || !slices.Equal(line.line().Prints, s.line().Prints) || now != nil && now.Latest().N != line.last() {
		return nil, nil, ErrPageChanged // published to, moved or deleted here since
	}
	var before *Version
	if now == nil {
		if err := clearLeft(id); err != nil {
			return nil, nil, err
		}
		now = &Artifact{ID: id, Created: ver.At}
		meta.fill(now)
		line.Rev, line.Meta = meta.Rev, metaOf(now).sum()
	} else {
		b := *now.Latest()
		before = &b
		if line.away() { // it is back
			now.Archived = false
		}
	}
	// asked again here: the list there may be a newer magpie's
	caps, more := carriedOf(r.Caps)
	ver.Capabilities, ver.Left = withOwn(caps, slices.Compact(slices.Sorted(slices.Values(slices.Concat(r.Left, more)))), before)
	if len(ver.Capabilities) == 0 {
		ver.Capabilities = nil
	}
	if ver.Capabilities.Has("files") && before != nil {
		ver.FilesDir = before.FilesDir
	}
	for _, p := range prints[len(line.Rows) : len(prints)-1] {
		line.Rows = append(line.Rows, pageRow{Print: p, Gap: true})
	}
	line.Rows = append(line.Rows, pageRow{Print: prints[len(prints)-1], N: n, At: ver.At, Got: true})
	line.Offered = max(line.Offered, len(line.Rows))
	if ver.Asked && before != nil {
		now.Latest().keepTitle(now)
	}
	now.Versions = append(now.Versions, ver)
	if ver.At.After(now.Updated) {
		now.Updated = ver.At
	}

	if err := writeRecord(id, prints[len(prints)-1], v.Record); err != nil {
		return nil, nil, err
	}
	os.RemoveAll(versionDir(id, n)) // of a magpie that ended here: no version has it
	os.Chtimes(tmp, time.Now(), time.Now())
	if err := os.Rename(tmp, versionDir(id, n)); err != nil {
		return nil, nil, err
	}
	// the line first: a row whose version isn't in meta.json is passed over
	// (readPageSync), a version with no row would be this computer's own
	if err := writePageSync(id, line); err != nil {
		os.RemoveAll(versionDir(id, n))
		return nil, nil, err
	}
	if err := writeMeta(now); err != nil {
		os.RemoveAll(versionDir(id, n))
		return nil, nil, err
	}
	notifyVersion(id, n)
	return now, line, nil
}

// fill puts m in a, as SetMeta takes it.
func (m PageMeta) fill(a *Artifact) {
	a.Title = oneLine(m.Title, maxTitle)
	if a.Title == "" {
		a.Title = "Untitled"
	}
	a.Description = oneLine(m.Description, maxDescription)
	a.Icon = oneLine(m.Icon, maxIcon)
	a.Folder = oneLine(m.Folder, maxFolder)
	a.SessionContext = cleanSessionContext(m.SessionContext)
}

// TakeMeta gives the page at id what m says, when it is newer than what the
// page has here.
func TakeMeta(id string, m PageMeta) error {
	defer lock()()
	a, err := readMeta(id)
	if err != nil {
		return err
	}
	s, err := readPageSync(a)
	if err != nil {
		return err
	}
	is := metaOf(a)
	if is.Rev = s.Rev; is.sum() != s.Meta { // changed here since it was looked at
		is.Rev++
	}
	if !m.Newer(is) {
		return nil
	}
	m.fill(a)
	s.Rev, s.Meta = m.Rev, metaOf(a).sum()
	if metaOf(a) == (PageMeta{Title: is.Title, Description: is.Description, Icon: is.Icon, Folder: is.Folder, SessionContext: is.SessionContext}) {
		return writePageSync(id, s)
	}
	if err := writeMeta(a); err != nil {
		return err
	}
	return writePageSync(id, s)
}

// clearLeft empties the folder of a page that isn't here: a delete cut short
// leaves what the page had, and nothing of that is the one's that comes.
func clearLeft(id string) error {
	ents, err := os.ReadDir(folder(id))
	if err != nil {
		return err
	}
	closeDB(id)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".v") { // a version on its way in
			continue
		}
		if err := os.RemoveAll(filepath.Join(folder(id), e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// dataStamp says what data.db was like: another one, when it was written.
func dataStamp(id string) string {
	var b strings.Builder
	for _, name := range []string{dataName, dataName + "-wal"} {
		if fi, err := os.Stat(filepath.Join(folder(id), name)); err == nil {
			fmt.Fprintf(&b, "%d.%d ", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return b.String()
}

// ownFiles is whether the page at id keeps something of its own here besides
// its documents: uploads, comments, its server's state or its settings.
func ownFiles(id string) bool {
	if list, err := readAssets(id); err != nil || len(list) > 0 {
		return true
	}
	if ts, err := readThreads(id); err != nil || len(ts) > 0 {
		return true
	}
	// a link's visitors', which stay when it stops
	if f, err := readVisitors(id); err != nil || len(f.Threads) > 0 {
		return true
	}
	if env, err := readEndpointEnvUnlocked(id); err != nil || len(env) > 0 {
		return true
	}
	return serverBytes(id) > 0
}

// carryState is .carry.json: what this computer knows of the pages Sync
// carries that is no one page's.
type carryState struct {
	// On is whether the pages sync, so that a page removed here is noted
	On bool `json:"on,omitempty"`
	// Marks and Gone are lines.go's: they grow, and go with every list
	Marks []string `json:"marks,omitempty"`
	Gone  []Line   `json:"gone,omitempty"`
	// Moving are the addresses being given up, by the old one, and Moved
	// the ones that were
	Moving map[string]PageMoved `json:"moving,omitempty"`
	Moved  map[string]PageMoved `json:"moved,omitempty"`
}

// PageMoved is where a page of this computer went when another computer's
// version of it kept the address.
type PageMoved struct {
	To string    `json:"to"`
	At time.Time `json:"at"`
	// By is the computer whose page has the address now, "" when not known
	By string `json:"by,omitempty"`
	// Agents are the ones that published the page here and haven't been
	// told (MovedFor)
	Agents []string `json:"agents,omitempty"`
	// Unread are the ones that were told and haven't read the page that has
	// the address now (ReadMoved)
	Unread []string `json:"unread,omitempty"`
}

func carryPath() string { return filepath.Join(Dir(), carryName) }

func readCarry() (*carryState, error) {
	c := &carryState{}
	b, err := os.ReadFile(carryPath())
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("%s: %w", carryPath(), err)
	}
	return c, nil
}

// changeCarry changes .carry.json; the store is locked.
func changeCarry(fn func(*carryState)) error {
	c, err := readCarry()
	if err != nil {
		return err
	}
	was, _ := json.Marshal(c)
	fn(c)
	b, err := json.Marshal(c)
	if err != nil || bytes.Equal(b, was) {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return edit.WriteAtomic(carryPath(), b)
}

// CarryPages says whether the pages sync from now on, and gives the marks
// and the removed lines this computer knows.
func CarryPages(on bool) (Marks, []Line, error) {
	defer lock()()
	if err := changeCarry(func(c *carryState) { c.On = on }); err != nil {
		return nil, nil, err
	}
	c, err := readCarry()
	if err != nil {
		return nil, nil, err
	}
	if !on {
		if err := DropParts(func(string) bool { return false }); err != nil {
			return nil, nil, err
		}
	}
	m := Marks{}
	for _, p := range c.Marks {
		m[p] = true
	}
	return m, c.Gone, nil
}

// KnowPages adds what the lists on the server say to what is known here.
func KnowPages(m Marks, gone []Line) error {
	defer lock()()
	return changeCarry(func(c *carryState) {
		for p := range m {
			if ValidPrint(p) && !slices.Contains(c.Marks, p) {
				c.Marks = append(c.Marks, p)
			}
		}
		slices.Sort(c.Marks)
		for _, l := range gone {
			c.bury(l)
		}
	})
}

func (c *carryState) bury(l Line) {
	if len(l.Prints) > 0 && !slices.ContainsFunc(c.Gone, func(g Line) bool { return g.Of == l.Of && slices.Equal(g.Prints, l.Prints) }) {
		c.Gone = append(c.Gone, l)
	}
}

// noteDelete keeps that the page a is removed here, for the other computers
// it was given to; the store is locked. The page goes whatever comes of it:
// at worst another computer brings it back.
func noteDelete(a *Artifact) {
	s, err := readPageSync(a)
	if err == nil {
		l := s.line()
		l.Prints = l.Prints[:min(s.Offered, len(l.Prints))]
		err = changeCarry(func(c *carryState) {
			if c.On {
				c.bury(l)
			}
		})
	}
	if err != nil {
		log.Printf("artifact: noting that %s was deleted: %v", a.ID, err)
	}
}

// PageAway takes the page at id away, removed on another computer when its
// newest version was last. One that has something of its own here, or a
// shared link, is archived instead, once: it is the user's from then on. Its
// link on the local network stops.
func PageAway(id, last string) error {
	defer lock()()
	a, err := readMeta(id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s, err := readPageSync(a)
	if err != nil {
		return err
	}
	if s.away() {
		return nil
	}
	if len(s.Rows) == 0 || s.Rows[len(s.Rows)-1].Print != last || a.Latest().N != s.last() {
		return ErrPageChanged
	}
	docs, _, err := dbTotals(id)
	if err != nil {
		return err
	}
	_, statErr := os.Lstat(filepath.Join(folder(id), shareName))
	_, lanErr := os.Lstat(lanPath(id))
	onLAN := !errors.Is(lanErr, fs.ErrNotExist)
	if docs > 0 || ownFiles(id) || !errors.Is(statErr, fs.ErrNotExist) || onLAN {
		if s.Kept = last; !a.Archived {
			a.Archived = true
			if err := writeMeta(a); err != nil {
				return err
			}
		}
		// the network it was opened from here doesn't go on having a page
		// that was removed
		if onLAN {
			if err := emptyLAN(id); err != nil {
				return err
			}
		}
		if err := writePageSync(id, s); err != nil {
			return err
		}
		if onLAN {
			os.Remove(lanPath(id)) // empty, it shares nothing where it stays
		}
		return nil
	}
	return removePage(id)
}

// PageDataAt notes the computer that has the data of the page at id, for one
// that has none here; "" when no other has any.
func PageDataAt(id, computer string) error {
	defer lock()()
	a, err := readMeta(id)
	if err != nil {
		return err
	}
	s, err := readPageSync(a)
	if err != nil || s.DataAt == computer {
		return err
	}
	s.DataAt = computer
	return writePageSync(id, s)
}

// moveHooks take what another package keeps by a page's id along.
var (
	moveHooksMu sync.Mutex
	moveHooks   []moveHook
)

type moveHook struct {
	busy  func(id string) bool
	moved func(old, id string)
}

// OnMovePage has moved run when the page at old gets the address id, after
// its folder has: what is kept in memory by the old one goes, or goes with
// it. While busy says so, an agent working on the page say, it stays.
func OnMovePage(busy func(id string) bool, moved func(old, id string)) {
	moveHooksMu.Lock()
	defer moveHooksMu.Unlock()
	moveHooks = append(moveHooks, moveHook{busy, moved})
}

func hooksOnMove() []moveHook {
	moveHooksMu.Lock()
	defer moveHooksMu.Unlock()
	return slices.Clone(moveHooks)
}

// ErrPageBusy is a page that can't move now, for what goes on with it.
var ErrPageBusy = errors.New("the page is in use")

// MovePage gives the page at old the address id, with all this computer
// keeps for it: another computer's page has the old one now (by, "" when
// not known). A page there already, or a folder something holds open
// (Windows), is an error and nothing moves; it is tried again next time.
func MovePage(old, id, by string) error {
	if !ValidID(old) || !ValidID(id) || old == id {
		return fmt.Errorf("a page can't move from %q to %q", old, id)
	}
	if slices.ContainsFunc(hooksOnMove(), func(h moveHook) bool { return h.busy(old) }) {
		return ErrPageBusy
	}
	// no upload to its shared link, or of its files, while it moves
	shareMu.Lock()
	defer shareMu.Unlock()
	defer lock()()
	a, err := readMeta(old)
	if err != nil {
		return err
	}
	if _, err := readMeta(id); !errors.Is(err, ErrNotFound) {
		return errors.Join(fmt.Errorf("a page is at %s already", id), err)
	}
	s, err := readPageSync(a)
	if err != nil {
		return err
	}
	m := PageMoved{To: id, At: clock().Truncate(time.Second), By: by}
	for _, v := range a.Versions {
		mine := !slices.ContainsFunc(s.Rows, func(r pageRow) bool { return r.Got && r.N == v.N })
		if mine && !slices.Contains(m.Agents, v.Agent) {
			m.Agents = append(m.Agents, v.Agent)
		}
	}
	if err := changeCarry(func(c *carryState) {
		if c.Moving == nil {
			c.Moving = map[string]PageMoved{}
		}
		c.Moving[old] = m
	}); err != nil {
		return err
	}
	return endMove(old, m)
}

// endMoves ends the moves a magpie that was stopped left half way.
func endMoves() error {
	c, err := readCarry()
	if err != nil || len(c.Moving) == 0 {
		return err
	}
	shareMu.Lock()
	defer shareMu.Unlock()
	defer lock()()
	if c, err = readCarry(); err != nil {
		return err
	}
	var bad []error
	for old, m := range c.Moving {
		bad = append(bad, endMove(old, m))
	}
	return errors.Join(bad...)
}

// endMove does what is left of a move that .carry.json has under way. The
// folder is renamed whole, so nothing in it can stay behind; its meta.json
// says the new id after, and until then no page is at either address.
func endMove(old string, m PageMoved) error {
	closeDB(old)
	closeDB(m.To)
	_, err := os.Lstat(filepath.Join(folder(m.To), metaName))
	if errors.Is(err, fs.ErrNotExist) {
		os.RemoveAll(folder(m.To)) // what a delete cut short left
		if err = os.Rename(folder(old), folder(m.To)); err != nil {
			// it stays where it was, whole
			return errors.Join(err, changeCarry(func(c *carryState) { delete(c.Moving, old) }))
		}
	}
	if err != nil {
		return err
	}
	p := filepath.Join(folder(m.To), metaName)
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	a := &Artifact{}
	if err := json.Unmarshal(b, a); err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	if a.ID != m.To {
		a.ID = m.To
		if err := writeMeta(a); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(RunsDir(old)); err == nil {
		os.RemoveAll(RunsDir(m.To))
		if err := os.Rename(RunsDir(old), RunsDir(m.To)); err != nil {
			return err
		}
	}
	// before the state says it is done, so that a magpie stopped here does it
	// again
	for _, h := range hooksOnMove() {
		h.moved(old, m.To)
	}
	if err := changeCarry(func(c *carryState) {
		delete(c.Moving, old)
		if c.Moved == nil {
			c.Moved = map[string]PageMoved{}
		}
		c.Moved[old] = m
	}); err != nil {
		return err
	}
	linkReads.Delete(old)
	// whoever looks at the old address reads it again: another page's, or
	// none
	tell(Change{Artifact: old})
	return nil
}

// runsDir is where the runs of a page's agents are that have no folder.
const runsDir = ".runs"

// RunsDir is the folder of page id's agents that have no other.
func RunsDir(id string) string { return filepath.Join(Dir(), runsDir, id) }

// MovedFor is where the page of this computer at id went, when agent ("" for
// one that isn't known) published it here and hasn't been told that id is
// another computer's page now. It says so once: the next time, id is that
// page, which the agent hasn't read yet (MovedUnread).
func MovedFor(id, agent string) (PageMoved, bool) {
	c, err := seenCarry()
	if err != nil || !slices.Contains(c.Moved[id].Agents, agent) {
		return PageMoved{}, false
	}
	defer lock()()
	var m PageMoved
	told := false
	err = changeCarry(func(c *carryState) {
		m = c.Moved[id]
		if i := slices.Index(m.Agents, agent); i >= 0 {
			left := m
			left.Agents = slices.Delete(slices.Clone(m.Agents), i, i+1)
			left.Unread = append(slices.Clone(m.Unread), agent)
			c.Moved[id], told = left, true
		}
	})
	if err != nil || !told {
		return PageMoved{}, false
	}
	return m, true
}

// MovedUnread is whether agent worked on the page that was at id, and hasn't
// read the one that is there now: what it knows of id is its own page, and
// the two may well have the same version numbers.
func MovedUnread(id, agent string) bool {
	c, err := seenCarry()
	return err == nil && slices.Contains(c.Moved[id].Unread, agent)
}

// ReadMoved says that agent has read the page at id.
func ReadMoved(id, agent string) error {
	if !MovedUnread(id, agent) {
		return nil
	}
	defer lock()()
	return changeCarry(func(c *carryState) {
		m, ok := c.Moved[id]
		if ok {
			m.Unread = slices.DeleteFunc(slices.Clone(m.Unread), func(a string) bool { return a == agent })
			c.Moved[id] = m
		}
	})
}

// carrySeen is .carry.json as it was last read, for what asks on every call
// of a page.
var carrySeen struct {
	sync.Mutex
	path string
	fi   fs.FileInfo // nil: there was none
	c    *carryState
}

// seenCarry is what .carry.json says now, read again only once it changed;
// nobody writes to what it returns. One that can't be read is as it was
// when it could: only when it never could is that an error.
func seenCarry() (*carryState, error) {
	p := carryPath()
	fi, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		fi, err = nil, nil
	}
	carrySeen.Lock()
	defer carrySeen.Unlock()
	was := carrySeen.c
	if carrySeen.path != p {
		was = nil
	}
	if err == nil && was != nil {
		old := carrySeen.fi
		if fi == nil && old == nil || fi != nil && old != nil && os.SameFile(fi, old) && fi.Size() == old.Size() && fi.ModTime().Equal(old.ModTime()) {
			return was, nil
		}
	}
	c := was
	if err == nil {
		c, err = readCarry()
	}
	if err != nil {
		if was != nil {
			return was, nil
		}
		return nil, err
	}
	carrySeen.path, carrySeen.fi, carrySeen.c = p, fi, c
	return c, nil
}

// addressOf is what a token of the page at id is made for: id, and once
// another page has had that address before, where that one went. A tab that
// shows the page that moved so reaches nothing of the one that came.
func addressOf(id string) (string, error) {
	c, err := seenCarry()
	if err != nil {
		return "", err
	}
	if m, ok := c.Moved[id]; ok {
		return id + "\x00" + m.To, nil
	}
	return id, nil
}

// KeptAs is the name the viewer's browser keeps their answers for the page at
// id by (its camera, their files, the tools it may call), and those for its own
// tools: id, and once another page has had that address before, one of its own,
// so the page that came has none of what was allowed the one that was there. It
// doesn't say where that one went: whoever may open this page reads it.
func KeptAs(id string) (string, error) {
	c, err := seenCarry()
	if err != nil {
		return "", err
	}
	if m, ok := c.Moved[id]; ok {
		return id + "~" + strconv.FormatInt(m.At.UnixMilli(), 36), nil
	}
	return id, nil
}

// MovedTo is where the page of this computer that was at id went, "" when
// none did.
func MovedTo(id string) string {
	c, err := seenCarry()
	if err != nil {
		return ""
	}
	return c.Moved[id].To
}

// OwnTarget is the page that version n of a means by id. One that a page of
// this computer named before the page at id moved is where that went.
func OwnTarget(a *Artifact, n int, id string) string {
	c, err := seenCarry()
	if err != nil {
		return id
	}
	m, ok := c.Moved[id]
	v := a.Version(n)
	if !ok || v == nil || !v.At.Before(m.At) {
		return id
	}
	s, err := readPageSync(a)
	if err != nil || slices.ContainsFunc(s.Rows, func(r pageRow) bool { return r.Got && r.N == v.N }) {
		return id
	}
	return m.To
}
