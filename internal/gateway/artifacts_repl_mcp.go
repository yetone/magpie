package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
)

// Agent MCP tool `artifact_repl` (non-always-loaded, parity with Claude's
// AppifactRepl): maintains a bounded pool of persistent, stateful headless
// browser sessions per artifact so consecutive click/type/eval/query calls
// preserve live DOM and JavaScript state across steps (with real read-only
// db, /_blob/ assets, and /a/_libs/*).

const (
	artifactReplTool        = "artifact_repl"
	artifactReplMaxSessions = 4
	artifactReplIdleTTL     = 5 * time.Minute
)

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
	key    replSessionKey
	id     string
	sess   replSession
	srv    *httptest.Server
	lastAt time.Time
	steps  int
	callMu sync.Mutex
	closed bool
}

func (e *replSessionEntry) teardown() {
	e.callMu.Lock()
	defer e.callMu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	if e.sess != nil {
		e.sess.Close()
	}
	if e.srv != nil {
		e.srv.Close()
	}
}

type replSessionPool struct {
	mu      sync.Mutex
	entries map[replSessionKey]*replSessionEntry
	seq     int64
}

var (
	globalReplPool = &replSessionPool{entries: map[replSessionKey]*replSessionEntry{}}
	// artifactReplCDP is a legacy one-shot test hook kept for compatibility with
	// existing unit tests; when set to a custom function it overrides the pool.
	artifactReplCDP        func(ctx context.Context, pageURL, expression string, width int, theme string, waitMs int, out *artifactOut) (*replResult, error)
	artifactReplNewSession = newCDPReplSession
)

// CloseAllReplSessions tears down every live artifact_repl browser session.
func CloseAllReplSessions() {
	globalReplPool.closeAll()
}

func (p *replSessionPool) closeAll() {
	p.mu.Lock()
	all := make([]*replSessionEntry, 0, len(p.entries))
	for k, e := range p.entries {
		all = append(all, e)
		delete(p.entries, k)
	}
	p.mu.Unlock()
	for _, e := range all {
		e.teardown()
	}
}

func (p *replSessionPool) closeArtifact(artID, name string) int {
	p.mu.Lock()
	var victims []*replSessionEntry
	for k, e := range p.entries {
		if k.artID == artID && (name == "" || k.name == name) {
			victims = append(victims, e)
			delete(p.entries, k)
		}
	}
	p.mu.Unlock()
	for _, e := range victims {
		e.teardown()
	}
	return len(victims)
}

func (p *replSessionPool) evictLocked(now time.Time) []*replSessionEntry {
	var victims []*replSessionEntry
	for k, e := range p.entries {
		if now.Sub(e.lastAt) > artifactReplIdleTTL {
			victims = append(victims, e)
			delete(p.entries, k)
		}
	}
	for len(p.entries) >= artifactReplMaxSessions {
		var oldestKey replSessionKey
		var oldest *replSessionEntry
		for k, e := range p.entries {
			if oldest == nil || e.lastAt.Before(oldest.lastAt) {
				oldestKey = k
				oldest = e
			}
		}
		if oldest == nil {
			break
		}
		victims = append(victims, oldest)
		delete(p.entries, oldestKey)
	}
	return victims
}

