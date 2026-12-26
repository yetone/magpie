package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// cutShortVendor answers as a plugin does whose vendor broke the reply off
// after some text (Devin's, Command Code's, Zed's, Zen's): by the API the
// agent speaks, as magpie told its fetch (X-Saw-Caller-Api, the fake
// plugin's echo of provider.CallerAPIHeader). A streamed Chat client gets
// the text with a note, whole; any other an error in the stream.
type cutShortVendor struct {
	mu   sync.Mutex
	saw  []string // the API each request was told
	fine bool     // the replies come whole
	leak []string // x-magpie-* headers that reached the vendor
}

func (v *cutShortVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	api := r.Header.Get("X-Saw-Caller-Api")
	v.mu.Lock()
	v.saw = append(v.saw, api)
	fine := v.fine
	for k := range r.Header {
		if strings.HasPrefix(strings.ToLower(k), "x-magpie-") {
			v.leak = append(v.leak, k)
		}
	}
	v.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	piece := func(delta, finish string) string {
		return `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + finish + `}]}`
	}
	io.WriteString(w, sse(piece(`{"role":"assistant","content":"The tests are gr"}`, "null")))
	switch {
	case fine:
		io.WriteString(w, sse(piece(`{"content":"een."}`, `"stop"`), "data: [DONE]"))
	case api == "" || api == "chat":
		io.WriteString(w, sse(piece(`{"content":"\n\n(The reply was cut short when Fake closed the stream. Ask again to continue.)"}`, "null"), piece(`{}`, `"stop"`), "data: [DONE]"))
	default:
		io.WriteString(w, sse(`data: {"error":{"message":"the reply broke off: EOF","code":502}}`))
	}
}

// take gives what the vendor was asked since the last take.
func (v *cutShortVendor) take() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	saw := v.saw
	v.saw = nil
	return saw
}

func (v *cutShortVendor) whole(fine bool) {
	v.mu.Lock()
	v.fine = fine
	v.mu.Unlock()
}

// cutShortAsks are one streamed request in each API an agent speaks, how
// its reply says it broke off, and what only a whole reply says.
var cutShortAsks = []struct{ api, path, body, broke, whole string }{
	{"anthropic", "/v1/messages", `{"model":"%s","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, "event: error", "message_stop"},
	{"responses", "/v1/responses", `{"model":"%s","stream":true,"input":"hi"}`, `"type":"response.failed"`, `"type":"response.completed"`},
	{"gemini", "/v1beta/models/%s:streamGenerateContent?alt=sse", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, `"error":`, `"finishReason":"STOP"`},
}

func askCutShort(s http.Handler, path, body, model string, head map[string]string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", strings.Replace(path, "%s", model, 1), strings.NewReader(strings.Replace(body, "%s", model, 1)))
	req.Header.Set("User-Agent", "pi/0.9")
	for k, v := range head {
		req.Header.Set(k, v)
	}
	s.ServeHTTP(rec, req)
	return rec
}

const cutShortChat = `{"model":"%s","stream":true,"messages":[{"role":"user","content":"hi"}]}`

// A reply its vendor broke off reaches an agent that speaks Messages,
// Responses or Gemini as an error in its own stream, never as a finished
// turn: magpie had made its request Chat, and the plugin, taking the client
// for a Chat one, ended the reply as whole with a note (jjaychen1e,
// plugins#2685: Claude Code stopped at half a sentence). The plugin is told
// the API the agent speaks and errs for those; a client that streams Chat
// gets what it got. One request goes to the vendor, the call is recorded as
// broken off, and the account isn't rested for it.
func TestPluginReplyCutShortEndsAsTheAgentTakesIt(t *testing.T) {
	t.Setenv("FAKE_CHAT_ONLY", "1")
	v := &cutShortVendor{}
	pid := besideFake(t, "fakeco", v)
	model := pid + "/fake-1"
	s, ts := sockServer(t)
	h := s.Handler()

	// what the vendor was asked and what usage has of it: one more row, a
	// WebSocket's a moment after its turn's last event
	rows := len(usage.Load(time.Time{}))
	asked := func(name, api string, failed bool) {
		t.Helper()
		rows++
		eventually(t, name+": the call was never recorded", func() bool { return len(usage.Load(time.Time{})) >= rows })
		if n := len(usage.Load(time.Time{})); n != rows {
			t.Errorf("%s: %d calls recorded; want %d", name, n, rows)
		}
		if saw := v.take(); len(saw) != 1 || saw[0] != api {
			t.Errorf("%s: the plugin was asked with %q; want once, told %q", name, saw, api)
		}
		if u := lastUsage(t); (u.Status >= 400 || u.Error != "") != failed {
			t.Errorf("%s: recorded as status %d, error %q; want failed %v", name, u.Status, u.Error, failed)
		}
	}
	for _, c := range cutShortAsks {
		v.whole(false)
		rec := askCutShort(h, c.path, c.body, model, nil)
		got := rec.Body.String()
		if !strings.Contains(got, "The tests are gr") || !strings.Contains(got, c.broke) || !strings.Contains(got, "the reply broke off") {
			t.Errorf("%s: a reply cut short was given as\n%s", c.api, got)
		}
		if strings.Contains(got, c.whole) || strings.Contains(got, "cut short when") {
			t.Errorf("%s: a reply cut short was given as whole:\n%s", c.api, got)
		}
		asked(c.api, c.api, true)

		// the agent asks again: the same account answers
		v.whole(true)
		rec = askCutShort(h, c.path, c.body, model, nil)
		if got := rec.Body.String(); rec.Code != 200 || !strings.Contains(got, c.whole) {
			t.Errorf("%s: asked again: %d\n%s", c.api, rec.Code, got)
		}
		asked(c.api+", asked again", c.api, false)
	}

	// Codex's WebSocket
	v.whole(false)
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	turn := `{"type":"response.create","model":"` + model + `","store":false,"input":[` + userHi + `]}`
	if got := last(c.turn(turn)); got.Get("type").String() != "response.failed" || !strings.Contains(got.Get("response.error.message").String(), "the reply broke off") {
		t.Errorf("responses, a WebSocket: the turn ended with\n%s", got.Raw)
	}
	asked("responses, a WebSocket", "responses", true)

	// a client that streams Chat itself: the text and the note, whole
	rec := askCutShort(h, "/v1/chat/completions", cutShortChat, model, nil)
	if got := rec.Body.String(); rec.Code != 200 || !strings.Contains(got, "cut short when Fake closed the stream") || !strings.Contains(got, `"finish_reason":"stop"`) || !strings.Contains(got, "[DONE]") || strings.Contains(got, `"error"`) {
		t.Errorf("chat: a reply cut short was given as\n%s", got)
	}
	asked("chat", "chat", false)

	if v.leak != nil {
		t.Errorf("the vendor got %q", v.leak)
	}
}

