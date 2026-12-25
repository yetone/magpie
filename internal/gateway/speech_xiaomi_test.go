package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
			if sent.Model != model || sent.Stream || sent.Audio.Format != format || sent.Audio.Voice != voice {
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
