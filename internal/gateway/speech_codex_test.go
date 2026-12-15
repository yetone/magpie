package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestCodexTranscriptionEndToEnd(t *testing.T) {
	codexSignedIn(t)
	type gotReq struct {
		path     string
		auth     string
		acctID   string
		accept   string
		filename string
		fileType string
		fileBody []byte
		language string
		fields   []string
	}
	var mu sync.Mutex
	var got []gotReq
	var replyText = "Hello from ChatGPT."
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/form-data" {
			w.WriteHeader(400)
			io.WriteString(w, `{"detail":"bad content type"}`)
			return
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		rec := gotReq{
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			acctID: r.Header.Get("chatgpt-account-id"),
			accept: r.Header.Get("Accept"),
		}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				w.WriteHeader(400)
				return
			}
			rec.fields = append(rec.fields, p.FormName())
			b, _ := io.ReadAll(p)
			switch p.FormName() {
			case "file":
				rec.filename = p.FileName()
				rec.fileType = p.Header.Get("Content-Type")
				rec.fileBody = b
			case "language":
				rec.language = string(b)
			}
		}
		mu.Lock()
		got = append(got, rec)
		txt := replyText
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text":          txt,
			"asset_pointer": "sediment://file_internal_ignored",
			"asset_ttl":     "30d",
			"asset_format":  rec.filename,
		})
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = was }()

	s := New()

	// 1. Discovery: FirstServing, ServingAll, /v1/models?kind=transcription
	if first := FirstServing(catalog.ServesTranscription); first != "codex/"+provider.CodexTranscriber {
		t.Fatalf("FirstServing(transcription) = %q, want codex/%s", first, provider.CodexTranscriber)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/models?kind=transcription", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"codex/codex-transcribe"`) || !strings.Contains(rec.Body.String(), `"display_name":"Dictation"`) {
		t.Fatalf("/v1/models?kind=transcription: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Explicit model, webm with codecs parameter, language forwarded, prompt & model omitted upstream, internal fields stripped
	makeForm := func(fname, ftype string, payload []byte, fields ...string) ([]byte, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+fname+`"`)
		if ftype != "" {
			h.Set("Content-Type", ftype)
		}
		pw, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = pw.Write(payload)
		for i := 0; i+1 < len(fields); i += 2 {
			_ = mw.WriteField(fields[i], fields[i+1])
		}
		_ = mw.Close()
		return b.Bytes(), mw.FormDataContentType()
	}

	body, ctype := makeForm("clip.webm", "audio/webm;codecs=opus", voice,
		"model", "codex/codex-transcribe",
		"language", "zh",
		"prompt", "ignore me")
	code, h, resp := postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || resp != `{"text":"Hello from ChatGPT."}` || !strings.HasPrefix(h.Get("Content-Type"), "application/json") {
		t.Fatalf("json transcription: %d %q %q", code, h.Get("Content-Type"), resp)
	}
	mu.Lock()
	if len(got) != 1 {
		mu.Unlock()
		t.Fatalf("upstream got %d requests, want 1", len(got))
	}
	r0 := got[0]
	mu.Unlock()
	if r0.path != "/backend-api/transcribe" {
		t.Errorf("path = %q, want /backend-api/transcribe", r0.path)
	}
	if !strings.HasPrefix(r0.auth, "Bearer ") || r0.acctID == "" {
		t.Errorf("missing codex auth headers: auth=%q acct=%q", r0.auth, r0.acctID)
	}
	if r0.accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", r0.accept)
	}
	if r0.filename != "audio.webm" || r0.fileType != "audio/webm" || !bytes.Equal(r0.fileBody, voice) {
		t.Errorf("file part = (%q, %q, len=%d), want (audio.webm, audio/webm, len=%d)", r0.filename, r0.fileType, len(r0.fileBody), len(voice))
	}
	if r0.language != "zh" || !slices.Equal(r0.fields, []string{"file", "language"}) {
		t.Errorf("fields = %v (language=%q), want [file language]", r0.fields, r0.language)
	}

	// 3. response_format=text & verbose_json, unnamed model (uses Automatic -> codex/codex-transcribe), octet-stream + .m4a fallback
	body, ctype = makeForm("note.m4a", "application/octet-stream", []byte("m4abytes"), "response_format", "text")
	code, h, resp = postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || resp != "Hello from ChatGPT." || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
		t.Fatalf("text transcription: %d %q %q", code, h.Get("Content-Type"), resp)
	}
	mu.Lock()
	r1 := got[1]
	mu.Unlock()
	if r1.filename != "audio.m4a" || r1.fileType != "audio/mp4" {
		t.Errorf("octet-stream .m4a mapped to (%q, %q), want (audio.m4a, audio/mp4)", r1.filename, r1.fileType)
	}

	body, ctype = makeForm("talk.mp3", "audio/mpeg", []byte("mp3bytes"),
		"model", "codex/codex-transcribe",
		"language", "en",
		"response_format", "verbose_json")
	code, _, resp = postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || !strings.Contains(resp, `"task":"transcribe"`) || !strings.Contains(resp, `"language":"en"`) || !strings.Contains(resp, `"text":"Hello from ChatGPT."`) {
		t.Fatalf("verbose_json transcription: %d %s", code, resp)
	}

	// 4. Empty text (silent audio) + CheckPipeline(PipelineTranscription) succeeds
	mu.Lock()
	replyText = ""
	mu.Unlock()
	chk := s.CheckPipeline(context.Background(), PipelineTranscription)
	if !chk.OK || chk.Model != "codex/codex-transcribe" {
		t.Fatalf("CheckPipeline(transcription) = %+v, want OK with codex/codex-transcribe", chk)
	}

	// 5. Error paths: unsupported response_format, unsupported audio format, translations
	body, ctype = makeForm("a.wav", "audio/wav", silentWAV(time.Second), "model", "codex/codex-transcribe", "response_format", "srt")
	if code, _, resp := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 400 || !strings.Contains(resp, "json (the default), text or verbose_json") {
		t.Fatalf("srt refusal: %d %s", code, resp)
	}

	body, ctype = makeForm("a.flac", "audio/flac", []byte("flac"), "model", "codex/codex-transcribe")
	if code, _, resp := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 400 || !strings.Contains(resp, "wav, mp3, m4a, webm or ogg") {
		t.Fatalf("flac refusal: %d %s", code, resp)
	}

	body, ctype = makeForm("a.wav", "audio/wav", silentWAV(time.Second), "model", "codex/codex-transcribe")
	if code, _, resp := postAudio(t, s, "/v1/audio/translations", ctype, body); code != 400 || !strings.Contains(resp, "no translation") {
		t.Fatalf("translations refusal: %d %s", code, resp)
	}

	// 6. Routing group with codex/codex-transcribe
	if err := provider.SaveGroup(provider.Group{ID: "stt", Name: "STT", Members: []string{"codex/codex-transcribe"}}); err != nil {
		t.Fatal(err)
	}
	if !AudioGroup(catalog.ServesTranscription, "group/stt") {
		t.Fatal("AudioGroup(transcription, group/stt) = false")
	}
	mu.Lock()
	replyText = "Group transcript."
	mu.Unlock()
	body, ctype = makeForm("g.ogg", "audio/ogg", []byte("oggbytes"), "model", "group/stt")
	if code, _, resp := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 200 || resp != `{"text":"Group transcript."}` {
		t.Fatalf("group/stt transcription: %d %s", code, resp)
	}

	// 7. HiddenAPIModels hides from /v1/models and FirstServing while explicit call still works
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.HiddenAPIModels = []string{provider.CodexTranscriber}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if got := FirstServing(catalog.ServesTranscription); got != "" {
		t.Fatalf("FirstServing with codex-transcribe unticked = %q, want empty", got)
	}
	body, ctype = makeForm("h.wav", "audio/wav", silentWAV(time.Second), "model", "codex/codex-transcribe")
	if code, _, resp := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 200 || resp != `{"text":"Group transcript."}` {
		t.Fatalf("explicit call while hidden: %d %s", code, resp)
	}

	// 8. Local alias works end-to-end
	p.HiddenAPIModels = nil
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	st := settings.Load()
	st.ModelIDs = map[string]string{"codex/my-dictation": provider.CodexTranscriber}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	body, ctype = makeForm("alias.wav", "audio/wav", silentWAV(time.Second), "model", "codex/my-dictation")
	if code, _, resp := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 200 || resp != `{"text":"Group transcript."}` {
		t.Fatalf("aliased transcription: %d %s", code, resp)
	}
}

func TestCodexTranscriptionMultiAccountFailover(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	// Even when the primary account has a per-account chat model list,
	// Codex dictation is never barred and fails over to the spare on 429.
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.AccountModels = map[string][]string{"me@example.com": {"gpt-6.3-astra"}}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var tried []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acct := r.Header.Get("chatgpt-account-id")
		mu.Lock()
		tried = append(tried, acct)
		mu.Unlock()
		if acct == "acct-1" {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"detail":"rate limit"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"text":"From spare account."}`)
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = was }()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("model", "codex/codex-transcribe")
	fw, err := mw.CreateFormFile("file", "clip.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(silentWAV(time.Second))
	_ = mw.Close()

	code, _, resp := postAudio(t, New(), "/v1/audio/transcriptions", mw.FormDataContentType(), buf.Bytes())
	if code != 200 || resp != `{"text":"From spare account."}` {
		t.Fatalf("failover transcription: %d %s", code, resp)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(tried, []string{"acct-1", "acct-2"}) {
		t.Fatalf("tried accounts = %v, want [acct-1 acct-2]", tried)
	}
}
