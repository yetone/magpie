package library

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	slash "path" // a repository's paths, always with /
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/source"
)

// ---- fetching only a repository's skills ----------------------------------
//
// A repository that is mostly something else, an app with its skills in a
// folder beside it (vectorize-io/hindsight: 250 MB, its skills a few KB,
// #1941), is more than the whole-repository download takes. Its skills'
// folders alone are fetched instead: GitHub's API lists the files (one
// request), and each file in a folder with a SKILL.md is read from
// raw.githubusercontent.com, checked against the hash the list gives.

// maxFetch is the most a repository's files, or its skills' files, may
// come to on disk; a variable for tests.
var maxFetch int64 = 200 << 20

var errTooBig = errors.New("the repository is too big to install skills from")

// tooBig is the repositories found too big this run, or too slow to
// download whole within wholeTimeout: fetched again (an
// install after its probe, an update check), they go straight to their
// skills' folders rather than download the whole of it again first.
var tooBig = &repoSet{m: map[string]bool{}}

type repoSet struct {
	sync.Mutex
	m map[string]bool
}

func (t *repoSet) key(src Source) string { return strings.ToLower(src.Repo) + "@" + src.Ref }

func (t *repoSet) has(src Source) bool {
	t.Lock()
	defer t.Unlock()
	return t.m[t.key(src)]
}

func (t *repoSet) add(src Source) {
	t.Lock()
	defer t.Unlock()
	t.m[t.key(src)] = true
}

// rawURL is where a file of a repository at a ref is read from; a variable
// for tests.
var rawURL = func(repo, ref, path string) string {
	if ref == "" {
		ref = "HEAD"
	}
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "https://raw.githubusercontent.com/" + repo + "/" + url.PathEscape(ref) + "/" + strings.Join(parts, "/")
}

// fetchSkillFiles fetches, into a new folder laid out as the repository
// is, every folder of it with a SKILL.md under src.Path, whatever is in
// it, and the other folders there empty: what candidates, origin and an
// update read of a fetched repository. With name, only the skills whose
// folder is called that are fetched, if any is: the market installs one
// skill by its name, and sickn33/agentic-awesome-skills' 8,589 skills
// come to 287 MB, over maxFetch (#2794). A skill's folder is its name
// (agentskills.io's SKILL.md spec).
func fetchSkillFiles(ctx context.Context, src Source, name string) (string, error) {
	tree, err := treeUnder(src.Repo, src.Ref, src.Path)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if tree.Truncated {
		// too many files for GitHub to list in one answer
		return "", errTooBig
	}
	var mds []string
	for _, e := range tree.Tree {
		if e.Type == "blob" && slash.Base(e.Path) == "SKILL.md" {
			mds = append(mds, e.Path)
		}
	}
	sk := skillFoldersOf(mds, src.Path, name)
	skillDirs, inSkill, skillOf := sk.dirs, sk.has, sk.of
	type file struct {
		path, sha string
		exec      bool
	}
	// links and submodules are left out, as the whole download leaves
	// them out
	size := map[string]int64{}
	for _, e := range tree.Tree {
		if e.Type == "blob" && e.Mode != "120000" && inSkill(e.Path) {
			size[skillOf(e.Path)] += e.Size
		}
	}
	left, err := bigSkills(src, skillDirs, size)
	if err != nil {
		return "", err
	}
	var files []file
	total := int64(0)
	for _, e := range tree.Tree {
		if e.Type != "blob" || e.Mode == "120000" || !inSkill(e.Path) || size[skillOf(e.Path)] > maxFetch {
			continue
		}
		if total += e.Size; total > maxFetch {
			return "", skillsTooBig(src)
		}
		files = append(files, file{e.Path, e.SHA, e.Mode == "100755"})
	}
	// each file's size is in GitHub's list: a disk without room for them
	// is told before any is fetched
	if free, ok := freeSpace(Dir()); ok && free < total {
		return "", noRoom(src.Repo, total)
	}
	tmp, err := newDownload()
	if err != nil {
		return "", roomFor(src.Repo, err, total)
	}
	// the page's bar fills
	dlStart(ctx, total)
	place := func(p string) (string, bool) {
		dst := filepath.Join(tmp, filepath.FromSlash(p))
		return dst, strings.HasPrefix(dst, tmp+string(filepath.Separator)) // never outside
	}
	for _, e := range tree.Tree {
		// only the named skills' folders when narrowed to them: the rest
		// of a big repository is thousands of empty folders
		if e.Type == "tree" && inRepoDir(e.Path, src.Path) && (!sk.named || inSkill(e.Path)) {
			if dst, ok := place(e.Path); ok {
				if err := os.MkdirAll(dst, 0o755); err != nil {
					os.RemoveAll(tmp)
					return "", roomFor(src.Repo, err, total)
				}
			}
		}
	}
	c := &http.Client{Timeout: time.Minute}
	work := make(chan file)
	errs := make(chan error, len(files))
	var wg sync.WaitGroup
	for range min(8, len(files)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range work {
				dst, ok := place(f.path)
				if !ok {
					continue
				}
				if ctx.Err() != nil {
					errs <- ctx.Err()
					continue
				}
				if err := fetchBlob(ctx, c, src, f.path, f.sha, dst, f.exec); err != nil {
					errs <- err
				}
			}
		}()
	}
	for _, f := range files {
		work <- f
	}
	close(work)
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		os.RemoveAll(tmp)
		return "", roomFor(src.Repo, err, total)
	}
	noteLeftOut(tmp, left)
	return tmp, nil
}

