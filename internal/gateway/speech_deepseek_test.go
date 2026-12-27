package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// deepSeekAPI stands in for api.deepseek.com under a Server's client: what
// it is asked is kept, and whatever goes elsewhere goes on as it would,
// never past this computer.
type deepSeekAPI struct {
	next http.RoundTripper

	mu   sync.Mutex
	reqs []deepSeekAsked
	// answers are what each path gives back
	answers map[string]deepSeekAnswer
}

type deepSeekAsked struct {
	method, url string
	header      http.Header
	body        []byte
}

type deepSeekAnswer struct {
	code  int
	ctype string
	body  []byte
	cut   bool // the connection breaks after body
}

// deepSeekPCM is 24 kHz 16-bit sound no two bytes of which repeat.
var deepSeekPCM = []byte("\x01\x00\x02\x01\x03\x02\x04\x03\xff\x7f\x00\x80")

// deepSeekWAV is deepSeekPCM as DeepSeek sends it while it is made: a WAV
// that names no true length.
func deepSeekWAV() []byte {
	w := pcmWAV(deepSeekPCM, 24000)
	binary.LittleEndian.PutUint32(w[4:], 0xFFFFFFFF)
	binary.LittleEndian.PutUint32(w[40:], 0xFFFFFFFF)
	return w
}

func (d *deepSeekAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != provider.DeepSeekHost {
		if h := r.URL.Hostname(); d.next == http.DefaultTransport && h != "localhost" && !net.ParseIP(h).IsLoopback() {
			return nil, errors.New("a test asked " + r.URL.String())
		}
		return d.next.RoundTrip(r)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reqs = append(d.reqs, deepSeekAsked{r.Method, r.URL.String(), r.Header.Clone(), body})
	a, ok := d.answers[r.URL.Path]
	if !ok {
		a = deepSeekAnswer{code: 404, ctype: "application/json", body: []byte(`{"error":{"message":"no such path"}}`)}
	}
	var rd io.Reader = bytes.NewReader(a.body)
	if a.cut {
		rd = io.MultiReader(rd, brokenReader{})
	}
	return &http.Response{StatusCode: a.code, Status: http.StatusText(a.code), Request: r, ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {a.ctype}}, Body: io.NopCloser(rd), ContentLength: -1}, nil
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// asked are the requests since the last look.
func (d *deepSeekAPI) asked() []deepSeekAsked {
	d.mu.Lock()
	defer d.mu.Unlock()
	reqs := d.reqs
	d.reqs = nil
	return reqs
}

func (d *deepSeekAPI) say(path string, a deepSeekAnswer) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.answers[path] = a
}

// deepSeekFor puts the fake under s.
func deepSeekFor(s *Server) *deepSeekAPI {
	d := &deepSeekAPI{next: s.client.Transport, answers: map[string]deepSeekAnswer{
		"/v1/tools/tts": {code: 200, ctype: "audio/wav", body: deepSeekWAV()},
		"/v1/tools/asr": {code: 200, ctype: "application/json", body: []byte(`{"request_id":"r1","text":"Hello from the magpie.","duration_ms":1840}`)},
	}}
	if d.next == nil {
		d.next = http.DefaultTransport
	}
	s.client = &http.Client{Transport: d}
	return d
}

// deepSeekKey saves DeepSeek with a key of its own.
func deepSeekKey(t *testing.T) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://" + provider.DeepSeekHost + "/v1", Key: "ds-key", Models: []string{"deepseek-v4-flash"}}); err != nil {
		t.Fatal(err)
	}
}

// deepSeekUp is a gateway whose only provider is DeepSeek.
func deepSeekUp(t *testing.T) (*Server, *deepSeekAPI) {
	t.Helper()
	fresh(t)
	deepSeekKey(t)
	s := New()
	return s, deepSeekFor(s)
}

// tidyWAV is what magpie gives deepSeekPCM back as.
func tidyWAV() []byte { return pcmWAV(deepSeekPCM, 24000) }

