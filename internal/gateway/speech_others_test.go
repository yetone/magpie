package gateway

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// asIsTransport writes down every request whole, whoever it is for, and
// answers it itself.
type asIsTransport struct {
	got    bytes.Buffer
	answer string
}

func (c *asIsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	fmt.Fprintf(&c.got, "%s %s\n", r.Method, r.URL)
	keys := make([]string, 0, len(r.Header))
	for k := range r.Header {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Fprintf(&c.got, "%s: %s\n", k, strings.Join(r.Header[k], " | "))
	}
	fmt.Fprintf(&c.got, "\n%q\n\n", body)
	return &http.Response{StatusCode: 200, Status: "200 OK", Request: r, ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(c.answer)), ContentLength: int64(len(c.answer))}, nil
}

// What every other vendor is sent for speech and transcription is byte for
// byte what it was before DeepSeek's own were served (#6589):
// testdata/speech_others.txt was written by this test at e004e9cb47, the
// commit before. A relay with DeepSeek's preset and models of the same
// names is one of them. Since then Xiaomi MiMo's speech in PCM is asked for
// as a stream (cheez_ai on X); its other formats are asked for as before.
func TestOtherVendorsAudioAsItWas(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://relay.example/v1", Models: []string{"deepseek-tts", "deepseek-transcribe", "deepseek-asr"}},
		{ID: "openai", Name: "OpenAI", Preset: "openai", Chat: "https://api.openai.com/v1", Models: []string{"gpt-4o-mini-tts", "whisper-1"}},
		{ID: "xiaomi", Name: "Xiaomi MiMo", Preset: "xiaomi", Chat: "https://api.xiaomimimo.com/v1", Models: []string{"mimo-v2.5-tts", "mimo-v2.5-asr"}},
		{ID: "google", Name: "Google Gemini", Preset: "google", Chat: "https://generativelanguage.googleapis.com/v1beta/openai", Models: []string{"gemini-2.5-flash-preview-tts"}},
		{ID: "dash", Name: "DashScope", Chat: "https://dashscope.aliyuncs.com/compatible-mode/v1", Models: []string{"qwen-audio-tts", "qwen-audio-asr", "fun-asr-flash"}},
	} {
		p.Key = "key-" + p.ID
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	c := &asIsTransport{answer: `{"text":"hi"}`}
	s.client = &http.Client{Transport: c}
	say := func(model, more string) {
		fmt.Fprintf(&c.got, "== speech %s %s\n", model, more)
		postSpeech(t, s, "/v1/audio/speech", `{"model":"`+model+`","input":"Hi, \"you\" & <me>.","voice":"onyx"`+more+`}`)
	}
	hear := func(model, file, audio string, fields ...string) {
		fmt.Fprintf(&c.got, "== transcription %s %s %q\n", model, file, fields)
		body, ctype := audioNamedFormBody(t, file, []byte(audio), append([]string{"model", model}, fields...)...)
		boundary := ctype[strings.LastIndex(ctype, "=")+1:]
		same := func(s string) string { return strings.ReplaceAll(s, boundary, "BOUNDARY") }
		postAudio(t, s, "/v1/audio/transcriptions", same(ctype), []byte(same(string(body))))
	}
	for _, model := range []string{"deepseek/deepseek-tts", "openai/gpt-4o-mini-tts", "xiaomi/mimo-v2.5-tts", "google/gemini-2.5-flash-preview-tts", "dash/qwen-audio-tts"} {
		say(model, "")
		say(model, `,"response_format":"pcm","speed":1.25,"instructions":"Whisper."`)
	}
	wav, webm := string(silentWAV(1e6)), "\x1A\x45\xDF\xA3webm"
	for _, model := range []string{"deepseek/deepseek-transcribe", "deepseek/deepseek-asr", "openai/whisper-1", "xiaomi/mimo-v2.5-asr", "dash/qwen-audio-asr", "dash/fun-asr-flash"} {
		hear(model, "speech.wav", wav, "language", "en", "prompt", "magpie", "response_format", "json")
		hear(model, "speech.webm", webm)
	}
	got := strings.TrimSpace(c.got.String()) + "\n"
	file := filepath.Join("testdata", "speech_others.txt")
	if os.Getenv("UPDATE") == "1" {
		fmt.Println("BEGIN\n" + got + "END")
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		g, w := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range min(len(g), len(w)) {
			if g[i] != w[i] {
				t.Fatalf("line %d of %s:\ngot  %s\nwant %s", i+1, file, g[i], w[i])
			}
		}
		t.Fatalf("%d lines, %s has %d", len(g), file, len(w))
	}
}
