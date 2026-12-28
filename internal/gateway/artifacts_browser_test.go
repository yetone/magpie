package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
)

// fakeCDP is a headless browser as far as its DevTools socket goes: one page,
// whose documents each have a world of their own to evaluate in.
type fakeCDP struct {
	t      *testing.T
	ws     string
	opened func() // the page was opened: what it says, and does, next

	mu        sync.Mutex
	conn      *websocket.Conn
	pipe      io.Writer // spoken to over a pipe, in conn's place
	refuses   string    // the method it answers with an error
	worlds    []string  // each document's address, the newest last
	ran       []string  // what was evaluated, but for the asks for its address
	value     any
	png       []byte
	on        func() // run after the answer to an expression
	downloads string // what becomes of one
}

func newFakeCDP(t *testing.T, pageURL string) *fakeCDP {
	t.Helper()
	c := &fakeCDP{t: t, value: "fine", worlds: []string{"about:blank"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		c.mu.Lock()
		c.conn = conn
		c.mu.Unlock()
		for {
			_, raw, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			c.told(raw)
		}
	}))
	t.Cleanup(srv.Close)
	c.ws = "ws" + strings.TrimPrefix(srv.URL, "http")
	return c
}

func (c *fakeCDP) told(raw []byte) {
	var req struct {
		ID     int
		Method string
		Params struct{ URL, Expression, UniqueContextID, Behavior string }
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		c.t.Error(err)
		return
	}
	answer := func(result any) { c.send(map[string]any{"id": req.ID, "sessionId": "s1", "result": result}) }
	if req.Method == c.refuses {
		c.send(map[string]any{"id": req.ID, "error": map[string]any{"message": "not allowed"}})
		return
	}
	switch req.Method {
	case "Browser.setDownloadBehavior":
		c.mu.Lock()
		c.downloads = req.Params.Behavior
		c.mu.Unlock()
		answer(map[string]any{})
	case "Target.getTargets":
		answer(map[string]any{"targetInfos": []any{map[string]any{"targetId": "t1", "type": "page"}}})
	case "Target.attachToTarget":
		answer(map[string]any{"sessionId": "s1"})
	case "Page.getFrameTree":
		answer(map[string]any{"frameTree": map[string]any{"frame": map[string]any{"id": "f1"}}})
	case "Page.navigate":
		c.mu.Lock()
		if c.downloads != "deny" {
			c.t.Errorf("the page is opened with downloads %q", c.downloads)
		}
		c.mu.Unlock()
		answer(map[string]any{"frameId": "f1"})
		c.goTo(req.Params.URL)
		if c.opened != nil {
			c.opened()
		}
		c.say("Page.loadEventFired", map[string]any{})
	case "Runtime.evaluate":
		c.mu.Lock()
		n := len(c.worlds)
		at := c.worlds[n-1]
		value, then := c.value, c.on
		here := req.Params.UniqueContextID == fmt.Sprintf("w%d", n)
		if req.Params.Expression == "location.href" {
			value, then = at, nil
		} else {
			c.ran = append(c.ran, at)
		}
		c.mu.Unlock()
		if !here {
			c.send(map[string]any{"id": req.ID, "sessionId": "s1", "error": map[string]any{"message": "uniqueContextId not found"}})
			return
		}
		answer(map[string]any{"result": map[string]any{"value": value}})
		if then != nil {
			then()
		}
	case "Page.captureScreenshot":
		answer(map[string]any{"data": c.png})
	default:
		answer(map[string]any{})
	}
}

func (c *fakeCDP) send(v any) {
	b, _ := json.Marshal(v)
	c.mu.Lock()
	conn, pipe := c.conn, c.pipe
	c.mu.Unlock()
	if pipe != nil {
		pipe.Write(append(b, 0))
		return
	}
	conn.Write(context.Background(), websocket.MessageText, b)
}

func (c *fakeCDP) say(event string, params any) {
	c.send(map[string]any{"method": event, "sessionId": "s1", "params": params})
}

// goTo has the page's frame at another address. told says it is there, as
// Chrome does; a page that is somewhere else before that is known is what
// the asks for its address are for.
func (c *fakeCDP) goTo(address string) {
	c.goQuietly(address)
	c.say("Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "f1", "url": address}})
}

func (c *fakeCDP) goQuietly(address string) {
	c.mu.Lock()
	c.worlds = append(c.worlds, address)
	n := len(c.worlds)
	c.mu.Unlock()
	c.say("Runtime.executionContextsCleared", map[string]any{})
	c.say("Runtime.executionContextCreated", map[string]any{"context": map[string]any{
		"uniqueId": fmt.Sprintf("w%d", n), "auxData": map[string]any{"isDefault": true, "frameId": "f1"},
	}})
}

func (c *fakeCDP) ranAt() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.ran)
}