// DeepSeek reads aloud at its own address, asked with its own fields and
// nothing else, and the sound is given back under the name of what it is:
// a WAV for every format it can't make, never called an MP3 (#6589).
func TestDeepSeekSpeech(t *testing.T) {
	s, d := deepSeekUp(t)
	for _, c := range []struct {
		name, body, voice, ctype string
		want                     []byte
	}{
		{"no format", `"voice":"alloy"`, "stella", "audio/wav", tidyWAV()},
		{"mp3", `"voice":"nova","response_format":"mp3"`, "stella", "audio/wav", tidyWAV()},
		{"opus", `"voice":"onyx","response_format":"opus"`, "tide", "audio/wav", tidyWAV()},
		{"aac", `"voice":"echo","response_format":"aac"`, "tide", "audio/wav", tidyWAV()},
		{"flac", `"response_format":"flac"`, "stella", "audio/wav", tidyWAV()},
		{"wav, its own voice", `"voice":"Tide","response_format":"WAV"`, "tide", "audio/wav", tidyWAV()},
		{"pcm", `"voice":"stella","response_format":"pcm"`, "stella", "audio/pcm", deepSeekPCM},
		{"a voice magpie doesn't know", `"voice":"luna","response_format":"pcm"`, "luna", "audio/pcm", deepSeekPCM},
		{"fields with no place", `"voice":"ash","speed":1.5,"instructions":"Whisper."`, "tide", "audio/wav", tidyWAV()},
	} {
		code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"deepseek/deepseek-tts","input":"Hi, *you*.",`+c.body+`}`)
		if code != 200 || h.Get("Content-Type") != c.ctype || !bytes.Equal(got, c.want) {
			t.Errorf("%s: %d %q, %q", c.name, code, h.Get("Content-Type"), got)
			continue
		}
		reqs := d.asked()
		if len(reqs) != 1 {
			t.Fatalf("%s: DeepSeek was asked %d times", c.name, len(reqs))
		}
		r := reqs[0]
		var sent map[string]any
		json.Unmarshal(r.body, &sent)
		if r.method != "POST" || r.url != "https://api.deepseek.com/v1/tools/tts" || r.header.Get("Authorization") != "Bearer ds-key" ||
			r.header.Get("Content-Type") != "application/json" || r.header.Get("Accept") != "*/*" ||
			!reflect.DeepEqual(sent, map[string]any{"text": "Hi, *you*.", "voice_id": c.voice, "format": "wav"}) {
			t.Errorf("%s: DeepSeek was asked %s %s %v %s", c.name, r.method, r.url, r.header, r.body)
		}
		if rec := lastRecord(t); rec.Operation != "speech" || rec.Provider != "deepseek" || rec.Model != "deepseek-tts" || rec.Status != 200 || rec.OwnCost != nil {
			t.Errorf("%s: the usage log has %+v", c.name, rec)
		}
	}
	// the id alone, and /audio/speech
	for _, path := range []string{"/v1/audio/speech", "/audio/speech"} {
		if code, _, got := postSpeech(t, s, path, `{"model":"deepseek-tts","input":"Hi."}`); code != 200 || !bytes.Equal(got, tidyWAV()) {
			t.Errorf("%s by the id alone: %d %q", path, code, got)
		}
	}
}

// What DeepSeek's speech can't be given back as, and nothing to read, are
// turned away before DeepSeek is asked.
func TestDeepSeekSpeechRefusals(t *testing.T) {
	s, d := deepSeekUp(t)
	for _, c := range []struct{ name, body, says string }{
		{"a format magpie doesn't know", `"input":"Hi.","response_format":"mulaw"`, `"mulaw" isn't one DeepSeek's speech can be given back in: wav (the default) or pcm`},
		{"events", `"input":"Hi.","stream_format":"sse"`, "stream_format sse"},
		{"nothing to read", `"input":" \n"`, "nothing to read aloud"},
	} {
		code, _, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"deepseek/deepseek-tts",`+c.body+`}`)
		if code != 400 || !strings.Contains(string(deepSeekJSON(got)), c.says) {
			t.Errorf("%s: %d %s", c.name, code, got)
		}
	}
	if reqs := d.asked(); len(reqs) != 0 {
		t.Fatalf("DeepSeek was asked: %s", reqs[0].body)
	}
}

// jsonText is a body with its quotes unescaped, to look for words in.
func deepSeekJSON(b []byte) []byte { return bytes.ReplaceAll(b, []byte(`\"`), []byte(`"`)) }

