package gateway

import (
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/opus"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive/turn"
	"github.com/yetone/magpie/internal/usage"
)

// skydiveScribe is a vendor that writes down what is said.
type skydiveScribe struct {
	mu   sync.Mutex
	got  []string // the forms
	says func(n int) (code int, body string)
}

func (v *skydiveScribe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.mu.Lock()
	v.got = append(v.got, r.URL.Path+" "+string(b))
	n := len(v.got)
	v.mu.Unlock()
	code, body := v.says(n)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	io.WriteString(w, body)
}

func (v *skydiveScribe) all() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.got...)
}

func skydiveScribes(t *testing.T, says func(n int) (int, string)) *skydiveScribe {
	t.Helper()
	v := &skydiveScribe{says: says}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "scribe", Name: "Scribe", Key: "k", Models: []string{"whisper-1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	return v
}

// skydiveTalker is a client with a microphone: heard is what it was told
// was understood, unheard why nothing was.
type skydiveTalker struct {
	*skydiveEnd
	mic            *webrtc.TrackLocalStaticSample
	heard, unheard chan string
}

// skydiveTalks is one, and its offer to have plan/m1 work the screen.
func skydiveTalks(t *testing.T) (*skydiveTalker, string) {
	t.Helper()
	c := &skydiveTalker{skydiveEnd: skydivePeer(t), heard: make(chan string, 10), unheard: make(chan string, 10)}
	mic, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "mic", "mic")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.pc.AddTrack(mic); err != nil {
		t.Fatal(err)
	}
	d, err := c.pc.CreateDataChannel(skydiveChannel, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.mic = mic
	c.has(d)
	d.OnMessage(func(m webrtc.DataChannelMessage) {
		switch msg := string(m.Data); gjson.Get(msg, "type").Str {
		case turn.HeardEvent:
			c.heard <- msg
		case turn.UnheardEvent:
			c.unheard <- msg
		default:
			c.got <- msg
		}
	})
	sdp, err := c.skydiveEnd.says(c.pc.CreateOffer(nil))
	if err != nil {
		t.Fatal(err)
	}
	_, offer := skydiveAsksModel(t, "plan/m1", true)
	at := gjson.Get(offer, "transport.sdp")
	return c, strings.Replace(offer, at.Raw, string(mustJSON(sdp)), 1)
}

// talks says something for a second, then is silent for one.
func (c *skydiveTalker) talks(t *testing.T) {
	t.Helper()
	enc, err := opus.NewEncoder(opus.WithBitrate(32000))
	if err != nil {
		t.Fatal(err)
	}
	pcm, b := make([]float32, 960), make([]byte, 1500)
	for i := range 120 {
		for j := range pcm {
			pcm[j] = 0
			if at := float64(i*len(pcm)+j) / 48000; i >= 10 && i < 60 {
				for h := 1.0; h < 12; h++ { // a voice's tone and what is above it
					pcm[j] += float32(0.05 / h * math.Sin(2*math.Pi*130*h*at) * (1.2 + math.Sin(2*math.Pi*4*at)))
				}
			}
		}
		n, err := enc.EncodeFloat32(pcm, b)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.mic.WriteSample(media.Sample{Data: append([]byte(nil), b[:n]...), Duration: 20 * time.Millisecond}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // sooner than it is said: the numbers tell the time
	}
}

// What is said to a session another model works is written down by the
// speech-to-text model and told to the one that works, as typed words are.
func TestSkydiveVoice(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	scribe := skydiveScribes(t, func(int) (int, string) { return 200, `{"text":" open the mail "}` })
	start := time.Now().Add(-time.Minute)
	c, offer := skydiveTalks(t)
	w := skydivePost(s, offer, nil)
	m := skydiveMacs(t, c.skydiveEnd, w)
	if sdp := gjson.Get(w.Body.String(), "transport.sdp").Str; !strings.Contains(sdp, "a=recvonly") {
		t.Fatalf("it takes no sound:\n%s", sdp)
	}
	c.talks(t)
	skydiveGets(t, c.heard, "open the mail")
	skydiveGets(t, m.said, "It is open.")

	forms := scribe.all()
	if len(forms) != 1 || !strings.HasPrefix(forms[0], "/v1/audio/transcriptions ") || !strings.Contains(forms[0], "RIFF") || !strings.Contains(forms[0], "whisper-1") {
		t.Errorf("the transcriber was asked %d times: %.300q", len(forms), forms)
	}
	asks := eye.all()
	if len(asks) != 1 || !strings.Contains(asks[0], `The user said aloud: open the mail\n`) {
		t.Errorf("the model was asked %.3000s", asks)
	}
	var kinds []string
	for _, r := range usage.Load(start) {
		kinds = append(kinds, r.Provider+"/"+r.Model+" "+r.Session)
	}
	if want := "scribe/whisper-1 " + m.id; !strings.Contains(strings.Join(kinds, "\n"), want) || !strings.Contains(strings.Join(kinds, "\n"), "plan/m1 "+m.id) {
		t.Errorf("in the ledger: %q, want %q too", kinds, want)
	}
	c.pc.Close()
	skydiveEnds(t, s, 0)
	for _, call := range s.Recent() {
		if call.told != nil {
			if told, _ := call.told.Text(); !strings.Contains(told, "said: open the mail") || strings.Contains(told, "typed: ") {
				t.Errorf("noted as\n%s", told)
			}
			if got := call.told.done(); got != "0 messages typed, 1 said, 0 commands" {
				t.Errorf("counted as %s", got)
			}
		}
	}
}

// Words that can't be written down are said to the client, and the session
// goes on; its record has no more than how it failed.
func TestSkydiveVoiceRefused(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	skydiveScribes(t, func(n int) (int, string) {
		switch n {
		case 1:
			return 400, `{"error":{"message":"no ear for ` + skydiveSecret + `"}}`
		case 2:
			return 200, `{"text":7}`
		}
		return 200, `{"text":"open the mail"}`
	})
	c, offer := skydiveTalks(t)
	m := skydiveMacs(t, c.skydiveEnd, skydivePost(s, offer, nil))
	c.talks(t)
	skydiveGets(t, c.unheard, "no ear for")
	c.talks(t)
	skydiveGets(t, c.unheard, "can't read")
	if n := len(eye.all()); n != 0 {
		t.Errorf("the model was asked %d times", n)
	}
	c.talks(t)
	skydiveGets(t, m.said, "It is open.")
	for _, call := range s.Recent() {
		if call.told != nil {
			if told, _ := call.told.Text(); !strings.Contains(told, "wasn't written down: HTTP 400") || strings.Contains(told, skydiveSecret) {
				t.Errorf("noted as\n%s", told)
			}
		}
	}
}

// What was said aloud is masked as typed words are.
func TestSkydiveVoiceMasked(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	skydiveScribes(t, func(int) (int, string) { return 200, `{"text":"my key is ` + skydiveSecret + `"}` })
	if err := settings.Save(settings.Settings{Redact: true, Skydive: true}); err != nil {
		t.Fatal(err)
	}
	c, offer := skydiveTalks(t)
	m := skydiveMacs(t, c.skydiveEnd, skydivePost(s, offer, nil))
	c.talks(t)
	skydiveGets(t, c.heard, skydiveSecret)
	skydiveGets(t, m.said, "It is open.")
	for _, a := range eye.all() {
		if !strings.Contains(a, "my key is ") || strings.Contains(a, skydiveSecret) {
			t.Errorf("the model was told %.3000s", a)
		}
	}
}

// A session that may not go on has nothing more written down, however soon
// it is ended.
func TestSkydiveVoiceEnded(t *testing.T) {
	s, _ := skydiveEyed(t, func(int, string) ([]string, int, string) { return nil, 0, "" })
	scribe := skydiveScribes(t, func(int) (int, string) { return 200, `{"text":"x"}` })
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1"+skydivePath, nil)
	talk := &skydiveSession{r: r, from: &socketOrigin{req: r, via: s.Handler()}}
	text, err := talk.words(t.Context(), []byte("RIFF"))
	if said := (skydiveSaid{}); !errors.As(err, &said) || said.code != "session_ended" || text != "" {
		t.Errorf("it wrote down %q, %v", text, err)
	}
	if got := scribe.all(); len(got) != 0 {
		t.Errorf("the transcriber was asked %d times", len(got))
	}
}

// Where nothing can write it down the answer takes no sound, which tells
// the client to do it itself.
func TestSkydiveVoiceTaken(t *testing.T) {
	s, _ := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	keys, secrets := newCaller(t, "Both", "Eyes")
	skydiveChange(t, "models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/m1", "scribe/whisper-1"}})
	skydiveChange(t, "models-key", access.Change{Key: keys[1].ID, Models: []string{"plan/m1"}})
	takes := func(name string, want bool, set func(*http.Request)) {
		t.Helper()
		c, offer := skydiveTalks(t)
		w := skydivePost(s, offer, set)
		if w.Code != http.StatusCreated || strings.Contains(w.Body.String(), "a=recvonly") != want {
			t.Errorf("%s: %d, takes the voice %v, want %v", name, w.Code, !want, want)
		}
		c.pc.Close()
	}
	by := func(secret string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }
	}
	takes("no transcriber", false, nil)
	skydiveScribes(t, func(int) (int, string) { return 200, `{"text":"x"}` })
	if id, _ := audioModel(catalog.ServesTranscription); id != "scribe/whisper-1" {
		t.Fatalf("written down by %q", id)
	}
	takes("one of the user's", true, nil)
	takes("a key that may use it", true, by(secrets[0]))
	takes("a key that may not", false, by(secrets[1]))
	pickSpeech(t, "off", "")
	takes("turned off", false, nil)
	// a viewer that is gone is noticed after ~25s: all five at once
	skydiveEnds(t, s, 0)
}
