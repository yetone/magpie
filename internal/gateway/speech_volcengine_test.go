package gateway

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// fakeOpenSpeech stands in for openspeech.bytedance.com as the Agent
// Plan's page (www.volcengine.com/docs/82379/2516286) and the APIs it
// links (6561/1598757 HTTP Chunked TTS, 6561/1354869 streaming ASR, read
// 12-05) give it: the TTS answering one JSON object a line, the ASR socket
// in its binary frames. No real Agent Plan was asked here.
type fakeOpenSpeech struct {
	*httptest.Server
	mu      sync.Mutex
	paths   []string
	heads   []http.Header
	bodies  []string
	full    []map[string]any // each ASR full request
	audio   [][]byte         // each ASR's audio, its pieces joined
	pieces  []int
	ttsLine string // a line to answer the next TTS with, its documented answer if ""
	asrFail bool   // the next ASR is answered with an error frame
}

const volcPlanKey = "ark-plan-key"

func newFakeOpenSpeech(t *testing.T) *fakeOpenSpeech {
	f := &fakeOpenSpeech{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.heads = append(f.heads, r.Header.Clone())
		f.mu.Unlock()
		if r.Header.Get("X-Api-Key") != volcPlanKey {
			w.WriteHeader(401)
			io.WriteString(w, `{"code":45000010,"message":"invalid X-Api-Key"}`)
			return
		}
		switch r.URL.Path {
		case "/api/v3/plan/tts/unidirectional":
			f.tts(w, r)
		case "/api/v3/plan/sauc/bigmodel_nostream":
			f.asr(t, w, r)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"code":404,"message":"unexpected path"}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// openSpeechPieces are the two pieces of audio the fake TTS answers with.
var openSpeechPieces = [][]byte{[]byte("ID3\x04piece-one\r\n"), []byte("\xff\xfbpiece-two")}

func (f *fakeOpenSpeech) tts(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.bodies = append(f.bodies, string(body))
	line := f.ttsLine
	f.ttsLine = ""
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if line != "" {
		io.WriteString(w, line+"\n")
		return
	}
	for _, p := range openSpeechPieces {
		io.WriteString(w, `{"code":0,"message":"","data":"`+base64.StdEncoding.EncodeToString(p)+`"}`+"\n")
	}
	io.WriteString(w, `{"code":20000000,"message":"ok","data":null,"usage":{"text_words":7}}`+"\n")
}

// sauFrameOf reads a client frame as the server does: its type, flags,
// sequence and gunzipped payload.
func sauFrameOf(t *testing.T, b []byte) (kind, flags byte, seq int32, payload []byte) {
	t.Helper()
	if len(b) < 12 || b[0] != 0x11 || b[2]&0x0f != sauGzip || b[1]&sauSeq == 0 {
		t.Errorf("frame header % x", b[:min(len(b), 12)])
		return
	}
	kind, flags, seq = b[1]>>4, b[1]&0x0f, int32(binary.BigEndian.Uint32(b[4:]))
	n := binary.BigEndian.Uint32(b[8:])
	if int(n) != len(b)-12 {
		t.Errorf("frame size %d of %d", n, len(b)-12)
		return
	}
	r, err := gzip.NewReader(bytes.NewReader(b[12:]))
	if err != nil {
		t.Errorf("frame payload: %v", err)
		return
	}
	payload, _ = io.ReadAll(r)
	return
}

// serverFrame is a server's answer frame (type 9) or error frame (type
// 15), gzipped JSON.
func serverFrame(kind, flags byte, seq int32, code uint32, payload string) []byte {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	io.WriteString(w, payload)
	w.Close()
	f := []byte{0x11, kind<<4 | flags, sauJSON<<4 | sauGzip, 0}
	if flags&sauSeq != 0 {
		f = binary.BigEndian.AppendUint32(f, uint32(seq))
	}
	if kind == sauError {
		f = binary.BigEndian.AppendUint32(f, code)
	}
	f = binary.BigEndian.AppendUint32(f, uint32(z.Len()))
	return append(f, z.Bytes()...)
}

func (f *fakeOpenSpeech) asr(t *testing.T, w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		t.Errorf("accept: %v", err)
		return
	}
	defer c.CloseNow()
	f.mu.Lock()
	fail := f.asrFail
	f.asrFail = false
	f.mu.Unlock()
	ctx := r.Context()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Errorf("full request: %v", err)
		return
	}
	kind, _, seq, payload := sauFrameOf(t, b)
	var full map[string]any
	if kind != sauFull || seq != 1 || json.Unmarshal(payload, &full) != nil || b[2]>>4 != sauJSON {
		t.Errorf("full request: type %d seq %d %s", kind, seq, payload)
		return
	}
	// answered at once, as the server does, with no text yet
	c.Write(ctx, websocket.MessageBinary, serverFrame(sauAnswer, sauSeq, 1, 0, `{"audio_info":{"duration":0},"result":{"text":""}}`))
	var audio []byte
	pieces, want := 0, int32(2)
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Errorf("audio piece %d: %v", pieces, err)
			return
		}
		kind, flags, seq, p := sauFrameOf(t, b)
		last := flags&sauLast != 0
		if kind != sauAudio || (!last && seq != want) || (last && seq != -want) || b[2]>>4 != 0 {
			t.Errorf("audio piece %d: type %d flags %d seq %d, want %d", pieces, kind, flags, seq, want)
			c.Write(ctx, websocket.MessageBinary, serverFrame(sauError, 0, 0, 45000001, `{"error":"bad sequence"}`))
			return
		}
		audio = append(audio, p...)
		pieces++
		want++
		if last {
			break
		}
	}
	f.mu.Lock()
	f.full, f.audio, f.pieces = append(f.full, full), append(f.audio, audio), append(f.pieces, pieces)
	f.mu.Unlock()
	if fail {
		c.Write(ctx, websocket.MessageBinary, serverFrame(sauError, 0, 0, 45000081, `{"error":"[Invalid audio format] wav header"}`))
		return
	}
	c.Write(ctx, websocket.MessageBinary, serverFrame(sauAnswer, sauSeq|sauLast, -(want-1), 0, `{"audio_info":{"duration":1820},"result":{"additions":{"log_id":"2025"},"text":"欢迎使用喜鹊。","utterances":[]}}`))
	c.Close(websocket.StatusNormalClosure, "")
}

