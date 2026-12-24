package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/proc"
)

// The headless browser artifact_check and artifact_repl look at a page in.
// It is held to two things.
//
// It answers to magpie alone. A debugging port on loopback is anyone's on
// this computer, and whoever drives it reads files and sites as this user, so
// where the system has them Chrome's messages go over two pipes that only
// magpie holds. Chrome also ends by itself once they close, so none is left
// if magpie is killed. Windows still has the port (#11273).
//
// What is read of a page is the artifact's. A page, or an expression run in
// it, can send the tab to any address this computer reaches: magpie's own
// pages, which take a tab here for the user's, or a router's. So nothing is
// run or read once the tab isn't on the preview's own address.

const (
	cdpMaxMessage = 32 << 20
	cdpMaxLines   = 50
	cdpMaxLine    = 8 << 10
	// how long a browser may take to start, and a page to have a document
	cdpStartFor = 10 * time.Second
	cdpPageFor  = 3 * time.Second
)

// cdpByPipe is whether Chrome is spoken to over pipes, and not a port.
const cdpByPipe = runtime.GOOS != "windows"

// errLeftArtifact is what is said of a page that isn't the artifact's.
var errLeftArtifact = errors.New("the page went to another address, and only the artifact's own page is looked at here")

// cdpConn carries DevTools messages between magpie and one browser.
type cdpConn interface {
	Send(ctx context.Context, msg []byte) error
	Recv(ctx context.Context) ([]byte, error)
	Close()
}

type cdpSocket struct{ c *websocket.Conn }

func (s cdpSocket) Send(ctx context.Context, msg []byte) error {
	return s.c.Write(ctx, websocket.MessageText, msg)
}

func (s cdpSocket) Recv(ctx context.Context) ([]byte, error) {
	_, b, err := s.c.Read(ctx)
	return b, err
}

func (s cdpSocket) Close() { s.c.CloseNow() }

// cdpPipe is Chrome's --remote-debugging-pipe: it reads its messages on
// descriptor 3 and writes them on 4, each ended by a zero byte.
type cdpPipe struct {
	in    *os.File // what Chrome says
	out   *os.File // what it is told
	read  *bufio.Reader
	write sync.Mutex
}

func newCDPPipe(in, out *os.File) *cdpPipe {
	return &cdpPipe{in: in, out: out, read: bufio.NewReaderSize(in, 64<<10)}
}

func (p *cdpPipe) Send(ctx context.Context, msg []byte) error {
	p.write.Lock()
	defer p.write.Unlock()
	defer context.AfterFunc(ctx, func() { p.out.SetWriteDeadline(time.Unix(1, 0)) })()
	_, err := p.out.Write(append(msg, 0))
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (p *cdpPipe) Recv(ctx context.Context) ([]byte, error) {
	defer context.AfterFunc(ctx, func() { p.in.SetReadDeadline(time.Unix(1, 0)) })()
	var b []byte
	for {
		part, err := p.read.ReadSlice(0)
		b = append(b, part...)
		switch {
		case err == nil:
			return b[:len(b)-1], nil
		case !errors.Is(err, bufio.ErrBufferFull):
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return nil, err
		case len(b) > cdpMaxMessage:
			return nil, errors.New("the browser sent a message too large to read")
		}
	}
}

func (p *cdpPipe) Close() {
	p.in.Close()
	p.out.Close()
}

// stderrEnd keeps the end of what the browser wrote on stderr.
type stderrEnd struct {
	mu sync.Mutex
	b  []byte
}

func (l *stderrEnd) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b = append(l.b, p...)
	if over := len(l.b) - 4<<10; over > 0 {
		l.b = append(l.b[:0], l.b[over:]...)
	}
	return len(p), nil
}

func (l *stderrEnd) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(strings.ToValidUTF8(string(l.b), ""))
}

