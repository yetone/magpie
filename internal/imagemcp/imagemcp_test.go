package imagemcp

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/uncpath"
)

var png = []byte("\x89PNG\r\n\x1a\n fake")

// gw is a gateway that draws one image per n, and keeps what it was asked.
type gw struct {
	mu   sync.Mutex
	path []string
	body []string
	ua   []string
}

func (g *gw) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if r.URL.Path == gateway.ImageMCPPath {
		modelsMCP(w, b)
		return
	}
	g.mu.Lock()
	g.path, g.body, g.ua = append(g.path, r.URL.Path), append(g.body, string(b)), append(g.ua, r.Header.Get("User-Agent"))
	g.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer magpie" {
		w.WriteHeader(401)
		return
	}
	var req struct {
		N int `json:"n"`
	}
	json.Unmarshal(b, &req)
	var data []map[string]string
	for range max(req.N, 1) {
		data = append(data, map[string]string{"b64_json": base64.StdEncoding.EncodeToString(png), "mime_type": "image/png"})
	}
	json.NewEncoder(w).Encode(map[string]any{"model": "art/gpt-image-1", "data": data})
}

// modelsMCP is the gateway's image MCP server as the stdio one asks it:
// the model argument tools/list gives, and which model one asked is.
func modelsMCP(w http.ResponseWriter, b []byte) {
	var m struct {
		ID     any    `json:"id"`
		Method string `json:"method"`
		Params struct {
			Model string `json:"model"`
		} `json:"params"`
	}
	json.Unmarshal(b, &m)
	out := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	switch m.Method {
	case "tools/list":
		out["result"] = map[string]any{"tools": []any{map[string]any{"name": "generate_image", "inputSchema": map[string]any{"properties": map[string]any{
			"model": map[string]any{"type": "string", "enum": []string{"art/gpt-image-1", "art/painter"}, "description": "The image model to use."}}}}}}
	case gateway.MediaModelMethod:
		switch m.Params.Model {
		case "art/painter", "painter":
			out["result"] = map[string]any{"model": "art/painter"}
		default:
			out["error"] = map[string]any{"code": -32602, "message": "generate_image: \"" + m.Params.Model + "\" isn't an image model that can be used here. Pick one of: art/gpt-image-1, art/painter"}
		}
	}
	json.NewEncoder(w).Encode(out)
}

// client talks to a server over pipes, answering roots/list with root, and
// keeps the notifications it is sent.
type client struct {
	t     *testing.T
	in    *io.PipeWriter
	out   *bufio.Scanner
	root  string
	notes []map[string]any
}

// ownWD is the folder a test's server says it was started in: one of the
// test's own. A call with no root saves there, and never in the package's
// folder, which is the test's working directory (#12070). A file the test
// leaves in the package's generated-images/ or generated-videos/ is an
// error.
func ownWD(t *testing.T) string {
	t.Helper()
	had := map[string]bool{}
	for _, f := range []string{Folder, VideoFolder} {
		files, _ := os.ReadDir(f)
		for _, e := range files {
			had[filepath.Join(f, e.Name())] = true
		}
	}
	t.Cleanup(func() {
		for _, f := range []string{Folder, VideoFolder} {
			files, _ := os.ReadDir(f)
			for _, e := range files {
				if p := filepath.Join(f, e.Name()); !had[p] {
					t.Errorf("the test left %s in the package's folder", p)
				}
			}
		}
	})
	return t.TempDir()
}

func start(t *testing.T, g http.Handler, root string) *client {
	up := httptest.NewServer(g)
	t.Cleanup(up.Close)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &server{gateway: up.URL, client: http.DefaultClient, enc: json.NewEncoder(outW), agent: "magpie-image/1", pending: map[string]chan rpc{}, wd: ownWD(t)}
	go s.serve(inR)
	t.Cleanup(func() { inW.Close(); outW.Close() })
	c := &client{t: t, in: inW, out: bufio.NewScanner(outR), root: root}
	c.out.Buffer(make([]byte, 64<<10), 16<<20)
	return c
}