func (f *fakeOpenSpeech) seen() (paths []string, heads []http.Header, bodies []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...), append([]http.Header(nil), f.heads...), append([]string(nil), f.bodies...)
}

// agentPlan saves a Volcengine Agent Plan key, its Ark host a fake that
// counts what reaches it, and points openspeech at the fake.
func agentPlan(t *testing.T) (*Server, *fakeOpenSpeech, func() int) {
	t.Helper()
	fresh(t)
	up := newFakeOpenSpeech(t)
	var mu sync.Mutex
	arkHits := 0
	ark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arkHits++
		mu.Unlock()
		w.WriteHeader(402)
		io.WriteString(w, `{"error":{"code":"BillingRequired","message":"Ark bills this apart"}}`)
	}))
	t.Cleanup(ark.Close)
	u, _ := url.Parse(ark.URL)
	wasHost, wasRoot := isArkHost, openSpeechRoot
	isArkHost = func(h string) bool { return h == strings.ToLower(u.Host) }
	openSpeechRoot = up.URL
	t.Cleanup(func() { isArkHost, openSpeechRoot = wasHost, wasRoot })
	p, err := provider.FromPreset("volcengine")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Key = "volcengine", volcPlanKey
	p.Chat, p.Responses, p.Anthropic = ark.URL+"/api/plan/v3", ark.URL+"/api/plan/v3", ark.URL+"/api/plan"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return New(), up, func() int { mu.Lock(); defer mu.Unlock(); return arkHits }
}

