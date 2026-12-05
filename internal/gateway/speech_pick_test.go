package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Settings › Models › Speech (Hank on Discord): the speech-to-text and
// text-to-speech models picked there serve every route that names none,
// as Images' pick does for images.

// voices is two providers that each serve both APIs: a's first, so
// Automatic takes a's models, and b's the ones picked.
type voices struct {
	a, b struct {
		sp *speaker
		sc *scribe
	}
}

func voicesUp(t *testing.T) (*Server, *voices) {
	t.Helper()
	fresh(t)
	v := &voices{}
	for _, x := range []struct {
		id     string
		models []string
		sp     **speaker
		sc     **scribe
	}{
		{"a", []string{"tts-1", "whisper-1"}, &v.a.sp, &v.a.sc},
		{"b", []string{"gpt-4o-mini-tts", "gpt-4o-transcribe"}, &v.b.sp, &v.b.sc},
	} {
		sp, sc := &speaker{more: make(chan struct{})}, &scribe{}
		*x.sp, *x.sc = sp, sc
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/audio/speech" {
				sp.ServeHTTP(w, r)
				return
			}
			sc.ServeHTTP(w, r)
		}))
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: x.id, Name: strings.ToUpper(x.id), Chat: up.URL + "/v1", Key: "key", Models: x.models}); err != nil {
			t.Fatal(err)
		}
	}
	return New(), v
}

func pickSpeech(t *testing.T, stt, tts string) {
	t.Helper()
	st := settings.Load()
	st.SpeechToText, st.TextToSpeech = stt, tts
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// the model each speech or transcription body a vendor was sent names
func sentModels(t *testing.T, sp *speaker, sc *scribe) (speech, heard []string) {
	t.Helper()
	bodies, _ := sp.got()
	for _, b := range bodies {
		var v map[string]any
		json.Unmarshal(b, &v)
		s, _ := v["model"].(string)
		speech = append(speech, s)
	}
	forms, types := sc.got("/v1/audio/transcriptions")
	for i := range forms {
		vals, _ := formOf(t, types[i], forms[i])
		heard = append(heard, vals["model"])
	}
	return
}

func chatSpeak(s *Server) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", ChatPagePath+"/v1/tools/tts", strings.NewReader(`{"text":"Hi.","voice_id":"stella"}`))
	r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.chatTTS(w, r)
	return w
}

func chatHear(t *testing.T, s *Server) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	f, _ := mw.CreateFormFile("file", "recording.wav")
	f.Write(silentWAV(1e8))
	mw.Close()
	r := httptest.NewRequest("POST", ChatPagePath+"/v1/tools/asr", &b)
	r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.chatASR(w, r)
	return w
}

// Automatic is the first model a provider that is on serves, as before
// the setting; a pick is used by the chat page's voice input and
// read-aloud, Quick check and /v1/audio/* with no model, and a request
// that names a model is served as named.
func TestSpeechPickServesEveryRoute(t *testing.T) {
	s, v := voicesUp(t)
	if got := AudioModel(catalog.ServesSpeech); got != "a/tts-1" || got != FirstServing(catalog.ServesSpeech) {
		t.Fatalf("Automatic's text to speech: %q", got)
	}
	if got := AudioModel(catalog.ServesTranscription); got != "a/whisper-1" {
		t.Fatalf("Automatic's speech to text: %q", got)
	}
	pickSpeech(t, "b/gpt-4o-transcribe", "b/gpt-4o-mini-tts")
	if c := s.CheckPipeline(context.Background(), PipelineSpeech); !c.OK || c.Model != "b/gpt-4o-mini-tts" {
		t.Fatalf("check, text to speech: %+v", c)
	}
	if c := s.CheckPipeline(context.Background(), PipelineTranscription); !c.OK || c.Model != "b/gpt-4o-transcribe" {
		t.Fatalf("check, speech to text: %+v", c)
	}
	if w := chatSpeak(s); w.Code != 200 {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if w := chatHear(t, s); w.Code != 200 {
		t.Fatalf("voice input: %d %s", w.Code, w.Body)
	}
	if code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"input":"Hi.","voice":"alloy"}`); code != 200 {
		t.Fatalf("/v1/audio/speech with no model: %d %s", code, body)
	}
	form, ctype := audioFormBody(t, "response_format", "json")
	if code, _, body := postAudio(t, s, "/v1/audio/transcriptions", ctype, form); code != 200 {
		t.Fatalf("/v1/audio/transcriptions with no model: %d %s", code, body)
	}
	// a request that names a model is served as named
	if code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"model":"a/tts-1","input":"Hi.","voice":"alloy"}`); code != 200 {
		t.Fatalf("a/tts-1 named: %d %s", code, body)
	}
	form, ctype = audioFormBody(t, "model", "a/whisper-1")
	if code, _, body := postAudio(t, s, "/v1/audio/transcriptions", ctype, form); code != 200 {
		t.Fatalf("a/whisper-1 named: %d %s", code, body)
	}
	speech, heard := sentModels(t, v.b.sp, v.b.sc)
	if strings.Join(speech, ",") != "gpt-4o-mini-tts,gpt-4o-mini-tts,gpt-4o-mini-tts" || strings.Join(heard, ",") != "gpt-4o-transcribe,gpt-4o-transcribe,gpt-4o-transcribe" {
		t.Fatalf("the pick was sent speech %v, transcriptions %v", speech, heard)
	}
	speech, heard = sentModels(t, v.a.sp, v.a.sc)
	if strings.Join(speech, ",") != "tts-1" || strings.Join(heard, ",") != "whisper-1" {
		t.Fatalf("Automatic's provider was sent speech %v, transcriptions %v: only the named ones are its", speech, heard)
	}
}

