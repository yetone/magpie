package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/artifact"
)

func putFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fileIs(t *testing.T, p, want string) {
	t.Helper()
	if b, err := os.ReadFile(p); err != nil || string(b) != want {
		t.Errorf("%s holds %q (%v), want %q", p, b, err, want)
	}
}

func nothingAt(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); err == nil {
		t.Errorf("%s was written", p)
	}
}

// onlyTemp makes tmp the one temporary folder: the folders of a test are
// all in the real one.
func onlyTemp(t *testing.T, tmp string) {
	was := artifactTempDirs
	artifactTempDirs = func() []string { return []string{tmp} }
	t.Cleanup(func() { artifactTempDirs = was })
}

func linkTo(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

// An agent on another computer is away whatever it calls magpie: the
// address is its own Host header, and one that doesn't read as an address
// ("x:y", which Go's server lets in) isn't an agent on this computer. It
// writes no file here, and reads none in magpie's folder.
func TestArtifactAgentAwayAtAnyAddress(t *testing.T) {
	h := artifacts(t)
	home := t.TempDir()
	putFile(t, filepath.Join(home, "mine.html"), "<title>Mine</title>")
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{"html": "<title>Hi</title><p>x"})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)
	for _, base := range []string{"http://magpie:3425", "http://x:y", "http://a b", "nonsense"} {
		out := t.TempDir()
		for tool, args := range map[string]map[string]any{
			artifactReadTool:  {"id": id, "paths": []string{"index.html"}, "out_dir": out},
			artifactDataTool:  {"id": id, "action": "list", "path": "a", "out_dir": out},
			artifactCheckTool: {"id": id, "action": "preview", "out_dir": out},
		} {
			if said, isErr := awayCall(t, h, base, home, tool, args); !isErr || !strings.Contains(said, "remote callers") {
				t.Errorf("%s at %q writes here: %s", tool, base, said)
			}
		}
		nothingAt(t, filepath.Join(out, "index.html"))
		if said, isErr := awayCall(t, h, base, home, artifactPublishTool, map[string]any{"file_path": "mine.html"}); !isErr {
			t.Errorf("at %q a file in magpie's folder was published: %s", base, said)
		}
	}
}

// out_dir is in the folder the agent works in, or the temporary one: a
// tool magpie runs isn't the way out of an agent's sandbox. It is never a
// hidden folder, a link doesn't lead out, and a file there stays.
func TestArtifactOutDirStaysInTheAgentsFolder(t *testing.T) {
	h := artifacts(t)
	top := t.TempDir()
	proj, tmp, other := filepath.Join(top, "proj"), filepath.Join(top, "tmp"), filepath.Join(top, "other")
	for _, d := range []string{proj, tmp, other, filepath.Join(proj, ".git")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	onlyTemp(t, tmp)
	const page = "<title>Hi</title><p>x"
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{"html": page, "files": map[string]any{"a/b.css": map[string]any{"text": "p{}"}}})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)
	read := func(out string) (string, bool) {
		return artifactsCall(t, h, artifactReadTool, map[string]any{"id": id, "paths": []string{"a/b.css"}, "out_dir": out}, MemoryCwdHeader, proj)
	}
	for _, c := range []struct{ out, at string }{
		{"out", filepath.Join(proj, "out")},
		{filepath.Join(proj, "deep", "er"), filepath.Join(proj, "deep", "er")},
		{proj, proj},
		{filepath.Join(tmp, "x"), filepath.Join(tmp, "x")},
	} {
		if said, isErr := read(c.out); isErr {
			t.Errorf("out_dir %s: %s", c.out, said)
		}
		fileIs(t, filepath.Join(c.at, "a", "b.css"), "p{}")
	}
	// a bare / is the folder itself on Windows, where it isn't absolute
	disk := filepath.VolumeName(top) + string(filepath.Separator)
	for _, out := range []string{other, filepath.Join(other, "new"), "../other", top, disk, ".git", ".git/hooks", filepath.Join(proj, "out", ".x"), filepath.Join(tmp, ".y")} {
		if said, isErr := read(out); !isErr || !strings.Contains(said, "out_dir") {
			t.Errorf("out_dir %s was written to: %s", out, said)
		}
	}
	for _, p := range []string{filepath.Join(other, "a"), filepath.Join(other, "new"), filepath.Join(top, "a"), filepath.Join(proj, ".git", "a"), filepath.Join(proj, ".git", "hooks"), filepath.Join(proj, "out", ".x"), filepath.Join(tmp, ".y")} {
		nothingAt(t, p)
	}

	// a file there is the user's: the same one again is fine, another isn't
	if said, isErr := read("out"); isErr {
		t.Errorf("the same file again: %s", said)
	}
	mine := filepath.Join(proj, "out", "a", "b.css")
	putFile(t, mine, "mine")
	if said, isErr := read("out"); !isErr || !strings.Contains(said, "isn't written over") {
		t.Errorf("a file there was written over: %s", said)
	}
	fileIs(t, mine, "mine")

	// links: to a folder outside, inside the path, and at the file's name
	linkTo(t, other, filepath.Join(proj, "away"))
	if said, isErr := read("away"); !isErr {
		t.Errorf("a link led out: %s", said)
	}
	os.MkdirAll(filepath.Join(proj, "in"), 0o700)
	linkTo(t, other, filepath.Join(proj, "in", "a"))
	if said, isErr := read("in"); !isErr {
		t.Errorf("a link inside led out: %s", said)
	}
	nothingAt(t, filepath.Join(other, "b.css"))
	nothingAt(t, filepath.Join(other, "a"))
}

