package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// callVendor is a vendor with an OpenAI Realtime API and Gemini Live. It keeps
// every frame it was sent and answers as say has it ("close 1011" ends the
// session with that code). At /v1/realtime and at
// OpenRouter's address it takes what OpenAI does now and refuses its beta
// (callVoiceRefusal); at DashScope's, what DashScope does
// (callDashScopeRefusal).
type callVendor struct {
	mu     sync.Mutex
	opened []*http.Request
	frames []string
	taken  []string      // the sessions of the session.updates it didn't refuse
	closed chan struct{} // one for each session that ended
	say    func(frame string) []string
}

// callVoiceRefusal is what OpenAI answers a session.update it doesn't take
// with, "" for one it does: its RealtimeSessionCreateRequestGA has a type
// and none of the beta's fields, and a voice is refused, with all that came
// with it, once the model has spoken.
func callVoiceRefusal(frame string, spoke bool) string {
	refuse := func(code, field string) string {
		return `{"type":"error","error":{"type":"invalid_request_error","code":"` + code + `","message":"refused","param":"` + field + `"}}`
	}
	sess := gjson.Get(frame, "session")
	if sess.Get("type").String() != "realtime" {
		return refuse("missing_required_parameter", "session.type")
	}
	for f := range sess.Map() {
		if !slices.Contains([]string{"type", "output_modalities", "instructions", "audio", "tools", "tool_choice"}, f) {
			return refuse("unknown_parameter", "session."+f)
		}
	}
	if spoke && sess.Get("audio.output.voice").Exists() {
		return refuse("cannot_update_voice", "session.audio.output.voice")
	}
	return ""
}

// callDashScopeRefusal is callVoiceRefusal for DashScope: an update with a
// field outside the client events of Qwen-Omni-Realtime and
// Qwen-Audio-Realtime, or a value they don't list, is refused whole.
func callDashScopeRefusal(frame, model string) string {
	refuse := func(field string) string {
		return `{"type":"error","error":{"type":"invalid_request_error","code":"invalid_value","message":"refused","param":"session.` + field + `"}}`
	}
	omni := strings.Contains(model, "omni")
	for f, v := range gjson.Get(frame, "session").Map() {
		switch f {
		case "modalities", "instructions":
		case "turn_detection":
			for k := range v.Map() {
				if !slices.Contains([]string{"type", "threshold", "silence_duration_ms"}, k) {
					return refuse(f + "." + k)
				}
			}
		case "input_audio_format", "output_audio_format":
			if v.String() != "pcm" {
				return refuse(f)
			}
		case "input_audio_transcription":
			if !omni || v.Raw != `{"model":"qwen3-asr-flash-realtime"}` {
				return refuse(f)
			}
		case "tools":
			for _, tool := range v.Array() {
				if tool.Get("type").String() != "function" || tool.Get("function.name").String() == "" {
					return refuse(f)
				}
			}
		default: // a voice too: the page's names are none of its own
			return refuse(f)
		}
	}
	return ""
}

func (u *callVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if strings.HasPrefix(r.URL.Path, "/ws/google.ai.generativelanguage.") {
		key = r.Header.Get("x-goog-api-key")
	} else if !slices.Contains([]string{"/v1/realtime", "/api/alpha/realtime", "/api-ws/v1/realtime"}, r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	if key != "sk-voice" {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
		return
	}
	u.mu.Lock()
	u.opened = append(u.opened, r.Clone(context.Background()))
	u.mu.Unlock()
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { u.closed <- struct{}{} }()
	defer c.CloseNow()
	c.SetReadLimit(32 << 20)
	ctx := context.Background()
	current, spoke := strings.HasSuffix(r.URL.Path, "/realtime") && !strings.HasPrefix(r.URL.Path, "/api-ws/"), false
	if current && r.Header.Get("OpenAI-Beta") != "" {
		// the handshake is taken, and then the session closed
		c.Write(ctx, websocket.MessageText, []byte(`{"type":"error","error":{"type":"invalid_request_error","code":"beta_api_shape_disabled","message":"refused"}}`))
		c.Close(4000, "invalid_request_error.beta_api_shape_disabled")
		return
	}
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		u.mu.Lock()
		u.frames = append(u.frames, string(b))
		u.mu.Unlock()
		says := u.say(string(b))
		if gjson.GetBytes(b, "type").String() == "session.update" {
			no := callVoiceRefusal(string(b), spoke)
			if !current {
				no = callDashScopeRefusal(string(b), r.URL.Query().Get("model"))
			}
			if no != "" {
				says = []string{no}
			} else {
				u.mu.Lock()
				u.taken = append(u.taken, gjson.GetBytes(b, "session").Raw)
				u.mu.Unlock()
			}
		}
		for _, a := range says {
			if n, ok := strings.CutPrefix(a, "close "); ok {
				code, _ := strconv.Atoi(n)
				c.Close(websocket.StatusCode(code), "org-SECRET may not")
				return
			}
			spoke = spoke || strings.Contains(a, "audio.delta")
			if c.Write(ctx, websocket.MessageText, []byte(a)) != nil {
				return
			}
		}
	}
}

func (u *callVendor) sent() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.frames)
}

// waitTaken waits for the nth session.update the vendor took.
func (u *callVendor) waitTaken(t *testing.T, n int) gjson.Result {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		u.mu.Lock()
		taken := slices.Clone(u.taken)
		u.mu.Unlock()
		if len(taken) >= n {
			return gjson.Parse(taken[n-1])
		}
	}
	t.Fatalf("the vendor didn't take %d session.updates; it was sent %q", n, u.sent())
	return gjson.Result{}
}

func (u *callVendor) sessions() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.opened)
}

// waitSent waits until a frame the vendor was sent has part in it.
func (u *callVendor) waitSent(t *testing.T, part string) string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for _, f := range u.sent() {
			if strings.Contains(f, part) {
				return f
			}
		}
	}
	t.Fatalf("the vendor was never sent %q, only %q", part, u.sent())
	return ""
}

