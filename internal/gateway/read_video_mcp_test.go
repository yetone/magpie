package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/videoread"
)

// videoCall is a tools/call of read_video with args.
func videoCall(args map[string]any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": readVideoTool, "arguments": args}})
	return string(b)
}

// aVideo is a clip of internal/videoread's: 8 s of 320x180 at 10 pictures
// a second, a tone from 2 s to 3 s.
func aVideo(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "videoread", "testdata", "even.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// listedTools are the tools m lists.
func listedTools(m mcpReply) []string {
	var out []string
	for _, x := range m.Result.Tools {
		out = append(out, x.Name)
	}
	return out
}

// A video on this computer comes back as what the agent's own model takes
// (#9958, #10080, #10156): what was read, each frame under its number and
// time, then the sound; with image recognition off, as no model of
// magpie's looks at it, and with no structuredContent, which Codex would
// give its model in place of the pictures.
func TestReadVideoGivesFramesThenSound(t *testing.T) {
	if runtime.GOOS != "darwin" {
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			t.Skip("no ffmpeg on this computer to decode a video with")
		}
	}
	fresh(t)
	h := lanGuard(New().Handler())
	const here = "127.0.0.1:50000"
	init := visionPost(h, here, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`).Body.String()
	// Codex shows its model the first 250 letters or so of them until it
	// looks for a tool, so what each is for is within those
	var says struct{ Result struct{ Instructions string } }
	json.Unmarshal([]byte(init), &says)
	first := []rune(says.Result.Instructions)
	if short := string(first[:min(len(first), 250)]); !strings.Contains(short, "when you are given a video's path") || !strings.Contains(short, "can't see images") {
		t.Fatalf("the start of the instructions doesn't say what each tool is for: %s", short)
	}
	if got := listedTools(readMCP(t, visionPost(h, here, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))); !slices.Equal(got, []string{visionMCPTool, readVideoTool}) {
		t.Fatalf("tools/list: %v", got)
	}
	w := visionPost(h, here, videoCall(map[string]any{"path": aVideo(t), "start": 2, "end": 3, "fps": 2}))
	var m struct {
		Result struct {
			IsError           bool
			StructuredContent json.RawMessage
			Content           []struct{ Type, Text, MimeType, Data string }
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || m.Result.IsError {
		t.Fatalf("%v: %s", err, w.Body.String())
	}
	if len(m.Result.StructuredContent) != 0 {
		t.Errorf("structuredContent %s", m.Result.StructuredContent)
	}
	var kinds, texts []string
	for _, c := range m.Result.Content {
		kinds = append(kinds, c.Type)
		b, err := base64.StdEncoding.DecodeString(c.Data)
		switch {
		case err != nil:
			t.Fatal(err)
		case c.Type == "text":
			texts = append(texts, c.Text)
		case c.Type == "image" && (c.MimeType != "image/jpeg" || http.DetectContentType(b) != "image/jpeg"),
			c.Type == "audio" && (c.MimeType != "audio/wav" || http.DetectContentType(b) != "audio/wave"):
			t.Errorf("%s of %s is %s", c.Type, c.MimeType, http.DetectContentType(b))
		}
	}
	if want := []string{"text", "text", "image", "text", "image", "text", "audio"}; !slices.Equal(kinds, want) {
		t.Fatalf("blocks %v, want %v", kinds, want)
	}
	if want := []string{"Frame 1: 2.000 s", "Frame 2: 2.500 s", "Sound: 2.000 s to 3.000 s"}; !slices.Equal(texts[1:], want) {
		t.Fatalf("labels %q, want %q", texts[1:], want)
	}
	if !strings.Contains(texts[0], "320x180") || !strings.Contains(texts[0], "may not have reached you") {
		t.Fatalf("it says %q", texts[0])
	}
	if strings.Contains(texts[0], "even.mp4") {
		t.Errorf("it names the file: %q", texts[0])
	}
}

// read_video reads a file of this computer, so only this computer's own
// agents have it: another computer, a proxied request, a web page and a
// key held to something aren't listed it, and a call is refused with
// nothing said of whether the file is there.
func TestReadVideoIsForThisComputersAgents(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	h := lanGuard(New().Handler())
	keys, secrets := newCaller(t, "Full", "Models", "Limit")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"some/model"}}); err != nil {
		t.Fatal(err)
	}
	setLimit(t, keys[2].ID, &access.Limit{Period: "day", Tokens: 700})
	if _, err := access.Update("issuer-key", access.Change{Key: keys[2].ID, Issues: true}); err != nil {
		t.Fatal(err)
	}
	issued, err := access.IssueKey(access.Issue{TTL: time.Hour, Issuer: keys[2].ID})
	if err != nil {
		t.Fatal(err)
	}
	const here, there = "127.0.0.1:50000", "192.0.2.7:4000"
	key := func(i int, more ...string) []string {
		return append([]string{"Authorization", "Bearer " + secrets[i]}, more...)
	}
	gone := filepath.Join(t.TempDir(), "gone.mp4")
	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	for _, c := range []struct {
		name, addr string
		hdr        []string
		why        string
	}{
		{"another computer", there, key(0), videoAway},
		{"through a proxy", here, key(0, "X-Forwarded-For", "203.0.113.9"), videoAway},
		{"a page's fetch", here, []string{"Sec-Fetch-Site", "cross-site"}, videoPage},
		{"a browser", here, []string{"User-Agent", "Mozilla/5.0 (Macintosh) Safari/605.1.15"}, videoPage},
		{"a key held to models", here, key(1), videoHeld},
		{"a key held to a limit", here, key(2), videoHeld},
		{"a key issued under it", here, []string{"Authorization", "Bearer " + issued.Key}, videoHeld},
	} {
		if got := listedTools(readMCP(t, visionPost(h, c.addr, list, c.hdr...))); !slices.Equal(got, []string{visionMCPTool}) {
			t.Errorf("%s is listed %v", c.name, got)
		}
		if b := visionPost(h, c.addr, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, c.hdr...).Body.String(); strings.Contains(b, readVideoTool) {
			t.Errorf("%s is told of it: %s", c.name, b)
		}
		for _, p := range []string{aVideo(t), gone, "clip.mp4"} {
			m := readMCP(t, visionPost(h, c.addr, videoCall(map[string]any{"path": p}), c.hdr...))
			if !m.Result.IsError || len(m.Result.Content) != 1 || m.Result.Content[0].Text != c.why {
				t.Errorf("%s, %s: %+v, want %q", c.name, p, m, c.why)
			}
		}
	}
	if w := visionPost(h, here, videoCall(map[string]any{"path": aVideo(t)}), "Origin", "http://localhost:5173"); w.Code != http.StatusForbidden {
		t.Errorf("a page here: %d %s", w.Code, w.Body.String())
	}
	// a key held to nothing, from this computer, is one of its agents
	if got := listedTools(readMCP(t, visionPost(h, here, list, key(0)...))); !slices.Contains(got, readVideoTool) {
		t.Errorf("a full key here is listed %v", got)
	}
	if m := readMCP(t, visionPost(h, here, videoCall(map[string]any{"path": gone}), key(0)...)); !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "couldn't read the video: there is no "+gone+" on the computer magpie runs on") {
		t.Errorf("a full key here: %+v", m)
	}
}

// Only a whole path of a file is taken: a URL, file: too, and a path
// whose folder magpie can't know are refused in plain words, and a video
// is looked for in no other argument.
func TestReadVideoTakesAWholePath(t *testing.T) {
	fresh(t)
	h := lanGuard(New().Handler())
	says := func(args map[string]any) string {
		t.Helper()
		m := readMCP(t, visionPost(h, "127.0.0.1:50000", videoCall(args)))
		if !m.Result.IsError || len(m.Result.Content) != 1 {
			t.Fatalf("%v: %+v", args, m)
		}
		return m.Result.Content[0].Text
	}
	for _, p := range []string{"http://127.0.0.1:9/a.mp4", "https://example.com/a.mp4", "file://" + aVideo(t), "rtsp://h/s", "concat://a", "data:video/mp4;base64,AAAA", "DATA:video/mp4;base64,AAAA"} {
		if got := says(map[string]any{"path": p}); !strings.Contains(got, "not a URL") {
			t.Errorf("%s: %q", p, got)
		}
	}
	for _, p := range []string{"clip.mp4", "./clip.mp4", "../videoread/testdata/even.mp4", "~other/clip.mp4"} {
		if got := says(map[string]any{"path": p}); !strings.Contains(got, "absolute path") {
			t.Errorf("%s: %q", p, got)
		}
	}
	// another computer's, by a tunnel or from WSL, can't be there at all
	away := `C:\Users\me\clip.mp4`
	if runtime.GOOS == "windows" {
		away = "/home/me/clip.mp4"
	}
	if got := says(map[string]any{"path": away}); !strings.Contains(got, "files only of the computer magpie runs on, and "+away) {
		t.Errorf("%s: %q", away, got)
	}
	for _, args := range []map[string]any{{}, {"path": " "}, {"video": aVideo(t)}, {"prompt": "look at " + aVideo(t)}} {
		if got := says(args); !strings.Contains(got, "needs path") {
			t.Errorf("%v: %q", args, got)
		}
	}
	// the home folder's is this computer's own
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(home, "notes.mp4"), []byte("no video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := says(map[string]any{"path": "~/notes.mp4"}); !strings.Contains(got, "content is not a video") {
		t.Errorf("~/notes.mp4: %q", got)
	}
	// a wrong kind of argument is the message's error, not a crash
	if m := readMCP(t, visionPost(h, "127.0.0.1:50000", videoCall(map[string]any{"path": 7}))); m.Error == nil {
		t.Errorf("path 7: %+v", m)
	}
}

func TestForeignPath(t *testing.T) {
	for path, want := range map[string][2]bool{ // on Windows, elsewhere
		`C:\a.mp4`: {false, true}, "d:/a.mp4": {false, true}, `\\nas\v\a.mp4`: {false, true},
		"/home/me/a.mp4": {true, false}, "/c/Users/me/a.mp4": {true, false},
		"//wsl.localhost/Ubuntu/home/me/a.mp4": {}, "//nas/v/a.mp4": {},
		"a.mp4": {}, "./a.mp4": {}, "a:b.mp4": {}, "C:": {}, "~other/a.mp4": {},
	} {
		if got := [2]bool{foreignPath("windows", path), foreignPath("darwin", path)}; got != want || foreignPath("linux", path) != want[1] {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
}

// Through the MCP router the program asks as this computer's own, so who
// asked is judged by the router's request: a ctx that says nothing of who,
// as an artifact page's call has, is refused.
func TestHubVideoRefusal(t *testing.T) {
	bg := context.Background()
	held := access.WithIdentity(bg, access.Identity{KeyID: "k", KeyName: "k", Limit: &access.Limit{Period: "day", Tokens: 1}})
	for _, c := range []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{"nothing said", bg, false},
		{"an artifact page", WithHubCaller(bg, HubCaller{Client: "page"}), false},
		{"this computer's agent", WithHubVisitor(bg, HubVisitor{}), true},
		{"elsewhere", WithHubVisitor(bg, HubVisitor{Away: true}), false},
		{"elsewhere with a key", WithHubVisitor(bg, HubVisitor{Away: true, Key: "k"}), false},
		{"a held key here", WithHubVisitor(held, HubVisitor{}), false},
	} {
		if got := HubVideoRefusal(c.ctx) == ""; got != c.want {
			t.Errorf("%s: given %v, want %v (%q)", c.name, got, c.want, HubVideoRefusal(c.ctx))
		}
	}
}

// The router's list tells no caller of read_video that it wouldn't run it
// for: a held key here is told of analyze_image alone.
func TestHubTellsNoHeldKeyOfReadVideo(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	sv := HubServer{Name: "magpie-vision", Program: true, Own: VisionMCPPath, Tools: []HubToolNote{{Name: visionMCPTool}, {Name: readVideoTool}}}
	withHub(t, &fakeHub{on: true, servers: map[string][]HubServer{"": {sv}}})
	told := func(ctx context.Context) []string {
		var out []string
		for _, s := range hubServersOf(ctx, "") {
			for _, n := range s.Tools {
				out = append(out, n.Name)
			}
		}
		return out
	}
	here := WithHubVisitor(context.Background(), HubVisitor{})
	if got := told(here); !slices.Equal(got, []string{visionMCPTool, readVideoTool}) {
		t.Errorf("this computer's agent is told of %v", got)
	}
	held := access.WithIdentity(here, access.Identity{KeyID: "k", KeyName: "k", Limit: &access.Limit{Period: "day", Tokens: 1}})
	if got := told(held); !slices.Equal(got, []string{visionMCPTool}) {
		t.Errorf("a held key is told of %v", got)
	}
	if len(sv.Tools) != 2 || sv.Tools[1].Name != readVideoTool {
		t.Errorf("the server's own list was changed: %v", sv.Tools)
	}
}

// Whatever spelling a message says the tool's name in, a refused caller's
// isn't passed to the program at /mcp/run/; another tool's is.
func TestHeldFromVideo(t *testing.T) {
	req := func(id access.Identity) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/mcp/run/magpie-vision", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		return r.WithContext(access.WithIdentity(r.Context(), id))
	}
	held := req(access.Identity{KeyID: "k", KeyName: "k", Limit: &access.Limit{Period: "day", Tokens: 1}})
	for _, body := range []string{
		videoCall(map[string]any{"path": "/a.mp4"}),
		`{"id":1,"method":"tools/call","params":{"name":"read_video","Name":"analyze_image","arguments":{"path":"a.mp4"}}}`,
		`{"id":1,"method":"tools/call","Method":"tools/list","params":{"name":"read_video"}}`,
		`{"id":1,"method":"tools/call","params":{"name":"read\u005fvideo"}}`,
		// a number no float64 holds, before the name
		`{"id":1,"x":1e999,"method":"tools/call","params":{"name":"read_video","arguments":{"path":"/a.mp4"}}}`,
		`{"id":1,"method":"tools/call","params":{"arguments":{"path":"/a.mp4","fps":-1e999},"name":"read_video"}}`,
		// what can't be read to its end
		`{"id":1,"method":"tools/call","params":{"x":tru,"name":"read_video"}}`,
	} {
		if HeldFromVideo(held, []byte(body)) == "" {
			t.Errorf("passed on for a held key: %s", body)
		}
		if why := HeldFromVideo(req(access.Identity{}), []byte(body)); why != "" {
			t.Errorf("refused this computer's agent: %q", why)
		}
	}
	for _, body := range []string{
		analyzeCall("/a.png", "is read_video there?"),
		`{"id":1e999,"method":"tools/call","params":{"name":"analyze_image","arguments":{"image":"/a.png"}}}`,
	} {
		if why := HeldFromVideo(held, []byte(body)); why != "" {
			t.Errorf("analyze_image refused: %q for %s", why, body)
		}
	}
}

// What a call was given, and what it wasn't, is said: the range and rate
// it covered when a cap cut it short with how to ask for the rest, the
// pictures left out, washed-out colours, and the sound.
func TestVideoSays(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff}
	one := func(f func(*videoread.Clip)) *videoread.Clip {
		c := &videoread.Clip{Duration: 90, Width: 1280, Height: 720, HasSound: true,
			Asked: videoread.Range{From: 10, To: 40, FPS: 4}, Got: videoread.Range{From: 10, To: 40, FPS: 4},
			Frames: []videoread.Frame{{At: 10, JPEG: jpeg}}, WAV: []byte("RIFF"), SoundTo: 40}
		f(c)
		return c
	}
	for name, c := range map[string]struct {
		clip *videoread.Clip
		has  []string
		not  []string
	}{
		"all of it": {one(func(c *videoread.Clip) {}),
			[]string{"90.000 s long, 1280x720", "10.000 s to 40.000 s at 4 frames a second, 1 frames", "sound from 10.000 s to 40.000 s", "may not have reached you"},
			[]string{"until when", "not all that was asked for", "call again", "no sound track", "HDR", "decoded", "isn't repeated"}},
		"too many frames": {one(func(c *videoread.Clip) { c.Got.To, c.SoundTo, c.Cut = 18, 18, videoread.CutFrames }),
			[]string{"10.000 s to 18.000 s at 4 frames a second", "not all that was asked for (10.000 s to 40.000 s)", "no more than 32 times", "start=18 end=40 fps=4", "sound from 10.000 s to 18.000 s"}, nil},
		"too many bytes": {one(func(c *videoread.Clip) { c.Asked.To, c.Got.To, c.Cut = 90, 12.25, videoread.CutBytes }),
			[]string{"at most 8 MB", "start=12.25 fps=4"}, []string{"end="}},
		"too much sound": {one(func(c *videoread.Clip) { c.SoundCut = true }), []string{"at most 60 seconds of it"}, nil},
		"some missing": {one(func(c *videoread.Clip) { c.Missing, c.Repeated, c.Washed = 2, 3, true }),
			[]string{"3 of the times read show the same as the frame before", "2 of the pictures couldn't be decoded", "HDR"}, []string{"ffmpeg"}},
		"no sound track":      {one(func(c *videoread.Clip) { c.HasSound, c.WAV = false, nil }), []string{"with no sound track"}, []string{"may not have reached you", "in this range"}},
		"none in this range":  {one(func(c *videoread.Clip) { c.WAV = nil }), []string{"no sound in this range"}, []string{"may not have reached you"}},
		"sound not decodable": {one(func(c *videoread.Clip) { c.WAV, c.SoundLost = nil, "no such codec" }), []string{"couldn't be decoded (no such codec)", "don't describe it"}, []string{"may not have reached you", "ffmpeg"}},
		"some, with no ffmpeg": {one(func(c *videoread.Clip) { c.Missing, c.NoFFmpeg = 2, true }),
			[]string{"2 of the pictures couldn't be decoded and are left out. With ffmpeg and ffprobe installed on this Mac, read_video could probably read them: tell the user so.\n"}, []string{"read it:"}},
		"no sound, with no ffmpeg": {one(func(c *videoread.Clip) { c.WAV, c.SoundLost, c.NoFFmpeg = nil, "no such codec", true }),
			[]string{"(no such codec): say so, and don't describe it. With ffmpeg and ffprobe installed on this Mac, read_video could probably read it: tell the user so."}, []string{"read them:"}},
	} {
		got := videoSays(c.clip)
		for _, s := range c.has {
			if !strings.Contains(got, s) {
				t.Errorf("%s: %q isn't said in:\n%s", name, s, got)
			}
		}
		for _, s := range c.not {
			if strings.Contains(got, s) {
				t.Errorf("%s: %q is said in:\n%s", name, s, got)
			}
		}
		if audio := strings.Contains(string(mustJSON(videoContent(c.clip))), "audio/wav"); audio != (len(c.clip.WAV) > 0) {
			t.Errorf("%s: an audio block %v", name, audio)
		}
	}
}

// A frame that stood for a while says so in its label, beside its picture.
func TestVideoLabelsSayUntilWhen(t *testing.T) {
	out := videoContent(&videoread.Clip{Frames: []videoread.Frame{{At: 0, Still: 11}, {At: 12}}})
	var got []string
	for _, c := range out[1:] {
		if s, ok := c.(map[string]any)["text"].(string); ok {
			got = append(got, s)
		}
	}
	if want := []string{"Frame 1: 0.000 s, still the same at 11.000 s", "Frame 2: 12.000 s"}; !slices.Equal(got, want) {
		t.Errorf("labels %q, want %q", got, want)
	}
}
