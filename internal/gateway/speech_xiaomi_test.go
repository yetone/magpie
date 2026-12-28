package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func audioNamedFormBody(t *testing.T, filename string, audio []byte, fields ...string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for i := 0; i < len(fields); i += 2 {
		if err := mw.WriteField(fields[i], fields[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(audio); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

// Xiaomi's mimo-v2.5-asr translates OpenAI's multipart /v1/audio/transcriptions
// into MiMo's Chat Completions input_audio request and maps the transcript back
// into json, text, or verbose_json (#10289).
func TestXiaomiMiMoASRTranscription(t *testing.T) {
	fresh(t)
	var gotPath string
	var gotBody []byte
	var gotAuth string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"cmpl-1","object":"chat.completion","model":"mimo-v2.5-asr","choices":[{"index":0,"message":{"role":"assistant","content":"你好，小米。"},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":8,"total_tokens":128,"seconds":3.5}}`)
	}))
	defer up.Close()

	if err := provider.Save(provider.Provider{
		ID: "xiaomi", Name: "Xiaomi MiMo", Preset: "xiaomi",
		Chat: up.URL + "/v1", Key: "mimo-key",
		Models: []string{"mimo-v2.5-asr", "mimo-v2.6-flash"},
	}); err != nil {
		t.Fatal(err)
	}
	s := New()

	// 1. WAV + json + language=zh-CN -> normalized to zh
	sample := []byte("RIFF\x00\x00\x00\x00WAVEfmt ")
	body, ctype := audioNamedFormBody(t, "sample.wav", sample, "model", "xiaomi/mimo-v2.5-asr", "response_format", "json", "language", "zh-CN")
	code, h, raw := postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || h.Get("Content-Type") != "application/json" {
		t.Fatalf("wav json: %d %q %s", code, h.Get("Content-Type"), raw)
	}
	if gotPath != "/v1/chat/completions" || gotAuth != "Bearer mimo-key" {
		t.Fatalf("upstream got path=%q auth=%q", gotPath, gotAuth)
	}
	var sent struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type       string `json:"type"`
				InputAudio struct {
					Data   string `json:"data"`
					Format string `json:"format"`
				} `json:"input_audio"`
			} `json:"content"`
		} `json:"messages"`
		ASROptions struct {
			Language string `json:"language"`
		} `json:"asr_options"`
	}
	if err := json.Unmarshal(gotBody, &sent); err != nil {
		t.Fatalf("unmarshal upstream body: %v\n%s", err, gotBody)
	}
	wantData := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(sample)
	if sent.Model != "mimo-v2.5-asr" || sent.Stream || sent.ASROptions.Language != "zh" ||
		len(sent.Messages) != 1 || sent.Messages[0].Role != "user" || len(sent.Messages[0].Content) != 1 ||
		sent.Messages[0].Content[0].Type != "input_audio" ||
		sent.Messages[0].Content[0].InputAudio.Format != "wav" ||
		sent.Messages[0].Content[0].InputAudio.Data != wantData {
		t.Fatalf("unexpected MiMo ASR request: %+v", sent)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Text != "你好，小米。" {
		t.Fatalf("json transcript = %q, err=%v", raw, err)
	}

	// 2. MP3 + text
	mp3 := []byte("ID3\x04\x00\x00")
	body, ctype = audioNamedFormBody(t, "clip.mp3", mp3, "model", "xiaomi/mimo-v2.5-asr", "response_format", "text")
	code, h, raw = postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || h.Get("Content-Type") != "text/plain; charset=utf-8" || raw != "你好，小米。" {
		t.Fatalf("mp3 text: %d %q %q", code, h.Get("Content-Type"), raw)
	}
	if err := json.Unmarshal(gotBody, &sent); err != nil ||
		sent.Messages[0].Content[0].InputAudio.Format != "mp3" ||
		!strings.HasPrefix(sent.Messages[0].Content[0].InputAudio.Data, "data:audio/mpeg;base64,") {
		t.Fatalf("mp3 upstream body: %s", gotBody)
	}

	// 3. verbose_json includes usage.seconds as duration
	body, ctype = audioNamedFormBody(t, "sample.wav", sample, "model", "xiaomi/mimo-v2.5-asr", "response_format", "verbose_json", "language", "en-US")
	code, _, raw = postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || !strings.Contains(raw, `"duration":3.5`) || !strings.Contains(raw, `"text":"你好，小米。"`) {
		t.Fatalf("verbose_json: %d %s", code, raw)
	}

	// 4. Refusals: translations, unsupported response_format, unsupported audio format
	gotPath = ""
	body, ctype = audioNamedFormBody(t, "sample.wav", sample, "model", "xiaomi/mimo-v2.5-asr")
	if code, _, raw := postAudio(t, s, "/v1/audio/translations", ctype, body); code != 400 || !strings.Contains(raw, "no translation") {
		t.Fatalf("translations: %d %s", code, raw)
	}
	body, ctype = audioNamedFormBody(t, "sample.wav", sample, "model", "xiaomi/mimo-v2.5-asr", "response_format", "srt")
	if code, _, raw := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 400 || !strings.Contains(raw, "srt") {
		t.Fatalf("srt: %d %s", code, raw)
	}
	body, ctype = audioNamedFormBody(t, "sample.ogg", sample, "model", "xiaomi/mimo-v2.5-asr")
	if code, _, raw := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 400 || !strings.Contains(raw, "wav or mp3") {
		t.Fatalf("ogg: %d %s", code, raw)
	}
	if gotPath != "" {
		t.Fatalf("refused request reached upstream: %q", gotPath)
	}

	// 5. Ordinary Xiaomi chat models still do not trigger the ASR adapter
	if xiaomiTranscribes(provider.Provider{ID: "xiaomi", Preset: "xiaomi", Chat: up.URL + "/v1"}, "mimo-v2.6-flash") {
		t.Fatal("mimo-v2.6-flash must not be routed through xiaomiTranscribes")
	}
}

// MiMo reads aloud on Chat Completions, not /audio/speech. The page's
// choice of a Token Plan stays on its region (#11495), and an explicit
// request on the pay-as-you-go endpoint stays there too (#9553).
func TestXiaomiMiMoReadAloud(t *testing.T) {
	const model = "mimo-v2.5-tts"
	for _, host := range []string{"token-plan-cn.xiaomimimo.com", "api.xiaomimimo.com"} {
		t.Run(host, func(t *testing.T) {
			fresh(t)
			base := "https://" + host + "/v1"
			if err := provider.Save(provider.Provider{ID: "xiaomi", Name: "Xiaomi", Preset: "xiaomi", Chat: base, Key: "fixture", Models: []string{model}}); err != nil {
				t.Fatal(err)
			}
			s := New()
			var sent struct {
				Model    string
				Messages []struct{ Role, Content string }
				Audio    struct{ Voice, Format string }
				Stream   bool
			}
			calls := 0
			s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				calls++
				if r.Method != "POST" || r.URL.String() != base+"/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Errorf("MiMo speech went to %s %s, want POST %s/chat/completions with the provider's key", r.Method, r.URL, base)
					return &http.Response{StatusCode: 404, Status: "404 Not Found", Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<html>Not Found</html>")), Request: r}, nil
				}
				if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
					t.Error(err)
				}
				return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"application/json"}}, Request: r,
					Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"audio":{"data":"AP+AAg=="}}}],"usage":{"prompt_tokens":8,"completion_tokens":21}}`))}, nil
			})}
			var code int
			var h http.Header
			var got []byte
			format, voice, mime := "pcm16", "mimo_default", "audio/pcm"
			if host == "token-plan-cn.xiaomimimo.com" {
				pickSpeech(t, "", "xiaomi/"+model)
				w := chatSpeak(s)
				code, h, got = w.Code, w.Header(), w.Body.Bytes()
			} else {
				code, h, got = postSpeech(t, s, "/v1/audio/speech", `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","voice":"白桦","response_format":"wav","instructions":"Quietly."}`)
				format, voice, mime = "wav", "白桦", "audio/wav"
			}
			if calls != 1 || code != 200 || h.Get("Content-Type") != mime || !bytes.Equal(got, []byte{0, 255, 128, 2}) {
				t.Fatalf("MiMo speech: %d calls, %d %q %q", calls, code, h.Get("Content-Type"), got)
			}
			if sent.Model != model || sent.Stream != (format == "pcm16") || sent.Audio.Format != format || sent.Audio.Voice != voice {
				t.Fatalf("MiMo request: %+v", sent)
			}
			ms := sent.Messages
			if len(ms) == 2 && ms[0].Role == "user" && ms[0].Content == "Quietly." && format == "wav" {
				ms = ms[1:]
			} else if format == "wav" {
				t.Fatalf("instructions: %+v", ms)
			}
			if len(ms) != 1 || ms[0].Role != "assistant" || ms[0].Content != "Hi." {
				t.Fatalf("text to read: %+v", ms)
			}
			if r := lastRecord(t); r.Operation != "speech" || r.Model != model || r.Input != 8 || r.Output != 21 {
				t.Fatalf("usage %+v", r)
			}
		})
	}
}

