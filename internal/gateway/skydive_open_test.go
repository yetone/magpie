package gateway

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/webrtc/v4"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	skybridge "github.com/yetone/magpie/internal/skydive/bridge"
	skyrelay "github.com/yetone/magpie/internal/skydive/relay"
)

const skydiveSecret = "sk-ant-api03-Ab3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3xAb3x"

// skydiveEnd is one end of a session: the client, or ChatGPT.
type skydiveEnd struct {
	pc   *webrtc.PeerConnection
	ch   *webrtc.DataChannel
	open chan *webrtc.DataChannel
	got  chan string
}

func skydivePeer(t *testing.T) *skydiveEnd {
	t.Helper()
	var se webrtc.SettingEngine
	se.SetIncludeLoopbackCandidate(true)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	se.LoggerFactory = quiet
	var me webrtc.MediaEngine
	if err := me.RegisterDefaultCodecs(); err != nil {
		t.Fatal(err)
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se), webrtc.WithMediaEngine(&me)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return &skydiveEnd{pc: pc, open: make(chan *webrtc.DataChannel, 1), got: make(chan string, 100)}
}

func (e *skydiveEnd) has(d *webrtc.DataChannel) {
	d.OnMessage(func(m webrtc.DataChannelMessage) { e.got <- string(m.Data) })
	d.OnOpen(func() { e.open <- d })
}

// says is e's own description, once it has its addresses.
func (e *skydiveEnd) says(d webrtc.SessionDescription, err error) (string, error) {
	if err != nil {
		return "", err
	}
	all := webrtc.GatheringCompletePromise(e.pc)
	if err := e.pc.SetLocalDescription(d); err != nil {
		return "", err
	}
	<-all
	return e.pc.LocalDescription().SDP, nil
}

func (e *skydiveEnd) send(t *testing.T, msg string) {
	t.Helper()
	if err := e.ch.SendText(msg); err != nil {
		t.Fatal(err)
	}
}

func (e *skydiveEnd) hears(t *testing.T) string {
	t.Helper()
	select {
	case m := <-e.got:
		return m
	case <-time.After(20 * time.Second):
		t.Fatal("nothing came")
		return ""
	}
}

// skydiveOffered is a client's end and its offer, with context as what the
// user wrote for the session.
func skydiveOffered(t *testing.T, context string) (*skydiveEnd, string) {
	t.Helper()
	c := skydivePeer(t)
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264}, "screen", "screen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.pc.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	d, err := c.pc.CreateDataChannel("skydive_v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.has(d)
	sdp, err := c.says(c.pc.CreateOffer(nil))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := json.Marshal(sdp)
	w, _ := json.Marshal(context)
	return c, `{ "session": {"type":"skydive", "model":"sd-fast", "context":` + string(w) + `, "computer":{"platform":"macos"}},  "transport":{"type":"webrtc","sdp":` + string(s) + `}, "extra":[1.50] }`
}

// skydiveChatGPT stands in for ChatGPT, which joins each session it is
// offered: seen is what it was asked with.
func skydiveChatGPT(t *testing.T, refuse func(acct string) bool) (far *skydiveEnd, seen func() []skydiveSeen) {
	t.Helper()
	far = skydiveTheirs(t)
	return far, skydiveChatGPTs(t, refuse, func() *skydiveEnd { return far })
}

// skydiveTheirs is ChatGPT's end of one session.
func skydiveTheirs(t *testing.T) *skydiveEnd {
	far := skydivePeer(t)
	far.pc.OnDataChannel(func(d *webrtc.DataChannel) { far.has(d) })
	return far
}

// skydiveChatGPTs is skydiveChatGPT with an end for each session: next gives
// the one that joins.
func skydiveChatGPTs(t *testing.T, refuse func(acct string) bool, next func() *skydiveEnd) (seen func() []skydiveSeen) {
	t.Helper()
	seen = skydiveUp(t, func(acct string) (int, string) {
		if refuse != nil && refuse(acct) {
			return http.StatusTooManyRequests, `{"error":{"message":"no more today"}}`
		}
		all, far := seen(), next()
		offer := gjson.Get(all[len(all)-1].body, "transport.sdp").String()
		if err := far.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
			return http.StatusBadRequest, `{"error":{"message":"` + err.Error() + `"}}`
		}
		sdp, err := far.says(far.pc.CreateAnswer(nil))
		if err != nil {
			t.Error(err)
		}
		s, _ := json.Marshal(sdp)
		told := gjson.Get(all[len(all)-1].body, "session.context").Raw
		return http.StatusCreated, `{"session":{"id":"sess_1","context":` + told + `},"transport":{"type":"webrtc","sdp":` + string(s) + `}}`
	})
	return seen
}