// The whole disk is no agent's folder, nor is what the system and the
// apps keep in the user's home, for an agent that works in the home.
func TestArtifactOutDirNotTheSystems(t *testing.T) {
	artifacts(t)
	top := t.TempDir()
	onlyTemp(t, filepath.Join(top, "tmp"))
	at := func(cwd string) *artifactCaller {
		r := httptest.NewRequest(http.MethodPost, ArtifactsMCPPath, nil)
		r.Header.Set(MemoryCwdHeader, cwd)
		return newArtifactCaller(r, nil)
	}
	out := filepath.Join(top, "out")
	if o, err := at(filepath.VolumeName(top) + string(filepath.Separator)).outDir(out); err == nil {
		o.Close()
		t.Error("an agent started in / writes anywhere")
	}
	nothingAt(t, out)
	home := filepath.Join(top, "home")
	putFile(t, filepath.Join(home, "f"), "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	lib := map[string]string{"darwin": "Library/LaunchAgents", "windows": "AppData/Roaming"}[runtime.GOOS]
	if lib != "" {
		if o, err := at(home).outDir(filepath.Join(home, filepath.FromSlash(lib))); err == nil {
			o.Close()
			t.Errorf("%s was written to", lib)
		}
		nothingAt(t, filepath.Join(home, filepath.Dir(filepath.FromSlash(lib))))
	}
	o, err := at(home).outDir("~/pages")
	if err != nil {
		t.Fatal(err)
	}
	o.Close()
}

// artifact_data's export leaves a file that is there, and a document's
// hidden name isn't a hidden file's.
func TestArtifactDataExportLeavesFilesThere(t *testing.T) {
	h := artifacts(t)
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{"html": "<title>Hi</title><p>x", "capabilities": map[string]any{"db": map[string]any{}}})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)
	for _, p := range []string{"c/d", "c/.env"} {
		if said, isErr := artifactsCall(t, h, artifactDataTool, map[string]any{"id": id, "action": "set", "path": p, "data": map[string]any{"n": 1}}); isErr {
			t.Skipf("no document at %s: %s", p, said)
		}
	}
	out := t.TempDir()
	putFile(t, filepath.Join(out, "c", "d.json"), "mine")
	get := func(p string) (string, bool) {
		return artifactsCall(t, h, artifactDataTool, map[string]any{"id": id, "action": "get", "path": p, "out_dir": out})
	}
	if said, isErr := get("c/d"); !isErr || !strings.Contains(said, "isn't written over") {
		t.Errorf("exported over a file: %s", said)
	}
	fileIs(t, filepath.Join(out, "c", "d.json"), "mine")
	if said, isErr := get("c/.env"); isErr {
		t.Errorf("a document with a dot: %s", said)
	}
	nothingAt(t, filepath.Join(out, "c", ".env.json"))
	if _, err := os.Stat(filepath.Join(out, "c", "_.env.json")); err != nil {
		t.Error(err)
	}
}

// A screenshot replaces the last one at its name, and a link there itself,
// never what the link leads to.
func TestArtifactScreenshotNotThroughALink(t *testing.T) {
	artifacts(t)
	dir := t.TempDir()
	r := httptest.NewRequest(http.MethodPost, ArtifactsMCPPath, nil)
	r.Header.Set(MemoryCwdHeader, dir)
	o, err := newArtifactCaller(r, nil).outDir("shots")
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	for _, body := range []string{"one", "two"} {
		at, err := o.write("preview-400px-dark.png", []byte(body), true)
		if err != nil {
			t.Fatal(err)
		}
		fileIs(t, at, body)
	}
	mine := filepath.Join(dir, "mine")
	putFile(t, mine, "mine")
	linkTo(t, mine, filepath.Join(dir, "shots", "preview-1px-dark.png"))
	at, err := o.write("preview-1px-dark.png", []byte("three"), true)
	if err != nil {
		t.Fatal(err)
	}
	fileIs(t, at, "three")
	fileIs(t, mine, "mine")
}