// mimoVoice is MiMo as its docs say it answers, asked at base.
type mimoVoice struct {
	status int
	answer string
	urls   []string
	sent   map[string]any
}

func (m *mimoVoice) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	m.urls = append(m.urls, r.URL.String())
	m.sent = nil
	json.NewDecoder(r.Body).Decode(&m.sent)
	return &http.Response{StatusCode: m.status, Status: http.StatusText(m.status), Request: r,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(m.answer))}, nil
}

func mimoUp(t *testing.T, base string) (*Server, *mimoVoice) {
	t.Helper()
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "xiaomi", Name: "Xiaomi", Preset: "xiaomi", Chat: base, Key: "fixture",
		Models: []string{"mimo-v2.5-tts-voicedesign", "mimo-v2.5-tts-voiceclone", "mimo-v2.5-tts", "mimo-v2.6-flash"}}); err != nil {
		t.Fatal(err)
	}
	m := &mimoVoice{status: 200, answer: `{"id":"x","object":"chat.completion","model":"mimo-v2.5-tts","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"","audio":{"id":"a","data":"AP+AAg==","expires_at":null,"transcript":null}}}],"usage":null}`}
	s := New()
	s.client = &http.Client{Transport: m}
	return s, m
}

// Every plan's address is kept, a request with no format is answered in
// mp3 as OpenAI's is, and an OpenAI voice's name is never sent: MiMo
// refuses the ones it doesn't know (liliexuan, #9553).
func TestXiaomiMiMoSpeechOnEveryPlan(t *testing.T) {
	for _, host := range []string{"token-plan-cn", "token-plan-sgp", "token-plan-ams", "api"} {
		base := "https://" + host + ".xiaomimimo.com/v1"
		s, m := mimoUp(t, base)
		for format, want := range map[string][2]string{
			"":      {"mp3", "audio/mpeg"},
			"mp3":   {"mp3", "audio/mpeg"},
			"wav":   {"wav", "audio/wav"},
			"pcm":   {"pcm16", "audio/pcm"},
			"pcm16": {"pcm16", "audio/pcm"},
		} {
			body, _ := json.Marshal(map[string]any{"model": "xiaomi/mimo-v2.5-tts", "input": "Hi.", "voice": "nova", "speed": 1.5, "response_format": format})
			code, h, got := postSpeech(t, s, "/audio/speech", string(body))
			if code != 200 || h.Get("Content-Type") != want[1] || !bytes.Equal(got, []byte{0, 255, 128, 2}) {
				t.Fatalf("%s %q: %d %q %q", host, format, code, h.Get("Content-Type"), got)
			}
			if u := m.urls[len(m.urls)-1]; u != base+"/chat/completions" {
				t.Fatalf("%s: asked at %s", host, u)
			}
			audio, _ := m.sent["audio"].(map[string]any)
			if audio["format"] != want[0] || audio["voice"] != "mimo_default" || m.sent["speed"] != nil {
				t.Fatalf("%s %q: sent %v", host, format, m.sent)
			}
		}
		asked := len(m.urls)
		for _, format := range []string{"opus", "aac", "flac"} {
			code, _, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","response_format":"`+format+`"}`)
			if code != 400 || !strings.Contains(string(got), format) || !strings.Contains(string(got), "mp3") || len(m.urls) != asked {
				t.Fatalf("%s: %d %s", format, code, got)
			}
		}
	}
}