// The API a plugin is told is the agent's own: a Remote magpie provider
// hands a Gemini agent's request on as Chat, and names Gemini beside it,
// and so does each magpie after. A client that isn't a magpie isn't
// believed, nor is a name no API has; a magpie that names none is taken by
// the request it sent.
func TestPluginToldTheAPIThroughAnotherMagpie(t *testing.T) {
	t.Setenv("FAKE_CHAT_ONLY", "1")
	v := &cutShortVendor{}
	pid := besideFake(t, "fakeco", v)
	remote := httptest.NewServer(New().Handler())
	t.Cleanup(remote.Close)
	oid, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(remote.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, _ := provider.Find(oid)
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range cutShortAsks {
		rec := askCutShort(New().Handler(), c.path, c.body, oid+"/"+pid+"/fake-1", nil)
		if got := rec.Body.String(); !strings.Contains(got, c.broke) || strings.Contains(got, c.whole) || strings.Contains(got, "cut short when") {
			t.Errorf("%s, through a Remote magpie: a reply cut short was given as\n%s", c.api, got)
		}
		if saw := v.take(); len(saw) != 1 || saw[0] != c.api {
			t.Errorf("%s, through a Remote magpie: the plugin was told %q; want %q once", c.api, saw, c.api)
		}
	}
	passed := map[string]string{"User-Agent": "magpie/0.1.0", AgentHeader: "pi", ViaHeader: "laptop", HopsHeader: "1"}
	with := func(api string, magpie bool) map[string]string {
		h := map[string]string{provider.CallerAPIHeader: api}
		if magpie {
			for k, v := range passed {
				h[k] = v
			}
		}
		return h
	}
	for _, c := range []struct {
		name string
		head map[string]string
		want string
	}{
		{"a magpie, a Gemini agent's", with("gemini", true), "gemini"},
		{"a magpie, no API there is", with("smoke", true), "chat"},
		{"an older magpie", passed, "chat"},
		{"not a magpie", with("anthropic", false), "chat"},
	} {
		askCutShort(New().Handler(), "/v1/chat/completions", cutShortChat, pid+"/fake-1", c.head)
		if saw := v.take(); len(saw) != 1 || saw[0] != c.want {
			t.Errorf("%s: the plugin was told %q; want %q once", c.name, saw, c.want)
		}
	}
	if v.leak != nil {
		t.Errorf("the vendor got %q", v.leak)
	}
}

// In a routing group a member's plugin is told the agent's API too, and its
// reply cut short is an error to the agent: what was said is with it
// already, so no other member goes on from it.
func TestPluginReplyCutShortInAGroup(t *testing.T) {
	t.Setenv("FAKE_CHAT_ONLY", "1")
	v := &cutShortVendor{}
	pid := besideFake(t, "fakeco", v)
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{pid + "/fake-1", pid + "/fake-resp"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	c := cutShortAsks[0]
	got := askCutShort(New().Handler(), c.path, c.body, "group/g", nil).Body.String()
	if !strings.Contains(got, c.broke) || strings.Contains(got, c.whole) {
		t.Errorf("a group's reply cut short was given as\n%s", got)
	}
	if saw := v.take(); len(saw) != 1 || saw[0] != "anthropic" {
		t.Errorf("the members' plugins were told %q; want anthropic once", saw)
	}
}