func skydivePost(s *Server, body string, set func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/realtime/sd", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50123"
	if set != nil {
		set(r)
	}
	w := httptest.NewRecorder()
	// a request's context ends as it is answered, and its session goes on
	ctx, end := context.WithCancel(r.Context())
	s.Handler().ServeHTTP(w, r.WithContext(ctx))
	end()
	return w
}

// skydiveJoin has client open the session w answers, and gives both ends
// their channel.
func skydiveJoin(t *testing.T, client, far *skydiveEnd, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	sdp := gjson.Get(w.Body.String(), "transport.sdp").String()
	if err := client.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []*skydiveEnd{client, far} {
		select {
		case e.ch = <-e.open:
		case <-time.After(20 * time.Second):
			t.Fatal("the session never opened")
		}
	}
}

func skydiveServer(t *testing.T) *Server {
	t.Helper()
	codexSignedIn(t)
	skydiveOn(t)
	s := New()
	skydiveBegan = append(skydiveBegan, s.skydives.end)
	t.Cleanup(skydiveOver)
	return s
}

// skydiveBegan end the sessions of each gateway skydiveServer gave.
var skydiveBegan []func()

// skydiveOver returns once no session is left. One asks again and again
// whether it may go on, so a test puts what it asks by back only after this:
// a stand-in for ChatGPT begun after the gateway is cleaned up before it.
func skydiveOver() {
	for _, end := range skydiveBegan {
		end()
	}
	skydiveBegan = nil
}

// skydiveRead are the sessions s reads now.
func skydiveRead(s *Server) (on []*skydiveTry) {
	s.skydives.mu.Lock()
	defer s.skydives.mu.Unlock()
	for c := range s.skydives.on {
		if t, ok := c.(*skydiveTry); ok {
			on = append(on, t)
		}
	}
	return on
}

// skydiveTold waits until the session's reply, as the pages show it, has
// want.
func skydiveTold(t *testing.T, s *Server, route int64, want string) Call {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		c, ok := s.RouteCall(route)
		if ok && strings.Contains(c.ResponseBody, want) {
			return c
		}
		if time.Now().After(end) {
			t.Fatalf("the reply never had %q: %v %q", want, ok, c.ResponseBody)
		}
	}
}

