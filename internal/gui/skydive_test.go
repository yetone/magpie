package gui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/skydive/memory"
	"github.com/yetone/magpie/internal/skydive/turn"
)

// skyHost is an app with a Skydive window, which keeps what was asked of it.
type skyHost struct {
	Windows
	mu     sync.Mutex
	log    []string
	held   string // a shortcut another app has
	folder string
}

func (h *skyHost) did(s string) { h.mu.Lock(); defer h.mu.Unlock(); h.log = append(h.log, s) }
func (h *skyHost) take() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := strings.Join(h.log, " ")
	h.log = nil
	return s
}
func (h *skyHost) ShowSkydive()                        { h.did("show") }
func (h *skyHost) HideSkydive()                        { h.did("hide") }
func (h *skyHost) FitSkydive(n int)                    { h.did(fmt.Sprint("fit", n)) }
func (h *skyHost) ShowMain(view string)                { h.did("main:" + view) }
func (h *skyHost) OpenURL(u string) error              { h.did("open:" + u); return nil }
func (h *skyHost) YieldSkydive()                       { h.did("yield") }
func (h *skyHost) ChooseFolder(string) (string, error) { return h.folder, nil }
func (h *skyHost) BindSkydive(s string) error {
	h.did("bind:" + s)
	if s != "" && s == h.held {
		return errPanelKeyTaken
	}
	return nil
}

// skyTab is the app's page served to a browser.
type skyTab struct{ *skyHost }

func (skyTab) browserTab() {}

// skyEngine plays the engine's process: it keeps its orders and says what
// the test has it say.
type skyEngine struct {
	mu     sync.Mutex
	orders []skydive.Order
	say    *json.Encoder
	runs   int
	ends   int
}

func (e *skyEngine) client() *skydive.Client {
	return &skydive.Client{Spawn: func() (skydive.Process, error) {
		or, ow := io.Pipe()
		nr, nw := io.Pipe()
		done := make(chan struct{})
		e.mu.Lock()
		e.say, e.runs = json.NewEncoder(nw), e.runs+1
		e.mu.Unlock()
		go func() {
			defer close(done)
			defer nw.Close()
			dec := json.NewDecoder(or)
			asked := false
			for {
				var o skydive.Order
				if dec.Decode(&o) != nil {
					break
				}
				e.mu.Lock()
				e.orders = append(e.orders, o)
				e.mu.Unlock()
				switch {
				case o.Do == "start":
					asked = true
				case o.Do == "end" && asked:
					asked = false
					e.note(skydive.Note{Note: "state", State: skydive.Ended, Reason: o.Reason})
				case o.Do == "end": // as the engine says of one connected ahead
					e.note(skydive.Note{Note: "ahead", Reason: o.Reason})
				}
			}
			e.mu.Lock()
			e.ends++
			e.mu.Unlock()
		}()
		return skydive.Process{In: ow, Out: nr, Wait: func() error { <-done; return nil }}, nil
	}}
}

func (e *skyEngine) note(n skydive.Note) {
	e.mu.Lock()
	say := e.say
	e.mu.Unlock()
	_ = say.Encode(n)
}

func (e *skyEngine) done() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, o := range e.orders {
		s := o.Do
		if o.Text != "" {
			s += ":" + o.Text
		}
		if o.On {
			s += "+"
		}
		if o.Speed != "" {
			s += ":" + string(o.Speed)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func (e *skyEngine) config() skydive.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.orders) - 1; i >= 0; i-- {
		if e.orders[i].Config != nil {
			return *e.orders[i].Config
		}
	}
	return skydive.Config{}
}

type sky struct {
	*testing.T
	desk *skydiveDesk
	host *skyHost
	eng  *skyEngine
	srv  http.Handler
}

func newSky(t *testing.T) *sky {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := &sky{T: t, host: &skyHost{}, eng: &skyEngine{}}
	s.desk = newSkydiveDesk(true, s.eng.client)
	s.desk.back = func() error { t.Error("the permissions magpie has were taken back"); return nil }
	mux := http.NewServeMux()
	s.desk.routes(mux, s.host)
	s.srv = ownWindow(mux)
	t.Cleanup(func() {
		s.desk.close()
		s.until("the engine gone", func() bool { s.eng.mu.Lock(); defer s.eng.mu.Unlock(); return s.eng.ends == s.eng.runs })
	})
	return s
}

func (s *sky) until(what string, ok func() bool) {
	s.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			s.Fatalf("no %s; the engine was told %s", what, s.eng.done())
		}
	}
}

func (s *sky) orders(want string) {
	s.Helper()
	s.until("orders "+want, func() bool { return s.eng.done() == want })
}

func skyRequest(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "wails.localhost"
	r.Header.Set(skydiveHeader, "1")
	return r
}

func (s *sky) ask(path, body string) (skydiveJSON, string) {
	s.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	w := httptest.NewRecorder()
	s.srv.ServeHTTP(w, skyRequest(method, path, body))
	var out struct {
		skydiveJSON
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		s.Fatalf("%s: %s", path, w.Body)
	}
	return out.skydiveJSON, out.Error
}

func (s *sky) ok(path, body string) skydiveJSON {
	s.Helper()
	st, err := s.ask(path, body)
	if err != "" {
		s.Fatalf("%s %s: %s", path, body, err)
	}
	return st
}

