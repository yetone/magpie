package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	skyrelay "github.com/yetone/magpie/internal/skydive/relay"
	"github.com/yetone/magpie/internal/skydive/turn"
	"github.com/yetone/magpie/internal/usage"
)

// skydiveEye is a vendor whose model works a screen.
type skydiveEye struct {
	mu   sync.Mutex
	asks []string
	// says is what it answers the nth with, from 1: calls of its tools, as
	// {"name": …, "arguments": {…}}, or a refusal's status and message.
	says func(n int, body string) (calls []string, code int, msg string)
}

func (e *skydiveEye) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	e.mu.Lock()
	e.asks = append(e.asks, string(b))
	n := len(e.asks)
	e.mu.Unlock()
	calls, code, msg := e.says(n, string(b))
	w.Header().Set("Content-Type", "application/json")
	if code != 0 {
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg}})
		return
	}
	var out []map[string]any
	for i, c := range calls {
		out = append(out, map[string]any{"id": fmt.Sprintf("call_%d", i), "type": "function",
			"function": map[string]any{"name": gjson.Get(c, "name").Str, "arguments": gjson.Get(c, "arguments").Raw}})
	}
	json.NewEncoder(w).Encode(map[string]any{"id": "x", "object": "chat.completion", "model": "m1",
		"choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls", "message": map[string]any{"role": "assistant", "content": nil, "tool_calls": out}}},
		"usage":   map[string]any{"prompt_tokens": 1000, "completion_tokens": 20, "total_tokens": 1020}})
}

func (e *skydiveEye) all() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.asks...)
}

const (
	skydiveClicks = `{"name":"act","arguments":{"actions":[{"do":"click","x":400,"y":300}]}}`
	skydiveDone   = `{"name":"done","arguments":{"say":"It is open."}}`
)

// skydiveEyed is a gateway whose provider plan has a model, m1, that says
// what says does.
func skydiveEyed(t *testing.T, says func(n int, body string) ([]string, int, string)) (*Server, *skydiveEye) {
	t.Helper()
	fresh(t)
	skydiveOn(t)
	e := &skydiveEye{says: says}
	up := httptest.NewServer(e)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Models: []string{"m1", "blind"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	if err := catalog.SaveLive("plan", up.URL+"/v1", []catalog.Model{{ID: "m1", Images: true, ImageInput: &yes}, {ID: "blind", ImageInput: &no}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	t.Cleanup(s.skydives.end)
	return s, e
}

// skydiveMac is a client that shows its screen when asked and does as it
// is told.
type skydiveMac struct {
	*skydiveEnd
	did  chan string // the commands it was given
	said chan string // what a turn ended with
	last chan string // an error, or the session's end
	id   string

	shows atomic.Pointer[[]byte] // its screen, where one that can be read is wanted
}

// skydiveAsksModel is a client's end and its offer to have model work the
// screen, which it takes pictures of when stills.
func skydiveAsksModel(t *testing.T, model string, stills bool) (*skydiveEnd, string) {
	t.Helper()
	c, offer := skydiveOffered(t, "be brief "+skydiveSecret)
	offer = strings.Replace(offer, `"sd-fast"`, `"`+model+`"`, 1)
	if stills {
		offer = strings.Replace(offer, `{"platform":"macos"}`, `{"platform":"macos","stills":{"types":["image/jpeg"]}}`, 1)
	}
	return c, offer
}

// skydiveMacs opens the session w answers c's offer with.
func skydiveMacs(t *testing.T, c *skydiveEnd, w *httptest.ResponseRecorder) *skydiveMac {
	t.Helper()
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	m := &skydiveMac{skydiveEnd: c, did: make(chan string, 100), said: make(chan string, 100), last: make(chan string, 100), id: gjson.Get(w.Body.String(), "session.id").Str}
	if err := c.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: gjson.Get(w.Body.String(), "transport.sdp").Str}); err != nil {
		t.Fatal(err)
	}
	select {
	case c.ch = <-c.open:
	case <-time.After(20 * time.Second):
		t.Fatal("the session never opened")
	}
	if first := c.hears(t); gjson.Get(first, "type").Str != "session.created" || gjson.Get(first, "session.id").Str != m.id || m.id == "" {
		t.Fatalf("it began with %s, answered as %q", first, m.id)
	}
	over := make(chan struct{})
	t.Cleanup(func() { close(over) })
	go func() {
		for {
			select {
			case <-over:
				return
			case msg := <-c.got:
				m.takes(msg)
			}
		}
	}()
	return m
}

func (m *skydiveMac) takes(msg string) {
	switch gjson.Get(msg, "type").Str {
	case turn.RequestEvent:
		r, _ := turn.ParseRequest([]byte(msg))
		data := []byte("a picture")
		if p := m.shows.Load(); p != nil {
			data = *p
		}
		for _, e := range (turn.Still{ID: r.ID, Width: 1280, Height: 720, Type: turn.StillType, At: time.Now(), Data: data}).Events() {
			_ = m.ch.SendText(string(e))
		}
	case "computer.commands":
		var out []any
		gjson.Get(msg, "updates").ForEach(func(_, u gjson.Result) bool {
			m.did <- u.Get("command").Raw
			out = append(out, map[string]any{"command_id": u.Get("command_id").Str, "status": "succeeded"})
			return true
		})
		b, _ := json.Marshal(map[string]any{"type": "computer.command.results", "results": out, "held_modifiers": []string{}})
		_ = m.ch.SendText(string(b))
	case turn.FinishedEvent:
		m.said <- turn.ParseFinished([]byte(msg))
	case "error", "session.closed":
		m.last <- msg
	}
}

func skydiveGets(t *testing.T, c <-chan string, want string) string {
	t.Helper()
	select {
	case got := <-c:
		if !strings.Contains(got, want) {
			t.Fatalf("%s, want %q", got, want)
		}
		return got
	case <-time.After(20 * time.Second):
		t.Fatalf("nothing came, want %q", want)
		return ""
	}
}

func skydiveTypes(t *testing.T, m *skydiveMac, text string) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"type": "input.text.append", "text": text})
	m.send(t, string(b))
}