// bigSkills is the skills, of those in dirs, over the limit on their own,
// by what each one's files come to: they are left out, and the others
// are fetched. One skill of 297 MB (mikubaka88/CCFA-Skills' ccf-paper-
// writer, its exemplar papers' PDFs) stopped its 16 others of 1.5 MB
// from being installed (#2062). A folder asked for whose skills are all
// too big is listed empty, naming them, as the whole repository's list
// would; the whole repository's is refused.
func bigSkills(src Source, dirs []string, size map[string]int64) ([]LeftOut, error) {
	var left []LeftOut
	for _, d := range dirs {
		if size[d] > maxFetch {
			p := d
			if p == "." {
				p = ""
			}
			left = append(left, LeftOut{Path: p, Size: size[d]})
		}
	}
	if len(left) == len(dirs) && len(left) > 0 && src.Path == "" {
		return nil, skillsTooBig(src)
	}
	return left, nil
}

func skillsTooBig(src Source) error {
	return fmt.Errorf("the skills in %s are too big to install (over %s)", src.Repo, mb(maxFetch))
}

// noteLeftOut keeps the skills left out of the fetch into dir, for
// tookLeftOut.
func noteLeftOut(dir string, left []LeftOut) {
	if len(left) == 0 {
		return
	}
	leftOut.Lock()
	defer leftOut.Unlock()
	for d := range leftOut.m {
		if _, err := os.Stat(d); err != nil {
			delete(leftOut.m, d) // a fetch no probe took, removed since
		}
	}
	leftOut.m[dir] = left
}

// skillFolders are the folders of a repository a fetch of only its
// skills keeps: each with a SKILL.md, under the folder asked for.
type skillFolders struct {
	dirs  []string        // "." for a skill at the repository's root
	at    map[string]bool // the same, to look one up
	named bool            // narrowed to the skills of the name asked for
}

// skillFoldersOf is the skill folders of a repository whose SKILL.md
// files are at mds, under the folder under. With name, only the skills
// whose folder is called that are kept, if any is: the market installs
// one skill by its name, and sickn33/agentic-awesome-skills' 8,589 skills
// come to 287 MB, over maxFetch (#2794). A skill's folder is its name
// (agentskills.io's SKILL.md spec).
func skillFoldersOf(mds []string, under, name string) skillFolders {
	var s skillFolders
	var named []string
	for _, p := range mds {
		if d := slash.Dir(p); inRepoDir(d, under) {
			s.dirs = append(s.dirs, d)
			if name != "" && slash.Base(d) == name {
				named = append(named, d)
			}
		}
	}
	if len(named) > 0 {
		s.dirs, s.named = named, true
	}
	s.at = make(map[string]bool, len(s.dirs))
	for _, d := range s.dirs {
		s.at[d] = true
	}
	return s
}