func (u *callVendor) waitClosed(t *testing.T) {
	t.Helper()
	select {
	case <-u.closed:
	case <-time.After(30 * time.Second):
		t.Fatal("the vendor's session never ended")
	}
}

const (
	callVoiceOpenAI = "oa/gpt-realtime"
	callVoiceGemini = "gem/gemini-2.5-flash-native-audio-preview"
)

// callVoiceOpenAISays answers as the Realtime API does.
func callVoiceOpenAISays(frame string) []string {
	switch gjson.Get(frame, "type").String() {
	case "input_audio_buffer.append":
		return []string{
			`{"type":"input_audio_buffer.speech_started"}`,
			`{"type":"conversation.item.input_audio_transcription.completed","transcript":"check Tokyo weather"}`,
			`{"type":"response.function_call_arguments.done","call_id":"fc_1","name":"weather","arguments":"{\"city\":\"Tokyo\"}"}`,
		}
	case "response.create":
		return []string{
			`{"type":"response.output_audio.delta","delta":"AQACAA=="}`,
			`{"type":"response.output_audio_transcript.delta","delta":"Sunny 22C"}`,
			`{"type":"response.done","response":{"status":"completed","usage":{"input_tokens":100,"output_tokens":20,"input_token_details":{"cached_tokens":40}}}}`,
		}
	}
	return nil
}

// callVoiceGeminiSays answers as Gemini Live does.
func callVoiceGeminiSays(frame string) []string {
	if !gjson.Get(frame, "clientContent.turnComplete").Bool() {
		return nil
	}
	return []string{
		`{"serverContent":{"modelTurn":{"parts":[{"text":"Hello Gemini Live"},{"inlineData":{"mimeType":"audio/pcm;rate=24000","data":"BQAGAA=="}}]}}}`,
		`{"usageMetadata":{"promptTokenCount":70,"responseTokenCount":9,"thoughtsTokenCount":1},"serverContent":{"turnComplete":true}}`,
	}
}

// callVoicePage is a page's call on a gateway with both vendors.
type callVoicePage struct {
	u          *callVendor
	s          *Server
	ts         *httptest.Server
	art        string
	page, tok  string
	callID, ws string
	micRate    int    // what the shell is told to record at
	up         string // the vendor's address
}

func callVoiceServe(t *testing.T, say func(string) []string) *callVoicePage {
	t.Helper()
	fresh(t)
	u := &callVendor{closed: make(chan struct{}, 16), say: say}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	for _, p := range []provider.Provider{
		{ID: "oa", Name: "OA", Key: "sk-voice", Chat: up.URL + "/v1", Models: []string{"gpt-realtime"}},
		{ID: "gem", Name: "Gem", Key: "sk-voice", Gemini: up.URL + "/v1beta", Models: []string{"gemini-2.5-flash-native-audio-preview"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"call": {"voice": "buttery"}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Voice</title><p>rt</p>"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	v := &callVoicePage{u: u, art: a.ID, up: up.URL}
	if v.page, err = artifact.PageToken(a.ID); err != nil {
		t.Fatal(err)
	}
	if v.tok, err = artifact.ShellToken(a.ID); err != nil {
		t.Fatal(err)
	}
	v.s, v.ts = sockServer(t)
	t.Cleanup(func() {
		v.s.realtimes.end()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		v.s.realtimes.wait(ctx)
	})
	was := artifactSamples
	artifactSamples = newMinuteLimit(artifactSampleMost)
	t.Cleanup(func() { artifactSamples = was })
	return v
}

// start starts the call and gives its answer.
func (v *callVoicePage) start(t *testing.T, more map[string]any) gjson.Result {
	t.Helper()
	body := map[string]any{"t": v.tok, "op": "start", "prompt": "Be helpful"}
	for k, x := range more {
		body[k] = x
	}
	rr := postLocalJSON(t, v.ts.Config.Handler, "/a/"+v.art+"/_api/call", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rr.Code, rr.Body)
	}
	got := gjson.Parse(rr.Body.String())
	v.callID, v.ws, v.micRate = got.Get("callId").String(), got.Get("wsPath").String(), int(got.Get("micRate").Int())
	return got
}

func (v *callVoicePage) dial(t *testing.T, tok string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	return rtDial(t, v.ts, v.ws+"?t="+tok+"&callId="+v.callID, nil)
}

// open starts a call to model and opens its voice.
func (v *callVoicePage) open(t *testing.T, model string, more map[string]any) *websocket.Conn {
	t.Helper()
	if more == nil {
		more = map[string]any{}
	}
	more["model"] = model
	if got := v.start(t, more); got.Get("mode").String() != "realtime" || !strings.HasSuffix(v.ws, "/_api/call/ws") {
		t.Fatalf("started %s", got)
	}
	c, res, err := v.dial(t, v.tok)
	if err != nil {
		t.Fatalf("%v %v", err, res)
	}
	c.SetReadLimit(32 << 20)
	if ev := callVoiceUntil(t, c, "ready"); ev.Get("model").String() != model {
		t.Fatalf("ready %s", ev)
	}
	return c
}

// callVoiceUntil reads the shell's events up to one of kind.
func callVoiceUntil(t *testing.T, c *websocket.Conn, kind string) gjson.Result {
	t.Helper()
	for {
		_, b := rtRead(t, c)
		if ev := gjson.Parse(b); ev.Get("type").String() == kind {
			return ev
		}
	}
}

func callVoiceSend(t *testing.T, c *websocket.Conn, ev map[string]any) {
	t.Helper()
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	rtSend(t, c, websocket.MessageText, string(b))
}

// callVoiceEnds waits for the shell's socket to end.
func callVoiceEnds(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("the call's voice never ended")
			}
			return
		}
	}
}

// callVoiceUsage waits for n of the calls' records.
func callVoiceUsage(t *testing.T, n int) []usage.Record {
	t.Helper()
	var recs []usage.Record
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if recs = usage.Load(time.Time{}); len(recs) >= n {
			break
		}
	}
	return recs
}