// Any model that sees images works the screen a client shows it: it is
// asked with the user's words and a picture, what it calls is done, and
// each step is a request of the client's, in the ledger as one.
func TestSkydiveByModel(t *testing.T) {
	s, eye := skydiveEyed(t, func(n int, _ string) ([]string, int, string) {
		if n == 1 {
			return []string{skydiveClicks}, 0, ""
		}
		return []string{skydiveDone}, 0, ""
	})
	start := time.Now().Add(-time.Minute)
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	w := skydivePost(s, offer, func(r *http.Request) { r.Header.Set("User-Agent", "a-client/2") })
	m := skydiveMacs(t, c, w)
	skydiveTypes(t, m, "open the mail")
	skydiveGets(t, m.did, `"computer.click"`)
	skydiveGets(t, m.said, "It is open.")

	asks := eye.all()
	if len(asks) != 2 {
		t.Fatalf("the model was asked %d times", len(asks))
	}
	picture := base64.StdEncoding.EncodeToString([]byte("a picture"))
	for i, a := range asks {
		for _, want := range []string{"open the mail", "be brief", picture, "1280", `"click"`, "macOS"} {
			if !strings.Contains(a, want) {
				t.Errorf("ask %d has no %q: %.3000s", i+1, want, a)
			}
		}
		if strings.Contains(strings.ToLower(a), "magpie") {
			t.Errorf("ask %d names magpie", i+1)
		}
	}
	if gjson.Get(asks[0], "model").Str != "m1" {
		t.Errorf("asked for %s", gjson.Get(asks[0], "model"))
	}

	calls := s.Recent()
	if len(calls) != 3 {
		t.Fatalf("%d calls, want the offer and two steps: %+v", len(calls), calls)
	}
	var offered Call
	for _, c := range calls {
		if c.told != nil {
			offered = c
		} else if c.Status != 200 {
			t.Errorf("a step: %+v", c)
		}
	}
	rows := usage.Load(start)
	if len(rows) != 2 {
		t.Fatalf("%d rows in the ledger, want one a step", len(rows))
	}
	for _, r := range rows {
		if r.Provider != "plan" || r.Model != "m1" || r.Session != m.id || r.Input != 1000 || r.Output != 20 {
			t.Errorf("a step's row: %+v", r)
		}
	}
	if offered.Status != http.StatusCreated || offered.Route == 0 {
		t.Fatalf("the offer: %+v", offered)
	}
	told := skydiveTold(t, s, offered.Route, "finished: It is open.").ResponseBody
	for _, want := range []string{"typed: open the mail", "click button \"left\" x 400 y 300", "step 1: ", "step 2: "} {
		if !strings.Contains(told, want) {
			t.Errorf("not noted, %q:\n%s", want, told)
		}
	}
	if strings.Contains(told, "ChatGPT") {
		t.Errorf("ChatGPT did none of it:\n%s", told)
	}

	// they go on, and close it
	skydiveTypes(t, m, "and now the calendar")
	skydiveGets(t, m.said, "It is open.")
	m.send(t, `{"type":"session.close"}`)
	skydiveGets(t, m.last, `"session.closed"`)
	skydiveEnds(t, s, 0)
	skydiveTold(t, s, offered.Route, "ended: the client closed it")
}