// call sends a request and returns its result, answering roots/list on the way.
func (c *client) call(method string, params any) map[string]any {
	c.t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	go c.in.Write(append(b, '\n'))
	done := time.After(10 * time.Second)
	for {
		lines := make(chan string, 1)
		go func() {
			if c.out.Scan() {
				lines <- c.out.Text()
			}
		}()
		var line string
		select {
		case line = <-lines:
		case <-done:
			c.t.Fatalf("%s: no answer", method)
		}
		var m map[string]any
		json.Unmarshal([]byte(line), &m)
		if m["method"] == "roots/list" {
			ans, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": map[string]any{"roots": []any{map[string]any{"uri": fileURI(c.root), "name": "p"}}}})
			go c.in.Write(append(ans, '\n'))
			continue
		}
		if m["method"] != nil && m["id"] == nil {
			c.notes = append(c.notes, m)
			continue
		}
		if m["error"] != nil {
			c.t.Fatalf("%s: %v", method, m["error"])
		}
		r, _ := m["result"].(map[string]any)
		return r
	}
}

func text(r map[string]any) string {
	c, _ := r["content"].([]any)
	if len(c) == 0 {
		return ""
	}
	m, _ := c[0].(map[string]any)
	s, _ := m["text"].(string)
	return s
}

func TestGenerateSavesInTheProject(t *testing.T) {
	g := &gw{}
	project := t.TempDir()
	c := start(t, g, project)
	c.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"roots": map[string]any{}}, "clientInfo": map[string]any{"name": "claude-code", "version": "2.1.0"}})
	tools := c.call("tools/list", map[string]any{})
	if b, _ := json.Marshal(tools); !strings.Contains(string(b), `"generate_image"`) || !strings.Contains(string(b), `"enum":["art/gpt-image-1","art/painter"]`) {
		t.Fatalf("tools %s", b)
	}
	r := c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "A Magpie, on a branch!", "n": 2}})
	out := text(r)
	if r["isError"] == true || strings.Count(out, filepath.Join(project, Folder)) != 2 {
		t.Fatalf("%v", r)
	}
	files, _ := filepath.Glob(filepath.Join(project, Folder, "a-magpie-on-a-branch-*.png"))
	if len(files) != 2 {
		t.Fatalf("saved %v", files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != string(png) {
		t.Fatalf("file %q", b)
	}
	if g.ua[0] != "claude-code/2.1.0 magpie-image/1" || g.path[0] != "/v1/images/generations" {
		t.Fatalf("asked %v as %v", g.path, g.ua)
	}
	// a path, and a reference image: an edit, the file sent as a data URL
	os.WriteFile(filepath.Join(project, "in.png"), png, 0o644)
	r = c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "bluer", "path": "assets/hero.png", "reference_images": []string{"in.png"}}})
	if r["isError"] == true || !strings.Contains(text(r), filepath.Join(project, "assets", "hero.png")) {
		t.Fatalf("%v", r)
	}
	if g.path[1] != "/v1/images/edits" || !strings.Contains(g.body[1], "data:image/png;base64,") {
		t.Fatalf("asked %v %s", g.path, g.body[1])
	}
	// the same path again is not written over
	r = c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "bluer", "path": "assets/hero.png"}})
	if !strings.Contains(text(r), filepath.Join(project, "assets", "hero-2.png")) {
		t.Fatalf("%v", r)
	}
}