// voicedesign makes its voice from the instructions and takes no voice;
// voiceclone copies the recording given as the voice. Without those MiMo
// can't read, which the answer says before MiMo is asked.
func TestXiaomiMiMoMadeVoices(t *testing.T) {
	s, m := mimoUp(t, "https://api.xiaomimimo.com/v1")
	ask := func(body string) (int, string) {
		code, _, got := postSpeech(t, s, "/v1/audio/speech", body)
		return code, string(got)
	}
	if code, got := ask(`{"model":"xiaomi/mimo-v2.5-tts-voicedesign","input":"Hi.","voice":"nova"}`); code != 400 || !strings.Contains(got, "instructions") || len(m.urls) != 0 {
		t.Fatalf("voicedesign with no description: %d %s", code, got)
	}
	if code, got := ask(`{"model":"xiaomi/mimo-v2.5-tts-voiceclone","input":"Hi.","voice":"nova"}`); code != 400 || !strings.Contains(got, "data:audio/wav;base64") || len(m.urls) != 0 {
		t.Fatalf("voiceclone with no recording: %d %s", code, got)
	}
	if code, got := ask(`{"model":"xiaomi/mimo-v2.5-tts-voicedesign","input":"Hi.","voice":"nova","instructions":"An old sailor."}`); code != 200 {
		t.Fatalf("voicedesign: %d %s", code, got)
	}
	audio, _ := m.sent["audio"].(map[string]any)
	if _, has := audio["voice"]; has || m.sent["model"] != "mimo-v2.5-tts-voicedesign" {
		t.Fatalf("voicedesign takes no voice: %v", m.sent)
	}
	if b, _ := json.Marshal(m.sent["messages"]); string(b) != `[{"content":"An old sailor.","role":"user"},{"content":"Hi.","role":"assistant"}]` {
		t.Fatalf("voicedesign: %s", b)
	}
	if code, got := ask(`{"model":"xiaomi/mimo-v2.5-tts-voiceclone","input":"Hi.","voice":"data:audio/wav;base64,UklGRg=="}`); code != 200 {
		t.Fatalf("voiceclone: %d %s", code, got)
	}
	if audio, _ := m.sent["audio"].(map[string]any); audio["voice"] != "data:audio/wav;base64,UklGRg==" {
		t.Fatalf("voiceclone's recording: %v", m.sent)
	}
}

