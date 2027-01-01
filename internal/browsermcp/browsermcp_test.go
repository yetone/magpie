package browsermcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcprelay"
)

// Each line goes to the gateway's browser server with this process's
// session, and its answer comes back a line; a notification is answered
// nothing, and a gateway that can't be reached is said so, by id.
func TestBridgePassesLinesWithItsSession(t *testing.T) {
	var mu sync.Mutex
	var sessions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gateway.BrowserMCPPath || r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		mu.Lock()
		sessions = append(sessions, r.Header.Get(gateway.BrowserSessionHeader))
		mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
		}
		json.Unmarshal(b, &m)
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"method": m.Method}})
	}))
	defer srv.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n\n" +
		`{"jsonrpc":"2.0","id":"b","method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := serve(in, &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(out.String(), `"method":"initialize"`) || !strings.Contains(out.String(), `"id":"b"`) {
		t.Fatalf("out: %q", out.String())
	}
	if len(sessions) != 3 || sessions[0] == "" || sessions[0] != sessions[1] || sessions[1] != sessions[2] {
		t.Fatalf("sessions: %q", sessions)
	}

	out.Reset()
	srv.Close()
	if err := serve(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n"), &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), "magpie isn't running") {
		t.Fatalf("gateway gone: %q", out.String())
	}
}

// A bridge pointed at the gateway's LAN address must use the sharing key,
// just as an agent wired to that address does. The built-in magpie token is
// accepted only for loopback requests.
func TestBridgeUsesLANKeyForNonLoopbackGateway(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_ADDR", "192.0.2.1:3425") // the gateway pinned to that address
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	want := access.LANSecret()
	if want == "" {
		t.Fatal("LAN key was not created")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+want {
			http.Error(w, "wrong authorization: "+got, http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m struct{ ID json.RawMessage }
		json.Unmarshal(b, &m)
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = strings.SplitN(srv.URL, "://", 2)[0], strings.SplitN(srv.URL, "://", 2)[1]
		return http.DefaultTransport.RoundTrip(r)
	})}
	var out bytes.Buffer
	b := &mcprelay.Bridge{Base: "http://192.0.2.1:3425", Path: gateway.SearchMCPPath, Title: "Magpie Web Search", Key: agent.ClientKeyAt, Ask: askWith(client), Out: &out}
	if err := mcprelay.Relay(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n"), b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":1`) || strings.Contains(out.String(), "401") {
		t.Fatalf("bridge output: %q", out.String())
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// `magpie mcp search` passes each line to the gateway's web search server,
// with no browser session, and a gateway that can't be reached names
// Magpie Web Search.
func TestSearchBridgePassesLines(t *testing.T) {
	var mu sync.Mutex
	var paths, sessions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		sessions = append(sessions, r.Header.Get(gateway.BrowserSessionHeader))
		mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
		}
		json.Unmarshal(b, &m)
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"method": m.Method}})
	}))
	defer srv.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"web_search","arguments":{"query":"magpie"}}}` + "\n")
	var out bytes.Buffer
	if err := serveSearch(in, &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 2 || !strings.Contains(out.String(), `"method":"tools/call"`) {
		t.Fatalf("out: %q", out.String())
	}
	if len(paths) != 3 || paths[0] != gateway.SearchMCPPath || paths[2] != gateway.SearchMCPPath || strings.Join(sessions, "") != "" {
		t.Fatalf("paths %q, sessions %q", paths, sessions)
	}

	out.Reset()
	srv.Close()
	if err := serveSearch(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n"), &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), "Magpie Web Search can't be reached") {
		t.Fatalf("gateway gone: %q", out.String())
	}
}

// magpie mcp vision relays each line to the gateway's image recognition
// server, a relative image path made the agent's folder's on the way
// (the gateway can't know where the agent runs), and says so by id when
// the gateway can't be reached (matrix0487 on Discord).
func TestVisionBridgePassesLines(t *testing.T) {
	var mu sync.Mutex
	var paths, images []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Arguments struct{ Image string }
			}
		}
		json.Unmarshal(b, &m)
		mu.Lock()
		paths = append(paths, r.URL.Path)
		images = append(images, m.Params.Arguments.Image)
		mu.Unlock()
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"method": m.Method}})
	}))
	defer srv.Close()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"analyze_image","arguments":{"image":"shots/a.png","prompt":"what"}}}` + "\n")
	var out bytes.Buffer
	if err := serveVision(in, &out, srv.URL, wd, wd, nil); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 2 || !strings.Contains(out.String(), `"id":2`) {
		t.Fatalf("out: %q", out.String())
	}
	// the bridge passes messages side by side, so they reach the gateway
	// in any order: the one image named is the call's
	named := slices.DeleteFunc(slices.Clone(images), func(v string) bool { return v == "" })
	if len(paths) != 3 || slices.ContainsFunc(paths, func(p string) bool { return p != gateway.VisionMCPPath }) || len(named) != 1 || named[0] != filepath.Join(wd, "shots", "a.png") {
		t.Fatalf("paths %q, images %q", paths, images)
	}

	out.Reset()
	srv.Close()
	if err := serveVision(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n"), &out, srv.URL, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), "Magpie Image Recognition can't be reached") {
		t.Fatalf("gateway gone: %q", out.String())
	}
	if err := RunVision([]string{"extra"}); err == nil {
		t.Fatal("an argument was taken")
	}
}