func TestGatewayRefusalIsAToolError(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"no model draws: pick one in Settings → Models → Images → Image generation"}}`)
	}))
	defer up.Close()
	s := &server{gateway: up.URL, client: http.DefaultClient, agent: "x", pending: map[string]chan rpc{}}
	_, err := s.generate(json.RawMessage(`{"prompt":"x"}`), nil, caller{agent: s.agent})
	if err == nil || !strings.Contains(err.Error(), "Image generation") {
		t.Fatalf("err = %v", err)
	}
}

func TestTarget(t *testing.T) {
	dir := t.TempDir()
	p, _ := target(dir, "out/", "Hello", ".png", 0, 1)
	if filepath.Dir(p) != filepath.Join(dir, "out") || !strings.HasPrefix(filepath.Base(p), "hello-") {
		t.Fatal(p)
	}
	p, _ = target(dir, "a.webp", "x", ".webp", 1, 3)
	if p != filepath.Join(dir, "a-2.webp") {
		t.Fatal(p)
	}
	// a JPEG asked for as a PNG is saved as what it is
	for path, want := range map[string]string{"hero.png": "hero.jpg", "hero.jpeg": "hero.jpeg", "hero.JPG": "hero.JPG", "hero.v2": "hero.v2.jpg"} {
		if p, _ = target(dir, path, "x", ".jpg", 0, 1); p != filepath.Join(dir, want) {
			t.Errorf("%s: %s, want %s", path, p, want)
		}
	}
}

// A model names the reference picture and where an image goes: neither is
// opened on a stranger's computer, which Windows would send the user's
// sign-in to.
func TestNothingOnAStrangersComputer(t *testing.T) {
	was := uncpath.GOOS
	uncpath.GOOS = "windows"
	t.Cleanup(func() { uncpath.GOOS = was })
	dir := t.TempDir()
	const far = "//evil.example/share/x.png"
	if _, err := reference(dir, far); err == nil || !strings.Contains(err.Error(), "opens nothing on evil.example") {
		t.Errorf("reference: %v", err)
	}
	if p, err := target(dir, far, "x", ".png", 0, 1); err == nil || !strings.Contains(err.Error(), "opens nothing on evil.example") {
		t.Errorf("target: %q %v", p, err)
	}
	if p, err := target(dir, "a.png", "x", ".png", 0, 1); err != nil || p != filepath.Join(dir, "a.png") {
		t.Errorf("a file here: %q %v", p, err)
	}
}

// mp4 is the start of a real MP4: the gateway's content has to be a video.
var mp4 = append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), []byte("-the rest of the video")...)

// vgw is a gateway that makes videos: a request starts one, it is in
// progress for `polls` asks and then done, or failed, or never ready.
type vgw struct {
	mu      sync.Mutex
	path    []string
	body    []string
	polls   int
	asked   int
	ending  string // completed (default), failed, stuck
	content []byte
	// busy status checks are answered 429, as WorkBuddy's edge did for
	// SKULLVEK, with retryAfter as their Retry-After; at is when each came
	busy       int
	retryAfter string
	at         []time.Time
}

func (g *vgw) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if r.URL.Path == gateway.ImageMCPPath {
		http.NotFound(w, r)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.path, g.body = append(g.path, r.Method+" "+r.URL.Path), append(g.body, string(b))
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == "POST" && r.URL.Path == "/v1/videos":
		if strings.Contains(string(b), "REFUSED") {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Duration must be between 1 and 15 seconds"}}`)
			return
		}
		io.WriteString(w, `{"id":"video_grok.r1.1","object":"video","status":"queued","model":"grok/grok-imagine-video"}`)
	case r.URL.Path == "/v1/videos/video_grok.r1.1":
		g.at = append(g.at, time.Now())
		if g.busy > 0 {
			g.busy--
			if g.retryAfter != "" {
				w.Header().Set("Retry-After", g.retryAfter)
			}
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"workbuddy: 429 Too Many Requests: Too many requests.; the video is still being made: ask again in 5 s"}}`)
			return
		}
		g.asked++
		switch {
		case g.ending == "stuck" || g.asked <= g.polls:
			io.WriteString(w, `{"id":"video_grok.r1.1","status":"in_progress","progress":40}`)
		case g.ending == "failed":
			io.WriteString(w, `{"id":"video_grok.r1.1","status":"failed","error":{"code":"invalid_argument","message":"image_url must either be a base64-encoded image or a URL."}}`)
		default:
			io.WriteString(w, `{"id":"video_grok.r1.1","status":"completed","progress":100,"seconds":"6","model":"grok/grok-imagine-video"}`)
		}
	case r.URL.Path == "/v1/videos/video_grok.r1.1/content":
		w.Header().Set("Content-Type", "video/mp4")
		if g.content != nil {
			w.Write(g.content)
		} else {
			w.Write(mp4)
		}
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"error":{"message":"not here"}}`)
	}
}

func startVideo(t *testing.T, g *vgw, root string) *client {
	t.Helper()
	was := videoPollEvery
	videoPollEvery = time.Millisecond
	t.Cleanup(func() { videoPollEvery = was })
	up := httptest.NewServer(g)
	t.Cleanup(up.Close)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &server{gateway: up.URL, client: http.DefaultClient, enc: json.NewEncoder(outW), agent: "magpie-image/1", pending: map[string]chan rpc{}, wd: ownWD(t)}
	go s.serve(inR)
	t.Cleanup(func() { inW.Close(); outW.Close() })
	c := &client{t: t, in: inW, out: bufio.NewScanner(outR), root: root}
	c.out.Buffer(make([]byte, 64<<10), 16<<20)
	c.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"roots": map[string]any{}}, "clientInfo": map[string]any{"name": "claude-code", "version": "2.1.0"}})
	return c
}

func film(c *client, args map[string]any) map[string]any {
	return c.call("tools/call", map[string]any{"name": "generate_video", "arguments": args})
}