// What the pages read aloud with is offered in Settings and taken by
// Automatic: not the two models that need a voice made first, though they
// come first on the list and /v1/models lists them for a request that
// names them. A pick of one kept from before gives way to Automatic.
func TestXiaomiMiMoMadeVoicesNotOffered(t *testing.T) {
	s, m := mimoUp(t, "https://api.xiaomimimo.com/v1")
	const plain = "xiaomi/mimo-v2.5-tts"
	if got := ServingAll(catalog.ServesSpeech); !slices.Equal(got, []string{plain}) {
		t.Fatalf("offered to read aloud: %v", got)
	}
	if got := FirstServing(catalog.ServesSpeech); got != plain {
		t.Fatalf("Automatic: %q", got)
	}
	pickSpeech(t, "", plain+"-voicedesign")
	if got := AudioMissing(catalog.ServesSpeech); got != plain+"-voicedesign" {
		t.Fatalf("missing: %q", got)
	}
	if w := chatSpeak(s); w.Code != 200 || m.sent["model"] != "mimo-v2.5-tts" {
		t.Fatalf("read aloud: %d %s, sent %v", w.Code, w.Body, m.sent)
	}
	g := provider.Group{ID: "voices", Name: "Voices", Members: []string{plain + "-voicedesign", plain + "-voiceclone"}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if AudioGroup(catalog.ServesSpeech, "group/voices") || AudioGroupsIn(catalog.ServesSpeech, ServingAll(catalog.ServesSpeech))("group/voices") {
		t.Fatal("a group of the two alone is offered to read aloud")
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models?kind=speech", nil))
	for _, id := range []string{plain, plain + "-voicedesign", plain + "-voiceclone"} {
		if !strings.Contains(rec.Body.String(), `"`+id+`"`) {
			t.Fatalf("/v1/models?kind=speech lacks %s: %s", id, rec.Body)
		}
	}
	// a model of that name elsewhere is that vendor's own matter
	other := provider.Provider{ID: "other", Chat: "https://api.example.com/v1"}
	if needsVoiceMade(other, "mimo-v2.5-tts-voicedesign") || xiaomiSpeaks(other, "mimo-v2.5-tts") || xiaomiSpeaks(provider.Provider{ID: "x", Preset: "xiaomi", Chat: "https://api.xiaomimimo.com/v1"}, "mimo-v2.6-flash") {
		t.Fatal("judged as MiMo's speech at Xiaomi")
	}
}

// What MiMo refuses is told as MiMo says it, in JSON, and an answer with no
// sound is an error that says why, never an empty recording.
func TestXiaomiMiMoSpeechErrors(t *testing.T) {
	s, m := mimoUp(t, "https://token-plan-cn.xiaomimimo.com/v1")
	for _, c := range []struct {
		status int
		answer string
		code   int
		says   string
	}{
		{400, `{"error":{"code":"400","message":"Unknown voice: x. Available voices: ['mimo_default']","param":"","type":""}}`, 400, "Available voices"},
		{200, `{"choices":[{"finish_reason":"content_filter","message":{"role":"assistant","content":"","audio":null}}],"usage":{"prompt_tokens":3,"completion_tokens":0}}`, 502, "without audio (finish_reason content_filter)"},
		{200, `{"choices":[]}`, 502, "without audio"},
		{200, `<html>busy</html>`, 502, "busy"},
	} {
		m.status, m.answer = c.status, c.answer
		code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","voice":"x"}`)
		var e struct{ Error struct{ Message string } }
		if json.Unmarshal(got, &e) != nil || code != c.code || !strings.HasPrefix(h.Get("Content-Type"), "application/json") || !strings.Contains(e.Error.Message, c.says) {
			t.Fatalf("%s: %d %q %s", c.answer, code, h.Get("Content-Type"), got)
		}
		if audio, _ := m.sent["audio"].(map[string]any); audio["voice"] != "x" {
			t.Fatalf("a name that may be a voice of MiMo's: %v", m.sent)
		}
	}
}

// mimoChunk is one event of MiMo's streamed speech, as its docs show it.
func mimoChunk(audio, finish, usage string) string {
	d := `{"content":"","audio":null}`
	if audio != "" {
		d = `{"content":"","audio":{"id":"a","data":"` + audio + `","expires_at":null,"transcript":null}}`
	}
	if finish == "" {
		finish = "null"
	} else {
		finish = `"` + finish + `"`
	}
	return `data: {"id":"x","object":"chat.completion.chunk","model":"mimo-v2.5-tts","choices":[{"index":0,"delta":` + d + `,"finish_reason":` + finish + `}],"usage":` + cmp.Or(usage, "null") + "}\n\n"
}

// mimoStreaming answers with what the test writes, when it writes it.
func mimoStreaming(t *testing.T) (*Server, *io.PipeWriter, *map[string]any) {
	t.Helper()
	s, _ := mimoUp(t, "https://api.xiaomimimo.com/v1")
	from, up := io.Pipe()
	t.Cleanup(func() { up.Close() })
	sent := map[string]any{}
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		json.NewDecoder(r.Body).Decode(&sent)
		r.Body.Close()
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"text/event-stream; charset=utf-8"}}, Body: from, Request: r}, nil
	})}
	return s, up, &sent
}