// An answer that isn't the whole sound is an error, never sound: DeepSeek's
// own refusal in its words, JSON where the audio should be, another kind of
// WAV, none, and one cut short.
func TestDeepSeekSpeechAnswers(t *testing.T) {
	s, d := deepSeekUp(t)
	eight := pcmWAV(deepSeekPCM, 24000)
	binary.LittleEndian.PutUint16(eight[34:], 8)
	stereo := pcmWAV(deepSeekPCM, 24000)
	binary.LittleEndian.PutUint16(stereo[22:], 2)
	for _, c := range []struct {
		name   string
		answer deepSeekAnswer
		format string
		code   int
		says   string
	}{
		{"its refusal", deepSeekAnswer{code: 400, ctype: "application/json", body: []byte(`{"error":{"message":"Invalid voice_id: luna"}}`)}, "wav", 400, "Invalid voice_id: luna"},
		{"JSON", deepSeekAnswer{code: 200, ctype: "application/json", body: []byte(`{"error":{"message":"busy"}}`)}, "wav", 502, "busy"},
		{"JSON for pcm", deepSeekAnswer{code: 200, ctype: "application/json", body: []byte(`{"error":{"message":"busy"}}`)}, "pcm", 502, "busy"},
		{"8 bits", deepSeekAnswer{code: 200, ctype: "audio/wav", body: eight}, "wav", 502, "8-bit PCM at 24000 Hz"},
		{"two channels", deepSeekAnswer{code: 200, ctype: "audio/wav", body: stereo}, "wav", 502, "2 channel(s)"},
		{"16 kHz for pcm", deepSeekAnswer{code: 200, ctype: "audio/wav", body: pcmWAV(deepSeekPCM, 16000)}, "pcm", 502, "at 16000 Hz"},
		{"no sound", deepSeekAnswer{code: 200, ctype: "audio/wav", body: pcmWAV(nil, 24000)}, "wav", 502, "no audio"},
		{"cut short", deepSeekAnswer{code: 200, ctype: "audio/wav", body: deepSeekWAV(), cut: true}, "wav", 502, ""},
	} {
		d.say("/v1/tools/tts", c.answer)
		code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"deepseek/deepseek-tts","input":"Hi.","response_format":"`+c.format+`"}`)
		if code != c.code || !strings.Contains(string(got), c.says) || strings.HasPrefix(h.Get("Content-Type"), "audio/") {
			t.Errorf("%s: %d %q %s", c.name, code, h.Get("Content-Type"), got)
		}
	}
}

// The words read aloud are masked for DeepSeek as for any other vendor.
func TestDeepSeekSpeechMasked(t *testing.T) {
	s, d := deepSeekUp(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	body, _ := json.Marshal(map[string]any{"model": "deepseek/deepseek-tts", "input": "Read this: " + secret})
	if code, _, got := postSpeech(t, s, "/v1/audio/speech", string(body)); code != 200 {
		t.Fatalf("%d %s", code, got)
	}
	if reqs := d.asked(); len(reqs) != 1 || bytes.Contains(reqs[0].body, []byte(secret)) || !bytes.Contains(reqs[0].body, []byte("Read this: ")) {
		t.Fatalf("DeepSeek was sent %s", reqs)
	}
}

// chromeWebM is what Chromium's MediaRecorder makes of 1.8 seconds of a 440
// Hz tone: audio/webm;codecs=opus, handed over in four parts.
func chromeWebM(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "opus", "chrome-recorder.webm"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func deepSeekHears(t *testing.T, s *Server, name string, audio []byte, fields ...string) (int, http.Header, string) {
	t.Helper()
	body, ctype := audioNamedFormBody(t, name, audio, append([]string{"model", "deepseek/deepseek-transcribe"}, fields...)...)
	return postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
}

// DeepSeek transcribes at its own address. It is sent the file and nothing
// else: a WAV and an Ogg Opus byte for byte, a browser's WebM as an Ogg.
func TestDeepSeekTranscription(t *testing.T) {
	s, d := deepSeekUp(t)
	webm := chromeWebM(t)
	ogg, err := oggFromWebM(webm)
	if err != nil {
		t.Fatal(err)
	}
	wav := silentWAV(1e8)
	streamed := slices.Clone(wav) // as a recorder writes it while it records
	binary.LittleEndian.PutUint32(streamed[40:], 0)
	largest := pcmWAV(make([]byte, deepSeekASRMax-44), 48000)
	for _, c := range []struct {
		name, file  string
		audio, sent []byte
		as, ctype   string
	}{
		{"a WAV", "speech.wav", wav, wav, "audio.wav", "audio/wav"},
		{"a WAV with no length", "speech.wav", streamed, streamed, "audio.wav", "audio/wav"},
		{"a WAV called an MP3", "speech.mp3", wav, wav, "audio.wav", "audio/wav"},
		{"a WAV of 8 MiB", "speech.wav", largest, largest, "audio.wav", "audio/wav"},
		{"an Ogg", "speech.ogg", ogg, ogg, "audio.ogg", "audio/ogg"},
		{"a WebM", "speech.webm", webm, ogg, "audio.ogg", "audio/ogg"},
	} {
		code, h, got := deepSeekHears(t, s, c.file, c.audio, "language", "en", "prompt", "magpie, Codex", "temperature", "0")
		if code != 200 || h.Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %q %s", c.name, code, h.Get("Content-Type"), got)
			continue
		}
		reqs := d.asked()
		if len(reqs) != 1 {
			t.Fatalf("%s: DeepSeek was asked %d times", c.name, len(reqs))
		}
		r := reqs[0]
		if r.method != "POST" || r.url != "https://api.deepseek.com/v1/tools/asr" || r.header.Get("Authorization") != "Bearer ds-key" || r.header.Get("Accept") != "application/json" {
			t.Errorf("%s: DeepSeek was asked %s %s %v", c.name, r.method, r.url, r.header)
		}
		vals, audio := formOf(t, r.header.Get("Content-Type"), r.body)
		if !reflect.DeepEqual(vals, map[string]string{"filename": c.as, "file type": c.ctype}) || !bytes.Equal(audio, c.sent) {
			t.Errorf("%s: DeepSeek was sent %v and %d bytes, want %d", c.name, vals, len(audio), len(c.sent))
		}
	}
	if rec := lastRecord(t); rec.Operation != "transcriptions" || rec.Provider != "deepseek" || rec.Model != "deepseek-transcribe" || rec.Status != 200 || rec.OwnCost != nil {
		t.Errorf("the usage log has %+v", rec)
	}
}

// The transcript is answered as OpenAI's json, text or verbose_json with
// the seconds DeepSeek counted, and only as those: DeepSeek gives no
// timings, so srt, vtt and timestamps are turned away.
func TestDeepSeekTranscriptFormats(t *testing.T) {
	s, d := deepSeekUp(t)
	usage := map[string]any{"type": "duration", "seconds": 1.84}
	for _, c := range []struct {
		format string
		want   map[string]any
	}{
		{"", map[string]any{"text": "Hello from the magpie.", "usage": usage}},
		{"json", map[string]any{"text": "Hello from the magpie.", "usage": usage}},
		{"verbose_json", map[string]any{"text": "Hello from the magpie.", "usage": usage, "duration": 1.84, "task": "transcribe", "language": "en", "segments": []any{}}},
	} {
		fields := []string{"language", "en"}
		if c.format != "" {
			fields = append(fields, "response_format", c.format)
		}
		code, _, got := deepSeekHears(t, s, "speech.wav", silentWAV(1e8), fields...)
		var out map[string]any
		json.Unmarshal([]byte(got), &out)
		if code != 200 || !reflect.DeepEqual(out, c.want) {
			t.Errorf("%q: %d %s", c.format, code, got)
		}
	}
	if code, h, got := deepSeekHears(t, s, "speech.wav", silentWAV(1e8), "response_format", "text"); code != 200 || h.Get("Content-Type") != "text/plain; charset=utf-8" || got != "Hello from the magpie." {
		t.Errorf("text: %d %q %q", code, h.Get("Content-Type"), got)
	}
	d.asked()
	for _, c := range []struct {
		fields []string
		says   string
	}{
		{[]string{"response_format", "srt"}, `"srt" isn't one DeepSeek's transcript can be given back in: json (the default), text or verbose_json`},
		{[]string{"response_format", "vtt"}, `"vtt" isn't one`},
		{[]string{"response_format", "verbose_json", "timestamp_granularities[]", "word"}, "no timings"},
	} {
		if code, _, got := deepSeekHears(t, s, "speech.wav", silentWAV(1e8), c.fields...); code != 400 || !strings.Contains(string(deepSeekJSON([]byte(got))), c.says) {
			t.Errorf("%v: %d %s", c.fields, code, got)
		}
	}
	body, ctype := audioNamedFormBody(t, "speech.wav", silentWAV(1e8), "model", "deepseek/deepseek-transcribe")
	if code, _, got := postAudio(t, s, "/v1/audio/translations", ctype, body); code != 400 || !strings.Contains(got, "makes no translation") {
		t.Errorf("a translation: %d %s", code, got)
	}
	if reqs := d.asked(); len(reqs) != 0 {
		t.Errorf("DeepSeek was asked %d times for what it can't answer", len(reqs))
	}

	// no words are words too, and an answer with none isn't a transcript
	d.say("/v1/tools/asr", deepSeekAnswer{code: 200, ctype: "application/json", body: []byte(`{"text":"","duration_ms":100}`)})
	if code, _, got := deepSeekHears(t, s, "speech.wav", silentWAV(1e8)); code != 200 || !strings.Contains(got, `"text":""`) {
		t.Errorf("silence: %d %s", code, got)
	}
	d.say("/v1/tools/asr", deepSeekAnswer{code: 200, ctype: "application/json", body: []byte(`{"code":7}`)})
	if code, _, got := deepSeekHears(t, s, "speech.wav", silentWAV(1e8)); code != 502 {
		t.Errorf("no transcript: %d %s", code, got)
	}
	d.say("/v1/tools/asr", deepSeekAnswer{code: 413, ctype: "application/json", body: []byte(`{"error":{"message":"Audio is longer than 120 seconds"}}`)})
	if code, _, got := deepSeekHears(t, s, "speech.wav", silentWAV(1e8)); code != 413 || !strings.Contains(got, "Audio is longer than 120 seconds") {
		t.Errorf("DeepSeek's refusal: %d %s", code, got)
	}
}