// A session is the gateway's own on both sides: ChatGPT is offered the
// gateway's end and the client answered with it, everything else as each
// wrote it, and what is said goes both ways as it was written. The
// gateway keeps it as the call's reply as it goes on.
func TestSkydiveRead(t *testing.T) {
	s := skydiveServer(t)
	far, seen := skydiveChatGPT(t, nil)
	client, offer := skydiveOffered(t, "be brief "+skydiveSecret)
	// it keeps the session's memory itself
	offer = strings.Replace(offer, `{"platform":"macos"}`, `{"platform":"macos"}, "history":{"id":"h", "number":4}`, 1)
	w := skydivePost(s, offer, nil)
	skydiveJoin(t, client, far, w)

	on := skydiveRead(s)
	if len(on) != 1 || on[0].r.Context().Err() != nil {
		t.Fatalf("%d sessions go on, or it ended with the request it was asked in", len(on))
	}

	asked := seen()[0].body
	theirs, ours := gjson.Get(offer, "transport.sdp"), gjson.Get(asked, "transport.sdp")
	print := func(sdp string) string {
		_, after, _ := strings.Cut(sdp, "a=fingerprint:")
		line, _, _ := strings.Cut(after, "\r\n")
		return line
	}
	if print(ours.Str) == "" || print(ours.Str) == print(theirs.Str) {
		t.Errorf("ChatGPT was offered the client's own end: %s", ours.Str)
	}
	if got := gjson.Get(w.Body.String(), "transport.sdp").Str; print(got) == "" || print(got) == print(far.pc.LocalDescription().SDP) {
		t.Errorf("the client was answered with ChatGPT's own end: %s", got)
	}
	flat := func(s string) string {
		b := gjson.Parse(s)
		return b.Get("session").Raw + b.Get("extra").Raw + b.Get("transport.type").Raw
	}
	if flat(asked) != flat(offer) {
		t.Errorf("ChatGPT was asked with %s", flat(asked))
	}

	typed := `{"type":"input.text.append", "text":"open the mail ` + skydiveSecret + `","submission_id":"1"}`
	client.send(t, typed)
	if got := far.hears(t); got != typed {
		t.Errorf("ChatGPT was told %s", got)
	}
	do := `{"type":"computer.commands","batch_seq":1,"updates":[{"op":"begin","command_id":"c0","command":{"type":"computer.click","x":9}},{"op":"ready","command_id":"c1","command":{"type":"computer.click","x":400,"y":300}},{"command_id":"c2","command":{"type":"computer.type","text":"hi \"you\""}}]}`
	far.send(t, do)
	if got := client.hears(t); got != do {
		t.Errorf("the client was told %s", got)
	}
	keep := `{"type":"memory.update", "update":{"update_id":"u","base_revision":0}}`
	far.send(t, keep)
	if got := client.hears(t); got != keep {
		t.Errorf("the client was told %s", got)
	}
	did := `{"type":"computer.command.results","results":[{"command_id":"c1","status":"succeeded","timestamp":1.5},{"command_id":"c2","status":"failed","timestamp":2,"code":"denied"}],"held_modifiers":[]}`
	client.send(t, did)
	if got := far.hears(t); got != did {
		t.Errorf("ChatGPT was told %s", got)
	}

	calls := s.Recent()
	if len(calls) != 1 || calls[0].Route == 0 || calls[0].Status != http.StatusCreated {
		t.Fatalf("%+v", calls)
	}
	c := skydiveTold(t, s, calls[0].Route, "not done (failed): denied")
	last := -1
	for _, line := range []string{"  typed: open the mail " + skydiveSecret + "\n", "  click x 400 y 300\n", `  type text "hi \"you\""` + "\n", "  not done"} {
		at := strings.Index(c.ResponseBody, line)
		if at <= last {
			t.Errorf("%q isn't where it belongs in\n%s", line, c.ResponseBody)
		}
		last = at
	}
	if strings.Contains(c.ResponseBody, "x 9") || strings.Contains(c.ResponseBody, "succeeded") {
		t.Errorf("a command still being written, or one done, is noted:\n%s", c.ResponseBody)
	}
	if c.RequestBody != gjson.Get(offer, "session").Raw {
		t.Errorf("the request is kept as %s", c.RequestBody)
	}
	if byID, ok := s.RecentCall(c.ID); !ok || byID.ResponseBody != c.ResponseBody {
		t.Errorf("by its number: %v %q", ok, byID.ResponseBody)
	}

	client.pc.Close()
	skydiveEnds(t, s, 0)
	skydiveTold(t, s, c.Route, "ended: the client left")

	if on[0].r.Context().Err() == nil {
		t.Error("its context goes on after it")
	}

	// Show request content off: nothing is kept
	s.forgetRequestText()
	if text, _ := on[0].notes.Text(); text != "" {
		t.Errorf("its notes are still held: %q", text)
	}
	if c, _ := s.RouteCall(c.Route); c.ResponseBody != "" || c.RequestBody != "" {
		t.Errorf("still kept: %q %q", c.RequestBody, c.ResponseBody)
	}
}