func TestBothToolsAreListed(t *testing.T) {
	c := startVideo(t, &vgw{}, t.TempDir())
	b, _ := json.Marshal(c.call("tools/list", map[string]any{}))
	if !strings.Contains(string(b), `"generate_image"`) || !strings.Contains(string(b), `"generate_video"`) {
		t.Fatalf("tools %s", b)
	}
}

// generate_video's description names every kind of video model the
// gateway makes videos with (gateway.Videomakers), so an agent given the
// tool with Seedance or a custom provider set up doesn't tell its user it
// needs a Grok subscription (#1399).
// Codex 0.180 defers this server's tools and tells the model of them only
// by the first line of its instructions, cut at 250 characters
// (MAX_NAMESPACE_DESCRIPTION_CHARS in core/src/context/world_state/tools.rs):
// with none a model saw a bare "mcp__magpie_image" and said it couldn't
// draw (xiaoxiaofeihh on X, on a Free ChatGPT account, where Codex has no
// image tool of its own). The whole line has to fit, and name both tools.
func TestServerSaysWhatItIsFor(t *testing.T) {
	c := start(t, &gw{}, "")
	r := c.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "codex", "version": "0.180.0"}})
	says, _ := r["instructions"].(string)
	line, _, _ := strings.Cut(says, "\n")
	if n := utf8.RuneCountInString(line); n == 0 || n > 250 {
		t.Fatalf("the first line has %d characters, want 1 to 250: %q", n, line)
	}
	for _, want := range []string{tool, videoTool, "image", "when the user asks"} {
		if !strings.Contains(line, want) {
			t.Errorf("the first line doesn't say %q: %q", want, line)
		}
	}
}

func TestVideoToolSaysEveryVideoModel(t *testing.T) {
	c := startVideo(t, &vgw{}, t.TempDir())
	res := c.call("tools/list", map[string]any{})
	tools, _ := res["tools"].([]any)
	var desc string
	for _, tl := range tools {
		if m, _ := tl.(map[string]any); m["name"] == "generate_video" {
			desc, _ = m["description"].(string)
		}
	}
	if desc == "" {
		t.Fatalf("no generate_video in %v", res)
	}
	for _, want := range []string{"Grok", "Seedance", "MiniMax H3", "another Magpie", "model list marks video models"} {
		if !strings.Contains(desc, want) {
			t.Errorf("description leaves out %q: %s", want, desc)
		}
	}
	if strings.Contains(desc, "no other video model") {
		t.Errorf("description says Grok is the only video model: %s", desc)
	}
}

