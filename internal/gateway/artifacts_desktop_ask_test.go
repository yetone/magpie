package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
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
