package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// The fixtures in testdata/interactions are OpenCode 2.4.4's own
// recordings of Google's Interactions API, byte for byte
// (packages/ai/test/fixtures/recordings/google-interactions at tag
// v2.4.4): *.req.json what OpenCode's google provider sent, *.sse what
// Google streamed back. A Gemini model models.dev marks
// recommended_api = interactions is asked this way (Kayphoon on Discord).

func ixFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "interactions", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ixEvent is one event of an Interactions stream.
type ixEvent struct {
	name string
	data map[string]any
}

// ixEvents reads an Interactions stream, failing on an event whose name
// isn't its event_type, as a client reading either would be misled.
func ixEvents(t *testing.T, body string) []ixEvent {
	t.Helper()
	var out []ixEvent
	for _, block := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		var name, data string
		for _, line := range strings.Split(block, "\n") {
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				name = v
			} else if v, ok := strings.CutPrefix(line, "data: "); ok {
				data += v
			}
		}
		if name == "" && data == "" {
			continue
		}
		if name == "done" {
			if data != "[DONE]" {
				t.Errorf("done carries %q", data)
			}
			out = append(out, ixEvent{name: name})
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(data), &m); err != nil {
			t.Fatalf("event %q: %v: %s", name, err, data)
		}
		if m["event_type"] != name {
			t.Errorf("event %q says event_type %v", name, m["event_type"])
		}
		out = append(out, ixEvent{name, m})
	}
	return out
}

// ixShape is what a client reads of a stream: each event, its step's
// index and type, a delta's type and its text, signature and arguments,
// a call's id, name and signature, and the interaction's status. Usage
// and times differ from Google's; the rest is the same.
func ixShape(t *testing.T, body string) []string {
	t.Helper()
	var out []string
	for _, e := range ixEvents(t, body) {
		s := e.name
		d := e.data
		if i, ok := d["index"]; ok {
			s += fmt.Sprintf(" #%v", i)
		}
		if st, ok := d["step"].(map[string]any); ok {
			s += fmt.Sprintf(" %v", st["type"])
			for _, k := range []string{"id", "name", "signature"} {
				if v, ok := st[k]; ok {
					s += fmt.Sprintf(" %s=%v", k, v)
				}
			}
		}
		if dl, ok := d["delta"].(map[string]any); ok {
			s += fmt.Sprintf(" %v", dl["type"])
			for _, k := range []string{"text", "signature", "arguments"} {
				if v, ok := dl[k]; ok {
					s += fmt.Sprintf(" %s=%v", k, v)
				}
			}
		}
		if in, ok := d["interaction"].(map[string]any); ok {
			s += fmt.Sprintf(" model=%v", in["model"])
			if e.name == "interaction.completed" {
				s += fmt.Sprintf(" status=%v", in["status"])
			}
		}
		if st, ok := d["status"]; ok {
			s += fmt.Sprintf(" status=%v", st)
		}
		out = append(out, s)
	}
	return out
}

// geminiUp is a Gemini API upstream that answers its nth request with
// replies[n] as a streamGenerateContent stream, keeping what it was sent.
type geminiUp struct {
	mu      sync.Mutex
	replies [][]string
	bodies  []map[string]any
	paths   []string
}