func TestGenerateVideoWaitsAndSavesTheMP4(t *testing.T) {
	g := &vgw{polls: 2}
	project := t.TempDir()
	c := startVideo(t, g, project)
	r := film(c, map[string]any{"prompt": "A kite sways, gently!", "seconds": 6, "size": "16:9"})
	out := text(r)
	if r["isError"] == true || !strings.Contains(out, "6-second video with grok/grok-imagine-video") || !strings.Contains(out, filepath.Join(project, VideoFolder)) {
		t.Fatalf("%v", r)
	}
	files, _ := filepath.Glob(filepath.Join(project, VideoFolder, "a-kite-sways-gently-*.mp4"))
	if len(files) != 1 {
		t.Fatalf("saved %v", files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != string(mp4) {
		t.Fatalf("file %q", b)
	}
	if g.path[0] != "POST /v1/videos" || !strings.Contains(g.body[0], `"seconds":"6"`) || !strings.Contains(g.body[0], `"size":"16:9"`) || !strings.Contains(g.body[0], `"prompt":"A kite sways, gently!"`) {
		t.Fatalf("asked %v %v", g.path, g.body)
	}
	// started, asked after until done (2 in progress + 1 done), then fetched
	if g.asked != 3 || g.path[len(g.path)-1] != "GET /v1/videos/video_grok.r1.1/content" {
		t.Fatalf("polled %d times: %v", g.asked, g.path)
	}
}

func TestGenerateVideoFromAnImage(t *testing.T) {
	g := &vgw{}
	project := t.TempDir()
	os.WriteFile(filepath.Join(project, "first.png"), png, 0o644)
	c := startVideo(t, g, project)
	r := film(c, map[string]any{"prompt": "it moves", "image": "first.png", "reference_images": []string{"https://example.com/a.png", "first.png"}, "path": "clips/intro.mp4"})
	if r["isError"] == true || !strings.Contains(text(r), filepath.Join(project, "clips", "intro.mp4")) {
		t.Fatalf("%v", r)
	}
	var sent struct {
		In   map[string]string   `json:"input_reference"`
		Refs []map[string]string `json:"reference_images"`
	}
	json.Unmarshal([]byte(g.body[0]), &sent)
	if !strings.HasPrefix(sent.In["image_url"], "data:image/png;base64,") || len(sent.Refs) != 2 || sent.Refs[0]["image_url"] != "https://example.com/a.png" {
		t.Fatalf("asked %s", g.body[0])
	}
	// the same path again is not written over; a path with no extension is a folder, as for images; another video extension becomes .mp4
	r = film(c, map[string]any{"prompt": "it moves", "path": "clips/intro.mp4"})
	r2 := film(c, map[string]any{"prompt": "it moves", "path": "clips/outro"})
	r3 := film(c, map[string]any{"prompt": "it moves", "path": "clips/end.mov"})
	if !strings.Contains(text(r), filepath.Join(project, "clips", "intro-2.mp4")) || !strings.Contains(text(r2), filepath.Join(project, "clips", "outro")+string(filepath.Separator)+"it-moves-") || !strings.Contains(text(r3), filepath.Join(project, "clips", "end.mp4")) {
		t.Fatalf("%q %q %q", text(r), text(r2), text(r3))
	}
}

func TestGenerateVideoSaysWhyItFailed(t *testing.T) {
	project := t.TempDir()
	c := startVideo(t, &vgw{ending: "failed", polls: 1}, project)
	r := film(c, map[string]any{"prompt": "x"})
	if r["isError"] != true || !strings.Contains(text(r), "the video failed: image_url must either be a base64-encoded image or a URL.") {
		t.Fatalf("%v", r)
	}
	if files, _ := filepath.Glob(filepath.Join(project, VideoFolder, "*")); len(files) != 0 {
		t.Fatalf("a failed video was saved: %v", files)
	}
	c = startVideo(t, &vgw{}, project)
	r = film(c, map[string]any{"prompt": "REFUSED", "seconds": 99})
	if r["isError"] != true || !strings.Contains(text(r), "no video: Duration must be between 1 and 15 seconds") {
		t.Fatalf("%v", r)
	}
}

func TestGenerateVideoGivesUpWaiting(t *testing.T) {
	was := videoWait
	videoWait = 30 * time.Millisecond
	defer func() { videoWait = was }()
	c := startVideo(t, &vgw{ending: "stuck"}, t.TempDir())
	r := film(c, map[string]any{"prompt": "x"})
	if r["isError"] != true || !strings.Contains(text(r), "video_grok.r1.1") || !strings.Contains(text(r), "wasn't ready") {
		t.Fatalf("%v", r)
	}
}

// A status check the vendor answers 429 (SKULLVEK's WorkBuddy videos,
// "workbuddy: 429 Too Many Requests: Too many requests.") hasn't failed
// the video: it is asked after again, no sooner than the Retry-After, and
// saved once made.
func TestGenerateVideoWaitsOutABusyVendor(t *testing.T) {
	g := &vgw{polls: 1, busy: 3}
	project := t.TempDir()
	c := startVideo(t, g, project)
	r := film(c, map[string]any{"prompt": "a kite"})
	if r["isError"] == true || !strings.Contains(text(r), filepath.Join(project, VideoFolder)) {
		t.Fatalf("a busy vendor failed the video: %v", r)
	}
	if files, _ := filepath.Glob(filepath.Join(project, VideoFolder, "a-kite-*.mp4")); len(files) != 1 {
		t.Fatalf("saved %v", files)
	}
	// 3 busy answers, 1 in progress, 1 done
	if len(g.at) != 5 || g.asked != 2 {
		t.Fatalf("asked %d times (%d answered): %v", len(g.at), g.asked, g.path)
	}

	// the vendor's Retry-After is waited out before asking again
	g = &vgw{busy: 1, retryAfter: "1"}
	c = startVideo(t, g, t.TempDir())
	if r := film(c, map[string]any{"prompt": "a kite"}); r["isError"] == true {
		t.Fatalf("%v", r)
	}
	if len(g.at) != 2 || g.at[1].Sub(g.at[0]) < 900*time.Millisecond {
		t.Fatalf("asked again %v after a Retry-After of 1 s", g.at[1].Sub(g.at[0]))
	}
}

// A video's own id, which an error answered with (or the gateway's own
// image server started), is waited on by generation_result and saved,
// not "magpie-image may have been restarted".
func TestGenerationResultWaitsOnAVideoByItsID(t *testing.T) {
	g := &vgw{polls: 1, busy: 1}
	project := t.TempDir()
	c := startVideo(t, g, project)
	r := c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": "video_grok.r1.1"}})
	out := text(r)
	if r["isError"] == true || !strings.Contains(out, "video with grok/grok-imagine-video") || !strings.Contains(out, filepath.Join(project, VideoFolder)) {
		t.Fatalf("%v", r)
	}
	files, _ := filepath.Glob(filepath.Join(project, VideoFolder, "video-*.mp4"))
	if len(files) != 1 {
		t.Fatalf("saved %v", files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != string(mp4) {
		t.Fatalf("file %q", b)
	}
	// asked again, it is the same job's answer: not fetched twice
	r = c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": "video_grok.r1.1"}})
	if r["isError"] == true || text(r) != out {
		t.Fatalf("again: %v", r)
	}
	if n := strings.Count(strings.Join(g.path, "\n"), "/content"); n != 1 {
		t.Fatalf("fetched %d times: %v", n, g.path)
	}
	// an id that names no video is still no job
	r = c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": "video-1-9"}})
	if r["isError"] != true || !strings.Contains(text(r), "no image or video is being made") {
		t.Fatalf("unknown: %v", r)
	}
}

// A video's id is what the model wrote: it is asked after as one part of
// the path, never as another of the gateway's routes with magpie's key.
func TestGenerationResultIDIsOnePartOfThePath(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	c := start(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gateway.ImageMCPPath {
			mu.Lock()
			asked = append(asked, r.RequestURI)
			mu.Unlock()
		}
		http.NotFound(w, r)
	}), t.TempDir())
	for id, want := range map[string]string{
		"video_x/../../magpie/quotas": "/v1/videos/video_x%2F..%2F..%2Fmagpie%2Fquotas",
		"video_x?model=y#z":           "/v1/videos/video_x%3Fmodel=y%23z",
		"video_x\x01y":                "/v1/videos/video_x%01y",
	} {
		mu.Lock()
		asked = nil
		mu.Unlock()
		r := c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": id}})
		mu.Lock()
		if r["isError"] != true || len(asked) != 1 || asked[0] != want {
			t.Errorf("%q: asked %q, want %q: %v", id, asked, want, r)
		}
		mu.Unlock()
	}
}

func TestGenerateVideoRefusesWhatIsNotAVideo(t *testing.T) {
	c := startVideo(t, &vgw{content: []byte("<html>not a video</html>")}, t.TempDir())
	r := film(c, map[string]any{"prompt": "x"})
	if r["isError"] != true || !strings.Contains(text(r), "isn't a video") {
		t.Fatalf("%v", r)
	}
}

// zhenghaojia1 on X: their relay's model takes aspect_ratio and no size; the
// tool dropped the first without a word. Fields of the vendor's own go to
// /v1/videos as they are, and no size goes unless one is given.
func TestGenerateVideoSendsTheVendorsOwnFields(t *testing.T) {
	g := &vgw{}
	c := startVideo(t, g, t.TempDir())
	for _, c2 := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"prompt": "x"}, `{"prompt":"x"}`},
		{map[string]any{"prompt": "x", "size": nil, "vendor_params": map[string]any{"aspect_ratio": "9:16", "cfg": 7}}, `{"aspect_ratio":"9:16","cfg":7,"prompt":"x"}`},
		{map[string]any{"prompt": "x", "aspect_ratio": "9:16", "wait_for_previous": true}, `{"aspect_ratio":"9:16","prompt":"x"}`},
	} {
		n := len(g.body)
		if r := film(c, c2.args); r["isError"] == true || len(g.body) <= n || g.body[n] != c2.want {
			t.Errorf("%v: asked %v, want %s (%v)", c2.args, g.body[n:], c2.want, r["isError"])
		}
	}
	n := len(g.body)
	if r := film(c, map[string]any{"prompt": "x", "vendor_params": map[string]any{"size": "1280x720"}}); r["isError"] != true || !strings.Contains(text(r), "vendor_params can't hold size") || len(g.body) != n {
		t.Errorf("a size in vendor_params: %v", r)
	}
}

