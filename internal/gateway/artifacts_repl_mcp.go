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
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/proc"
)

// Agent MCP tool `artifact_repl` (non-always-loaded, parity with Claude's
// AppifactRepl): evaluates JS expressions, inspects DOM selectors, or drives
// click/type interactions against a live headless-browser render of an artifact
// (with real read-only db, /_blob/ assets, and /a/_libs/*).

const artifactReplTool = "artifact_repl"

type replResult struct {
	Value          any      `json:"value,omitempty"`
	Console        []string `json:"console,omitempty"`
	Errors         []string `json:"errors,omitempty"`
	ScreenshotPath string   `json:"screenshot_path,omitempty"`
}

// artifactReplCDP executes a REPL step against pageURL over headless CDP;
// overridden in tests so unit tests can verify orchestration cleanly.
var artifactReplCDP = runCDPRepl

func artifactReplToolDef(ref map[string]any) map[string]any {
	return map[string]any{
		"name":  artifactReplTool,
		"title": "Artifact interactive REPL",
		"description": "Runs interactive browser inspection against a rendered artifact (with real read-only db, assets and offline libs). " +
			"action: eval (evaluate JS expression and return JSON value), query (inspect CSS selector text/html/attrs/rect), " +
			"click (click CSS selector), type (fill input/textarea selector with text), state (title, text length, console and errors).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":         ref,
				"action":     map[string]any{"type": "string", "enum": []string{"eval", "query", "click", "type", "state"}},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "Optional version number (default latest)"},
				"expression": map[string]any{"type": "string", "description": "JavaScript expression or async IIFE to evaluate (for eval)"},
				"selector":   map[string]any{"type": "string", "description": "CSS selector (for query, click, type)"},
				"text":       map[string]any{"type": "string", "description": "Text to type into selector (for type)"},
				"width":      map[string]any{"type": "integer", "minimum": 240, "maximum": 3840, "description": "Viewport width (default 1280)"},
				"theme":      map[string]any{"type": "string", "enum": []string{"light", "dark"}, "description": "Color scheme (default light)"},
				"wait_ms":    map[string]any{"type": "integer", "minimum": 0, "maximum": 5000, "description": "Settle time in ms (default 300)"},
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
		return "", fmt.Errorf("unknown action %q: use eval, query, click, type, or state", in.Action)
	}

	width := in.Width
	if width < 240 || width > 3840 {
		width = 1280
	}
	theme := strings.ToLower(strings.TrimSpace(in.Theme))
	if theme != "dark" {
		theme = "light"
	}
	waitMs := in.WaitMs
	if waitMs <= 0 {
		waitMs = 300
	}
	if waitMs > 5000 {
		waitMs = 5000
	}
	var out *artifactOut
	if strings.TrimSpace(in.OutDir) != "" {
		if out, err = c.outDir(in.OutDir); err != nil {
			return "", err
		}
		defer out.Close()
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
		"result":  res,
	}, "", "  ")
	return string(b), err
}

func runCDPRepl(ctx context.Context, pageURL, expression string, width int, theme string, waitMs int, out *artifactOut) (*replResult, error) {
	bin := artifactCheckBrowser()
	if bin == "" {
		return nil, errors.New("no local Chrome or Chromium binary found for artifact_repl")
	}
	profileDir, err := os.MkdirTemp("", "magpie-artifact-repl-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(profileDir)

	cmd := proc.CommandContext(ctx, bin, previewChromeArgs(profileDir)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start headless browser: %w", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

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
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if debugPort == "" {
		return nil, fmt.Errorf("headless browser did not expose DevToolsActivePort: %s", strings.TrimSpace(stderr.String()))
	}
	wsURL, err := cdpPageWSURL(ctx, debugPort)
	if err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(32 << 20)

	var (
		nextID      int
		consoleLogs []string
		pageErrs    []string
	)
	type cdpFrame struct {
		ID     int             `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	call := func(method string, params any) (json.RawMessage, error) {
		nextID++
		id := nextID
		reqObj := map[string]any{"id": id, "method": method}
		if params != nil {
			reqObj["params"] = params
		}
		b, _ := json.Marshal(reqObj)
		if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
			return nil, err
		}
		for {
			_, raw, err := conn.Read(ctx)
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
				if json.Unmarshal(msg.Params, &p) == nil && len(consoleLogs) < 50 {
					parts := make([]string, 0, len(p.Args))
					for _, a := range p.Args {
						if a.Description != "" {
							parts = append(parts, a.Description)
						} else if a.Value != nil {
							parts = append(parts, fmt.Sprint(a.Value))
						}
					}
					consoleLogs = append(consoleLogs, strings.Join(parts, " "))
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
				if json.Unmarshal(msg.Params, &p) == nil && len(pageErrs) < 50 {
					m := p.ExceptionDetails.Exception.Description
					if m == "" {
						m = p.ExceptionDetails.Text
					}
					pageErrs = append(pageErrs, m)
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

	_, _ = call("Page.enable", nil)
	_, _ = call("Runtime.enable", nil)
	_, _ = call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": 900, "deviceScaleFactor": 1, "mobile": width < 600,
	})
	_, _ = call("Emulation.setEmulatedMedia", map[string]any{
		"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}},
	})
	if _, err := call("Page.navigate", map[string]any{"url": pageURL}); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(time.Duration(waitMs) * time.Millisecond):
	}

	evalRaw, err := call("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"awaitPromise":  true,
		"returnByValue": true,
	})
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
		if shotRaw, serr := call("Page.captureScreenshot", map[string]any{"format": "png"}); serr == nil {
			var shot struct {
				Data string `json:"data"`
			}
			if json.Unmarshal(shotRaw, &shot) == nil && shot.Data != "" {
				if png, derr := base64.StdEncoding.DecodeString(shot.Data); derr == nil {
					if saved, werr := out.write("repl-"+theme+".png", png, true); werr == nil {
						outRes.ScreenshotPath = saved
					}
				}
			}
		}
	}
	return outRes, nil
}
