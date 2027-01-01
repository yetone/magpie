package gateway

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// duplexServe is rtServe with a key of Volcengine's speech console as a
// provider too, openspeech answered by the fake.
func duplexServe(t *testing.T) (*rtUp, *httptest.Server) {
	t.Helper()
	u, s, ts := rtServe(t)
	if err := provider.Save(provider.Provider{ID: "doubao-speech", Name: "Doubao Speech", Key: "sk-sp-k", Chat: "http://openspeech.bytedance.com/api/v3", Models: []string{"1.2.6.1"}}); err != nil {
		t.Fatal(err)
	}
	addr := strings.TrimPrefix(u.url, "http://")
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	return u, ts
}

// JonahFu on X: Doubao's full-duplex voice model (Seeduplex). The session
// opens at openspeech's own address, without a query and with the key where
// openspeech reads it, and its events go both ways: what is said masked,
// the model its first event names as it is, though a version like 1.2.6.1
// reads as an address too, and audio as it came.
func TestRealtimeDuplexSpeech(t *testing.T) {
	u, ts := duplexServe(t)
	if err := settings.Save(settings.Settings{Redact: true, RedactKinds: map[string]bool{"ip": true}}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=doubao-speech/1.2.6.1", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	got := u.opened[0]
	if got.Host != "openspeech.bytedance.com" || got.URL.String() != "/api/v3/duplex/realtime/dialogue" {
		t.Fatalf("opened %s%s", got.Host, got.URL)
	}
	if got.Header.Get("X-Api-Key") != "sk-sp-k" || got.Header.Get("Authorization") != "" {
		t.Fatalf("signed with X-Api-Key %q, Authorization %q", got.Header.Get("X-Api-Key"), got.Header.Get("Authorization"))
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	for _, f := range []struct{ name, event string }{
		{"the session", `{"type":"session.create","session":{"model":"1.2.6.1","instructions":"never say SECRET"}}`},
		{"text to be spoken", `{"type":"speech_text_buffer.commit","text":"read SECRET"}`},
		{"text in place of the answer", `{"type":"speech_text_buffer.replacement.append","text":"read SECRET"}`},
		{"the talk so far", `{"type":"conversation.item.create","items":[{"type":"message","role":"user","content":[{"type":"input_text","text":"key SECRET"}]}]}`},
		{"audio", `{"type":"input_audio_buffer.append","audio":"QUJD"}`},
	} {
		event := strings.ReplaceAll(f.event, "SECRET", secret)
		rtSend(t, c, websocket.MessageText, event)
		if _, b := rtRead(t, c); gjson.Get(b, "got").Raw != event {
			t.Errorf("%s: the echo came back as %s", f.name, b)
		}
		u.mu.Lock()
		sent := u.frames[len(u.frames)-1]
		u.mu.Unlock()
		if strings.Contains(sent, secret) {
			t.Errorf("%s: openspeech was sent %s", f.name, sent)
		}
		before, _, held := strings.Cut(f.event, "SECRET")
		if !strings.HasPrefix(sent, before) || !held && sent != event {
			t.Errorf("%s: openspeech was sent %s, want it as written but for the key", f.name, sent)
		}
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// A gateway key held to this model may name it in the session's first
// event, and no other.
func TestRealtimeDuplexHeldToItsModel(t *testing.T) {
	u, ts := duplexServe(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"doubao-speech/1.2.6.1"}}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=doubao-speech/1.2.6.1", http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}})
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	for _, f := range []struct{ event, want string }{
		{`{"type":"session.create","session":{"model":"1.2.6.1","instructions":"a"}}`, `{"type":"session.create","session":{"model":"1.2.6.1","instructions":"a"}}`},
		{`{"type":"session.create","session":{"model":"9.9.9","instructions":"a"}}`, `{"type":"session.create","session":{"instructions":"a"}}`},
	} {
		rtSend(t, c, websocket.MessageText, f.event)
		if _, b := rtRead(t, c); gjson.Get(b, "got").Raw != f.want {
			t.Errorf("%s went on as %s", f.event, b)
		}
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// openspeech's error event has its message beside the type, not in an
// "error" of its own.
func TestRealtimeDuplexErrorRead(t *testing.T) {
	rs := &realtimeSession{}
	rs.heard("error", []byte(`{"type":"error","status_code":45000001,"message":"no such model"}`))
	if rs.lastErr != "no such model" {
		t.Errorf("read %q", rs.lastErr)
	}
	rs.heard("error", []byte(`{"type":"error","message":"outer","error":{"message":"inner"}}`))
	if rs.lastErr != "inner" {
		t.Errorf("read %q, want the error's own", rs.lastErr)
	}
}