// The Agent Plan names its speech models, and only an Ark host's
// /api/plan is taken for it: not the Coding Plan, not pay-as-you-go, not
// another host with that path (Hank on Discord: the plan's speech models
// weren't listed).
func TestAgentPlanNamesItsSpeech(t *testing.T) {
	fresh(t)
	pr := provider.Preset("volcengine")
	for _, r := range pr.Regions {
		p, err := provider.FromPreset("volcengine")
		if err != nil {
			t.Fatal(err)
		}
		p.Key = "k"
		p.Chat, p.Responses, p.Anthropic = r.Chat, r.Responses, r.Anthropic
		var speak, scribe []string
		for _, m := range p.PlanSpeakers() {
			speak = append(speak, m.ID)
		}
		for _, m := range p.PlanTranscribers() {
			scribe = append(scribe, m.ID)
		}
		tts := volcSpeechResource(p, "doubao-seed-tts-2.0", catalog.ServesSpeech)
		asr := volcSpeechResource(p, "doubao-seed-asr-2.0", catalog.ServesTranscription)
		if r.ID == "agent" {
			if strings.Join(speak, ",") != "doubao-seed-tts-2.0" || strings.Join(scribe, ",") != "doubao-seed-asr-2.0" {
				t.Errorf("Agent Plan speakers %v, transcribers %v", speak, scribe)
			}
			if tts != "seed-tts-2.0" || asr != "volc.seedasr.sauc.duration" {
				t.Errorf("Agent Plan resources %q %q", tts, asr)
			}
			// each model only for its own kind
			if volcSpeechResource(p, "doubao-seed-tts-2.0", catalog.ServesTranscription) != "" || volcSpeechResource(p, "doubao-seed-asr-2.0", catalog.ServesSpeech) != "" || volcSpeechResource(p, "doubao-seed-2.0-pro", catalog.ServesSpeech) != "" {
				t.Error("a model is asked at openspeech for a kind it isn't")
			}
			// the same path at another host is not Ark's plan
			p.Chat, p.Responses, p.Anthropic = "https://relay.example/api/plan/v3", "", ""
			if volcSpeechResource(p, "doubao-seed-tts-2.0", catalog.ServesSpeech) != "" {
				t.Error("a relay's /api/plan is taken for the Agent Plan")
			}
			continue
		}
		if len(speak) != 0 || len(scribe) != 0 || tts != "" || asr != "" {
			t.Errorf("%s: speakers %v, transcribers %v, resources %q %q", r.ID, speak, scribe, tts, asr)
		}
	}
}

// /v1/audio/speech with the Agent Plan's TTS model goes to openspeech's
// plan TTS, never to Ark: signed with the plan's key as X-Api-Key and the
// model's resource, no Bearer; the input in the plan's own voice for an
// OpenAI name, the speed as speech_rate, the instructions as context
// text; and the pieces it answers with joined, a WAV given its header.
func TestAgentPlanSpeaks(t *testing.T) {
	s, up, arkHits := agentPlan(t)
	code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"volcengine/doubao-seed-tts-2.0","input":"欢迎使用喜鹊。","voice":"alloy","instructions":"用开心的语气","speed":1.5}`)
	if code != 200 || string(got) != string(openSpeechPieces[0])+string(openSpeechPieces[1]) || h.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("%d %v %q", code, h, got)
	}
	paths, heads, bodies := up.seen()
	if len(paths) != 1 || paths[0] != "POST /api/v3/plan/tts/unidirectional" {
		t.Fatalf("paths %v", paths)
	}
	hd := heads[0]
	if hd.Get("X-Api-Key") != volcPlanKey || hd.Get("X-Api-Resource-Id") != "seed-tts-2.0" || hd.Get("Authorization") != "" || len(hd.Get("X-Api-Request-Id")) != 36 || !strings.HasPrefix(hd.Get("Content-Type"), "application/json") {
		t.Fatalf("headers %v", hd)
	}
	var sent struct {
		Req struct {
			Text      string         `json:"text"`
			Speaker   string         `json:"speaker"`
			Audio     map[string]any `json:"audio_params"`
			Additions string         `json:"additions"`
		} `json:"req_params"`
	}
	if err := json.Unmarshal([]byte(bodies[0]), &sent); err != nil {
		t.Fatal(err)
	}
	q := sent.Req
	if q.Text != "欢迎使用喜鹊。" || q.Speaker != "zh_female_vv_uranus_bigtts" || q.Audio["format"] != "mp3" || q.Audio["sample_rate"] != float64(24000) || q.Audio["speech_rate"] != float64(50) || q.Additions != `{"context_texts":["用开心的语气"]}` {
		t.Fatalf("sent %s", bodies[0])
	}

	// its own voice, as PCM in a WAV
	code, h, got = postSpeech(t, s, "/v1/audio/speech", `{"model":"volcengine/doubao-seed-tts-2.0","input":"你好","voice":"zh_male_m191_uranus_bigtts","response_format":"wav"}`)
	if code != 200 || h.Get("Content-Type") != "audio/wav" {
		t.Fatalf("%d %v %q", code, h, got)
	}
	if pcm, rate := wavOf(t, got); string(pcm) != string(openSpeechPieces[0])+string(openSpeechPieces[1]) || rate != 24000 {
		t.Fatalf("WAV of %q at %d", pcm, rate)
	}
	_, _, bodies = up.seen()
	if b := bodies[len(bodies)-1]; !strings.Contains(b, `"speaker":"zh_male_m191_uranus_bigtts"`) || !strings.Contains(b, `"format":"pcm"`) || strings.Contains(b, "speech_rate") || strings.Contains(b, "additions") {
		t.Fatalf("sent %s", b)
	}

	// what it doesn't make is turned away before it is asked
	n := len(bodies)
	for body, want := range map[string]string{
		`{"model":"volcengine/doubao-seed-tts-2.0","input":"x","response_format":"flac"}`: "mp3 (the default), opus, wav or pcm",
		`{"model":"volcengine/doubao-seed-tts-2.0","input":"x","stream_format":"sse"}`:    "without stream_format sse",
		`{"model":"volcengine/doubao-seed-tts-2.0","input":" "}`:                          "nothing to read aloud",
	} {
		if code, _, got := postSpeech(t, s, "/v1/audio/speech", body); code != 400 || !strings.Contains(string(got), want) {
			t.Fatalf("%s: %d %s", body, code, got)
		}
	}
	if _, _, bodies = up.seen(); len(bodies) != n {
		t.Fatalf("a refused request was sent: %v", bodies[n:])
	}

	// openspeech's error says why
	up.mu.Lock()
	up.ttsLine = `{"code":45000000,"message":"speaker permission denied: get resource id: access denied"}`
	up.mu.Unlock()
	if code, _, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"volcengine/doubao-seed-tts-2.0","input":"x","voice":"nobody"}`); code != 502 || !strings.Contains(string(got), "speaker permission denied") {
		t.Fatalf("%d %s", code, got)
	}
	if n := arkHits(); n != 0 {
		t.Fatalf("Ark was asked %d times", n)
	}
}