// What its vendor refuses is what the user is told, and they may say to
// try again.
func TestSkydiveByModelRefused(t *testing.T) {
	s, _ := skydiveEyed(t, func(n int, _ string) ([]string, int, string) {
		if n == 1 {
			return nil, 400, "this model is out of paper"
		}
		return []string{skydiveDone}, 0, ""
	})
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, c, skydivePost(s, offer, nil))
	skydiveTypes(t, m, "open the mail")
	skydiveGets(t, m.said, "out of paper")
	skydiveTypes(t, m, turn.GoOnText)
	skydiveGets(t, m.said, "It is open.")
	c.pc.Close()
	skydiveEnds(t, s, 0)
}

// Who may not have a session is told why before it opens: nobody is asked.
func TestSkydiveByModelTurnedAway(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	if err := provider.SaveGroup(provider.Group{Name: "Blind", Members: []string{"plan/blind"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held", "Late")
	skydiveChange(t, "models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/blind"}})
	skydiveChange(t, "skydive-key", access.Change{Key: keys[1].ID, SkydiveMinutes: 30})
	away := func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.9") }
	for _, c := range []struct {
		name, model string
		stills      bool
		set         func(*http.Request)
		code        int
		want        string
	}{
		{"a video alone", "plan/m1", false, nil, 400, "still pictures"},
		{"no such model", "nowhere/m9", true, nil, 404, "nowhere/m9"},
		{"one that sees nothing", "plan/blind", true, nil, 400, "takes no images"},
		{"a group that sees nothing", "group/blind", true, nil, 400, "takes no images"},
		{"a key held to another", "plan/m1", true, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secrets[0]) }, 403, "may not use"},
		{"through a proxy", "plan/m1", true, away, 403, "reaches magpie directly"},
	} {
		_, offer := skydiveAsksModel(t, c.model, c.stills)
		if w := skydivePost(s, offer, c.set); w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want %d with %q", c.name, w.Code, w.Body, c.code, c.want)
		}
	}
	if err := settings.SetSkydive(false); err != nil {
		t.Fatal(err)
	}
	_, offer := skydiveAsksModel(t, "plan/m1", true)
	if w := skydivePost(s, offer, nil); w.Code != 403 || !strings.Contains(w.Body.String(), "Skydive is off") {
		t.Errorf("turned off: %d %s", w.Code, w.Body)
	}
	skydiveEnds(t, s, 0)
	if n := len(eye.all()); n != 0 {
		t.Errorf("a model was asked %d times", n)
	}
}