// PCM plays from its first words: what MiMo has made is with the client
// while MiMo is still reading the rest (cheez_ai on X). The vendor's end is
// held until the client has the first audio, so an answer read whole first
// never gets there.
func TestXiaomiMiMoSpeechIsPassedOnAsItIsMade(t *testing.T) {
	for _, c := range []struct{ name, body, mime, first, rest string }{
		{"pcm", `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","response_format":"pcm"}`, "audio/pcm", "\x00\xff\x80", "\x02\x03\x04"},
		// an event has whole samples: the third byte waits for its other half
		{"sse", `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","response_format":"pcm","stream_format":"sse"}`, "text/event-stream",
			`data: {"audio":"AP8=","type":"speech.audio.delta"}` + "\n\n",
			`data: {"audio":"gAIDBA==","type":"speech.audio.delta"}` + "\n\n" +
				`data: {"type":"speech.audio.done","usage":{"input_tokens":8,"output_tokens":21,"total_tokens":29}}` + "\n\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, up, sent := mimoStreaming(t)
			srv := httptest.NewServer(s.Handler())
			t.Cleanup(srv.Close)
			t.Cleanup(func() { up.Close() }) // before the server waits for its handlers
			go io.WriteString(up, ": hello\n\n"+mimoChunk("", "", "")+mimoChunk("AP+A", "", ""))
			ctx, stop := context.WithTimeout(context.Background(), time.Minute)
			defer stop()
			req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/v1/audio/speech", strings.NewReader(c.body))
			req.Header.Set("Content-Type", "application/json")
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			first := make([]byte, len(c.first))
			if _, err := io.ReadFull(res.Body, first); err != nil || string(first) != c.first || res.StatusCode != 200 || res.Header.Get("Content-Type") != c.mime {
				t.Fatalf("the first audio: %d %q %q %v", res.StatusCode, res.Header.Get("Content-Type"), first, err)
			}
			io.WriteString(up, mimoChunk("AgME", "", "")+mimoChunk("", "stop", "")+
				`data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":21,"total_tokens":29}}`+"\n\ndata: [DONE]\n\n")
			up.Close()
			if rest, err := io.ReadAll(res.Body); err != nil || string(rest) != c.rest {
				t.Fatalf("the rest: %q %v", rest, err)
			}
			if audio, _ := (*sent)["audio"].(map[string]any); (*sent)["stream"] != true || audio["format"] != "pcm16" {
				t.Fatalf("sent %v", *sent)
			}
			srv.Close() // the call is written down once the handler is done
			if r := lastRecord(t); r.Operation != "speech" || r.Status != 200 || r.Error != "" || r.Input != 8 || r.Output != 21 {
				t.Fatalf("usage %+v", r)
			}
		})
	}
}