func (p *replSessionPool) acquire(ctx context.Context, art *artifact.Artifact, v *artifact.Version, width int, theme, name string, reset bool) (*replSessionEntry, bool, error) {
	key := replSessionKey{artID: art.ID, version: v.N, width: width, theme: theme, name: name}
	now := time.Now()

	p.mu.Lock()
	// Always drop older versions of the same artifact/session name so edits take effect.
	var toClose []*replSessionEntry
	for k, e := range p.entries {
		if k.artID == art.ID && k.name == name && k.version != v.N {
			toClose = append(toClose, e)
			delete(p.entries, k)
		}
	}
	if reset {
		if e, ok := p.entries[key]; ok {
			toClose = append(toClose, e)
			delete(p.entries, key)
		}
	} else if e, ok := p.entries[key]; ok {
		if now.Sub(e.lastAt) <= artifactReplIdleTTL {
			e.lastAt = now
			p.mu.Unlock()
			for _, old := range toClose {
				old.teardown()
			}
			return e, true, nil
		}
		toClose = append(toClose, e)
		delete(p.entries, key)
	}
	p.mu.Unlock()
	for _, old := range toClose {
		old.teardown()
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

	p.mu.Lock()
	evicted := p.evictLocked(time.Now())
	p.seq++
	entry := &replSessionEntry{
		key:    key,
		id:     fmt.Sprintf("repl_%d", p.seq),
		sess:   sess,
		srv:    srv,
		lastAt: time.Now(),
	}
	p.entries[key] = entry
	p.mu.Unlock()

	for _, old := range evicted {
		old.teardown()
	}
	return entry, false, nil
}

func (p *replSessionPool) drop(entry *replSessionEntry) {
	if entry == nil {
		return
	}
	p.mu.Lock()
	if cur, ok := p.entries[entry.key]; ok && cur == entry {
		delete(p.entries, entry.key)
	}
	p.mu.Unlock()
	entry.teardown()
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
		b, err := json.MarshalIndent(map[string]any{
			"id":      art.ID,
			"version": v.N,
			"action":  action,
			"reused":  false,
			"steps":   1,
			"result":  res,
		}, "", "  ")
		return string(b), err
	}

	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	entry, reused, err := globalReplPool.acquire(rctx, art, v, width, theme, sessName, in.Reset)
	if err != nil {
		return "", err
	}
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

	entry.callMu.Lock()
	if entry.closed {
		entry.callMu.Unlock()
		return "", errors.New("repl session was closed; retry")
	}
	res, evalErr := entry.sess.Eval(rctx, jsExpr, waitMs, out)
	if evalErr == nil {
		entry.steps++
		entry.lastAt = time.Now()
	}
	steps := entry.steps
	sessID := entry.id
	entry.callMu.Unlock()

	if evalErr != nil {
		// Drop broken session so the next call recovers cleanly.
		globalReplPool.drop(entry)
		return "", evalErr
	}
	b, err := json.MarshalIndent(map[string]any{
		"id":         art.ID,
		"version":    v.N,
		"session":    sessName,
		"session_id": sessID,
		"reused":     reused,
		"steps":      steps,
		"action":     action,
		"result":     res,
	}, "", "  ")
	return string(b), err
}

// cdpReplSession keeps one headless Chrome process and CDP WebSocket open so
// multiple REPL evaluations share live DOM and JavaScript state.
type cdpReplSession struct {
	cmd        *exec.Cmd
	profileDir string
	conn       *websocket.Conn
	theme      string
	nextID     int
	loaded     bool
	pageURL    string
	mu         sync.Mutex
}

func newCDPReplSession(ctx context.Context, pageURL string, width int, theme string) (replSession, error) {
	bin := artifactCheckBrowser()
	if bin == "" {
		return nil, errors.New("no local Chrome or Chromium binary found for artifact_repl")
	}
	profileDir, err := os.MkdirTemp("", "magpie-artifact-repl-*")
	if err != nil {
		return nil, err
	}

	// Browser lifetime spans multiple REPL calls until Close().
	cmd := proc.CommandContext(context.Background(), bin, previewChromeArgs(profileDir)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(profileDir)
		return nil, fmt.Errorf("failed to start headless browser: %w", err)
	}
	cleanup := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		_ = os.RemoveAll(profileDir)
	}

	portFile := filepath.Join(profileDir, "DevToolsActivePort")
	var debugPort string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(portFile); err == nil {
			if line, _, ok := strings.Cut(strings.TrimSpace(string(b)), "\n"); ok && line != "" {
				debugPort = strings.TrimSpace(line)
				break
			}
		}
		select {
		case <-ctx.Done():
			cleanup()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if debugPort == "" {
		cleanup()
		return nil, fmt.Errorf("headless browser did not expose DevToolsActivePort: %s", strings.TrimSpace(stderr.String()))
	}
	wsURL, err := cdpPageWSURL(ctx, debugPort)
	if err != nil {
		cleanup()
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		cleanup()
		return nil, err
	}
	conn.SetReadLimit(32 << 20)

	s := &cdpReplSession{
		cmd:        cmd,
		profileDir: profileDir,
		conn:       conn,
		theme:      theme,
		pageURL:    pageURL,
	}
	var sinkLogs, sinkErrs []string
	_, _ = s.cdpCall(ctx, "Page.enable", nil, &sinkLogs, &sinkErrs)
	_, _ = s.cdpCall(ctx, "Runtime.enable", nil, &sinkLogs, &sinkErrs)
	_, _ = s.cdpCall(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": 900, "deviceScaleFactor": 1, "mobile": width < 600,
	}, &sinkLogs, &sinkErrs)
	_, _ = s.cdpCall(ctx, "Emulation.setEmulatedMedia", map[string]any{
		"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}},
	}, &sinkLogs, &sinkErrs)
	return s, nil
}