// With masking on, ChatGPT has none of the user's secrets: not in what was
// written for the session, nor in what is typed as it goes on. What it
// says has them back. A message that can't be masked goes nowhere, and the
// client is told why.
func TestSkydiveMasked(t *testing.T) {
	s := skydiveServer(t)
	if err := settings.Save(settings.Settings{Redact: true, Skydive: true}); err != nil {
		t.Fatal(err)
	}
	far, seen := skydiveChatGPT(t, nil)
	client, offer := skydiveOffered(t, "my key is "+skydiveSecret)
	// what is beside the session and the description goes to ChatGPT too
	for old, with := range map[string]string{
		`"extra":[1.50]`:  `"extra":[1.50], "note":{"said":["` + skydiveSecret + ` here"]}`,
		`"type":"webrtc"`: `"type":"webrtc","hint":"` + skydiveSecret + `"`,
		// an object in the session, as well as its string
		`"computer":{`: `"about":{"notes":["` + skydiveSecret + ` too"]}, "computer":{`,
	} {
		if strings.Count(offer, old) != 1 {
			t.Fatalf("the offer has no %s", old)
		}
		offer = strings.Replace(offer, old, with, 1)
	}
	w := skydivePost(s, offer, nil)
	skydiveJoin(t, client, far, w)
	whole := gjson.Parse(seen()[0].body)
	if note := whole.Get("note.said.0").Str; strings.Contains(whole.Raw, skydiveSecret) || !strings.HasSuffix(note, " here") || whole.Get("transport.hint").Str == "" {
		t.Errorf("ChatGPT was asked with the note %q and the hint %s", note, whole.Get("transport.hint").Raw)
	}
	if whole.Get("extra").Raw != "[1.50]" || whole.Get("transport.type").Str != "webrtc" || !strings.HasPrefix(whole.Get("transport.sdp").Str, "v=0") {
		t.Errorf("masking changed what has nothing in it: %s", whole.Get("extra").Raw)
	}
	asked := whole.Get("session")
	if about := asked.Get("about.notes.0").Str; !strings.HasSuffix(about, " too") {
		t.Errorf("ChatGPT was asked with the notes %q", about)
	}
	if c := gjson.Get(w.Body.String(), "session.context").Str; c != "my key is "+skydiveSecret {
		t.Errorf("the client was answered with %q", c)
	}
	if c := asked.Get("context").Str; strings.Contains(c, skydiveSecret) || !strings.HasPrefix(c, "my key is ") || c == "my key is " {
		t.Errorf("ChatGPT was asked with %s", asked.Raw)
	}
	if asked.Get("model").Str != "sd-fast" || asked.Get("computer").Raw != `{"platform":"macos"}` {
		t.Errorf("masking changed %s", asked.Raw)
	}

	client.send(t, `{"type":"input.text.append","submission_id":"1","text":"use `+skydiveSecret+` there"}`)
	got := far.hears(t)
	text := gjson.Get(got, "text").Str
	if strings.Contains(got, skydiveSecret) || !strings.HasPrefix(text, "use ") || !strings.HasSuffix(text, " there") || gjson.Get(got, "submission_id").Str != "1" {
		t.Fatalf("ChatGPT was told %s", got)
	}
	holder := strings.TrimSuffix(strings.TrimPrefix(text, "use "), " there")
	far.send(t, `{"type":"computer.commands","updates":[{"command_id":"c1","command":{"type":"computer.type","text":"`+holder+`"}}]}`)
	if got := client.hears(t); gjson.Get(got, "updates.0.command.text").Str != skydiveSecret {
		t.Errorf("the client was told to type %s", got)
	}
	// a message no one knows is masked as well
	client.send(t, `{"type":"input.other","note":"`+skydiveSecret+`"}`)
	if got := far.hears(t); strings.Contains(got, skydiveSecret) || !strings.Contains(got, "input.other") {
		t.Errorf("ChatGPT was told %s", got)
	}

	// nor is one of its fields a setting, called as a request's are
	client.send(t, `{"type":"input.text.append","text":{"value":"`+skydiveSecret+`"},"reasoning":{"why":"`+skydiveSecret+`"}}`)
	if got := far.hears(t); strings.Contains(got, skydiveSecret) || gjson.Get(got, "text.value").Str == "" || gjson.Get(got, "reasoning.why").Str == "" {
		t.Errorf("ChatGPT was told %s", got)
	}

	client.send(t, "not JSON "+skydiveSecret)
	if got := client.hears(t); gjson.Get(got, "type").Str != "error" || gjson.Get(got, "error.code").Str != "held_back" || gjson.Get(got, "error.message").Str == "" {
		t.Errorf("the client was told %s", got)
	}
	did := `{"type":"computer.command.results","results":[{"command_id":"c1","status":"succeeded","timestamp":1.5}],"held_modifiers":["shift"]}`
	client.send(t, did)
	if got := far.hears(t); got != did { // and not the one held back
		t.Errorf("ChatGPT was told %s", got)
	}

	route := s.Recent()[0].Route
	c := skydiveTold(t, s, route, "held back")
	if strings.Contains(c.ResponseBody, skydiveSecret) || strings.Contains(c.RequestBody, skydiveSecret) || !strings.Contains(c.ResponseBody, "typed: use "+holder) {
		t.Errorf("kept as\n%s\n%s", c.RequestBody, c.ResponseBody)
	}
	n := 0
	recs, _ := maskrec.List(0, 50, maskrec.Filter{})
	for _, r := range recs {
		if r.What == "skydive" && r.Route == route && r.N > 0 {
			n++
		}
	}
	if n != 6 { // the session, the hint, the note and three messages
		t.Errorf("%d records of what was masked, want 6", n)
	}
}

