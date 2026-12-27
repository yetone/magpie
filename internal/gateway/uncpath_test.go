package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/uncpath"
)

// onWindows has the tools judge a path as they do on Windows.
func onWindows(t *testing.T) {
	was := uncpath.GOOS
	uncpath.GOOS = "windows"
	t.Cleanup(func() { uncpath.GOOS = was })
}

// Windows sends the user's sign-in to the computer a path is on, and the
// path is a model's: every tool of magpie's that opens one refuses a
// stranger's computer before it opens anything.
func TestToolsOpenNothingOnAStrangersComputer(t *testing.T) {
	h := artifacts(t)
	onWindows(t)
	const far = "//evil.example/share/x"
	refused := func(what, said string, isErr bool) {
		t.Helper()
		if !isErr || !strings.Contains(said, "opens nothing on evil.example") {
			t.Errorf("%s: %v %s", what, isErr, said)
		}
	}
	reply := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		m := readMCP(t, w)
		if m.Error != nil || len(m.Result.Content) != 1 {
			t.Fatalf("%s: %s", what, w.Body.String())
		}
		refused(what, m.Result.Content[0].Text, m.Result.IsError)
	}
	const here = "127.0.0.1:50000"
	reply("read_video", visionPost(h, here, videoCall(map[string]any{"path": far + ".mp4"})))
	reply("analyze_image", visionPost(h, here, analyzeCall(far+".png", "")))
	said, isErr := memPost(t, h, "memory_search", `{"query":"x","project":"`+far+`"}`)
	refused("memory_search", said, isErr)

	page := filepath.Join(t.TempDir(), "p.html")
	putFile(t, page, "<title>Page</title><p>x")
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{"file_path": page})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)
	for what, c := range map[string]struct {
		tool string
		args map[string]any
	}{
		"file_path":     {artifactPublishTool, map[string]any{"file_path": far + ".html"}},
		"root":          {artifactPublishTool, map[string]any{"file_path": "x.html", "root": far}},
		"files":         {artifactPublishTool, map[string]any{"html": "<title>A</title>", "files": map[string]any{"a.txt": far + ".txt"}}},
		"files in root": {artifactPublishTool, map[string]any{"html": "<title>A</title>", "root": filepath.Dir(page), "files": map[string]any{"a.txt": far + ".txt"}}},
		"file_paths":    {artifactPublishTool, map[string]any{"id": id, "asset": true, "file_paths": []string{far + ".png"}}},
		"out_dir":       {artifactReadTool, map[string]any{"id": id, "paths": []string{"index.html"}, "out_dir": far}},
	} {
		said, isErr := artifactsCall(t, h, c.tool, c.args)
		refused(what, said, isErr)
	}
}

// A picture to draw from is opened as one to look at is.
func TestImageReferenceOnAStrangersComputer(t *testing.T) {
	onWindows(t)
	r := httptest.NewRequest(http.MethodPost, ImageMCPPath, nil)
	r.RemoteAddr = "127.0.0.1:50000"
	for _, tool := range []string{GenerateImageTool, GenerateVideoTool} {
		if _, err := mcpImageSrc(r, "//evil.example/share/x.png", tool); err == nil || !strings.Contains(err.Error(), "opens nothing on evil.example") {
			t.Errorf("%s: %v", tool, err)
		}
	}
	p, _ := pngFile(t)
	if _, err := mcpImageSrc(r, p, GenerateImageTool); err != nil {
		t.Errorf("a file here: %v", err)
	}
}

// The caller's own folder may be on a computer no path may name (a home
// on a company's server): a file in it is opened by its relative path.
func TestArtifactFileInTheCallersFarFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows would look for files.example")
	}
	onWindows(t)
	c := &artifactCaller{r: httptest.NewRequest(http.MethodPost, ArtifactsMCPPath, nil)}
	c.r.RemoteAddr = "127.0.0.1:50000"
	if _, _, err := c.localFileUnder("//files.example/me", "a.html"); err == nil || strings.Contains(err.Error(), "opens nothing") {
		t.Errorf("a file in the folder: %v", err)
	}
	if _, _, err := c.localFileUnder("//files.example/me", "//evil.example/a.html"); err == nil || !strings.Contains(err.Error(), "opens nothing on evil.example") {
		t.Errorf("a file elsewhere: %v", err)
	}
}