// The same for generate_image and /v1/images/generations (#11907).
func TestGenerateImageSendsTheVendorsOwnFields(t *testing.T) {
	g := &gw{}
	c := start(t, g, t.TempDir())
	draw := func(args map[string]any) map[string]any {
		return c.call("tools/call", map[string]any{"name": "generate_image", "arguments": args})
	}
	for _, c2 := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"prompt": "x"}, `{"n":1,"prompt":"x","response_format":"b64_json"}`},
		{map[string]any{"prompt": "x", "vendor_params": map[string]any{"negative_prompt": "text", "cfg": 7}}, `{"cfg":7,"n":1,"negative_prompt":"text","prompt":"x","response_format":"b64_json"}`},
		{map[string]any{"prompt": "x", "seed": 42, "wait_for_previous": true}, `{"n":1,"prompt":"x","response_format":"b64_json","seed":42}`},
	} {
		n := len(g.body)
		if r := draw(c2.args); r["isError"] == true || len(g.body) != n+1 || g.body[n] != c2.want {
			t.Errorf("%v: asked %v, want %s (%v)", c2.args, g.body[n:], c2.want, r["isError"])
		}
	}
	n := len(g.body)
	if r := draw(map[string]any{"prompt": "x", "vendor_params": map[string]any{"size": "16:9"}}); r["isError"] != true || !strings.Contains(text(r), "vendor_params can't hold size") || len(g.body) != n {
		t.Errorf("a size in vendor_params: %v", r)
	}
}

