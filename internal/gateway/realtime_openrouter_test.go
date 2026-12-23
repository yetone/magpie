package gateway

import (
	"context"
	"encoding/base64"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// orServe is rtServe with OpenRouter as a provider too, its host answered
// by the fake.
func orServe(t *testing.T) (*rtUp, *httptest.Server) {
	t.Helper()
	u, s, ts := rtServe(t)
	if err := provider.Save(provider.Provider{ID: "openrouter", Name: "OpenRouter", Key: "sk-sp-k", Chat: "http://openrouter.ai/api/v1", Models: []string{"openai/gpt-6"}}); err != nil {
		t.Fatal(err)
	}
	addr := strings.TrimPrefix(u.url, "http://")
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	return u, ts
}

// Armitage on Discord: OpenRouter's realtime speech models. A session
// opens at OpenRouter's own realtime address, /api/alpha/realtime
// (/api/v1/realtime is a 404 there), and Inworld's frames, which carry no
// "type", go both ways: the text to be read masked, the values back in
// what comes in.
func TestRealtimeOpenRouterSpeech(t *testing.T) {
	u, ts := orServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=openrouter/inworld/inworld-tts-2-realtime", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	got := u.opened[0]
	if got.Host != "openrouter.ai" || got.URL.Path != "/api/alpha/realtime" || got.URL.RawQuery != "model=inworld%2Finworld-tts-2-realtime" {
		t.Fatalf("opened %s%s", got.Host, got.URL)
	}
	create := `{"create":{"voiceId":"Ashley","audioConfig":{"audioEncoding":"MP3"}}}`
	rtSend(t, c, websocket.MessageText, create)
	if _, b := rtRead(t, c); gjson.Get(b, "got").Raw != create {
		t.Fatalf("echo %s", b)
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	rtSend(t, c, websocket.MessageText, `{"sendText":{"text":"read `+secret+`"}}`)
	if _, b := rtRead(t, c); !strings.Contains(b, secret) {
		t.Errorf("the echo didn't get the value back: %s", b)
	}
	u.mu.Lock()
	sent := u.frames[1]
	u.mu.Unlock()
	if strings.Contains(sent, secret) || !strings.HasPrefix(sent, `{"sendText":{"text":"read `) {
		t.Fatalf("OpenRouter was sent %s", sent)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// The models OpenRouter serves in their vendor's protocol take the
// language and the sample rate in the address: the client's go on, masked
// as a frame is; magpie's own key and another model's name don't. Audio
// goes on as it came. A provider of another kind gets the model alone, as
// before.
func TestRealtimeOpenRouterOptions(t *testing.T) {
	u, ts := orServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	options := "&language_code=en&sample_rate=16000&key=" + Token + "&api_key=x&token=y&Model_ID=openai/other&prompt=" + secret
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=openrouter/elevenlabs/scribe-v3-live"+options, nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	q := u.opened[0].URL.Query()
	if q.Get("model") != "elevenlabs/scribe-v3-live" || q.Get("language_code") != "en" || q.Get("sample_rate") != "16000" {
		t.Errorf("OpenRouter was asked %v", q)
	}
	for _, k := range []string{"key", "api_key", "token", "Model_ID"} {
		if q.Has(k) {
			t.Errorf("%s went to OpenRouter: %v", k, q)
		}
	}
	if p := q.Get("prompt"); p == "" || strings.Contains(p, secret) {
		t.Errorf("the prompt went as %q", p)
	}

	pcm := make([]byte, 16<<10)
	rand.New(rand.NewSource(1)).Read(pcm)
	audio := base64.StdEncoding.EncodeToString(pcm)
	for i, frame := range []string{
		`{"message_type":"input_audio_chunk","audio_base_64":"` + audio + `","commit":false,"sample_rate":16000}`,
		`{"type":"session.input_audio.append","audio":"` + audio + `"}`,
		`{"audioChunk":{"content":"` + audio + `"}}`,
	} {
		rtSend(t, c, websocket.MessageText, frame)
		rtRead(t, c)
		u.mu.Lock()
		sent := u.frames[i]
		u.mu.Unlock()
		if sent != frame {
			t.Errorf("audio frame %.60s… reached OpenRouter changed", frame)
		}
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)

	if c, resp, err = rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime&language_code=en", nil); err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	if got := u.opened[1].URL; got.Path != "/v1/realtime" || got.RawQuery != "model=gpt-realtime" {
		t.Errorf("an OpenAI-style provider was asked %s", got)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}
