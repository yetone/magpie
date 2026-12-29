package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

// What of a repository's own files is read to list and install what it
// holds. Anyone can publish one, and what git brings is bounded as a whole
// only (maxFetch, maxFiles). A front matter costs near a hundred times its
// bytes to parse and a JSON file near fifty, and one list can name the same
// folder in each of its thousands of entries, so each file has a bound of
// its own and the reading of one repository has one over all of them.
const (
	// frontMost is one front matter. The longest seen are a few KB.
	frontMost = 256 << 10
	// manifestMost is a marketplace's list, and marketMost the plugins it
	// lists. The longest seen is a few hundred KB, for some thousand.
	manifestMost, marketMost = 4 << 20, 10000
	// docsMost is all the JSON files of one plugin together.
	docsMost = 1 << 20
	// commandsMost is the text of one plugin's slash commands together,
	// which the library keeps.
	commandsMost = 4 << 20
	// repoReadMost is what the reading of one repository's list may cost, in
	// the bytes read and what each file and folder looked at costs.
	repoReadMost = 256 << 20
	// repoLook is what looking at one file costs of it, repoEntry one name
	// of a folder's list.
	repoLook, repoEntry = 512, 128
	// repoPart is what each part of a plugin the list names costs: one no
	// agent is given, or one Claude Code alone runs.
	repoPart = 1 << 10
)

// errRepoMuch is a repository whose list takes more reading than
// repoReadMost.
var errRepoMuch = errors.New("its lists name more than magpie reads of one repository")

// overSize is a file left unread for its size.
type overSize string

func (e overSize) Error() string { return string(e) }

// repoRead is the reading of one repository's files. A nil one has no
// bound over all of them, only each file's own.
type repoRead struct {
	left  int64
	docs  int // the JSON read of the plugin being read
	metas map[string]metaRead
}

type metaRead struct {
	m  meta
	ok bool
}

func newRepoRead() *repoRead {
	return &repoRead{left: repoReadMost, metas: map[string]metaRead{}}
}

// take counts n against what is left, and says whether there was as much.
func (r *repoRead) take(n int64) bool {
	if r == nil {
		return true
	}
	r.left -= n
	return r.left >= 0
}

// spent is whether the reading went over its bound: what it found isn't
// all there is.
func (r *repoRead) spent() bool { return r != nil && r.left < 0 }

// file is the whole of a file of at most `most` bytes.
func (r *repoRead) file(p string, most int) ([]byte, error) {
	if !r.take(repoLook) {
		return nil, errRepoMuch
	}
	b, err := readAtMost(p, most)
	if err == nil && !r.take(int64(len(b))) {
		return nil, errRepoMuch
	}
	return b, err
}

// market is a marketplace's list, nil for one that isn't there.
func (r *repoRead) market(p string) (map[string]any, error) {
	b, err := r.file(p, manifestMost)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(stripBOM(b), &m); err != nil {
		return nil, fmt.Errorf("%s doesn't parse: %w", filepath.Base(p), err)
	}
	if l, _ := m["plugins"].([]any); len(l) > marketMost {
		return nil, fmt.Errorf("the marketplace lists %d plugins, and magpie reads at most %d", len(l), marketMost)
	}
	return m, nil
}

