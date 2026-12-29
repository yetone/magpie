// Package artifact keeps Magpie Artifacts: pages an agent makes for the
// user to look at or use (a report, a chart, a small app), kept on this
// computer with every version, and served by the gateway at /a/<id>/.
//
// Claude Code's own Artifact tool keeps its pages with the claude.ai
// account that made them, so a page made before magpie switched the
// Claude account doesn't open under the next one. These are magpie's,
// whichever account or agent made them.
//
// An artifact is a folder under Dir named by its id, a random,
// unguessable name: meta.json says what it is and lists its versions,
// and v<N>/ holds version N's files, the page as index.html beside the
// files it uses. A version is written whole into a folder of its own and
// never changed after; a publish that leaves a file out keeps the one
// before (linked, or copied where links can't be made).
package artifact

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lazyre"
)

// Dir is the folder artifacts are kept in; a variable for tests.
var Dir = func() string { return appdir.Join(appdir.Config(), "artifacts") }

// Page is the name a version's page is kept and served under.
const Page = "index.html"

const (
	metaName = "meta.json"
	// MaxPage is the most a page may hold, and an HTML file beside it:
	// both are read whole, to put the runtime in, each time they are
	// served. MaxFile is the most any other file may be, and MaxVersion a
	// version's files together (the page included). A file given by its
	// path (Publish.From) is copied, never held, and one kept from the
	// version before is a link to it, so a version costs the disk only
	// the files it changes.
	MaxPage    = 16 << 20
	MaxFile    = 512 << 20
	MaxVersion = 1 << 30
	// MaxFiles is the most files a version holds besides its page
	MaxFiles = 255
	// maxTitle and maxDescription are in characters
	maxTitle          = 200
	maxDescription    = 1000
	maxLabel          = 60
	maxIcon           = 32
	maxFolder         = 64
	maxSessionContext = 8192
)