func TestVisionBridgeReadsWSLPaths(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			ID     int
			Params struct {
				Arguments struct{ Image string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if r.URL.Path != gateway.VisionMCPPath {
			t.Errorf("request path = %q", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": call.ID, "result": call.Params.Arguments.Image,
		})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_GATEWAY", srv.URL)

	const share = `\\wsl$\Magpie-7929-Test`
	cases := []struct {
		image, want string
	}{
		{"/home/me/image.png", share + `\home\me\image.png`},
		{"file:///home/me/image%20one.png", share + `\home\me\image one.png`},
		{"/win/c/shots/image.png", `C:\shots\image.png`},
		{"~/image.png", share + `\home\me\image.png`},
		{"./image.png", filepath.Join(wd, "image.png")},
		{`C:\shots\image.png`, `C:\shots\image.png`},
		{"https://example.com/image.png", "https://example.com/image.png"},
		{"data:image/png;base64,aGVsbG8=", "data:image/png;base64,aGVsbG8="},
	}
	in, err := os.CreateTemp(wd, "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	for id, tc := range cases {
		image, _ := json.Marshal(tc.image)
		if _, err := fmt.Fprintf(in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"analyze_image","arguments":{"image":%s}}}`+"\n", id+1, image); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(wd, "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	if err := RunVision([]string{"--wsl", "Magpie-7929-Test", "--mount", "/win", "--home", "/home/me"}); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	results := map[int]string{}
	decoder := json.NewDecoder(out)
	for decoder.More() {
		var response struct {
			ID     int
			Result string
		}
		if err := decoder.Decode(&response); err != nil {
			t.Fatal(err)
		}
		results[response.ID] = response.Result
	}
	for id, tc := range cases {
		if got := results[id+1]; got != tc.want {
			t.Errorf("image %q: gateway saw %q, want %q", tc.image, got, tc.want)
		}
	}
}

// Only analyze_image's and read_video's relative path is made the
// folder's: an absolute path, the home's, a URL, a drive, another tool,
// another argument and another method go as written, byte for byte.
func TestPathFromLeavesTheRest(t *testing.T) {
	wd := t.TempDir()
	imageFrom := func(b []byte, wd string, toLocal func(string) string) []byte {
		if toLocal == nil {
			return mcprelay.PathFrom(b, "analyze_image", "image", wd, nil)
		}
		return mcprelay.PathFrom(b, "analyze_image", "image", wd, func(p string) string { return wslFilePath(p, toLocal) })
	}
	call := func(name, image string) string {
		return `{"jsonrpc":"2.0","id":"x-1","method":"tools/call","params":{"name":"` + name + `","arguments":{"image":"` + image + `"}}}`
	}
	abs := filepath.Join(wd, "abs.png")
	absJSON, _ := json.Marshal(abs)
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":"x-1","method":"tools/call","params":{"name":"analyze_image","arguments":{"image":` + string(absJSON) + `}}}`,
		call("analyze_image", "~/a.png"),
		call("analyze_image", "https://example.com/a.png"),
		call("analyze_image", "data:image/png;base64,aGVsbG8="),
		call("analyze_image", "file:///a.png"),
		call("analyze_image", "C:/shots/a.png"),
		call("generate_image", "a.png"),
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{"image":"a.png"}}`,
		`not json`,
	} {
		if got := string(imageFrom([]byte(line), wd, nil)); got != line {
			t.Errorf("%s\n became %s", line, got)
		}
	}
	got := imageFrom([]byte(call("analyze_image", "a.png")), wd, nil)
	var m struct {
		ID     string
		Params struct {
			Arguments struct{ Image string }
		}
	}
	if err := json.Unmarshal(got, &m); err != nil || m.ID != "x-1" || m.Params.Arguments.Image != filepath.Join(wd, "a.png") {
		t.Fatalf("relative: %s", got)
	}
}

// read_video's path is the agent's own folder's when the agent started
// this program, a Linux agent's is mapped, and behind the MCP router,
// which runs it in a folder of its own, a relative one goes as written
// for the gateway to refuse rather than be another file.
func TestVisionBridgeReadsVideoPaths(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			ID     int
			Params struct {
				Arguments struct {
					Path  string
					Start float64
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil || call.Params.Arguments.Start != 1.5 {
			t.Errorf("request: %v %+v", err, call)
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": call.Params.Arguments.Path})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_GATEWAY", srv.URL)
	wd := t.TempDir()
	const share = `\\wsl$\Magpie-Test`
	wsl := func(p string) string { return share + strings.ReplaceAll(p, "/", `\`) }
	line := func(p string) io.Reader {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "read_video", "arguments": map[string]any{"path": p, "start": 1.5}}})
		return bytes.NewReader(append(b, '\n'))
	}
	abs := filepath.Join(wd, "abs.mp4")
	for _, c := range []struct {
		name, path, want string
		serve            func(in io.Reader, out io.Writer) error
	}{
		{"the agent's own, relative", "clips/a.mp4", filepath.Join(wd, "clips", "a.mp4"), func(in io.Reader, out io.Writer) error { return serveVision(in, out, srv.URL, wd, wd, nil) }},
		{"the agent's own, whole", abs, abs, func(in io.Reader, out io.Writer) error { return serveVision(in, out, srv.URL, wd, wd, nil) }},
		{"a Linux agent's", "/home/me/a.mp4", share + `\home\me\a.mp4`, func(in io.Reader, out io.Writer) error { return serveVision(in, out, srv.URL, wd, wd, wsl) }},
		{"the router's, relative", "clips/a.mp4", "clips/a.mp4", func(in io.Reader, out io.Writer) error { return Serve("vision")(in, out, wd) }},
		{"the router's, whole", abs, abs, func(in io.Reader, out io.Writer) error { return Serve("vision")(in, out, wd) }},
	} {
		var out bytes.Buffer
		if err := c.serve(line(c.path), &out); err != nil {
			t.Fatal(err)
		}
		var got struct{ Result string }
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Result != c.want {
			t.Errorf("%s: the gateway saw %q, want %q", c.name, got.Result, c.want)
		}
	}
}

// A call the agent gives up on ends at the gateway, which ends the program
// decoding its video, and gets no answer.
func TestVisionBridgeEndsACancelledCall(t *testing.T) {
	asked, ended := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(asked)
		<-r.Context().Done()
		close(ended)
	}))
	defer srv.Close()
	in, agent := io.Pipe()
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- serveVision(in, &out, srv.URL, "", "", nil) }()
	io.WriteString(agent, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"read_video","arguments":{"path":"/a.mp4"}}}`+"\n")
	<-asked
	io.WriteString(agent, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":5}}`+"\n")
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Error("the gateway's request went on")
		srv.CloseClientConnections()
	}
	agent.Close()
	if err := <-done; err != nil || out.Len() != 0 {
		t.Fatalf("%v, answered %q", err, out.String())
	}
}