// Whoever these routes answer has the model use this Mac: only the app's own
// window, not a browser on this computer or another, nor another origin's
// page in one of the app's windows.
func TestSkydiveOnlyInItsWindow(t *testing.T) {
	s := newSky(t)
	s.ok("/api/skydive/on", `{"on":true}`)
	web := http.NewServeMux()
	s.desk.routes(web, skyTab{s.host})
	noWindow := http.NewServeMux()
	s.desk.routes(noWindow, nil)
	elsewhere := newSkydiveDesk(false, s.eng.client)
	noEngine := http.NewServeMux()
	elsewhere.routes(noEngine, s.host)
	bare := http.NewServeMux()
	s.desk.routes(bare, s.host)
	with := func(k, v string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(k, v) }
	}
	for name, c := range map[string]struct {
		srv    http.Handler
		change func(*http.Request)
	}{
		"a browser's page":             {ownWindow(web), nil},
		"over the network":             {bare, nil},
		"no window":                    {ownWindow(noWindow), nil},
		"no engine in this build":      {ownWindow(noEngine), nil},
		"another origin":               {s.srv, with("Origin", "https://evil.example")},
		"a sandboxed frame":            {s.srv, with("Origin", "null")},
		"a page that sends no header":  {s.srv, func(r *http.Request) { r.Header.Del(skydiveHeader) }},
		"a header naming the window's": {bare, with("Origin", "wails://wails.localhost")},
	} {
		s.host.take()
		for _, req := range [][3]string{{"POST", "/api/skydive/do", `{"do":"text","text":"hi"}`}, {"POST", "/api/skydive/do", `{"do":"giveback"}`}, {"POST", "/api/skydive/on", `{"on":false}`},
			{"POST", "/api/skydive/prefs", `{"speed":"fast"}`}, {"POST", "/api/skydive/forget", `{}`}, {"POST", "/api/skydive/diagnostics", `{}`}, {"GET", "/api/skydive", ""},
			{"GET", "/api/skydive/models", ""}, {"GET", "/api/skydive/typed", ""}} {
			r := skyRequest(req[0], req[1], req[2])
			if c.change != nil {
				c.change(r)
			}
			w := httptest.NewRecorder()
			c.srv.ServeHTTP(w, r)
			if req[1] != "/api/skydive" && w.Code != http.StatusBadRequest {
				t.Errorf("%s: %s answered %d %s", name, req[1], w.Code, w.Body)
			}
			if req[1] == "/api/skydive" && strings.TrimSpace(w.Body.String()) != `{"available":false,"on":false,"shown":false,"shortcut":""}` {
				t.Errorf("%s: told %s", name, w.Body)
			}
		}
		if got := s.host.take(); got != "" {
			t.Errorf("%s: did %s", name, got)
		}
	}
	if st := settings.Load(); !st.Skydive || st.SkydivePrefs != (settings.SkydivePrefs{KnowsAll: true}) || s.eng.done() != "" {
		t.Errorf("changed: on %v, %+v, engine told %s", st.Skydive, st.SkydivePrefs, s.eng.done())
	}
	// and the window itself is answered, whichever way it says its origin
	r := skyRequest("GET", "/api/skydive", "")
	r.Header.Set("Origin", windowOriginOf(t))
	w := httptest.NewRecorder()
	s.srv.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"available":true`) {
		t.Errorf("its own window is told %s", w.Body)
	}
}

func windowOriginOf(t *testing.T) (at string) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "wails.localhost"
	ownWindow(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { at = windowOrigin(r).String() })).ServeHTTP(httptest.NewRecorder(), r)
	return at
}

// The first words start a session with the user's choices; the next go to
// the same one. The keyboard goes back to the app the user was in.
func TestSkydiveTyped(t *testing.T) {
	s := newSky(t)
	if _, err := s.ask("/api/skydive/do", `{"do":"text","text":"hi"}`); err != errSkydiveOff.Error() {
		t.Fatalf("off, it said %q", err)
	}
	s.ok("/api/skydive/on", `{"on":true}`)
	s.ok("/api/skydive/prefs", `{"model":"fastest","speed":"deliberate","display":7,"instructions":" Be brief. ","folder":"/tmp/x"}`)
	s.desk.window([]uint32{42}, nil, true, true)
	s.host.take()
	s.ok("/api/skydive/do", `{"do":"text","text":"  "}`)
	s.ok("/api/skydive/do", `{"do":"stop"}`)
	if s.eng.runs != 0 {
		t.Error("an engine for nothing said")
	}
	if st := s.ok("/api/skydive/do", `{"do":"text","text":" Open Notes "}`); st.View.State != skydive.Connecting {
		t.Errorf("state %s", st.View.State)
	}
	s.ok("/api/skydive/do", `{"do":"text","text":"and write"}`)
	s.orders("start composer+ text:Open Notes text:and write")
	if got := s.host.take(); got != "yield yield" {
		t.Errorf("the host did %q", got)
	}
	want := skydive.Config{Model: skydive.ModelFastest, Speed: skydive.Deliberate, Display: 7, Instructions: "Be brief.", Folder: "/tmp/x", Composer: []uint32{42}}
	if got := s.eng.config(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("started with %+v", got)
	}
	// changed while it is on
	s.ok("/api/skydive/prefs", `{"speed":"fast"}`)
	s.ok("/api/skydive/prefs", `{"display":0,"instructions":"Other"}`)
	s.orders("start composer+ text:Open Notes text:and write speed:fast display")
	s.ok("/api/skydive/on", `{"on":false}`)
	s.until("an end", func() bool { return s.ok("/api/skydive", "").View.State == skydive.Ended })
	if got := s.host.take(); got != "bind: hide" {
		t.Errorf("turned off, the host did %q", got)
	}
	s.until("the process gone", func() bool { s.eng.mu.Lock(); defer s.eng.mu.Unlock(); return s.eng.ends == 1 })
}

func TestSkydiveSpoken(t *testing.T) {
	s := newSky(t)
	s.ok("/api/skydive/on", `{"on":true}`)
	s.ok("/api/skydive/do", `{"do":"voice"}`) // off, with nothing on
	s.host.take()
	s.ok("/api/skydive/do", `{"do":"voice","on":true}`)
	s.orders("start composer")
	if !s.eng.config().Voice {
		t.Error("it doesn't listen")
	}
	s.ok("/api/skydive/do", `{"do":"mute","on":true}`)
	s.ok("/api/skydive/do", `{"do":"approve"}`)
	s.orders("start composer mute+ approve")
	if got := s.host.take(); got != "yield yield yield" {
		t.Errorf("the model can't type: the host did %q", got)
	}
	// not from under words half written, nor after a stop
	s.ok("/api/skydive/do", `{"do":"mute","stay":true}`)
	s.ok("/api/skydive/do", `{"do":"stop"}`)
	if got := s.host.take(); got != "" {
		t.Errorf("the keyboard left the window: %q", got)
	}
	if _, err := s.ask("/api/skydive/do", `{"do":"answer"}`); err == "" {
		t.Error("a page answers for the gateway")
	}
}

// The window lets the pointer through as the engine asks.
func TestSkydiveThrough(t *testing.T) {
	told, was := make(chan bool, 2), skydiveThrough
	t.Cleanup(func() { skydiveThrough = was })
	skydiveThrough = func(on bool) { told <- on }
	s := newSky(t)
	if err := s.desk.session().Do(skydive.Order{Do: "start", Config: &skydive.Config{}}); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		s.eng.note(skydive.Note{Note: "through", On: on})
		select {
		case got := <-told:
			if got != on {
				t.Errorf("told %v, not %v", got, on)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the window wasn't told")
		}
	}
}

// The window is told how loud the user is heard.
func TestSkydiveLoud(t *testing.T) {
	told, was := make(chan float64, 2), skydiveLoud
	t.Cleanup(func() { skydiveLoud = was })
	skydiveLoud = func(level float64) { told <- level }
	s := newSky(t)
	if err := s.desk.session().Do(skydive.Order{Do: "start", Config: &skydive.Config{}}); err != nil {
		t.Fatal(err)
	}
	for _, level := range []float64{.45, 0} {
		s.eng.note(skydive.Note{Note: "loud", Level: level})
		select {
		case got := <-told:
			if got != level {
				t.Errorf("told %v, not %v", got, level)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the window wasn't told")
		}
	}
}

// The usual shortcut steps aside for the system's own; one another app has is
// refused with the one before still bound, and never saved.
func TestSkydiveShortcut(t *testing.T) {
	s := newSky(t)
	held := skydiveKeyHeld
	t.Cleanup(func() { skydiveKeyHeld = held })
	if st := s.ok("/api/skydive/on", `{"on":true}`); st.Shortcut != "Ctrl+Space" {
		t.Errorf("bound %q", st.Shortcut)
	}
	skydiveKeyHeld = func(k string) bool { return k == "Ctrl+Space" }
	if st := s.ok("/api/skydive/on", `{"on":true}`); st.Shortcut != "Ctrl+Shift+Space" {
		t.Errorf("bound %q over the system's", st.Shortcut)
	}
	if st := s.ok("/api/skydive/prefs", `{"shortcut":"ctrl+shift+k"}`); st.Shortcut != "Ctrl+Shift+K" || st.Prefs.Shortcut != "Ctrl+Shift+K" {
		t.Errorf("bound %q", st.Shortcut)
	}
	s.host.held = "Ctrl+Shift+J"
	for _, bad := range []string{"ctrl+shift+j", "k", "Hyper+Q"} {
		if _, err := s.ask("/api/skydive/prefs", `{"shortcut":"`+bad+`"}`); err == "" {
			t.Errorf("took %q", bad)
		}
	}
	if st := s.ok("/api/skydive", ""); st.Shortcut != "Ctrl+Shift+K" || st.Prefs.Shortcut != "Ctrl+Shift+K" || st.Taken != "" {
		t.Errorf("left with %+v", st)
	}
	if st := s.ok("/api/skydive/prefs", `{"shortcut":"none"}`); st.Shortcut != "" || st.Prefs.Shortcut != "none" {
		t.Errorf("none is %q", st.Shortcut)
	}
	// one another app took meanwhile is said
	p := settings.Load().SkydivePrefs
	p.Shortcut = s.host.held
	if err := errors.Join(settings.SetSkydivePrefs(p), s.desk.bind(s.host, p)); err == nil {
		t.Fatal("bound it")
	}
	if st := s.ok("/api/skydive", ""); st.Shortcut != "" || st.Taken != s.host.held {
		t.Errorf("said %+v", st)
	}
}

// skyAccounts signs two ChatGPT accounts in: a@example.com, called Work, and
// b@example.com.
func skyAccounts(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	auth := func(user, plan string) map[string]any {
		return map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{"account_id": "acct-" + plan, "refresh_token": "r-" + plan,
			"access_token": skyJWT(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
			"id_token":     skyJWT(map[string]any{"email": user, "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": plan}})}}
	}
	saved, _ := json.Marshal([]map[string]any{
		{"agent": "codex", "user": "a@example.com", "on": true, "seen": time.Now(), "plan": "pro", "auth": auth("a@example.com", "pro")},
		{"agent": "codex", "user": "b@example.com", "on": false, "seen": time.Now(), "plan": "plus", "auth": auth("b@example.com", "plus")},
	})
	if err := errors.Join(os.MkdirAll(filepath.Dir(provider.Path()), 0o700), os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), saved, 0o600),
		provider.SetAccountName("codex", "a@example.com", "Work")); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
}

// The page offers the ChatGPT accounts signed in, by the names the user
// gave them, and what is chosen stays with the other choices.
func TestSkydiveAccountChosen(t *testing.T) {
	s := newSky(t)
	skyAccounts(t)
	s.ok("/api/skydive/prefs", `{"speed":"fast"}`)
	id := provider.LoginID("codex", "b@example.com")
	st := s.ok("/api/skydive/prefs", `{"account":"`+id+`"}`)
	if st.Prefs.Account != id || st.Prefs.Speed != "fast" {
		t.Errorf("kept %+v", st.Prefs)
	}
	want := []skydiveAccount{{provider.LoginID("codex", "a@example.com"), "a@example.com", "Work", "pro"}, {id, "b@example.com", "b@example.com", "plus"}}
	if !slices.Equal(st.Accounts, want) {
		t.Errorf("offers %+v, want %+v", st.Accounts, want)
	}
	if _, err := s.ask("/api/skydive/prefs", `{"account":"a\r\nb"}`); err == "" {
		t.Error("took two lines for an account")
	}
	if st := s.ok("/api/skydive/prefs", `{"account":""}`); st.Prefs.Account != "" {
		t.Errorf("Automatic is %+v", st.Prefs)
	}
}

// Another model than ChatGPT's can work the screen: any of the user's that
// sees images.
func TestSkydiveByModel(t *testing.T) {
	s := newSky(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Models: []string{"m1", "blind"}, Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	if err := catalog.SaveLive("plan", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "m1", Name: "Model One", Images: true, ImageInput: &yes}, {ID: "blind", ImageInput: &no}}); err != nil {
		t.Fatal(err)
	}
	get := func(srv http.Handler) (int, string) {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, skyRequest("GET", "/api/skydive/models", ""))
		return w.Code, w.Body.String()
	}
	code, body := get(s.srv)
	var got struct{ Models []modelRef }
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if len(got.Models) != 1 || got.Models[0].ID != "plan/m1" || got.Models[0].Name != "Model One" || got.Models[0].PName != "Plan" {
		t.Errorf("offers %s", body)
	}
	web := http.NewServeMux()
	s.desk.routes(web, skyTab{s.host})
	if code, body := get(ownWindow(web)); code != http.StatusBadRequest || strings.Contains(body, "m1") {
		t.Errorf("a browser's page is told %d %s", code, body)
	}

	s.ok("/api/skydive/on", `{"on":true}`)
	if st := s.ok("/api/skydive/prefs", `{"model":"fastest"}`); st.ByName != "" {
		t.Errorf("ChatGPT's own is called %q", st.ByName)
	}
	for _, id := range []string{"sd-fast", " m", "a\nb"} {
		if _, err := s.ask("/api/skydive/prefs", `{"by":"`+id+`"}`); err == "" {
			t.Errorf("took %q", id)
		}
	}
	// one that is no longer there is still named, by its id
	if st := s.ok("/api/skydive/prefs", `{"by":"gone/some/model"}`); st.ByName != "some/model" {
		t.Errorf("one that is gone is called %q", st.ByName)
	}
	if st := s.ok("/api/skydive/prefs", `{"by":"plan/m1"}`); st.ByName != "Model One" || st.Prefs.By != "plan/m1" || st.Prefs.Model != "fastest" {
		t.Errorf("chosen: %q %+v", st.ByName, st.Prefs)
	}
	skydivePicturesMasked(t, s)
	s.ok("/api/skydive/do", `{"do":"voice","on":true}`)
	s.orders("start composer")
	if c := s.eng.config(); c.Model != "plan/m1" || !c.Voice {
		t.Errorf("spoken to, started with %+v", c)
	}
	skydiveSpeaks(t)
}

// skydiveSpeaks: a session is told the languages the user has magpie and the
// Mac in, or the one they chose; ChatGPT's own is told of none.
func skydiveSpeaks(t *testing.T) {
	t.Helper()
	was := systemLangs
	t.Cleanup(func() { systemLangs = was })
	systemLangs = func() []string { return []string{"en-US", "zh-Hans-US"} }
	d := &skydiveDesk{}
	for _, c := range []struct {
		lang string
		p    settings.SkydivePrefs
		want turn.Speech
	}{
		{"", settings.SkydivePrefs{By: "plan/m1"}, turn.Speech{Known: []string{"en-US", "zh-Hans-US"}}},
		{"system", settings.SkydivePrefs{By: "plan/m1"}, turn.Speech{Known: []string{"en-US", "zh-Hans-US"}}},
		{"ja", settings.SkydivePrefs{By: "plan/m1"}, turn.Speech{Known: []string{"ja", "en-US", "zh-Hans-US"}}},
		{"ja", settings.SkydivePrefs{By: "plan/m1", Language: "ko"}, turn.Speech{Language: "ko"}},
		{"ja", settings.SkydivePrefs{Language: "ko"}, turn.Speech{}},
	} {
		conf, _ := d.config(settings.Settings{Lang: c.lang, SkydivePrefs: c.p}, true)
		if !reflect.DeepEqual(conf.Speech, c.want) {
			t.Errorf("magpie in %q, with %+v: told %+v, want %+v", c.lang, c.p, conf.Speech, c.want)
		}
	}
}

// skydivePicturesMasked: the page says of the model chosen whether masking
// covers the pictures it is given, and of ChatGPT's never.
func skydivePicturesMasked(t *testing.T, s *sky) {
	t.Helper()
	was := readerNow
	t.Cleanup(func() { readerNow = was })
	for _, c := range []struct {
		by, reader string
		off, want  bool
	}{
		{"plan/m1", "Vision", false, true},
		{"plan/m1", "Vision", true, false},
		{"plan/m1", "", false, false},
		{"", "Vision", false, false},
	} {
		readerNow = func() string { return c.reader }
		if err := settings.Edit(func(st *settings.Settings) error { st.RedactImagesOff = c.off; return nil }); err != nil {
			t.Fatal(err)
		}
		if st := s.ok("/api/skydive/prefs", `{"by":"`+c.by+`"}`); st.ReadsPictures != c.want {
			t.Errorf("%+v: said %v", c, st.ReadsPictures)
		}
	}
	readerNow = was
	s.ok("/api/skydive/prefs", `{"by":"plan/m1"}`)
}

func skyJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
}

// The page says whether anything is remembered, and has it forgotten.
func TestSkydiveForgotten(t *testing.T) {
	s := newSky(t)
	if s.ok("/api/skydive", "").Kept {
		t.Error("something is kept before the first session")
	}
	var book memory.Book
	if err := book.Tasks("plan", "").Add(memory.Task{At: time.Now(), Asked: "open the mail"}); err != nil {
		t.Fatal(err)
	}
	if !s.ok("/api/skydive", "").Kept {
		t.Error("what is kept isn't told")
	}
	if s.ok("/api/skydive/forget", "{}").Kept || len(book.Tasks("plan", "").Last(time.Now())) != 0 {
		t.Error("it wasn't forgotten")
	}
	if s.ok("/api/skydive", "").WordsOff {
		t.Error("words are off")
	}
	c := settings.Load()
	c.HideRequestText = true
	if err := settings.Save(c); err != nil {
		t.Fatal(err)
	}
	if !s.ok("/api/skydive", "").WordsOff {
		t.Error("no request's words are kept, and it isn't told")
	}
}

func TestSkydiveFolderChosen(t *testing.T) {
	s := newSky(t)
	s.host.folder = "/tmp/picked"
	if st := s.ok("/api/skydive/prefs", `{"chooseFolder":true}`); st.Prefs.Folder != "/tmp/picked" {
		t.Errorf("%+v", st.Prefs)
	}
	s.host.folder = "" // called off
	if st := s.ok("/api/skydive/prefs", `{"chooseFolder":true}`); st.Prefs.Folder != "/tmp/picked" {
		t.Errorf("%+v", st.Prefs)
	}
}

// A page's read waits for what is new, a choice made on the other page too.
func TestSkydiveWaits(t *testing.T) {
	s := newSky(t)
	st := s.ok("/api/skydive", "")
	got := make(chan skydiveJSON, 1)
	go func() {
		w := httptest.NewRecorder()
		s.srv.ServeHTTP(w, skyRequest("GET", fmt.Sprintf("/api/skydive?seen=%d", st.View.Seq), ""))
		var out skydiveJSON
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		got <- out
	}()
	s.ok("/api/skydive/prefs", `{"speed":"fast"}`)
	select {
	case st := <-got:
		if st.Prefs == nil || st.Prefs.Speed != "fast" {
			t.Errorf("told %+v", st)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting")
	}
}

// The window looks as Settings say, also while it is up: its read ends when
// they change, and only when what it draws does.
func TestSkydiveLooksAsSettingsSay(t *testing.T) {
	s := newSky(t)
	was, dress := theSkydive, skydiveDress
	theSkydive = s.desk
	var dressed atomic.Int32
	skydiveDress = func() { dressed.Add(1) }
	t.Cleanup(func() { theSkydive, skydiveDress = was, dress })
	h := Handler(nil, nil)
	set := func(change func(*settings.Settings)) {
		t.Helper()
		in := settings.Load()
		change(&in)
		b, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/settings", bytes.NewReader(b)))
		if w.Code != http.StatusOK {
			t.Fatalf("settings: %d %s", w.Code, w.Body)
		}
	}
	st := s.ok("/api/skydive", "")
	if st.Look == nil || st.Look.Key != lookKey(settings.Load()) {
		t.Fatalf("it is told %+v", st.Look)
	}
	waits := func() chan skydiveJSON {
		seen, got := st.View.Seq, make(chan skydiveJSON, 1)
		go func() {
			w := httptest.NewRecorder()
			s.srv.ServeHTTP(w, skyRequest("GET", fmt.Sprintf("/api/skydive?seen=%d", seen), ""))
			var out skydiveJSON
			_ = json.Unmarshal(w.Body.Bytes(), &out)
			got <- out
		}()
		return got
	}
	for _, c := range []struct {
		what   string
		change func(*settings.Settings)
		ok     func(skydiveLook) bool
	}{
		{"the theme", func(s *settings.Settings) { s.Theme = "dark" }, func(l skydiveLook) bool { return l.Theme == "dark" }},
		{"the accent", func(s *settings.Settings) { s.Accent = "#0d9488" }, func(l skydiveLook) bool { return strings.Contains(l.Key, "#0d9488") }},
		{"the contrast", func(s *settings.Settings) { s.Contrast = settings.ContrastMore }, func(l skydiveLook) bool { return strings.HasSuffix(l.Key, settings.ContrastMore) }},
		{"the motion", func(s *settings.Settings) { s.ReduceMotion = true }, func(l skydiveLook) bool { return l.Still }},
		{"the language", func(s *settings.Settings) { s.Lang = "ja" }, func(l skydiveLook) bool { return l.Lang == "ja" }},
	} {
		got := waits()
		set(c.change)
		select {
		case now := <-got:
			if now.Look == nil || !c.ok(*now.Look) {
				t.Errorf("%s: it is told %+v", c.what, now.Look)
			}
			if now.View.Seq == st.View.Seq {
				t.Errorf("%s: nothing new is told", c.what)
			}
			st = now
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: still waiting", c.what)
		}
	}
	if n := dressed.Load(); n != 1 {
		t.Errorf("what is behind the page was told %d times of one new theme", n)
	}
	set(func(s *settings.Settings) { s.TextSize = 110 }) // nothing of the window's
	if now := s.ok("/api/skydive", ""); now.View.Seq != st.View.Seq {
		t.Error("woken by what it doesn't draw")
	}
}

// Its stylesheet is its own, app.css being too long to load for it: the
// colours are the ones the quick panel is drawn in, under the names the
// user's accent and contrast are laid over (lookCSS), and on the element.
func TestSkydiveWindowHasThePanelsColours(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	app, own := read("app.css"), read("plugins/skydive/window.css")
	vars := func(css, sel string) map[string]string {
		out := map[string]string{}
		_, rest, ok := strings.Cut(css, "\n"+sel+" {")
		if !ok {
			if _, rest, ok = strings.Cut(css, "\n  "+sel+" {"); !ok {
				t.Fatalf("no %q", sel)
			}
		}
		body, _, _ := strings.Cut(rest, "}")
		for _, m := range regexp.MustCompile(`(--[\w-]+):\s*([^;]+);`).FindAllStringSubmatch(body, -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	for _, sel := range []string{":root", `:root[data-theme="dark"]`, `:root:not([data-theme="light"])`,
		`:root[data-theme="light"] body.panel`, `:root[data-theme="dark"] body.panel`,
		`:root:not([data-theme="light"]) body.panel`, `:root:not([data-theme="dark"]) body.panel`} {
		theirs, ours := vars(app, sel), vars(own, sel)
		if len(ours) < 3 {
			t.Errorf("%s sets only %v", sel, ours)
		}
		for k, v := range ours {
			if theirs[k] != v {
				t.Errorf("%s: %s is %s, and app.css's %s", sel, k, v, theirs[k])
			}
		}
	}
	if !strings.Contains(read("plugins/skydive/window.html"), `<body class="panel">`) {
		t.Error("lookCSS tints the panel's grounds on body.panel")
	}
	// a colour that is none of these stays as it is whatever the user picks
	rules := regexp.MustCompile(`(?m)^\s*(@media[^{]*\{\s*)?:root[^{]*\{[^}]*\}`).ReplaceAllString(own, "")
	if m := regexp.MustCompile(`#[0-9a-f]{3,8}\b|rgba?\(`).FindString(rules); m != "" {
		t.Errorf("a rule draws in %s and not in one of the theme's", m)
	}
	for _, m := range regexp.MustCompile(`var\((--[\w-]+)\)`).FindAllStringSubmatch(own, -1) {
		if !strings.Contains(own, m[1]+":") {
			t.Errorf("%s is set nowhere", m[1])
		}
	}
}