// The browser opens the files it uploads as the user, on Windows even
// where magpie runs in WSL: whatever this computer is, they are judged
// before the extension has them, and as the extension reads them.
func TestBrowserUploadOnAStrangersComputer(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	calls := make(chan map[string]any, 8)
	fakeExtension(t, srv.URL, func(_, _, tool string, args map[string]any) any {
		calls <- args
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "Chose 1 file"}}}
	})
	browserConnected(t, s)
	h := lanGuard(s.Handler())
	call := func(args map[string]any) (string, bool) {
		t.Helper()
		m := readMCP(t, mcpPostTo(h, BrowserMCPPath, "127.0.0.1:50000", imageToolCall("browser_upload", args)))
		if m.Error != nil || len(m.Result.Content) == 0 {
			t.Fatalf("%+v", m)
		}
		return m.Result.Content[0].Text, m.Result.IsError
	}
	const far = `\\evil.example\share\x.png`
	here := filepath.Join(os.TempDir(), "x.png")
	for _, args := range []map[string]any{
		{"ref": "e1", "paths": []any{here, far}},
		{"ref": "e1", "paths": []any{far}, "Paths": []any{here}},
		{"ref": "e1", "paths": []any{[]any{far}}},
	} {
		if said, isErr := call(args); !isErr {
			t.Errorf("%v: %s", args, said)
		}
	}
	if len(calls) != 0 {
		t.Errorf("the extension was handed %v", <-calls)
	}
	if said, isErr := call(map[string]any{"ref": "e1", "paths": []any{here}}); isErr {
		t.Errorf("a file here: %s", said)
	}
}

// An address the browser is given opens a file on another computer as a
// path does: every way there is judged before the extension has it.
func TestBrowserAddressOnAStrangersComputer(t *testing.T) {
	fresh(t)
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	calls := make(chan map[string]any, 16)
	fakeExtension(t, srv.URL, func(_, _, tool string, args map[string]any) any {
		if args["url"] != nil {
			calls <- args
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "Opened"}}}
	})
	browserConnected(t, s)
	h := lanGuard(s.Handler())
	call := func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		m := readMCP(t, mcpPostTo(h, BrowserMCPPath, "127.0.0.1:50000", imageToolCall(tool, args)))
		if m.Error != nil || len(m.Result.Content) == 0 {
			t.Fatalf("%+v", m)
		}
		return m.Result.Content[0].Text, m.Result.IsError
	}
	const far = "file://evil.example/share/x.html"
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"browser_navigate", map[string]any{"url": far}},
		{"browser_navigate", map[string]any{"url": []any{far}}},
		{"browser_navigate", map[string]any{"url": far, "Url": "https://example.com"}},
		{"browser_tabs", map[string]any{"action": "new", "url": far}},
		{"browser", map[string]any{"action": "navigate", "url": far}},
		{"browser", map[string]any{"action": "tab_new", "url": far}},
	} {
		if said, isErr := call(c.tool, c.args); !isErr {
			t.Errorf("%s %v: %s", c.tool, c.args, said)
		}
	}
	for len(calls) > 0 {
		t.Errorf("the extension was handed %v", <-calls)
	}
	for _, url := range []string{"https://example.com", "file:///C:/Users/me/a.html"} {
		if said, isErr := call("browser_navigate", map[string]any{"url": url}); isErr {
			t.Errorf("%s: %s", url, said)
		}
	}
	if len(calls) != 2 {
		t.Errorf("the extension was handed %d addresses, not 2", len(calls))
	}
}
