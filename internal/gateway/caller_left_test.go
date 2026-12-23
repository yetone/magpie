package gateway

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// heldEnd holds still how one side's connections end, as a busy computer
// does now and then: once armed, a Read that fails and a Close wait for
// release, so what that side's reader would say of the end isn't heard yet
// while frames for it are already turned away.
type heldEnd struct {
	armed  atomic.Bool
	ending chan struct{} // closed once an end is being held
	open   chan struct{} // closed by release
	began  sync.Once
	freed  sync.Once
}

func newHeldEnd() *heldEnd {
	return &heldEnd{ending: make(chan struct{}), open: make(chan struct{})}
}

func (h *heldEnd) hold() {
	if h.armed.Load() {
		h.began.Do(func() { close(h.ending) })
		<-h.open
	}
}

func (h *heldEnd) release() { h.freed.Do(func() { close(h.open) }) }

// ended waits for the side to have ended, its end held.
func (h *heldEnd) ended(t *testing.T) {
	t.Helper()
	select {
	case <-h.ending:
	case <-time.After(30 * time.Second):
		t.Fatal("the side that left was never seen to end")
	}
}

type endConn struct {
	net.Conn
	held *heldEnd
}

func (c endConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err != nil {
		c.held.hold()
	}
	return n, err
}

func (c endConn) Close() error {
	c.held.hold()
	return c.Conn.Close()
}

type endListener struct {
	net.Listener
	held *heldEnd
}

func (l endListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return endConn{c, l.held}, nil
}

// dialDropped dials as rtDial does, with a drop that ends the connection
// at once, no close frame said: an app killed, a network gone.
func dialDropped(t *testing.T, ts *httptest.Server, path string, h http.Header) (*websocket.Conn, func()) {
	t.Helper()
	var tcp *net.TCPConn
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err == nil {
			tcp = c.(*net.TCPConn)
		}
		return c, err
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+path, &websocket.DialOptions{HTTPHeader: h, HTTPClient: &http.Client{Transport: tr}})
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c, func() {
		t.Helper()
		if err := tcp.SetLinger(0); err != nil {
			t.Fatal(err)
		}
		tcp.Close()
	}
}

// vendorTold is the code OpenAI's side of a call was ended with while the
// client's end is still held, or 0 when it hasn't been yet: a session that
// waits for the client's own word isn't judged before it. Too short a wait
// lets the test pass without its race; it never fails one.
func vendorTold(u *voiceUp) websocket.StatusCode {
	select {
	case code := <-u.closed:
		return code
	case <-time.After(500 * time.Millisecond):
		return 0
	}
}

const voiceSaid = `{"type":"delegation.created","item":{"id":"item_2"}}`

// TestVoiceHungUpAsTheVendorSpoke: the user hangs up while OpenAI is
// speaking (#11238). The client's connection takes no more frames a moment
// before its reader says the client closed it, so a frame passed on then
// failed first, and the call was recorded as OpenAI's 502, OpenAI told
// 1011 for a client that had said 1000.
func TestVoiceHungUpAsTheVendorSpoke(t *testing.T) {
	held := newHeldEnd()
	u, s, ts := voiceServeOn(t, held)
	t.Cleanup(held.release)
	c, resp, err := rtDial(t, ts, "/v1/live/"+voiceTestCall, voiceHeaders("Bearer "+Token))
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	rtRead(t, c)
	rtRead(t, c)
	held.armed.Store(true)
	hung := make(chan struct{})
	go func() { defer close(hung); c.Close(websocket.StatusNormalClosure, "") }()
	held.ended(t)
	rtSend(t, u.conn(), websocket.MessageText, voiceSaid)
	told := vendorTold(u)
	held.release()
	<-hung
	if told == 0 {
		told = voiceEnded(t, u)
	}
	if told != websocket.StatusNormalClosure {
		t.Errorf("OpenAI was told %d for a client that hung up with 1000", told)
	}
	voiceRecorded(t, s, http.StatusOK)
}

// TestVoiceDroppedAsTheVendorSpoke: a client gone without a word is the
// client gone, not OpenAI's failure, and OpenAI is told so though the
// client's reader never gets to say it.
func TestVoiceDroppedAsTheVendorSpoke(t *testing.T) {
	was := realtimeEndWait
	realtimeEndWait = 20 * time.Millisecond
	held := newHeldEnd()
	u, s, ts := voiceServeOn(t, held)
	t.Cleanup(held.release)
	// after the session's end, which voiceServeOn's cleanup waits for
	t.Cleanup(func() { held.release(); voiceRecorded(t, s, http.StatusOK); realtimeEndWait = was })
	c, drop := dialDropped(t, ts, "/v1/live/"+voiceTestCall, voiceHeaders("Bearer "+Token))
	rtRead(t, c)
	rtRead(t, c)
	held.armed.Store(true)
	drop()
	held.ended(t)
	rtSend(t, u.conn(), websocket.MessageText, voiceSaid)
	if told := voiceEnded(t, u); told != websocket.StatusGoingAway {
		t.Errorf("OpenAI was told %d for a client that dropped, want 1001", told)
	}
	held.release()
	voiceRecorded(t, s, http.StatusOK)
}

