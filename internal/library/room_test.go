package library

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// atongrun on X: installing a skill failed with "no space left on device"
// on a file deep in the repository's tarball (crates/live/assets/…) with
// ~9 GB free. The download was unpacked in the system's temp folder, a
// small tmpfs there. A repository is unpacked in the library's folder, on
// the disk its skills go to, and a disk that does run out says which
// folder and how much the repository needs.

// fullTemp makes the system's temp folder one nothing can be written in,
// as a full one: TMPDIR (TMP, TEMP on Windows) names a file.
func fullTemp(t *testing.T) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "full")
	write(t, f, "")
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, f)
	}
	if _, err := os.MkdirTemp("", "x"); err == nil {
		t.Fatal("the temp folder can still be written")
	}
}

// inDir is whether p is in dir.
func inDir(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// installsWithoutTemp probes input with the temp folder full, checks the
// download is in the library's folder, installs name from it, and checks
// nothing of the download is left once the probe ends.
func installsWithoutTemp(t *testing.T, input, path, name string) {
	t.Helper()
	fullTemp(t)
	p, err := ProbeSkills(input)
	if err != nil {
		t.Fatalf("probe with the temp folder full: %v", err)
	}
	if !inDir(p.root, downloadsDir()) {
		t.Fatalf("downloaded to %s, not in %s", p.root, downloadsDir())
	}
	ok(t)(InstallSkills(input, []string{path}, []string{"claude"}))
	if _, err := os.Stat(filepath.Join(skillDir(name), "SKILL.md")); err != nil {
		t.Fatalf("not installed: %v", err)
	}
	forgetProbes()
	if left := leftDownloads(downloadsDir()); len(left) > 0 {
		t.Fatalf("the downloads kept %v", left)
	}
}

// A whole repository's tarball.
func TestTarballUnpackedBesideTheLibrary(t *testing.T) {
	dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) { w.Write(body) })
	installsWithoutTemp(t, "owner/repo", "skills/pdf", "pdf")
}

// A repository too big to download whole: its skills' files one by one.
func TestSkillFilesFetchedBesideTheLibrary(t *testing.T) {
	sandbox(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	newFakeBigRepo(t)
	t.Cleanup(forgetProbes)
	installsWithoutTemp(t, "https://github.com/vectorize-io/hindsight", "skills/hindsight-local", "hindsight-local")
}

// A repository fetched with the user's git.
func TestGitFetchedBesideTheLibrary(t *testing.T) {
	sandbox(t)
	addr, _ := gitRepo(t, map[string]string{"skills/tidy/SKILL.md": "---\nname: tidy\ndescription: Tidies\n---\n"})
	t.Cleanup(forgetProbes)
	installsWithoutTemp(t, addr, "skills/tidy", "tidy")
}

// fullAfter makes a download's files run out of space once n bytes of
// them are written, as a full disk does; files are written from several
// goroutines (fetchSkillFiles).
func fullAfter(t *testing.T, n int64) {
	t.Helper()
	old := createFile
	d := &fullDisk{left: n}
	createFile = func(p string, mode os.FileMode) (io.WriteCloser, error) {
		f, err := old(p, mode)
		if err != nil {
			return nil, err
		}
		return &fullFile{f: f, path: p, d: d}, nil
	}
	t.Cleanup(func() { createFile = old })
}

type fullDisk struct {
	sync.Mutex
	left int64
}

type fullFile struct {
	f    io.WriteCloser
	path string
	d    *fullDisk
}

func (w *fullFile) Write(b []byte) (int, error) {
	w.d.Lock()
	room := min(int64(len(b)), w.d.left)
	w.d.left -= room
	w.d.Unlock()
	n, err := w.f.Write(b[:room])
	if err == nil && room < int64(len(b)) {
		err = &os.PathError{Op: "write", Path: w.path, Err: errDiskFull}
	}
	return n, err
}

func (w *fullFile) Close() error { return w.f.Close() }

// checkNoRoom checks err says the disk ran out, for repo, in the library's
// folder, needing need, and names no file of the download.
func checkNoRoom(t *testing.T, err error, repo string, need int64, inner ...string) {
	t.Helper()
	var room *NoRoomError
	if !errors.As(err, &room) {
		t.Fatalf("not a NoRoomError: %v", err)
	}
	msg := err.Error()
	if room.What != repo || room.Dir != Dir() || room.Need != need || room.AtLeast {
		t.Errorf("%+v: want %s in %s needing %d", room, repo, Dir(), need)
	}
	for _, s := range []string{repo, Dir(), "needs " + size(need), "is free"} {
		if !strings.Contains(msg, s) {
			t.Errorf("%q doesn't say %q", msg, s)
		}
	}
	for _, s := range append(inner, downloadsDir(), skillTemp) {
		if strings.Contains(msg, s) {
			t.Errorf("%q names %q, a file of the download", msg, s)
		}
	}
}

// A tarball the disk runs out of space for partway: the error says the
// whole tarball's size, read on from its list of files, and nothing of it
// is left.
func TestTarballOutOfRoomSaysWhere(t *testing.T) {
	home, tmp := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) { w.Write(body) })
	fullAfter(t, 1000)
	_, err := ProbeSkills("owner/repo")
	// dlRepo's two files
	need := int64(len("---\nname: pdf\ndescription: PDFs\n---\n") + len(strings.Repeat("forms ", 4096)))
	checkNoRoom(t, err, "owner/repo", need, "forms.md", "skills/pdf")
	nothingLeft(t, home, tmp)
}