// A session left alone ends, sooner out of sight; one at work, or being
// reviewed, takes as long as it takes.
func TestSkydiveIdle(t *testing.T) {
	view := func(state string, voice, muted bool) skydive.View {
		return skydive.View{State: state, Voice: voice, Muted: muted}
	}
	for _, c := range []struct {
		v     skydive.View
		shown bool
		want  time.Duration
	}{
		{view(skydive.Working, false, false), false, 0},
		{view(skydive.Reviewing, false, false), false, 0},
		{view(skydive.Connecting, false, false), false, 0},
		{view(skydive.Ready, false, false), false, skydiveIdleHidden},
		{view(skydive.Ready, false, false), true, skydiveIdleShown},
		{view(skydive.Ready, true, false), false, skydiveIdleVoice},
		{view(skydive.Ready, true, true), false, skydiveIdleHidden},
		{view(skydive.Paused, false, false), true, skydiveIdlePaused},
		{view(skydive.Ended, false, false), true, skydiveIdleHidden},
	} {
		if got := skydiveIdle(c.v, c.shown); got != c.want {
			t.Errorf("%s, voice %v, muted %v, shown %v: %s", c.v.State, c.v.Voice, c.v.Muted, c.shown, got)
		}
	}
}

func TestSkydiveIdleEnds(t *testing.T) {
	s := newSky(t)
	var late atomic.Bool
	s.desk.most = func(skydive.View, bool) time.Duration {
		if late.Load() {
			return time.Millisecond
		}
		return 0
	}
	s.ok("/api/skydive/on", `{"on":true}`)
	s.ok("/api/skydive/do", `{"do":"text","text":"hi"}`)
	s.orders("start composer text:hi")
	c := s.desk.session()
	s.eng.note(skydive.Note{Note: "state", State: skydive.Ready})
	s.until("ready", func() bool { return c.View().State == skydive.Ready })
	late.Store(true)
	c.Touch()
	s.until("ended for nothing asked", func() bool { v := c.View(); return v.State == skydive.Ended && v.Reason == "idle" })
	s.until("the process gone", func() bool { s.eng.mu.Lock(); defer s.eng.mu.Unlock(); return s.eng.ends == 1 })
}