// TestVoiceVendorEndedAsTheClientSpoke is the same moment the other way
// round: OpenAI ends the call while the user speaks. The frame it no
// longer takes was read as the client's leaving, so a call OpenAI broke
// was recorded as served, and the client was told 1001 in place of what
// OpenAI said.
func TestVoiceVendorEndedAsTheClientSpoke(t *testing.T) {
	for _, tc := range []struct {
		code   websocket.StatusCode
		reason string
		status int
	}{
		{websocket.StatusInternalError, "overloaded", http.StatusBadGateway},
		{websocket.StatusNormalClosure, "bye", http.StatusOK},
	} {
		t.Run(fmt.Sprint(int(tc.code)), func(t *testing.T) {
			u, s, ts := voiceServe(t)
			held := newHeldEnd()
			t.Cleanup(held.release)
			s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				return endConn{c, held}, nil
			}}}
			c, resp, err := rtDial(t, ts, "/v1/live/"+voiceTestCall, voiceHeaders("Bearer "+Token))
			if err != nil {
				t.Fatalf("%v %v", err, resp)
			}
			rtRead(t, c)
			rtRead(t, c)
			held.armed.Store(true)
			hung := make(chan struct{})
			go func() { defer close(hung); u.conn().Close(tc.code, tc.reason) }()
			held.ended(t)
			rtSend(t, c, websocket.MessageText, `{"type":"input_audio.append","audio":"AAAA"}`)
			end := make(chan error, 1)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_, _, err := c.Read(ctx)
				end <- err
			}()
			// told before the release only when judged by the frame alone
			// (vendorTold has why the wait may be short)
			select {
			case err = <-end:
				held.release()
			case <-time.After(500 * time.Millisecond):
				held.release()
				err = <-end
			}
			<-hung
			if code := websocket.CloseStatus(err); code != tc.code || !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("the client was told %v, want OpenAI's %d %s", err, tc.code, tc.reason)
			}
			if call := voiceRecorded(t, s, tc.status); tc.status != http.StatusOK && !strings.Contains(call.Error, tc.reason) {
				t.Errorf("recorded %q, without what OpenAI said", call.Error)
			}
		})
	}
}

// TestRealtimeEndedByMagpieIsNoVendorFailure: a session magpie ends, its
// key turned off, is answered by the vendor's own close, which was read as
// the vendor breaking it off: 502, "closed the session 1008".
func TestRealtimeEndedByMagpieIsNoVendorFailure(t *testing.T) {
	was := realtimeKeyCheck
	realtimeKeyCheck = 20 * time.Millisecond
	t.Cleanup(func() { realtimeKeyCheck = was })
	u, s, ts := rtServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "Revoked")
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus",
		http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}})
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	if _, err := access.Update("off-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	if code := rtClosed(t, u); code != websocket.StatusPolicyViolation {
		t.Errorf("the vendor was told %d", code)
	}
	// the client answers its close only when it reads, which leaves the
	// vendor's answer to come first
	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _, err = c.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation || !strings.Contains(err.Error(), "no longer on") {
		t.Errorf("the client was told %v, want why", err)
	}
	for end := time.Now().Add(30 * time.Second); len(s.Recent()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the session was never recorded")
		}
	}
	if call := s.Recent()[0]; call.Status != http.StatusOK {
		t.Errorf("recorded %d %q, want a session served and ended by magpie", call.Status, call.Error)
	}
}