func TestPhase11CallRealtimeOpenAIAndBargeInAndTools(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	got := v.start(t, map[string]any{"voice": "airy", "model": callVoiceOpenAI, "tools": []map[string]any{{"name": "weather", "description": "Get weather", "inputSchema": map[string]any{"type": "object"}}}})
	if got.Get("mode").String() != "realtime" || got.Get("protocol").String() != callProtoOpenAIRealtime {
		t.Fatalf("started %s", got)
	}
	// the page's own token opens no voice
	if _, res, err := v.dial(t, v.page); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("the page's token: %v %v", err, res)
	}
	c, res, err := v.dial(t, v.tok)
	if err != nil {
		t.Fatalf("%v %v", err, res)
	}
	callVoiceUntil(t, c, "ready")
	callVoiceSend(t, c, map[string]any{"type": "audio", "data": "AAABAA=="})
	callVoiceUntil(t, c, "interrupt")
	if ev := callVoiceUntil(t, c, "user"); ev.Get("text").String() != "check Tokyo weather" {
		t.Fatalf("user %s", ev)
	}
	if ev := callVoiceUntil(t, c, "tool"); ev.Get("id").String() != "fc_1" || ev.Get("name").String() != "weather" {
		t.Fatalf("tool %s", ev)
	}
	callVoiceSend(t, c, map[string]any{"type": "interrupt"})
	callVoiceSend(t, c, map[string]any{"type": "toolResult", "id": "fc_1", "name": "weather", "content": `{"tempC":22}`})
	if ev := callVoiceUntil(t, c, "audio"); ev.Get("data").String() != "AQACAA==" {
		t.Fatalf("audio %s", ev)
	}
	if ev := callVoiceUntil(t, c, "word"); ev.Get("word").String() != "Sunny" {
		t.Fatalf("word %s", ev)
	}
	if ev := callVoiceUntil(t, c, "reply"); ev.Get("text").String() != "Sunny 22C" {
		t.Fatalf("reply %s", ev)
	}
	if sess := v.u.waitTaken(t, 1); sess.Get("audio.output.voice").String() != "shimmer" || sess.Get("tools.0.name").String() != "weather" {
		t.Fatalf("the session asked for: %s", sess)
	}
	v.u.waitSent(t, `"response.cancel"`)
}

// OpenAI ended the beta of its Realtime API on 2026-05-12: a session that
// asks for it is closed. A call asks for the API as it is now, and goes on:
// what is said is heard, written down and answered aloud.
func TestCallVoiceOpenAICurrentAPI(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	c := v.open(t, callVoiceOpenAI, map[string]any{"language": "ja"})
	sess := v.u.waitTaken(t, 1)
	for at, want := range map[string]string{
		"type":                            `"realtime"`,
		"output_modalities":               `["audio"]`,
		"audio.input.format":              `{"rate":24000,"type":"audio/pcm"}`,
		"audio.output.format":             `{"rate":24000,"type":"audio/pcm"}`,
		"audio.input.turn_detection.type": `"server_vad"`,
		"audio.input.transcription":       `{"model":"gpt-transcribe"}`,
		"audio.output.voice":              `"alloy"`,
		"tools":                           "",
	} {
		if got := sess.Get(at).Raw; got != want {
			t.Errorf("%s is %s, not %s", at, got, want)
		}
	}
	if in := sess.Get("instructions").String(); !strings.Contains(in, "Be helpful") || !strings.Contains(in, "ja") {
		t.Errorf("instructions %q", in)
	}
	v.u.mu.Lock()
	beta := v.u.opened[0].Header.Get("OpenAI-Beta")
	v.u.mu.Unlock()
	if beta != "" {
		t.Errorf("OpenAI-Beta: %s", beta)
	}
	callVoiceSend(t, c, map[string]any{"type": "audio", "data": "AAABAA=="})
	if ev := callVoiceUntil(t, c, "user"); ev.Get("text").String() != "check Tokyo weather" {
		t.Errorf("user %s", ev)
	}
	callVoiceSend(t, c, map[string]any{"type": "commit"})
	callVoiceUntil(t, c, "audio")
	if ev := callVoiceUntil(t, c, "reply"); ev.Get("text").String() != "Sunny 22C" {
		t.Errorf("reply %s", ev)
	}
}

// OpenAI refuses the whole of an update that names a voice once the model
// has spoken. A page's new language, and a turn it holds, still get there.
func TestCallVoiceSettingsOnceItSpoke(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	c := v.open(t, callVoiceOpenAI, nil)
	v.u.waitTaken(t, 1)
	callVoiceSend(t, c, map[string]any{"type": "config", "voice": "airy"})
	if sess := v.u.waitTaken(t, 2); sess.Get("audio.output.voice").String() != "shimmer" {
		t.Errorf("a new voice before it spoke: %s", sess)
	}
	callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
	callVoiceUntil(t, c, "reply")
	callVoiceSend(t, c, map[string]any{"type": "config", "voice": "rounded", "language": "fr"})
	if sess := v.u.waitTaken(t, 3); !strings.Contains(sess.Get("instructions").String(), "fr") {
		t.Errorf("a new language: %s", sess)
	}
	callVoiceSend(t, c, map[string]any{"type": "holdTurn", "held": true})
	if vad := v.u.waitTaken(t, 4).Get("audio.input.turn_detection"); vad.Raw != "null" {
		t.Errorf("a held turn's detection: %q", vad.Raw)
	}
}