// Behind magpie's MCP router this one process serves every agent, so a
// call that names its caller's session in _meta goes on in that session,
// each caller in a tab of its own; every other message, and a call with
// no such session, goes in this process's own.
func TestBridgeTakesTheRoutersCaller(t *testing.T) {
	own := "stdio-abc"
	for _, c := range []struct{ body, want string }{
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_tabs","_meta":{"magpie/session":"hub-claude-1"}}}`, "hub:hub-claude-1"},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_tabs","_meta":{"magpie/session":" "}}}`, own},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_tabs"}}`, own},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"magpie/session":"hub-claude-1"}}}`, own},
		{`not json`, own},
	} {
		if got := mcprelay.CallerSession([]byte(c.body), own); got != c.want {
			t.Errorf("%s: %q, want %q", c.body, got, c.want)
		}
	}
}

// magpie mcp memory relays each line to the gateway's memory server with
// the folder the agent started it in, and, from initialize on, the client
// name the agent gave, so the gateway knows the project and the agent.
func TestMemoryBridgeSendsFolderAndClient(t *testing.T) {
	var mu sync.Mutex
	type seen struct{ path, method, cwd, client string }
	var got []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
		}
		json.Unmarshal(b, &m)
		mu.Lock()
		got = append(got, seen{r.URL.Path, m.Method, r.Header.Get(gateway.MemoryCwdHeader), r.Header.Get(gateway.MemoryClientHeader)})
		mu.Unlock()
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"claude-code","version":"2"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory_search","arguments":{"query":"x"}}}` + "\n")
	var out bytes.Buffer
	if err := serveMemory(in, &out, srv.URL, "/work/repo"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	for _, g := range got {
		if g.path != gateway.MemoryMCPPath || g.cwd != "/work/repo" || g.client != "claude-code" {
			t.Fatalf("%s sent %+v", g.method, g)
		}
	}
	if n := strings.Count(strings.TrimSpace(out.String()), "\n") + 1; n != 2 {
		t.Fatalf("out: %q", out.String())
	}
}