// skydiveSham is a session that isn't one.
type skydiveSham struct{ _ int }

func (*skydiveSham) Close() {}

// A key has so many sessions at once, and all together do: an offer that
// names another model asks nobody, so it would cost its sender nothing to
// fill the gateway with them. One issued under a key counts as that key's.
func TestSkydiveSessionsAtOnce(t *testing.T) {
	s, _ := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	keys, secrets := newCaller(t, "Team", "Other")
	if _, err := access.Update("issuer-key", access.Change{Key: keys[0].ID, Issues: true}); err != nil {
		t.Fatal(err)
	}
	issued, err := access.IssueKey(access.Issue{Name: "for one of them", TTL: time.Hour, Issuer: keys[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	_, offer := skydiveAsksModel(t, "plan/m1", true)
	_, own := skydiveOffered(t, "")
	want := func(what string, w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code || code >= 300 && !strings.Contains(w.Body.String(), "at once") {
			t.Fatalf("%s: %d %s, want %d", what, w.Code, w.Body, code)
		}
	}
	var team []*skydiveSham
	want("the first", skydiveKeyed(s, offer, secrets[0]), 201)
	want("one of a key issued under it", skydiveKeyed(s, offer, issued.Key), 201)
	for range skydiveEach - 2 {
		c := &skydiveSham{}
		if err := s.skydives.add(c, "key "+keys[0].ID); err != nil {
			t.Fatal(err)
		}
		team = append(team, c)
	}
	want("one more than a key has", skydiveKeyed(s, offer, secrets[0]), 429)
	want("one more, of a key issued under it", skydiveKeyed(s, offer, issued.Key), 429)
	want("one more, of ChatGPT's own", skydiveKeyed(s, own, secrets[0]), 429)
	// two that came at once, both let past the first look
	if err := s.skydives.add(&skydiveSham{}, "key "+keys[0].ID); skydiveRefusal(err) != 429 {
		t.Errorf("another was added: %v", err)
	}
	if _, err := s.skydives.open("", "key "+keys[0].ID, skyrelay.Options{}); skydiveRefusal(err) != 429 {
		t.Errorf("another was carried: %v", err)
	}
	want("another key's", skydiveKeyed(s, offer, secrets[1]), 201)
	s.skydives.gone(team[0])
	want("one in the place of one that is over", skydiveKeyed(s, offer, secrets[0]), 201)
	want("this computer's own", skydivePost(s, offer, nil), 201)
	s.skydives.mu.Lock()
	left := skydiveMost - len(s.skydives.on)
	s.skydives.mu.Unlock()
	for range left {
		if err := s.skydives.add(&skydiveSham{}, ""); err != nil {
			t.Fatal(err)
		}
	}
	want("one more than all have", skydivePost(s, offer, nil), 503)
	want("another key's, then", skydiveKeyed(s, offer, secrets[1]), 503)
}

// Whom a session counts as: its key, or the computer it came from.
func TestSkydiveWhose(t *testing.T) {
	from := func(addr string) *http.Request {
		r := httptest.NewRequest("POST", "http://127.0.0.1:3425/v1/realtime/sd", nil)
		r.RemoteAddr = addr
		return r
	}
	for addr, want := range map[string]string{"127.0.0.1:5000": "", "192.0.2.7:5000": "from 192.0.2.7", "[::ffff:192.0.2.7]:6000": "from 192.0.2.7"} {
		if got := skydiveWhose(from(addr)); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
}

// A key is held at every step as at any request: to its models, its limit
// and its own end. A key with a limit needs no minutes, as every step is
// counted.
func TestSkydiveByModelHoldsKeys(t *testing.T) {
	for _, c := range []struct {
		name string
		hold func(t *testing.T, id string)
		want string
	}{
		{"its models", func(t *testing.T, id string) {
			skydiveChange(t, "models-key", access.Change{Key: id, Models: []string{"other/*"}})
		}, "may not use"},
		{"its limit", func(t *testing.T, id string) {
			skydiveChange(t, "limit-key", access.Change{Key: id, Limit: &access.Limit{Tokens: 1, Period: "day"}})
		}, "has used"},
		{"its end", func(t *testing.T, id string) {
			skydiveChange(t, "remove-key", access.Change{Key: id})
		}, "may no longer be used"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
			keys, secrets := newCaller(t, "Team")
			skydiveChange(t, "limit-key", access.Change{Key: keys[0].ID, Limit: &access.Limit{Tokens: 1 << 40, Period: "day"}})
			end, offer := skydiveAsksModel(t, "plan/m1", true)
			m := skydiveMacs(t, end, skydiveKeyed(s, offer, secrets[0]))
			skydiveTypes(t, m, "open the mail")
			skydiveGets(t, m.said, "It is open.")
			c.hold(t, keys[0].ID)
			skydiveTypes(t, m, "and the calendar")
			skydiveGets(t, m.said, c.want)
			if n := len(eye.all()); n != 1 {
				t.Errorf("the model was asked %d times", n)
			}
		})
	}
}

// A key's Skydive minutes are of any model's sessions.
func TestSkydiveByModelMinutes(t *testing.T) {
	was := skydiveLook
	skydiveLook = 10 * time.Millisecond
	t.Cleanup(func() { skydiveLook = was })
	s, _ := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	keys, secrets := newCaller(t, "Team")
	skydiveChange(t, "skydive-key", access.Change{Key: keys[0].ID, SkydiveMinutes: 30})
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, c, skydiveKeyed(s, offer, secrets[0]))
	skydiveTypes(t, m, "open the mail")
	skydiveGets(t, m.said, "It is open.")
	who, _ := access.Authenticate(secrets[0])
	// as another session of it has; the rest it uses up itself
	access.SkydiveSpend(who, 30*time.Minute-300*time.Millisecond, false)
	skydiveGets(t, m.last, `has used its 30 minutes`)
	skydiveEnds(t, s, 0)
	_, offer = skydiveAsksModel(t, "plan/m1", true)
	if w := skydiveKeyed(s, offer, secrets[0]); w.Code != http.StatusTooManyRequests {
		t.Errorf("another session: %d %s", w.Code, w.Body)
	}
}

// With masking on the vendor has none of the user's secrets at any step,
// what the model has typed has them back, and the session's own notes,
// which aren't masked, aren't kept.
func TestSkydiveByModelMasked(t *testing.T) {
	s, eye := skydiveEyed(t, func(n int, body string) ([]string, int, string) {
		if n > 1 {
			return []string{skydiveDone}, 0, ""
		}
		_, after, _ := strings.Cut(body, "type my key ")
		word, _, _ := strings.Cut(after, " please")
		b, _ := json.Marshal(map[string]any{"name": "act", "arguments": map[string]any{"actions": []any{map[string]any{"do": "type", "text": word}}}})
		return []string{string(b)}, 0, ""
	})
	if err := settings.Save(settings.Settings{Redact: true, Skydive: true}); err != nil {
		t.Fatal(err)
	}
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, c, skydivePost(s, offer, nil))
	skydiveTypes(t, m, "type my key "+skydiveSecret+" please")
	skydiveGets(t, m.did, skydiveSecret)
	skydiveGets(t, m.said, "It is open.")
	for i, a := range eye.all() {
		if strings.Contains(a, skydiveSecret) {
			t.Errorf("step %d had the secret: %.3000s", i+1, a)
		}
	}
	for _, c := range s.Recent() {
		if c.told != nil {
			if text, _ := c.told.Text(); text != "" || c.RequestBody != "" {
				t.Errorf("kept: %q %q", c.RequestBody, text)
			}
		}
	}
}

// skydiveReader finds the secret in every picture.
type skydiveReader struct{}

func (skydiveReader) Name() string { return "test" }

func (skydiveReader) Read(*image.RGBA) ([]imgmask.Line, error) {
	return []imgmask.Line{{{Text: skydiveSecret, Box: image.Rect(100, 100, 900, 130)}}}, nil
}

// What the masking covers in a picture can still be copied: the model types
// the name drawn over it, as it is told to, and the client gets the text.
func TestSkydiveByModelCopiesCovered(t *testing.T) {
	name, _ := redact.Mask(skydiveSecret, redact.Options{Secrets: true})
	if !strings.HasPrefix(name, "{{") {
		t.Fatalf("the secret goes as %q", name)
	}
	t.Run("as it is drawn", func(t *testing.T) { skydiveCopies(t, name) })
	// a small model reads one of the name's letters wrong; the request has
	// the name nowhere but in its picture
	last := "a"
	if strings.HasSuffix(name, "a}}") {
		last = "b"
	}
	t.Run("a letter wrong", func(t *testing.T) { skydiveCopies(t, name[:len(name)-3]+last+"}}") })
}

// skydiveCopies has the model type name for the secret its picture covers.
func skydiveCopies(t *testing.T, name string) {
	t.Cleanup(imgmask.SetEngine(skydiveReader{}))
	s, eye := skydiveEyed(t, func(n int, body string) ([]string, int, string) {
		if n > 1 {
			return []string{skydiveDone}, 0, ""
		}
		b, _ := json.Marshal(map[string]any{"name": "act", "arguments": map[string]any{"actions": []any{map[string]any{"do": "type", "text": name}}}})
		return []string{string(b)}, 0, ""
	})
	if err := settings.Save(settings.Settings{Redact: true, Skydive: true}); err != nil {
		t.Fatal(err)
	}
	var shot bytes.Buffer
	if err := jpeg.Encode(&shot, image.NewGray(image.Rect(0, 0, 1280, 720)), nil); err != nil {
		t.Fatal(err)
	}
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	// nowhere in the words sent, so what is put back is the picture's own
	offer = strings.Replace(offer, skydiveSecret, "please", 1)
	if strings.Contains(offer, skydiveSecret) {
		t.Fatal("the secret is in the words too")
	}
	m := skydiveMacs(t, c, skydivePost(s, offer, nil))
	data := shot.Bytes()
	m.shows.Store(&data)
	skydiveTypes(t, m, "copy the key into the form")
	skydiveGets(t, m.did, skydiveSecret)
	skydiveGets(t, m.said, "It is open.")
	first := eye.all()[0]
	if strings.Contains(first, base64.StdEncoding.EncodeToString(data)) {
		t.Error("the picture went as it was taken")
	}
	if !strings.Contains(first, "double braces") {
		t.Error("the model isn't told what a covered text's name is for")
	}
}

// Turned on while a session goes on, masking holds for its next step, and
// the session's own notes, which had the words as they were typed, are let
// go of.
func TestSkydiveByModelMaskedMeanwhile(t *testing.T) {
	was := skydiveLook
	skydiveLook = 10 * time.Millisecond
	t.Cleanup(func() { skydiveLook = was })
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, c, skydivePost(s, offer, nil))
	skydiveTypes(t, m, "type my key "+skydiveSecret+" please")
	skydiveGets(t, m.said, "It is open.")
	noted := func() string {
		for _, c := range s.Recent() {
			if c.told != nil {
				text, _ := c.told.Text()
				return text
			}
		}
		t.Fatal("no call of the session's")
		return ""
	}
	if text := noted(); !strings.Contains(text, skydiveSecret) {
		t.Fatalf("noted: %q", text)
	}
	skydiveMasking(t, true)
	for end := time.Now().Add(20 * time.Second); noted() != "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	n := len(eye.all())
	skydiveTypes(t, m, "and "+skydiveSecret+" again")
	skydiveGets(t, m.said, "It is open.")
	if text := noted(); text != "" {
		t.Errorf("noted: %q", text)
	}
	all := eye.all()
	if len(all) == n {
		t.Fatal("the model wasn't asked")
	}
	for _, a := range all[n:] {
		if strings.Contains(a, skydiveSecret) {
			t.Errorf("a step had the secret: %.3000s", a)
		}
	}
}