// What can't be masked isn't sent: with masking on, a session the gateway
// can't read is refused, and ChatGPT not asked, as is one with no masker
// to be had. With masking off such a session goes on, sealed.
func TestSkydiveCantBeRead(t *testing.T) {
	s := skydiveServer(t)
	seen := skydiveUp(t, nil)
	_, offer := skydiveOffered(t, "")
	tunnel := func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.5") }
	mapped := func(r *http.Request) {
		r.RemoteAddr, r.Host = "192.0.2.9:5000", "192.0.2.1:3425"
		*r = *r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.TCPAddr{IP: net.IPv4(172, 17, 0, 2), Port: 3425})))
	}
	for _, mask := range []bool{false, true} {
		if err := settings.Save(settings.Settings{Redact: mask, Skydive: true}); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct {
			body string
			set  func(*http.Request)
		}{"an offer it doesn't know": {skydiveAsk, nil}, "a tunnel": {offer, tunnel}} {
			before := len(seen())
			w := skydivePost(s, c.body, c.set)
			if mask {
				if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "mask") || len(seen()) != before {
					t.Errorf("%s, masked: %d %s, asked %d times", name, w.Code, w.Body, len(seen())-before)
				}
				continue
			}
			if got := seen(); w.Code != http.StatusCreated || len(got) != before+1 || got[before].body != c.body {
				t.Errorf("%s: %d %s", name, w.Code, w.Body)
			}
		}
	}
	r := httptest.NewRequest("POST", "/realtime/sd", nil)
	mapped(r)
	p, _, _ := provider.Resolve("codex/sd-fast")
	if _, err := s.skydives.begin(r, nil, candidate{p: p, model: "sd-fast"}, []byte(offer)); err == nil || !strings.Contains(err.Error(), "published port") {
		t.Errorf("a mapped port, masked: %v", err)
	}

	withoutMasker(t)
	if w := skydivePost(s, offer, nil); w.Code != http.StatusServiceUnavailable {
		t.Errorf("no masker: %d %s", w.Code, w.Body)
	}
	if n := len(seen()); n != 2 {
		t.Errorf("ChatGPT was asked %d times, want 2", n)
	}
	skydiveEnds(t, s, 0)
}

// An account that refuses the session lets go of the end made for it, and
// the next is offered one of its own.
func TestSkydiveReadOnTheNextAccount(t *testing.T) {
	s := skydiveServer(t)
	skydivePlans(t, "plus", "plus")
	skydiveOn(t)
	first := ""
	var refused []*skydiveTry
	far, seen := skydiveChatGPT(t, func(acct string) bool {
		if first == "" {
			first, refused = acct, skydiveRead(s)
		}
		return acct == first
	})
	client, offer := skydiveOffered(t, "")
	skydiveJoin(t, client, far, skydivePost(s, offer, nil))
	got := seen()
	if len(got) != 2 || gjson.Get(got[0].body, "transport.sdp").Str == gjson.Get(got[1].body, "transport.sdp").Str {
		t.Fatalf("asked %d times, or with one offer", len(got))
	}
	skydiveEnds(t, s, 1)
	if len(refused) != 1 || refused[0].r.Context().Err() == nil {
		t.Errorf("%d ends made for the account that refused, or one still open", len(refused))
	}
}