// A page's tts and dictation take the pick too.
func TestSpeechPickServesPages(t *testing.T) {
	noAgents(t)
	s, v := voicesUp(t)
	pickSpeech(t, "b/gpt-4o-transcribe", "b/gpt-4o-mini-tts")
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	h := lanGuard(s.Handler())
	id := publishFor(t, h, map[string]any{"tts": map[string]any{}, "dictation": map[string]any{}})
	tok := shellTokenOf(t, h, id)
	if code, body, ec := ttsCall(h, id, map[string]any{"t": tok, "text": "Hi."}); code != 200 {
		t.Fatalf("tts: %d %s %s", code, ec, body)
	}
	if code, body, ec := hearCall(h, id, tok, voice); code != 200 {
		t.Fatalf("dictation: %d %s %s", code, ec, body)
	}
	speech, heard := sentModels(t, v.b.sp, v.b.sc)
	if strings.Join(speech, ",") != "gpt-4o-mini-tts" || strings.Join(heard, ",") != "gpt-4o-transcribe" {
		t.Fatalf("the pick was sent speech %v, transcriptions %v", speech, heard)
	}
	if speech, heard := sentModels(t, v.a.sp, v.a.sc); len(speech)+len(heard) != 0 {
		t.Fatalf("Automatic's provider was sent speech %v, transcriptions %v", speech, heard)
	}
}

// Off: no route uses a model of that API, each says it is off, and no
// vendor is asked.
func TestSpeechPickOff(t *testing.T) {
	s, v := voicesUp(t)
	pickSpeech(t, "off", "off")
	if c := s.CheckPipeline(context.Background(), PipelineSpeech); c.OK || !c.Unset || c.Error != "Text to speech is off" {
		t.Fatalf("check, text to speech: %+v", c)
	}
	if c := s.CheckPipeline(context.Background(), PipelineTranscription); c.OK || !c.Unset || c.Error != "Speech to text is off" {
		t.Fatalf("check, speech to text: %+v", c)
	}
	if w := chatSpeak(s); w.Code != 501 || !strings.Contains(w.Body.String(), "text to speech is off") {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if w := chatHear(t, s); w.Code != 501 || !strings.Contains(w.Body.String(), "speech to text is off") {
		t.Fatalf("voice input: %d %s", w.Code, w.Body)
	}
	if code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"input":"Hi.","voice":"alloy"}`); code != 400 || !strings.Contains(string(body), "is off") {
		t.Fatalf("/v1/audio/speech with no model: %d %s", code, body)
	}
	// a model named is still served
	if code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"model":"b/gpt-4o-mini-tts","input":"Hi.","voice":"alloy"}`); code != 200 {
		t.Fatalf("named while off: %d %s", code, body)
	}
	if speech, heard := sentModels(t, v.a.sp, v.a.sc); len(speech)+len(heard) != 0 {
		t.Fatalf("off, yet a was sent speech %v, transcriptions %v", speech, heard)
	}
}

// A pick magpie can't find any more is said, and Automatic's serves in
// its place; a disabled model is one it can't find.
func TestSpeechPickMissing(t *testing.T) {
	s, v := voicesUp(t)
	pickSpeech(t, "gone/whisper-9", "b/gpt-4o-mini-tts")
	if got := AudioMissing(catalog.ServesTranscription); got != "gone/whisper-9" {
		t.Fatalf("missing: %q", got)
	}
	if got := AudioModel(catalog.ServesTranscription); got != "a/whisper-1" {
		t.Fatalf("in its place: %q", got)
	}
	if got := AudioMissing(catalog.ServesSpeech); got != "" {
		t.Fatalf("b's is set up: %q", got)
	}
	// a pick of the other API's model isn't one of this API's
	if got := AudioMissingOf(catalog.ServesSpeech, "b/gpt-4o-transcribe"); got != "b/gpt-4o-transcribe" {
		t.Fatalf("a transcription model as text to speech: %q", got)
	}
	if err := provider.SetDisabledModels([]string{"b/gpt-4o-mini-tts"}); err != nil {
		t.Fatal(err)
	}
	if got := AudioMissing(catalog.ServesSpeech); got != "b/gpt-4o-mini-tts" {
		t.Fatalf("disabled: %q", got)
	}
	if w := chatSpeak(s); w.Code != 200 {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if speech, _ := sentModels(t, v.a.sp, v.a.sc); strings.Join(speech, ",") != "tts-1" {
		t.Fatalf("Automatic's in its place was sent %v", speech)
	}
}

// A routing group with a member that serves the API may be picked, and
// is asked through its members.
func TestSpeechPickGroup(t *testing.T) {
	s, v := voicesUp(t)
	if err := provider.SaveGroup(provider.Group{ID: "voices", Name: "Voices", Members: []string{"b/gpt-4o-mini-tts"}}); err != nil {
		t.Fatal(err)
	}
	if !AudioGroup(catalog.ServesSpeech, "group/voices") || AudioGroup(catalog.ServesTranscription, "group/voices") {
		t.Fatal("the group serves text to speech only")
	}
	pickSpeech(t, "group/voices", "group/voices")
	if AudioMissing(catalog.ServesSpeech) != "" || AudioMissing(catalog.ServesTranscription) != "group/voices" {
		t.Fatal("missing", AudioMissing(catalog.ServesSpeech), AudioMissing(catalog.ServesTranscription))
	}
	if w := chatSpeak(s); w.Code != 200 {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if speech, _ := sentModels(t, v.b.sp, v.b.sc); strings.Join(speech, ",") != "gpt-4o-mini-tts" {
		t.Fatalf("the group's member was sent %v", speech)
	}
}