// cdpSocket is the fake browser's connection, a WebSocket.
type cdpSocket struct{ c *websocket.Conn }

func (s cdpSocket) Send(ctx context.Context, msg []byte) error {
	return s.c.Write(ctx, websocket.MessageText, msg)
}

func (s cdpSocket) Recv(ctx context.Context) ([]byte, error) {
	_, b, err := s.c.Read(ctx)
	return b, err
}

func (s cdpSocket) Close() { s.c.CloseNow() }

// attached is the browser's page with the preview at pageURL still to open.
func (c *fakeCDP) attached(ctx context.Context, pageURL string) *cdpPage {
	c.t.Helper()
	conn, _, err := websocket.Dial(ctx, c.ws, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	p := newCDPPage(cdpSocket{conn}, pageURL)
	c.t.Cleanup(p.close)
	if err := p.attach(ctx); err != nil {
		c.t.Fatal(err)
	}
	return p
}

const (
	previewedAt = "http://127.0.0.1:4999/SECRETPATH/"
	magpieAt    = "http://127.0.0.1:3425/"
)

// A page that sends the preview's browser elsewhere — to magpie's own pages,
// which answer it as this computer's user — ends the preview: nothing of
// where it went is evaluated in, told of or pictured (artifact_check answers
// a remote key's caller too).
func TestPreviewEndsWhereThePageLeaves(t *testing.T) {
	leave := map[string]func(*fakeCDP){
		"as it loads":               func(c *fakeCDP) { c.opened = func() { c.goTo(magpieAt) } },
		"before Chrome says so":     func(c *fakeCDP) { c.opened = func() { c.goQuietly(magpieAt) } },
		"to another port":           func(c *fakeCDP) { c.opened = func() { c.goTo("http://127.0.0.1:49990/SECRETPATH/") } },
		"to a name for it":          func(c *fakeCDP) { c.opened = func() { c.goTo("http://127.0.0.1:4999@192.168.1.1/") } },
		"to a file":                 func(c *fakeCDP) { c.opened = func() { c.goTo("file:///etc/passwd") } },
		"once it was looked at":     func(c *fakeCDP) { c.onAny(func() { c.goTo(magpieAt) }) },
		"looked at, and not a word": func(c *fakeCDP) { c.onAny(func() { c.goQuietly(magpieAt) }) },
	}
	for name, how := range leave {
		t.Run(name, func(t *testing.T) {
			c := newFakeCDP(t, previewedAt)
			c.value = map[string]any{"title": "Magpie"}
			c.png = []byte("a picture of magpie")
			how(c)
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			out := &artifactOut{root: root, at: dir}
			defer out.Close()
			got, err := previewWidths(t.Context(), c.attached(t.Context(), previewedAt), []int{400, 1280}, "light", 0, out)
			if !errors.Is(err, errLeftArtifact) || got != nil {
				t.Errorf("the preview said %+v, %v", got, err)
			}
			for _, at := range c.ranAt() {
				if at != previewedAt {
					t.Errorf("evaluated in %s", at)
				}
			}
			if left, _ := os.ReadDir(dir); len(left) > 0 {
				t.Errorf("wrote %s", left[0].Name())
			}
		})
	}
}

func (c *fakeCDP) onAny(then func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.on = then
}

// artifact_repl's page is the artifact for as long as the session is there:
// one expression can send it elsewhere, and the next is not run there.
func TestReplEvaluatesInTheArtifactOnly(t *testing.T) {
	for name, quiet := range map[string]bool{"Chrome says so": false, "before Chrome says so": true} {
		t.Run(name, func(t *testing.T) {
			c := newFakeCDP(t, previewedAt)
			p := c.attached(t.Context(), previewedAt)
			s := &cdpReplSession{page: p, theme: "light"}
			if r, err := s.Eval(t.Context(), "1", 0, nil); err != nil || string(r.Value.(json.RawMessage)) != `"fine"` {
				t.Fatalf("the artifact's own page: %+v, %v", r, err)
			}
			if quiet {
				c.goQuietly(magpieAt)
			} else {
				c.goTo(magpieAt)
			}
			c.say("Runtime.consoleAPICalled", map[string]any{"type": "log", "args": []any{map[string]any{"value": "of magpie's"}}})
			for range 2 {
				if r, err := s.Eval(t.Context(), "document.body.innerText", 0, nil); !errors.Is(err, errLeftArtifact) || r != nil {
					t.Errorf("elsewhere it said %+v, %v", r, err)
				}
			}
			if at := c.ranAt(); !slices.Equal(at, []string{previewedAt}) {
				t.Errorf("evaluated at %q", at)
			}
			if said := p.take().console; !quiet && len(said) > 0 {
				t.Errorf("kept what another page said: %q", said)
			}
		})
	}
}

// Every answer of the preview's server is sandboxed. The page can go to any
// of them, and a document with the server's own origin is a page of this
// computer to magpie's gateway, which it could then send requests to.
func TestPreviewAnswersAreAllSandboxed(t *testing.T) {
	artifacts(t)
	art, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Sandboxed</title><p>x</p>"),
		Files:        map[string][]byte{"two.html": []byte("<p>two</p>"), "data.json": []byte("{}")},
		Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	asset, err := artifact.UploadAsset(art.ID, []byte("plain"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	h, home, err := artifactPreviewHandler(art, art.Version(1), "light")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{
		home:                           http.StatusOK,
		home + "two.html":              http.StatusOK,
		home + "data.json":             http.StatusOK,
		home + "none":                  http.StatusNotFound,
		home + "_api/db":               http.StatusOK,
		home + "_api/events":           http.StatusOK,
		artifact.BlobPath + asset.ID:   http.StatusOK,
		artifact.BlobPath + "none":     http.StatusNotFound,
		ArtifactLibsPath + "marked.js": http.StatusOK,
		ArtifactLibsPath + "none.js":   http.StatusNotFound,
		"/":                            http.StatusNotFound,
	} {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4999"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if csp := w.Header().Get("Content-Security-Policy"); w.Code != want || csp != artifactPageCSP {
			t.Errorf("%s: %d, Content-Security-Policy %q", strings.Replace(path, home, "HOME/", 1), w.Code, csp)
		}
	}
}

// heldRepl is a session whose calls and start take as long as a test says.
type heldRepl struct {
	hold   chan struct{} // nil: a call answers at once
	in     chan struct{} // a call is at work
	closed atomic.Bool
}

func (s *heldRepl) Eval(ctx context.Context, _ string, _ int, _ *artifactOut) (*replResult, error) {
	if s.hold != nil {
		select {
		case s.in <- struct{}{}:
		default:
		}
		select {
		case <-s.hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &replResult{Value: "fine"}, nil
}

func (s *heldRepl) Close() { s.closed.Store(true) }

// replPool has artifact_repl's sessions made by start, on an empty pool, and
// call is one call of an artifact's session of a name.
func replPool(t *testing.T, start func() (replSession, error)) (call func(session string) (string, error)) {
	t.Helper()
	artifacts(t)
	CloseAllReplSessions()
	was := artifactReplNewSession
	artifactReplNewSession = func(context.Context, string, int, string) (replSession, error) { return start() }
	t.Cleanup(func() { CloseAllReplSessions(); artifactReplNewSession = was })
	art, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Pool</title><p>x</p>")})
	if err != nil {
		t.Fatal(err)
	}
	return func(session string) (string, error) {
		args, _ := json.Marshal(map[string]any{"id": art.ID, "action": "eval", "expression": "1", "session": session})
		return artifactReplToolCall(context.Background(), &artifactCaller{}, args)
	}
}

// A session nobody calls again closes by itself: its browser, its preview's
// server and its profile stayed until magpie ended.
func TestReplIdleSessionCloses(t *testing.T) {
	was := artifactReplIdleTTL
	artifactReplIdleTTL = 50 * time.Millisecond
	t.Cleanup(func() { artifactReplIdleTTL = was })
	s := &heldRepl{hold: make(chan struct{}), in: make(chan struct{}, 1)}
	call := replPool(t, func() (replSession, error) { return s, nil })
	done := make(chan error, 1)
	go func() { _, err := call("a"); done <- err }()
	<-s.in
	// one at work isn't idle, however long it takes
	time.Sleep(6 * artifactReplIdleTTL)
	if s.closed.Load() {
		t.Error("closed under the call in it")
	}
	close(s.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	within(t, "an idle session's end", s.closed.Load)
	globalReplPool.mu.Lock()
	defer globalReplPool.mu.Unlock()
	if n := len(globalReplPool.entries); n != 0 {
		t.Errorf("%d sessions left in the pool", n)
	}
}

// The browsers an agent left open end with the gateway.
func TestReplSessionsEndWithTheGateway(t *testing.T) {
	s := &heldRepl{}
	call := replPool(t, func() (replSession, error) { return s, nil })
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	gw := New()
	done := make(chan error, 1)
	go func() { done <- gw.ListenAndServe(ctx) }()
	within(t, "the gateway's listener", func() bool { gw.lnMu.Lock(); defer gw.lnMu.Unlock(); return gw.ln != nil })
	if _, err := call("a"); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !s.closed.Load() {
		t.Error("the gateway ended, and the session's browser didn't")
	}
}

// Two first calls at once share one browser: each started its own, and the
// pool forgot one of them, which nothing closed.
func TestReplFirstCallsShareABrowser(t *testing.T) {
	var mu sync.Mutex
	var made []*heldRepl
	begun, go1 := make(chan struct{}, 8), make(chan struct{})
	call := replPool(t, func() (replSession, error) {
		s := &heldRepl{}
		mu.Lock()
		made = append(made, s)
		mu.Unlock()
		begun <- struct{}{}
		<-go1
		return s, nil
	})
	const n = 5
	done := make(chan error, n)
	for range n {
		go func() { _, err := call("a"); done <- err }()
	}
	<-begun
	time.Sleep(100 * time.Millisecond) // for the rest to have come too
	close(go1)
	for range n {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	CloseAllReplSessions()
	mu.Lock()
	defer mu.Unlock()
	if len(made) != 1 {
		t.Errorf("%d browsers were started for one session", len(made))
	}
	for i, s := range made {
		if !s.closed.Load() {
			t.Errorf("browser %d was never closed", i)
		}
	}
}

// Browsers being started count toward the most there may be, and a session
// a call is in isn't closed to make room.
func TestReplNeverMoreBrowsersThanItsMost(t *testing.T) {
	hold := make(chan struct{})
	var alive, most atomic.Int32
	call := replPool(t, func() (replSession, error) {
		if n := alive.Add(1); n > most.Load() {
			most.Store(n)
		}
		<-hold
		return &countedRepl{alive: &alive}, nil
	})
	const n = artifactReplMaxSessions + 3
	done := make(chan error, n)
	for i := range n {
		go func() { _, err := call(fmt.Sprint(i)); done <- err }()
	}
	refused := make(chan struct{})
	go func() {
		defer close(refused)
		for range n - artifactReplMaxSessions {
			if err := <-done; err == nil || !strings.Contains(err.Error(), "at work already") {
				t.Errorf("a call past the most, while all were starting: %v", err)
			}
		}
	}()
	select {
	case <-refused:
	case <-time.After(10 * time.Second):
		t.Errorf("%d browsers are being started at once", alive.Load())
	}
	close(hold)
	<-refused
	for range artifactReplMaxSessions {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	// with the calls over, the one unused longest makes room
	if _, err := call("late"); err != nil {
		t.Error(err)
	}
	if most.Load() > artifactReplMaxSessions {
		t.Errorf("%d browsers at once", most.Load())
	}
	CloseAllReplSessions()
	if alive.Load() != 0 {
		t.Errorf("%d browsers left", alive.Load())
	}
}

// A session with a call in it isn't closed to make room for another.
func TestReplNoRoomInSessionsAtWork(t *testing.T) {
	hold := make(chan struct{})
	in := make(chan struct{}, artifactReplMaxSessions)
	call := replPool(t, func() (replSession, error) { return &heldRepl{hold: hold, in: in}, nil })
	done := make(chan error, artifactReplMaxSessions)
	for i := range artifactReplMaxSessions {
		go func() { _, err := call(fmt.Sprint(i)); done <- err }()
	}
	for range artifactReplMaxSessions {
		select {
		case <-in:
		case err := <-done:
			t.Fatalf("a call there is room for ended: %v", err)
		}
	}
	late := make(chan error, 1)
	go func() { _, err := call("late"); late <- err }()
	select {
	case err := <-late:
		if err == nil || !strings.Contains(err.Error(), "at work already") {
			t.Errorf("one more was told %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("one more waits")
	}
	close(hold)
	for range artifactReplMaxSessions {
		if err := <-done; err != nil {
			t.Errorf("a call at work: %v", err)
		}
	}
}

// A session is counted once as it goes from being started to being there:
// for a moment it was counted as both, and a call beside it was told that
// every session is at work with one of them free.
func TestReplStartedIsCountedOnce(t *testing.T) {
	artifacts(t)
	was := artifactReplNewSession
	artifactReplNewSession = func(context.Context, string, int, string) (replSession, error) { return &heldRepl{}, nil }
	t.Cleanup(func() { artifactReplNewSession = was })
	art, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Pool</title><p>x</p>")})
	if err != nil {
		t.Fatal(err)
	}
	for range 300 {
		p := &replSessionPool{entries: map[replSessionKey]*replSessionEntry{}, starting: map[replSessionKey]chan struct{}{}}
		stop := make(chan struct{})
		over := make(chan int)
		go func() {
			most := 0
			for {
				p.mu.Lock()
				most = max(most, len(p.entries)+len(p.starting))
				p.mu.Unlock()
				select {
				case <-stop:
					over <- most
					return
				default:
				}
			}
		}()
		_, _, err := p.acquire(t.Context(), art, art.Version(1), 800, "light", "a", false)
		close(stop)
		if most := <-over; err != nil || most > 1 {
			t.Fatalf("one session was counted as %d (%v)", most, err)
		}
		p.closeAll()
	}
}

type countedRepl struct{ alive *atomic.Int32 }

func (s *countedRepl) Eval(context.Context, string, int, *artifactOut) (*replResult, error) {
	return &replResult{Value: "fine"}, nil
}
func (s *countedRepl) Close() { s.alive.Add(-1) }

// Closing doesn't wait for what the page is doing: a call in flight ends
// with its session, and a browser still starting is closed once it has.
func TestReplCloseEndsWhatIsUnderWay(t *testing.T) {
	t.Run("a call", func(t *testing.T) {
		s := &heldRepl{hold: make(chan struct{}), in: make(chan struct{}, 1)}
		call := replPool(t, func() (replSession, error) { return s, nil })
		done := make(chan error, 1)
		go func() { _, err := call("a"); done <- err }()
		<-s.in
		began := time.Now()
		CloseAllReplSessions()
		if err := <-done; !errors.Is(err, errReplClosed) {
			t.Errorf("the call said %v", err)
		}
		if took := time.Since(began); took > 15*time.Second {
			t.Errorf("closing waited %s for the call", took) // whose own end is at 30s
		}
		if !s.closed.Load() {
			t.Error("its browser is open")
		}
	})
	t.Run("a start", func(t *testing.T) {
		begun, goOn := make(chan struct{}), make(chan struct{})
		s := &heldRepl{}
		call := replPool(t, func() (replSession, error) { close(begun); <-goOn; return s, nil })
		done := make(chan error, 1)
		go func() { _, err := call("a"); done <- err }()
		<-begun
		CloseAllReplSessions()
		close(goOn)
		if err := <-done; !errors.Is(err, errReplClosed) {
			t.Errorf("the call said %v", err)
		}
		if !s.closed.Load() {
			t.Error("the browser that was starting is open")
		}
	})
}

// The pipe Chrome is spoken to over: messages whole however they are cut,
// and a wait that ends when its context, or Chrome, does.
func TestCDPPipe(t *testing.T) {
	pipe := func(t *testing.T) (p *cdpPipe, chromeIn, chromeOut *os.File) {
		p, its, err := openCDPPipes()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close(); its.Close() })
		return p, its.hears, its.says
	}
	t.Run("messages", func(t *testing.T) {
		p, _, says := pipe(t)
		big := bytes.Repeat([]byte("x"), 300<<10)
		go func() {
			says.Write([]byte("one\x00tw"))
			says.Write([]byte("o\x00"))
			says.Write(append(big, 0))
		}()
		for _, want := range [][]byte{[]byte("one"), []byte("two"), big} {
			if got, err := p.Recv(t.Context()); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("read %d bytes, %v; want %d", len(got), err, len(want))
			}
		}
	})
	t.Run("told", func(t *testing.T) {
		p, hears, _ := pipe(t)
		if err := p.Send(t.Context(), []byte("hello")); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 6)
		if _, err := io.ReadFull(hears, b); err != nil || string(b) != "hello\x00" {
			t.Errorf("Chrome heard %q, %v", b, err)
		}
	})
	t.Run("a wait given up", func(t *testing.T) {
		p, _, _ := pipe(t)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := p.Recv(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("read: %v", err)
		}
		ctx, cancel = context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		// more than a pipe holds, with nobody reading
		if err := p.Send(ctx, make([]byte, 4<<20)); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("write: %v", err)
		}
	})
	t.Run("Chrome gone", func(t *testing.T) {
		p, _, says := pipe(t)
		page := newCDPPage(p, previewedAt)
		defer page.close()
		says.Close()
		if _, err := page.call(t.Context(), "Page.enable", nil); err == nil {
			t.Error("a browser that is gone answered")
		}
	})
}

// The browser alone is given its ends: another process started while they are
// open holds neither, so the browser's end is seen while that one runs on.
func TestChromeEndsGoToChromeAlone(t *testing.T) {
	if ends := os.Getenv("MAGPIE_TEST_CHROME_ENDS"); ends != "" {
		chromeEndsChild(ends)
	}
	p, its, err := openCDPPipes()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	start := func(ends string, give func(*exec.Cmd)) (*exec.Cmd, io.WriteCloser) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestChromeEndsGoToChromeAlone$")
		cmd.Env = append(os.Environ(), "MAGPIE_TEST_CHROME_ENDS="+ends)
		give(cmd)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "up\n" {
			t.Fatalf("the child said %q, %v", line, err)
		}
		return cmd, in
	}
	start("none", func(*exec.Cmd) {})
	chrome, _ := start(strings.Join(its.args(), " "), its.give)
	start("none", func(*exec.Cmd) {})
	its.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := p.Send(ctx, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Recv(ctx); err != nil || string(got) != "heard hello" {
		t.Fatalf("it answered %q, %v", got, err)
	}
	chrome.Process.Kill()
	if got, err := p.Recv(ctx); err == nil || ctx.Err() != nil {
		t.Errorf("its end wasn't seen: %q, %v", got, err)
	}
}

// chromeEndsChild is a process of that test: the browser, which answers one
// message on the ends its arguments name, or another that has none. Neither
// ends before it is killed, or the test is.
func chromeEndsChild(ends string) {
	fmt.Println("up")
	if ends != "none" {
		hears, says := uintptr(3), uintptr(4)
		if _, at, ok := strings.Cut(ends, "io-pipes="); ok {
			fmt.Sscanf(at, "%d,%d", &hears, &says)
		}
		msg, _ := bufio.NewReader(os.NewFile(hears, "hears")).ReadString(0)
		io.WriteString(os.NewFile(says, "says"), "heard "+msg)
	}
	io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// A browser that starts and never says a word is ended with what it started,
// its profile with it, and what it wrote is told.
func TestHeadlessBrowserThatSaysNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	bin, pids := filepath.Join(dir, "chrome"), filepath.Join(dir, "pids")
	script := "#!/bin/sh\nsleep 40 &\necho $$ $! > '" + pids + "'\necho 'no display' >&2\nwait\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	began := time.Now()
	failed := make(chan error, 1)
	go func() { _, err := startHeadlessBrowser(ctx, bin, previewedAt); failed <- err }()
	var both []int
	within(t, "the browser's start", func() bool {
		b, _ := os.ReadFile(pids)
		both = nil
		for _, f := range strings.Fields(string(b)) {
			n, _ := strconv.Atoi(f)
			both = append(both, n)
		}
		return len(both) == 2 && strings.HasSuffix(string(b), "\n")
	})
	time.Sleep(50 * time.Millisecond) // for its words to have come
	cancel()
	if err := <-failed; err == nil || !strings.Contains(err.Error(), "no display") {
		t.Errorf("it said %v", err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("its end took %s", took)
	}
	for _, pid := range both {
		within(t, "the end of what it started", func() bool { return !alive(pid) })
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "magpie-artifact-browser-*")); len(left) > 0 {
		t.Errorf("left %q", left)
	}
}

// A browser that ends as it starts closes its pipe before it says why, or
// closes it and never ends: what it said is told all the same, and none is
// left running.
func TestHeadlessBrowserSaysItsLastWords(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script")
	}
	for name, then := range map[string]string{
		"ends":     "sleep 0.3; echo 'no display' >&2; exit 1",
		"stays on": "echo 'no display' >&2; exec sleep 60",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			bin, pidFile := filepath.Join(dir, "chrome"), filepath.Join(dir, "pid")
			script := "#!/bin/sh\necho $$ > '" + pidFile + "'\nexec 3<&- 4>&-\n" + then + "\n"
			if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			_, err := startHeadlessBrowser(t.Context(), bin, previewedAt)
			if err == nil || !strings.Contains(err.Error(), "no display") {
				t.Errorf("it said %v", err)
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("its end took %s", took)
			}
			b, _ := os.ReadFile(pidFile)
			pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			if pid == 0 || alive(pid) {
				t.Errorf("pid %d is still there", pid)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, "magpie-artifact-browser-*")); len(left) > 0 {
				t.Errorf("left %q", left)
			}
		})
	}
}