// Another computer whose packets never come is answered the sealed way the
// next time, with OpenAI's own addresses in it, but not when what it types
// is to be masked. One whose packets come is read again.
func TestSkydiveOutOfReach(t *testing.T) {
	s := skydiveServer(t)
	was := skydiveNoShow
	skydiveNoShow = 20 * time.Millisecond
	t.Cleanup(func() { skydiveNoShow = was })
	far, _ := skydiveChatGPT(t, nil)
	_, offer := skydiveOffered(t, "")
	p, _, _ := provider.Resolve("codex/sd-fast")
	who := access.Identity{}
	try := func(remote string) *skydiveTry {
		t.Helper()
		r := httptest.NewRequest("POST", "/realtime/sd", nil)
		r.RemoteAddr = remote
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3425})))
		r = r.WithContext(access.WithIdentity(r.Context(), who))
		got, err := s.skydives.begin(r, nil, candidate{p: p, model: "sd-fast"}, []byte(offer))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(got.drop)
		return got
	}
	one := try("192.0.2.9:5000")
	if one.bridge == nil {
		t.Fatal("one elsewhere isn't read the first time")
	}
	if err := far.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: gjson.GetBytes(one.offer, "transport.sdp").Str}); err != nil {
		t.Fatal(err)
	}
	sdp, err := far.says(far.pc.CreateAnswer(nil))
	if err != nil {
		t.Fatal(err)
	}
	said, _ := json.Marshal(map[string]any{"transport": map[string]any{"type": "webrtc", "sdp": sdp}})
	if _, err := one.answer(said); err != nil {
		t.Fatal(err)
	}
	a := netip.MustParseAddr("192.0.2.9")
	for end := time.Now().Add(20 * time.Second); !s.skydives.isDeaf(a); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it is never taken to be out of reach")
		}
	}
	if try("192.0.2.9:5000").bridge != nil {
		t.Error("one out of reach is offered the gateway's own end again")
	}
	if try("192.0.2.10:5000").bridge == nil {
		t.Error("another is taken to be out of reach too")
	}
	// a session its packets came for, sealed or not, tells it is in reach
	sealed := try("192.0.2.9:5000")
	for name, end := range map[string]func(came bool){
		"read": func(came bool) { one.ended(false, skybridge.Stats{Client: came}) },
		"sealed": func(came bool) {
			s.skydives.carried(sealed.r, &sealed.c, false, skyrelay.Stats{Out: map[bool]int64{true: 9}[came]})
		},
	} {
		s.skydives.heard(a, false)
		if end(false); !s.skydives.isDeaf(a) {
			t.Errorf("%s: in reach, though nothing came", name)
		}
		if end(true); s.skydives.isDeaf(a) {
			t.Errorf("%s: still out of reach", name)
		}
	}
	s.skydives.heard(a, false)
	who = access.Identity{KeyID: "a", KeyName: "Team", SkydiveMinutes: 30}
	if try("192.0.2.9:5000").bridge == nil {
		t.Error("one whose time is to be counted goes uncounted")
	}
	who = access.Identity{}
	if err := settings.Save(settings.Settings{Redact: true, Skydive: true}); err != nil {
		t.Fatal(err)
	}
	if try("192.0.2.9:5000").bridge == nil {
		t.Error("one whose words are to be masked goes unread")
	}
}

func TestSkydiveMapped(t *testing.T) {
	for _, c := range []struct {
		remote, host, local string
		want                bool
	}{
		{"192.168.1.9:5000", "192.168.1.7:3425", "192.168.1.7:3425", false},
		{"192.168.1.9:5000", "my-mac.local:3425", "192.168.1.7:3425", false},
		{"192.168.1.9:5000", "192.168.1.7:3425", "172.17.0.2:3425", true},
		{"172.17.0.1:5000", "localhost:3425", "172.17.0.2:3425", true},
		{"172.17.0.1:5000", "127.0.0.1", "172.17.0.2:3425", true},
		{"[fd00::9]:5000", "[fd00::7]:3425", "[fd00::7]:3425", false},
		{"[fd00::9]:5000", "[fd00::7]", "[fd00::8]:3425", true},
		{"127.0.0.1:5000", "localhost:3425", "127.0.0.1:3425", false},
	} {
		r := httptest.NewRequest("POST", "/realtime/sd", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.local)))))
		at, ok := skydiveDoors(r)
		if !ok {
			t.Errorf("%+v: no way in", c)
		}
		if got := skydiveMapped(r, at); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// What passes unmasked is what came of a command and nothing else.