// leftCall waits for the one request to have been judged and fails unless
// it is its agent's cancel everywhere it is told: Recent calls, and, for
// one that has them, its route and its usage record, with nothing rested
// and no failure counted.
func leftCall(t *testing.T, s *Server, routed, ledger bool) {
	t.Helper()
	var recs []usage.Record
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		recs = nil
		usage.Visit(time.Time{}, func(rec usage.Record) { recs = append(recs, rec) })
		if len(s.Recent()) > 0 && (!ledger || len(recs) > 0) && (!routed || lastRoute(s).Done) {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("never judged: %d calls, %d usage records", len(s.Recent()), len(recs))
		}
	}
	if c := s.Recent()[0]; c.Status != usage.StatusCanceled || !c.Canceled || c.Error != usage.AgentCanceled {
		t.Errorf("Recent call %d %q canceled %v, want 499 the agent canceled", c.Status, c.Error, c.Canceled)
	}
	if ledger {
		if rec := recs[len(recs)-1]; !rec.Canceled() || rec.Failed() || rec.ErrType != usage.CanceledErrType {
			t.Errorf("usage record %d %q type %q, want the agent's cancel", rec.Status, rec.Error, rec.ErrType)
		}
	}
	if routed {
		r := lastRoute(s)
		if r.Status != usage.StatusCanceled || !r.Canceled {
			t.Errorf("route %d %q canceled %v, want the agent's cancel", r.Status, r.Error, r.Canceled)
		}
		for _, try := range r.Tries {
			if try.Status != http.StatusOK && try.Status != usage.StatusCanceled {
				t.Errorf("a try %d %q for a request its agent left", try.Status, try.Error)
			}
		}
		s.trace.mu.Lock()
		errs := s.trace.totals.Errors
		s.trace.mu.Unlock()
		if errs != 0 {
			t.Errorf("Routing counts %d errors for a request its agent left", errs)
		}
	}
	for _, id := range []string{"fake", "v", "codex"} {
		if s.resting(id) {
			t.Errorf("%s rests for a request its agent left", id)
		}
	}
}

// TestSocketClientDroppedMidReply: a client whose socket drops while the
// reply streams is the client gone, as over HTTP. Its frames failed a
// moment before the socket's reader said so, and the turn was logged as
// the vendor's: 502, "closed the stream before its last event".
func TestSocketClientDroppedMidReply(t *testing.T) {
	// the reply goes on until magpie lets it go
	streaming := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"type":"response.created","response":{"id":"r1","object":"response","status":"in_progress","output":[]}}`))
		for end := time.Now().Add(30 * time.Second); r.Context().Err() == nil && time.Now().Before(end); time.Sleep(time.Millisecond) {
			if _, err := io.WriteString(w, sse(`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_1","delta":"wor"}`)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}
	for _, tc := range []struct {
		name, path, turn string
		up               func(t *testing.T)
		head             http.Header
	}{
		{"a provider", "/v1/responses", create("", userHi), func(t *testing.T) {
			fresh(t)
			sockUp(t, &respUp{reply: func(w http.ResponseWriter, r *http.Request, n int) { streaming(w, r) }})
		}, nil},
		{"Codex signed in to ChatGPT", CodexPath + "/responses", `{"type":"response.create","model":"gpt-5.5","stream":true,"store":false,"input":[` + userHi + `]}`, func(t *testing.T) {
			setup(t, provider.Chat, &fake{t: t})
			chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				streaming(w, r)
			})
		}, http.Header{"Authorization": {"Bearer chatgpt-token"}, "Chatgpt-Account-Id": {"acct-1"},
			"Openai-Beta": {"responses_websockets=2026-02-06"}, "User-Agent": {"codex_cli_rs/0.166.0"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.up(t)
			held := newHeldEnd()
			s, ts := sockServerOn(t, held)
			t.Cleanup(held.release)
			conn, drop := dialDropped(t, ts, tc.path, tc.head)
			conn.SetReadLimit(64 << 20)
			c := &sockClient{t: t, c: conn}
			c.send(tc.turn)
			if got, err := c.until("response.output_text.delta"); err != nil {
				t.Fatalf("%v after %v", err, got)
			}
			held.armed.Store(true)
			drop()
			held.ended(t)
			leftCall(t, s, true, true) // the reader's word still held
		})
	}
}

// TestSocketClientGoneAsksNoMore: a turn the client had queued on its
// socket isn't asked of the vendor once the client is gone.
func TestSocketClientGoneAsksNoMore(t *testing.T) {
	fresh(t)
	answer := make(chan struct{})
	u := &respUp{}
	u.reply = func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			select {
			case <-answer:
			case <-time.After(30 * time.Second):
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"type":"response.completed","response":{"id":"r1","object":"response","status":"completed","output":[],"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4}}}`))
	}
	sockUp(t, u)
	held := newHeldEnd()
	s, ts := sockServerOn(t, held)
	t.Cleanup(held.release)
	conn, drop := dialDropped(t, ts, "/v1/responses", nil)
	c := &sockClient{t: t, c: conn}
	c.send(create("", userHi))
	c.send(create("", userMore))
	c.send(`{"type":"response.interrupt","response_id":"nobody's"}`)
	// answered in turn, so the second create is queued by now
	if got, err := c.until("response.interrupt.failed"); err != nil {
		t.Fatalf("%v after %v", err, got)
	}
	held.armed.Store(true)
	drop()
	held.ended(t)
	close(answer)
	for end := time.Now().Add(30 * time.Second); len(s.Recent()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the turn was never recorded")
		}
	}
	// room for the second to be asked; too little only lets this pass
	for end := time.Now().Add(500 * time.Millisecond); u.calls() < 2 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	if n := u.calls(); n != 1 {
		t.Errorf("the vendor was asked %d turns, want only the one in flight", n)
	}
}