// headlessBrowser is a Chrome started for one preview, with a profile of its
// own.
type headlessBrowser struct {
	tree    *proc.Tree
	profile string
	said    stderrEnd
	page    *cdpPage
	once    sync.Once
	waited  sync.Once
	over    chan struct{} // ended's
}

// startHeadlessBrowser starts bin and takes hold of its page, which is for
// the preview at pageURL. The browser runs until Close; ctx is for the start.
func startHeadlessBrowser(ctx context.Context, bin, pageURL string) (_ *headlessBrowser, err error) {
	profile, err := os.MkdirTemp("", "magpie-artifact-browser-*")
	if err != nil {
		return nil, err
	}
	b := &headlessBrowser{profile: profile}
	defer func() {
		if err != nil {
			b.Close()
		}
	}()
	ctx, stop := context.WithTimeout(ctx, cdpStartFor)
	defer stop()

	cmd := proc.Command(bin, previewChromeArgs(profile)...)
	cmd.Stderr = &b.said
	cmd.WaitDelay = proc.OutputGrace
	var conn cdpConn
	if cdpByPipe {
		hears, told, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		said, says, err := os.Pipe()
		if err != nil {
			hears.Close()
			told.Close()
			return nil, err
		}
		cmd.ExtraFiles = []*os.File{hears, says} // its 3 and 4
		conn = newCDPPipe(said, told)
	}
	b.tree, err = proc.StartTree(cmd)
	for _, its := range cmd.ExtraFiles {
		its.Close() // the browser's alone now, so its end is seen here
	}
	if err != nil {
		if conn != nil {
			conn.Close()
		}
		return nil, fmt.Errorf("failed to start headless browser: %w", err)
	}
	if conn == nil {
		if conn, err = dialCDPPort(ctx, profile); err != nil {
			return nil, b.why(err)
		}
	}
	b.page = newCDPPage(conn, pageURL)
	if err := b.page.attach(ctx); err != nil {
		return nil, b.why(err)
	}
	return b, nil
}

// ended is closed once the browser has ended and what it said is read to
// its end, or for cmd's WaitDelay. It is asked only of one that is to end.
func (b *headlessBrowser) ended() <-chan struct{} {
	b.waited.Do(func() {
		b.over = make(chan struct{})
		go func() {
			_ = b.tree.Wait()
			close(b.over)
		}()
	})
	return b.over
}

// letGo is the error of a browser that closed its connection to magpie.
type letGo struct{ error }

func (e letGo) Unwrap() error { return e.error }

// why is err with what the browser said of it, once that is read to its
// end: the pipe of one that ends is seen closed before its last words have
// come. One that let go of magpie is ending by itself and has a moment to;
// any that still runs is ended here.
func (b *headlessBrowser) why(err error) error {
	if gone := (letGo{}); errors.As(err, &gone) {
		select {
		case <-b.ended():
		case <-time.After(proc.OutputGrace):
		}
	}
	b.tree.Kill()
	<-b.ended()
	if said := b.said.String(); said != "" {
		return fmt.Errorf("the headless browser didn't start: %w: %s", err, said)
	}
	return fmt.Errorf("the headless browser didn't start: %w", err)
}