func TestClientName(t *testing.T) {
	for in, want := range map[string]string{
		`{"method":"initialize","params":{"clientInfo":{"name":" codex-mcp-client "}}}`: "codex-mcp-client",
		`{"method":"tools/call","params":{"clientInfo":{"name":"codex"}}}`:              "",
		`{"method":"initialize","params":{"clientInfo":{"name":"a\nb"}}}`:               "",
		`not json`: "",
	} {
		if got := mcprelay.ClientName([]byte(in)); got != want {
			t.Errorf("clientName(%s) = %q, want %q", in, got, want)
		}
	}
}

// Over stdio, as over HTTP, memory_context says who the server takes the
// agent for and which project, and a save names another project's folder
// (#6392, Norethcy on X): the real gateway, behind magpie mcp memory.
func TestMemoryBridgeContextAndProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	gw := httptest.NewServer(gateway.New().Handler())
	defer gw.Close()
	d := t.TempDir()
	repo := func(name string) string {
		dir := filepath.Join(d, name)
		gitInit(t, filepath.Join(dir, ".git"))
		cfg := "[remote \"origin\"]\n\turl = https://github.com/someone/" + name + ".git\n"
		if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	here, target := repo("organizer"), repo("target")
	// the relay sends lines at once, so the search goes in a second run
	byID := map[string]string{}
	for _, calls := range []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory_context","arguments":{}}}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory_save","arguments":{"text":"Builds run on mote","kind":"fact","project":"../target"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"memory_search","arguments":{"scope":"project","project":"` + filepath.ToSlash(target) + `"}}}`,
	} {
		in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"codex","version":"memory-migration"}}}` + "\n" +
			`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" + calls + "\n")
		var out bytes.Buffer
		if err := serveMemory(in, &out, gw.URL, here); err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			var m struct{ ID json.RawMessage }
			json.Unmarshal([]byte(l), &m)
			byID[string(m.ID)] = l
		}
	}
	for id, want := range map[string]string{
		"2": `Agent: codex (from the client named at magpie mcp memory's initialize)`,
		"3": `this project (github.com/someone/target)`,
		"4": `(looked in: project github.com/someone/target)`,
	} {
		if !strings.Contains(byID[id], want) {
			t.Fatalf("call %s: %s, want %q", id, byID[id], want)
		}
	}
	if !strings.Contains(byID["2"], "Project: github.com/someone/organizer") || !strings.Contains(byID["4"], "Builds run on mote") {
		t.Fatalf("answers: %v", byID)
	}
}