func TestGenerateVideoChecksItsArguments(t *testing.T) {
	c := startVideo(t, &vgw{}, t.TempDir())
	for name, args := range map[string]map[string]any{
		"no prompt":            {"prompt": "  "},
		"fractional seconds":   {"prompt": "x", "seconds": 2.5},
		"zero seconds":         {"prompt": "x", "seconds": 0.0},
		"seconds not a number": {"prompt": "x", "seconds": "a few"},
		"a missing image":      {"prompt": "x", "image": "nope.png"},
	} {
		if r := film(c, args); r["isError"] != true {
			t.Errorf("%s: %v", name, r)
		}
	}
	// seconds may come as a string
	if r := film(c, map[string]any{"prompt": "x", "seconds": "6"}); r["isError"] == true {
		t.Errorf("seconds \"6\": %v", r)
	}
}

// fileURI is p as a client names a root: file:///C:/p on Windows.
func fileURI(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// A root or a reference given as a file:// URI is the file it names, a
// drive's or a share's on Windows.
func TestFilePath(t *testing.T) {
	cases := map[string]string{"file:///tmp/a%20b.png": "/tmp/a b.png"}
	if runtime.GOOS == "windows" {
		cases = map[string]string{
			"file:///C:/Users/me/a%20b":    `C:\Users\me\a b`,
			"file:///c%3A/Users/me/p":      `c:\Users\me\p`,
			"file://server/share/p/i.png":  `\\server\share\p\i.png`,
			"file://localhost/D:/work/one": `D:\work\one`,
		}
	}
	for in, want := range cases {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := filePath(u); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// #575: an image model that takes longer than the agent gives a tool call
// (ZCode's 30 s, the MCP SDK's 60 s) is answered "still being made" before
// then, with an id generation_result waits on; the image is still saved,
// and asked for once.
func TestSlowImageAnswersBeforeTheAgentGivesUp(t *testing.T) {
	wasWithin, wasEvery := answerWithin, progressEvery
	answerWithin, progressEvery = 150*time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { answerWithin, progressEvery = wasWithin, wasEvery })
	g := &gw{}
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(700 * time.Millisecond)
		g.ServeHTTP(w, r)
	})
	project := t.TempDir()
	c := start(t, slow, project)
	c.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"roots": map[string]any{}}, "clientInfo": map[string]any{"name": "zcode", "version": "1"}})
	began := time.Now()
	r := c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "a whale", "path": "whale.png"}, "_meta": map[string]any{"progressToken": "tok-1"}})
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Fatalf("the call took %s, past what the agent gives it: %v", took, r)
	}
	m := regexp.MustCompile(`generation_result with id "([^"]+)"`).FindStringSubmatch(text(r))
	if r["isError"] == true || m == nil {
		t.Fatalf("%v", r)
	}
	if len(c.notes) == 0 || c.notes[0]["method"] != "notifications/progress" || c.notes[0]["params"].(map[string]any)["progressToken"] != "tok-1" {
		t.Fatalf("progress %v", c.notes)
	}
	tools, _ := json.Marshal(c.call("tools/list", map[string]any{}))
	if !strings.Contains(string(tools), `"generation_result"`) {
		t.Fatalf("tools %s", tools)
	}
	saved := filepath.Join(project, "whale.png")
	var out string
	for range 20 {
		r = c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": m[1]}})
		if out = text(r); r["isError"] == true || strings.Contains(out, saved) {
			break
		}
	}
	if r["isError"] == true || !strings.Contains(out, saved) {
		t.Fatalf("%v", r)
	}
	if b, _ := os.ReadFile(saved); string(b) != string(png) {
		t.Fatalf("file %q", b)
	}
	// asked again, it says the same; the gateway was asked once
	if r = c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": m[1]}}); !strings.Contains(text(r), saved) || len(g.path) != 1 {
		t.Fatalf("%v, asked %v", r, g.path)
	}
	if r = c.call("tools/call", map[string]any{"name": "generation_result", "arguments": map[string]any{"id": "image-0-0"}}); r["isError"] != true {
		t.Fatalf("an unknown id: %v", r)
	}
}

