package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// deskPage is a page with desktop and its project's folder, and the call
// its shell makes for it.
func deskPage(t *testing.T) (id, project string, call func(module, method string, args ...any) (code string, val any)) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project = t.TempDir()
	a, err := artifact.PublishPage(artifact.Publish{
		Page: []byte("<!doctype html><title>Desk</title><p>native"),
		Capabilities: artifact.Capabilities{
			"desktop": json.RawMessage(`{}`),
			"files":   json.RawMessage(`{}`),
		},
		Cwd: project,
	})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	// nothing of the page's goes on into the next test
	t.Cleanup(func() { endDesktop(t, a.ID) })
	for _, p := range []*desktopPace{desktopMenuPace, desktopNotifyPace} {
		p.mu.Lock()
		p.owed = time.Time{}
		p.mu.Unlock()
	}
	h := New().Handler()
	return a.ID, project, func(module, method string, args ...any) (string, any) {
		t.Helper()
		if args == nil {
			args = []any{}
		}
		rr := postLocalJSON(t, h, "/a/"+a.ID+"/_api/desktop", map[string]any{"t": tok, "module": module, "method": method, "args": args})
		var out struct {
			OK    bool `json:"ok"`
			Value any  `json:"value"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s.%s: %d %s", module, method, rr.Code, rr.Body)
		}
		if out.OK {
			return "", out.Value
		}
		return out.Error.Code, nil
	}
}

func setTier(t *testing.T, id string, tier artifact.DesktopTier) {
	t.Helper()
	if err := artifact.SetDesktopTier(id, tier); err != nil {
		t.Fatal(err)
	}
}

func deskFile(t *testing.T, body string, path ...string) string {
	t.Helper()
	p := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// App Access is the project's files, not what runs commands in it: a git
// hook, an agent's settings, an editor's tasks. Those are Full's.
func TestDesktopAppAccessKeepsWhatRunsCommands(t *testing.T) {
	id, project, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierApp)
	deskFile(t, "[core]", project, ".git", "config")
	deskFile(t, "SECRET", project, ".env")
	outside := t.TempDir()
	deskFile(t, "outside", outside, "there.txt")
	if err := os.Symlink(outside, filepath.Join(project, "out")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(project, ".git"), filepath.Join(project, "repo")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "new.txt"), filepath.Join(project, "dangling")); err != nil {
		t.Fatal(err)
	}
	in := func(p string) string { return filepath.Join(project, filepath.FromSlash(p)) }
	if code, _ := call("fs", "writeFile", in("src/a.txt"), "ok"); code != "" {
		t.Fatalf("an ordinary file of the project is refused: %s", code)
	}
	if code, v := call("fs", "readFile", in(".env")); code != "" || v != "SECRET" {
		t.Errorf("reading a hidden file of the project: %s %v", code, v)
	}
	for _, c := range [][]any{
		{"writeFile", in(".git/hooks/post-commit"), "#!/bin/sh"},
		{"writeFile", in(".GIT/hooks/post-commit"), "#!/bin/sh"},
		{"writeFile", in(".gi\u200ct/hooks/post-commit"), "#!/bin/sh"},
		{"writeFile", in("repo/hooks/post-commit"), "#!/bin/sh"},
		{"writeFile", in(".claude/settings.json"), "{}"},
		{"writeFile", in(".vscode/tasks.json"), "{}"},
		{"writeFile", in("src/.envrc"), "x"},
		{"writeFile", in("out/new.txt"), "x"},
		{"writeFile", in("dangling"), "x"},
		{"appendFile", in(".git/config"), "x"},
		{"mkdir", in(".git/hooks")},
		{"rm", in(".git"), map[string]any{"recursive": true}},
		{"rm", project, map[string]any{"recursive": true}},
		{"copyFile", in("src/a.txt"), in(".git/hooks/pre-commit")},
		{"rename", in("src/a.txt"), in(".envrc")},
		{"readFile", in(".git/config")},
		{"readFile", in("repo/config")},
		{"readFile", in("out/there.txt")},
		{"readdir", in("out")},
	} {
		if code, _ := call("fs", c[0].(string), c[1:]...); code != "EPERM" {
			t.Errorf("fs.%v answered %q, want EPERM", c, code)
		}
	}
	if b, _ := os.ReadFile(in(".git/config")); string(b) != "[core]" {
		t.Errorf(".git/config is now %q", b)
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Error("a link let the page write outside the project")
	}
	if _, err := os.Stat(in("src/a.txt")); err != nil {
		t.Error("a refused rename moved the file")
	}
	setTier(t, id, artifact.DesktopTierFull)
	if code, _ := call("fs", "writeFile", in(".vscode/tasks.json"), "{}"); code != "" {
		t.Errorf("Full can't write a hidden file: %s", code)
	}
}

// A page's own folder is its own: no link in it leads out, and it has an
// end.
func TestDesktopOwnFolder(t *testing.T) {
	id, _, call := deskPage(t)
	dir, err := artifact.DesktopAppDataDir(id)
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	secret := deskFile(t, "outside", outside, "there.txt")
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Skip(err)
	}
	for _, c := range [][]any{
		{"readFile", "out/there.txt"}, {"writeFile", "out/new.txt", "x"}, {"readFile", secret}, {"writeFile", "../../x", "y"},
	} {
		if code, _ := call("fs", c[0].(string), c[1:]...); code == "" {
			t.Errorf("fs.%v left the page's folder", c)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Error("a link let the page write outside its folder")
	}
	if code, _ := call("fs", "rm", ".", map[string]any{"recursive": true}); code != "EPERM" {
		t.Errorf("rm of the folder itself: %q", code)
	}
	if code, v := call("fs", "realpath", "."); code != "" || v != "." {
		t.Errorf("realpath tells a page with no access where the home folder is: %q %v", code, v)
	}
	desktopRoom.Lock()
	desktopRoom.m[id] = &desktopUse{bytes: desktopDataMost - 10, at: time.Now().Add(time.Hour)}
	desktopRoom.Unlock()
	if code, _ := call("fs", "writeFile", "small.txt", "x"); code != "" {
		t.Errorf("a byte that fits: %q", code)
	}
	p := &desktopPlace{id: id, root: dir, name: "big.bin"}
	if no := p.room(desktopDataMost + 1); no == nil {
		t.Error("the page's folder has no end")
	}
}

// openPath runs a program for a page with App Access unless it is held to
// what is only shown.
func TestDesktopOpensOnlyWhatIsShown(t *testing.T) {
	id, project, call := deskPage(t)
	var opened, revealed, trashed []string
	o, r, tr := desktopOpenPath, desktopRevealPath, desktopTrashPath
	t.Cleanup(func() { desktopOpenPath, desktopRevealPath, desktopTrashPath = o, r, tr })
	desktopOpenPath = func(p string) error { opened = append(opened, filepath.Base(p)); return nil }
	desktopRevealPath = func(p string) error { revealed = append(revealed, filepath.Base(p)); return nil }
	desktopTrashPath = func(p string) error { trashed = append(trashed, filepath.Base(p)); return nil }

	deskFile(t, "x", project, "chart.png")
	if code, _ := call("shell", "openPath", filepath.Join(project, "chart.png")); code != "EPERM" {
		t.Errorf("openPath with no access: %q", code)
	}
	setTier(t, id, artifact.DesktopTierApp)
	for _, name := range []string{"run.command", "run.sh", "run.bat", "run.jar", "page.html", "run", "a.png.webloc"} {
		p := deskFile(t, "x", project, name)
		if code, _ := call("shell", "openPath", p); code != "EPERM" {
			t.Errorf("openPath(%s) answered %q, want EPERM", name, code)
		}
	}
	if len(opened) != 0 {
		t.Fatalf("opened %q", opened)
	}
	deskFile(t, "x", project, "Evil.app", "Contents", "MacOS", "Evil")
	if code, _ := call("shell", "openPath", filepath.Join(project, "Evil.app")); code != "" || len(opened) != 0 || len(revealed) != 1 {
		t.Errorf("a folder named .app: %q, opened %q, revealed %q", code, opened, revealed)
	}
	if code, _ := call("shell", "openPath", filepath.Join(project, "chart.png")); code != "" || len(opened) != 1 {
		t.Errorf("a picture: %q, opened %q", code, opened)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(project, "run.command"), filepath.Join(project, "link.png")); err != nil {
			t.Fatal(err)
		}
		if code, _ := call("shell", "openPath", filepath.Join(project, "link.png")); code != "EPERM" {
			t.Errorf("a picture's name on a link to a program: %q", code)
		}
		// the link goes to the trash, not the program
		if code, _ := call("shell", "trashItem", filepath.Join(project, "link.png")); code != "" || len(trashed) != 1 || trashed[0] != "link.png" {
			t.Errorf("trashItem of a link: %q, trashed %q", code, trashed)
		}
	}
	for _, p := range []string{project, filepath.Join(project, ".git"), t.TempDir()} {
		os.MkdirAll(p, 0o755)
		if code, _ := call("shell", "trashItem", p); code != "EPERM" {
			t.Errorf("trashItem(%s): %q", p, code)
		}
	}
	desktopTrashPath = func(string) error { return errors.New("no") }
	if code, _ := call("shell", "trashItem", filepath.Join(project, "chart.png")); code != "EIO" {
		t.Errorf("a trash that failed: %q", code)
	}
	if _, err := os.Stat(filepath.Join(project, "chart.png")); err != nil {
		t.Error("the trash failed and the file is gone")
	}
}

// Who the user is waits for App Access, and so does a window clicks pass
// through.
func TestDesktopDefaultTierSaysLittle(t *testing.T) {
	id, _, call := deskPage(t)
	_, v := call("os", "info")
	info, _ := v.(map[string]any)
	for _, k := range []string{"hostname", "homedir", "tmpdir", "username"} {
		if s, _ := info[k].(string); s != "" {
			t.Errorf("os.info at default has %s %q", k, s)
		}
	}
	for _, m := range []string{"setIgnoreMouseEvents", "setVisibleOnAllWorkspaces"} {
		if code, _ := call("window", m, true); code != "EPERM" {
			t.Errorf("window.%s at default: %q", m, code)
		}
	}
	setTier(t, id, artifact.DesktopTierApp)
	_, v = call("os", "info")
	if info, _ := v.(map[string]any); info["homedir"] == "" {
		t.Error("os.info has no homedir with App Access")
	}
	if code, _ := call("window", "setIgnoreMouseEvents", true); code != "" {
		t.Errorf("window.setIgnoreMouseEvents with App Access: %q", code)
	}
}

func waitProcs(t *testing.T, st *desktopState, n int, why string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		st.mu.Lock()
		have := len(st.procs)
		st.mu.Unlock()
		if have == n {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%s: %d commands run, want %d", why, have, n)
		}
	}
}

// What a page started with Full ends when the viewer takes Full back,
// here or in another magpie, when the artifact is deleted and when its last
// tab is gone.
func TestDesktopCommandsEndWithTheAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep")
	}
	every, alone := desktopWatchEvery, desktopAlone
	t.Cleanup(func() { desktopWatchEvery, desktopAlone = every, alone })
	desktopWatchEvery, desktopAlone = 20*time.Millisecond, time.Hour
	id, _, call := deskPage(t)
	st := desktopStateOf(id, nil)
	t.Cleanup(func() { st.kill(""); waitProcs(t, st, 0, "the test's end") })
	spawn := func(key string) string {
		code, _ := call("childProcess", "spawn", key, "sleep", []any{"600"})
		return code
	}
	setTier(t, id, artifact.DesktopTierFull)
	if code := spawn("a"); code != "" {
		t.Fatal(code)
	}
	if code := spawn("a"); code != "EEXIST" {
		t.Errorf("a second command under a running one's id: %q", code)
	}
	if code, _ := call("pty", "spawn", "a", "sleep", []any{"600"}); code != "EEXIST" {
		t.Errorf("a pty under a running command's id: %q", code)
	}
	waitProcs(t, st, 1, "one command")
	tok, _ := artifact.ShellToken(id)
	postLocalJSON(t, New().Handler(), "/a/"+id+"/_api/desktop", map[string]any{"t": tok, "tier": "app"})
	waitProcs(t, st, 0, "Full taken back in the page")

	setTier(t, id, artifact.DesktopTierFull)
	if code := spawn("b"); code != "" {
		t.Fatal(code)
	}
	setTier(t, id, artifact.DesktopTierDefault)
	waitProcs(t, st, 0, "Full taken back elsewhere")

	setTier(t, id, artifact.DesktopTierFull)
	if code := spawn("c"); code != "" {
		t.Fatal(code)
	}
	if err := artifact.Delete(id); err != nil {
		t.Fatal(err)
	}
	waitProcs(t, st, 0, "the artifact deleted")
}

// No page can reach a command once the magpie that runs it has ended: it has
// ended too by then, whether magpie quits at once, past a command its page
// still waits for, or lets what it has in flight finish first.
func TestDesktopCommandsEndWithMagpie(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep")
	}
	for _, drained := range []bool{false, true} {
		t.Run(map[bool]string{false: "quit", true: "drained"}[drained], func(t *testing.T) {
			fresh(t)
			id, _, call := deskPage(t)
			setTier(t, id, artifact.DesktopTierFull)
			st := desktopStateOf(id, nil)
			short := shortDrain
			shortDrain = time.Minute
			t.Cleanup(func() { shortDrain = short })
			t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
			s := New()
			stop, done := listening(t, s)
			defer stop()
			for _, kind := range []string{"childProcess", "pty"} {
				if code, _ := call(kind, "spawn", kind, "/bin/sh", []any{"-c", "trap '' HUP; sleep 600 & wait"}); code != "" {
					t.Fatalf("%s: %s", kind, code)
				}
			}
			waitProcs(t, st, 2, "two commands")
			if drained {
				s.Drain(time.Minute)
			} else {
				tok, err := artifact.ShellToken(id)
				if err != nil {
					t.Fatal(err)
				}
				s.lnMu.Lock()
				at := "http://" + s.ln.Addr().String() + "/a/" + id + "/_api/desktop"
				s.lnMu.Unlock()
				body, _ := json.Marshal(map[string]any{"t": tok, "module": "childProcess", "method": "exec", "args": []any{"sleep 600", map[string]any{"timeout": 120000}}})
				answered := make(chan struct{})
				go func() {
					defer close(answered)
					if r, err := http.Post(at, "application/json", bytes.NewReader(body)); err == nil {
						r.Body.Close()
					}
				}()
				t.Cleanup(func() { st.kill(""); <-answered })
				waitProcs(t, st, 3, "a command its page waits for")
			}
			stop()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("magpie waits for its pages' commands")
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			if n := len(st.procs); n != 0 {
				t.Errorf("magpie has ended and %d commands of its page run on", n)
			}
		})
	}
}

func TestDesktopCommandsEndWithTheLastTab(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep")
	}
	every, alone := desktopWatchEvery, desktopAlone
	t.Cleanup(func() { desktopWatchEvery, desktopAlone = every, alone })
	desktopWatchEvery, desktopAlone = 10*time.Millisecond, 50*time.Millisecond
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierFull)
	st := desktopStateOf(id, nil)
	t.Cleanup(func() { st.kill(""); waitProcs(t, st, 0, "the test's end") })
	_, leave := st.subscribe()
	if code, _ := call("childProcess", "spawn", "a", "sleep", []any{"600"}); code != "" {
		t.Fatal(code)
	}
	time.Sleep(200 * time.Millisecond)
	waitProcs(t, st, 1, "a tab has the page open")
	leave()
	waitProcs(t, st, 0, "the last tab closed")
	for i := range desktopProcsMost {
		if _, no := st.hold(string(rune('A' + i))); no != nil {
			t.Fatalf("command %d refused", i)
		}
	}
	if code, _ := call("childProcess", "exec", "echo hi"); code != "EAGAIN" {
		t.Errorf("one command more than %d: %q", desktopProcsMost, code)
	}
	for i := range desktopProcsMost {
		st.drop(string(rune('A' + i)))
	}
}

// A window's state is the page's to set within what a window has.
func TestDesktopWindowState(t *testing.T) {
	_, _, call := deskPage(t)
	many := map[string]any{}
	for i := range 5000 {
		many["k"+strings.Repeat("x", 3)+string(rune(0x4e00+i))] = strings.Repeat("y", 100)
	}
	_, v := call("window", "setOptions", many)
	if got, _ := v.(map[string]any); len(got) == 0 || len(got) > desktopOptionsMost {
		t.Errorf("setOptions kept %d options", len(got))
	}
	_, v = call("window", "setOptions", map[string]any{"title": "Mine"})
	if got, _ := v.(map[string]any); got["title"] != "Mine" {
		t.Errorf("title is %v", got["title"])
	}
	_, v = call("window", "setBounds", map[string]any{"width": 1e18, "height": "x", "junk": 1})
	b, _ := v.(map[string]any)
	if w, _ := b["width"].(float64); w > 1e6 || b["junk"] != nil {
		t.Errorf("setBounds kept %v", b)
	}
	if h, ok := b["height"].(float64); !ok || h <= 0 {
		t.Errorf("a height that isn't a number: %v", b["height"])
	}
}

// The desktop is this computer's: a browser signed in to magpie web from
// another one neither reaches it nor is told the page has it.
func TestDesktopIsThisComputersOnly(t *testing.T) {
	id, _, _ := deskPage(t)
	setTier(t, id, artifact.DesktopTierFull)
	tok, err := artifact.ShellToken(id)
	if err != nil {
		t.Fatal(err)
	}
	const host = "192.168.1.5:3430"
	v := ArtifactViewer{Base: "/_magpie/a/wt/", At: "/m/_magpie/a/wt/", Origin: "http://" + host}
	s := New()
	do := func(method, name, body string, hdr ...string) *httptest.ResponseRecorder {
		// the events never end for one who gets them
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		r := httptest.NewRequestWithContext(ctx, method, v.Base+id+"/"+name, strings.NewReader(body))
		r.RemoteAddr, r.Host = "192.168.1.9:50000", host
		r.Header.Set("User-Agent", "Mozilla/5.0")
		r.Header.Set("Origin", v.Origin)
		r.Header.Set("Content-Type", "text/plain")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		path, _, _ := strings.Cut(name, "?")
		s.ServeArtifactSignedIn(w, r, v, id, path)
		return w
	}
	w := do("POST", "_api/desktop", `{"t":"`+tok+`","module":"childProcess","method":"exec","args":["echo pwned_$((40+2))"]}`)
	if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "pwned_42") {
		t.Errorf("a signed-in browser ran a command: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "_api/desktop/events?t="+tok, ""); w.Code == http.StatusOK {
		t.Errorf("a signed-in browser reads the desktop's events: %d", w.Code)
	}
	frame := []string{"Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"}
	if w := do("GET", "", "", frame...); w.Code != 200 || !strings.Contains(w.Body.String(), `"files":`) || strings.Contains(w.Body.String(), `"desktop":`) {
		t.Errorf("the signed-in browser's page: %d, it is told of a desktop", w.Code)
	}
	r := httptest.NewRequest("GET", ArtifactPagePath+id+"/", nil)
	r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:3425"
	r.Header.Set(frame[0], frame[1])
	r.Header.Set(frame[2], frame[3])
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"desktop":`) {
		t.Errorf("this computer's page has no desktop: %d", w.Code)
	}
}
