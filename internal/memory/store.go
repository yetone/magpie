package memory

// Memory is kept as a folder, Dir, beside where memory.json was:
//
//   - <id>.md, one a memory: its fields as YAML front matter, its text as
//     the body. The file is the memory. One the user edits by hand is read
//     as the user's change (Origin user, Edited: Fixed, so nothing a
//     machine does writes over it), and one they add is a memory of
//     theirs, its file name its id.
//   - meta.json: what isn't one memory's. The projects, the published
//     digests, the texts dismissed, the memories removed, the suggestions
//     declined, when each memory was last used (so a search rewrites this
//     file, not the memory's), and each memory file's hash as magpie last
//     wrote it, which tells a hand edit from magpie's own.
//   - index.json: each file's size, time, hash and what it says, so a
//     read parses only the files that changed since. It is a cache, never
//     read for what isn't in the files: deleted, it is made again.
//   - journal.json, while a change to more than one file is written:
//     every file the change writes, put down first, so a change cut off
//     halfway is finished by the next read, never left half done.
//
// memory.json, from before, is moved into the folder on the first read
// (migrate) and kept as memory.json.migrated.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lastgood"
)

// Path is memory.json, where memory was kept before Dir; a variable for
// tests, which moves Dir with it.
var Path = func() string { return appdir.Join(appdir.Config(), "memory.json") }

// Dir is the folder memory is kept in.
func Dir() string { return filepath.Join(filepath.Dir(Path()), "memory") }

const (
	metaName    = "meta.json"
	indexName   = "index.json"
	journalName = "journal.json"
)

func in(name string) string { return filepath.Join(Dir(), name) }

var mu = filelock.Mutex{Path: func() string { return Dir() + ".lock" }}

// meta is meta.json.
type meta struct {
	Version     int                          `json:"version"`
	Projects    map[string]*Project          `json:"projects,omitempty"`
	Digest      map[string]string            `json:"digest,omitempty"`
	DigestFor   map[string]map[string]string `json:"digestFor,omitempty"`
	DigestNoWhy bool                         `json:"digestNoWhy,omitempty"`
	Published   time.Time                    `json:"published,omitzero"`
	Dismissed   []string                     `json:"dismissed,omitempty"`
	// DismissedScoped: file.DismissedScoped
	DismissedScoped map[string][]string  `json:"dismissedScoped,omitempty"`
	Removed         map[string]time.Time `json:"removed,omitempty"`
	Declined        []string             `json:"declined,omitempty"`
	Used            map[string]use       `json:"used,omitempty"`
	Written         map[string]string    `json:"written,omitempty"`
}

// use is when a search last returned a memory, and how often, and the
// days it was reinforced (reinforce.go).
type use struct {
	At      time.Time `json:"at"`
	Uses    int       `json:"uses,omitempty"`
	Days    []string  `json:"days,omitempty"`
	Prior   int       `json:"prior,omitempty"`
	PriorAt time.Time `json:"priorAt,omitzero"`
}

// front is a memory file's front matter.
type front struct {
	Kind         string   `yaml:"kind,omitempty"`
	Scope        string   `yaml:"scope,omitempty"`
	Status       string   `yaml:"status,omitempty"`
	Origin       string   `yaml:"origin,omitempty"`
	Pinned       bool     `yaml:"pinned,omitempty"`
	Tags         []string `yaml:"tags,omitempty,flow"`
	Why          string   `yaml:"why,omitempty"`
	SupersededBy string   `yaml:"supersededBy,omitempty"`
	Skill        string   `yaml:"skill,omitempty"`
	Created      string   `yaml:"created,omitempty"`
	Updated      string   `yaml:"updated,omitempty"`
	Edited       string   `yaml:"edited,omitempty"`
	Sources      []source `yaml:"sources,omitempty"`
}

