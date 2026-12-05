package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/browserext"
)

// Every action is one of the extension's tools, and the one schema names
// every argument the eighteen take, so none is lost in the merge.
func TestBrowserActionsCoverTheTools(t *testing.T) {
	src, err := browserext.File("background.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(browserActionOrder) != len(browserActions) {
		t.Fatalf("%d actions listed, %d known", len(browserActionOrder), len(browserActions))
	}
	used := map[string]bool{}
	for _, name := range browserActionOrder {
		a, ok := browserActions[name]
		if !ok {
			t.Fatalf("%s is listed but unknown", name)
		}
		if a.tool == browserRecordTool || a.tool == browserRunTool {
			continue // the gateway's own
		}
		if !strings.Contains(string(src), "  async "+a.tool+"(session, args) {") {
			t.Errorf("%s's %s isn't in background.js", name, a.tool)
		}
		used[a.tool] = true
	}
	props := browserOneTool()["inputSchema"].(map[string]any)["properties"].(map[string]any)
	desc := browserOneTool()["description"].(string)
	for _, tl := range browserTools() {
		m := tl.(map[string]any)
		name := m["name"].(string)
		if !used[name] {
			t.Errorf("no action carries out %s", name)
		}
		for arg := range m["inputSchema"].(map[string]any)["properties"].(map[string]any) {
			if arg == "action" || arg == "go" { // they are actions of their own
				continue
			}
			if props[arg] == nil {
				t.Errorf("%s's %s isn't in browser's schema", name, arg)
			}
		}
	}
	for _, name := range browserActionOrder {
		if !strings.Contains(desc, name) {
			t.Errorf("browser's description doesn't name %s", name)
		}
	}
}

// The point of one tool: its listing is a fraction of the eighteen's.
func TestBrowserToolListIsSmall(t *testing.T) {
	one, _ := json.Marshal([]any{browserOneTool()})
	all, _ := json.Marshal(browserTools())
	if len(one)*2 > len(all) {
		t.Fatalf("browser's listing is %d bytes, the eighteen's %d: no saving", len(one), len(all))
	}
	t.Logf("browser: %d bytes, the eighteen: %d", len(one), len(all))
}

// A browser call reaches the extension as its own tool with the arguments
// the action stands for; its answer names actions, not the eighteen; and
// screenshot: true adds a small picture of the window.
func TestBrowserToolCallsTheExtensionsTool(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	type got struct {
		tool string
		args map[string]any
	}
	calls := make(chan got, 8)
	big := image.NewRGBA(image.Rect(0, 0, 2880, 1800)) // a Retina window
	for i := range big.Pix {
		big.Pix[i] = 0xff
	}
	big.Set(10, 10, color.Black)
	var raw bytes.Buffer
	png.Encode(&raw, big)
	fakeExtension(t, srv.URL, func(_, _, tool string, args map[string]any) any {
		calls <- got{tool, args}
		if tool == "browser_screenshot" {
			return map[string]any{"content": []any{map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(raw.Bytes()), "mimeType": "image/png"}}}
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "Opened t1. Answer it with browser_dialog; call browser_tabs with action new."}}}
	})
	browserConnected(t, s)
	h := lanGuard(s.Handler())

	m := readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall("browser", map[string]any{"action": "tab_new", "url": "example.com"})))
	c := <-calls
	if c.tool != "browser_tabs" || c.args["action"] != "new" || c.args["url"] != "example.com" || m.Result.IsError {
		t.Fatalf("tab_new reached the extension as %+v: %+v", c, m)
	}
	if say := m.Result.Content[0].Text; strings.Contains(say, "browser_") || !strings.Contains(say, "the dialog action") || !strings.Contains(say, "the tab_new action") {
		t.Fatalf("the answer names the eighteen: %q", say)
	}
	if len(m.Result.Content) != 1 {
		t.Fatalf("a picture nobody asked for: %+v", m.Result.Content)
	}

	m = readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall("browser", map[string]any{"action": "back", "screenshot": true})))
	c = <-calls
	if c.tool != "browser_navigate" || c.args["go"] != "back" || c.args["screenshot"] != nil || c.args["action"] != nil {
		t.Fatalf("back reached the extension as %+v", c)
	}
	if c = <-calls; c.tool != "browser_screenshot" {
		t.Fatalf("then %+v, not a screenshot", c)
	}
	if len(m.Result.Content) != 2 || m.Result.Content[1].Type != "image" || m.Result.Content[1].MimeType != "image/jpeg" {
		t.Fatalf("no picture with the answer: %+v", m.Result.Content)
	}
	b, _ := base64.StdEncoding.DecodeString(m.Result.Content[1].Data)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != browserShotWidth || cfg.Height != 640 {
		t.Fatalf("the picture is %+v (%v), want %dx640", cfg, err, browserShotWidth)
	}

	m = readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall("browser", map[string]any{"action": "format_disk"})))
	if !m.Result.IsError || !strings.HasPrefix(m.Result.Content[0].Text, "BAD_ARGS: action is one of tabs,") {
		t.Fatalf("an unknown action: %+v", m)
	}
	// a client that listed the eighteen before still calls them
	readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall("browser_snapshot", nil)))
	if c = <-calls; c.tool != "browser_snapshot" {
		t.Fatalf("browser_snapshot reached the extension as %+v", c)
	}
	select {
	case c = <-calls:
		t.Fatalf("an extra call %+v", c)
	default:
	}
}