// Only a browser that let go of magpie is given time to end by itself. One
// whose page opens, and one that answers with an error and runs on, are never
// waited for: that wait is an hour here.
func TestHeadlessBrowserStillThereIsNotWaitedFor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script")
	}
	grace := proc.OutputGrace
	proc.OutputGrace = time.Hour
	t.Cleanup(func() { proc.OutputGrace = grace })
	for name, refuses := range map[string]string{"opens": "", "answers with an error": "Target.getTargets"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			at := func(name string) string { return filepath.Join(dir, name) }
			// what it is told and what it says go by the test's own pipes
			script := "#!/bin/sh\ncd '" + dir + "'\nmkfifo heard says\necho 'no display' >&2\necho $$ > pid\n" +
				"cat <&3 >heard &\nexec cat <says >&4\n"
			if err := os.WriteFile(at("chrome"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			type started struct {
				b   *headlessBrowser
				err error
			}
			start := make(chan started, 1)
			go func() {
				b, err := startHeadlessBrowser(t.Context(), at("chrome"), previewedAt)
				start <- started{b, err}
			}()
			pid := 0
			within(t, "the browser's start", func() bool {
				b, _ := os.ReadFile(at("pid"))
				pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
				return pid != 0 && strings.HasSuffix(string(b), "\n")
			})
			heard, err := os.Open(at("heard"))
			if err != nil {
				t.Fatal(err)
			}
			defer heard.Close()
			says, err := os.OpenFile(at("says"), os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer says.Close()
			c := &fakeCDP{t: t, worlds: []string{"about:blank"}, pipe: says, refuses: refuses}
			go func() {
				for r := bufio.NewReader(heard); ; {
					raw, err := r.ReadBytes(0)
					if err != nil {
						return
					}
					c.told(raw[:len(raw)-1])
				}
			}()
			var got started
			select {
			case got = <-start:
			case <-time.After(30 * time.Second):
				t.Fatal("a browser that is still there was waited for")
			}
			if refuses != "" {
				if got.err == nil || !strings.Contains(got.err.Error(), "not allowed: no display") {
					t.Errorf("it said %v", got.err)
				}
			} else if got.err != nil {
				t.Errorf("it didn't open: %v", got.err)
			} else {
				if !alive(pid) {
					t.Error("it has ended with its page open")
				}
				got.b.Close()
			}
			within(t, "the browser's end", func() bool { return !alive(pid) })
		})
	}
}