func (g *geminiUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	g.mu.Lock()
	n := len(g.bodies)
	g.bodies = append(g.bodies, m)
	g.paths = append(g.paths, r.URL.Path)
	g.mu.Unlock()
	if n >= len(g.replies) {
		w.WriteHeader(500)
		io.WriteString(w, `{"error":{"code":500,"message":"asked once too often","status":"INTERNAL"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, c := range g.replies[n] {
		io.WriteString(w, "data: "+c+"\r\n\r\n")
	}
}

// ixGemini saves a Gemini API provider "gem" serving gemini-3.8-flash at up.
func ixGemini(t *testing.T, up *geminiUp) {
	t.Helper()
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "gem", Name: "Gem", Key: "k-gem", KeyProtocol: provider.Gemini,
		Gemini: srv.URL + "/v1beta", Models: []string{"gemini-3.8-flash"}}); err != nil {
		t.Fatal(err)
	}
}

// ixPost posts body to /v1beta/interactions as OpenCode does.
func ixPost(t *testing.T, h http.Handler, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", interactionsPath, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("x-goog-api-key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// OpenCode's plain turn, served by a Gemini upstream, streams back what
// Google's own Interactions API streamed it: the thought's signature as a
// step of its own, the answer, completed, done. On a magpie without the
// route it was a 404.
func TestInteractionsStreamsAsGoogleDoes(t *testing.T) {
	const sig = "EmkKZwFpFH0TKZDuA7i8rhztLxjVI9+u+bpJI/x6/j60nie/dFgj5TyzAJCDDZQYfmeXEBrujJcdKT5FiKPuuMYWq1shTTILJ1JQpG2WkGAk6rAxxgxp7Ac0+rporJ7knHFF/jVWQD+AYGY="
	up := &geminiUp{replies: [][]string{{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"","thoughtSignature":"` + sig + `"}]},"index":0}],"modelVersion":"gemini-3.8-flash","responseId":"r1"}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":1,"totalTokenCount":9},"modelVersion":"gemini-3.8-flash","responseId":"r1"}`,
	}}}
	ixGemini(t, up)
	w := ixPost(t, New().Handler(), "", ixFixture(t, "text.req.json"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type %q", ct)
	}
	got, want := ixShape(t, w.Body.String()), ixShape(t, ixFixture(t, "text.sse"))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stream\n%s\nwant Google's\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	evs := ixEvents(t, w.Body.String())
	if len(evs) < 2 {
		t.Fatal(w.Body.String())
	}
	usage, _ := evs[len(evs)-2].data["interaction"].(map[string]any)["usage"].(map[string]any)
	if usage["total_input_tokens"] != 8.0 || usage["total_output_tokens"] != 1.0 || usage["total_tokens"] != 9.0 {
		t.Errorf("usage %v", usage)
	}
	if len(up.bodies) != 1 || !strings.HasSuffix(up.paths[0], "/models/gemini-3.8-flash:streamGenerateContent") {
		t.Fatalf("asked %v", up.paths)
	}
	b, _ := json.Marshal(up.bodies[0])
	for _, s := range []string{`"text":"Reply with exactly one word: hello"`, `"role":"user"`, `"maxOutputTokens":2048`, `"thinkingLevel":"low"`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("upstream was sent %s, without %s", b, s)
		}
	}
}