// Close ends the browser with every process it started, and its profile goes
// with it.
func (b *headlessBrowser) Close() {
	b.once.Do(func() {
		if b.page != nil {
			b.page.close()
		}
		if b.tree != nil {
			b.tree.Kill()
			<-b.ended()
		}
		// a helper that is still ending can write into it as it goes
		for range 20 {
			if os.RemoveAll(b.profile) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}

// dialCDPPort connects to the page of a browser started with a debugging
// port, which it writes into its profile.
func dialCDPPort(ctx context.Context, profile string) (cdpConn, error) {
	for {
		if b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			if port, _, ok := strings.Cut(strings.TrimSpace(string(b)), "\n"); ok && port != "" {
				ws, err := cdpBrowserWSURL(ctx, strings.TrimSpace(port))
				if err != nil {
					return nil, err
				}
				conn, _, err := websocket.Dial(ctx, ws, nil)
				if err != nil {
					return nil, letGo{err}
				}
				conn.SetReadLimit(cdpMaxMessage)
				return cdpSocket{conn}, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// cdpBrowserWSURL is where the browser on port is spoken to.
func cdpBrowserWSURL(ctx context.Context, port string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/json/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return "", letGo{err}
	}
	defer resp.Body.Close()
	var v struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "", err
	}
	if v.WS == "" {
		return "", errors.New("it named no address to speak to it at")
	}
	return v.WS, nil
}

type cdpFrame struct {
	ID      int             `json:"id"`
	Session string          `json:"sessionId"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// cdpPage is the one page of a headless browser, opened at a preview and
// spoken to for as long as it is there.
type cdpPage struct {
	conn  cdpConn
	url   string // the preview's page
	stop  context.CancelFunc
	ended chan struct{} // the browser is gone, or was let go

	mu      sync.Mutex
	session string // Chrome's name for this connection's hold on the page
	nextID  int
	waiting map[int]chan cdpFrame
	frame   string // the page's own frame, whose documents follow each other
	world   string // where its newest document's JavaScript runs
	loaded  bool
	left    bool // it has been somewhere that isn't the preview
	lines   pageLines
}

// pageLines is what a page said and what went wrong in it, the first
// cdpMaxLines of each since they were last taken.
type pageLines struct {
	console, consoleErrors, consoleWarnings, thrown, failed []string
}

func newCDPPage(conn cdpConn, pageURL string) *cdpPage {
	ctx, stop := context.WithCancel(context.Background())
	p := &cdpPage{conn: conn, url: pageURL, stop: stop, ended: make(chan struct{}), waiting: map[int]chan cdpFrame{}}
	go func() {
		defer close(p.ended)
		for {
			raw, err := conn.Recv(ctx)
			if err != nil {
				return
			}
			var f cdpFrame
			if json.Unmarshal(raw, &f) == nil {
				p.got(f)
			}
		}
	}()
	return p
}

func (p *cdpPage) close() {
	p.stop()
	p.conn.Close()
	<-p.ended
}

func (p *cdpPage) got(f cdpFrame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if f.Method == "" {
		if ch := p.waiting[f.ID]; ch != nil {
			delete(p.waiting, f.ID)
			ch <- f
		}
		return
	}
	if f.Session != p.session {
		return
	}
	switch f.Method {
	case "Page.loadEventFired":
		p.loaded = true
	case "Page.frameNavigated":
		var e struct {
			Frame struct {
				ID, ParentID, URL, UnreachableURL string
			}
		}
		// a frame inside the page has a parent, and goes where it likes
		if json.Unmarshal(f.Params, &e) == nil && e.Frame.ParentID == "" {
			p.frame = e.Frame.ID
			if e.Frame.UnreachableURL != "" || !p.at(e.Frame.URL) {
				p.left = true
			}
		}
	case "Runtime.executionContextsCleared":
		p.world = ""
	case "Runtime.executionContextDestroyed":
		var e struct{ ExecutionContextUniqueID string }
		if json.Unmarshal(f.Params, &e) == nil && e.ExecutionContextUniqueID == p.world {
			p.world = ""
		}
	case "Runtime.executionContextCreated":
		var e struct {
			Context struct {
				UniqueID string
				AuxData  struct {
					IsDefault bool
					FrameID   string
				}
			}
		}
		if json.Unmarshal(f.Params, &e) == nil && e.Context.AuxData.IsDefault && e.Context.AuxData.FrameID == p.frame {
			p.world = e.Context.UniqueID
		}
	}
	if !p.left {
		p.lines.add(f.Method, f.Params)
	}
}

// take is what the page said since it was last asked.
func (p *cdpPage) take() pageLines {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.lines
	p.lines = pageLines{}
	return l
}

func (p *cdpPage) isLoaded() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loaded || p.left
}

// at reports whether address is on the preview's own server.
func (p *cdpPage) at(address string) bool {
	home, err := url.Parse(p.url)
	if err != nil {
		return false
	}
	u, err := url.Parse(address)
	return err == nil && u.Scheme == home.Scheme && u.Host == home.Host && u.User == nil
}

func (p *cdpPage) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	answer := make(chan cdpFrame, 1)
	p.mu.Lock()
	p.nextID++
	id := p.nextID
	p.waiting[id] = answer
	req := map[string]any{"id": id, "method": method}
	if p.session != "" {
		req["sessionId"] = p.session
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
	}()
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := p.conn.Send(ctx, b); err != nil {
		if ctx.Err() == nil {
			err = letGo{err}
		}
		return nil, err
	}
	select {
	case f := <-answer:
		if f.Error != nil {
			return nil, errors.New(f.Error.Message)
		}
		return f.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.ended:
		return nil, letGo{errors.New("the browser has ended")}
	}
}

// ask is call, its result read into v.
func (p *cdpPage) ask(ctx context.Context, method string, params, v any) error {
	raw, err := p.call(ctx, method, params)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// attach takes hold of the browser's page and has its events come here.
func (p *cdpPage) attach(ctx context.Context) error {
	// a page can start a download by itself, and headless Chrome would save
	// it with the user's own
	if _, err := p.call(ctx, "Browser.setDownloadBehavior", map[string]any{"behavior": "deny"}); err != nil {
		return err
	}
	target := ""
	for target == "" {
		var all struct {
			TargetInfos []struct{ TargetID, Type string }
		}
		if err := p.ask(ctx, "Target.getTargets", nil, &all); err != nil {
			return err
		}
		for _, t := range all.TargetInfos {
			if t.Type == "page" {
				target = t.TargetID
				break
			}
		}
		if target == "" && !p.pause(ctx, 50*time.Millisecond) {
			err := errors.New("it has no page")
			if ctx.Err() == nil {
				err = letGo{err}
			}
			return err
		}
	}
	var held struct{ SessionID string }
	if err := p.ask(ctx, "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, &held); err != nil {
		return err
	}
	p.mu.Lock()
	p.session = held.SessionID
	p.mu.Unlock()
	if _, err := p.call(ctx, "Page.enable", nil); err != nil {
		return err
	}
	// its frame is known before the first of its documents is told of
	var tree struct {
		FrameTree struct{ Frame struct{ ID string } }
	}
	if err := p.ask(ctx, "Page.getFrameTree", nil, &tree); err != nil {
		return err
	}
	p.mu.Lock()
	p.frame = tree.FrameTree.Frame.ID
	p.mu.Unlock()
	_, err := p.call(ctx, "Runtime.enable", nil)
	return err
}

// look has the page drawn at a size and in a theme.
func (p *cdpPage) look(ctx context.Context, width, height int, mobile bool, theme string) error {
	if _, err := p.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile,
	}); err != nil {
		return err
	}
	_, err := p.call(ctx, "Emulation.setEmulatedMedia", map[string]any{
		"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}},
	})
	return err
}

// open loads the preview's page, anew if it is there already.
func (p *cdpPage) open(ctx context.Context) error {
	p.mu.Lock()
	p.world, p.loaded = "", false
	p.mu.Unlock()
	var to struct{ ErrorText string }
	if err := p.ask(ctx, "Page.navigate", map[string]any{"url": p.url}, &to); err != nil {
		return err
	}
	if to.ErrorText != "" {
		return errors.New("the preview didn't open: " + to.ErrorText)
	}
	return nil
}

// pause waits for d, and reports whether the page is still to be had.
func (p *cdpPage) pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-p.ended:
		return false
	case <-time.After(d):
		return true
	}
}

// here is the JavaScript world of the artifact's page, to evaluate in. The
// document in it is asked for its address, which no page can put another
// name on, and Chrome gives each world an id of its own, so what is run by
// that id runs in this document or not at all.
func (p *cdpPage) here(ctx context.Context) (string, error) {
	for end := time.Now().Add(cdpPageFor); ; {
		p.mu.Lock()
		world, left := p.world, p.left
		p.mu.Unlock()
		if left {
			return "", errLeftArtifact
		}
		if world != "" {
			var at struct{ Result struct{ Value any } }
			err := p.ask(ctx, "Runtime.evaluate", map[string]any{
				"expression": "location.href", "returnByValue": true, "uniqueContextId": world,
			}, &at)
			if err == nil {
				if href, _ := at.Result.Value.(string); p.at(href) {
					return world, nil
				}
				p.mu.Lock()
				p.left = true
				p.mu.Unlock()
				return "", errLeftArtifact
			}
			// the document went as it was asked: the next one is
		}
		if !p.pause(ctx, 25*time.Millisecond) || time.Now().After(end) {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", errors.New("the page has no document to look at")
		}
	}
}

// evaluated is what an expression came to.
type evaluated struct {
	Value json.RawMessage
	Threw string
}

// evaluate runs expression in the artifact's page, and only there.
func (p *cdpPage) evaluate(ctx context.Context, expression string) (*evaluated, error) {
	world, err := p.here(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	if err := p.ask(ctx, "Runtime.evaluate", map[string]any{
		"expression": expression, "awaitPromise": true, "returnByValue": true, "uniqueContextId": world,
	}, &r); err != nil {
		// the page may have gone while it ran, and that is what to say
		if _, e := p.here(ctx); errors.Is(e, errLeftArtifact) {
			return nil, e
		}
		return nil, err
	}
	e := &evaluated{Value: r.Result.Value}
	if x := r.ExceptionDetails; x != nil {
		e.Threw = cmpOr(x.Exception.Description, x.Text)
	}
	return e, nil
}

// screenshot is the artifact's page as a PNG.
func (p *cdpPage) screenshot(ctx context.Context) ([]byte, error) {
	var shot struct{ Data []byte }
	if err := p.ask(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
		return nil, err
	}
	if len(shot.Data) == 0 {
		return nil, errors.New("the browser gave no picture")
	}
	// it is of whatever is there, and that is the artifact only if it
	// still is
	if _, err := p.here(ctx); err != nil {
		return nil, err
	}
	return shot.Data, nil
}

// add keeps what an event says of the page.
func (l *pageLines) add(method string, params json.RawMessage) {
	keep := func(lines *[]string, line string) {
		if len(*lines) < cdpMaxLines {
			*lines = append(*lines, clipText(line, cdpMaxLine))
		}
	}
	switch method {
	case "Runtime.consoleAPICalled":
		var e struct {
			Type string
			Args []struct {
				Value       any
				Description string
			}
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		parts := make([]string, 0, len(e.Args))
		for _, a := range e.Args {
			if a.Description != "" {
				parts = append(parts, a.Description)
			} else if a.Value != nil {
				parts = append(parts, fmt.Sprint(a.Value))
			}
		}
		line := strings.Join(parts, " ")
		keep(&l.console, line)
		switch e.Type {
		case "error":
			keep(&l.consoleErrors, line)
		case "warning":
			keep(&l.consoleWarnings, line)
		}
	case "Runtime.exceptionThrown":
		var e struct {
			ExceptionDetails struct {
				Text      string
				Exception struct{ Description string }
			}
		}
		if json.Unmarshal(params, &e) == nil {
			keep(&l.thrown, cmpOr(e.ExceptionDetails.Exception.Description, e.ExceptionDetails.Text))
		}
	case "Network.loadingFailed":
		var e struct{ ErrorText, Type string }
		if json.Unmarshal(params, &e) == nil {
			keep(&l.failed, strings.TrimSpace(e.Type+" "+e.ErrorText))
		}
	}
}
