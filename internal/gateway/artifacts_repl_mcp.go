package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/jsonlay"
)

// Agent MCP tool `artifact_repl` (non-always-loaded, parity with Claude's
// AppifactRepl): maintains a bounded pool of persistent, stateful headless
// browser sessions per artifact so consecutive click/type/eval/query calls
// preserve live DOM and JavaScript state across steps (with real read-only
// db, /_blob/ assets, and /a/_libs/*).

const (
	artifactReplTool        = "artifact_repl"
	artifactReplMaxSessions = 4
)

// artifactReplIdleTTL is how long a session stays after its last call; a
// variable so a test needn't wait for it.
var artifactReplIdleTTL = 5 * time.Minute

type replResult struct {
	Value          any      `json:"value,omitempty"`
	Console        []string `json:"console,omitempty"`
	Errors         []string `json:"errors,omitempty"`
	ScreenshotPath string   `json:"screenshot_path,omitempty"`
}

// replSession represents one stateful headless browser session for an artifact.
type replSession interface {
	Eval(ctx context.Context, expression string, waitMs int, out *artifactOut) (*replResult, error)
	Close()
}

type replSessionKey struct {
	artID   string
	version int
	width   int
	theme   string
	name    string
}

type replSessionEntry struct {
	key  replSessionKey
	id   string
	sess replSession
	srv  *httptest.Server
	ctx  context.Context // ends with the session, and a call in it does too
	stop context.CancelFunc

	callMu sync.Mutex // one call at a time
	steps  int
	closed bool

	// the pool's, under its mu
	uses   int // calls that hold it, or wait to
	lastAt time.Time
	idle   *time.Timer
}

func (e *replSessionEntry) teardown() {
	e.stop()
	e.callMu.Lock()
	defer e.callMu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	e.sess.Close()
	e.srv.Close()
}

func teardownAll(all []*replSessionEntry) {
	for _, e := range all {
		e.teardown()
	}
}