// sideCall is a request on a route the chat path doesn't serve.
type sideCall struct {
	name           string
	routed, ledger bool
	// ask is the request, its vendor at base set up
	ask func(t *testing.T, base string) *http.Request
}

func sideCalls() []sideCall {
	post := func(path, body string) func(*testing.T, string) *http.Request {
		return func(t *testing.T, base string) *http.Request {
			fresh(t)
			sideVendor(t, base)
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.RemoteAddr = "127.0.0.1:50123"
			return r
		}
	}
	upgrade := func(r *http.Request) *http.Request {
		r.RemoteAddr = "127.0.0.1:50123"
		for k, v := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-Websocket-Version": "13", "Sec-Websocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="} {
			r.Header.Set(k, v)
		}
		return r
	}
	return []sideCall{
		{"speech", true, true, post("/v1/audio/speech", `{"model":"v/gpt-4o-mini-tts","input":"hi","voice":"alloy"}`)},
		{"transcription", true, true, func(t *testing.T, base string) *http.Request {
			fresh(t)
			sideVendor(t, base)
			body, ctype := audioFormBody(t, "model", "v/whisper-1")
			r := httptest.NewRequest("POST", "/v1/audio/transcriptions", strings.NewReader(string(body)))
			r.Header.Set("Content-Type", ctype)
			return r
		}},
		{"embeddings", true, true, post("/v1/embeddings", `{"model":"v/text-embedding-3-small","input":"hi"}`)},
		{"image", true, true, post("/v1/images/generations", `{"model":"v/gpt-image-1","prompt":"a magpie"}`)},
		{"video", true, true, func(t *testing.T, base string) *http.Request {
			fresh(t)
			saveFetched(t, provider.Provider{ID: "v", Name: "Vendor", Chat: base + "/v1", Key: "key"})
			return httptest.NewRequest("POST", "/v1/videos", strings.NewReader(`{"model":"v/sora-2","prompt":"a magpie"}`))
		}},
		{"native", false, false, post(NativePath+"v/anything", `{"model":"m","prompt":"a magpie"}`)},
		{"Skydive", true, true, func(t *testing.T, base string) *http.Request {
			codexSignedIn(t)
			was := provider.CodexBase
			provider.CodexBase = base + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })
			skydiveOn(t)
			r := httptest.NewRequest("POST", "/v1/realtime/sd", strings.NewReader(skydiveAsk))
			r.RemoteAddr = "127.0.0.1:50123"
			return r
		}},
		{"realtime", false, false, func(t *testing.T, base string) *http.Request {
			fresh(t)
			sideVendor(t, base)
			return upgrade(httptest.NewRequest("GET", "/v1/realtime?model=v/gpt-realtime", nil))
		}},
		{"voice", false, false, func(t *testing.T, base string) *http.Request {
			voiceServe(t)
			codexAPIBase = base + "/v1" // voiceServe puts it back
			r := upgrade(httptest.NewRequest("GET", "/v1/live/"+voiceTestCall, nil))
			for k, v := range voiceHeaders("Bearer " + Token) {
				r.Header[k] = v
			}
			return r
		}},
	}
}

func sideVendor(t *testing.T, base string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "v", Name: "Vendor", Chat: base + "/v1", Key: "key",
		Models: []string{"gpt-4o-mini-tts", "whisper-1", "text-embedding-3-small", "gpt-image-1", "gpt-realtime"}}); err != nil {
		t.Fatal(err)
	}
}

// asksTheVendor: r is the call itself, not a list or an allowance read
// beside it.
func asksTheVendor(r *http.Request) bool {
	return r.Method == http.MethodPost || wantsSocket(r)
}

// listsVideo answers the vendor's model list, which says it makes videos.
func listsVideo(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/models" {
		http.NotFound(w, r)
		return
	}
	io.WriteString(w, `{"object":"list","data":[{"id":"sora-2","object":"model"}]}`)
}