// The model asked is the one the gateway says it is, named to the images
// API; one it doesn't know is a tool error and nothing is drawn.
func TestGenerateTakesTheModel(t *testing.T) {
	g := &gw{}
	project := t.TempDir()
	c := start(t, g, project)
	c.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"roots": map[string]any{}}, "clientInfo": map[string]any{"name": "claude-code", "version": "2.1.0"}})
	r := c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "a magpie", "model": "painter", "complexity": "low"}})
	if r["isError"] == true || len(g.body) != 1 || !strings.Contains(g.body[0], `"model":"art/painter"`) || !strings.Contains(g.body[0], `"complexity":"low"`) {
		t.Fatalf("%v: asked %v", r, g.body)
	}
	r = c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "a magpie", "model": "art/nope"}})
	if r["isError"] != true || !strings.Contains(text(r), "art/gpt-image-1, art/painter") || len(g.body) != 1 {
		t.Fatalf("%v: asked %v", r, g.body)
	}
	r = c.call("tools/call", map[string]any{"name": "generate_image", "arguments": map[string]any{"prompt": "a magpie"}})
	if r["isError"] == true || len(g.body) != 2 || strings.Contains(g.body[1], `"model"`) {
		t.Fatalf("%v: asked %v", r, g.body)
	}
}

// With MAGPIE_ADDR pinned beyond loopback, the gateway takes only a named
// key, and refused the loopback token every image call sent with 401
// (#8879). Each of the server's three ways of asking the gateway sends the
// sharing key there; at a loopback address it still sends the token.
func TestImageServerSendsTheSharingKeyBeyondLoopback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_ADDR", "192.0.2.1:3425") // the gateway pinned to that address
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	key := access.LANSecret()
	if key == "" {
		t.Fatal("no sharing key made")
	}
	var mu sync.Mutex
	var got []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/images/generations":
			// refused, so nothing is saved: only the request's key is looked at
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"no model draws"}}`)
		case gateway.ImageMCPPath:
			io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer up.Close()
	to, _ := url.Parse(up.URL)
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	for _, c := range []struct{ base, want string }{
		{"http://192.0.2.1:3425", "Bearer " + key},
		{"http://127.0.0.1:3425", "Bearer " + gateway.Token},
		// MAGPIE_GATEWAY naming another computer: never this magpie's key
		{"http://198.51.100.7:3425", "Bearer " + gateway.Token},
	} {
		got = nil
		s := &server{gateway: c.base, client: client, agent: "x", pending: map[string]chan rpc{}}
		if _, err := s.generate(json.RawMessage(`{"prompt":"x"}`), nil, caller{agent: "x"}); err == nil || !strings.Contains(err.Error(), "no model draws") {
			t.Fatalf("%s: generate: %v", c.base, err)
		}
		if _, _, err := s.call(caller{agent: "x"}, http.MethodGet, "/v1/models", nil); err != nil {
			t.Fatalf("%s: call: %v", c.base, err)
		}
		if _, _, err := s.ask("tools/list", nil); err != nil {
			t.Fatalf("%s: ask: %v", c.base, err)
		}
		mu.Lock()
		if len(got) != 3 {
			t.Fatalf("%s: asked %q, want 3 requests", c.base, got)
		}
		for _, g := range got {
			if !strings.HasSuffix(g, " "+c.want) {
				t.Errorf("%s: %s, want %s", c.base, g, c.want)
			}
		}
		mu.Unlock()
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