// Audio DeepSeek can't take is turned away with what it does take, before
// it is sent anywhere.
func TestDeepSeekTranscriptionTurnsAwayAudio(t *testing.T) {
	s, d := deepSeekUp(t)
	wav := func(change func([]byte)) []byte {
		w := silentWAV(1e8)
		change(w)
		return w
	}
	webm := chromeWebM(t)
	for _, c := range []struct {
		name  string
		audio []byte
		says  string
	}{
		{"an MP3", []byte("ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x00"), "this file is neither"},
		{"Safari's MP4", []byte("\x00\x00\x00\x1cftypiso5\x00\x00\x02\x00"), "this file is neither"},
		{"an Ogg Vorbis", append([]byte("OggS\x00\x02"), "\x01vorbis"...), "this file is neither"},
		{"24 bits", wav(func(w []byte) { binary.LittleEndian.PutUint16(w[34:], 24) }), "this WAV is 24-bit PCM at 16000 Hz"},
		{"floats", wav(func(w []byte) { w[20] = 3 }), "float or compressed"},
		{"11 kHz", wav(func(w []byte) { binary.LittleEndian.PutUint32(w[24:], 11025) }), "at 11025 Hz"},
		{"six channels", wav(func(w []byte) { w[22] = 6 }), "6 channel(s)"},
		{"a byte over 8 MiB", pcmWAV(make([]byte, deepSeekASRMax-43), 48000), "this file is 8.0 MiB"},
		{"a WebM of another codec", bytes.Replace(webm, []byte("A_OPUS"), []byte("A_PCM\x00"), 1), "no Opus audio"},
		{"a WebM with nothing recorded", webm[:200], "no Opus audio"},
	} {
		code, _, got := deepSeekHears(t, s, "speech.wav", c.audio)
		if code != 400 || !strings.Contains(got, c.says) || !strings.Contains(got, "16-bit PCM WAV") || !strings.Contains(got, "Opus audio in an Ogg or WebM file") || !strings.Contains(got, "8 MiB and 120 seconds") {
			t.Errorf("%s: %d %s", c.name, code, got)
		}
	}
	if code, _, got := deepSeekHears(t, s, "speech.wav", nil); code != 400 || !strings.Contains(string(deepSeekJSON([]byte(got))), `no "file"`) {
		t.Errorf("an empty file: %d %s", code, got)
	}
	if reqs := d.asked(); len(reqs) != 0 {
		t.Fatalf("DeepSeek was sent %d of them", len(reqs))
	}
}