// Artifact is one artifact as meta.json keeps it.
type Artifact struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Description    string    `json:"description,omitempty"`
	Icon           string    `json:"icon,omitempty"`
	Folder         string    `json:"folder,omitempty"`
	SessionContext string    `json:"sessionContext,omitempty"`
	Pinned         bool      `json:"pinned,omitempty"`
	Archived       bool      `json:"archived,omitempty"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
	Versions       []Version `json:"versions"`
}

// Version is one publish of an artifact.
type Version struct {
	N     int       `json:"n"`
	At    time.Time `json:"at"`
	Label string    `json:"label,omitempty"`
	// Agent is who published it, as the gateway knew the caller
	Agent string `json:"agent,omitempty"`
	// Cwd is the folder the agent worked in, when it was known: where a
	// comment sent to an agent finds the session that published it
	Cwd string `json:"cwd,omitempty"`
	// Files are the version's files besides the page, by published path
	Files []string `json:"files,omitempty"`
	Size  int64    `json:"size"`
	// Capabilities are what the page may do beyond static HTML (caps.go)
	Capabilities Capabilities `json:"capabilities,omitempty"`
	// Contract is the runtime contract version declared for this version
	// (empty defaults to RuntimeContract).
	Contract string `json:"contract,omitempty"`
	// FilesDir is the folder the page reads with files (FilesDir in
	// caps.go), set at publish; a publish with no folder of its own (a
	// page publishing itself) keeps the one before
	FilesDir string `json:"filesDir,omitempty"`
	// Asked: a visitor's comment asked for it, so a shared link stays at
	// the version before until the user updates it (UpdateLink)
	Asked bool `json:"asked,omitempty"`
	// Title is what the artifact was called at this version, kept when one
	// that waits for the user (Asked) came after it: its own title is the
	// newest version's
	Title string `json:"title,omitempty"`
	// Left are the capabilities, or settings of one, that the version was
	// published with on another computer and doesn't have here (carry.go)
	Left []string `json:"left,omitempty"`
}

// Latest is the newest version.
func (a *Artifact) Latest() *Version {
	if len(a.Versions) == 0 {
		return nil
	}
	return &a.Versions[len(a.Versions)-1]
}

// keepTitle has v, a's newest version, keep what a is called now, as one
// that waits for the user is to come after it.
func (v *Version) keepTitle(a *Artifact) {
	if v.Title == "" {
		v.Title = a.Title
	}
}

// Version is version n, nil when there is none; 0 is the newest.
func (a *Artifact) Version(n int) *Version {
	if n == 0 {
		return a.Latest()
	}
	for i := range a.Versions {
		if a.Versions[i].N == n {
			return &a.Versions[i]
		}
	}
	return nil
}

// Publish is what a publish asks for. With ID empty a new artifact is
// made; with it, the artifact gets a new version.
type Publish struct {
	ID          string
	Title       string // used when the page has no <title> of its own
	Description string
	Label       string
	Agent       string
	Cwd         string
	// Page is the page itself; on an update nil keeps the one before
	Page []byte
	// Files are the files beside the page, by published path; on an
	// update the files left out are kept, and a nil value removes one
	Files map[string][]byte
	// From are files beside the page copied from a file on this
	// computer, by published path to the file's own: streamed into the
	// version, never read into memory
	From map[string]string
	// Base, when set, is the version the publisher last read: a publish
	// over a newer one is refused (ErrConflict)
	Base int
	// IfMatch holds files to what the publisher last read, by published
	// path (Page for the page): the sha256 (FileSHA) each still has, nil
	// for one that isn't there yet. A file that no longer matches
	// refuses the publish with a *FileConflict.
	IfMatch map[string]*string
	// Capabilities: nil keeps the version before's, an empty map
	// clears them, any other is the whole set (ParseCapabilities)
	Capabilities Capabilities
	// Contract: runtime contract version (empty carries forward or defaults
	// to RuntimeContract)
	Contract string
	// Asked is the version's own
	Asked bool
	// Optional artifact-level metadata updates (nil keeps existing value)
	Icon           *string
	SessionContext *string
	Pin            *bool
}

// MetaPatch updates artifact-level metadata without creating a new version.
type MetaPatch struct {
	Title          *string
	Description    *string
	Icon           *string
	Folder         *string
	SessionContext *string
	Pinned         *bool
	Archived       *bool
}

// ArtifactStats is the storage footprint of one artifact across its versions,
// db store, and uploaded assets.
type ArtifactStats struct {
	VersionsBytes int64 `json:"versionsBytes"`
	DBDocs        int64 `json:"dbDocs"`
	DBBytes       int64 `json:"dbBytes"`
	AssetFiles    int   `json:"assetFiles"`
	AssetBytes    int64 `json:"assetBytes"`
	TotalBytes    int64 `json:"totalBytes"`
}

// FileEdit is one targeted search-and-replace edit against a file of an artifact.
type FileEdit struct {
	Path       string `json:"path,omitempty"`
	OldStr     string `json:"old_str"`
	NewStr     string `json:"new_str"`
	ReplaceAll bool   `json:"replace_all,omitempty"`
}

var (
	ErrNotFound = errors.New("no such artifact")
	// ErrConflict: the artifact has a version newer than the one the
	// publish was built on
	ErrConflict = errors.New("the artifact has a newer version than the one read")
	// ErrTooLarge and ErrInvalid are a publish refused for its size and
	// for what it holds (a page that isn't text, a bad path): its error
	// Is one of them, with its own words
	ErrTooLarge = errors.New("too large to publish")
	ErrInvalid  = errors.New("not publishable")
	// ErrAgentsFile is a page's own publish refused for a file only an
	// agent publishes (pageMayWrite)
	ErrAgentsFile = errors.New("only an agent publishes this file")
)

// leftFor is how old a version's folder is that meta.json doesn't have,
// when whoever wrote it won't any more.
const leftFor = time.Minute

var mu sync.Mutex

// lock holds the store against this process and another magpie.
func lock() func() {
	mu.Lock()
	unlock, _ := filelock.Lock(filepath.Join(Dir(), ".lock"), filelock.Wait)
	return func() { unlock(); mu.Unlock() }
}

var idOK = lazyre.New(`^[a-z2-7]{26}$`)

// ValidID is whether id is one an artifact can have.
func ValidID(id string) bool { return idOK.MatchString(id) }

// newID is 128 random bits, in lowercase base32.
func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func folder(id string) string { return filepath.Join(Dir(), id) }

func versionDir(id string, n int) string { return filepath.Join(folder(id), "v"+strconv.Itoa(n)) }

func readMeta(id string) (*Artifact, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(folder(id), metaName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a := &Artifact{}
	if err := json.Unmarshal(b, a); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(folder(id), metaName), err)
	}
	if a.ID != id || len(a.Versions) == 0 {
		return nil, fmt.Errorf("%s doesn't describe artifact %s", filepath.Join(folder(id), metaName), id)
	}
	return a, nil
}

func writeMeta(a *Artifact) error {
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(filepath.Join(folder(a.ID), metaName), b)
}

// Get is the artifact id.
func Get(id string) (*Artifact, error) { return readMeta(id) }

// clock is the store's clock, in UTC; a variable for the tests.
var clock = func() time.Time { return time.Now().UTC() }

// lastStamp is the stamp the last publish got, in milliseconds: the next
// one is after it, so two publishes in the same millisecond don't get the
// same stamp, and the list's order says which artifact was published last
// (#7755 — the order fell to the ids, which are random, so a list of two
// artifacts published in one millisecond was a coin toss).
var lastStamp atomic.Int64

// nextStamp is the stamp a publish gets: the clock's, in milliseconds, and
// after the one the last publish got. A clock that stands still, or a
// coarse one, doesn't change the order.
func nextStamp() time.Time {
	for {
		last := lastStamp.Load()
		now := clock().Truncate(time.Millisecond)
		if !now.After(time.UnixMilli(last)) {
			now = time.UnixMilli(last).UTC().Add(time.Millisecond)
		}
		if lastStamp.CompareAndSwap(last, now.UnixMilli()) {
			return now
		}
	}
}

// List is every artifact, the most recently updated first. One whose
// meta.json can't be read is left out, and said in the error beside the
// rest.
func List() ([]*Artifact, error) {
	ents, err := os.ReadDir(Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return []*Artifact{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []*Artifact{}
	var bad []error
	for _, e := range ents {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		a, err := readMeta(e.Name())
		if errors.Is(err, ErrNotFound) {
			continue // a publish half made, or a delete half done
		}
		if err != nil {
			bad = append(bad, err)
			continue
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Updated.Equal(out[j].Updated) {
			return out[i].Updated.After(out[j].Updated)
		}
		return out[i].ID < out[j].ID
	})
	return out, errors.Join(bad...)
}

// Delete takes the artifact and every version of it away, its shared
// link first: one that can't be taken down keeps the artifact, so its
// token isn't lost with it.
func Delete(id string) error {
	shareMu.Lock()
	defer shareMu.Unlock()
	if err := unshare(context.Background(), id, false); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("its shared link couldn't be taken down, so it is kept: %w", err)
	}
	UnshareLAN(id) // what can't be removed goes with the folder
	defer lock()()
	a, err := readMeta(id)
	if err != nil {
		return err
	}
	noteDelete(a)
	return removePage(id)
}

// removePage takes the artifact's folder away; the store is locked.
func removePage(id string) error {
	// meta.json goes first: a delete cut short leaves no artifact listed
	if err := os.Remove(filepath.Join(folder(id), metaName)); err != nil {
		return err
	}
	closeDB(id)
	return os.RemoveAll(folder(id))
}

// CleanPath is a published path as kept: forward slashes, relative,
// nothing that climbs out or names the page; an error says why not.
func CleanPath(p string) (string, error) {
	q := strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if q == "" || strings.HasPrefix(q, "/") || strings.ContainsAny(q, "\x00\r\n") || !utf8.ValidString(q) ||
		(len(q) > 1 && q[1] == ':') {
		return "", fmt.Errorf("%q isn't a relative path", p)
	}
	c := path.Clean(q)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") || len(c) > 512 {
		return "", fmt.Errorf("%q isn't a path inside the artifact", p)
	}
	for _, part := range strings.Split(c, "/") {
		if strings.HasPrefix(part, ".") && part != "." {
			return "", fmt.Errorf("%q: a hidden name isn't published", p)
		}
	}
	if c == Page {
		return "", fmt.Errorf("%s is the page itself: publish it as the page", Page)
	}
	if first, _, _ := strings.Cut(c, "/"); first == "_api" || first == "_blob" {
		return "", fmt.Errorf("%q: %s/ is where the page runtime is served", p, first)
	}
	return c, nil
}

// refused is a publish refused as kind (ErrTooLarge, ErrInvalid), in err's
// words.
type refused struct{ err, kind error }

func (r refused) Error() string   { return r.err.Error() }
func (r refused) Unwrap() []error { return []error{r.err, r.kind} }

func refuse(kind, err error) error { return refused{err, kind} }

// FileLimit refuses a version that would hold more than Max files besides
// its page; it is an ErrInvalid.
type FileLimit struct{ Max, Would int }

func (l *FileLimit) Error() string {
	return fmt.Sprintf("a version holds at most %d files besides its page; this one would hold %d", l.Max, l.Would)
}

func (l *FileLimit) Is(err error) bool { return err == ErrInvalid }

// ConflictPath is a file whose IfMatch no longer held: Actual is its
// sha256 now, nil when it isn't there.
type ConflictPath struct {
	Path     string  `json:"path"`
	Expected *string `json:"expected"`
	Actual   *string `json:"actual"`
}

// FileConflict refuses a publish whose IfMatch didn't hold; it is an
// ErrConflict.
type FileConflict struct {
	Newest int
	Paths  []ConflictPath
}

func (c *FileConflict) Error() string {
	names := make([]string, len(c.Paths))
	for i, p := range c.Paths {
		names[i] = p.Path
	}
	return fmt.Sprintf("%v: %s changed in version %d", ErrConflict, strings.Join(names, ", "), c.Newest)
}

func (c *FileConflict) Is(err error) bool { return err == ErrConflict }

// FileSHA is the sha256, in hex, of version n's (0: the newest) file
// name (Page or "" for the page); ok is false when it has none.
func FileSHA(id string, n int, name string) (sum string, ok bool, err error) {
	where, _, err := File(id, n, name)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	f, err := os.Open(where)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(h.Sum(nil)), true, nil
}

// PublishPage writes a new artifact, or a new version of one.
func PublishPage(p Publish) (*Artifact, error) {
	if p.ID == "" && p.Page == nil {
		return nil, refuse(ErrInvalid, errors.New("a new artifact needs its page"))
	}
	if len(p.Page) > MaxPage {
		return nil, refuse(ErrTooLarge, fmt.Errorf("the page is %s; a page is at most %s", mib(int64(len(p.Page))), mib(MaxPage)))
	}
	if p.Page != nil && !utf8.Valid(p.Page) {
		return nil, refuse(ErrInvalid, errors.New("the page isn't UTF-8 text"))
	}
	files := map[string][]byte{}
	from := map[string]string{}
	removed := map[string]bool{}
	// what the version's new files come to, before any is written
	var given int64
	if p.Page != nil {
		given = int64(len(p.Page))
	}
	for k, v := range p.Files {
		c, err := CleanPath(k)
		if err != nil {
			return nil, refuse(ErrInvalid, err)
		}
		if v == nil {
			removed[c] = true
			continue
		}
		if err := fileFits(c, int64(len(v))); err != nil {
			return nil, err
		}
		files[c] = v
		given += int64(len(v))
	}
	for k, src := range p.From {
		c, err := CleanPath(k)
		if err != nil {
			return nil, refuse(ErrInvalid, err)
		}
		if _, twice := files[c]; twice || removed[c] {
			return nil, refuse(ErrInvalid, fmt.Errorf("%s is given twice", c))
		}
		fi, err := os.Stat(src)
		if err != nil {
			return nil, err
		}
		if !fi.Mode().IsRegular() {
			return nil, refuse(ErrInvalid, fmt.Errorf("%s: %s isn't a file", c, src))
		}
		if err := fileFits(c, fi.Size()); err != nil {
			return nil, err
		}
		from[c] = src
		given += fi.Size()
	}
	label := oneLine(p.Label, maxLabel)
	desc := oneLine(p.Description, maxDescription)

	defer lock()()
	now := nextStamp()
	var a *Artifact
	var prev *Version
	if p.ID == "" {
		a = &Artifact{ID: newID(), Created: now}
	} else {
		var err error
		if a, err = readMeta(p.ID); err != nil {
			return nil, err
		}
		prev = a.Latest()
		if p.Base > 0 && p.Base != prev.N {
			return nil, fmt.Errorf("%w: version %d is the newest, and the publish was built on %d", ErrConflict, prev.N, p.Base)
		}
		var bad []ConflictPath
		for _, name := range slices.Sorted(maps.Keys(p.IfMatch)) {
			want := p.IfMatch[name]
			sum, there, err := FileSHA(a.ID, prev.N, name)
			if err != nil {
				return nil, err
			}
			if there && (want == nil || *want != sum) || !there && want != nil {
				c := ConflictPath{Path: name, Expected: want}
				if there {
					c.Actual = &sum
				}
				bad = append(bad, c)
			}
		}
		if bad != nil {
			return nil, &FileConflict{Newest: prev.N, Paths: bad}
		}
	}
	n := 1
	if prev != nil {
		n = prev.N + 1
	}
	caps := p.Capabilities
	var left []string
	if caps == nil && prev != nil {
		caps, left = prev.Capabilities, prev.Left
	}
	if len(caps) == 0 {
		caps = nil
	}
	if p.Agent == PageAgent {
		if err := pageMayWrite(caps, files, from, removed); err != nil {
			return nil, err
		}
	}
	contract := strings.TrimSpace(p.Contract)
	if contract == "" && prev != nil {
		contract = prev.Contract
	}
	cwd := p.Cwd
	if cwd == "" && prev != nil {
		cwd = prev.FilesDir
	}
	filesDir, err := FilesDir(caps, cwd)
	if err != nil {
		return nil, refuse(ErrInvalid, fmt.Errorf("capability files: %w", err))
	}
	// what the version holds: the files kept from the one before, then
	// those given now
	keep := []string{}
	if prev != nil {
		for _, f := range prev.Files {
			_, given := files[f]
			if _, copied := from[f]; !given && !copied && !removed[f] {
				keep = append(keep, f)
			}
		}
	}
	all := append(slices.Clone(keep), mapKeys(files)...)
	all = append(all, slices.Collect(maps.Keys(from))...)
	slices.Sort(all)
	all = slices.Compact(all)
	if len(all) > MaxFiles {
		return nil, &FileLimit{Max: MaxFiles, Would: len(all)}
	}
	// a file and a folder of the same name can't both be there
	for i := 1; i < len(all); i++ {
		if strings.HasPrefix(all[i], all[i-1]+"/") {
			return nil, refuse(ErrInvalid, fmt.Errorf("%s is a file, so %s can't be inside it", all[i-1], all[i]))
		}
	}

	// refused before a byte is copied: the files kept, by their size
	// in the version before, and the page kept with them
	if prev != nil {
		dir := versionDir(a.ID, prev.N)
		kept := keep
		if p.Page == nil {
			kept = append(slices.Clone(keep), Page)
		}
		for _, f := range kept {
			if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
				given += fi.Size()
			}
		}
	}
	if given > MaxVersion {
		return nil, versionTooLarge(given)
	}

	tmp := filepath.Join(folder(a.ID), fmt.Sprintf(".v%d-%s", n, newID()[:8]))
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	done := false
	defer func() {
		if !done {
			os.RemoveAll(tmp)
		}
	}()
	var size int64
	page := p.Page
	if page == nil {
		if err := carry(versionDir(a.ID, prev.N), tmp, Page); err != nil {
			return nil, fmt.Errorf("keeping the page of version %d: %w", prev.N, err)
		}
		fi, err := os.Stat(filepath.Join(tmp, Page))
		if err != nil {
			return nil, err
		}
		size += fi.Size()
		if page, err = os.ReadFile(filepath.Join(tmp, Page)); err != nil {
			return nil, err
		}
	} else {
		if err := os.WriteFile(filepath.Join(tmp, Page), page, 0o600); err != nil {
			return nil, err
		}
		size += int64(len(page))
	}
	for _, f := range keep {
		if err := carry(versionDir(a.ID, prev.N), tmp, f); err != nil {
			return nil, fmt.Errorf("keeping %s of version %d: %w", f, prev.N, err)
		}
		if fi, err := os.Stat(filepath.Join(tmp, filepath.FromSlash(f))); err == nil {
			size += fi.Size()
		}
	}
	for f, b := range files {
		dst := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		if err := writeNew(dst, b); err != nil {
			return nil, sameName(f, err)
		}
		size += int64(len(b))
	}
	for f, src := range from {
		dst := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		got, err := copyIn(src, dst)
		if err != nil {
			return nil, sameName(f, err)
		}
		// the file may have grown since it was looked at
		if err := fileFits(f, got); err != nil {
			return nil, err
		}
		size += got
	}
	if size > MaxVersion {
		return nil, versionTooLarge(size)
	}
	// a magpie that ended here, before meta.json had the version, left its
	// folder: no version, and in the way of every one after. A new one may be
	// another magpie's, which the lock wasn't waited for (filelock.Wait).
	if fi, err := os.Stat(versionDir(a.ID, n)); err == nil && time.Since(fi.ModTime()) > leftFor {
		os.RemoveAll(versionDir(a.ID, n))
	}
	os.Chtimes(tmp, time.Now(), time.Now()) // a big one takes its time
	if err := os.Rename(tmp, versionDir(a.ID, n)); err != nil {
		return nil, err
	}
	done = true

	title := PageTitle(page)
	if title == "" {
		title = oneLine(p.Title, maxTitle)
	}
	if title == "" && prev != nil {
		title = a.Title
	}
	if title == "" {
		title = "Untitled"
	}
	if p.Asked && prev != nil {
		prev.keepTitle(a)
	}
	a.Title = title
	if desc != "" || prev == nil {
		a.Description = desc
	}
	if p.Icon != nil {
		a.Icon = oneLine(*p.Icon, maxIcon)
	}
	if p.SessionContext != nil {
		a.SessionContext = cleanSessionContext(*p.SessionContext)
	}
	if p.Pin != nil {
		a.Pinned = *p.Pin
	}
	a.Updated = now
	a.Versions = append(a.Versions, Version{N: n, At: now, Label: label, Agent: oneLine(p.Agent, 64), Cwd: p.Cwd, Files: all, Size: size, Capabilities: caps, Contract: contract, FilesDir: filesDir, Asked: p.Asked, Left: left})
	if err := writeMeta(a); err != nil {
		os.RemoveAll(versionDir(a.ID, n))
		return nil, err
	}
	notifyVersion(a.ID, n)
	return a, nil
}

// pageMayWrite refuses, in a page's own publish, the page's server code. An
// endpoint's is given the artifact's secrets (ctx.env), so a page that could
// write it would read them, and so would whatever got into the page: what an
// endpoint may run is refused whether or not endpoints is declared yet, or a
// page could leave one for the day an agent declares it. The server's
// reducers decide what everyone with the page is shown.
func pageMayWrite(caps Capabilities, files map[string][]byte, from map[string]string, removed map[string]bool) error {
	names := slices.Concat(mapKeys(files), slices.Collect(maps.Keys(from)), slices.Collect(maps.Keys(removed)))
	slices.Sort(names)
	for _, f := range names {
		if mayRun(caps, f) {
			return fmt.Errorf("%w: %s is the artifact's server code, which only an agent changes", ErrAgentsFile, f)
		}
	}
	return nil
}

// writeNew writes b to dst, which isn't there yet. Where names differ only
// by case are one file, as on macOS and Windows, dst may be a file kept from
// the version before under its other name: a link to that version's own file,
// which writing over it would change.
func writeNew(dst string, b []byte) error { return writeFrom(dst, bytes.NewReader(b)) }

func writeFrom(dst string, r io.Reader) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// sameName is err, of writing the version's file f, in words when another of
// its files already has that name here.
func sameName(f string, err error) error {
	if errors.Is(err, fs.ErrExist) {
		return refuse(ErrInvalid, fmt.Errorf("%s: the version has another file this computer's disk takes for the same name", f))
	}
	return fmt.Errorf("%s: %w", f, err)
}

func cleanSessionContext(s string) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	for len(s) > maxSessionContext {
		_, sz := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-sz]
	}
	return s
}

// SetMeta updates artifact-level metadata (title, description, icon,
// sessionContext, pinned) without publishing a new version.
func SetMeta(id string, patch MetaPatch) (*Artifact, error) {
	defer lock()()
	a, err := readMeta(id)
	if err != nil {
		return nil, err
	}
	if patch.Title != nil {
		t := oneLine(*patch.Title, maxTitle)
		if t == "" {
			return nil, refuse(ErrInvalid, errors.New("title cannot be empty"))
		}
		a.Title = t
	}
	if patch.Description != nil {
		a.Description = oneLine(*patch.Description, maxDescription)
	}
	if patch.Icon != nil {
		a.Icon = oneLine(*patch.Icon, maxIcon)
	}
	if patch.Folder != nil {
		a.Folder = oneLine(*patch.Folder, maxFolder)
	}
	if patch.SessionContext != nil {
		a.SessionContext = cleanSessionContext(*patch.SessionContext)
	}
	if patch.Pinned != nil {
		a.Pinned = *patch.Pinned
	}
	if patch.Archived != nil {
		a.Archived = *patch.Archived
	}
	if err := writeMeta(a); err != nil {
		return nil, err
	}
	return a, nil
}

// StorageStats returns the storage footprint of artifact id across its versions,
// db documents, and uploaded assets.
func StorageStats(id string) (ArtifactStats, error) {
	a, err := readMeta(id)
	if err != nil {
		return ArtifactStats{}, err
	}
	var st ArtifactStats
	for _, v := range a.Versions {
		st.VersionsBytes += v.Size
	}
	if docs, bytes, err := dbTotals(id); err == nil {
		st.DBDocs, st.DBBytes = docs, bytes
	}
	st.DBBytes += serverBytes(id)
	if list, err := readAssets(id); err == nil {
		u := usage(list)
		st.AssetFiles, st.AssetBytes = u.Files, u.Bytes
	}
	st.TotalBytes = st.VersionsBytes + st.DBBytes + st.AssetBytes
	return st, nil
}

// Duplicate clones artifact id's latest version (page, supporting files,
// capabilities, metadata, and uploaded assets) into a new artifact.
func Duplicate(id string) (*Artifact, error) {
	src, err := readMeta(id)
	if err != nil {
		return nil, err
	}
	v := src.Latest()
	if v == nil {
		return nil, ErrNotFound
	}
	page, err := os.ReadFile(filepath.Join(versionDir(src.ID, v.N), Page))
	if err != nil {
		return nil, err
	}
	from := map[string]string{}
	for _, f := range v.Files {
		from[f] = filepath.Join(versionDir(src.ID, v.N), filepath.FromSlash(f))
	}
	copyTitle := oneLine(src.Title+" (Copy)", maxTitle)
	var iconPtr, ctxPtr *string
	if src.Icon != "" {
		s := src.Icon
		iconPtr = &s
	}
	if src.SessionContext != "" {
		s := src.SessionContext
		ctxPtr = &s
	}
	dup, err := PublishPage(Publish{
		Title:          copyTitle,
		Description:    src.Description,
		Agent:          v.Agent,
		Cwd:            v.FilesDir,
		Page:           page,
		From:           from,
		Capabilities:   maps.Clone(v.Capabilities),
		Contract:       v.Contract,
		Icon:           iconPtr,
		SessionContext: ctxPtr,
	})
	if err != nil {
		return nil, err
	}
	// If the page had a <title> tag, PublishPage used it verbatim; ensure the
	// cloned artifact's metadata title distinguishes it as a copy and keeps its folder.
	patch := MetaPatch{Title: &copyTitle}
	if src.Folder != "" {
		f := src.Folder
		patch.Folder = &f
	}
	if updated, err := SetMeta(dup.ID, patch); err == nil {
		dup = updated
	}
	if assets, err := readAssets(src.ID); err == nil {
		for _, as := range assets {
			_, _ = CopyAsset(src.ID, as.ID, dup.ID)
		}
	}
	return dup, nil
}

// MaxEdits is the most edits ApplyEdits takes at once.
const MaxEdits = 100

// editsHold is the most the files one ApplyEdits changes hold together:
// each is held whole, and what may be given inline is no more.
const editsHold = 64 << 20

// ApplyEdits applies search-and-replace edits against version n (0: newest)
// of artifact id, returning the resulting page and/or supporting files to pass
// into PublishPage, along with the base version number that was read.
//
// How large a file gets is told before it is made: replace_all puts new_str
// in every place old_str stands, so an edit of a few bytes repeated doubles
// a file each time, and one long new_str goes in as often as a letter does.
func ApplyEdits(id string, version int, edits []FileEdit) (page []byte, files map[string][]byte, base int, err error) {
	if len(edits) == 0 {
		return nil, nil, 0, refuse(ErrInvalid, errors.New("edits must not be empty"))
	}
	if len(edits) > MaxEdits {
		return nil, nil, 0, refuse(ErrInvalid, fmt.Errorf("at most %d edits per call", MaxEdits))
	}
	a, err := readMeta(id)
	if err != nil {
		return nil, nil, 0, err
	}
	v := a.Version(version)
	if v == nil {
		return nil, nil, 0, ErrNotFound
	}
	base = v.N
	loaded := map[string]string{}
	var held int64 // the bytes of loaded
	load := func(target string) (string, error) {
		if s, ok := loaded[target]; ok {
			return s, nil
		}
		reqPath := target
		if reqPath == Page {
			reqPath = ""
		}
		where, _, err := File(id, base, reqPath)
		if err != nil {
			return "", fmt.Errorf("%s: %w", target, err)
		}
		fi, err := os.Stat(where)
		if err != nil {
			return "", err
		}
		if fi.Size() > MaxPage {
			return "", refuse(ErrTooLarge, fmt.Errorf("%s is over %s; edit smaller text files", target, mib(MaxPage)))
		}
		if held += fi.Size(); held > editsHold {
			return "", refuse(ErrTooLarge, fmt.Errorf("the files to edit hold over %s together; edit fewer in one call", mib(editsHold)))
		}
		b, err := os.ReadFile(where)
		if err != nil {
			return "", err
		}
		if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			return "", refuse(ErrInvalid, fmt.Errorf("%s is binary data and cannot be patched with edits", target))
		}
		loaded[target] = string(b)
		return loaded[target], nil
	}
	for i, ed := range edits {
		if ed.OldStr == "" {
			return nil, nil, 0, refuse(ErrInvalid, fmt.Errorf("edit %d: old_str cannot be empty", i))
		}
		target := strings.TrimSpace(ed.Path)
		if target == "" || target == Page {
			target = Page
		} else {
			clean, cerr := CleanPath(target)
			if cerr != nil {
				return nil, nil, 0, refuse(ErrInvalid, fmt.Errorf("edit %d: %w", i, cerr))
			}
			target = clean
		}
		cur, err := load(target)
		if err != nil {
			return nil, nil, 0, err
		}
		count := strings.Count(cur, ed.OldStr)
		if count == 0 {
			return nil, nil, 0, refuse(ErrInvalid, fmt.Errorf("edit %d (%s): old_str not found", i, target))
		}
		if count > 1 && !ed.ReplaceAll {
			return nil, nil, 0, refuse(ErrInvalid, fmt.Errorf("edit %d (%s): old_str matched %d times; include more context or set replace_all: true", i, target, count))
		}
		more := int64(count) * int64(len(ed.NewStr)-len(ed.OldStr))
		if int64(len(cur))+more > MaxPage {
			return nil, nil, 0, refuse(ErrTooLarge, fmt.Errorf("edit %d (%s): the file would be over %s", i, target, mib(MaxPage)))
		}
		if held += more; held > editsHold {
			return nil, nil, 0, refuse(ErrTooLarge, fmt.Errorf("edit %d (%s): the edited files would hold over %s together; edit fewer in one call", i, target, mib(editsHold)))
		}
		if ed.ReplaceAll {
			loaded[target] = strings.ReplaceAll(cur, ed.OldStr, ed.NewStr)
		} else {
			loaded[target] = strings.Replace(cur, ed.OldStr, ed.NewStr, 1)
		}
	}
	for target, body := range loaded {
		if target == Page {
			page = []byte(body)
		} else {
			if files == nil {
				files = map[string][]byte{}
			}
			files[target] = []byte(body)
		}
	}
	return page, files, base, nil
}

// fileFits refuses file name of size bytes when it is over its limit:
// MaxPage for an HTML file, MaxFile for any other.
func fileFits(name string, size int64) error {
	most, what := int64(MaxFile), "a file"
	if htmlName(name) {
		most, what = MaxPage, "an HTML file"
	}
	if size > most {
		return refuse(ErrTooLarge, fmt.Errorf("%s is %s; %s is at most %s", name, mib(size), what, mib(most)))
	}
	return nil
}

func versionTooLarge(size int64) error {
	return refuse(ErrTooLarge, fmt.Errorf("the version would be %s; a version's files come to at most %s", mib(size), mib(MaxVersion)))
}

// mib says n bytes in MiB, or GiB from one up: "64 MiB", "64.1 MiB", "1 GiB"
func mib(n int64) string {
	v, unit := float64(n)/(1<<20), "MiB"
	if n >= 1<<30 {
		v, unit = float64(n)/(1<<30), "GiB"
	}
	s := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0") + " " + unit
}

// copyIn copies the file at src to a new file dst, at most MaxFile+1
// bytes of it, and says how many it copied.
func copyIn(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, MaxFile+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// carry puts version src's file name into dst: a link where the file
// system makes one, a copy where it doesn't. A version's files never
// change, so a link is as good as a copy.
func carry(src, dst, name string) error {
	from := filepath.Join(src, filepath.FromSlash(name))
	to := filepath.Join(dst, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if os.Link(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// File is where version n's (0: the newest) file name is on disk; name
// "" or Page is the page.
func File(id string, n int, name string) (string, *Artifact, error) {
	a, err := readMeta(id)
	if err != nil {
		return "", nil, err
	}
	v := a.Version(n)
	if v == nil {
		return "", a, fmt.Errorf("%w: artifact %s has no version %d", ErrNotFound, id, n)
	}
	if name == "" || name == Page {
		return filepath.Join(versionDir(id, v.N), Page), a, nil
	}
	c, err := CleanPath(name)
	if err != nil || !slices.Contains(v.Files, c) {
		return "", a, fmt.Errorf("%w: version %d of %s has no file %s", ErrNotFound, v.N, id, name)
	}
	return filepath.Join(versionDir(id, v.N), filepath.FromSlash(c)), a, nil
}

var titleRe = lazyre.New(`(?is)<title[^>]*>(.*?)</title>`)

// PageTitle is the text of the page's <title>, "" when it has none.
func PageTitle(page []byte) string {
	m := titleRe.FindSubmatch(page)
	if m == nil {
		return ""
	}
	return oneLine(html.UnescapeString(string(m[1])), maxTitle)
}

var doctypeRe = lazyre.New(`(?i)^\s*(<!--.*?-->\s*)*<!doctype\s`)

// Whole is whether page is a whole document, its doctype first, as a page
// that publishes itself sends it.
func Whole(page []byte) bool { return doctypeRe.Match(page) }

// PageAgent is the Agent of a version the page published itself (the
// artifact capability), as the user viewing it.
const PageAgent = "page"

// Served is the page as a browser is given it: one written as a fragment,
// with no doctype, is put in a document of its own with a charset, a
// viewport and the base styles a page without them lacks, so it doesn't
// render in quirks mode with the browser's defaults. A page with its
// doctype is given as written.
func Served(page []byte) []byte {
	if doctypeRe.Match(page) {
		return page
	}
	low := bytes.ToLower(page)
	if bytes.Contains(low, []byte("<html")) {
		return append([]byte("<!doctype html>\n"), page...)
	}
	var b bytes.Buffer
	b.WriteString("<!doctype html>\n<html><head><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<style>:root{color-scheme:light dark}body{margin:0;padding:16px;font:16px/1.5 system-ui,-apple-system,\"Segoe UI\",sans-serif}</style>\n")
	if !bytes.Contains(low, []byte("<title")) {
		b.WriteString("<title>Artifact</title>\n")
	}
	b.WriteString("</head><body>\n")
	b.Write(page)
	b.WriteString("\n</body></html>\n")
	return b.Bytes()
}

// oneLine is s on one line, trimmed, cut to most characters.
func oneLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > most {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
}

func mapKeys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