// A screenshot at a size of the agent's own (#9024): width, height, scale
// and mobile reach the extension's browser_screenshot, from the
// screenshot action and from screenshot: true on another action, whose
// own tool never sees them. A value out of range, or a size with no
// picture to take, is refused before anything is done; an extension too
// old to lay a page out at a size is told to be reloaded rather than
// answering at the window's size; and a recording's frame stays the
// window's.
func TestBrowserScreenshotAtASize(t *testing.T) {
	fresh(t)
	start := func(version string) (http.Handler, chan map[string]any) {
		s := New()
		srv := httptest.NewServer(lanGuard(s.Handler()))
		t.Cleanup(srv.Close)
		calls := make(chan map[string]any, 16)
		var raw bytes.Buffer
		png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 1170, 2532)))
		fakeExtensionVersion(t, srv.URL, "", nil, "Chrome/141", version, func(_, _, tool string, args map[string]any) any {
			if args == nil {
				args = map[string]any{}
			}
			args["(tool)"] = tool
			calls <- args
			if tool == "browser_screenshot" {
				return map[string]any{"content": []any{map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(raw.Bytes()), "mimeType": "image/png"}}}
			}
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": "Went back."}}}
		})
		browserConnected(t, s)
		return lanGuard(s.Handler()), calls
	}
	h, calls := start(browserext.Version())
	next := func(tool string) map[string]any {
		t.Helper()
		select {
		case c := <-calls:
			if c["(tool)"] != tool {
				t.Fatalf("%v reached the extension, not %s", c, tool)
			}
			delete(c, "(tool)")
			return c
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s reached the extension", tool)
		}
		return nil
	}
	none := func(what string) {
		t.Helper()
		select {
		case c := <-calls:
			t.Fatalf("%s: %v reached the extension", what, c)
		default:
		}
	}
	call := func(h http.Handler, tool string, args map[string]any) imageReply {
		t.Helper()
		return readImageReply(t, browserPost(h, "127.0.0.1:5000", imageToolCall(tool, args)))
	}
	size := func(c map[string]any) string {
		b, _ := json.Marshal(map[string]any{"width": c["width"], "height": c["height"], "scale": c["scale"], "mobile": c["mobile"]})
		return string(b)
	}

	// the screenshot action: the sizes go with it
	m := call(h, "browser", map[string]any{"action": "screenshot", "width": 2560, "height": 1440, "scale": 1.5})
	if c := next("browser_screenshot"); m.Result.IsError || size(c) != `{"height":1440,"mobile":null,"scale":1.5,"width":2560}` {
		t.Fatalf("screenshot at 2560×1440 @1.5 reached the extension as %v: %+v", c, m.Result)
	}

	// screenshot: true on another action: the action without them, then
	// its picture at that size, made small as every action's is
	m = call(h, "browser", map[string]any{"action": "back", "screenshot": true, "width": 390, "height": 844, "scale": 3, "mobile": true})
	if c := next("browser_navigate"); c["go"] != "back" || c["width"] != nil || c["scale"] != nil || c["mobile"] != nil || c["height"] != nil {
		t.Fatalf("back reached the extension as %v", c)
	}
	if c := next("browser_screenshot"); size(c) != `{"height":844,"mobile":true,"scale":3,"width":390}` {
		t.Fatalf("back's picture was asked for as %v", c)
	}
	if len(m.Result.Content) != 2 || m.Result.Content[1].Type != "image" {
		t.Fatalf("no picture with back: %+v", m.Result.Content)
	}
	b, _ := base64.StdEncoding.DecodeString(m.Result.Content[1].Data)
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width > browserShotWidth {
		t.Fatalf("back's picture is %+v (%v)", cfg, err)
	}

	// refused, and nothing done: a size no picture is taken at, a value
	// out of range, through browser or the eighteen
	for _, c := range []struct {
		tool string
		args map[string]any
		say  string
	}{
		{"browser", map[string]any{"action": "back", "width": 390}, "go with the screenshot action"},
		{"browser", map[string]any{"action": "screenshot", "width": 0}, "width is a whole number"},
		{"browser", map[string]any{"action": "screenshot", "width": 390.5}, "width is a whole number"},
		{"browser", map[string]any{"action": "screenshot", "height": 7681}, "height is a whole number"},
		{"browser", map[string]any{"action": "screenshot", "width": "390"}, `not "390"`},
		{"browser", map[string]any{"action": "screenshot", "scale": 0}, "scale is"},
		{"browser", map[string]any{"action": "screenshot", "scale": 4.5}, "at most 4"},
		{"browser", map[string]any{"action": "screenshot", "mobile": "yes"}, "mobile is true or false"},
		{"browser", map[string]any{"action": "back", "screenshot": true, "width": -390}, "width is a whole number"},
		{"browser_screenshot", map[string]any{"width": 10000}, "width is a whole number"},
	} {
		m := call(h, c.tool, c.args)
		if !m.Result.IsError || !strings.HasPrefix(m.Result.Content[0].Text, "BAD_ARGS: ") || !strings.Contains(m.Result.Content[0].Text, c.say) {
			t.Errorf("%s %v: %+v", c.tool, c.args, m.Result)
		}
		none(fmt.Sprint(c.args))
	}
	// the eighteen's browser_screenshot takes them as they are
	call(h, "browser_screenshot", map[string]any{"width": 390, "mobile": true})
	if c := next("browser_screenshot"); size(c) != `{"height":null,"mobile":true,"scale":null,"width":390}` {
		t.Fatalf("browser_screenshot reached the extension as %v", c)
	}

	// recording: the action's picture at its size, the frame at the
	// window's
	call(h, "browser", map[string]any{"action": "record_start"})
	call(h, "browser", map[string]any{"action": "back", "screenshot": true, "width": 390})
	next("browser_navigate")
	if c := next("browser_screenshot"); c["width"] != float64(390) {
		t.Fatalf("back's picture was asked for as %v", c)
	}
	if c := next("browser_screenshot"); len(c) != 0 {
		t.Fatalf("the recording's frame was asked for as %v", c)
	}
	none("after a recorded action")

	// an extension before 0.1.11 would answer at the window's size
	old, oldCalls := start("0.1.10")
	for _, args := range []map[string]any{
		{"action": "screenshot", "width": 390},
		{"action": "back", "screenshot": true, "scale": 2},
	} {
		m := call(old, "browser", args)
		if !m.Result.IsError || !strings.HasPrefix(m.Result.Content[0].Text, "OLD_EXTENSION: Magpie Browser 0.1.10 ") || !strings.Contains(m.Result.Content[0].Text, "chrome://extensions") {
			t.Fatalf("%v from 0.1.10: %+v", args, m.Result)
		}
		select {
		case c := <-oldCalls:
			t.Fatalf("%v from 0.1.10: %v reached the extension", args, c)
		default:
		}
	}
	if m := call(old, "browser", map[string]any{"action": "screenshot"}); m.Result.IsError {
		t.Fatalf("a screenshot at the window's size from 0.1.10: %+v", m.Result)
	}
}