// The window opens Skydive's page and System Settings for what macOS has to
// allow, and while that is missing each look at it is a new process's, as
// one reads its Screen Recording permission once.
func TestSkydiveAllowed(t *testing.T) {
	s := newSky(t)
	s.ok("/api/skydive/do", `{"do":"page"}`)
	for i := range skydivePanes {
		s.ok("/api/skydive/do", fmt.Sprintf(`{"do":"pane","which":%d}`, i))
	}
	const pane = "open:x-apple.systempreferences:com.apple.preference.security?Privacy_"
	if got := s.host.take(); got != "main:skydive "+pane+"ScreenCapture "+pane+"Accessibility "+pane+"Microphone" {
		t.Errorf("the app was asked %s", got)
	}
	for _, which := range []string{"-1", "3"} {
		if _, err := s.ask("/api/skydive/do", `{"do":"pane","which":`+which+`}`); err != "no such permission" {
			t.Errorf("permission %s: %q", which, err)
		}
	}
	if got := s.host.take(); got != "" {
		t.Errorf("the app was asked %s", got)
	}

	runs := func() int { s.eng.mu.Lock(); defer s.eng.mu.Unlock(); return s.eng.runs }
	look := func(screen, ax skydive.Grant, want int) {
		t.Helper()
		s.ok("/api/skydive/do", `{"do":"status"}`)
		if got := runs(); got != want {
			t.Errorf("%d processes, want %d", got, want)
		}
		s.eng.note(skydive.Note{Note: "status", Grants: []skydive.Grant{screen, ax, skydive.NotAsked}})
		s.until("grants", func() bool {
			g := s.desk.session().View().Grants
			return len(g) == 3 && g[0] == screen && g[1] == ax
		})
	}
	look(skydive.Denied, skydive.Granted, 1)
	look(skydive.Granted, skydive.Denied, 2)
	look(skydive.Granted, skydive.Granted, 3)
	look(skydive.Granted, skydive.Granted, 3)
}