// gitInit lays out at dotGit what git looks for in a repository's .git
// (provider.GitAt), as git init does: a HEAD, objects and refs.
func gitInit(t *testing.T, dotGit string) {
	t.Helper()
	for _, d := range []string{"objects", "refs/heads"} {
		if err := os.MkdirAll(filepath.Join(dotGit, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dotGit, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// magpie mcp memory names the project its folder is in, as found on the
// agent's computer: a gateway on another computer can't look in that
// folder, and keeps project memories under it (#8880).
func TestMemoryBridgeNamesItsProject(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, filepath.Join(dir, ".git"))
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[remote \"origin\"]\n\turl = https://github.com/acme/app.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Clone())
		mu.Unlock()
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer srv.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"codex","version":"1"}}}` + "\n")
	if err := serveMemory(in, io.Discard, srv.URL, dir); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("asked %d times", len(got))
	}
	h := got[0]
	if h.Get(gateway.MemoryProjectKeyHeader) != "github.com/acme/app" || h.Get(gateway.MemoryProjectNameHeader) != "app" || h.Get(gateway.MemoryProjectRootHeader) != dir {
		t.Fatalf("project headers: %v", h)
	}
	if h.Get(gateway.MemoryCwdHeader) != dir || h.Get(gateway.MemoryClientHeader) != "codex" {
		t.Fatalf("folder and client: %v", h)
	}
}

// A bridge pointed (MAGPIE_GATEWAY) at another computer's gateway never
// hands it this magpie's sharing key, with which whoever runs that address
// could spend every subscription this magpie shares: it sends the loopback
// token, which spends nothing.
func TestBridgeKeepsTheSharingKeyFromAnotherComputer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_ADDR", "192.0.2.1:3425")
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	key := access.LANSecret()
	if key == "" {
		t.Fatal("LAN key was not created")
	}
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		var m struct{ ID json.RawMessage }
		json.Unmarshal(b, &m)
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = strings.SplitN(srv.URL, "://", 2)[0], strings.SplitN(srv.URL, "://", 2)[1]
		return http.DefaultTransport.RoundTrip(r)
	})}
	for _, base := range []string{"http://198.51.100.7:3425", "http://friend.example:3425", "https://magpie.example.com"} {
		got = ""
		var out bytes.Buffer
		b := &mcprelay.Bridge{Base: base, Path: gateway.MemoryMCPPath, Title: "Magpie Memory", Key: agent.ClientKeyAt, Ask: askWith(client), Out: &out}
		if err := mcprelay.Relay(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n"), b); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, key) || got != "Bearer "+gateway.Token {
			t.Errorf("%s was sent %q, want the loopback token, never the sharing key", base, got)
		}
	}
}

func TestArtifactsBridgeReadsWSLPathsFromAWindowsFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	type publishArgs struct {
		FilePath string                     `json:"file_path"`
		Files    map[string]json.RawMessage `json:"files"`
	}
	received := make(chan publishArgs, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			Params struct {
				Arguments json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		var args publishArgs
		if err := json.Unmarshal(call.Params.Arguments, &args); err != nil {
			t.Errorf("decode arguments: %v", err)
			return
		}
		received <- args
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_GATEWAY", srv.URL)

	in, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	_, err = in.WriteString(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"file_path":"file:///home/me/demo%20page.html","files":{"style.css":{"from":"/home/me/style.css"},"app.js":"/win/c/work/app.js","relative.css":"./relative.css","native.js":"C:\\work\\native.js","inline.txt":{"text":"/home/me/literal"},"retired.txt":null}}}}` + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	if err := RunArtifacts([]string{"--wsl", "Magpie-7929-Test", "--mount", "/win"}); err != nil {
		t.Fatal(err)
	}
	var args publishArgs
	select {
	case args = <-received:
	default:
		t.Fatal("gateway did not receive a publish")
	}
	const share = `\\wsl$\Magpie-7929-Test`
	if want := share + `\home\me\demo page.html`; args.FilePath != want {
		t.Errorf("page = %q, want %q", args.FilePath, want)
	}
	for name, want := range map[string]string{
		"style.css":    `{"from":"\\\\wsl$\\Magpie-7929-Test\\home\\me\\style.css"}`,
		"app.js":       `"C:\\work\\app.js"`,
		"relative.css": `"./relative.css"`,
		"native.js":    `"C:\\work\\native.js"`,
		"inline.txt":   `{"text":"/home/me/literal"}`,
		"retired.txt":  `null`,
	} {
		if got := string(args.Files[name]); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
}

// serveMailbox asks for Streamable HTTP event streams, writes each
// notifications/progress event to stdout as it arrives before the final
// response, and cancels an in-flight wait on notifications/cancelled
// (zhDoveLie on X).
func TestServeMailboxStreamsSSEAndCancels(t *testing.T) {
	gate := make(chan struct{})
	var closeGate sync.Once
	unlock := func() { closeGate.Do(func() { close(gate) }) }
	defer unlock()
	var accept string
	cancelled := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept = r.Header.Get("Accept")
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if string(msg.ID) == "2" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fl, _ := w.(http.Flusher)
			io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":\"c\",\"progress\":1}}\n\n")
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
			cancelled <- struct{}{}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":\"t\",\"progress\":1}}\n\n")
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"done\"}]}}\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer srv.Close()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- serveMailbox(inR, outW, srv.URL, t.TempDir())
		outW.Close()
	}()

	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	// 1. Progress notification arrives on stdout BEFORE the final result is released.
	io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"c","timeout":300},"_meta":{"progressToken":"t"}}}`+"\n")
	select {
	case l := <-lines:
		if !strings.Contains(l, `"notifications/progress"`) || !strings.Contains(l, `"progressToken":"t"`) {
			t.Fatalf("first stdout line: %s, want notifications/progress", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("progress notification was not flushed before final response")
	}
	if !strings.Contains(accept, "text/event-stream") {
		t.Fatalf("Accept header %q lacks text/event-stream", accept)
	}
	unlock()
	select {
	case l := <-lines:
		if !strings.Contains(l, `"id":1`) || !strings.Contains(l, `"done"`) {
			t.Fatalf("second stdout line: %s, want final result", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("final response did not arrive")
	}

	// 2. notifications/cancelled cancels the in-flight HTTP request immediately.
	io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"c","timeout":300},"_meta":{"progressToken":"c"}}}`+"\n")
	select {
	case l := <-lines:
		if !strings.Contains(l, `"notifications/progress"`) {
			t.Fatalf("second call first line: %s", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second call progress did not arrive")
	}
	io.WriteString(inW, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`+"\n")
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight mailbox wait was not cancelled by notifications/cancelled")
	}

	inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("serveMailbox: %v", err)
	}
}

// `magpie mcp hub codex` is the router's address over stdio, for a Codex
// whose proxy catches 127.0.0.1 (bxgz233 on X: "HTTP 502: , when send
// initialize request" with all_proxy=socks5://… in the login shell). It
// reaches the router directly with every proxy variable set to one that
// answers 502 with no body; it carries the session initialize was given
// on each later request, passes a call's event stream (a question for the
// user, answered back), and holds the router's own stream, whose
// tools/list_changed reaches the agent.
func TestHubBridgeKeepsItsSessionPastAProxy(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer bad.Close()
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(k, bad.URL)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	if p := direct().Proxy; p != nil {
		t.Fatal("the bridge's transport takes a proxy")
	}
	var mu sync.Mutex
	var sids []string // each POST's Mcp-Session-Id after initialize, by method
	answered := make(chan string, 1)
	listening := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gateway.HubMCPPath+"codex" || r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		fl, _ := w.(http.Flusher)
		if r.Method == http.MethodGet {
			if r.Header.Get("Mcp-Session-Id") != "s1" || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
				http.Error(w, "no session", 400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, ": magpie\n\n")
			fl.Flush()
			once.Do(func() { close(listening) })
			<-r.Context().Done()
			return
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		if m.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "s1")
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"protocolVersion": "2025-06-18"}})
			return
		}
		mu.Lock()
		sids = append(sids, cmpOr(m.Method, "answer")+"="+r.Header.Get("Mcp-Session-Id"))
		mu.Unlock()
		switch {
		case m.Method == "":
			answered <- string(m.Result)
			w.WriteHeader(http.StatusAccepted)
		case m.Method == "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":\"ask-1\",\"method\":\"elicitation/create\",\"params\":{\"message\":\"Go on?\"}}\n\n")
			fl.Flush()
			select {
			case a := <-answered:
				io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":3,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"told "+strings.ReplaceAll(a, `"`, `\"`)+"\"}]}}\n\n")
			case <-r.Context().Done():
			}
		case len(m.ID) == 0:
			w.WriteHeader(http.StatusAccepted)
		default:
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"tools": []any{}}})
		}
	}))
	defer srv.Close()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	// a failed check ends the bridge and its requests, or srv.Close
	// waits on the router's stream for ever
	defer srv.CloseClientConnections()
	defer inW.Close()
	go func() {
		done <- serveHub(inR, outW, srv.URL, "codex")
		outW.Close()
	}()
	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	next := func(want string) string {
		t.Helper()
		select {
		case l := <-lines:
			if !strings.Contains(l, want) {
				t.Fatalf("stdout %s, want %s", l, want)
			}
			return l
		case <-time.After(5 * time.Second):
			t.Fatalf("no line with %s", want)
		}
		return ""
	}
	io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{"elicitation":{}}}}`+"\n")
	next(`"protocolVersion"`)
	io.WriteString(inW, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
	next(`"tools"`)
	select {
	case <-listening:
	case <-time.After(5 * time.Second):
		t.Fatal("the router's own event stream wasn't held")
	}
	io.WriteString(inW, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"x"}}`+"\n")
	next(`"elicitation/create"`)
	io.WriteString(inW, `{"jsonrpc":"2.0","id":"ask-1","result":{"action":"accept"}}`+"\n")
	next(`told {\"action\":\"accept\"}`)
	inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	// the bridge passes messages side by side, so in any order
	want := []string{"answer=s1", "notifications/initialized=s1", "tools/call=s1", "tools/list=s1"}
	slices.Sort(sids)
	if !slices.Equal(sids, want) {
		t.Fatalf("sessions %q, want %q", sids, want)
	}
}