// Each other vendor on the Realtime API is asked as its own docs have it:
// DashScope in a shape of its own (callDashScopeRefusal) and at 16 kHz,
// OpenRouter in OpenAI's current one, with the transcript and the voice
// only of a model that takes them.
func TestCallVoiceOtherVendors(t *testing.T) {
	const flat, now = `{"modalities":["text","audio"],"input_audio_format":"pcm","output_audio_format":"pcm"}`,
		`{"type":"realtime","output_modalities":["audio"]}`
	for _, tc := range []struct {
		model, path, beta, sess, heard, voice string
		micRate                               int
	}{
		{"ds/qwen3-omni-flash-realtime", "/api-ws/v1/realtime", "realtime=v1", flat, "", "", 16000},
		{"ds/qwen-audio-3.0-realtime-plus", "/api-ws/v1/realtime", "realtime=v1", flat, "", "", 16000},
		{"or/openai/gpt-realtime-2.1", "/api/alpha/realtime", "", now, `{"model":"gpt-transcribe"}`, `"shimmer"`, 24000},
		{"or/elevenlabs/realtime-v1-mini", "/api/alpha/realtime", "", now, `{}`, "", 24000},
		{"or/qwen/qwen-audio-3.1-realtime-plus", "/api/alpha/realtime", "", now, "", "", 24000},
	} {
		t.Run(tc.model, func(t *testing.T) {
			v := callVoiceServe(t, func(frame string) []string {
				if tc.beta == "" || gjson.Get(frame, "type").String() != "response.create" {
					return callVoiceOpenAISays(frame)
				}
				// the beta's names, which DashScope's events have
				return []string{
					`{"type":"response.audio.delta","delta":"AQACAA=="}`,
					`{"type":"response.audio_transcript.delta","delta":"Sunny 22C"}`,
					`{"type":"response.done","response":{"status":"completed"}}`,
				}
			})
			addr := strings.TrimPrefix(v.up, "http://")
			v.s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			}}}
			id, model, _ := strings.Cut(tc.model, "/")
			p := provider.Provider{ID: id, Name: id, Key: "sk-voice", Chat: "http://openrouter.ai/api/v1", Models: []string{model}}
			if id == "ds" {
				p.Chat = "http://dashscope.aliyuncs.com/compatible-mode/v1"
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			c := v.open(t, tc.model, map[string]any{"voice": "airy", "tools": []map[string]any{{"name": "weather", "description": "Get weather"}}})
			if v.micRate != tc.micRate {
				t.Errorf("the shell records at %d, not %d", v.micRate, tc.micRate)
			}
			sess := v.u.waitTaken(t, 1)
			for at, want := range gjson.Parse(tc.sess).Map() {
				if got := sess.Get(at).Raw; got != want.Raw {
					t.Errorf("%s is %s, not %s", at, got, want.Raw)
				}
			}
			if got := sess.Get("audio.input.transcription").Raw; got != tc.heard {
				t.Errorf("transcription %s, not %s", got, tc.heard)
			}
			if got := sess.Get("audio.output.voice").Raw; got != tc.voice {
				t.Errorf("voice %s, not %s", got, tc.voice)
			}
			v.u.mu.Lock()
			opened := v.u.opened[0]
			v.u.mu.Unlock()
			if got := opened.Header.Get("OpenAI-Beta"); got != tc.beta || opened.URL.Path != tc.path {
				t.Errorf("opened %s with OpenAI-Beta %q", opened.URL.Path, got)
			}
			callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
			callVoiceUntil(t, c, "audio")
			if ev := callVoiceUntil(t, c, "reply"); ev.Get("text").String() != "Sunny 22C" {
				t.Errorf("reply %s", ev)
			}
		})
	}
}

// Which vendors take OpenAI's current API, and what writes the viewer's
// words down: never a model the user turned off.
func TestCallVoiceCurrentAPI(t *testing.T) {
	fresh(t)
	at := func(base, model string) *realtimeCallTarget {
		return &realtimeCallTarget{Protocol: callProtoOpenAIRealtime, Provider: provider.Provider{ID: "p", Chat: base}, Model: model}
	}
	for _, tc := range []struct {
		base, model string
		now         bool
		heard       string
	}{
		{"https://api.openai.com/v1", "gpt-realtime-2.1", true, "gpt-transcribe"},
		{"https://api.openai.com/v1", "ft-realtime", true, "gpt-transcribe"},
		{"https://r.openai.azure.com/openai/v1", "my-realtime", true, "whisper-1"},
		{"https://relay.example/v1", "gpt-realtime", true, "gpt-transcribe"},
		{"https://relay.example/v1", "openai/gpt-realtime", true, "gpt-transcribe"},
		{"https://relay.example/v1", "step-realtime", false, "whisper-1"},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen3-omni-flash-realtime", false, "qwen3-asr-flash-realtime"},
	} {
		got := at(tc.base, tc.model)
		if got.currentAPI() != tc.now || got.transcription()["model"] != tc.heard {
			t.Errorf("%s at %s: current %v, heard by %v", tc.model, tc.base, got.currentAPI(), got.transcription())
		}
	}
	if err := provider.SetDisabledModels([]string{"p/gpt-transcribe", "p/qwen3-asr-flash-realtime"}); err != nil {
		t.Fatal(err)
	}
	for base, model := range map[string]string{
		"https://api.openai.com/v1":                         "gpt-realtime",
		"https://dashscope.aliyuncs.com/compatible-mode/v1": "qwen3-omni-flash-realtime",
	} {
		if got := at(base, model).transcription(); got != nil {
			t.Errorf("%s with its model off: %v", model, got)
		}
	}
}