// has is whether the file at p is in one of the skills.
func (s skillFolders) has(p string) bool { return s.of(p) != "" }

// of is the skill the file at p is in: the deepest folder with a
// SKILL.md over it. The folders p is in are looked up, not every skill
// compared with p: a repository of 30,000 skills has 100,000 files.
func (s skillFolders) of(p string) string {
	for i := strings.LastIndexByte(p, '/'); i >= 0; i = strings.LastIndexByte(p[:i], '/') {
		if s.at[p[:i]] {
			return p[:i]
		}
	}
	if s.at["."] {
		return "."
	}
	return ""
}

// inRepoDir is whether a repository's path p is under the folder dir, or
// is it; everything is under "". A skill at the repository's root is ".".
func inRepoDir(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}

// LeftOut is a skill of a repository too big to install on its own
// (fetchSkillFiles): where it is, and what its files come to.
type LeftOut struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// leftOut is the skills left out of each folder fetchSkillFiles fetched,
// by the folder; taken by tookLeftOut.
var leftOut = struct {
	sync.Mutex
	m map[string][]LeftOut
}{m: map[string][]LeftOut{}}

// tookLeftOut is the skills left out of a fetched folder, under sub, and
// forgets them.
func tookLeftOut(dir, sub string) []LeftOut {
	leftOut.Lock()
	all := leftOut.m[dir]
	delete(leftOut.m, dir)
	leftOut.Unlock()
	var out []LeftOut
	for _, l := range all {
		if sub == "" || l.Path == sub || strings.HasPrefix(l.Path, sub+"/") {
			out = append(out, l)
		}
	}
	return out
}

// mb is a size in MB, as the limit is said.
func mb(n int64) string { return strconv.FormatInt(n>>20, 10) + " MB" }

// fetchBlob writes one file of the repository to dst: from
// raw.githubusercontent.com, or for a private repository from GitHub's API
// with the user's token. What arrives must hash to the sha GitHub's list
// gave it.
func fetchBlob(ctx context.Context, c *http.Client, src Source, path, sha, dst string, exec bool) error {
	token := false
	get := func(u, accept string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		req.Header.Set("User-Agent", "magpie")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		resp, t, err := doGitHub(req, func(r *http.Request) (*http.Response, error) { return source.DoOfficial(c, r) })
		token = t
		return resp, err
	}
	resp, err := get(rawURL(src.Repo, src.Ref, path), "")
	if err != nil {
		return fmt.Errorf("couldn't reach GitHub: %w", err)
	}
	if resp.StatusCode == 404 {
		if t, _ := GitHubToken(); t != "" {
			resp.Body.Close()
			if resp, err = get(githubAPI+"/repos/"+src.Repo+"/git/blobs/"+url.PathEscape(sha), "application/vnd.github.raw"); err != nil {
				return fmt.Errorf("couldn't reach GitHub: %w", err)
			}
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if e, ok := limitedBy(resp, body, token); ok {
			return e
		}
		return fmt.Errorf("GitHub answered %s for %s in %s", resp.Status, path, src.Repo)
	}
	mode := os.FileMode(0o644)
	if exec {
		mode = 0o755
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := createFile(dst, mode)
	if err != nil {
		return err
	}
	// git's own hash of a file: "blob <size>\x00" and its bytes
	h := sha1.New()
	body, err := io.ReadAll(io.LimitReader(counted{ctx, resp.Body}, maxFetch+1))
	if err != nil && ctx.Err() == nil {
		err = partway(err)
	}
	if err == nil {
		h.Write([]byte("blob " + strconv.Itoa(len(body)) + "\x00"))
		h.Write(body)
		_, err = out.Write(body)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); sha != "" && got != sha {
		return fmt.Errorf("%s in %s changed while it was being fetched; try again", path, src.Repo)
	}
	return nil
}