// The router's tools/list_changed, said on its own event stream, reaches
// the agent; the stream is asked again when it ends.
func TestHubBridgePassesListChanged(t *testing.T) {
	was := hubRetry
	hubRetry = [2]time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
	defer func() { hubRetry = was }()
	var mu sync.Mutex
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			mu.Lock()
			gets++
			n := gets
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			if n == 1 {
				return // ended at once: asked again
			}
			io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\"}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		var m struct {
			ID json.RawMessage `json:"id"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		w.Header().Set("Mcp-Session-Id", "s2")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	// a failed check ends the bridge and its requests, or srv.Close
	// waits on the router's stream for ever
	defer srv.CloseClientConnections()
	defer inW.Close()
	go func() {
		done <- serveHub(inR, outW, srv.URL, "codex")
		outW.Close()
	}()
	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n")
	for _, want := range []string{`"id":1`, `"notifications/tools/list_changed"`} {
		select {
		case l := <-lines:
			if !strings.Contains(l, want) {
				t.Fatalf("stdout %q, want %s", l, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no line with %s", want)
		}
	}
	inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// `magpie mcp hub` takes one agent or none, and says how it is run
// otherwise.
func TestRunHubArgs(t *testing.T) {
	for _, args := range [][]string{{""}, {"--x"}, {"codex", "claude"}} {
		if err := RunHub(args); err == nil || !strings.Contains(err.Error(), "usage: magpie mcp hub") {
			t.Errorf("RunHub(%q) = %v", args, err)
		}
	}
}

// Without an agent, `magpie mcp hub` is the router any other app is given
// (Gemini's desktop app takes MCP servers as commands only, lei on
// Discord): its messages and its event stream are both asked of
// gateway.HubMCPAll.
func TestRunHubForAnyApp(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	streamed := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			select {
			case streamed <- struct{}{}:
			default:
			}
			return
		}
		var m struct {
			ID json.RawMessage `json:"id"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		w.Header().Set("Mcp-Session-Id", "s3")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_GATEWAY", srv.URL)
	stdin, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, stdout, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	wasIn, wasOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = stdin, stdout
	done := make(chan error, 1)
	go func() { done <- RunHub(nil) }()
	line := make(chan string, 1)
	go func() {
		l, _ := bufio.NewReader(out).ReadString('\n')
		line <- l
	}()
	io.WriteString(in, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n")
	var ran error
	ended := false
	select {
	case <-streamed:
	case ran = <-done:
		ended = true
	case <-time.After(10 * time.Second):
	}
	in.Close()
	if !ended {
		ran = <-done
	}
	os.Stdin, os.Stdout = wasIn, wasOut
	stdout.Close()
	if l := <-line; ran != nil || !strings.Contains(l, `"id":1`) {
		t.Fatalf("RunHub(nil) = %v, stdout %q", ran, l)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"POST " + gateway.HubMCPAll, "GET " + gateway.HubMCPAll}; !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