// The skills' files of a repository too big to download whole: their
// sizes are in GitHub's list, so a disk without room for them is told
// before any is fetched; one that runs out partway says the same.
func TestSkillFilesOutOfRoomSaysWhere(t *testing.T) {
	sandbox(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	g := newFakeBigRepo(t)
	t.Cleanup(forgetProbes)
	var need int64
	for p, body := range g.files {
		if strings.HasPrefix(p, "skills/") || strings.HasPrefix(p, ".claude/") || strings.Contains(p, "/skills/") {
			need += int64(len(body))
		}
	}

	old := freeSpace
	freeSpace = func(string) (int64, bool) { return need - 1, true }
	_, err := ProbeSkills("https://github.com/vectorize-io/hindsight")
	freeSpace = old
	checkNoRoom(t, err, "vectorize-io/hindsight", need)
	g.mu.Lock()
	asked := len(g.raw)
	g.mu.Unlock()
	if asked > 0 {
		t.Errorf("%d files fetched for a disk without room for them", asked)
	}

	fullAfter(t, 10)
	_, err = ProbeSkills("https://github.com/vectorize-io/hindsight")
	checkNoRoom(t, err, "vectorize-io/hindsight", need, "SKILL.md", "hindsight-docs", "references")
	if left := leftDownloads(downloadsDir()); len(left) > 0 {
		t.Errorf("the downloads kept %v", left)
	}
}

// git's own message that the disk is full is said as one, with the
// folder, not as a fetch that failed.
func TestGitOutOfRoomSaysWhere(t *testing.T) {
	sandbox(t)
	for _, msg := range []string{
		"error: unable to write file .git/objects/pack/tmp_pack_x: No space left on device\nfatal: unpack-objects failed",
		"fatal: write error: Disk quota exceeded",
		"error: unable to create file a.bin: There is not enough space on the disk.",
	} {
		err := gitError(Source{Kind: "git", Repo: "https://example.com/a/b.git"}, msg)
		if !errors.Is(err, errGitNoRoom) {
			t.Errorf("%q: %v", msg, err)
		}
	}
	if err := gitError(Source{Kind: "git", Repo: "https://example.com/a/b.git"}, "fatal: repository not found"); errors.Is(err, errGitNoRoom) {
		t.Errorf("a missing repository taken for a full disk: %v", err)
	}
}

// An install that runs out of space putting the skill together in the
// library's folder says so too, naming the skill, not a staging path.
func TestStagedOutOfRoomSaysWhere(t *testing.T) {
	sandbox(t)
	err := staged(skillDir("pdf"), func(stage string) error {
		return &os.PathError{Op: "write", Path: filepath.Join(stage, "deep/inner.bin"), Err: errDiskFull}
	})
	var room *NoRoomError
	if !errors.As(err, &room) || room.What != "pdf" || strings.Contains(err.Error(), "inner.bin") {
		t.Fatalf("%v", err)
	}
	if es, _ := os.ReadDir(staging()); len(es) > 0 {
		t.Errorf("staging kept %d", len(es))
	}
}

// A download being probed, or an install being put together, in the
// library's folder is not a change a sync carries.
func TestDownloadsNotALibraryChange(t *testing.T) {
	sandbox(t)
	write(t, filepath.Join(skillsDir(), "pdf", "SKILL.md"), "---\nname: pdf\n---\n")
	// made once, by the first probe and the first install
	os.MkdirAll(downloadsDir(), 0o755)
	os.MkdirAll(staging(), 0o755)
	before := Changed()
	later := before.Add(time.Hour)
	for _, p := range []string{filepath.Join(downloadsDir(), skillTemp+"1", "skills", "a", "SKILL.md"), filepath.Join(staging(), "b", "SKILL.md")} {
		write(t, p, "x")
		for q := p; q != downloadsDir() && q != staging(); q = filepath.Dir(q) {
			os.Chtimes(q, later, later)
		}
	}
	if got := Changed(); !got.Equal(before) {
		t.Fatalf("Changed moved from %v to %v", before, got)
	}
}

func TestNoRoomErrorReads(t *testing.T) {
	for _, c := range []struct {
		e    NoRoomError
		want string
	}{
		{NoRoomError{What: "o/r", Dir: "/lib", Need: 37 << 20, Free: 1 << 19}, "there isn't enough space on the disk for o/r in /lib: it needs 37 MB, and 512 KB is free. Free some space there and try again"},
		{NoRoomError{What: "o/r", Dir: "/lib", Need: 3 << 19, AtLeast: true, Free: -1}, "there isn't enough space on the disk for o/r in /lib: it needs at least 1.5 MB. Free some space there and try again"},
		{NoRoomError{Dir: "/lib", Free: 12 << 30}, "there isn't enough space on the disk for the download in /lib: 12.0 GB is free. Free some space there and try again"},
	} {
		if got := c.e.Error(); got != c.want {
			t.Errorf("%+v:\n got %s\nwant %s", c.e, got, c.want)
		}
	}
}