// A real Chromium, named by $MAGPIE_BROWSER_CHROME: it is spoken to over a
// pipe alone, evaluates in the artifact and not in a page it went to, and is
// gone, profile and all, once closed.
func TestHeadlessBrowserForReal(t *testing.T) {
	chrome := os.Getenv("MAGPIE_BROWSER_CHROME")
	if chrome == "" {
		t.Skip("MAGPIE_BROWSER_CHROME names no Chromium")
	}
	artifacts(t)
	CloseAllReplSessions()
	t.Cleanup(CloseAllReplSessions)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp) // Windows' own name for it
	if runtime.GOOS == "windows" {
		// a browser that can't find where profiles are kept takes any for
		// the user's own, and lets nobody drive it
		if err := os.MkdirAll(filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Local"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	was := artifactCheckBrowser
	artifactCheckBrowser = func() string { return chrome }
	t.Cleanup(func() { artifactCheckBrowser = was })
	// A machine's first start reads the browser from its disk, which can take
	// a busy CI runner longer than magpie waits for one (#11643). It is made
	// here, with room, and how long it took is said: the starts after it have
	// magpie's own limit.
	func() {
		defer func(was time.Duration) { cdpStartFor = was }(cdpStartFor)
		cdpStartFor = 3 * time.Minute
		began := time.Now()
		first, err := startHeadlessBrowser(t.Context(), chrome, "about:blank")
		if err != nil {
			t.Fatalf("the first start, after %v: %v", time.Since(began).Round(time.Millisecond), err)
		}
		t.Logf("the first start took %v", time.Since(began).Round(time.Millisecond))
		first.Close()
	}()
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<!doctype html><title>Magpie</title><p>the user's own page")
	}))
	defer other.Close()

	page := func(body string) string {
		art, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Real</title>" + body)})
		if err != nil {
			t.Fatal(err)
		}
		return art.ID
	}

	repl := func(args map[string]any) (string, error) {
		b, _ := json.Marshal(args)
		return artifactReplToolCall(t.Context(), &artifactCaller{}, b)
	}
	check := func(args map[string]any) (string, error) {
		b, _ := json.Marshal(args)
		var a artifactArgs
		if err := json.Unmarshal(b, &a); err != nil {
			t.Fatal(err)
		}
		return artifactCheckToolCall(t.Context(), &artifactCaller{}, a)
	}
	profiles := func() []string {
		p, _ := filepath.Glob(filepath.Join(os.TempDir(), "magpie-artifact-browser-*"))
		return p
	}

	id := page(`<p id=n>0</p><button onclick="n.textContent=+n.textContent+1;console.log('clicked')">+</button>`)
	for i, want := range []string{`"value": "1"`, `"value": "2"`} {
		if said, err := repl(map[string]any{"id": id, "action": "click", "selector": "button"}); err != nil || !strings.Contains(said, `"clicked"`) {
			t.Fatalf("click %d: %v\n%s", i, err, said)
		}
		if said, err := repl(map[string]any{"id": id, "action": "eval", "expression": "document.querySelector('#n').textContent"}); err != nil || !strings.Contains(said, want) {
			t.Fatalf("after click %d: %v\n%s", i, err, said)
		}
	}
	if said, err := repl(map[string]any{"id": id, "action": "eval", "expression": "nothing.here"}); err != nil || !strings.Contains(said, "ReferenceError") {
		t.Errorf("a throw: %v\n%s", err, said)
	}
	if said, err := repl(map[string]any{"id": id, "action": "eval", "expression": "self.origin"}); err != nil || !strings.Contains(said, `"value": "null"`) {
		t.Errorf("its origin: %v\n%s", err, said)
	}
	for _, p := range profiles() {
		if _, err := os.Stat(filepath.Join(p, "DevToolsActivePort")); err == nil {
			t.Error("the browser listens on a debugging port")
		}
	}
	if n := len(profiles()); n != 1 {
		t.Errorf("%d browsers for one session", n)
	}

	// it sends itself to another of this computer's servers
	if _, err := repl(map[string]any{"id": id, "action": "eval", "expression": fmt.Sprintf("location = %q; 1", other.URL)}); err != nil && !errors.Is(err, errLeftArtifact) {
		t.Errorf("leaving: %v", err)
	}
	within(t, "the page's leaving", func() bool { return asked.Load() > 0 })
	said, err := repl(map[string]any{"id": id, "action": "eval", "expression": "document.title", "wait_ms": 500})
	if strings.Contains(said, "Magpie") {
		t.Errorf("evaluated in a page that isn't the artifact:\n%s", said)
	}
	if err == nil && !strings.Contains(said, "Real") {
		t.Errorf("neither the artifact nor a refusal: %s", said)
	}
	CloseAllReplSessions()
	within(t, "the end of the sessions' profiles", func() bool { return len(profiles()) == 0 })

	// a preview of a page that does so as it opens
	id = page(fmt.Sprintf("<script>location = %q</script>", other.URL))
	said, err = check(map[string]any{"id": id, "action": "preview", "widths": []int{400}})
	if err != nil || strings.Contains(said, "Magpie") || !strings.Contains(said, errLeftArtifact.Error()) || !strings.Contains(said, `"ok": false`) {
		t.Errorf("the preview of a page that left: %v\n%s", err, said)
	}
	// and of one that stays, a download of its own not saved
	id = page(`<h1>hello</h1><script>console.error("boom"); const a = document.createElement("a"); a.download = "magpie-test-download.txt"; a.href = "data:text/plain,x"; a.click()</script>`)
	said, err = check(map[string]any{"id": id, "action": "preview", "widths": []int{400, 1280}})
	if err != nil || strings.Count(said, `"title": "Real"`) != 2 || !strings.Contains(said, "boom") {
		t.Errorf("a preview: %v\n%s", err, said)
	}
	if home, err := os.UserHomeDir(); err == nil {
		if _, err := os.Stat(filepath.Join(home, "Downloads", "magpie-test-download.txt")); err == nil {
			t.Error("the preview saved a file for the page")
		}
	}
	if left := profiles(); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}
