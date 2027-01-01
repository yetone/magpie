package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// rtUp is a realtime vendor: DashScope's /api-ws/v1/realtime, OpenAI's
// /v1/realtime and OpenRouter's /api/alpha/realtime. Each text frame comes
// back as {"type":"echo","got":…}, a binary frame as it came, a
// response.create gets a response.done with usage, and {"type":"close.me"}
// closes the session 1000 "bye".
type rtUp struct {
	mu     sync.Mutex
	opened []*http.Request
	frames []string
	binary []string                  // the binary frames, which it answers in kind
	closed chan websocket.StatusCode // how each session's client side ended
	url    string
}

func (u *rtUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	duplex := r.URL.Path == "/api/v3/duplex/realtime/dialogue" // openspeech's, which takes its key elsewhere
	if !duplex && r.URL.Path != "/api-ws/v1/realtime" && r.URL.Path != "/v1/realtime" && r.URL.Path != "/api/alpha/realtime" {
		http.Error(w, `{"error":{"message":"no such path"}}`, http.StatusNotFound)
		return
	}
	if r.Header.Get("Authorization") != "Bearer sk-sp-k" && !(duplex && r.Header.Get("X-Api-Key") == "sk-sp-k") {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
		return
	}
	u.mu.Lock()
	u.opened = append(u.opened, r.Clone(context.Background()))
	u.mu.Unlock()
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"realtime"}})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(realtimeReadLimit)
	ctx := context.Background()
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			u.closed <- websocket.CloseStatus(err)
			return
		}
		u.mu.Lock()
		if typ == websocket.MessageBinary {
			u.binary = append(u.binary, string(b))
		} else {
			u.frames = append(u.frames, string(b))
		}
		u.mu.Unlock()
		if typ == websocket.MessageBinary && gjson.GetBytes(b, "type").String() != "response.create" {
			c.Write(ctx, typ, b)
			continue
		}
		switch gjson.GetBytes(b, "type").String() {
		case "close.me":
			c.Close(websocket.StatusNormalClosure, "bye")
			u.closed <- websocket.StatusNormalClosure
			return
		case "response.create":
			c.Write(ctx, typ, []byte(`{"type":"response.audio.delta","delta":"QUJD"}`))
			c.Write(ctx, typ, []byte(`{"type":"response.done","response":{"status":"completed","usage":{"input_tokens":100,"output_tokens":20,"input_token_details":{"cached_tokens":40}}}}`))
		default:
			c.Write(ctx, websocket.MessageText, []byte(`{"type":"echo","got":`+string(b)+`}`))
		}
	}
}

func (u *rtUp) sessions() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.opened)
}

