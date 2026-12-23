package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// voiceTestCall is the id of the one voice call voiceUp has.
const voiceTestCall = "rtc_u1_SecretCall42"

// voiceUp is api.openai.com as Codex joins a voice call there
// (codex-rs/codex-api/src/endpoint/realtime_websocket/methods.rs): V3 at
// /v1/live/<id>, V1 and V2 at /v1/realtime?intent=…&call_id=<id>. A call
// it doesn't have, or a sign-in it doesn't know, is answered 404, naming
// both, as the worst a vendor could say. On the session it says
// session.created, hands Codex something to do, and echoes what it's sent.
type voiceUp struct {
	mu     sync.Mutex
	known  []string // the Authorizations that made the call
	asked  []*http.Request
	frames []string
	closed chan websocket.StatusCode
	call   *websocket.Conn // the newest, for a test to speak or hang up on
}

func (u *voiceUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	u.asked = append(u.asked, r.Clone(context.Background()))
	known := false
	for _, k := range u.known {
		known = known || r.Header.Get("Authorization") == k
	}
	u.mu.Unlock()
	id := r.URL.Query().Get("call_id")
	if v, ok := strings.CutPrefix(r.URL.Path, "/v1/live/"); ok {
		id = v
	} else if r.URL.Path != "/v1/realtime" {
		id = ""
	}
	if !known || id != voiceTestCall {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": "no call " + id + " for " + r.Header.Get("Authorization")}})
		w.Write(b)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	u.mu.Lock()
	u.call = c
	u.mu.Unlock()
	ctx := context.Background()
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_1"}}`))
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"delegation.created","item":{"id":"item_1","type":"delegation","content":[{"type":"input_text","text":"run the tests"}]}}`))
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			u.closed <- websocket.CloseStatus(err)
			return
		}
		u.mu.Lock()
		u.frames = append(u.frames, string(b))
		u.mu.Unlock()
		if gjson.GetBytes(b, "type").String() == "session.close" {
			c.Close(websocket.StatusNormalClosure, "call "+voiceTestCall+" over")
			u.closed <- websocket.StatusNormalClosure
			return
		}
		c.Write(ctx, typ, []byte(`{"type":"echo","got":`+string(b)+`}`))
	}
}

func (u *voiceUp) conn() *websocket.Conn {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.call
}

func (u *voiceUp) asks() []*http.Request {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]*http.Request(nil), u.asked...)
}

// voiceServe is magpie with Codex signed in to ChatGPT (acct-1) on this
// computer, and OpenAI holding the call that sign-in made.
func voiceServe(t *testing.T) (*voiceUp, *Server, *httptest.Server) { return voiceServeOn(t, nil) }

// voiceServeOn is voiceServe with its clients' connections on held, when
// there is one.
func voiceServeOn(t *testing.T, held *heldEnd) (*voiceUp, *Server, *httptest.Server) {
	t.Helper()
	codexSignedIn(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	budget.Forget()
	// package agent lists the agents (usage.Agents), and isn't linked here
	agents := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "codex", Names: []string{"codex"}, UA: []string{"codex"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = agents })
	u := &voiceUp{known: []string{voiceSignIn(t)}, closed: make(chan websocket.StatusCode, 16)}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	was := codexAPIBase
	codexAPIBase = up.URL + "/v1"
	t.Cleanup(func() { codexAPIBase = was })
	s, ts := sockServerOn(t, held)
	t.Cleanup(func() {
		s.realtimes.end()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.realtimes.wait(ctx)
	})
	return u, s, ts
}

// voiceSignIn is the Authorization of the sign-in Codex keeps here.
func voiceSignIn(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".codex", "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + gjson.GetBytes(b, "tokens.access_token").String()
}

// voiceHeaders are Codex's, joining a call on the provider magpie writes
// it: magpie's token, and the header that names magpie.
func voiceHeaders(auth string) http.Header {
	h := http.Header{
		"User-Agent":                   {"codex_cli_rs/0.179.0 (Windows 10.0.26100; x86_64) Codex Desktop"},
		"Originator":                   {"Codex Desktop"},
		"Openai-Alpha":                 {"quicksilver=v2"},
		"X-Session-Id":                 {"thread-1"},
		"Voice-Session-Id":             {"voice-1"},
		"X-Openai-Actor-Authorization": {"magpie"},
	}
	if auth != "" {
		h.Set("Authorization", auth)
	}
	return h
}

func voiceEnded(t *testing.T, u *voiceUp) websocket.StatusCode {
	t.Helper()
	select {
	case st := <-u.closed:
		return st
	case <-time.After(30 * time.Second):
		t.Fatal("OpenAI's side never ended")
		return 0
	}
}

// voiceUntold fails when a call's id or a sign-in is in the log, a record
// of the call, the usage ledger or what else was kept or said.
func voiceUntold(t *testing.T, s *Server, logs *syncLog, said ...string) {
	t.Helper()
	recent, err := json.Marshal(s.Recent())
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{"the log": logs.String(), "the requests": string(recent), "what was said": strings.Join(said, "\n")}
	filepath.Walk(filepath.Dir(provider.Path()), func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() && filepath.Base(p) != "logins.json" {
			b, _ := os.ReadFile(p)
			kept[p] = string(b)
		}
		return nil
	})
	for _, secret := range []string{voiceTestCall, "rtc_gone", strings.TrimPrefix(voiceSignIn(t), "Bearer ")} {
		for where, v := range kept {
			if strings.Contains(v, secret) {
				t.Errorf("%s holds %s: %s", where, secret, v)
			}
		}
	}
}

// Codex joins the voice call it is having through magpie (xiax0603 on X,
// #4417: "realtime websocket handshake failed", 404): magpie's key gives
// way to the sign-in that made the call, on the path of each protocol,
// with Codex's own headers and query, and frames go both ways as they are.
func TestCodexVoiceJoinsTheCall(t *testing.T) {
	for _, tc := range []struct{ name, path, up, query string }{
		{"V3", "/v1/live/" + voiceTestCall, "/v1/live/" + voiceTestCall, ""},
		{"V1", "/v1/realtime?intent=quicksilver&call_id=" + voiceTestCall, "/v1/realtime", "call_id=" + voiceTestCall + "&intent=quicksilver"},
		{"with the agent's name", "/agent/codex/v1/live/" + voiceTestCall, "/v1/live/" + voiceTestCall, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, s, ts := voiceServe(t)
			logs := keepLog(t)
			c, resp, err := rtDial(t, ts, tc.path, voiceHeaders("Bearer "+Token))
			if err != nil {
				t.Fatalf("%v %v", err, resp)
			}
			got := u.asks()[0]
			if got.URL.Path != tc.up || got.URL.RawQuery != tc.query {
				t.Errorf("asked %s, want %s?%s", got.URL, tc.up, tc.query)
			}
			for k, want := range map[string]string{
				"Authorization": voiceSignIn(t), "Chatgpt-Account-Id": "acct-1", "Openai-Alpha": "quicksilver=v2",
				"X-Session-Id": "thread-1", "Voice-Session-Id": "voice-1", "Originator": "Codex Desktop",
				"User-Agent": voiceHeaders("").Get("User-Agent"), "X-Openai-Actor-Authorization": "",
			} {
				if v := got.Header.Get(k); v != want {
					t.Errorf("%s went as %q, want %q", k, v, want)
				}
			}
			for _, want := range []string{"session.created", "delegation.created"} {
				if _, b := rtRead(t, c); gjson.Get(b, "type").String() != want {
					t.Fatalf("got %s, want %s", b, want)
				}
			}
			for _, f := range []string{
				`{"type":"delegation.context.append","delegation_item_id":"item_1","channel":"final","content":[{"type":"input_text","text":"all green"}]}`,
				`{"type":"input_audio.append","audio":"AAAA"}`,
			} {
				rtSend(t, c, websocket.MessageText, f)
				if _, b := rtRead(t, c); gjson.Get(b, "got").Raw != f {
					t.Fatalf("sent %s, OpenAI had %s", f, b)
				}
			}
			rtSend(t, c, websocket.MessageText, `{"type":"session.close"}`)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
				t.Fatalf("the session ended %v", err)
			}
			voiceEnded(t, u)
			voiceRecorded(t, s, http.StatusOK)
			voiceUntold(t, s, logs)
		})
	}
}

// voiceRecorded waits for the one session's record.
func voiceRecorded(t *testing.T, s *Server, status int) Call {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if calls := s.Recent(); len(calls) > 0 {
			if c := calls[0]; c.Status != status || c.Agent != "codex" {
				t.Fatalf("recorded %d by %q (%s), want %d by codex", c.Status, c.Agent, c.Error, status)
			}
			return calls[0]
		}
		if time.Now().After(end) {
			t.Fatal("the session was never recorded")
		}
	}
}

// A thread begun on Codex's built-in provider sends Codex's own sign-in,
// which goes on as it came. While a key is asked on this computer it
// passes on the local key in the address magpie writes, and without it is
// refused as any other request is.
func TestCodexVoiceOwnSignInAndLocalKey(t *testing.T) {
	u, s, ts := voiceServe(t)
	logs := keepLog(t)
	const own = "Bearer eyJhbGciOiJub25lIn0.eyJhIjoxfQ.sig"
	u.known = append(u.known, own)
	setKeyHere(t, true)
	h := voiceHeaders(own)
	h.Set("Chatgpt-Account-Id", "acct-own")
	_, resp, err := rtDial(t, ts, "/v1/live/"+voiceTestCall, h)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without the local key: %v %v", err, resp)
	}
	if n := len(u.asks()); n != 0 {
		t.Fatalf("OpenAI was asked %d times without the local key", n)
	}
	c, resp, err := rtDial(t, ts, "/"+LocalKey()+"/v1/live/"+voiceTestCall, h)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	got := u.asks()[0]
	if got.Header.Get("Authorization") != own || got.Header.Get("Chatgpt-Account-Id") != "acct-own" {
		t.Errorf("Codex's own sign-in went as %q for %q", got.Header.Get("Authorization"), got.Header.Get("Chatgpt-Account-Id"))
	}
	if strings.Contains(got.URL.String(), localKeyPrefix) {
		t.Errorf("the local key went on: %s", got.URL)
	}
	c.Close(websocket.StatusNormalClosure, "")
	voiceEnded(t, u)
	voiceRecorded(t, s, http.StatusOK)
	voiceUntold(t, s, logs)
	if strings.Contains(logs.String(), own) {
		t.Error("the log holds the sign-in")
	}
}

// With a key asked here Codex on magpie as its provider sends the local
// key twice, first in the path and as its bearer: the call is joined on
// Codex's sign-in, and neither copy goes on.
func TestCodexVoiceLocalKeyAsBearerToo(t *testing.T) {
	u, s, ts := voiceServe(t)
	logs := keepLog(t)
	want := voiceSignIn(t)
	setKeyHere(t, true)
	c, resp, err := rtDial(t, ts, "/"+LocalKey()+"/v1/live/"+voiceTestCall, voiceHeaders("Bearer "+LocalKey()))
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	got := u.asks()[0]
	if a := got.Header.Get("Authorization"); a != want {
		t.Errorf("joined with %q, want Codex's sign-in", a)
	}
	for k, v := range got.Header {
		if strings.Contains(strings.Join(v, " "), localKeyPrefix) {
			t.Errorf("the local key went on in %s", k)
		}
	}
	if strings.Contains(got.URL.String(), localKeyPrefix) {
		t.Errorf("the local key went on: %s", got.URL)
	}
	c.Close(websocket.StatusNormalClosure, "")
	voiceEnded(t, u)
	voiceRecorded(t, s, http.StatusOK)
	voiceUntold(t, s, logs)
}

// A key of magpie's is never sent on, whatever its form and one no longer
// on included; Codex's own token, in each form it has, is.
func TestCodexVoiceKeysStayHere(t *testing.T) {
	fresh(t)
	_, secrets := newCaller(t, "Laptop")
	for auth, own := range map[string]bool{
		"": false, "Bearer": false, "Bearer " + Token: false, "Bearer " + Token + "-codex": false,
		"Bearer " + secrets[0]: false, "Bearer sk-magpie-gone": false, "Bearer my-own-old-key": false,
		"Bearer sk-proj-abc": true, "Bearer at-abc": true, "bearer eyJh.eyJi.c": true, "AgentAssertion abc": true,
	} {
		if got := ownOpenAISignIn(auth); got != own {
			t.Errorf("%q taken for OpenAI's: %v, want %v", auth, got, own)
		}
	}
}

// What holds a request holds joining a call, before OpenAI is asked: a
// web page elsewhere, a sandboxed frame, a rebound name, another
// computer, with a key and without, a client that isn't Codex, a key held
// to models or to a limit, no Codex sign-in, no call, a call that isn't
// one, and no Upgrade. None of it is logged or recorded with the call's id.
func TestCodexVoiceGuards(t *testing.T) {
	u, s, ts := voiceServe(t)
	logs := keepLog(t)
	keys, secrets := newCaller(t, "Laptop", "Held", "Capped")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"oa/*"}}); err != nil {
		t.Fatal(err)
	}
	setLimit(t, keys[2].ID, &access.Limit{Period: "day", Tokens: 100000})
	const live = "/v1/live/" + voiceTestCall
	const v1 = "/v1/realtime?intent=quicksilver&call_id=" + voiceTestCall
	var said []string
	refused := func(what, path string, h http.Header, want int) {
		t.Helper()
		_, resp, err := rtDial(t, ts, path, h)
		if err == nil {
			t.Errorf("%s joined the call", what)
			return
		}
		if resp == nil || resp.StatusCode != want {
			t.Errorf("%s: %v %v, want %d", what, err, resp, want)
			return
		}
		b, _ := io.ReadAll(resp.Body)
		said = append(said, string(b))
	}
	with := func(kv ...string) http.Header {
		h := voiceHeaders("Bearer " + Token)
		for i := 0; i+1 < len(kv); i += 2 {
			h.Set(kv[i], kv[i+1])
		}
		return h
	}
	for _, path := range []string{live, v1} {
		// (the last is a page on this computer, which corsGuard lets by)
		for _, origin := range []string{"https://evil.example", "null", "http://evil.localhost:3425", "http://localhost:5173"} {
			refused("Origin "+origin, path, with("Origin", origin), http.StatusForbidden)
		}
		refused("a rebound page", path, with("X-Test-Host", "rebind.attacker.example:3425", "Sec-Fetch-Site", "same-origin"), http.StatusForbidden)
		refused("another computer without a key", path, with("X-Test-Remote", "192.168.1.9:5000", "Authorization", ""), http.StatusUnauthorized)
		refused("another computer with a key", path, with("X-Test-Remote", "192.168.1.9:5000", "Authorization", "Bearer "+secrets[0]), http.StatusForbidden)
		refused("a client that isn't Codex", path, http.Header{"User-Agent": {"curl/8.7"}, "Authorization": {"Bearer " + Token}}, http.StatusForbidden)
		refused("a key held to models", path, with("Authorization", "Bearer "+secrets[1]), http.StatusForbidden)
		refused("a key with a limit", path, with("Authorization", "Bearer "+secrets[2]), http.StatusForbidden)
	}
	refused("no call", "/v1/live", with(), http.StatusBadRequest)
	refused("an empty call", "/v1/live/", with(), http.StatusBadRequest)
	refused("a call that isn't one", "/v1/live/..%2F..%2Fmodels", with(), http.StatusBadRequest)
	refused("a call id past any real one", "/v1/live/"+strings.Repeat("a", 257), with(), http.StatusBadRequest)
	refused("a call of two parts", live+"/more", with(), http.StatusBadRequest)
	refused("an empty call_id", "/v1/realtime?call_id=", with(), http.StatusBadRequest)
	for _, path := range []string{live, v1} {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Header = with()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		said = append(said, string(b))
		if res.StatusCode != http.StatusUpgradeRequired {
			t.Errorf("a plain GET: %d %s", res.StatusCode, b)
		}
	}
	was := voiceSignIn(t)
	signIn := filepath.Join(os.Getenv("HOME"), ".codex", "auth.json")
	kept, _ := os.ReadFile(signIn)
	if err := os.Remove(signIn); err != nil {
		t.Fatal(err)
	}
	refused("Codex signed out", live, with(), http.StatusUnauthorized)
	if err := os.WriteFile(signIn, kept, 0o600); err != nil {
		t.Fatal(err)
	}
	if n := len(u.asks()); n != 0 {
		t.Fatalf("OpenAI was asked %d times", n)
	}
	voiceUntold(t, s, logs, said...)

	// an unheld key of this computer's joins, magpie's sign-in in its place
	c, resp, err := rtDial(t, ts, live, with("Authorization", "Bearer "+secrets[0]))
	if err != nil {
		t.Fatalf("an unheld key here: %v %v", err, resp)
	}
	if got := u.asks()[0].Header.Get("Authorization"); got != was {
		t.Errorf("went on %q", got)
	}
	c.Close(websocket.StatusNormalClosure, "")
	voiceEnded(t, u)
}

// OpenAI's refusal comes back with its status and message, for Codex to
// ask again on, less the call's id and the sign-in. Codex's account rests
// for none of it: it still serves a chat.
func TestCodexVoiceRefusalPassedOn(t *testing.T) {
	_, s, ts := voiceServe(t)
	logs := keepLog(t)
	var said []string
	for _, path := range []string{"/v1/live/rtc_gone", "/v1/realtime?intent=quicksilver&call_id=rtc_gone"} {
		_, resp, err := rtDial(t, ts, path, voiceHeaders("Bearer "+Token))
		if err == nil || resp == nil || resp.StatusCode != http.StatusNotFound {
			t.Fatalf("a call OpenAI doesn't have: %v %v", err, resp)
		}
		b, _ := io.ReadAll(resp.Body)
		said = append(said, string(b))
		if !strings.Contains(string(b), "no call <call id>") && !strings.Contains(string(b), `no call \u003ccall id\u003e`) {
			t.Errorf("OpenAI's message: %s", b)
		}
	}
	voiceRecorded(t, s, http.StatusNotFound)
	if r := rests(); len(r) != 0 {
		t.Errorf("resting %v", r)
	}
	voiceUntold(t, s, logs, said...)
}

// With secrets kept, what Codex says on the call goes out masked and comes
// back whole, unless Codex's own sign-in is set to go unmasked.
func TestCodexVoiceMasked(t *testing.T) {
	u, _, ts := voiceServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/live/"+voiceTestCall, voiceHeaders("Bearer "+Token))
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	rtRead(t, c)
	rtRead(t, c)
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	rtSend(t, c, websocket.MessageText, `{"type":"session.context.append","channel":"final","content":[{"type":"input_text","text":"key `+secret+`"}]}`)
	if _, b := rtRead(t, c); !strings.Contains(b, secret) {
		t.Errorf("the echo didn't get the value back: %s", b)
	}
	audio := `{"type":"input_audio.append","audio":"` + secret + `"}`
	rtSend(t, c, websocket.MessageText, audio)
	rtRead(t, c)
	u.mu.Lock()
	sent := append([]string(nil), u.frames...)
	u.mu.Unlock()
	if strings.Contains(sent[0], secret) || !strings.Contains(sent[0], "key ") {
		t.Errorf("OpenAI was sent %s", sent[0])
	}
	if sent[1] != audio {
		t.Errorf("audio went as %s", sent[1])
	}
	c.Close(websocket.StatusNormalClosure, "")
	voiceEnded(t, u)
}

// A voice call is a session to a key's one-at-a-time slot and its
// conversations, ends when its key is removed, and ends with magpie.
func TestCodexVoiceHeldAsASession(t *testing.T) {
	const live = "/v1/live/" + voiceTestCall
	ended := func(t *testing.T, c *websocket.Conn, want websocket.StatusCode) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for {
			if _, _, err := c.Read(ctx); err != nil {
				if st := websocket.CloseStatus(err); st != want {
					t.Fatalf("the session ended %v (%d), want %d", err, st, want)
				}
				return
			}
		}
	}
	t.Run("one at a time", func(t *testing.T) {
		u, _, ts := voiceServe(t)
		keys, secrets := newCaller(t, "One")
		if _, err := access.Update("concurrency-key", access.Change{Key: keys[0].ID, MaxConcurrency: 1}); err != nil {
			t.Fatal(err)
		}
		h := voiceHeaders("Bearer " + secrets[0])
		first, resp, err := rtDial(t, ts, live, h)
		if err != nil {
			t.Fatalf("%v %v", err, resp)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+live, &websocket.DialOptions{HTTPHeader: h})
		cancel()
		if err == nil || len(u.asks()) != 1 {
			t.Fatalf("a second session beside the first on a key allowed one: %v, OpenAI asked %d times", err, len(u.asks()))
		}
		first.Close(websocket.StatusNormalClosure, "")
		voiceEnded(t, u)
	})
	t.Run("its conversations", func(t *testing.T) {
		u, _, ts := voiceServe(t)
		sessionClockHeld(t)
		keys, secrets := newCaller(t, "Team")
		if _, err := access.Update("sessions-key", access.Change{Key: keys[0].ID, MaxSessions: 1}); err != nil {
			t.Fatal(err)
		}
		h := voiceHeaders("Bearer " + secrets[0])
		first, resp, err := rtDial(t, ts, live, h)
		if err != nil {
			t.Fatalf("%v %v", err, resp)
		}
		h.Set("X-Session-Id", "thread-2")
		_, resp, err = rtDial(t, ts, live, h)
		if err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("a second conversation on a key allowed one: %v %v", err, resp)
		}
		first.Close(websocket.StatusNormalClosure, "")
		voiceEnded(t, u)
	})
	t.Run("its key removed", func(t *testing.T) {
		was := realtimeKeyCheck
		realtimeKeyCheck = 20 * time.Millisecond
		t.Cleanup(func() { realtimeKeyCheck = was })
		u, _, ts := voiceServe(t)
		keys, secrets := newCaller(t, "Gone")
		c, resp, err := rtDial(t, ts, live, voiceHeaders("Bearer "+secrets[0]))
		if err != nil {
			t.Fatalf("%v %v", err, resp)
		}
		if _, err := access.Update("remove-key", access.Change{Key: keys[0].ID}); err != nil {
			t.Fatal(err)
		}
		ended(t, c, websocket.StatusPolicyViolation)
		voiceEnded(t, u)
	})
	t.Run("magpie ending", func(t *testing.T) {
		u, s, ts := voiceServe(t)
		c, resp, err := rtDial(t, ts, live, voiceHeaders("Bearer "+Token))
		if err != nil {
			t.Fatalf("%v %v", err, resp)
		}
		s.realtimes.end()
		ended(t, c, websocket.StatusGoingAway)
		voiceEnded(t, u)
		_, resp, err = rtDial(t, ts, live, voiceHeaders("Bearer "+Token))
		if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("joined while magpie ends: %v %v", err, resp)
		}
	})
}