func TestSkydivePlain(t *testing.T) {
	const hand = `{"type":"computer.input.nack","event_id":"e1","held_modifiers":["shift"],"nack":"NACK user-input scope=keyboard since=1439.060483 latest=1441.120342\nNACK user-input scope=all since=1437.888064 latest=1438.020837"}`
	if !skydivePlain([]byte(hand)) {
		t.Error("the user's being at the computer is masked")
	}
	const ok = `{"type":"computer.command.results","event_id":"e1","results":[{"command_id":"c1","status":"succeeded","timestamp":1.5},{"command_id":"c2","status":"failed","timestamp":2,"code":"not_allowed"}],"held_modifiers":["shift"]}`
	if !skydivePlain([]byte(ok)) {
		t.Error("what came of a command is masked")
	}
	for _, c := range []string{
		`{"type":"input.text.append","text":"computer.command.results"}`,
		`{"type":"input.text.append","text":"x","about":"computer.command.results"}`,
		strings.Replace(ok, `"not_allowed"`, `"`+skydiveSecret+`"`, 1),
		strings.Replace(ok, `"not_allowed"`, `"a message, with words"`, 1),
		strings.Replace(ok, `"shift"`, `"John Smith"`, 1),
		strings.Replace(ok, `"failed"`, `"John Smith"`, 1),
		strings.Replace(ok, `computer.command.results`, `call John Smith`, 1),
		`{"type":"call John Smith","event_id":"computer.command.results"}`,
		strings.Replace(ok, `"code":`, `"note":`, 1),
		strings.Replace(ok, `"event_id"`, `"text"`, 1),
		ok + ` {"text":"more"}`,
		strings.TrimSuffix(ok, "}"),
		strings.Replace(hand, `scope=all`, `scope=John`, 1),
		strings.Replace(hand, `1438.020837"`, `1438.020837 call John Smith"`, 1),
		strings.Replace(hand, `"NACK user`, `"John Smith NACK user`, 1),
		strings.Replace(hand, `"shift"`, `"John Smith"`, 1),
		strings.Replace(hand, `"event_id"`, `"text"`, 1),
		strings.Replace(hand, `"computer.input.nack"`, `"input.text.append","text":"computer.input.nack"`, 1),
		`{"type":"input.text.append","text":"\"computer.input.nack\""}`,
		`{"type":"computer.input.nack","nack":""}`,
		hand + ` {"text":"more"}`,
	} {
		if skydivePlain([]byte(c)) {
			t.Errorf("goes unmasked: %s", c)
		}
	}
}

func TestSkydiveNotes(t *testing.T) {
	n := &skydiveNotes{start: time.Now(), keep: true}
	for _, m := range []string{
		`{"type":"session.created","session":{"id":"sess_1"}}`,
		`{"type":"computer.label.updated","label":"Opening Mail"}`,
		`{"type":"computer.commands","updates":[{"command_id":"a","command":{"type":"computer.drag","path":[{"x":1,"y":2}],"button":"left","ms":null}},{"op":"cancel","command_id":"b","command":{"type":"computer.click"}}]}`,
		`{"type":"computer.safety.finished","outcome":"blocked","explanation":"not\n this"}`,
		`{"type":"error","error":{"code":"limit_exceeded","message":"too much"}}`,
		`{"type":"session.closed","reason":"idle"}`,
		`not JSON`, `[]`, `{"type":7}`,
	} {
		n.down([]byte(m))
	}
	n.up([]byte(`{"type":"input.text.append","text":"` + strings.Repeat("é", skydiveNoteMost) + `"}`))
	n.up([]byte(`{"type":"session.close"}`))
	got, cut := n.Text()
	var lines []string
	for l := range strings.Lines(got) {
		_, l, _ = strings.Cut(strings.TrimSuffix(l, "\n"), "  ")
		lines = append(lines, l)
	}
	want := []string{"the session began: sess_1", "label: Opening Mail", `drag path [{"x":1,"y":2}] button "left"`, "safety check: blocked: not this",
		"ChatGPT's error: limit_exceeded too much", "ChatGPT closed the session: idle", "typed: " + strings.Repeat("é", skydiveNoteMost/2) + "…", "the client closed the session"}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") || cut {
		t.Errorf("cut %v, noted\n%s\nwant\n%s", cut, strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if got := n.done(); got != "1 messages typed, 1 commands (1 drag)" {
		t.Error(got)
	}

	// no more than a call's body may hold, and none once told to forget
	for range callBodyLimit / skydiveNoteMost * 2 {
		n.say(strings.Repeat("x", skydiveNoteMost))
	}
	if got, cut := n.Text(); len(got) > callBodyLimit || !cut {
		t.Errorf("%d bytes kept, cut %v", len(got), cut)
	}
	n.forget()
	n.down([]byte(`{"type":"session.closed"}`))
	n.down([]byte(`{"type":"computer.commands","updates":[{"command":{"type":"computer.click"}}]}`))
	if got, cut := n.Text(); got != "" || cut || !strings.Contains(n.done(), "2 commands") {
		t.Errorf("kept %q, %v, %s", got, cut, n.done())
	}
}