// The session each vendor is asked for, whole. DashScope's has PCM at 16 kHz
// under its own name, a tool inside "function", its own transcriber and no
// OpenAI voice, as its client events have it; everyone else's is as it was.
func TestCallVoiceSessions(t *testing.T) {
	fresh(t)
	const (
		nested = `"tools":[{"function":{"description":"Get weather","name":"weather","parameters":{"properties":{},"type":"object"}},"type":"function"}]`
		plain  = `"tools":[{"description":"Get weather","name":"weather","parameters":{"properties":{},"type":"object"},"type":"function"}]`
		vad    = `"turn_detection":{"prefix_padding_ms":300,"silence_duration_ms":500,"threshold":0.5,"type":"server_vad"}`
		dash   = `"turn_detection":{"silence_duration_ms":500,"threshold":0.5,"type":"server_vad"}`
		pcm    = `"format":{"rate":24000,"type":"audio/pcm"}`

		openAI = `{"audio":{"input":{` + pcm + `,"transcription":{"model":"gpt-transcribe"},` + vad + `},"output":{` + pcm + `,"voice":"shimmer"}},"instructions":"Be helpful","output_modalities":["audio"],` + plain + `,"type":"realtime"}`
		beta   = `{"input_audio_format":"pcm16","input_audio_transcription":{"model":"whisper-1"},"instructions":"Be helpful","modalities":["text","audio"],"output_audio_format":"pcm16",` + plain + `,` + vad + `,"voice":"shimmer"}`
		omni   = `{"input_audio_format":"pcm","input_audio_transcription":{"model":"qwen3-asr-flash-realtime"},"instructions":"Be helpful","modalities":["text","audio"],"output_audio_format":"pcm",` + nested + `,` + dash + `}`
		audio  = `{"input_audio_format":"pcm","instructions":"Be helpful","modalities":["text","audio"],"output_audio_format":"pcm",` + nested + `,` + dash + `}`
	)
	const ds, magpie = "https://dashscope.aliyuncs.com/compatible-mode/v1", "http://192.168.1.9:3425/v1"
	for _, tc := range []struct {
		preset, base, model string
		micRate             int
		want                string
	}{
		{"", "https://api.openai.com/v1", "gpt-realtime-2.1", 24000, openAI},
		{"", "https://relay.example/v1", "gpt-realtime", 24000, openAI},
		{"", "https://openrouter.ai/api/v1", "openai/gpt-realtime", 24000, openAI},
		{"", "https://me.openai.azure.com/openai/v1", "my-voice", 24000, strings.Replace(openAI, "gpt-transcribe", "whisper-1", 1)},
		{"", "https://relay.example/v1", "step-realtime", 24000, beta},
		{provider.RemoteMagpiePreset, magpie, "oa/gpt-realtime", 24000, openAI},
		{provider.RemoteMagpiePreset, magpie, "step/step-realtime", 24000, beta},
		{"", ds, "qwen3-omni-flash-realtime", 16000, omni},
		{"", ds, "qwen3.5-omni-plus-realtime", 16000, omni},
		{"", ds, "qwen-audio-3.0-realtime-plus", 16000, audio},
		{provider.RemoteMagpiePreset, magpie, "ds/qwen3-omni-flash-realtime", 16000, omni},
	} {
		target := &realtimeCallTarget{Protocol: callProtoOpenAIRealtime, Provider: provider.Provider{ID: "p", Preset: tc.preset, Chat: tc.base}, Model: tc.model}
		b := &callBridge{target: target, cs: &callSession{prompt: "Be helpful", voice: "airy", tools: []callToolDef{{Name: "weather", Description: "Get weather"}}}}
		got, err := json.Marshal(b.setup())
		if err != nil {
			t.Fatal(err)
		}
		if want := `{"session":` + tc.want + `,"type":"session.update"}`; string(got) != want {
			t.Errorf("%s at %s is asked for\n%s\nnot\n%s", tc.model, tc.base, got, want)
		}
		if target.micRate() != tc.micRate {
			t.Errorf("%s at %s listens at %d", tc.model, tc.base, target.micRate())
		}
		b.cs.held = true
		held, _ := json.Marshal(b.sessionUpdate())
		if at := gjson.GetManyBytes(held, "session.turn_detection", "session.audio.input.turn_detection"); at[0].Raw+at[1].Raw != "null" {
			t.Errorf("%s at %s, a held turn: %s", tc.model, tc.base, held)
		}
	}
}