// The page is told what the engine is called in System Settings and that
// magpie still has the permissions from before, and has them taken back.
func TestSkydiveGivesBack(t *testing.T) {
	s := newSky(t)
	if st := s.ok("/api/skydive", ""); st.Own || st.Old {
		t.Errorf("with the engine in magpie itself: own %v, old %v", st.Own, st.Old)
	}
	old, back := true, errors.New("tccutil: no")
	s.desk.own, s.desk.old = func() bool { return true }, func() bool { return old }
	s.desk.back = func() error { old = back != nil; return back }
	if st := s.ok("/api/skydive", ""); !st.Own || !st.Old {
		t.Errorf("own %v, old %v", st.Own, st.Old)
	}
	if _, err := s.ask("/api/skydive/do", `{"do":"giveback"}`); err != "tccutil: no" {
		t.Errorf("refused, it said %q", err)
	}
	back = nil
	if st := s.ok("/api/skydive/do", `{"do":"giveback"}`); !st.Own || st.Old {
		t.Errorf("after: own %v, old %v", st.Own, st.Old)
	}
	if n := s.eng.done(); n != "" {
		t.Errorf("the engine was told %s", n)
	}
}

// boot.js says there is a Skydive page to the app's own window alone, and
// only in a build whose engine is there.
func TestSkydiveBootSaysWhereItIs(t *testing.T) {
	builtinHome(t)
	was := theSkydive
	t.Cleanup(func() { theSkydive = was })
	for _, c := range []struct {
		name      string
		available bool
		w         Windows
		want      bool
	}{
		{"the app's window", true, &skyHost{}, true},
		{"a browser's tab of it", true, skyTab{&skyHost{}}, false},
		{"no window at all", true, nil, false},
		{"a build without the engine", false, &skyHost{}, false},
	} {
		theSkydive = newSkydiveDesk(c.available, func() *skydive.Client { t.Fatal("the engine was started"); return nil })
		rec := httptest.NewRecorder()
		Handler(c.w, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		if got := strings.Contains(rec.Body.String(), `"skydive":true`); rec.Code != http.StatusOK || got != c.want {
			t.Errorf("%s: %d, says %v", c.name, rec.Code, got)
		}
	}
}

// The window that gets the keyboard has a session connected with the user's
// choices, before a word is typed; so have the words, when that one is gone.
// What changes those choices ends it.
func TestSkydiveConnectsAhead(t *testing.T) {
	s := newSky(t)
	skyAccounts(t)
	keys := func() { s.desk.window([]uint32{42}, nil, true, false); s.desk.window([]uint32{42}, nil, true, true) }
	keys() // off
	s.ok("/api/skydive/on", `{"on":true}`)
	s.ok("/api/skydive/prefs", `{"instructions":"Be brief.","folder":"/tmp/x"}`)
	s.desk.window([]uint32{42}, nil, true, false)
	time.Sleep(20 * time.Millisecond)
	if s.eng.runs != 0 {
		t.Fatalf("told %s with nobody at it", s.eng.done())
	}
	s.host.take()
	s.desk.window([]uint32{42}, nil, true, true)
	s.orders("ahead")
	want := skydive.Config{Model: skydive.ModelDefault, Speed: skydive.Balanced, Instructions: "Be brief.", Folder: "/tmp/x", Composer: []uint32{42}}
	if got := s.eng.config(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("connected with %+v", got)
	}
	s.desk.window([]uint32{42}, []uint32{43}, true, true) // it has had the keyboard all along
	s.ok("/api/skydive/do", `{"do":"ahead"}`)
	s.orders("ahead composer+ ahead")
	if got := s.eng.config(); !slices.Equal(got.Composer, []uint32{42}) || !slices.Equal(got.Shades, []uint32{43}) {
		t.Errorf("the window is %v over %v", got.Composer, got.Shades)
	}
	if got := s.host.take(); got != "" {
		t.Errorf("the host did %q", got)
	}
	s.ok("/api/skydive/prefs", `{"account":"`+provider.LoginID("codex", "b@example.com")+`"}`)
	s.ok("/api/skydive/prefs", `{"instructions":"Be brief."}`) // as it was
	s.ok("/api/skydive/forget", `{}`)
	s.orders("ahead composer+ ahead end end")
	// another model is asked by its own requests
	s.ok("/api/skydive/prefs", `{"by":"openai/gpt-6.2"}`)
	s.ok("/api/skydive/do", `{"do":"ahead"}`)
	keys()
	s.orders("ahead composer+ ahead end end end composer composer+")
	s.ok("/api/skydive/prefs", `{"by":""}`)
	s.ok("/api/skydive/do", `{"do":"text","text":"Open Notes"}`)
	s.orders("ahead composer+ ahead end end end composer composer+ end start composer+ text:Open Notes")
	keys() // while one is on
	s.ok("/api/skydive/prefs", `{"instructions":"Other"}`)
	s.ok("/api/skydive/forget", `{}`)
	time.Sleep(20 * time.Millisecond)
	if v := s.ok("/api/skydive", "").View; v.State != skydive.Connecting {
		t.Errorf("the session is %s", v.State)
	}
}

// Without a ChatGPT account there is nothing to connect.
func TestSkydiveNothingAhead(t *testing.T) {
	s := newSky(t)
	s.ok("/api/skydive/on", `{"on":true}`)
	s.desk.window([]uint32{42}, nil, true, true)
	s.ok("/api/skydive/do", `{"do":"ahead"}`)
	time.Sleep(20 * time.Millisecond)
	if s.eng.runs != 0 {
		t.Errorf("told %s", s.eng.done())
	}
}

// Whether the next session knows what was said in this one is as the user
// set it when it is asked.
func TestSkydiveSessionForgets(t *testing.T) {
	s := newSky(t)
	c := s.desk.session()
	for _, off := range []bool{false, true, false} {
		st := settings.Load()
		st.SkydivePrefs.NoMemory = off
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
		if got := c.Forgets(); got != off {
			t.Errorf("with nothing kept set to %v it forgets: %v", off, got)
		}
	}
}

// What was typed is brought back, the newest first, but not once it is
// forgotten or while nothing is remembered.
func TestSkydiveTypedBefore(t *testing.T) {
	s := newSky(t)
	typed := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		s.srv.ServeHTTP(w, skyRequest("GET", "/api/skydive/typed", ""))
		return strings.TrimSpace(w.Body.String())
	}
	say := func(text string) {
		t.Helper()
		s.ok("/api/skydive/do", `{"do":"text","text":"`+text+`"}`)
	}
	s.ok("/api/skydive/on", `{"on":true}`)
	if got := typed(); got != `{"typed":[]}` {
		t.Errorf("before anything was: %s", got)
	}
	say(" Open Notes ")
	say("write a line")
	if got := typed(); got != `{"typed":["write a line","Open Notes"]}` {
		t.Errorf("got %s", got)
	}
	s.ok("/api/skydive/prefs", `{"noMemory":true}`)
	say("a secret")
	if got := typed(); got != `{"typed":[]}` {
		t.Errorf("with nothing remembered: %s", got)
	}
	s.ok("/api/skydive/prefs", `{"noMemory":false}`)
	if got := typed(); got != `{"typed":["write a line","Open Notes"]}` {
		t.Errorf("on again: %s", got)
	}
	s.ok("/api/skydive/forget", "{}")
	if got := typed(); got != `{"typed":[]}` {
		t.Errorf("forgotten: %s", got)
	}
}