// TestCallItsAgentLeftIsNoVendorFailure: an agent that goes before the
// vendor answers is its own cancel on every route that asks one, as it is
// for a chat: these were logged against the vendor, "didn't answer in 3m0s"
// of a request left after a second, or a 502 "context canceled" (#11238's
// siblings).
func TestCallItsAgentLeftIsNoVendorFailure(t *testing.T) {
	for _, tc := range sideCalls() {
		t.Run(tc.name, func(t *testing.T) {
			asked, served := make(chan struct{}), make(chan struct{})
			var once sync.Once
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !asksTheVendor(r) {
					listsVideo(w, r)
					return
				}
				io.Copy(io.Discard, r.Body)
				once.Do(func() { close(asked) })
				select {
				case <-r.Context().Done():
				case <-served:
				case <-time.After(30 * time.Second):
				}
			}))
			t.Cleanup(up.Close)
			r := tc.ask(t, up.URL)
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			go func() {
				select {
				case <-asked:
					cancel()
				case <-served:
				}
			}()
			s := New()
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r.WithContext(ctx))
			close(served)
			select {
			case <-asked:
			default:
				t.Fatalf("the vendor was never asked: %d %s", w.Code, w.Body)
			}
			leftCall(t, s, tc.routed, tc.ledger)
			if tc.routed {
				if tries := lastRoute(s).Tries; len(tries) != 1 || tries[0].Fail != failCanceled {
					t.Errorf("tries %+v, want one, left by the agent", tries)
				}
			}
		})
	}
}

// TestCallItsVendorDroppedIsItsFailure: with the agent still there, a
// vendor that hangs up without a word is the failure it was.
func TestCallItsVendorDroppedIsItsFailure(t *testing.T) {
	for _, tc := range sideCalls() {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !asksTheVendor(r) {
					listsVideo(w, r)
					return
				}
				panic(http.ErrAbortHandler)
			}))
			t.Cleanup(up.Close)
			r := tc.ask(t, up.URL)
			s := New()
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			calls := s.Recent()
			if len(calls) == 0 {
				t.Fatalf("no call recorded: %d %s", w.Code, w.Body)
			}
			if c := calls[0]; w.Code != http.StatusBadGateway || c.Status != http.StatusBadGateway || c.Canceled {
				t.Errorf("answered %d, recorded %d %q canceled %v, want the vendor's 502", w.Code, c.Status, c.Error, c.Canceled)
			}
			if tc.ledger {
				var recs []usage.Record
				usage.Visit(time.Time{}, func(rec usage.Record) { recs = append(recs, rec) })
				if len(recs) == 0 || recs[len(recs)-1].Canceled() || !recs[len(recs)-1].Failed() {
					t.Errorf("usage records %+v, want the vendor's failure", recs)
				}
			}
		})
	}
}

// TestSpeechLeftMidAnswer: an agent that stops the audio as it comes, a
// person talking over the voice, is its own cancel, not "the answer was
// cut off" against the vendor; the vendor's own cut still is one. What was
// made is counted either way.
func TestSpeechLeftMidAnswer(t *testing.T) {
	for _, leaves := range []bool{true, false} {
		t.Run(fmt.Sprintf("leaves=%v", leaves), func(t *testing.T) {
			served := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "audio/mpeg")
				w.Write(mp3)
				w.(http.Flusher).Flush()
				if !leaves {
					panic(http.ErrAbortHandler)
				}
				select {
				case <-r.Context().Done():
				case <-served:
				case <-time.After(30 * time.Second):
				}
			}))
			t.Cleanup(up.Close)
			fresh(t)
			sideVendor(t, up.URL)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := httptest.NewRequestWithContext(ctx, "POST", "/v1/audio/speech", strings.NewReader(`{"model":"v/gpt-4o-mini-tts","input":"hi","voice":"alloy"}`))
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			var w http.ResponseWriter = rec
			if leaves {
				w = &cancelOnWrite{ResponseRecorder: rec, cancel: cancel}
			}
			s := New()
			s.Handler().ServeHTTP(w, r)
			close(served)
			if gjson.Valid(rec.Body.String()) || strings.Contains(rec.Body.String(), `"error"`) {
				t.Errorf("an error was written after the audio: %.200q", rec.Body)
			}
			if leaves {
				leftCall(t, s, true, true)
				return
			}
			c := s.Recent()[0]
			if c.Canceled || !strings.HasPrefix(c.Error, "the answer was cut off") {
				t.Errorf("recorded %d %q canceled %v, want the vendor's cut", c.Status, c.Error, c.Canceled)
			}
		})
	}
}