func TestPhase11CallRealtimeGeminiLiveAndPipelineFallback(t *testing.T) {
	v := callVoiceServe(t, callVoiceGeminiSays)
	c := v.open(t, callVoiceGemini, nil)
	callVoiceSend(t, c, map[string]any{"type": "audio", "data": "AAABAA=="})
	v.u.waitSent(t, `"mediaChunks"`)
	callVoiceSend(t, c, map[string]any{"type": "text", "text": "ping"})
	callVoiceUntil(t, c, "audio")
	if ev := callVoiceUntil(t, c, "reply"); ev.Get("text").String() != "Hello Gemini Live" {
		t.Fatalf("reply %s", ev)
	}
	for _, id := range []string{"oa", "gem"} {
		if err := provider.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	if got := v.start(t, nil); got.Get("mode").String() != "pipeline" {
		t.Fatalf("with no realtime model: %s", got)
	}
}

// With secrets kept, nothing a call says goes out with one in it, in
// either protocol: its prompt, the viewer's text, a tool's result. What
// comes back has the value again, the whole of it in the reply, though the
// vendor cut its placeholder in two.
func TestCallVoiceMasked(t *testing.T) {
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	said := func(frame string) (string, bool) {
		for _, at := range []string{"item.content.0.text", "clientContent.turns.0.parts.0.text"} {
			if s := gjson.Get(frame, at).String(); strings.HasPrefix(s, "key ") {
				return strings.TrimPrefix(s, "key "), true
			}
		}
		return "", false
	}
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for _, model := range []string{callVoiceOpenAI, callVoiceGemini} {
		t.Run(model, func(t *testing.T) {
			v := callVoiceServe(t, func(frame string) []string {
				s, ok := said(frame)
				if !ok {
					return nil
				}
				if model == callVoiceGemini {
					return []string{`{"serverContent":{"modelTurn":{"parts":[{"text":` + q("got "+s) + `}]},"turnComplete":true}}`}
				}
				return []string{
					`{"type":"response.output_audio_transcript.delta","delta":` + q("got "+s[:len(s)/2]) + `}`,
					`{"type":"response.output_audio_transcript.delta","delta":` + q(s[len(s)/2:]) + `}`,
					`{"type":"response.output_audio_transcript.done","transcript":` + q("got "+s) + `}`,
					`{"type":"response.done","response":{"status":"completed"}}`,
				}
			})
			if err := settings.Save(settings.Settings{Redact: true}); err != nil {
				t.Fatal(err)
			}
			c := v.open(t, model, map[string]any{"prompt": "the prompt's " + secret})
			callVoiceSend(t, c, map[string]any{"type": "text", "text": "key " + secret})
			if ev := callVoiceUntil(t, c, "reply"); ev.Get("text").String() != "got "+secret {
				t.Errorf("the reply didn't get the value back: %s", ev)
			}
			callVoiceSend(t, c, map[string]any{"type": "text", "note": true, "text": "a note's " + secret})
			callVoiceSend(t, c, map[string]any{"type": "toolResult", "id": "fc_9", "name": "weather", "content": `{"key":"` + secret + `"}`})
			v.u.waitSent(t, "fc_9")
			for _, part := range []string{"the prompt's ", "a note's ", "key "} {
				v.u.waitSent(t, part)
			}
			for _, f := range v.u.sent() {
				if strings.Contains(f, secret) {
					t.Errorf("the vendor was sent %s", f)
				}
			}
		})
	}
}

// A model the user turned off takes no call, asked for by name or not, and
// neither does one of a provider that is off.
func TestCallVoiceModelOff(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	if err := provider.SetDisabledModels([]string{callVoiceOpenAI}); err != nil {
		t.Fatal(err)
	}
	for _, asked := range []string{callVoiceOpenAI, ""} {
		if got := v.start(t, map[string]any{"model": asked}); got.Get("protocol").String() == callProtoOpenAIRealtime {
			t.Errorf("asked for %q: %s", asked, got)
		}
	}
	if err := provider.SetDisabledModels([]string{callVoiceOpenAI, callVoiceGemini}); err != nil {
		t.Fatal(err)
	}
	if got := v.start(t, nil); got.Get("mode").String() != "pipeline" {
		t.Errorf("both off: %s", got)
	}
	// turned off once the call was started: its voice isn't opened
	if err := provider.SetDisabledModels(nil); err != nil {
		t.Fatal(err)
	}
	v.start(t, map[string]any{"model": callVoiceOpenAI})
	if err := provider.SetDisabledModels([]string{callVoiceOpenAI}); err != nil {
		t.Fatal(err)
	}
	if _, res, err := v.dial(t, v.tok); err == nil || res == nil || res.StatusCode != http.StatusBadGateway {
		t.Errorf("opened with its model off: %v %v", err, res)
	}
	if n := v.u.sessions(); n != 0 {
		t.Errorf("the vendor was asked for %d sessions", n)
	}
}

// A provider kept to some agents (provider.SetOnlyAgents) takes no page's
// call: the next provider with a voice does, asked for by name or not.
func TestCallVoiceOfAProviderKeptToOthers(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	pid, _, _ := strings.Cut(callVoiceOpenAI, "/")
	if err := provider.SetOnlyAgents(pid, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	for _, asked := range []string{callVoiceOpenAI, ""} {
		if got := v.start(t, map[string]any{"model": asked}); got.Get("protocol").String() == callProtoOpenAIRealtime {
			t.Errorf("asked for %q: %s", asked, got)
		}
	}
	// pages among its agents: it takes the call again
	if err := provider.SetOnlyAgents(pid, []string{"claude", SampleAgent}); err != nil {
		t.Fatal(err)
	}
	if got := v.start(t, map[string]any{"model": callVoiceOpenAI}); got.Get("protocol").String() != callProtoOpenAIRealtime {
		t.Errorf("with pages among its agents: %s", got)
	}
}

// Each turn of a call's voice counts with the page's other calls to a
// model, and what a page sends beside them is bounded too.
func TestCallVoiceTurnsAreCounted(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	artifactSamples = newMinuteLimit(3)
	c := v.open(t, callVoiceOpenAI, nil) // the first
	for range 2 {
		callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
		callVoiceUntil(t, c, "reply")
	}
	for _, ev := range []map[string]any{{"type": "text", "text": "once more"}, {"type": "commit"}, {"type": "toolResult", "id": "x", "content": "1"}} {
		callVoiceSend(t, c, ev)
		if e := callVoiceUntil(t, c, "error"); e.Get("code").String() != "rate_limited" {
			t.Errorf("%v: %s", ev, e)
		}
	}
	for range artifactCallAsidesMost {
		callVoiceSend(t, c, map[string]any{"type": "text", "note": true, "text": "a note"})
	}
	callVoiceSend(t, c, map[string]any{"type": "config", "language": "ja"})
	if e := callVoiceUntil(t, c, "error"); e.Get("code").String() != "rate_limited" {
		t.Errorf("past the notes: %s", e)
	}
	turns := 0
	for _, f := range v.u.sent() {
		if gjson.Get(f, "type").String() == "response.create" {
			turns++
		}
		if strings.Contains(f, "once more") {
			t.Errorf("sent past the limit: %s", f)
		}
	}
	if turns != 2 {
		t.Errorf("the model was asked %d times", turns)
	}
}

// What a call's voice cost is in Usage, under the artifacts' agent.
func TestCallVoiceUsage(t *testing.T) {
	for _, tc := range []struct {
		model              string
		say                func(string) []string
		in, cached, output int
	}{
		{callVoiceOpenAI, callVoiceOpenAISays, 60, 40, 20},
		{callVoiceGemini, callVoiceGeminiSays, 70, 0, 10},
	} {
		t.Run(tc.model, func(t *testing.T) {
			v := callVoiceServe(t, tc.say)
			c := v.open(t, tc.model, nil)
			callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
			callVoiceUntil(t, c, "reply")
			recs := callVoiceUsage(t, 1)
			if len(recs) != 1 {
				t.Fatalf("records %+v", recs)
			}
			r := recs[0]
			if r.Agent != SampleAgent || r.Operation != "realtime" || r.Provider+"/"+r.Model != tc.model || r.Input != tc.in || r.CacheRead != tc.cached || r.Output != tc.output {
				t.Errorf("record %+v", r)
			}
		})
	}
}

// What the shell passes on is held to the sizes a call over HTTP is.
func TestCallVoiceSizes(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	c := v.open(t, callVoiceOpenAI, nil)
	long := strings.Repeat("L", artifactSampleText+1)
	png := "iVBORw0KGgo="
	for name, ev := range map[string]map[string]any{
		"text":          {"type": "text", "text": long},
		"note":          {"type": "text", "note": true, "text": long},
		"tool result":   {"type": "toolResult", "id": "LLLL", "content": long},
		"tool id":       {"type": "toolResult", "id": long[:300], "content": "1"},
		"voice":         {"type": "config", "voice": long[:100]},
		"audio":         {"type": "audio", "data": strings.Repeat("LLLL", artifactCallAudioChunk/4+1)},
		"not audio":     {"type": "audio", "data": "LLLL not base64"},
		"not a picture": {"type": "frame", "mime": "text/html", "data": png},
		"frame":         {"type": "frame", "mime": "image/png", "data": "LLLL not base64"},
	} {
		callVoiceSend(t, c, ev)
		if e := callVoiceUntil(t, c, "error"); e.Get("code").String() == "" || e.Get("message").String() == "" {
			t.Errorf("%s: %s", name, e)
		}
	}
	callVoiceSend(t, c, map[string]any{"type": "text", "note": true, "text": "the last"})
	v.u.waitSent(t, "the last")
	for _, f := range v.u.sent() {
		if strings.Contains(f, "LLLL") || strings.Contains(f, png) {
			t.Errorf("sent on: %.120s", f)
		}
	}
	// more than any event is: the socket ends
	c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"text","text":"`+strings.Repeat("x", artifactCallBodyLimit)+`"}`))
	callVoiceEnds(t, c)
	v.u.waitClosed(t)
}

// A call has one voice at a time, and it ends with the call, with its page
// and with the gateway.
func TestCallVoiceEnds(t *testing.T) {
	was := artifactCallCheck
	artifactCallCheck = 20 * time.Millisecond
	t.Cleanup(func() { artifactCallCheck = was })
	for name, end := range map[string]func(*testing.T, *callVoicePage){
		"the call ended": func(t *testing.T, v *callVoicePage) {
			if rr := postLocalJSON(t, v.ts.Config.Handler, "/a/"+v.art+"/_api/call", map[string]any{"t": v.tok, "op": "end", "callId": v.callID}); rr.Code != http.StatusOK {
				t.Fatalf("end: %d %s", rr.Code, rr.Body)
			}
		},
		"the page deleted": func(t *testing.T, v *callVoicePage) {
			if err := artifact.Delete(v.art); err != nil {
				t.Fatal(err)
			}
		},
		"the gateway ending": func(t *testing.T, v *callVoicePage) { v.s.realtimes.end() },
	} {
		t.Run(name, func(t *testing.T) {
			artifactCallCheck = 20 * time.Millisecond
			v := callVoiceServe(t, callVoiceOpenAISays)
			if name == "the call ended" {
				artifactCallCheck = time.Hour // at once, not when next looked at
			}
			c := v.open(t, callVoiceOpenAI, nil)
			if _, res, err := v.dial(t, v.tok); err == nil || res == nil || res.StatusCode != http.StatusConflict {
				t.Errorf("a second voice for one call: %v %v", err, res)
			}
			end(t, v)
			callVoiceEnds(t, c)
			v.u.waitClosed(t)
			if n := v.u.sessions(); n != 1 {
				t.Errorf("%d sessions were opened", n)
			}
		})
	}
}

// A voice call whose voice is gone goes on in typed turns, and what was typed
// over it is asked there again. Those turns pass every check a call's turns
// do: the viewer's token, a browser that may be here, the minute the voice
// spent from too, and the provider's budget.
func TestCallVoiceGoesOnInTurns(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	u := newSampleUpstream(t, func(map[string]any) (int, string) { return 200, sampleSSE("end_turn", "typed") })
	artifactSamples = newMinuteLimit(5)
	c := v.open(t, callVoiceOpenAI, nil) // the first of the minute
	callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
	callVoiceUntil(t, c, "reply") // the second
	c.Close(websocket.StatusNormalClosure, "")
	v.u.waitClosed(t)

	h, path := v.ts.Config.Handler, "/a/"+v.art+"/_api/call"
	turn := func(text string) map[string]any {
		return map[string]any{"t": v.tok, "op": "turn", "callId": v.callID, "text": text}
	}
	refused := func(what string, rr *httptest.ResponseRecorder, status int, code string, asked int) {
		t.Helper()
		if got := gjson.Get(rr.Body.String(), "error.code").String(); rr.Code != status || got != code {
			t.Errorf("%s: %d %s, want %d %s", what, rr.Code, rr.Body, status, code)
		}
		if n := len(u.bodies()); n != asked {
			t.Errorf("%s: %d turns asked, want %d", what, n, asked)
		}
	}
	for _, tok := range []string{"", v.page} {
		b := turn("the page asks")
		b["t"] = tok
		refused("the token "+tok, postLocalJSON(t, h, path, b), http.StatusForbidden, "not_granted", 0)
	}
	b, _ := json.Marshal(turn("from elsewhere"))
	away := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, strings.NewReader(string(b)))
	away.Host, away.RemoteAddr = "127.0.0.1:4141", "192.0.2.7:54321"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, away)
	refused("another computer", rr, http.StatusForbidden, "", 0)

	// the third, by a model that chats: the page named a voice one
	if rr := postLocalJSON(t, h, path, turn("again")); rr.Code != http.StatusOK || gjson.Get(rr.Body.String(), "replyText").String() != "typed" {
		t.Fatalf("a turn: %d %s", rr.Code, rr.Body)
	}
	// the fourth, with the provider's budget spent
	usage.Append(usage.Record{Time: time.Now(), Agent: SampleAgent, Provider: "fake", Model: "claude-sonnet-4-5", Input: 5000, Status: 200})
	if err := provider.SetTokenBudget("fake", provider.SpendDay, &provider.SpendCap{Tokens: 1000, Period: provider.SpendDay}); err != nil {
		t.Fatal(err)
	}
	refused("past the budget", postLocalJSON(t, h, path, turn("again")), http.StatusBadGateway, "rate_limited", 1)
	if err := provider.SetTokenBudget("fake", provider.SpendDay, nil); err != nil {
		t.Fatal(err)
	}
	// the fifth, and the minute is spent
	postLocalJSON(t, h, path, turn("again"))
	refused("past the minute", postLocalJSON(t, h, path, turn("again")), http.StatusTooManyRequests, "rate_limited", 2)
}

// What the vendor says of an account stays out of the page.
func TestCallVoiceErrorNamesNoAccount(t *testing.T) {
	v := callVoiceServe(t, func(frame string) []string {
		if gjson.Get(frame, "type").String() != "response.create" {
			return nil
		}
		return []string{`{"type":"error","error":{"code":"insufficient_quota","message":"org-SECRET of me@example.com is out of credit"}}`}
	})
	c := v.open(t, callVoiceOpenAI, nil)
	callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
	e := callVoiceUntil(t, c, "error").String()
	if strings.Contains(e, "SECRET") || strings.Contains(e, "example.com") || !strings.Contains(e, "insufficient_quota") {
		t.Errorf("the page was told %s", e)
	}
}

// A call the other side ended says so once, and says Magpie held it back only
// when it did: a vendor closes with the same code.
func TestCallVoiceSaysWhoEndedIt(t *testing.T) {
	const over, held = "the voice model ended the call; Magpie's Usage says why", "Magpie ended the call: something in it may not be sent"
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	for _, c := range []struct {
		name, model, text string
		says              []string
		code, want        string
	}{
		{"refused", callVoiceOpenAI, "hi", []string{"close 1008"}, "upstream_error", over},
		{"refused by Gemini", callVoiceGemini, "hi", []string{"close 1008"}, "upstream_error", over},
		{"broken", callVoiceOpenAI, "hi", []string{"close 1011"}, "upstream_error", over},
		{"after its own word", callVoiceOpenAI, "hi", []string{`{"type":"error","error":{"code":"session_expired","message":"org-SECRET"}}`, "close 4000"},
			"upstream_error", "the voice model answered with an error (session_expired)"},
		{"done", callVoiceOpenAI, "hi", []string{"close 1000"}, "", ""},
		{"away", callVoiceOpenAI, "hi", []string{"close 1001"}, "", ""},
		{"held back", callVoiceOpenAI, "key " + secret, nil, "not_granted", held},
		{"held back from Gemini", callVoiceGemini, "key " + secret, nil, "not_granted", held},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := callVoiceServe(t, func(frame string) []string {
				if gjson.Get(frame, "type").String() == "response.create" || gjson.Get(frame, "clientContent").Exists() {
					return c.says
				}
				return nil
			})
			if err := settings.Save(settings.Settings{Redact: true, RedactActions: map[string]string{"API_KEY": "block"}}); err != nil {
				t.Fatal(err)
			}
			ws := v.open(t, c.model, nil)
			callVoiceSend(t, ws, map[string]any{"type": "text", "text": c.text})
			errs := callVoiceErrors(t, ws)
			v.u.waitClosed(t)
			if c.want == "" {
				if len(errs) != 0 {
					t.Errorf("the page was told %s", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].Get("message").String() != c.want || errs[0].Get("code").String() != c.code {
				t.Errorf("the page was told %s, want %s %q", errs, c.code, c.want)
			}
			for _, f := range v.u.sent() {
				if strings.Contains(f, secret) {
					t.Errorf("the vendor was sent %s", f)
				}
			}
		})
	}
}

// A reply that failed comes with no error event of its own: the shell is told
// before it listens again, and the call goes on.
func TestCallVoiceSaysAReplyFailed(t *testing.T) {
	n := 0
	v := callVoiceServe(t, func(frame string) []string {
		if gjson.Get(frame, "type").String() != "response.create" {
			return nil
		}
		if n++; n > 1 {
			return callVoiceOpenAISays(frame)
		}
		return []string{`{"type":"response.done","response":{"status":"failed","status_details":{"type":"failed","error":{"type":"insufficient_quota","code":"credit_gone","message":"org-SECRET is out of credit"}}}}`}
	})
	c := v.open(t, callVoiceOpenAI, nil)
	callVoiceSend(t, c, map[string]any{"type": "text", "text": "hi"})
	var told []string
	for {
		_, b := rtRead(t, c)
		told = append(told, b)
		if ev := gjson.Parse(b); ev.Get("type").String() == "state" && ev.Get("state").String() == "listening" {
			break
		}
	}
	if len(told) != 2 || gjson.Get(told[0], "message").String() != "the voice model answered with an error (credit_gone)" || !gjson.Get(told[0], "unanswered").Bool() {
		t.Errorf("the page was told %s", told)
	}
	callVoiceSend(t, c, map[string]any{"type": "text", "text": "again"})
	if ev := callVoiceUntil(t, c, "reply"); ev.Get("text").String() != "Sunny 22C" {
		t.Errorf("the next one got %s", ev)
	}
}

// callVoiceErrors is the errors the shell is told until its socket ends.
func callVoiceErrors(t *testing.T, c *websocket.Conn) (errs []gjson.Result) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				t.Fatal("the call's voice never ended")
			}
			return errs
		}
		if ev := gjson.ParseBytes(b); ev.Get("type").String() == "error" {
			errs = append(errs, ev)
		}
	}
}

// Only the microphone's audio, and nothing beside it, passes unmasked.
func TestLiveAudio(t *testing.T) {
	data := base64.StdEncoding.EncodeToString([]byte("pcm"))
	for frame, want := range map[string]bool{
		`{"realtimeInput":{"mediaChunks":[{"mimeType":"audio/pcm;rate=24000","data":"` + data + `"}]}}`:                                       true,
		`{"realtimeInput":{"mediaChunks":[{"mimeType":"audio/pcm;rate=24000","data":"my password is"}]}}`:                                     false,
		`{"realtimeInput":{"mediaChunks":[{"mimeType":"text/plain","data":"` + data + `"}]}}`:                                                 false,
		`{"realtimeInput":{"mediaChunks":[{"mimeType":"audio/pcm;rate=24000","data":"` + data + `","text":"x"}]}}`:                            false,
		`{"realtimeInput":{"mediaChunks":[{"mimeType":"audio/pcm;rate=24000","data":"` + data + `"}],"text":"x"}}`:                            false,
		`{"realtimeInput":{"mediaChunks":[{"mimeType":"audio/pcm;rate=24000","data":"` + data + `"}]},"clientContent":{"turnComplete":true}}`: false,
		`{"clientContent":{"turnComplete":true}}`: false,
	} {
		if got := liveAudio([]byte(frame)); got != want {
			t.Errorf("%s: %v", frame, got)
		}
	}
}