// What goes wrong before any audio is said as an error, as a whole
// answer's is; what goes wrong after it is in the usage record.
func TestXiaomiMiMoSpeechStreamGoesWrong(t *testing.T) {
	const pcm = `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","response_format":"pcm"}`
	for _, c := range []struct{ name, up, says string }{
		{"filtered", mimoChunk("", "content_filter", ""), "without audio (finish_reason content_filter)"},
		{"nothing", "data: [DONE]\n\n", "without audio"},
		{"an error", `data: {"error":{"code":"500","message":"the voice is busy"}}` + "\n\n", "the voice is busy"},
		{"not speech", "data: <html>\n\n", "isn't Xiaomi MiMo's speech"},
	} {
		s, up, _ := mimoStreaming(t)
		go func() { io.WriteString(up, c.up); up.Close() }()
		code, h, got := postSpeech(t, s, "/v1/audio/speech", pcm)
		var e struct{ Error struct{ Message string } }
		if json.Unmarshal(got, &e) != nil || code != 502 || !strings.HasPrefix(h.Get("Content-Type"), "application/json") || !strings.Contains(e.Error.Message, c.says) {
			t.Fatalf("%s: %d %q %s", c.name, code, h.Get("Content-Type"), got)
		}
	}
	for _, c := range []struct{ name, up, says string }{
		{"cut off", mimoChunk("AP+AAg==", "", ""), "unexpected EOF"},
		{"filtered on the way", mimoChunk("AP+AAg==", "", "") + mimoChunk("", "content_filter", "") + "data: [DONE]\n\n", "content_filter"},
		{"an error on the way", mimoChunk("AP+AAg==", "", "") + `data: {"error":{"message":"the voice is busy"}}` + "\n\n", "the voice is busy"},
	} {
		s, up, _ := mimoStreaming(t)
		go func() { io.WriteString(up, c.up); up.Close() }()
		if code, _, got := postSpeech(t, s, "/v1/audio/speech", pcm); code != 200 || !bytes.Equal(got, []byte{0, 255, 128, 2}) {
			t.Fatalf("%s: %d %q", c.name, code, got)
		}
		if got := s.Recent()[0].Error; !strings.HasPrefix(got, "the answer was cut off") || !strings.Contains(got, c.says) {
			t.Fatalf("%s: recorded %q", c.name, got)
		}
	}
}