// No display chosen was the main one alone once: who had Skydive on then is
// told that it is all of them now, until they answer or choose a display.
// The answer changes no session, nor ends the one connected ahead.
func TestSkydiveToldOfAllDisplays(t *testing.T) {
	for _, c := range []struct {
		name, ask string
		want      settings.SkydivePrefs
		orders    string
	}{
		{"answered", `{"knowsAll":true}`, settings.SkydivePrefs{KnowsAll: true}, "status"},
		{"the main one alone", `{"display":7}`, settings.SkydivePrefs{Display: 7, KnowsAll: true}, "status end"},
		{"something else chosen", `{"speed":"fast"}`, settings.SkydivePrefs{Speed: "fast"}, "status end"},
		{"what it is chosen again", `{"display":0}`, settings.SkydivePrefs{}, "status"},
	} {
		s := newSky(t)
		if err := settings.Save(settings.Settings{Skydive: true}); err != nil {
			t.Fatal(err)
		}
		s.ok("/api/skydive/do", `{"do":"status"}`)
		s.orders("status")
		s.eng.note(skydive.Note{Note: "status", Displays: []skydive.Display{{ID: 7, Main: true}, {ID: 8}}, Grants: []skydive.Grant{skydive.Granted, skydive.Granted, skydive.Granted}})
		s.until("the displays", func() bool { return len(s.ok("/api/skydive", "").View.Displays) == 2 })
		if p := s.ok("/api/skydive", "").Prefs; p.KnowsAll {
			t.Fatalf("%s: it knows already", c.name)
		}
		if p := s.ok("/api/skydive/prefs", c.ask).Prefs; *p != c.want || settings.Load().SkydivePrefs != c.want {
			t.Errorf("%s: %+v, saved %+v", c.name, *p, settings.Load().SkydivePrefs)
		}
		s.orders(c.orders)
		s.desk.close()
	}
}