// eval runs one call in the session, which ends early if the session does.
func (e *replSessionEntry) eval(ctx context.Context, expression string, waitMs int, out *artifactOut) (*replResult, int, error) {
	e.callMu.Lock()
	defer e.callMu.Unlock()
	if e.closed || e.ctx.Err() != nil {
		return nil, 0, errReplClosed
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(e.ctx, cancel)()
	res, err := e.sess.Eval(ctx, expression, waitMs, out)
	if err != nil {
		if e.ctx.Err() != nil {
			err = errReplClosed
		}
		return nil, 0, err
	}
	e.steps++
	return res, e.steps, nil
}

var errReplClosed = errors.New("repl session was closed; retry")

// replSessionPool keeps the sessions between calls: at most
// artifactReplMaxSessions browsers, the ones being started included, each
// closed once no call has used it for artifactReplIdleTTL.
type replSessionPool struct {
	mu       sync.Mutex
	entries  map[replSessionKey]*replSessionEntry
	starting map[replSessionKey]chan struct{} // closed once that start is over
	seq      int64
	closes   int // how often everything was closed
}

var (
	globalReplPool = &replSessionPool{
		entries:  map[replSessionKey]*replSessionEntry{},
		starting: map[replSessionKey]chan struct{}{},
	}
	// artifactReplCDP is a legacy one-shot test hook kept for compatibility with
	// existing unit tests; when set to a custom function it overrides the pool.
	artifactReplCDP        func(ctx context.Context, pageURL, expression string, width int, theme string, waitMs int, out *artifactOut) (*replResult, error)
	artifactReplNewSession = newCDPReplSession
)

// CloseAllReplSessions tears down every live artifact_repl browser session,
// and one being started once it has.
func CloseAllReplSessions() {
	globalReplPool.closeAll()
}

func (p *replSessionPool) closeAll() {
	p.mu.Lock()
	p.closes++
	all := p.takeLocked(func(replSessionKey) bool { return true })
	p.mu.Unlock()
	teardownAll(all)
}

func (p *replSessionPool) closeArtifact(artID, name string) int {
	p.mu.Lock()
	victims := p.takeLocked(func(k replSessionKey) bool {
		return k.artID == artID && (name == "" || k.name == name)
	})
	p.mu.Unlock()
	teardownAll(victims)
	return len(victims)
}

// takeLocked takes the sessions which holds for out of the pool, for the
// caller to tear down once it has let go of mu.
func (p *replSessionPool) takeLocked(which func(replSessionKey) bool) []*replSessionEntry {
	var taken []*replSessionEntry
	for k, e := range p.entries {
		if which(k) {
			taken = append(taken, e)
			p.removeLocked(e)
		}
	}
	return taken
}

func (p *replSessionPool) removeLocked(e *replSessionEntry) {
	delete(p.entries, e.key)
	if e.idle != nil {
		e.idle.Stop()
	}
}

// roomLocked makes room for one more browser, out of the sessions no call is
// in, the one unused longest first.
func (p *replSessionPool) roomLocked() (taken []*replSessionEntry, ok bool) {
	for len(p.entries)+len(p.starting) >= artifactReplMaxSessions {
		var oldest *replSessionEntry
		for _, e := range p.entries {
			if e.uses == 0 && (oldest == nil || e.lastAt.Before(oldest.lastAt)) {
				oldest = e
			}
		}
		if oldest == nil {
			return taken, false
		}
		p.removeLocked(oldest)
		taken = append(taken, oldest)
	}
	return taken, true
}

// acquire is the session for a call, which has to release it: one that is
// there, or a new one. Two calls that want the same one share its start.
func (p *replSessionPool) acquire(ctx context.Context, art *artifact.Artifact, v *artifact.Version, width int, theme, name string, reset bool) (*replSessionEntry, bool, error) {
	key := replSessionKey{artID: art.ID, version: v.N, width: width, theme: theme, name: name}
	var id string
	var closes int
	for started := make(chan struct{}); id == ""; {
		p.mu.Lock()
		// Always drop older versions of the same artifact/session name so edits take effect.
		old := p.takeLocked(func(k replSessionKey) bool {
			return k.artID == art.ID && k.name == name && (k.version != v.N || reset && k == key)
		})
		if e := p.entries[key]; e != nil {
			e.uses++
			if e.idle != nil {
				e.idle.Stop()
			}
			p.mu.Unlock()
			teardownAll(old)
			return e, true, nil
		}
		if other := p.starting[key]; other != nil {
			p.mu.Unlock()
			teardownAll(old)
			select {
			case <-other:
			case <-ctx.Done():
				return nil, false, ctx.Err()
			}
			reset = false // what it started is new
			continue
		}
		idle, ok := p.roomLocked()
		if ok {
			p.starting[key] = started
			p.seq++
			id, closes = fmt.Sprintf("repl_%d", p.seq), p.closes
			defer func() {
				p.mu.Lock()
				if p.starting[key] == started {
					delete(p.starting, key)
				}
				p.mu.Unlock()
				close(started)
			}()
		}
		p.mu.Unlock()
		teardownAll(append(old, idle...))
		if !ok {
			return nil, false, fmt.Errorf("%d artifact_repl sessions are at work already; try again when one is done", artifactReplMaxSessions)
		}
	}

	h, home, err := artifactPreviewHandler(art, v, theme)
	if err != nil {
		return nil, false, err
	}
	srv := httptest.NewServer(h)
	sess, err := artifactReplNewSession(ctx, srv.URL+home, width, theme)
	if err != nil {
		srv.Close()
		return nil, false, err
	}
	e := &replSessionEntry{key: key, id: id, sess: sess, srv: srv, uses: 1, lastAt: time.Now()}
	e.ctx, e.stop = context.WithCancel(context.Background())

	p.mu.Lock()
	gone := p.closes != closes
	if !gone {
		// in the same hold, as roomLocked counts both: one just started,
		// counted twice, had another call told that there is no room
		delete(p.starting, key)
		p.entries[key] = e
	}
	p.mu.Unlock()
	if gone {
		e.teardown()
		return nil, false, errReplClosed
	}
	return e, false, nil
}

// release ends a call's hold on its session, which closes by itself once it
// has gone unused for artifactReplIdleTTL.
func (p *replSessionPool) release(e *replSessionEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e.uses--
	e.lastAt = time.Now()
	if e.uses == 0 && p.entries[e.key] == e {
		e.idle = time.AfterFunc(artifactReplIdleTTL, func() { p.expire(e) })
	}
}

func (p *replSessionPool) expire(e *replSessionEntry) {
	p.mu.Lock()
	// a call may have come as the timer went off
	unused := p.entries[e.key] == e && e.uses == 0 && time.Since(e.lastAt) >= artifactReplIdleTTL
	if unused {
		p.removeLocked(e)
	}
	p.mu.Unlock()
	if unused {
		e.teardown()
	}
}

func (p *replSessionPool) drop(e *replSessionEntry) {
	p.mu.Lock()
	if p.entries[e.key] == e {
		p.removeLocked(e)
	}
	p.mu.Unlock()
	e.teardown()
}

func artifactReplToolDef(ref map[string]any) map[string]any {
	return map[string]any{
		"name":  artifactReplTool,
		"title": "Artifact interactive REPL",
		"description": "Runs stateful interactive browser inspection against a rendered artifact (with real read-only db, assets and offline libs). " +
			"Consecutive calls reuse the same live browser tab and DOM/JS state until reset, closed, idle for 5m, or the artifact version changes. " +
			"action: eval (evaluate JS expression and return JSON value), query (inspect CSS selector text/html/attrs/rect), " +
			"click (click CSS selector), type (fill input/textarea selector with text), state (title, text length, console and errors), close (shut down session).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":         ref,
				"action":     map[string]any{"type": "string", "enum": []string{"eval", "query", "click", "type", "state", "close"}},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "Optional version number (default latest)"},
				"session":    map[string]any{"type": "string", "description": "Optional named REPL session (default \"default\")"},
				"reset":      map[string]any{"type": "boolean", "description": "Start a fresh browser tab instead of reusing existing DOM/JS state"},
				"expression": map[string]any{"type": "string", "description": "JavaScript expression or async IIFE to evaluate (for eval)"},
				"selector":   map[string]any{"type": "string", "description": "CSS selector (for query, click, type)"},
				"text":       map[string]any{"type": "string", "description": "Text to type into selector (for type)"},
				"width":      map[string]any{"type": "integer", "minimum": 240, "maximum": 3840, "description": "Viewport width (default 1280)"},
				"theme":      map[string]any{"type": "string", "enum": []string{"light", "dark"}, "description": "Color scheme (default light)"},
				"wait_ms":    map[string]any{"type": "integer", "minimum": 0, "maximum": 5000, "description": "Settle time in ms (default 300 on first load, 50 on reused steps)"},
				"out_dir":    map[string]any{"type": "string", "description": "Optional folder to save a PNG screenshot after running"},
			},
			"required": []string{"id", "action"},
		},
		"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
	}
}