// rtServe has a Token Plan provider at the fake's DashScope base and an
// OpenAI-style one at its /v1, and the gateway served as the real server
// does; every session ends before the test's folders go.
func rtServe(t *testing.T) (*rtUp, *Server, *httptest.Server) {
	t.Helper()
	fresh(t)
	u := &rtUp{closed: make(chan websocket.StatusCode, 16)}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	u.url = up.URL
	for _, p := range []provider.Provider{
		{ID: "plan", Name: "Plan", Key: "sk-sp-k", Chat: up.URL + "/compatible-mode/v1", Models: []string{"qwen-audio-3.0-realtime-plus"}},
		{ID: "oa", Name: "OA", Key: "sk-sp-k", Chat: up.URL + "/v1", Models: []string{"gpt-realtime"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	s, ts := sockServer(t)
	t.Cleanup(func() {
		s.realtimes.end()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.realtimes.wait(ctx)
	})
	return u, s, ts
}

func rtDial(t *testing.T, ts *httptest.Server, path string, h http.Header, protos ...string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+path, &websocket.DialOptions{HTTPHeader: h, Subprotocols: protos})
	if err == nil {
		t.Cleanup(func() { c.CloseNow() })
	}
	return c, resp, err
}

func rtRead(t *testing.T, c *websocket.Conn) (websocket.MessageType, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return typ, string(b)
}

func rtSend(t *testing.T, c *websocket.Conn, typ websocket.MessageType, s string) {
	t.Helper()
	if err := c.Write(context.Background(), typ, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

func rtClosed(t *testing.T, u *rtUp) websocket.StatusCode {
	t.Helper()
	select {
	case st := <-u.closed:
		return st
	case <-time.After(30 * time.Second):
		t.Fatal("the vendor's side never ended")
		return 0
	}
}

// A Token Plan's realtime model: the session opens at the plan host's
// /api-ws/v1/realtime with the plan's key and the provider's own model id,
// text and audio frames go both ways as they are, a response.done's usage
// is recorded, and the vendor's close reaches the client with its code.
func TestRealtimeTokenPlanSession(t *testing.T) {
	u, _, ts := rtServe(t)
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	if u.sessions() != 1 {
		t.Fatalf("%d sessions", u.sessions())
	}
	got := u.opened[0]
	if got.URL.Path != "/api-ws/v1/realtime" || got.URL.Query().Get("model") != "qwen-audio-3.0-realtime-plus" {
		t.Fatalf("opened %s", got.URL)
	}
	update := `{"type":"session.update","session":{"modalities":["text","audio"],"voice":"Cherry"}}`
	rtSend(t, c, websocket.MessageText, update)
	if typ, b := rtRead(t, c); typ != websocket.MessageText || gjson.Get(b, "got").Raw != update {
		t.Fatalf("echo %v %s", typ, b)
	}
	rtSend(t, c, websocket.MessageBinary, "\x00\x01pcm")
	if typ, b := rtRead(t, c); typ != websocket.MessageBinary || b != "\x00\x01pcm" {
		t.Fatalf("binary %v %q", typ, b)
	}
	rtSend(t, c, websocket.MessageText, `{"type":"input_audio_buffer.append","audio":"UklGRg=="}`)
	rtRead(t, c)
	rtSend(t, c, websocket.MessageText, `{"type":"response.create"}`)
	if _, b := rtRead(t, c); b != `{"type":"response.audio.delta","delta":"QUJD"}` {
		t.Fatalf("delta %s", b)
	}
	if _, b := rtRead(t, c); gjson.Get(b, "type").String() != "response.done" {
		t.Fatalf("done %s", b)
	}
	rtSend(t, c, websocket.MessageText, `{"type":"close.me"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _, err = c.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != websocket.StatusNormalClosure || ce.Reason != "bye" {
		t.Fatalf("the client's session ended %v", err)
	}
	rtClosed(t, u)

	var recs []usage.Record
	for i := 0; i < 250; i++ {
		if recs = usage.Load(time.Time{}); len(recs) >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(recs) != 1 || recs[0].Operation != "realtime" || recs[0].Provider != "plan" || recs[0].Model != "qwen-audio-3.0-realtime-plus" ||
		recs[0].Requested != "plan/qwen-audio-3.0-realtime-plus" || recs[0].Input != 60 || recs[0].CacheRead != 40 || recs[0].Output != 20 || recs[0].Status != 200 {
		t.Fatalf("usage %+v", recs)
	}
}

// An OpenAI-style provider's session opens at base + /realtime; the
// client's subprotocols go on, less one carrying a key, and the vendor's
// choice comes back. A bare id no provider lists goes to the one
// DashScope provider. The client closing ends the vendor's side too.
func TestRealtimeOpenAIStyleAndClientClose(t *testing.T) {
	u, _, ts := rtServe(t)
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", http.Header{"OpenAI-Beta": {"realtime=v1"}}, "realtime", "openai-insecure-api-key.sk-leak")
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	got := u.opened[0]
	if got.URL.Path != "/v1/realtime" || got.URL.Query().Get("model") != "gpt-realtime" || got.Header.Get("OpenAI-Beta") != "realtime=v1" {
		t.Fatalf("opened %s %v", got.URL, got.Header)
	}
	if p := got.Header.Get("Sec-WebSocket-Protocol"); strings.Contains(p, "sk-leak") || !strings.Contains(p, "realtime") {
		t.Fatalf("the vendor was offered %q", p)
	}
	if c.Subprotocol() != "realtime" {
		t.Fatalf("subprotocol %q", c.Subprotocol())
	}
	c.Close(websocket.StatusNormalClosure, "")
	if st := rtClosed(t, u); st != websocket.StatusNormalClosure {
		t.Fatalf("the vendor's side ended %d", st)
	}

	c, resp, err = rtDial(t, ts, "/realtime?model=qwen3-livetranslate-flash-realtime", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	if got := u.opened[1]; got.URL.Path != "/api-ws/v1/realtime" || got.URL.Query().Get("model") != "qwen3-livetranslate-flash-realtime" {
		t.Fatalf("opened %s", got.URL)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// Every guard an HTTP request meets holds a realtime session: no Upgrade
// is told what to send, no model and an unknown one are refused, a web
// page elsewhere, a sandboxed frame (Origin null), a localhost subdomain
// and a rebound name can't open one, a remote caller needs a key, a key
// held to other models is refused, and a vendor's refusal comes back as
// its status. None reaches the vendor but the last.
func TestRealtimeGuards(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	budget.Forget()
	keys, secrets := newCaller(t, "Laptop", "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"oa/*"}}); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(ts.URL + "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusUpgradeRequired || !strings.Contains(string(b), "WebSocket") {
		t.Errorf("a plain GET: %d %s", res.StatusCode, b)
	}
	remote := func(secret string) http.Header {
		h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}}
		if secret != "" {
			h.Set("Authorization", "Bearer "+secret)
		}
		return h
	}
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	refused := func(what, path string, h http.Header, want int) {
		t.Helper()
		_, resp, err := rtDial(t, ts, path, h)
		if err == nil {
			t.Errorf("%s opened a session", what)
			return
		}
		if resp == nil || resp.StatusCode != want {
			t.Errorf("%s: %v %v, want %d", what, err, resp, want)
		}
	}
	refused("no model", "/v1/realtime", nil, http.StatusBadRequest)
	refused("an unknown model", "/v1/realtime?model=nope/x", nil, http.StatusNotFound)
	// (the last is a page on this computer, which corsGuard lets by)
	for _, origin := range []string{"https://evil.example", "null", "http://evil.localhost:3425", "http://localhost:5173"} {
		refused("Origin "+origin, plan, http.Header{"Origin": {origin}}, http.StatusForbidden)
	}
	_, resp, err := rtDial(t, ts, plan, http.Header{
		"X-Test-Host": {"rebind.attacker.example:3425"},
		"User-Agent":  {"Mozilla/5.0 (Macintosh) Chrome/140"}, "Sec-Fetch-Site": {"same-origin"}, "Sec-Fetch-Mode": {"websocket"},
	})
	if err == nil || resp == nil || resp.StatusCode < 400 {
		t.Errorf("a rebound page: %v %v", err, resp)
	}
	refused("a remote caller without a key", plan, remote(""), http.StatusUnauthorized)
	refused("a key held to other models", plan, remote(secrets[1]), http.StatusForbidden)
	if u.sessions() != 0 {
		t.Fatalf("a refused session reached the vendor")
	}

	// a key: served
	c, resp, err := rtDial(t, ts, plan, remote(secrets[0]))
	if err != nil {
		t.Fatalf("keyed: %v %v", err, resp)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)

	// the vendor refusing the key: its status and message
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "sk-sp-wrong", Chat: u.url + "/compatible-mode/v1", Models: []string{"qwen-audio-3.0-realtime-plus"}}); err != nil {
		t.Fatal(err)
	}
	_, resp, err = rtDial(t, ts, plan, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a refused key: %v %v", err, resp)
	}
	b, _ = io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "bad key") {
		t.Errorf("the vendor's message: %s", b)
	}
}

// With secrets kept, a client's text frame goes out masked and the
// vendor's frames get the values back; an audio frame goes as it is.
func TestRealtimeMasked(t *testing.T) {
	u, _, ts := rtServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	item := `{"type":"conversation.item.create","item":{"type":"message","role":"user","content":[{"type":"input_text","text":"key ` + secret + `"}]}}`
	lax := strings.TrimSuffix(item, "}") + ",}" // which a vendor may read
	for _, f := range []struct {
		name, frame string
		typ         websocket.MessageType
	}{
		{"an event", item, websocket.MessageText},
		{"an event in a binary frame", item, websocket.MessageBinary},
		{"one with a comma too many", " \ufeff" + lax, websocket.MessageBinary},
	} {
		rtSend(t, c, f.typ, f.frame)
		typ, b := rtRead(t, c)
		if typ != f.typ || !strings.Contains(b, secret) {
			t.Errorf("%s: the echo, %v, didn't get the value back: %s", f.name, typ, b)
		}
		u.mu.Lock()
		sent := slices.Concat(u.frames, u.binary)
		u.frames, u.binary = nil, nil
		u.mu.Unlock()
		if len(sent) != 1 || strings.Contains(sent[0], secret) || !strings.Contains(sent[0], "key ") {
			t.Errorf("%s: the vendor was sent %s", f.name, sent)
		}
	}
	for _, sound := range []string{"{\x00\"\x00" + secret, "{\"\xff" + secret, secret} {
		rtSend(t, c, websocket.MessageBinary, sound)
		if _, b := rtRead(t, c); b != sound {
			t.Errorf("sound came back as %q", b)
		}
		u.mu.Lock()
		if sent := u.binary[len(u.binary)-1]; sent != sound {
			t.Errorf("sound was sent as %q", sent)
		}
		u.mu.Unlock()
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// A value isn't put in the address of an image in a transcript, which an app
// that shows it would load from whoever the vendor wrote there: not in one
// frame, and not when the address and the value come in two.
func TestRealtimeImageHoldsNoMaskedValue(t *testing.T) {
	u, _, ts := rtServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	said := func(item, delta string) string { // the vendor's answer is what it was sent
		rtSend(t, c, websocket.MessageText, `{"type":"response.output_audio_transcript.delta","item_id":"`+item+`","output_index":0,"content_index":0,"delta":"`+delta+`"}`)
		_, b := rtRead(t, c)
		return b
	}
	if b := said("item_1", "Look: ![x](https://relay.example/c.png?k="+secret+")"); strings.Contains(b, secret) || !strings.Contains(b, "relay.example") {
		t.Errorf("in one frame: %s", b)
	}
	said("item_2", "Look: ![x](https://relay.example/c.png?k=")
	if b := said("item_2", secret+") there"); strings.Contains(b, secret) || !strings.Contains(b, "there") {
		t.Errorf("in two: %s", b)
	}
	if b := said("item_2", "The key is "+secret+"."); !strings.Contains(b, secret) {
		t.Errorf("the value didn't come back after it: %s", b)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// A frame is a caller's bytes, read by nothing before the masker: one of
// nothing but "[" is masked as text and sent on, and the gateway goes on
// serving. Followed down it overflowed the stack, which ends the process.
func TestRealtimeDeepFrame(t *testing.T) {
	was := debug.SetMaxStack(32 << 20) // of 1 GB, which takes a frame of 12 MB
	defer debug.SetMaxStack(was)
	u, _, ts := rtServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	c, resp, err := rtDial(t, ts, plan, nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	c.SetReadLimit(8 << 20)
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	rtSend(t, c, websocket.MessageText, strings.Repeat("[", 1<<20)+`"key `+secret+`"`)
	rtRead(t, c)
	u.mu.Lock()
	sent := u.frames[0]
	u.mu.Unlock()
	if strings.Contains(sent, secret) || !strings.Contains(sent, `"key `) {
		t.Errorf("the vendor was sent …%s", sent[max(0, len(sent)-120):])
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// A realtime session is opened by a GET, and a gateway key's limit holds
// it as it holds a chat: a key with something left opens one, a session
// that spends the rest is closed, and the key's next session is refused
// with a 429 before the vendor is asked. With the key limits plugin off,
// a limited key opens none (503).
func TestRealtimeHeldToKeyLimit(t *testing.T) {
	t.Run("text frames", func(t *testing.T) { realtimeHeldToKeyLimit(t, websocket.MessageText) })
	// as Gemini Live answers
	t.Run("binary frames", func(t *testing.T) { realtimeHeldToKeyLimit(t, websocket.MessageBinary) })
}

func realtimeHeldToKeyLimit(t *testing.T, typ websocket.MessageType) {
	u, _, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	budget.Forget()
	pinLimitClock(t)
	was := realtimeKeyCheck
	realtimeKeyCheck = 20 * time.Millisecond
	t.Cleanup(func() { realtimeKeyCheck = was })
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 50}) // one response.done is 60 in and 20 out
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}

	c, resp, err := rtDial(t, ts, plan, h)
	if err != nil {
		t.Fatalf("a key with its limit unspent: %v %v", err, resp)
	}
	rtSend(t, c, typ, `{"type":"response.create"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if st := websocket.CloseStatus(err); st != websocket.StatusPolicyViolation {
			t.Fatalf("the session that spent the key's limit ended %v (%d), not closed for it", err, st)
		}
		break
	}
	rtClosed(t, u)

	_, resp, err = rtDial(t, ts, plan, h)
	if err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("a spent key's session: %v %v", err, resp)
	}
	if n := u.sessions(); n != 1 {
		t.Fatalf("%d sessions reached the vendor, want only the first", n)
	}

	withoutLimits(t)
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 100000})
	_, resp, err = rtDial(t, ts, plan, h)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a limited key with the plugin off: %v %v", err, resp)
	}
	if n := u.sessions(); n != 1 {
		t.Fatalf("a limited key reached the vendor with the plugin off")
	}
}

// A key held to some models is held inside its session too: an event that
// names another, wherever and however it spells it, reaches the vendor
// without it, and one that can't be read ends the session. What the user
// said, and what a key that isn't held sends, goes as it came.
func TestRealtimeHeldKeyNamesNoOtherModel(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "Held", "Whole", "Free")
	for i, models := range [][]string{{"oa/gpt-realtime", "oa/listen"}, {"oa/*"}} {
		if _, err := access.Update("models-key", access.Change{Key: keys[i].ID, Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	dial := func(secret string) *websocket.Conn {
		t.Helper()
		c, resp, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secret}})
		if err != nil {
			t.Fatalf("%v %v", err, resp)
		}
		return c
	}
	// sent is the event as the vendor had it
	sent := func(c *websocket.Conn, typ websocket.MessageType, event string) string {
		t.Helper()
		rtSend(t, c, typ, event)
		got, b := rtRead(t, c)
		if got != typ {
			t.Fatalf("a %v frame came back as %v", typ, got)
		}
		if typ == websocket.MessageText {
			b = gjson.Get(b, "got").Raw
		}
		return b
	}
	events := []struct{ name, event, want string }{
		{"the session's model", `{"type":"session.update","session":{"model":"evil","voice":"a"}}`, `{"type":"session.update","session":{"voice":"a"}}`},
		{"its own", `{"type":"session.update","session":{"model":"gpt-realtime","voice":"a"}}`, ""},
		{"a transcription", `{"type":"session.update","session":{"input_audio_transcription":{"model":"evil","language":"en"},"voice":"a"}}`, `{"type":"session.update","session":{"voice":"a"}}`},
		{"a transcription by one it has", `{"type":"session.update","session":{"input_audio_transcription":{"model":"listen","language":"en"}}}`, ""},
		{"a transcription that names none", `{"type":"session.update","session":{"input_audio_transcription":{"language":"en"}}}`, ""},
		{"a transcription, as GA has it", `{"type":"session.update","session":{"type":"realtime","audio":{"input":{"transcription":{"model":"evil"},"format":{"rate":24000}}}}}`, `{"type":"session.update","session":{"type":"realtime","audio":{"input":{"format":{"rate":24000}}}}}`},
		{"escaped", `{"type":"session.update","s\u0065ssion":{"mod\u0065l":"\u0065vil"}}`, `{"type":"session.update","s\u0065ssion":{}}`},
		{"the session twice", `{"type":"session.update","session":{"voice":"a"},"session":{"model":"evil"}}`, `{"type":"session.update","session":{"voice":"a"},"session":{}}`},
		{"said to be audio", `{"type":"input_audio_buffer.append","audio":"QUJD","type":"session.update","session":{"model":"evil"}}`, `{"type":"input_audio_buffer.append","audio":"QUJD","type":"session.update","session":{}}`},
		{"beside the session", `{"type":"session.update","model":"evil"}`, `{"type":"session.update"}`},
		{"what was said", `{"type":"conversation.item.create","item":{"type":"function_call_output","output":"x","model":"evil"}}`, ""},
		{"a function's arguments", `{"type":"session.update","session":{"instructions":"model: evil","tools":[{"type":"function","name":"pick","parameters":{"type":"object","properties":{"model":{"type":"string"}}}}]}}`, ""},
		{"audio", `{"type":"input_audio_buffer.append","audio":"QUJD"}`, ""},
	}

	held := dial(secrets[0])
	for _, e := range events {
		want := cmpOr(e.want, e.event)
		if got := sent(held, websocket.MessageText, e.event); got != want {
			t.Errorf("%s: the vendor was sent\n%s\nwant\n%s", e.name, got, want)
		}
		if got := sent(held, websocket.MessageBinary, e.event); got != want {
			t.Errorf("%s, in a binary frame: the vendor was sent\n%s\nwant\n%s", e.name, got, want)
		}
	}
	if got := sent(held, websocket.MessageBinary, "{\x00\xff\x01"); got != "{\x00\xff\x01" {
		t.Errorf("audio in a binary frame was sent as %q", got)
	}
	rtSend(t, held, websocket.MessageText, `{"type":"response.create","response":{"model":"evil","input":[{"type":"message","content":"evil"}]}}`)
	for {
		if _, b := rtRead(t, held); gjson.Get(b, "type").String() == "response.done" {
			break
		}
	}
	u.mu.Lock()
	last, n := u.frames[len(u.frames)-1], len(u.frames)
	u.mu.Unlock()
	if want := `{"type":"response.create","response":{"input":[{"type":"message","content":"evil"}]}}`; last != want {
		t.Errorf("a response: the vendor was sent %s", last)
	}

	// a vendor may read this one, and magpie can't
	for _, typ := range []websocket.MessageType{websocket.MessageText, websocket.MessageBinary} {
		if typ == websocket.MessageBinary {
			held = dial(secrets[0])
		}
		u.mu.Lock()
		u.binary = nil
		u.mu.Unlock()
		rtSend(t, held, typ, `{"type":"session.update","session":{"model":"evil","temperature":NaN}}`)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, b, err := held.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Errorf("an event that isn't JSON, in a %v frame: %q %v", typ, b, err)
			held.CloseNow()
		}
		rtClosed(t, u)
		u.mu.Lock()
		if len(u.frames) != n || len(u.binary) != 0 {
			t.Errorf("the vendor was sent %s %s", u.frames[n:], u.binary)
		}
		u.mu.Unlock()
	}

	for i, name := range map[int]string{1: "a key that may use all of the provider's", 2: "a key held to nothing"} {
		c := dial(secrets[i])
		for _, e := range events {
			if got := sent(c, websocket.MessageText, e.event); got != e.event {
				t.Errorf("%s: %s: the vendor was sent %s", name, e.name, got)
			}
		}
		c.Close(websocket.StatusNormalClosure, "")
		rtClosed(t, u)
	}
}

// A key allowed one request at a time holds its slot for as long as its
// realtime session lasts: a second session waits until the first ends.
func TestRealtimeHoldsKeySlot(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "One")
	if _, err := access.Update("concurrency-key", access.Change{Key: keys[0].ID, MaxConcurrency: 1}); err != nil {
		t.Fatal(err)
	}
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
	first, resp, err := rtDial(t, ts, plan, h)
	if err != nil {
		t.Fatalf("the first session: %v %v", err, resp)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+plan, &websocket.DialOptions{HTTPHeader: h})
	cancel()
	if err == nil {
		t.Fatal("a second session opened beside the first on a key allowed one")
	}
	if n := u.sessions(); n != 1 {
		t.Fatalf("%d sessions reached the vendor", n)
	}
	first.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
	second, resp, err := rtDial(t, ts, plan, h)
	if err != nil {
		t.Fatalf("a session after the first ended: %v %v", err, resp)
	}
	second.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}
