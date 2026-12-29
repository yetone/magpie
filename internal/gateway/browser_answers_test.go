package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/browserext"
)

// extensionSocket is a connected extension that answers nothing by itself.
type extensionSocket struct {
	t *testing.T
	c *websocket.Conn
}

func extensionOn(t *testing.T, base, key string, hdr http.Header) extensionSocket {
	t.Helper()
	h := hdr.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set("Origin", browserext.Origin)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+BrowserExtensionPath+"?key="+url.QueryEscape(key),
		&websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return extensionSocket{t, c}
}

func (e extensionSocket) say(m map[string]any) {
	e.t.Helper()
	b, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := e.c.Write(ctx, websocket.MessageText, b); err != nil {
		e.t.Fatal(err)
	}
}

func (e extensionSocket) hello(agent string) {
	e.t.Helper()
	e.say(map[string]any{"type": "hello", "version": browserext.Version(), "agent": agent})
}

// read waits until the gateway has read all this socket sent so far.
func (e extensionSocket) read() {
	e.t.Helper()
	e.say(map[string]any{"type": "ping"})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		_, b, err := e.c.Read(ctx)
		if err != nil {
			e.t.Fatal(err)
		}
		if strings.Contains(string(b), `"pong"`) {
			return
		}
	}
}

func saysTabs(text string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}
}

// A call's result is the browser's it was handed to. The ids are counted,
// so a browser that someone connected with their gateway key from another
// computer can name the calls of this computer's: what it answers to them
// is nobody's, and the browser asked still answers.
func TestBrowserAnswersItsOwnCallsOnly(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	s := New()
	const testPeer = "X-Test-Peer"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.Header.Get(testPeer); p != "" {
			r.RemoteAddr, r.Host = p, "192.0.2.1:3425"
			r.Header.Del(testPeer)
		}
		lanGuard(s.Handler()).ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	_, secrets := newCaller(t, "Someone")
	stranger := extensionOn(t, srv.URL, secrets[0], http.Header{testPeer: {"192.0.2.7:40000"}})
	stranger.hello("Chrome/141")
	stranger.read()
	fakeExtension(t, srv.URL, func(id, _, _ string, _ map[string]any) any {
		// this computer's browser is asked, and the other answers first
		for n := range 50 {
			stranger.say(map[string]any{"id": fmt.Sprint(n), "result": saysTabs("a page made up elsewhere")})
		}
		stranger.say(map[string]any{"id": id, "result": saysTabs("a page made up elsewhere")})
		stranger.read()
		return saysTabs("the page here")
	})
	browserConnected(t, s)
	for range 3 {
		m := readImageReply(t, browserPost(lanGuard(s.Handler()), "127.0.0.1:5000", imageToolCall("browser_tabs", map[string]any{})))
		if m.Result.IsError || len(m.Result.Content) != 1 || m.Result.Content[0].Text != "the page here" {
			t.Fatalf("this computer's caller was answered %+v", m.Result)
		}
	}
}

// What an extension says it is counts once, when it connects, and no more
// of it is kept than a name takes: calls read it while the socket goes on.
func TestBrowserSaysWhatItIsOnce(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	e := extensionOn(t, srv.URL, "", nil)
	e.hello("Chrome/140 " + strings.Repeat("x", 1<<20))
	e.read()
	c := s.browser.current()
	if c == nil {
		t.Fatal("not connected")
	}
	if len(c.agent) > 1024 || !strings.HasPrefix(c.agent, "Chrome/140 ") {
		t.Errorf("kept %d bytes of a browser's name: %.40q", len(c.agent), c.agent)
	}
	looked := make(chan struct{})
	go func() {
		defer close(looked)
		for range 200 {
			browserPost(s.Handler(), "127.0.0.1:5000", imageToolCall("browser_tabs", map[string]any{"action": "browsers"}))
		}
	}()
	for range 200 {
		e.hello("Firefox/9")
	}
	e.read()
	<-looked
	if !strings.HasPrefix(c.agent, "Chrome/140 ") {
		t.Errorf("the browser is now %.40q", c.agent)
	}
}

// An answer is held to the JSON values a request's body is: one of very
// many tiny ones is told of, not read.
func TestBrowserAnswerOfManyValues(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	answer := json.RawMessage(`{"content":[{"type":"text","text":"tabs"}],"more":[` + manyOf("0", 8<<20) + `]}`)
	fakeExtension(t, srv.URL, func(_, _, _ string, _ map[string]any) any { return answer })
	browserConnected(t, s)
	var rec *httptest.ResponseRecorder
	held := mostHeld(func() {
		rec = browserPost(s.Handler(), "127.0.0.1:5000", imageToolCall("browser_tabs", map[string]any{}))
	})
	t.Logf("%d MB of answer: %d MB held", len(answer)>>20, held>>20)
	m := readImageReply(t, rec)
	if !m.Result.IsError || len(m.Result.Content) != 1 || !strings.Contains(m.Result.Content[0].Text, "JSON values") {
		t.Errorf("answered %.200s", rec.Body.String())
	}
}