type source struct {
	Agent   string `yaml:"agent,omitempty"`
	Session string `yaml:"session,omitempty"`
	Dir     string `yaml:"dir,omitempty"`
	Project string `yaml:"project,omitempty"`
	File    string `yaml:"file,omitempty"`
	Quote   string `yaml:"quote,omitempty"`
	By      string `yaml:"by,omitempty"`
	At      string `yaml:"at,omitempty"`
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

// unstamp reads a time as magpie writes it, or as a person may: a date, or
// a date and time with no zone (local).
func unstamp(s string, or time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return or, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	for _, l := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q isn't a time", s)
}

// encode is m's file.
func encode(m *Memory) ([]byte, error) {
	fr := front{Kind: m.Kind, Scope: m.Scope, Status: m.Status, Origin: m.Origin, Pinned: m.Pinned, Tags: m.Tags, Why: m.Why,
		SupersededBy: m.SupersededBy, Skill: m.Skill, Created: stamp(m.Created), Updated: stamp(m.Updated), Edited: stamp(m.Edited)}
	for _, s := range m.Sources {
		fr.Sources = append(fr.Sources, source{Agent: s.Agent, Session: s.Session, Dir: s.Dir, Project: s.Project, File: s.File, Quote: s.Quote, By: s.By, At: stamp(s.At)})
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if err := e.Encode(fr); err != nil {
		return nil, err
	}
	e.Close()
	b.WriteString("---\n\n")
	b.WriteString(m.Text)
	b.WriteString("\n")
	return b.Bytes(), nil
}

// decode reads the file of the memory with id, changed at mod. What the
// front matter leaves out is what a memory the user adds is: a fact that
// holds everywhere, in use, theirs, made at mod.
func decode(id string, b []byte, mod time.Time) (*Memory, error) {
	s := strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\ufeff")
	var fr front
	body := s
	if rest, ok := strings.CutPrefix(s, "---\n"); ok {
		var head string
		switch i := strings.Index(rest, "\n---\n"); {
		case strings.HasPrefix(rest, "---\n"):
			head, body = "", rest[4:]
		case i >= 0:
			head, body = rest[:i], rest[i+5:]
		case strings.HasSuffix(rest, "\n---"):
			head, body = rest[:len(rest)-4], ""
		default:
			return nil, errors.New("its front matter has no closing ---")
		}
		if err := yaml.Unmarshal([]byte(head), &fr); err != nil {
			return nil, fmt.Errorf("its front matter: %w", err)
		}
	}
	m := &Memory{ID: id, Text: strings.TrimSpace(body), Kind: cmpOr(fr.Kind, Fact), Scope: scopeOf(fr.Scope),
		Status: cmpOr(fr.Status, Active), Origin: cmpOr(fr.Origin, FromUser), Pinned: fr.Pinned, Tags: CleanTags(fr.Tags),
		Why: strings.TrimSpace(fr.Why), SupersededBy: fr.SupersededBy, Skill: fr.Skill}
	if len(m.Tags) == 0 {
		m.Tags = nil
	}
	var err error
	if m.Created, err = unstamp(fr.Created, mod); err != nil {
		return nil, err
	}
	if m.Updated, err = unstamp(fr.Updated, mod); err != nil {
		return nil, err
	}
	if m.Edited, err = unstamp(fr.Edited, time.Time{}); err != nil {
		return nil, err
	}
	for _, src := range fr.Sources {
		at, err := unstamp(src.At, time.Time{})
		if err != nil {
			return nil, err
		}
		m.Sources = append(m.Sources, Source{Agent: src.Agent, Session: src.Session, Dir: src.Dir, Project: src.Project, File: src.File, Quote: src.Quote, By: src.By, At: at})
	}
	if err := check(m); err != nil {
		return nil, err
	}
	return m, nil
}

func cmpOr(s, or string) string {
	if s = strings.TrimSpace(s); s != "" {
		return strings.ToLower(s)
	}
	return or
}

// validID is an id that can name a file in Dir: one from another computer
// that can't is never written.
func validID(id string) bool {
	return id != "" && len(id) <= 100 && !strings.HasPrefix(id, ".") && !strings.ContainsAny(id, `/\:*?"<>|`) &&
		!strings.ContainsFunc(id, func(r rune) bool { return r < ' ' })
}

func hashOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// entry is one file in index.json.
type entry struct {
	Size   int64     `json:"size"`
	Mod    time.Time `json:"mod"`
	Hash   string    `json:"hash"`
	Memory *Memory   `json:"memory"`
}

type index struct {
	Version int               `json:"version"`
	Files   map[string]*entry `json:"files"`
}

// settled is how far from now a memory file's time is before the index
// keeps the file. A file system's clock stands still for some milliseconds
// at a time (4 on many Linux kernels), so a file written twice in one of
// those, to the same size, has one size and time for both texts, and the
// index would go on giving the first: a change was read as it was before,
// and the next one, its file not being what was read, was taken for the
// user's own edit and dropped. A test sets it.
var settled = time.Second

// loadIndex is index.json, empty when it isn't there or can't be read: it
// is only a cache.
func loadIndex() *index {
	x := &index{}
	if b, err := os.ReadFile(in(indexName)); err == nil {
		json.Unmarshal(b, x)
	}
	if x.Version != 1 || x.Files == nil {
		x = &index{Version: 1, Files: map[string]*entry{}}
	}
	return x
}

// noted are the memory files read as broken, by name and hash, so each is
// logged once.
var noted sync.Map

type mdStamp struct {
	name string
	size int64
	mod  time.Time
}

// memSnap caches the last decoded folder snapshot and index.json in process,
// guarded by mu. Validated against os.ReadDir + each file's (size, modTime),
// matching index.json's own freshness check while skipping repeated disk reads
// and JSON decoding of meta.json and index.json.
var memSnap struct {
	dir       string
	metaExist bool
	metaSize  int64
	metaMod   time.Time
	md        []mdStamp
	idx       *index
	file      *file
}

func cloneFileDeep(src *file) *file {
	if src == nil {
		return nil
	}
	out := *src
	if src.Memories != nil {
		out.Memories = make([]*Memory, len(src.Memories))
		for i, m := range src.Memories {
			c := *m
			c.Tags = slices.Clone(m.Tags)
			c.Sources = slices.Clone(m.Sources)
			c.Reinforced = slices.Clone(m.Reinforced)
			out.Memories[i] = &c
		}
	}
	if src.Projects != nil {
		out.Projects = make(map[string]*Project, len(src.Projects))
		for k, p := range src.Projects {
			if p == nil {
				out.Projects[k] = nil
				continue
			}
			c := *p
			c.Roots = slices.Clone(p.Roots)
			out.Projects[k] = &c
		}
	}
	out.Digest = maps.Clone(src.Digest)
	if src.DigestFor != nil {
		out.DigestFor = make(map[string]map[string]string, len(src.DigestFor))
		for k, v := range src.DigestFor {
			out.DigestFor[k] = maps.Clone(v)
		}
	}
	out.Dismissed = slices.Clone(src.Dismissed)
	if src.DismissedScoped != nil {
		out.DismissedScoped = make(map[string][]string, len(src.DismissedScoped))
		for k, v := range src.DismissedScoped {
			out.DismissedScoped[k] = slices.Clone(v)
		}
	}
	out.Removed = maps.Clone(src.Removed)
	out.Declined = slices.Clone(src.Declined)
	out.seen = maps.Clone(src.seen)
	out.broken = maps.Clone(src.broken)
	out.written = maps.Clone(src.written)
	out.counts = nil
	out.wordIdx = nil
	return &out
}

func cloneFileShallow(src *file) *file {
	if src == nil {
		return nil
	}
	out := *src
	out.Memories = slices.Clone(src.Memories)
	out.Projects = maps.Clone(src.Projects)
	return &out
}

func snapshotMatches(dir string, es []os.DirEntry) bool {
	if memSnap.file == nil || memSnap.dir != dir {
		return false
	}
	metaExist := false
	var metaSize int64
	var metaMod time.Time
	hasMetaOther := false
	mi := 0
	for _, e := range es {
		name := e.Name()
		if name == journalName {
			return false
		}
		if name == metaName {
			info, err := e.Info()
			if err != nil {
				return false
			}
			metaExist, metaSize, metaMod = true, info.Size(), info.ModTime()
			continue
		}
		if strings.HasPrefix(name, metaName) {
			hasMetaOther = true
			continue
		}
		id, ok := strings.CutSuffix(name, ".md")
		if e.IsDir() || !ok || !validID(id) {
			continue
		}
		if mi >= len(memSnap.md) || memSnap.md[mi].name != name {
			return false
		}
		info, err := e.Info()
		if err != nil || info.Size() != memSnap.md[mi].size || !info.ModTime().Equal(memSnap.md[mi].mod) {
			return false
		}
		mi++
	}
	if mi != len(memSnap.md) || metaExist != memSnap.metaExist {
		return false
	}
	if !metaExist {
		if hasMetaOther {
			return false
		}
		if _, err := os.Stat(Path()); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		return true
	}
	return metaSize == memSnap.metaSize && metaMod.Equal(memSnap.metaMod)
}

// listedMatches is snapshotMatches from one bulk listing of dir
// (getattrlistbulk on macOS) instead of a ReadDir and an lstat of every
// file: readShared runs on each search, digest and publish check, and with
// a few hundred memories those lstats were ~4.5 MB of a live idle
// gateway's 5 minutes. listed is false where the system has no such
// listing, the folder couldn't be read, or an entry the snapshot judges by
// its lstat isn't a regular file; the caller then asks snapshotMatches.
func listedMatches(dir string) (match, listed bool) {
	if memSnap.file == nil || memSnap.dir != dir {
		return false, false
	}
	metaExist, hasMetaOther, journal, odd := false, false, false, false
	var metaSize, metaMod int64
	seen := 0
	same := true
	ok := dirent.Each(dir, func(name string, s dirent.Stat) bool {
		switch {
		case name == journalName:
			journal = true
			return false
		case name == metaName:
			if s.Mode != 0 {
				odd = true
				return false
			}
			metaExist, metaSize, metaMod = true, s.Size, s.Mod
			return true
		case strings.HasPrefix(name, metaName):
			hasMetaOther = true
			return true
		}
		id, ok := strings.CutSuffix(name, ".md")
		if s.Mode == fs.ModeDir || !ok || !validID(id) {
			return true
		}
		if s.Mode != 0 {
			odd = true
			return false
		}
		i, found := slices.BinarySearchFunc(memSnap.md, name, func(m mdStamp, name string) int { return strings.Compare(m.name, name) })
		if !found || memSnap.md[i].size != s.Size || memSnap.md[i].mod.UnixNano() != s.Mod {
			same = false
			return false
		}
		seen++
		return true
	})
	switch {
	case journal:
		return false, true
	case odd || !ok:
		return false, false
	case !same || seen != len(memSnap.md) || metaExist != memSnap.metaExist:
		return false, true
	case !metaExist:
		if hasMetaOther {
			return false, true
		}
		_, err := os.Stat(Path())
		return errors.Is(err, fs.ErrNotExist), true
	}
	return metaSize == memSnap.metaSize && metaMod == memSnap.metaMod.UnixNano(), true
}

// readShared reads memory from Dir under mu, returning the cached read-only
// snapshot when nothing in Dir has changed. Callers must not mutate it.
func readShared() (*file, error) {
	dir := Dir()
	var dirErr error
	if match, listed := listedMatches(dir); match {
		return memSnap.file, nil
	} else if !listed {
		var es []os.DirEntry
		es, dirErr = os.ReadDir(dir)
		if dirErr == nil && snapshotMatches(dir, es) {
			return memSnap.file, nil
		}
	}
	if errors.Is(dirErr, fs.ErrNotExist) && memSnap.file != nil && memSnap.dir == dir && !memSnap.metaExist && len(memSnap.md) == 0 {
		if _, err := os.Stat(Path()); errors.Is(err, fs.ErrNotExist) {
			return memSnap.file, nil
		}
	}
	if err := replay(); err != nil {
		memSnap.file = nil
		return nil, err
	}
	f := &file{Version: 1, seen: map[string]string{}, broken: map[string]bool{}, written: map[string]string{}}
	var mt meta
	b, err := lastgood.Read(in(metaName), lastgood.Into[meta])
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if _, err := os.Stat(Path()); !errors.Is(err, fs.ErrNotExist) {
			memSnap.file = nil
			return migrate()
		}
	case err != nil:
		memSnap.file = nil
		return nil, err
	default:
		if err := json.Unmarshal(b, &mt); err != nil {
			memSnap.file = nil
			return nil, err
		}
		f.metaB = b
		f.Projects, f.Digest, f.DigestFor, f.DigestNoWhy, f.Published, f.Dismissed, f.Removed, f.Declined = mt.Projects, mt.Digest, mt.DigestFor, mt.DigestNoWhy, mt.Published, mt.Dismissed, mt.Removed, mt.Declined
		f.DismissedScoped = mt.DismissedScoped
		if mt.Written != nil {
			f.written = mt.Written
		}
	}
	es, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		memSnap.file = nil
		return nil, err
	}
	var x *index
	if memSnap.dir == dir && memSnap.idx != nil {
		x = memSnap.idx
	} else {
		x = loadIndex()
	}
	dirty := false
	names := make(map[string]bool, len(es))
	stamps := make([]mdStamp, 0, len(es))
	metaExist := false
	var metaSize int64
	var metaMod time.Time
	cacheable := true
	for _, e := range es {
		name := e.Name()
		if name == metaName {
			if info, ierr := e.Info(); ierr == nil {
				metaExist, metaSize, metaMod = true, info.Size(), info.ModTime()
			} else {
				cacheable = false
			}
			continue
		}
		id, ok := strings.CutSuffix(name, ".md")
		if e.IsDir() || !ok || !validID(id) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			f.broken[id] = true
			cacheable = false
			continue
		}
		stamps = append(stamps, mdStamp{name: name, size: info.Size(), mod: info.ModTime()})
		names[name] = true
		var m *Memory
		var h string
		if en := x.Files[name]; en != nil && en.Memory != nil && en.Size == info.Size() && en.Mod.Equal(info.ModTime()) {
			c := *en.Memory
			m, h = &c, en.Hash
		} else {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if errors.Is(err, fs.ErrNotExist) {
				stamps = stamps[:len(stamps)-1]
				continue
			}
			if err != nil {
				f.broken[id] = true
				cacheable = false
				continue
			}
			h = hashOf(data)
			if m, err = decode(id, data, info.ModTime()); err != nil {
				f.broken[id], f.seen[id] = true, h
				if _, was := noted.LoadOrStore(name+h, true); !was {
					log.Printf("memory: %s can't be read, left as it is: %v", name, err)
				}
				delete(x.Files, name)
				cacheable = false
				continue
			}
			if time.Since(info.ModTime()).Abs() >= settled {
				x.Files[name] = &entry{Size: info.Size(), Mod: info.ModTime(), Hash: h, Memory: m}
				dirty = true
			} else if x.Files[name] != nil {
				delete(x.Files, name)
				dirty = true
			}
			c := *m
			m = &c
		}
		f.seen[id] = h
		if f.metaB != nil && f.written[id] != h {
			// changed, or added, by hand: the user's
			t := info.ModTime()
			if t.Before(m.Updated) {
				t = m.Updated
			}
			m.Origin, m.Updated, m.Edited = FromUser, t, t
		}
		if u, ok := mt.Used[id]; ok {
			m.Used, m.Uses = u.At, u.Uses
			m.Reinforced, m.Prior, m.PriorAt = u.Days, u.Prior, u.PriorAt
		}
		f.Memories = append(f.Memories, m)
	}
	for name := range x.Files {
		if !names[name] {
			delete(x.Files, name)
			dirty = true
		}
	}
	if dirty && len(es) > 0 {
		if b, err := json.Marshal(x); err == nil {
			edit.WriteAtomic(in(indexName), b) // a cache: a failed write costs a parse
		}
	}
	slices.SortFunc(f.Memories, func(a, b *Memory) int {
		if c := a.Created.Compare(b.Created); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	memSnap.dir = dir
	memSnap.idx = x
	if cacheable && (metaExist || f.metaB == nil) {
		f.wordIdx = &wordIndex{}
		memSnap.metaExist, memSnap.metaSize, memSnap.metaMod = metaExist, metaSize, metaMod
		memSnap.md = stamps
		memSnap.file = f
	} else {
		memSnap.file = nil
	}
	return f, nil
}

// read reads memory from Dir, under mu, returning an isolated copy safe for
// callers to mutate.
func read() (*file, error) {
	f, err := readShared()
	if err != nil {
		return nil, err
	}
	return cloneFileDeep(f), nil
}

// writeMetaOnly writes meta.json when only meta fields (such as Used, Uses,
// Reinforced from Search's touch) changed, avoiding re-encoding and hashing
// every unchanged .md file.
func writeMetaOnly(f *file) error {
	written := maps.Clone(f.written)
	if written == nil {
		written = map[string]string{}
	}
	mt := meta{Version: 1, Projects: f.Projects, Digest: f.Digest, DigestFor: f.DigestFor, DigestNoWhy: f.DigestNoWhy, Published: f.Published, Dismissed: f.Dismissed,
		Removed: f.Removed, Declined: f.Declined, Written: written, DismissedScoped: f.DismissedScoped}
	kept := make(map[string]bool, len(f.Memories))
	for _, m := range f.Memories {
		if !validID(m.ID) || f.broken[m.ID] || kept[m.ID] {
			continue
		}
		kept[m.ID] = true
		if !m.Used.IsZero() || m.Uses > 0 || len(m.Reinforced) > 0 || m.Prior > 0 {
			if mt.Used == nil {
				mt.Used = map[string]use{}
			}
			mt.Used[m.ID] = use{At: m.Used, Uses: m.Uses, Days: m.Reinforced, Prior: m.Prior, PriorAt: m.PriorAt}
		}
		if h, ok := f.seen[m.ID]; ok && (f.metaB == nil || f.written[m.ID] == h) {
			written[m.ID] = h
		}
	}
	for id := range written {
		if !kept[id] && !f.broken[id] {
			delete(written, id)
		}
	}
	if len(written) == 0 {
		mt.Written = nil
	}
	mb, err := json.MarshalIndent(mt, "", "  ")
	if err != nil {
		return err
	}
	if f.metaB != nil && bytes.Equal(mb, f.metaB) {
		return nil
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	if err := putDown([]op{{Name: metaName, Data: string(mb)}}); err != nil {
		memSnap.file = nil
		return err
	}
	f.metaB = mb
	if len(written) > 0 {
		f.written = written
	}
	if info, err := os.Stat(in(metaName)); err == nil && memSnap.dir == Dir() {
		memSnap.metaExist, memSnap.metaSize, memSnap.metaMod = true, info.Size(), info.ModTime()
		memSnap.file = f
	} else {
		memSnap.file = nil
	}
	return nil
}

// op is one file a write puts down (Data) or removes (Del).
type op struct {
	Name string `json:"name"`
	Data string `json:"data,omitempty"`
	Del  bool   `json:"del,omitempty"`
}

type journal struct {
	Ops []op `json:"ops"`
}

// write writes what changed in f since read: each memory file whose text
// is new, each removed, and meta.json. Changing more than one, it puts
// every file down in journal.json first. A memory file that changed on
// disk since read (a hand edit made meanwhile) is left as it is: the
// user's edit stays, and the next read takes it.
func write(f *file) error {
	memSnap.file = nil
	written := maps.Clone(f.written)
	if written == nil {
		written = map[string]string{}
	}
	mt := meta{Version: 1, Projects: f.Projects, Digest: f.Digest, DigestFor: f.DigestFor, DigestNoWhy: f.DigestNoWhy, Published: f.Published, Dismissed: f.Dismissed,
		Removed: f.Removed, Declined: f.Declined, Written: written, DismissedScoped: f.DismissedScoped}
	var ops []op
	kept := map[string]bool{}
	for _, m := range f.Memories {
		if !validID(m.ID) || f.broken[m.ID] || kept[m.ID] {
			continue
		}
		kept[m.ID] = true
		if !m.Used.IsZero() || m.Uses > 0 || len(m.Reinforced) > 0 || m.Prior > 0 {
			if mt.Used == nil {
				mt.Used = map[string]use{}
			}
			mt.Used[m.ID] = use{At: m.Used, Uses: m.Uses, Days: m.Reinforced, Prior: m.Prior, PriorAt: m.PriorAt}
		}
		b, err := encode(m)
		if err != nil {
			return err
		}
		h := hashOf(b)
		if h == f.seen[m.ID] {
			written[m.ID] = h
			continue
		}
		if cur, err := os.ReadFile(in(m.ID + ".md")); err == nil && hashOf(cur) != f.seen[m.ID] ||
			err != nil && !errors.Is(err, fs.ErrNotExist) || err != nil && f.seen[m.ID] != "" {
			continue // changed (or gone, or unreadable) since read: not ours to write over
		}
		ops = append(ops, op{Name: m.ID + ".md", Data: string(b)})
		written[m.ID] = h
	}
	for _, id := range slices.Sorted(maps.Keys(f.seen)) {
		if kept[id] || f.broken[id] {
			continue
		}
		if cur, err := os.ReadFile(in(id + ".md")); err == nil && hashOf(cur) != f.seen[id] ||
			err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue // edited by hand since read: the user's, kept
		}
		ops = append(ops, op{Name: id + ".md", Del: true})
	}
	for id := range written {
		if !kept[id] && !f.broken[id] {
			delete(written, id)
		}
	}
	if len(written) == 0 {
		mt.Written = nil
	}
	mb, err := json.MarshalIndent(mt, "", "  ")
	if err != nil {
		return err
	}
	if f.metaB == nil || !bytes.Equal(mb, f.metaB) {
		ops = append(ops, op{Name: metaName, Data: string(mb)})
	}
	if len(ops) == 0 {
		return nil
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	if len(ops) > 1 {
		jb, err := json.Marshal(journal{Ops: ops})
		if err != nil {
			return err
		}
		if err := edit.WriteAtomic(in(journalName), jb); err != nil {
			return err
		}
	}
	if err := putDown(ops); err != nil {
		return err // the journal stays: the next read finishes it
	}
	if len(ops) > 1 {
		return os.Remove(in(journalName))
	}
	return nil
}

// putDown puts ops down, each file whole (written through a temp file),
// and reaps the temp files earlier writes left beside them once, at the
// end (edit.Batch): an import writes thousands into one folder.
func putDown(ops []op) error {
	var w edit.Batch
	defer w.Reap()
	for _, o := range ops {
		id, md := strings.CutSuffix(o.Name, ".md")
		if !(md && validID(id) || o.Name == metaName) {
			return fmt.Errorf("memory: the journal names %q, not a memory file", o.Name)
		}
		p := in(o.Name)
		if o.Del {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		if o.Name == metaName {
			if err := lastgood.Keep(p, lastgood.Into[meta], 0o600); err != nil {
				return err
			}
		}
		if err := w.WriteAtomic(p, []byte(o.Data)); err != nil {
			return err
		}
		if err := cut(); err != nil {
			return err
		}
	}
	return nil
}

// cut is called after each file putDown writes; a test's makes a write
// stop there, as a crash would.
var cut = func() error { return nil }

// replay finishes the change a journal holds, if one was cut off. A
// journal that can't be read is an error: what was written of it is
// unknown.
func replay() error {
	b, err := os.ReadFile(in(journalName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var j journal
	if err := json.Unmarshal(b, &j); err != nil {
		return fmt.Errorf("memory: %s can't be read: %w", in(journalName), err)
	}
	if err := putDown(j.Ops); err != nil {
		return err
	}
	return os.Remove(in(journalName))
}

// migrate moves memory.json into Dir, all at once (a journal), keeps it as
// memory.json.migrated, and reads Dir. A memory.json that can't be read
// is an error, and nothing is written.
func migrate() (*file, error) {
	b, err := lastgood.Read(Path(), lastgood.Into[file])
	if err != nil {
		return nil, err
	}
	old := &file{}
	if err := json.Unmarshal(b, old); err != nil {
		return nil, err
	}
	old.Memories = slices.DeleteFunc(old.Memories, func(m *Memory) bool { return m == nil || !validID(m.ID) })
	if err := write(old); err != nil {
		return nil, err
	}
	if err := os.Rename(Path(), Path()+".migrated"); err != nil {
		log.Printf("memory: moved into %s, but memory.json stays: %v", Dir(), err)
	}
	return read()
}

// change reads memory, lets fn change it and writes what changed, one
// magpie at a time. Memory that can't be read is never written over.
func change(fn func(f *file) error) error {
	mu.Lock()
	defer mu.Unlock()
	f, err := read()
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		return err
	}
	if err := write(f); err != nil {
		return err
	}
	count(f.counts)
	return nil
}

// view reads memory under the lock: consistent with the last write, and
// with no journal left half done.
func view() (*file, error) {
	mu.Lock()
	defer mu.Unlock()
	f, err := readShared()
	if err != nil {
		return nil, err
	}
	return cloneFileShallow(f), nil
}

// viewShared returns the cached read-only snapshot under mu. Callers must not
// mutate the returned file, its slices, maps, or *Memory values.
func viewShared() (*file, error) {
	mu.Lock()
	defer mu.Unlock()
	return readShared()
}

// cached is memory for the digest, which a library sync reads for every
// agent: reuses the in-memory snapshot when Dir's files haven't changed.
func cached() (*file, error) { return viewShared() }

// Modified is when memory last changed, zero when there is none: for a
// reader to tell whether it changed.
func Modified() time.Time {
	var t time.Time
	es, _ := os.ReadDir(Dir())
	for _, e := range es {
		if e.Name() == indexName {
			continue
		}
		if i, err := e.Info(); err == nil && i.ModTime().After(t) {
			t = i.ModTime()
		}
	}
	return t
}

// scopeOf is a front matter's scope: as written, since a project's holds
// a path, but "global" in any case is Global, and none is Global too.
func scopeOf(s string) string {
	if s = strings.TrimSpace(s); s == "" || strings.EqualFold(s, Global) {
		return Global
	}
	return s
}