// Only PCM of the built-in voices is streamed; the rest is asked for whole,
// and events are refused for it with what to ask instead.
func TestXiaomiMiMoSpeechAskedWhole(t *testing.T) {
	s, m := mimoUp(t, "https://api.xiaomimimo.com/v1")
	const design = `"model":"xiaomi/mimo-v2.5-tts-voicedesign","input":"Hi.","instructions":"An old sailor."`
	for _, body := range []string{
		`{"model":"xiaomi/mimo-v2.5-tts","input":"Hi."}`,
		`{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","response_format":"wav"}`,
		`{` + design + `,"response_format":"pcm"}`,
		`{"model":"xiaomi/mimo-v2.5-tts-voiceclone","input":"Hi.","voice":"data:audio/wav;base64,UklGRg==","response_format":"pcm"}`,
	} {
		if code, _, got := postSpeech(t, s, "/v1/audio/speech", body); code != 200 || m.sent["stream"] != false {
			t.Fatalf("%s: %d %q, sent %v", body, code, got, m.sent)
		}
	}
	asked := len(m.urls)
	for body, says := range map[string]string{
		`{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","stream_format":"sse"}`: "response_format pcm",
		`{` + design + `,"response_format":"pcm","stream_format":"sse"}`:       "answered whole",
	} {
		if code, _, got := postSpeech(t, s, "/v1/audio/speech", body); code != 400 || !strings.Contains(string(got), says) || len(m.urls) != asked {
			t.Fatalf("%s: %d %s", body, code, got)
		}
	}
	// one that answers whole all the same is read as one, events and all
	if code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"xiaomi/mimo-v2.5-tts","input":"Hi.","response_format":"pcm","stream_format":"sse"}`); code != 200 ||
		h.Get("Content-Type") != "text/event-stream" || !strings.Contains(string(got), `"audio":"AP+AAg=="`) || !strings.Contains(string(got), "speech.audio.done") {
		t.Fatalf("whole: %d %q %s", code, h.Get("Content-Type"), got)
	}
}