// OpenCode's tool round trip, both turns as it sent them: the call comes
// back with its id, arguments and signature as Google gives them, and the
// replayed thought, call and result reach the upstream as Gemini's
// model turn (signatures where Gemini checks them) and functionResponse.
func TestInteractionsToolRoundTrip(t *testing.T) {
	const thoughtSig = "EmkKZwFpFH0TU3VE2ypZTy8W0/W4ikeJNHd8J/UqUDCBIILV/U6sCJUEUat3oneLPVOSvuy+mLi2ByVh2ZlkcxEiY4DsOcsHKSF6q1WBk9YuCqE+W8BMNjZoRwBQeyDeq6cJpXDVkFtBYbg="
	const callSig = "AWkUfRNTdUTbKllPLxbT9biKR4k0d3wn9SpQMIEggtX9TqwIlQRRq3eid4s9U5K+7L6YuLYHJWHZmWRzESJjgOw5ywcpIXqrVYGT1i4KoT5bwEw2NmhHAFB7IN6rpwmlcNWQW0FhuA=="
	const answerSig = "EmkKZwFpFH0TRPN/gVeX86bn3+mP2Y1jv3jX464uSnSB+RuBqyig1Xfg52RBzk5GzUt98niutpbttYfMLkXURehjrP1AJUJzQbGLMqmqKD5iEp3bgLq46B3Ov+RcO539Fcz6+qCpPx+VaMQ="
	up := &geminiUp{replies: [][]string{{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"","thoughtSignature":"` + thoughtSig + `"}]},"index":0}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"id":"call_1850980","name":"get_weather","args":{"city":"Paris"}},"thoughtSignature":"` + callSig + `"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":68,"candidatesTokenCount":16,"totalTokenCount":84}}`,
	}, {
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"","thoughtSignature":"` + answerSig + `"}]},"index":0}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"The weather in Paris"}]},"index":0}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":" is sunny with a temperature of 22°C."}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":92,"candidatesTokenCount":16,"totalTokenCount":108}}`,
	}}}
	ixGemini(t, up)
	h := New().Handler()
	for i, name := range []string{"tool1", "tool2"} {
		w := ixPost(t, h, "", ixFixture(t, name+".req.json"))
		if w.Code != 200 {
			t.Fatalf("%s: status %d: %s", name, w.Code, w.Body.String())
		}
		got, want := ixShape(t, w.Body.String()), ixShape(t, ixFixture(t, name+".sse"))
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: stream\n%s\nwant Google's\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if len(up.bodies) != i+1 {
			t.Fatalf("%s: upstream asked %d times", name, len(up.bodies))
		}
	}
	first, _ := json.Marshal(up.bodies[0])
	for _, s := range []string{
		`"functionDeclarations":[{"description":"Get current weather for a city.","name":"get_weather"`,
		`"allowedFunctionNames":["get_weather"]`, `"mode":"ANY"`,
		`"text":"Use get_weather for weather questions. Answer concisely after receiving the result."`,
	} {
		if !strings.Contains(string(first), s) {
			t.Errorf("first turn sent %s, without %s", first, s)
		}
	}
	var second struct {
		Contents []struct {
			Role  string
			Parts []map[string]any
		}
		ToolConfig struct{ FunctionCallingConfig struct{ Mode string } }
	}
	b, _ := json.Marshal(up.bodies[1])
	json.Unmarshal(b, &second)
	if len(second.Contents) != 3 || second.Contents[0].Role != "user" || second.Contents[1].Role != "model" || second.Contents[2].Role != "user" {
		t.Fatalf("second turn's contents: %s", b)
	}
	var call, result map[string]any
	sigs := map[string]bool{}
	for _, p := range second.Contents[1].Parts {
		if fc, ok := p["functionCall"].(map[string]any); ok {
			call = fc
			if p["thoughtSignature"] != callSig {
				t.Errorf("the call went without its signature: %v", p)
			}
		}
		if s, ok := p["thoughtSignature"].(string); ok {
			sigs[s] = true
		}
	}
	if call == nil || call["name"] != "get_weather" || fmt.Sprint(call["args"]) != "map[city:Paris]" {
		t.Errorf("model turn: %v", second.Contents[1].Parts)
	}
	if !sigs[thoughtSig] {
		t.Errorf("the thought's signature didn't go back: %v", second.Contents[1].Parts)
	}
	for _, p := range second.Contents[2].Parts {
		if fr, ok := p["functionResponse"].(map[string]any); ok {
			result = fr
		}
	}
	if result == nil || result["name"] != "get_weather" || fmt.Sprint(result["response"]) != "map[condition:sunny temperature:22]" {
		t.Errorf("result turn: %v", second.Contents[2].Parts)
	}
	if second.ToolConfig.FunctionCallingConfig.Mode != "NONE" {
		t.Errorf("tool_choice none went as %q", second.ToolConfig.FunctionCallingConfig.Mode)
	}
}

// Any model magpie serves answers, a Chat Completions one too: streamed
// as OpenCode asks, and whole as the API gives it without stream.
func TestInteractionsAnyModel(t *testing.T) {
	text := strings.Replace(ixFixture(t, "text.req.json"), `"model":"gemini-3.8-flash"`, `"model":"fake/m1"`, 1)
	t.Run("stream", func(t *testing.T) {
		f := &fake{t: t, reply: sse(
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"hel"}}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"lo"}}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"length"}],"usage":{"prompt_tokens":8,"completion_tokens":2}}`,
			`data: [DONE]`)}
		setup(t, provider.Chat, f)
		w := ixPost(t, New().Handler(), "", text)
		if w.Code != 200 {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		got := strings.Join(ixShape(t, w.Body.String()), "\n")
		want := strings.Join([]string{
			"interaction.created model=fake/m1",
			"interaction.status_update status=in_progress",
			"step.start #0 model_output",
			"step.delta #0 text text=hel",
			"step.delta #0 text text=lo",
			"step.stop #0",
			"interaction.completed model=fake/m1 status=incomplete",
			"done",
		}, "\n")
		if got != want {
			t.Errorf("stream\n%s\nwant\n%s", got, want)
		}
		if f.calls != 1 || !strings.Contains(string(f.got), `"content":"Reply with exactly one word: hello"`) {
			t.Errorf("upstream got %s", f.got)
		}
	})
	t.Run("whole", func(t *testing.T) {
		f := &fake{t: t, ctype: "application/json", reply: `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":1}}`}
		setup(t, provider.Chat, f)
		w := ixPost(t, New().Handler(), "", strings.Replace(text, `"stream":true`, `"stream":false`, 1))
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("status %d %q: %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
		var got struct {
			Object, Status, Model string
			Steps                 []struct {
				Type    string
				Content []struct{ Type, Text string }
			}
			Usage map[string]float64
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Object != "interaction" || got.Status != "completed" || got.Model != "fake/m1" || len(got.Steps) != 1 ||
			got.Steps[0].Type != "model_output" || len(got.Steps[0].Content) != 1 || got.Steps[0].Content[0].Text != "hello" ||
			got.Usage["total_input_tokens"] != 8 || got.Usage["total_output_tokens"] != 1 {
			t.Errorf("interaction %s", w.Body.String())
		}
	})
}

// A gateway key held to some models is refused another one here as on
// generateContent, 403 in Google's shape, before any upstream is asked;
// one it may use is answered.
func TestInteractionsKeyModels(t *testing.T) {
	fresh(t)
	plan := &fake{t: t, reply: sse(
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
		`data: [DONE]`)}
	spare := &fake{t: t, reply: plan.reply}
	twoProviders(t, plan, spare)
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/*"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	body := func(model string) string {
		return strings.Replace(ixFixture(t, "text.req.json"), `"model":"gemini-3.8-flash"`, `"model":"`+model+`"`, 1)
	}
	w := ixPost(t, h, secrets[0], body("spare/m2"))
	var g struct {
		Error struct {
			Code   int
			Status string
		}
	}
	if w.Code != 403 || json.Unmarshal(w.Body.Bytes(), &g) != nil || g.Error.Code != 403 || g.Error.Status != "PERMISSION_DENIED" {
		t.Fatalf("held model: %d %s", w.Code, w.Body.String())
	}
	if spare.calls != 0 || plan.calls != 0 {
		t.Fatalf("a held request reached a provider: plan %d, spare %d", plan.calls, spare.calls)
	}
	if w = ixPost(t, h, secrets[0], body("plan/m1")); w.Code != 200 || !strings.Contains(w.Body.String(), "interaction.completed") {
		t.Fatalf("allowed model: %d %s", w.Code, w.Body.String())
	}
	// without a key, the same answer generateContent gives
	r := httptest.NewRequest("POST", "/v1beta/models/plan/m1:streamGenerateContent?alt=sse", strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	gw := httptest.NewRecorder()
	h.ServeHTTP(gw, r)
	if w = ixPost(t, h, "", body("plan/m1")); w.Code != gw.Code {
		t.Errorf("no key: %d here, %d on generateContent: %s", w.Code, gw.Code, w.Body.String())
	}
}

// What needs an interaction kept on the server is refused with a 400
// that says why, in Google's shape, before any upstream is asked:
// OpenCode's own continuation by previous_interaction_id among them.
func TestInteractionsKeepsNone(t *testing.T) {
	f := &fake{t: t}
	setup(t, provider.Chat, f)
	h := New().Handler()
	user := `"input":[{"type":"user_input","content":[{"type":"text","text":"hi"}]}]`
	for name, body := range map[string]string{
		"previous_interaction_id": ixFixture(t, "previous.req.json"),
		"continuation_token":      `{"model":"fake/m1",` + user + `,"continuation_token":"c1"}`,
		"agent":                   `{"agent":"deep-research-pro-preview",` + user + `}`,
		"background":              `{"model":"fake/m1",` + user + `,"background":true}`,
	} {
		w := ixPost(t, h, "", body)
		var g struct {
			Error struct {
				Code            int
				Message, Status string
			}
		}
		if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &g) != nil || g.Error.Status != "INVALID_ARGUMENT" || !strings.Contains(g.Error.Message, name) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if f.calls != 0 {
		t.Errorf("upstream asked %d times", f.calls)
	}
}

// An upstream's refusal reaches the client as Google's API says one, and
// one said mid-stream as the stream's error event.
func TestInteractionsErrors(t *testing.T) {
	t.Run("before the stream", func(t *testing.T) {
		f := &fake{t: t, ctype: "application/json", code: 400, reply: `{"error":{"message":"bad request: the prompt is malformed","type":"invalid_request_error"}}`}
		setup(t, provider.Chat, f)
		w := ixPost(t, New().Handler(), "", strings.Replace(ixFixture(t, "text.req.json"), `"model":"gemini-3.8-flash"`, `"model":"fake/m1"`, 1))
		var g struct {
			Error struct {
				Code            int
				Message, Status string
			}
		}
		if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &g) != nil || g.Error.Code != 400 || g.Error.Status == "" || !strings.Contains(g.Error.Message, "malformed") {
			t.Errorf("%d %s", w.Code, w.Body.String())
		}
	})
	t.Run("mid-stream", func(t *testing.T) {
		up := &geminiUp{replies: [][]string{{
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"hel"}]},"index":0}]}`,
			`{"error":{"code":503,"message":"The model is overloaded.","status":"UNAVAILABLE"}}`,
		}}}
		ixGemini(t, up)
		w := ixPost(t, New().Handler(), "", ixFixture(t, "text.req.json"))
		evs := ixEvents(t, w.Body.String())
		if len(evs) == 0 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		last := evs[len(evs)-1]
		e, _ := last.data["error"].(map[string]any)
		if w.Code != 200 || last.name != "error" || e == nil || !strings.Contains(fmt.Sprint(e["message"]), "overloaded") {
			t.Errorf("%d %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "interaction.completed") {
			t.Errorf("a failed stream completed: %s", w.Body.String())
		}
	})
}

// The request's parts that aren't text: an image, a file by URI, a
// function's error, JSON output to a schema, safety settings, as Gemini
// has them.
func TestInteractionsRequestShapes(t *testing.T) {
	body, err := ixGeminiBody(ixRequest{
		Model: "m",
		Input: json.RawMessage(`[{"type":"user_input","content":[{"type":"text","text":"look"},{"type":"image","data":"iVBORw0KGgo=","mime_type":"image/png"},{"type":"document","uri":"files/abc","mime_type":"application/pdf"}]},
			{"type":"model_output","content":[{"type":"text","text":"calling"}]},
			{"type":"function_call","id":"c1","name":"f","arguments":{}},
			{"type":"function_result","call_id":"c1","name":"f","result":"no such file","is_error":true}]`),
		SystemInstruction: json.RawMessage(`"be brief"`),
		ResponseFormat:    json.RawMessage(`[{"type":"text","mime_type":"application/json","schema":{"type":"object"}}]`),
		SafetySettings:    json.RawMessage(`[{"type":"dangerous_content","threshold":"block_none"}]`),
		GenerationConfig:  &ixGenConfig{ToolChoice: json.RawMessage(`"auto"`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`"inlineData":{"data":"iVBORw0KGgo=","mimeType":"image/png"}`,
		`"fileData":{"fileUri":"files/abc","mimeType":"application/pdf"}`,
		`{"parts":[{"text":"calling"},{"functionCall":{"args":{},"id":"c1","name":"f"}}],"role":"model"}`,
		`"functionResponse":{"id":"c1","name":"f","response":{"error":"no such file"}}`,
		`"responseMimeType":"application/json"`, `"responseJsonSchema":{"type":"object"}`,
		`"safetySettings":[{"category":"HARM_CATEGORY_DANGEROUS_CONTENT","threshold":"BLOCK_NONE"}]`,
		`"systemInstruction":{"parts":[{"text":"be brief"}]}`,
		`"toolConfig":{"functionCallingConfig":{"mode":"AUTO"}}`,
	} {
		if !strings.Contains(string(body), s) {
			t.Errorf("%s\nwithout %s", body, s)
		}
	}
	if _, err := ixGeminiBody(ixRequest{Input: json.RawMessage(`"hi"`), Tools: []json.RawMessage{json.RawMessage(`{"type":"computer_use"}`)}}); err == nil || !strings.Contains(err.Error(), "computer_use") {
		t.Errorf("a tool magpie can't serve: %v", err)
	}
}