// An agent away names a file in a folder mounted into both computers. The
// user's keys, magpie's sign-ins and the system's files are in none, and
// a link to one is one.
func TestArtifactAgentAwayGetsNoPrivateFile(t *testing.T) {
	h := artifacts(t)
	top := t.TempDir()
	const base, page = "http://magpie:3425", "<title>Hi</title><p>x"
	shared := filepath.Join(top, "shared", "page.html")
	putFile(t, shared, page)
	hidden := filepath.Join(top, ".ssh", "id.html")
	putFile(t, hidden, page)
	own := filepath.Join(appdir.Config(), "artifact-test.html")
	putFile(t, own, page)
	t.Cleanup(func() { os.Remove(own) })
	if said, isErr := awayCall(t, h, base, top, artifactPublishTool, map[string]any{"file_path": shared}); isErr {
		t.Fatalf("a file in a mounted folder: %s", said)
	}
	bad := []string{hidden, own}
	if runtime.GOOS != "windows" {
		bad = append(bad, "/etc/hosts")
	}
	link := filepath.Join(top, "shared", "link.html")
	if os.Symlink(hidden, link) == nil {
		bad = append(bad, link)
	}
	for _, p := range bad {
		for _, args := range []map[string]any{
			{"file_path": p},
			{"html": page, "files": map[string]any{"x.txt": p}},
			{"html": page, "files": map[string]any{"x.txt": map[string]any{"from": p}}},
		} {
			if said, isErr := awayCall(t, h, base, top, artifactPublishTool, args); !isErr || !strings.Contains(said, "isn't given to an agent on another computer") {
				t.Errorf("%v was published: %s", args, said)
			}
		}
	}
	// an agent here reads what the user can, as before
	if said, isErr := awayCall(t, h, "", top, artifactPublishTool, map[string]any{"file_path": hidden}); isErr {
		t.Errorf("an agent here: %s", said)
	}
}

// The preview's server is on a port any page in any browser here can ask,
// and answers any origin: its page is under a name only the preview knows,
// at this computer's own address, and holds nothing of the user's.
func TestArtifactPreviewIsNoOneElses(t *testing.T) {
	h := artifacts(t)
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{"html": "<title>Hi</title><p>secret page", "files": map[string]any{"a.css": map[string]any{"text": "p{}"}}, "capabilities": map[string]any{"db": map[string]any{}, "user": map[string]any{}}})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)
	token, err := artifact.PageToken(id)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := artifact.LocalViewer()
	if err != nil {
		t.Fatal(err)
	}
	was := artifactCheckCDP
	t.Cleanup(func() { artifactCheckCDP = was })
	var homes []string
	artifactCheckCDP = func(ctx context.Context, pageURL string, widths []int, theme string, waitMs int, out *artifactOut) ([]previewViewportResult, error) {
		get := func(url, host string) (int, string) {
			t.Helper()
			r, err := http.NewRequest(http.MethodGet, url, nil)
			if err != nil {
				t.Fatal(err)
			}
			if host != "" {
				r.Host = host
			}
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(b)
		}
		homes = append(homes, pageURL)
		code, body := get(pageURL, "")
		if code != 200 || !strings.Contains(body, "secret page") || !strings.Contains(body, "_api") {
			t.Errorf("the page: %d %s", code, body)
		}
		if strings.Contains(body, token) || strings.Contains(body, viewer.ID) {
			t.Error("the preview's page holds the page's token or the user's id")
		}
		if code, body := get(pageURL+"a.css", ""); code != 200 || body != "p{}" {
			t.Errorf("its file: %d %s", code, body)
		}
		if code, _ := get(pageURL+"_api/db", ""); code != 200 {
			t.Errorf("its api: %d", code)
		}
		root := pageURL[:strings.Index(pageURL[len("http://"):], "/")+len("http://")]
		for _, p := range []string{"/", "/index.html", "/a.css", "/_api/db"} {
			if code, body := get(root+p, ""); code != 404 {
				t.Errorf("%s without the name: %d %s", p, code, body)
			}
		}
		_, port, _ := strings.Cut(root[len("http://"):], ":")
		if code, _ := get(pageURL, "rebound.example:"+port); code != 403 {
			t.Errorf("a name made to resolve here: %d", code)
		}
		return nil, nil
	}
	for range 2 {
		if said, isErr := artifactsCall(t, h, artifactCheckTool, map[string]any{"id": id, "action": "preview"}); isErr {
			t.Fatal(said)
		}
	}
	if len(homes) != 2 || homes[0][len(homes[0])-20:] == homes[1][len(homes[1])-20:] {
		t.Errorf("previews at %v", homes)
	}
}

// The page is a model's: Chrome's own sandbox is never turned off for it.
func TestArtifactPreviewKeepsChromesSandbox(t *testing.T) {
	if args := previewChromeArgs(t.TempDir()); slices.Contains(args, "--no-sandbox") || !slices.Contains(args, "--headless=new") {
		t.Errorf("Chrome is started with %v", args)
	}
}
