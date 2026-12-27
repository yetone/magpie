package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// heldWindow keeps what it was told of a question.
type heldWindow struct {
	stubDesktopWindow
	mu    sync.Mutex
	holds []bool
}

func (w *heldWindow) Hold(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.holds = append(w.holds, on)
}

func (w *heldWindow) said() []bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.holds)
}

func deskPost(t *testing.T, h http.Handler, id string, body map[string]any) (code string, val any) {
	t.Helper()
	tok, err := artifact.ShellToken(id)
	if err != nil {
		t.Fatal(err)
	}
	body["t"] = tok
	var out struct {
		OK    bool `json:"ok"`
		Value any  `json:"value"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	rr := postLocalJSON(t, h, "/a/"+id+"/_api/desktop", body)
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if out.OK != (rr.Code == http.StatusOK && out.Error.Code == "") {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	return out.Error.Code, out.Value
}

// askDesktop puts a question up in id's shell; it is over with the test.
func askDesktop(t *testing.T, h http.Handler, id string) string {
	t.Helper()
	code, v := deskPost(t, h, id, map[string]any{"ask": "on"})
	ask, _ := v.(string)
	if code != "" || ask == "" {
		t.Fatalf("ask: %q %v", code, v)
	}
	t.Cleanup(func() { endDesktopAsk(ask) })
	return ask
}

// askedDesktop is one that has been up long enough to be answered.
func askedDesktop(t *testing.T, h http.Handler, id string) string {
	t.Helper()
	ask := askDesktop(t, h, id)
	time.Sleep(desktopAskArm + 10*time.Millisecond)
	return ask
}

// More access is given in answer to a question of that artifact's shell which
// is up, and has been for as long as a click needs to be meant for it.
func TestDesktopMoreAccessAnswersAQuestion(t *testing.T) {
	id, _, _ := deskPage(t)
	h := New().Handler()
	other, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Other</title><p>x")})
	if err != nil {
		t.Fatal(err)
	}
	up := func(ask string) string {
		code, _ := deskPost(t, h, id, map[string]any{"tier": "full", "id": ask})
		return code
	}
	theirs := askedDesktop(t, h, other.ID)
	over := askedDesktop(t, h, id)
	if code, v := deskPost(t, h, id, map[string]any{"ask": "off", "id": over}); code != "" || v != true {
		t.Fatalf("off: %q %v", code, v)
	}
	for what, ask := range map[string]string{"no question": "", "an unknown one": "x", "another artifact's": theirs, "one that is over": over} {
		if code := up(ask); code != "EPERM" {
			t.Errorf("Full in answer to %s: %q", what, code)
		}
	}
	ask := askDesktop(t, h, id)
	if code := up(ask); code != "EPERM" {
		t.Errorf("Full in answer to a question that just came up: %q", code)
	}
	if tier, _ := artifact.GetDesktopTier(id); tier != artifact.DesktopTierDefault {
		t.Fatalf("the tier is %q", tier)
	}
	time.Sleep(desktopAskArm + 10*time.Millisecond)
	if code := up(ask); code != "" {
		t.Errorf("Full in answer to its question: %q", code)
	}
	// less access is anyone's of the shell's to give back
	if code, _ := deskPost(t, h, id, map[string]any{"tier": "default"}); code != "" {
		t.Errorf("Default without a question: %q", code)
	}
	if code, _ := deskPost(t, h, id, map[string]any{"ask": "on", "module": "os", "method": "platform"}); code != "EINVAL" {
		t.Errorf("ask with a call: %q", code)
	}
}

// While any shell asks the viewer something, no artifact's window is
// see-through or on top of the question, and none is moved under a click.
func TestDesktopWindowsAreHeldUnderAQuestion(t *testing.T) {
	id, _, call := deskPage(t)
	h := New().Handler()
	other, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Other</title><p>x")})
	if err != nil {
		t.Fatal(err)
	}
	win := &heldWindow{}
	was := desktopWindowOpener.Load()
	t.Cleanup(func() { desktopWindowOpener.Store(was) })
	SetDesktopWindowOpener(func(string, string, string, int, int) (DesktopWindowController, error) {
		return win, nil
	})
	st := desktopStateOf(id, nil)
	st.mu.Lock()
	st.ctrl = win
	st.mu.Unlock()

	first := askDesktop(t, h, other.ID)
	if got := win.said(); !slices.Equal(got, []bool{true}) {
		t.Fatalf("a question in another artifact's shell: Hold %v", got)
	}
	for _, c := range [][]any{{"window", "setBounds", map[string]any{"x": 1}}, {"window", "place", "center"}, {"window", "show"}, {"window", "hide"}, {"window", "print"}, {"Menu", "popup", "m", []any{}}} {
		if code, _ := call(c[0].(string), c[1].(string), c[2:]...); code != "EBUSY" {
			t.Errorf("%v.%v under a question: %q", c[0], c[1], code)
		}
	}
	// its window, opened in answer to the question that is up
	fresh := &heldWindow{}
	win, was2 := fresh, win
	if code, _ := call("install", "request"); code != "" {
		t.Fatalf("install under its question: %q", code)
	}
	if got := fresh.said(); !slices.Equal(got, []bool{true}) {
		t.Errorf("a window opened under a question: Hold %v", got)
	}
	if got := was2.said(); len(got) != 1 {
		t.Errorf("the window it replaced: Hold %v", got)
	}

	second := askDesktop(t, h, id)
	deskPost(t, h, other.ID, map[string]any{"ask": "off", "id": first})
	if got := fresh.said(); !slices.Equal(got, []bool{true}) {
		t.Errorf("one of two questions over: Hold %v", got)
	}
	// another artifact's word ends no question
	if code, v := deskPost(t, h, other.ID, map[string]any{"ask": "off", "id": second}); code != "" || v != false {
		t.Errorf("another's question ended: %q %v", code, v)
	}
	if !desktopAsked() {
		t.Error("another artifact's shell ended the question")
	}
	deskPost(t, h, id, map[string]any{"ask": "off", "id": second})
	if got := fresh.said(); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("no question left: Hold %v", got)
	}
	if code, _ := call("window", "setBounds", map[string]any{"x": 1}); code != "" {
		t.Errorf("setBounds after the question: %q", code)
	}
}

// A shell that is gone holds the windows no longer than desktopAskLasts, and
// one that says it is there for as long as it does.
func TestDesktopQuestionOfAGoneShellEnds(t *testing.T) {
	id, _, _ := deskPage(t)
	h := New().Handler()
	was := desktopAskLasts
	t.Cleanup(func() { desktopAskLasts = was })
	desktopAskLasts = time.Hour
	ask := askDesktop(t, h, id)
	desktopAskLasts = 20 * time.Millisecond
	if code, v := deskPost(t, h, id, map[string]any{"ask": "keep", "id": ask}); code != "" || v != true {
		t.Fatalf("keep: %q %v", code, v)
	}
	for end := time.Now().Add(30 * time.Second); desktopAsked(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the question is still up")
		}
	}
	if code, v := deskPost(t, h, id, map[string]any{"ask": "keep", "id": ask}); code != "" || v != false {
		t.Errorf("keep of one that is over: %q %v", code, v)
	}
}

// A window is never so small that a question of its shell's doesn't show.
func TestDesktopWindowFitsAQuestion(t *testing.T) {
	_, _, call := deskPage(t)
	_, v := call("window", "setOptions", map[string]any{"width": 1, "height": 1, "minWidth": 0, "minHeight": 0, "maxWidth": 40, "maxHeight": 40})
	got, _ := v.(map[string]any)
	for k, least := range map[string]float64{"width": 360, "height": 280, "minWidth": 360, "minHeight": 280, "maxWidth": 360, "maxHeight": 280} {
		if n, _ := got[k].(float64); n != least {
			t.Errorf("%s is %v, not %v", k, got[k], least)
		}
	}
	_, v = call("window", "setOptions", map[string]any{"maxWidth": 0})
	if got, _ := v.(map[string]any); got["maxWidth"] != 0.0 {
		t.Errorf("no most width became %v", got["maxWidth"])
	}
	_, v = call("window", "setBounds", map[string]any{"width": 1, "height": 1})
	if b, _ := v.(map[string]any); b["width"] != 360.0 || b["height"] != 280.0 {
		t.Errorf("setBounds kept %v", b)
	}
}

// fakeDialogs has the system's dialogs be goos's, answered by run and never
// shown. Only the programs named in tools are found.
func fakeDialogs(t *testing.T, goos string, run func(*exec.Cmd) ([]byte, error), tools ...string) {
	t.Helper()
	wasOS, wasRun := desktopDialogOS, runDesktopDialogCmd
	t.Cleanup(func() { desktopDialogOS, runDesktopDialogCmd = wasOS, wasRun })
	desktopDialogOS, runDesktopDialogCmd = goos, run
	bin := t.TempDir()
	for _, name := range tools {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

// A dialog is asked of the system's own program, and on a Linux with none the
// page hears that there is none, not that the viewer canceled.
func TestDesktopDialogPrograms(t *testing.T) {
	id, _, call := deskPage(t)
	if err := artifact.SetDesktopTier(id, artifact.DesktopTierApp); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goos  string
		tools []string
		runs  string
		code  string
	}{
		{"darwin", nil, "osascript", ""},
		{"windows", nil, "powershell", ""},
		{"linux", []string{"zenity", "kdialog"}, "zenity", ""},
		{"linux", []string{"kdialog"}, "kdialog", ""},
		{"linux", nil, "", "ENOSYS"},
	} {
		for _, m := range []string{"showOpenDialog", "showSaveDialog"} {
			t.Run(strings.Join(append([]string{m, tc.goos}, tc.tools...), " "), func(t *testing.T) {
				ran := ""
				fakeDialogs(t, tc.goos, func(cmd *exec.Cmd) ([]byte, error) {
					ran = strings.TrimSuffix(filepath.Base(cmd.Args[0]), ".exe")
					return []byte("/tmp/picked.txt\n"), nil
				}, tc.tools...)
				code, v := call("dialog", m, map[string]any{"title": "Pick"})
				if code != tc.code || ran != tc.runs {
					t.Fatalf("ran %q: %q %v", ran, code, v)
				}
				if got, _ := v.(map[string]any); code == "" && got["canceled"] != false {
					t.Errorf("picked: %v", v)
				}
			})
		}
	}
}

// One dialog is open at a time, any page's, none while the viewer is asked
// something, and a question that comes up while one is open closes it: the
// second click of a double click on it would answer the question.
func TestDesktopDialogsLeaveAQuestionAlone(t *testing.T) {
	id, _, call := deskPage(t)
	if err := artifact.SetDesktopTier(id, artifact.DesktopTierApp); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	opened, gone := make(chan struct{}, 8), make(chan struct{})
	fakeDialogs(t, "linux", func(*exec.Cmd) ([]byte, error) {
		opened <- struct{}{}
		<-gone // it leaves the screen a while after it is told to
		return nil, errors.New("canceled")
	}, "zenity")
	type answer struct {
		code string
		val  any
	}
	first := make(chan answer, 1)
	go func() {
		code, v := call("dialog", "showOpenDialog", map[string]any{})
		first <- answer{code, v}
	}()
	<-opened
	for _, m := range []string{"showOpenDialog", "showSaveDialog"} {
		if code, _ := call("dialog", m, map[string]any{}); code != "EBUSY" {
			t.Fatalf("%s while a dialog is open: %q", m, code)
		}
	}
	asked := make(chan string, 1)
	go func() {
		_, v := deskPost(t, h, id, map[string]any{"ask": "on"})
		ask, _ := v.(string)
		asked <- ask
	}()
	for end := time.Now().Add(30 * time.Second); !desktopAsked(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no question came up")
		}
	}
	select {
	case <-asked:
		t.Fatal("a question may be answered while a dialog lies over it")
	case <-time.After(100 * time.Millisecond):
	}
	close(gone)
	ask := <-asked
	t.Cleanup(func() { endDesktopAsk(ask) })
	if a := <-first; a.code != "" {
		t.Fatalf("the dialog that was closed: %+v", a)
	}
	if code, _ := call("dialog", "showOpenDialog", map[string]any{}); code != "EBUSY" {
		t.Fatalf("a dialog over a question: %q", code)
	}
	endDesktopAsk(ask)
	if code, _ := call("dialog", "showSaveDialog", map[string]any{}); code != "" {
		t.Fatalf("a dialog after the question: %q", code)
	}
}

// The dialog's program ends when a question comes up, not in its own time.
func TestDesktopQuestionEndsTheDialogsProgram(t *testing.T) {
	ctx, done, busy := openDesktopDialog(t.Context())
	if busy != "" {
		t.Fatal(busy)
	}
	go func() {
		<-ctx.Done()
		done()
	}()
	closeDesktopDialog()
	if ctx.Err() == nil {
		t.Fatal("the dialog goes on")
	}
	if _, done, busy = openDesktopDialog(t.Context()); busy != "" {
		t.Fatalf("no other dialog after it: %s", busy)
	}
	done()
}

// kdialog takes the folder a dialog starts in by its place, where a page's
// path that starts with a dash is an option. It and zenity read a path that
// isn't from the root as an address too, and go to it as they open.
func TestLinuxDialogPathIsAPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it runs no file of these names")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, prog := range []string{"kdialog", "zenity"} {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, prog), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		none := home
		if prog == "zenity" {
			none = "" // asked for none, it is given none
		}
		for in, want := range map[string]string{
			"":                          none,
			"/srv/a b.txt":              "/srv/a b.txt",
			"notes.txt":                 home + "/notes.txt",
			"~/notes.txt":               home + "/notes.txt",
			"--help":                    home + "/--help",
			"smb://evil.example/share/": home + "/smb:/evil.example/share",
			"evil.example/x":            home + "/evil.example/x",
		} {
			open, err := desktopOpenDialogCommand(t.Context(), "linux", "T", in, false, false)
			if err != nil {
				t.Fatal(err)
			}
			save, err := desktopSaveDialogCommand(t.Context(), "linux", "T", in)
			if err != nil {
				t.Fatal(err)
			}
			for _, cmd := range []*exec.Cmd{open, save} {
				got := ""
				for _, a := range cmd.Args[1:] {
					if p, ok := strings.CutPrefix(a, "--filename="); ok || strings.HasPrefix(a, "/") {
						got = p
					}
				}
				if got != want || in != "" && slices.Contains(cmd.Args, in) != (in == want && prog == "kdialog") {
					t.Errorf("%s starts at %q for %q, want %q: %q", prog, got, in, want, cmd.Args)
				}
			}
		}
	}
}

// Windows signs the user in to the computer a file dialog starts on, as it
// opens and with nobody having picked a thing: a page's start on a stranger's
// is left out, however it is written.
func TestWindowsDialogStartsOnNoStrangersComputer(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\me\Documents`:       `C:\Users\me\Documents`,
		`c:/work/report.pdf`:          `c:/work/report.pdf`,
		`report.pdf`:                  `report.pdf`,
		`\\wsl.localhost\Ubuntu\home`: `\\wsl.localhost\Ubuntu\home`,
		`\\nas\photos`:                `\\nas\photos`,
		``:                            ``,

		`\\evil.example\share`:                      ``,
		`//evil.example/share/x`:                    ``,
		"\x00\\\\evil.example\\share":               ``,
		`  \\evil.example\share`:                    ``,
		`\\evil.example@SSL@443\x`:                  ``,
		`\\?\UNC\evil.example\share`:                ``,
		`\\.\pipe\x`:                                ``,
		`file://evil.example/share`:                 ``,
		`file:\\evil.example\share`:                 ``,
		`http://evil.example/`:                      ``,
		`search-ms:crumb=location:\\evil.example\s`: ``,
		`::{20D04FE0-3AEA-1069-A2D8-08002B30309D}`:  ``,
		`"\\evil.example\share\x"`:                  ``,
		`x" "\\evil.example\share\x`:                ``,
	} {
		open, err := desktopOpenDialogCommand(t.Context(), "windows", "T", in, false, false)
		if err != nil {
			t.Fatal(err)
		}
		folder, err := desktopOpenDialogCommand(t.Context(), "windows", "T", in, false, true)
		if err != nil {
			t.Fatal(err)
		}
		save, err := desktopSaveDialogCommand(t.Context(), "windows", "T", in)
		if err != nil {
			t.Fatal(err)
		}
		for i, cmd := range []*exec.Cmd{open, folder, save} {
			if !slices.Contains(cmd.Env, dialogDefaultEnv+"="+want) {
				got := slices.DeleteFunc(slices.Clone(cmd.Env), func(e string) bool { return !strings.HasPrefix(e, dialogDefaultEnv+"=") })
				t.Errorf("dialog %d for %q starts at %q, want %q", i, in, got, want)
			}
		}
	}
}