// planAudioForm is a transcription form with the file named name.
func planAudioForm(t *testing.T, name string, audio []byte, fields ...string) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+name+`"`)
	h.Set("Content-Type", "application/octet-stream")
	fw, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(audio)
	for i := 0; i+1 < len(fields); i += 2 {
		mw.WriteField(fields[i], fields[i+1])
	}
	mw.Close()
	return b.Bytes(), mw.FormDataContentType()
}

// /v1/audio/transcriptions with the Agent Plan's ASR model goes over
// openspeech's plan ASR socket, never to Ark: signed as the TTS is, the
// full request first with the WAV's rate, bits and channels and the
// locale, then the file in pieces, each in sequence, the last marked with
// its sequence negated; the server's last answer is given back in
// OpenAI's shapes.
func TestAgentPlanTranscribes(t *testing.T) {
	s, up, arkHits := agentPlan(t)
	pcm := bytes.Repeat([]byte{0x01, 0x80, '\r', '\n', 0xff}, 3000) // 15000 bytes: three pieces
	file := pcmWAV(pcm, 16000)                                      // as a recorder saves it
	body, ctype := planAudioForm(t, "voice.wav", file, "model", "volcengine/doubao-seed-asr-2.0", "language", "zh-CN")
	code, h, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || got != `{"text":"欢迎使用喜鹊。"}` || !strings.HasPrefix(h.Get("Content-Type"), "application/json") {
		t.Fatalf("%d %v %s", code, h, got)
	}
	paths, heads, _ := up.seen()
	if len(paths) != 1 || paths[0] != "GET /api/v3/plan/sauc/bigmodel_nostream" {
		t.Fatalf("paths %v", paths)
	}
	hd := heads[0]
	if hd.Get("X-Api-Key") != volcPlanKey || hd.Get("X-Api-Resource-Id") != "volc.seedasr.sauc.duration" || hd.Get("Authorization") != "" || len(hd.Get("X-Api-Request-Id")) != 36 || hd.Get("X-Api-Connect-Id") == "" || hd.Get("X-Api-Sequence") != "-1" {
		t.Fatalf("headers %v", hd)
	}
	up.mu.Lock()
	full, audio, pieces := up.full[0], up.audio[0], up.pieces[0]
	up.mu.Unlock()
	spec, _ := full["audio"].(map[string]any)
	req, _ := full["request"].(map[string]any)
	if spec["format"] != "wav" || spec["codec"] != "raw" || spec["rate"] != float64(16000) || spec["bits"] != float64(16) || spec["channel"] != float64(1) || spec["language"] != "zh-CN" || req["model_name"] != "bigmodel" {
		t.Fatalf("full request %v", full)
	}
	if !bytes.Equal(audio, file) || pieces != 3 {
		t.Fatalf("audio: %d bytes in %d pieces, sent %d", len(audio), pieces, len(file))
	}

	body, ctype = planAudioForm(t, "voice.mp3", []byte("ID3\x04mp3-bytes"), "model", "volcengine/doubao-seed-asr-2.0", "response_format", "text", "language", "zh")
	if code, h, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 200 || got != "欢迎使用喜鹊。" || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
		t.Fatalf("text: %d %v %s", code, h, got)
	}
	up.mu.Lock()
	spec, _ = up.full[1]["audio"].(map[string]any)
	pieces = up.pieces[1]
	up.mu.Unlock()
	if _, lang := spec["language"]; spec["format"] != "mp3" || lang || pieces != 1 {
		t.Fatalf("mp3 full request %v in %d pieces", spec, pieces)
	}
	// a language by its ISO code is told as the locale Volcengine has it by,
	// one it doesn't list isn't
	for n, c := range [][2]string{{"ja", "ja-JP"}, {"PT", "pt-BR"}, {"sv", ""}, {"yue-CN", "yue-CN"}} {
		body, ctype = planAudioForm(t, "voice.wav", file, "model", "volcengine/doubao-seed-asr-2.0", "language", c[0])
		if code, _, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 200 {
			t.Fatalf("%s: %d %s", c[0], code, got)
		}
		up.mu.Lock()
		spec, _ = up.full[2+n]["audio"].(map[string]any)
		up.mu.Unlock()
		if told, _ := spec["language"].(string); told != c[1] {
			t.Errorf("in %s it is told %q, want %q", c[0], told, c[1])
		}
	}
	body, ctype = planAudioForm(t, "voice.wav", file, "model", "volcengine/doubao-seed-asr-2.0", "response_format", "verbose_json")
	if code, _, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 200 || !strings.Contains(got, `"duration":1.82`) || !strings.Contains(got, `"text":"欢迎使用喜鹊。"`) {
		t.Fatalf("verbose_json: %d %s", code, got)
	}

	// what it doesn't read is turned away before it is asked
	paths, _, _ = up.seen()
	n := len(paths)
	for _, c := range [][3]string{
		{"voice.webm", "/v1/audio/transcriptions", "send wav, pcm, ogg (opus) or mp3"},
		{"voice.wav", "/v1/audio/translations", "no translation"},
	} {
		body, ctype = planAudioForm(t, c[0], file, "model", "volcengine/doubao-seed-asr-2.0")
		if code, _, got := postAudio(t, s, c[1], ctype, body); code != 400 || !strings.Contains(got, c[2]) {
			t.Fatalf("%s %s: %d %s", c[0], c[1], code, got)
		}
	}
	body, ctype = planAudioForm(t, "voice.wav", file, "model", "volcengine/doubao-seed-asr-2.0", "response_format", "srt")
	if code, _, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 400 || !strings.Contains(got, "json (the default), text or verbose_json") {
		t.Fatalf("srt: %d %s", code, got)
	}
	if paths, _, _ = up.seen(); len(paths) != n {
		t.Fatalf("a refused request was sent: %v", paths[n:])
	}

	// openspeech's error frame says why
	up.mu.Lock()
	up.asrFail = true
	up.mu.Unlock()
	body, ctype = planAudioForm(t, "voice.wav", file, "model", "volcengine/doubao-seed-asr-2.0")
	if code, _, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body); code != 502 || !strings.Contains(got, "45000081") || !strings.Contains(got, "Invalid audio format") {
		t.Fatalf("error frame: %d %s", code, got)
	}
	if n := arkHits(); n != 0 {
		t.Fatalf("Ark was asked %d times", n)
	}
}