func artifactReplToolCall(ctx context.Context, c *artifactCaller, rawArgs json.RawMessage) (string, error) {
	var in struct {
		ID         string `json:"id"`
		Action     string `json:"action"`
		Version    int    `json:"version"`
		Session    string `json:"session"`
		Reset      bool   `json:"reset"`
		Expression string `json:"expression"`
		Selector   string `json:"selector"`
		Text       string `json:"text"`
		Width      int    `json:"width"`
		Theme      string `json:"theme"`
		WaitMs     int    `json:"wait_ms"`
		OutDir     string `json:"out_dir"`
	}
	if err := json.Unmarshal(rawArgs, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	art, n, err := artifactNamed(artifactArgs{ID: in.ID, Version: flexCount(in.Version)})
	if err != nil {
		return "", err
	}
	v := art.Version(n)
	action := strings.ToLower(strings.TrimSpace(in.Action))
	sessName := strings.TrimSpace(in.Session)
	if sessName == "" {
		sessName = "default"
	}
	if action == "close" {
		closed := globalReplPool.closeArtifact(art.ID, strings.TrimSpace(in.Session))
		b, err := json.MarshalIndent(map[string]any{
			"id":      art.ID,
			"action":  "close",
			"closed":  closed,
			"session": sessName,
		}, "", "  ")
		return string(b), err
	}

	var jsExpr string
	switch action {
	case "eval":
		if strings.TrimSpace(in.Expression) == "" {
			return "", errors.New("eval requires expression")
		}
		jsExpr = in.Expression
	case "query":
		if strings.TrimSpace(in.Selector) == "" {
			return "", errors.New("query requires selector")
		}
		selJSON, _ := json.Marshal(in.Selector)
		jsExpr = fmt.Sprintf(`(() => {
			const els = Array.from(document.querySelectorAll(%s)).slice(0, 25);
			return els.map((el) => {
				const r = el.getBoundingClientRect();
				const attrs = {};
				for (const a of el.attributes || []) attrs[a.name] = a.value;
				return { tag: el.tagName.toLowerCase(), text: (el.innerText || el.textContent || "").slice(0, 500), html: (el.innerHTML || "").slice(0, 500), attrs, rect: { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) } };
			});
		})()`, string(selJSON))
	case "click":
		if strings.TrimSpace(in.Selector) == "" {
			return "", errors.New("click requires selector")
		}
		selJSON, _ := json.Marshal(in.Selector)
		jsExpr = fmt.Sprintf(`(async () => {
			const el = document.querySelector(%s);
			if (!el) throw new Error("selector not found: " + %s);
			el.click();
			await new Promise((r) => setTimeout(r, 80));
			return { clicked: true, tag: el.tagName.toLowerCase(), text: (el.innerText || el.textContent || "").slice(0, 200) };
		})()`, string(selJSON), string(selJSON))
	case "type":
		if strings.TrimSpace(in.Selector) == "" {
			return "", errors.New("type requires selector")
		}
		selJSON, _ := json.Marshal(in.Selector)
		txtJSON, _ := json.Marshal(in.Text)
		jsExpr = fmt.Sprintf(`(async () => {
			const el = document.querySelector(%s);
			if (!el) throw new Error("selector not found: " + %s);
			el.focus();
			el.value = %s;
			el.dispatchEvent(new Event("input", { bubbles: true }));
			el.dispatchEvent(new Event("change", { bubbles: true }));
			await new Promise((r) => setTimeout(r, 50));
			return { typed: true, value: el.value };
		})()`, string(selJSON), string(selJSON), string(txtJSON))
	case "state":
		jsExpr = `(() => ({
			title: document.title || "",
			bodyTextLength: (document.body && document.body.innerText || "").length,
			bodyPreview: (document.body && document.body.innerText || "").slice(0, 800),
			horizontalOverflow: document.documentElement.scrollWidth > window.innerWidth,
			elements: document.querySelectorAll("*").length,
		}))()`
	default:
		return "", fmt.Errorf("unknown action %q: use eval, query, click, type, state, or close", in.Action)
	}

	width := in.Width
	if width < 240 || width > 3840 {
		width = 1280
	}
	theme := strings.ToLower(strings.TrimSpace(in.Theme))
	if theme != "dark" {
		theme = "light"
	}
	var out *artifactOut
	if strings.TrimSpace(in.OutDir) != "" {
		if out, err = c.outDir(in.OutDir); err != nil {
			return "", err
		}
		defer out.Close()
	}

	// Legacy one-shot test hook support.
	if artifactReplCDP != nil {
		waitMs := in.WaitMs
		if waitMs <= 0 {
			waitMs = 300
		}
		if waitMs > 5000 {
			waitMs = 5000
		}
		h, home, err := artifactPreviewHandler(art, v, theme)
		if err != nil {
			return "", err
		}
		srv := httptest.NewServer(h)
		defer srv.Close()
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res, err := artifactReplCDP(rctx, srv.URL+home, jsExpr, width, theme, waitMs, out)
		if err != nil {
			return "", err
		}
		b, err := jsonlay.Marshal(map[string]any{
			"id":      art.ID,
			"version": v.N,
			"action":  action,
			"reused":  false,
			"steps":   1,
			"result":  res,
		}, "  ", answerLaidMost)
		return string(b), err
	}

	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	entry, reused, err := globalReplPool.acquire(rctx, art, v, width, theme, sessName, in.Reset)
	if err != nil {
		return "", err
	}
	defer globalReplPool.release(entry)
	waitMs := in.WaitMs
	if waitMs <= 0 {
		if reused {
			waitMs = 50
		} else {
			waitMs = 300
		}
	}
	if waitMs > 5000 {
		waitMs = 5000
	}

	res, steps, err := entry.eval(rctx, jsExpr, waitMs, out)
	if err != nil {
		// Drop broken session so the next call recovers cleanly.
		globalReplPool.drop(entry)
		return "", err
	}
	b, err := jsonlay.Marshal(map[string]any{
		"id":         art.ID,
		"version":    v.N,
		"session":    sessName,
		"session_id": entry.id,
		"reused":     reused,
		"steps":      steps,
		"action":     action,
		"result":     res,
	}, "  ", answerLaidMost)
	return string(b), err
}

// cdpReplSession keeps one headless browser open at the artifact, so
// multiple REPL evaluations share live DOM and JavaScript state.
type cdpReplSession struct {
	browser *headlessBrowser
	page    *cdpPage
	theme   string
	opened  bool
}

func newCDPReplSession(ctx context.Context, pageURL string, width int, theme string) (replSession, error) {
	bin := artifactCheckBrowser()
	if bin == "" {
		return nil, errors.New("no local Chrome or Chromium binary found for artifact_repl")
	}
	b, err := startHeadlessBrowser(ctx, bin, pageURL)
	if err != nil {
		return nil, err
	}
	if err := b.page.look(ctx, width, 900, width < 600, theme); err != nil {
		b.Close()
		return nil, err
	}
	return &cdpReplSession{browser: b, page: b.page, theme: theme}, nil
}

func (s *cdpReplSession) Eval(ctx context.Context, expression string, waitMs int, out *artifactOut) (*replResult, error) {
	if !s.opened {
		if err := s.page.open(ctx); err != nil {
			return nil, err
		}
		s.opened = true
	}
	s.page.pause(ctx, time.Duration(waitMs)*time.Millisecond)
	got, err := s.page.evaluate(ctx, expression)
	if err != nil {
		return nil, err
	}
	var png []byte
	if out != nil {
		if png, err = s.page.screenshot(ctx); errors.Is(err, errLeftArtifact) {
			return nil, err
		}
	}
	lines := s.page.take()
	// what the expression came to may be of where it sent the page
	if _, err := s.page.here(ctx); err != nil {
		return nil, err
	}
	res := &replResult{Console: lines.console, Errors: lines.thrown}
	if len(got.Value) > 0 && string(got.Value) != "null" {
		res.Value = got.Value
	}
	if got.Threw != "" {
		res.Errors = append(res.Errors, got.Threw)
	}
	if png != nil {
		if saved, err := out.write("repl-"+s.theme+".png", png, true); err == nil {
			res.ScreenshotPath = saved
		}
	}
	return res, nil
}

func (s *cdpReplSession) Close() { s.browser.Close() }