// kindsRef is DeepSeek's model of each kind.
var kindsRef = map[string]string{
	catalog.ServesSpeech:        "deepseek/" + provider.DeepSeekSpeaker,
	catalog.ServesTranscription: "deepseek/" + provider.DeepSeekTranscriber,
}

// automatic is what Automatic takes for speech and transcription.
func automatic() string {
	return AudioModel(catalog.ServesSpeech) + " " + AudioModel(catalog.ServesTranscription)
}

const deepSeekBoth = "deepseek/deepseek-tts deepseek/deepseek-transcribe"

// Nobody's audio moves to DeepSeek: with another vendor's model there,
// before or after DeepSeek in the Providers order, Automatic is what it was.
// Alone, DeepSeek's are taken, and one the user picked stays picked.
func TestAutomaticNeverMovesToDeepSeek(t *testing.T) {
	fresh(t)
	deepSeekKey(t)
	s := New()
	d := deepSeekFor(s)
	if got := automatic(); got != deepSeekBoth {
		t.Fatalf("DeepSeek alone: %s", got)
	}
	// every route that names no model is served by it
	if w := chatSpeak(s); w.Code != 200 || w.Header().Get("Content-Type") != "audio/pcm" || !bytes.Equal(w.Body.Bytes(), deepSeekPCM) {
		t.Fatalf("read-aloud: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	if w := chatHear(t, s); w.Code != 200 || !strings.Contains(w.Body.String(), `"text":"Hello from the magpie."`) {
		t.Fatalf("voice input: %d %s", w.Code, w.Body)
	}
	for _, kind := range []string{PipelineSpeech, PipelineTranscription} {
		if c := s.CheckPipeline(context.Background(), kind); !c.OK || !strings.HasPrefix(c.Model, "deepseek/deepseek-t") {
			t.Fatalf("Quick check of %s: %+v", kind, c)
		}
	}
	if n := len(d.asked()); n != 4 {
		t.Fatalf("DeepSeek was asked %d times", n)
	}

	// another vendor's is added after it
	b := otherUp(t)
	if got := automatic(); got != "b/voxtral-tts b/whisper-large-v3" {
		t.Fatalf("with another vendor's: %s", got)
	}
	if order := ServingAll(catalog.ServesSpeech); !slices.Equal(order, []string{"deepseek/deepseek-tts", "b/voxtral-tts"}) {
		t.Fatalf("DeepSeek has to be first for this to say anything: %v", order)
	}
	if w := chatSpeak(s); w.Code != 200 || b.sent(t) != "voxtral-tts" {
		t.Fatalf("read-aloud: %d %s, b was sent %s", w.Code, w.Body, b.sent(t))
	}
	if w := chatHear(t, s); w.Code != 200 {
		t.Fatalf("voice input: %d %s", w.Code, w.Body)
	}
	if n := len(d.asked()); n != 0 {
		t.Fatalf("DeepSeek was asked %d times in place of b", n)
	}
	// its models disabled by the user, it has none
	if err := provider.SetDisabledModels([]string{"b/voxtral-tts", "b/whisper-large-v3"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("b", "", []catalog.Model{{ID: "voxtral-tts"}, {ID: "whisper-large-v3"}}); err != nil {
		t.Fatal(err)
	}
	if got := automatic(); got != deepSeekBoth {
		t.Fatalf("b's models disabled by the user: %s", got)
	}
	if err := provider.SetDisabledModels(nil); err != nil {
		t.Fatal(err)
	}

	// picked, each stays
	pickSpeech(t, "b/whisper-large-v3", "deepseek/deepseek-tts")
	if got := automatic(); got != "deepseek/deepseek-tts b/whisper-large-v3" {
		t.Fatalf("picked: %s", got)
	}
}

// One of DeepSeek's reached through a Remote magpie came after the choice
// was made too.
func TestAutomaticTakesARemotesDeepSeekLast(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-office", Chat: "https://magpie.example/v1",
		Models: []string{"deepseek/deepseek-tts", "deepseek/deepseek-transcribe"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("office", "", []catalog.Model{{ID: "deepseek/deepseek-tts"}, {ID: "deepseek/deepseek-transcribe"}}); err != nil {
		t.Fatal(err)
	}
	if got := automatic(); got != "office/deepseek/deepseek-tts office/deepseek/deepseek-transcribe" {
		t.Fatalf("alone: %s", got)
	}
	otherUp(t)
	if got := automatic(); got != "b/voxtral-tts b/whisper-large-v3" {
		t.Fatalf("with another vendor's: %s", got)
	}
}

// Another vendor's model that has ended, or that its vendor said is retired,
// keeps DeepSeek out of Automatic while its vendor's list still has it: the
// user is told, and DeepSeek's is one to pick. Once a list that was read has
// none any more, the user is one with DeepSeek alone, and it is taken.
func TestAnEndedModelLeavesDeepSeekToTheUser(t *testing.T) {
	const pick = "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model in Settings › Models › Speech."
	o := newEndedAI("gpt-6", "tts-1", "whisper-1")
	s := openAIUp(t, o)
	deepSeekKey(t)
	d := deepSeekFor(s)
	speech := catalog.ServesSpeech
	row := func(picked string) *Ending { return AudioEnding(speech, picked, ServingAll(speech)) }

	clockAt(t, speechBefore)
	if got := automatic(); got != "openai/tts-1 openai/whisper-1" {
		t.Fatalf("before the day: %s", got)
	}
	if e := row(""); e == nil || *e != (Ending{Model: "tts-1", Day: "2027-01-06", Other: true}) {
		t.Fatalf("the row before the day: %+v", e)
	}
	clockAt(t, speechAfter)
	if got := AudioModel(speech); got != "" {
		t.Fatalf("the day come, Automatic took %s", got)
	}
	if e := row(""); e == nil || *e != (Ending{Day: "2027-01-06", Past: true, Other: true}) {
		t.Fatalf("the row, the day come: %+v", e)
	}
	if e := row("openai/tts-1"); e == nil || *e != (Ending{Model: "tts-1", Day: "2027-01-06", Past: true, Other: true}) {
		t.Fatalf("the row of the one picked: %+v", e)
	}
	if w := chatSpeak(s); w.Code != 501 || !strings.Contains(w.Body.String(), pick) {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if c := s.CheckPipeline(context.Background(), PipelineSpeech); !c.Unset || c.Error != pick {
		t.Fatalf("Quick check: %+v", c)
	}
	pickSpeech(t, "", "openai/tts-1")
	o.retire(openAIWords, "tts-1")
	if w := chatSpeak(s); !strings.Contains(w.Body.String(), "Pick another text-to-speech model in magpie's Settings › Models › Speech.") {
		t.Fatalf("read-aloud with the ended one picked: %d %s", w.Code, w.Body)
	}
	if n := len(d.asked()); n != 0 {
		t.Fatalf("DeepSeek was asked %d times, unpicked", n)
	}
	pickSpeech(t, "", "deepseek/deepseek-tts")
	if w := chatSpeak(s); w.Code != 200 || len(d.asked()) != 1 {
		t.Fatalf("picked: %d %s", w.Code, w.Body)
	}

	// OpenAI's list has no speech any more: gone, and Automatic has one again
	pickSpeech(t, "", "")
	o.mu.Lock()
	o.list = []string{"gpt-6", "whisper-1"}
	o.mu.Unlock()
	listAgain(t)
	if got := automatic(); got != "deepseek/deepseek-tts openai/whisper-1" {
		t.Fatalf("OpenAI's list without tts-1: %s", got)
	}
	if e := row(""); e != nil {
		t.Fatalf("the row then: %+v", e)
	}
}

// A vendor's word that its model is retired doesn't send the same words on
// to DeepSeek, then or at the next request.
func TestARetiredAnswerDoesNotGoOnToDeepSeek(t *testing.T) {
	o := newEndedAI("gpt-6", "tts-1", "whisper-1")
	s := openAIUp(t, o)
	deepSeekKey(t)
	d := deepSeekFor(s)
	clockAt(t, speechBefore)
	o.retire(openAIWords, "tts-1", "whisper-1")
	for range 2 {
		if w := chatSpeak(s); w.Code == 200 {
			t.Fatalf("read-aloud: %d", w.Code)
		}
		if w := chatHear(t, s); w.Code == 200 {
			t.Fatalf("voice input: %d %s", w.Code, w.Body)
		}
	}
	if n := len(d.asked()); n != 0 {
		t.Fatalf("DeepSeek was asked %d times", n)
	}
	// what is said then names the thing to do
	if w := chatSpeak(s); w.Code != 501 || !strings.Contains(w.Body.String(), "Automatic has no text-to-speech model. Pick one in Settings › Models › Speech.") {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if w := chatHear(t, s); w.Code != 501 || !strings.Contains(w.Body.String(), "Automatic has no speech-to-text model. Pick one in Settings › Models › Speech.") {
		t.Fatalf("voice input: %d %s", w.Code, w.Body)
	}
	for kind, want := range autoNone {
		p := PipelineSpeech
		if kind == catalog.ServesTranscription {
			p = PipelineTranscription
		}
		if c := s.CheckPipeline(context.Background(), p); !c.Unset || c.Error != want {
			t.Fatalf("Quick check of %s: %+v", kind, c)
		}
	}
}

// A vendor's list that couldn't be read is not known, which isn't that its
// audio models are gone: Automatic stays where it was or takes nothing, and
// never goes to DeepSeek for it.
func TestAnUnreadListIsNotGoneForDeepSeek(t *testing.T) {
	was := "openai/tts-1 openai/whisper-1"
	up := func(t *testing.T) *endedAI {
		t.Helper()
		o := newEndedAI("gpt-6", "tts-1", "whisper-1")
		openAIUp(t, o)
		deepSeekKey(t)
		clockAt(t, speechBefore)
		if got := automatic(); got != was {
			t.Fatalf("the list read: %s", got)
		}
		return o
	}
	refetch := func(t *testing.T) {
		t.Helper()
		p, err := provider.Find("openai")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := p.Refetch(context.Background()); err == nil {
			t.Fatal("the read didn't fail")
		}
	}
	for name, c := range map[string]struct {
		lose func(t *testing.T, o *endedAI)
		want string
	}{
		"a read that fails": {func(t *testing.T, o *endedAI) {
			o.mu.Lock()
			o.down = true
			o.mu.Unlock()
			refetch(t)
		}, was},
		"a list with nothing in it": {func(t *testing.T, o *endedAI) {
			o.mu.Lock()
			o.list = nil
			o.mu.Unlock()
			refetch(t)
		}, was},
		"the list kept is gone": {func(t *testing.T, o *endedAI) {
			if err := os.Remove(catalog.LivePath("openai")); err != nil {
				t.Fatal(err)
			}
		}, " "},
		"the list kept is broken": {func(t *testing.T, o *endedAI) {
			b, err := os.ReadFile(catalog.LivePath("openai"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(catalog.LivePath("openai"), b[:len(b)/2], 0o600); err != nil {
				t.Fatal(err)
			}
		}, " "},
		"a list kept before audio models were": {func(t *testing.T, o *endedAI) {
			b, err := os.ReadFile(catalog.LivePath("openai"))
			if err != nil {
				t.Fatal(err)
			}
			var f map[string]any
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}
			delete(f, "kinded")
			f["models"] = []any{map[string]any{"id": "gpt-6"}}
			b, _ = json.Marshal(f)
			if err := os.WriteFile(catalog.LivePath("openai"), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}, " "},
	} {
		t.Run(name, func(t *testing.T) {
			o := up(t)
			c.lose(t, o)
			if got := automatic(); got != c.want {
				t.Fatalf("Automatic is %q, want %q", got, c.want)
			}
			if c.want == " " {
				if e := audioUnset(catalog.ServesSpeech, "none"); e != autoNone[catalog.ServesSpeech] {
					t.Fatalf("what is said: %s", e)
				}
				// read again, it is as it was; turned off, it isn't in the way
				listAgain(t)
				if got := automatic(); got != was {
					t.Fatalf("read again: %s", got)
				}
				if err := os.Remove(catalog.LivePath("openai")); err != nil {
					t.Fatal(err)
				}
				if err := provider.SetOff("openai", true); err != nil {
					t.Fatal(err)
				}
				if got := automatic(); got != deepSeekBoth {
					t.Fatalf("turned off: %s", got)
				}
			}
		})
	}
}

// DeepSeek's speech APIs are no chat models: no list an agent reads has
// them, and none is a routing group's automatic member. Asked for by their
// kind, they are listed.
func TestDeepSeekAudioIsNoChatModel(t *testing.T) {
	s, _ := deepSeekUp(t)
	// one with a model picked, and one with none, which offers all it has
	if err := provider.Save(provider.Provider{ID: "second", Name: "Second", Chat: "https://api.deepseek.com/v1", Key: "k2"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("second", "", []catalog.Model{{ID: "deepseek-v4-flash"}}); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, header := range []map[string]string{nil, {"User-Agent": "opencode/1.2.3"}, {"User-Agent": "Cursor-CLI/1.0"}, {"X-Anthropic-Surface": "operon", "User-Agent": "Anthropic/JS 0.60.0"}, {"Authorization": "Bearer magpie-acme"}, {"User-Agent": cherryUA}} {
		for _, path := range []string{"/v1/models", "/v1/models?format=text", "/v1/models?kind=chat"} {
			r := httptest.NewRequest("GET", path, nil)
			for k, v := range header {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			// Claude Science's list names a model by a number of its id
			has := func(model string) bool {
				return slices.ContainsFunc([]string{model, aliasNumber("deepseek/" + model), aliasNumber("second/" + model)}, func(id string) bool { return strings.Contains(w.Body.String(), id) })
			}
			if w.Code != 200 || !has("deepseek-v4-flash") {
				t.Fatalf("%s %v: %d %s", path, header, w.Code, w.Body)
			}
			if has(provider.DeepSeekSpeaker) || has(provider.DeepSeekTranscriber) {
				t.Errorf("%s offers them to %v:\n%s", path, header, w.Body)
			}
		}
	}
	// what two keys both serve makes a routing group by itself
	groups := provider.Groups()
	if len(groups) != 1 || len(groups[0].Members) != 2 {
		t.Fatalf("groups made of two DeepSeek keys: %+v", groups)
	}
	for _, m := range groups[0].Members {
		if !strings.HasSuffix(m, "/deepseek-v4-flash") {
			t.Errorf("group %s has %s", groups[0].ID, m)
		}
	}
	for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
		body := `{"model":"deepseek/deepseek-tts","max_tokens":9,"input":"Hi.","messages":[{"role":"user","content":"Hi."}]}`
		if code, _, got := postSpeech(t, s, path, body); code == 200 {
			t.Errorf("%s answered as deepseek-tts: %s", path, got)
		}
	}
}

// The pages an agent makes: a phrase dictated in Chromium, a line read
// aloud and a call's voice all go through DeepSeek with the same models,
// each sound under its own type.
func TestDeepSeekServesPages(t *testing.T) {
	noAgents(t)
	s, d := deepSeekUp(t)
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	h := lanGuard(s.Handler())

	id := publishFor(t, h, map[string]any{"dictation": map[string]any{}})
	webm := chromeWebM(t)
	code, body, ec := hearCall(h, id, shellTokenOf(t, h, id), webm, "X-Magpie-Language", "es-MX", "X-Magpie-Version", "1")
	if code != 200 || !strings.Contains(string(body), "Hello from the magpie.") {
		t.Fatalf("dictation: %d %s %s", code, ec, body)
	}
	reqs := d.asked()
	if len(reqs) != 1 {
		t.Fatalf("dictation: DeepSeek was asked %d times", len(reqs))
	}
	if _, audio := formOf(t, reqs[0].header.Get("Content-Type"), reqs[0].body); !bytes.HasPrefix(audio, []byte("OggS")) {
		t.Fatalf("dictation: DeepSeek was sent %.40q", audio)
	}

	id = publishFor(t, h, map[string]any{"tts": map[string]any{}})
	if code, body, ec := ttsCall(h, id, map[string]any{"t": shellTokenOf(t, h, id), "text": "Hello.", "voice": "airy"}); code != 200 || !bytes.Equal(body, tidyWAV()) {
		t.Fatalf("tts: %d %s, %q", code, ec, body)
	}
	call := httptest.NewRequest("POST", "http://127.0.0.1/", nil)
	if v := s.synthesizeCallTTS(call, "Hi.", "", "German"); v.why != nil || v.mime != "audio/wav" || v.audio != base64.StdEncoding.EncodeToString(tidyWAV()) {
		t.Fatalf("a call's voice: %+v", v)
	}
	if text, err := s.transcribeCallAudio(call, webm, "audio/webm;codecs=opus", "de"); err != nil || text != "Hello from the magpie." {
		t.Fatalf("a call's words: %q %v", text, err)
	}
	if reqs := d.asked(); len(reqs) != 3 {
		t.Fatalf("DeepSeek was asked %d times", len(reqs))
	}
}