// json is readJSONFile for a file of a plugin. It counts for more than
// its bytes: parsed, it takes many times as much.
func (r *repoRead) json(p string) (map[string]any, error) {
	var m map[string]any
	if err := r.decode(p, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// decode puts what the JSON file p says into v.
func (r *repoRead) decode(p string, v any) error {
	b, err := r.file(p, docsMost)
	if err != nil {
		return err
	}
	if r != nil {
		if r.docs += len(b); r.docs > docsMost {
			return overSize(fmt.Sprintf("%s: the plugin's JSON files are over %d MB together", filepath.Base(p), docsMost>>20))
		}
		if !r.take(int64(7 * len(b))) {
			return errRepoMuch
		}
	}
	if err := json.Unmarshal(stripBOM(b), v); err != nil {
		return fmt.Errorf("%s doesn't parse: %w", filepath.Base(p), err)
	}
	return nil
}

// dir is what a folder of the repository holds.
func (r *repoRead) dir(p string) ([]os.DirEntry, error) {
	if !r.take(repoLook) {
		return nil, errRepoMuch
	}
	es, err := os.ReadDir(p)
	if !r.take(int64(len(es)) * repoEntry) {
		return nil, errRepoMuch
	}
	return es, err
}

// meta is readMeta, each folder read once however many entries name it.
// Past the bound a skill is still a skill, and says why nothing more is
// known of it.
func (r *repoRead) meta(dir string) (meta, bool) {
	if r == nil {
		return readMeta(dir)
	}
	dir = filepath.Clean(dir)
	if had, ok := r.metas[dir]; ok {
		r.take(repoEntry / 4)
		return had.m, had.ok
	}
	if !r.take(repoLook) {
		fi, err := os.Stat(filepath.Join(dir, "SKILL.md"))
		if err != nil || fi.IsDir() {
			return meta{}, false
		}
		return meta{FrontmatterError: errRepoMuch.Error()}, true
	}
	head, err := readFront(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		r.metas[dir] = metaRead{}
		return meta{}, false
	}
	// what is read past a skill's front matter isn't parsed, and costs
	// what reading it does
	front, _, _ := frontText(head)
	if !r.take(int64(4*len(front) + len(head)/8)) {
		return meta{FrontmatterError: errRepoMuch.Error()}, true
	}
	m := parseMeta(head)
	r.metas[dir] = metaRead{m, true}
	return m, true
}

// piPackage is a folder's package.json when it says what a Pi package
// holds, else nil.
func (r *repoRead) piPackage(dir string) []byte {
	b, err := r.file(filepath.Join(dir, "package.json"), docsMost)
	if err != nil {
		return nil
	}
	if b = stripBOM(b); !gjson.GetBytes(b, "pi").IsObject() {
		return nil
	}
	return b
}

// piGlobMost is one pattern of a package's manifest.
const piGlobMost = 4 << 10

// tryGlob counts what matching a pattern of n bytes against a name costs.
func (r *repoRead) tryGlob(n int, name string) bool {
	return r.take(int64(repoEntry/2 + len(name)*(1+n/32)))
}

// piExpand is the files and folders below root that a package's glob
// matches.
func (r *repoRead) piExpand(root, glob string) []string {
	if len(glob) > piGlobMost || !r.take(int64(repoLook+32*len(glob))) {
		return nil
	}
	return piExpandWhile(root, glob, func(rel string) bool { return r.tryGlob(len(glob), rel) })
}

// piGlobs are the patterns of what a package's manifest leaves out.
type piGlobs struct {
	names map[string]bool
	globs []struct {
		n  int
		re *regexp.Regexp
	}
}

func (g *piGlobs) add(r *repoRead, x string) {
	x = strings.TrimPrefix(filepath.ToSlash(x), "./")
	if g.names[x] {
		return
	}
	if g.names == nil {
		g.names = map[string]bool{}
	}
	g.names[x] = true
	if strings.ContainsAny(x, "*?[") && len(x) <= piGlobMost && r.take(int64(repoLook+32*len(x))) {
		g.globs = append(g.globs, struct {
			n  int
			re *regexp.Regexp
		}{len(x), piGlob(x)})
	}
}

func (g *piGlobs) match(r *repoRead, rel string) bool {
	if g.names[rel] {
		return true
	}
	for _, x := range g.globs {
		if !r.tryGlob(x.n, rel) {
			return false
		}
		if x.re.MatchString(rel) {
			return true
		}
	}
	return false
}

// readAtMost is the whole of the file, or an error saying it is over
// `most`.
func readAtMost(p string, most int) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(most)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > most {
		return nil, overSize(fmt.Sprintf("%s is over %d MB", filepath.Base(p), most>>20))
	}
	return b, nil
}

// readFront is as much of a SKILL.md as its front matter can take: the
// first few KB, and up to frontMost and a little over when the front matter
// goes on past them. parseMeta says the same of it as of the whole file.
func readFront(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, 0, 8<<10)
	for {
		n, err := io.ReadFull(f, b[len(b):cap(b)])
		b = b[:len(b)+n]
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return b, nil
		}
		if err != nil {
			return nil, err
		}
		if len(b) > 2*frontMost {
			return b, nil
		}
		if _, opened, closed := frontText(b); !opened || closed {
			return b, nil
		}
		b = append(make([]byte, 0, min(4*cap(b), 2*frontMost+1)), b...)
	}
}

// frontText is the front matter a file opens with, with its line ends made
// \n; whether it opens with one, and whether that ends within the first
// frontMost bytes.
func frontText(b []byte) (front string, opened, closed bool) {
	if !strings.HasPrefix(string(b[:min(len(b), 5)]), "---\n") && string(b[:min(len(b), 5)]) != "---\r\n" {
		return "", false, false
	}
	// each \r\n is one byte less once its \r is gone
	s := strings.ReplaceAll(string(b[:min(len(b), 2*frontMost)]), "\r\n", "\n")
	front, _, closed = strings.Cut(strings.TrimPrefix(s, "---\n"), "\n---")
	if !closed || len(front) > frontMost {
		return "", true, false
	}
	return front, true, true
}

// frontOver is whether what a file opens with is a front matter that goes
// on past frontMost: a shorter one without an end is none at all.
func frontOver(b []byte) bool {
	_, opened, closed := frontText(b)
	return opened && !closed && len(b) > frontMost
}

// onceNamed is once for a manifest's value that is a list of paths and of
// the things themselves.
func onceNamed(vs []any) []any {
	had := map[string]bool{}
	var out []any
	for _, v := range vs {
		if s, ok := v.(string); ok {
			k := filepath.Clean(filepath.FromSlash(s))
			if had[k] {
				continue
			}
			had[k] = true
		}
		out = append(out, v)
	}
	return out
}

// once is a manifest's paths, each said once, in the order they came: a
// file of a few MB can name one folder a hundred thousand times.
func once(rels []string) []string {
	if len(rels) < 2 {
		return rels
	}
	had := make(map[string]bool, len(rels))
	out := rels[:0:0]
	for _, rel := range rels {
		k := filepath.Clean(filepath.FromSlash(rel))
		if !had[k] {
			had[k] = true
			out = append(out, rel)
		}
	}
	return out
}