func (s *cdpReplSession) cdpCall(ctx context.Context, method string, params any, consoleLogs, pageErrs *[]string) (json.RawMessage, error) {
	type cdpFrame struct {
		ID     int             `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	s.nextID++
	id := s.nextID
	reqObj := map[string]any{"id": id, "method": method}
	if params != nil {
		reqObj["params"] = params
	}
	b, _ := json.Marshal(reqObj)
	if err := s.conn.Write(ctx, websocket.MessageText, b); err != nil {
		return nil, err
	}
	for {
		_, raw, err := s.conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		var msg cdpFrame
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		if msg.Method == "Runtime.consoleAPICalled" {
			var p struct {
				Args []struct {
					Value       any    `json:"value"`
					Description string `json:"description"`
				} `json:"args"`
			}
			if json.Unmarshal(msg.Params, &p) == nil && len(*consoleLogs) < 50 {
				parts := make([]string, 0, len(p.Args))
				for _, a := range p.Args {
					if a.Description != "" {
						parts = append(parts, a.Description)
					} else if a.Value != nil {
						parts = append(parts, fmt.Sprint(a.Value))
					}
				}
				*consoleLogs = append(*consoleLogs, strings.Join(parts, " "))
			}
			continue
		}
		if msg.Method == "Runtime.exceptionThrown" {
			var p struct {
				ExceptionDetails struct {
					Text      string `json:"text"`
					Exception struct {
						Description string `json:"description"`
					} `json:"exception"`
				} `json:"exceptionDetails"`
			}
			if json.Unmarshal(msg.Params, &p) == nil && len(*pageErrs) < 50 {
				m := p.ExceptionDetails.Exception.Description
				if m == "" {
					m = p.ExceptionDetails.Text
				}
				*pageErrs = append(*pageErrs, m)
			}
			continue
		}
		if msg.ID == id {
			if msg.Error != nil {
				return nil, errors.New(msg.Error.Message)
			}
			return msg.Result, nil
		}
	}
}

func (s *cdpReplSession) Eval(ctx context.Context, expression string, waitMs int, out *artifactOut) (*replResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var consoleLogs, pageErrs []string
	if !s.loaded {
		if _, err := s.cdpCall(ctx, "Page.navigate", map[string]any{"url": s.pageURL}, &consoleLogs, &pageErrs); err != nil {
			return nil, err
		}
		s.loaded = true
	}
	if waitMs > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(waitMs) * time.Millisecond):
		}
	}
	evalRaw, err := s.cdpCall(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"awaitPromise":  true,
		"returnByValue": true,
	}, &consoleLogs, &pageErrs)
	if err != nil {
		return nil, err
	}
	var evalResp struct {
		Result struct {
			Value       any    `json:"value"`
			Description string `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	_ = json.Unmarshal(evalRaw, &evalResp)
	if evalResp.ExceptionDetails != nil {
		msg := evalResp.ExceptionDetails.Exception.Description
		if msg == "" {
			msg = evalResp.ExceptionDetails.Text
		}
		pageErrs = append(pageErrs, msg)
	}
	outRes := &replResult{
		Value:   evalResp.Result.Value,
		Console: consoleLogs,
		Errors:  pageErrs,
	}
	if out != nil {
		if shotRaw, serr := s.cdpCall(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, &consoleLogs, &pageErrs); serr == nil {
			var shot struct {
				Data string `json:"data"`
			}
			if json.Unmarshal(shotRaw, &shot) == nil && shot.Data != "" {
				if png, derr := base64.StdEncoding.DecodeString(shot.Data); derr == nil {
					if saved, werr := out.write("repl-"+s.theme+".png", png, true); werr == nil {
						outRes.ScreenshotPath = saved
					}
				}
			}
		}
	}
	return outRes, nil
}

func (s *cdpReplSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		_ = s.conn.CloseNow()
		s.conn = nil
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
		s.cmd = nil
	}
	if s.profileDir != "" {
		_ = os.RemoveAll(s.profileDir)
		s.profileDir = ""
	}
}
