package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// textToolOutputsRefusal is the vendor's 400 xiaoyumuxi's Codex and pi got
// (Discord #feedback, 12-10), from a provider they named "Deepseek 2", for
// a screenshot a tool returned: as magpie showed it, "Deepseek 2: Only
// text tool outputs are supported (HTTP 400, unsupported_input_content,
// request id tc-caf162f66f374fd68d4e25d6c12e317e)".
const textToolOutputsRefusal = `{"error":{"message":"Only text tool outputs are supported","type":"invalid_request_error","code":"unsupported_input_content"}}`

// textToolsUp is a vendor whose model sees an image a user gives it but
// takes a tool's output as text alone: a request with an image in a tool
// output, in the shape of the API asked (Responses, Chat or Anthropic), is
// turned away with textToolOutputsRefusal. What it is sent is kept.
type textToolsUp struct {
	// blind: an image anywhere else is turned away too, as a model that
	// takes no image says it ("unknown variant `input_image`")
	blind bool
	// said is the refusal's body, textToolOutputsRefusal when empty
	said   string
	mu     sync.Mutex
	bodies []string
}

func (u *textToolsUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	body := string(b)
	u.mu.Lock()
	u.bodies = append(u.bodies, body)
	u.mu.Unlock()
	if toolOutputImage(body) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "tc-caf162f66f374fd68d4e25d6c12e317e")
		w.WriteHeader(400)
		if u.said != "" {
			io.WriteString(w, u.said)
		} else {
			io.WriteString(w, textToolOutputsRefusal)
		}
		return
	}
	if u.blind && strings.Contains(body, "aGVsbG8=") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"Failed to deserialize the JSON body into the target type: input[3]: unknown variant `+"`input_image`"+`, expected `+"`input_text`"+`","type":"invalid_request_error"}}`)
		return
	}
	stream := gjson.Get(body, "stream").Bool()
	switch {
	case strings.HasSuffix(r.URL.Path, "/responses"):
		resp := `{"id":"resp_1","object":"response","created_at":1,"status":"completed","model":"dm","output":[{"type":"message","id":"m1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"seen","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`
		if !stream {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, resp)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\",\"object\":\"response\",\"status\":\"in_progress\",\"model\":\"dm\",\"output\":[]}}\n\n")
		io.WriteString(w, "event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"message\",\"id\":\"m1\",\"role\":\"assistant\",\"status\":\"in_progress\",\"content\":[]}}\n\n")
		io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"item_id\":\"m1\",\"output_index\":0,\"content_index\":0,\"delta\":\"seen\"}\n\n")
		io.WriteString(w, "event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"message\",\"id\":\"m1\",\"role\":\"assistant\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":\"seen\",\"annotations\":[]}]}}\n\n")
		io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":"+resp+"}\n\n")
	case strings.HasSuffix(r.URL.Path, "/messages"):
		if !stream {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"dm","content":[{"type":"text","text":"seen"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"dm\",\"content\":[],\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n")
		io.WriteString(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"seen\"}}\n\n")
		io.WriteString(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		io.WriteString(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n")
		io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	default:
		if !stream {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"seen"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"x","choices":[{"index":0,"delta":{"role":"assistant","content":"seen"}}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}
}

func (u *textToolsUp) sent() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.bodies...)
}

// toolOutputImage is whether a request, in any of the three APIs' shapes,
// has an image in a tool's output: a Responses function_call_output's (or
// custom_tool_call_output's) output, a Chat tool message's content, an
// Anthropic tool_result's content. Read apart from the gateway's walk.
func toolOutputImage(body string) bool {
	found := false
	gjson.Get(body, "input").ForEach(func(_, it gjson.Result) bool {
		if k := it.Get("type").Str; k == "function_call_output" || k == "custom_tool_call_output" {
			it.Get("output").ForEach(func(_, p gjson.Result) bool {
				found = found || p.Get("type").Str == "input_image"
				return !found
			})
		}
		return !found
	})
	gjson.Get(body, "messages").ForEach(func(_, m gjson.Result) bool {
		if m.Get("role").Str == "tool" {
			m.Get("content").ForEach(func(_, p gjson.Result) bool {
				found = found || p.Get("type").Str == "image_url"
				return !found
			})
		}
		m.Get("content").ForEach(func(_, b gjson.Result) bool {
			if b.Get("type").Str == "tool_result" {
				b.Get("content").ForEach(func(_, p gjson.Result) bool {
					found = found || p.Get("type").Str == "image"
					return !found
				})
			}
			return !found
		})
		return !found
	})
	return found
}

// userTurnImage is whether a request, in any of the three APIs' shapes, has
// the screenshot (aGVsbG8=) in a user turn's own content.
func userTurnImage(body string) bool {
	found := false
	for _, key := range []string{"input", "messages"} {
		gjson.Get(body, key).ForEach(func(_, m gjson.Result) bool {
			if m.Get("role").Str != "user" {
				return true
			}
			m.Get("content").ForEach(func(_, p gjson.Result) bool {
				switch p.Get("type").Str {
				case "input_image", "image_url", "image":
					found = found || strings.Contains(p.Raw, "aGVsbG8=")
				}
				return !found
			})
			return !found
		})
	}
	return found
}

// The three ways a client sends back a screenshot one of its tools took.
var toolScreenshots = map[provider.Protocol]struct{ path, body string }{
	// Codex's view_image, as Codex sends it
	provider.Responses: {"/v1/responses", `{"model":"ds/dm","stream":false,"input":[` +
		`{"role":"user","content":[{"type":"input_text","text":"open the page and look"}]},` +
		`{"type":"function_call","call_id":"c1","name":"view_image","arguments":"{\"path\":\"/tmp/s.png\"}"},` +
		`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_image","image_url":"data:image/png;base64,aGVsbG8="}]}],` +
		`"tools":[{"type":"function","name":"view_image","parameters":{"type":"object","properties":{}}}]}`},
	// pi's read of an image file on an OpenAI-compatible API
	provider.Chat: {"/v1/chat/completions", `{"model":"ds/dm","stream":false,"messages":[` +
		`{"role":"user","content":"open the page and look"},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"read","arguments":"{\"path\":\"s.png\"}"}}]},` +
		`{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"Read image file [image/png]"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]}],` +
		`"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{}}}}]}`},
	// Claude Code's (or pi's) Read of an image on the Messages API
	provider.Anthropic: {"/v1/messages", `{"model":"ds/dm","max_tokens":1024,"stream":false,"messages":[` +
		`{"role":"user","content":[{"type":"text","text":"open the page and look"}]},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"c1","name":"Read","input":{"file_path":"/tmp/s.png"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]}]}],` +
		`"tools":[{"name":"Read","input_schema":{"type":"object","properties":{}}}]}`},
}

// A model that sees a user's image but takes a tool's output as text alone
// ("Only text tool outputs are supported", xiaoyumuxi's Codex and pi) is
// asked again at once with the tool's screenshot moved into a user turn
// after the output, and answers; a later turn is sent it that way from
// the start. On every API a client speaks, to every API a provider
// speaks. The images aren't omitted: the model sees them.
func TestTextToolOutputsGetTheImageInAUserTurn(t *testing.T) {
	for _, in := range []provider.Protocol{provider.Responses, provider.Chat, provider.Anthropic} {
		for _, at := range []provider.Protocol{provider.Responses, provider.Chat, provider.Anthropic} {
			t.Run(string(in)+"-to-"+string(at), func(t *testing.T) {
				fresh(t)
				noVision(t)
				up := &textToolsUp{}
				srv := httptest.NewServer(up)
				t.Cleanup(srv.Close)
				p := provider.Provider{ID: "ds", Name: "Deepseek 2", Key: "k", Models: []string{"dm"}}
				base := srv.URL + "/v1"
				switch at {
				case provider.Responses:
					p.Responses = base
				case provider.Chat:
					p.Chat = base
				case provider.Anthropic:
					p.Anthropic = srv.URL
					base = srv.URL
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				if err := catalog.SaveLive("ds", base, []catalog.Model{{ID: "dm", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
					t.Fatal(err)
				}
				s := New()
				ask := toolScreenshots[in]
				for turn := range 2 {
					rec := blindAsk(s, ask.path, ask.body)
					if rec.Code != 200 || !strings.Contains(rec.Body.String(), "seen") {
						t.Fatalf("turn %d: %d %s", turn, rec.Code, rec.Body.String())
					}
				}
				got := up.sent()
				last := got[len(got)-1]
				if toolOutputImage(last) || !userTurnImage(last) {
					t.Fatalf("not sent the screenshot in a user turn: %s", last)
				}
				// refused at most once, on the first turn; the second turn
				// is sent it in a user turn from the start
				if n := len(got); n > 3 {
					t.Fatalf("asked %d times over two turns, want at most 3: %q", n, got)
				}
				if len(got) == 3 && !toolOutputImage(got[0]) {
					t.Fatalf("asked again with nothing refused: %q", got)
				}
				if !strings.Contains(last, "follows in the next message") {
					t.Fatalf("the tool output doesn't say the image follows: %s", last)
				}
			})
		}
	}
}

// The refusal is read only for what it says: the vendor's words above,
// on a 400, not another 400 or the words on a 500.
func TestTextToolOutputsRefusalWords(t *testing.T) {
	if !toolImageRefused(400, []byte(textToolOutputsRefusal)) {
		t.Fatal("the vendor's 400 isn't read as a tool image refused")
	}
	if toolImageRefused(500, []byte(textToolOutputsRefusal)) {
		t.Fatal("a 500 is read as a tool image refused")
	}
	if toolImageRefused(400, []byte(`{"error":{"message":"Invalid request: messages too long"}}`)) {
		t.Fatal("another 400 is read as a tool image refused")
	}
	// the same refusal in other words, each from a user's report: a
	// Gemini model behind OpenCode Go's Responses API (#5820), and OpenCode
	// Go's validator on a lone image in an output (#9361)
	for _, said := range []string{
		`{"error":{"message":"Upstream request failed: [400]\nRequests ending with a model turn are not supported.","type":"invalid_request_error"}}`,
		`{"type":"error","error":{"type":"validation_error","message":"Validation failed: input/60/output: must be string; input/60/output: must be array; input/60/output: must match a schema in anyOf"}}`,
	} {
		if !toolImageRefused(400, []byte(said)) {
			t.Fatalf("not read as a tool image refused: %s", said)
		}
	}
	if toolImageRefused(400, []byte(`{"error":{"message":"Validation failed: input/3/content: must be string"}}`)) {
		t.Fatal("another field's validation is read as a tool image refused")
	}
	// it is not the model taking no image at all
	if imageRefused(400, []byte(textToolOutputsRefusal)) {
		t.Fatal("read as the model taking no image")
	}
}

// A refusal with no tool image in the request ends the turn as before: the
// same words on a request whose image is the user's own aren't moved on.
func TestTextToolOutputsRefusalNeedsAToolImage(t *testing.T) {
	fresh(t)
	noVision(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, textToolOutputsRefusal)
	}))
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "ds", Name: "Deepseek 2", Key: "k", Responses: srv.URL + "/v1", Models: []string{"dm"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("ds", srv.URL+"/v1", []catalog.Model{{ID: "dm", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	rec := blindAsk(s, "/v1/responses", strings.Replace(codexImage("ds/dm"), `"stream":true`, `"stream":false`, 1))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Only text tool outputs are supported") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if s.toolImagesRefused("ds", "dm") {
		t.Fatal("remembered as refusing tool images with none sent")
	}
}

// Each API's tool images are moved, headed with the tool that gave them,
// and the output keeps its text; a body with none comes back as it was.
func TestToolImagesAsUserTurn(t *testing.T) {
	resp := `{"input":[{"type":"function_call","call_id":"c1","name":"view_image","arguments":"{}"},` +
		`{"type":"custom_tool_call","call_id":"c2","name":"shot","input":"x"},` +
		`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"here"},{"type":"input_image","image_url":"data:image/png;base64,aGVsbG8="}]},` +
		`{"type":"custom_tool_call_output","call_id":"c2","output":[{"type":"input_image","file_id":"file-1"}]},` +
		`{"role":"user","content":[{"type":"input_text","text":"next"}]}]}`
	out := string(toolImagesAsUserTurn(provider.Responses, []byte(resp)))
	items := gjson.Get(out, "input").Array()
	if len(items) != 6 {
		t.Fatalf("%d items: %s", len(items), out)
	}
	if o := items[2].Get("output"); o.Type != gjson.String || !strings.HasPrefix(o.Str, "here\n\n[The tool returned an image") {
		t.Fatalf("function_call_output: %s", items[2].Raw)
	}
	if o := items[3].Get("output"); o.Type != gjson.String || strings.Contains(items[3].Raw, "file-1") {
		t.Fatalf("custom_tool_call_output: %s", items[3].Raw)
	}
	u := items[4]
	if u.Get("role").Str != "user" || !strings.Contains(u.Raw, "[From the result of view_image (tool call c1):]") ||
		!strings.Contains(u.Raw, "[From the result of shot (tool call c2):]") || !strings.Contains(u.Raw, "aGVsbG8=") || !strings.Contains(u.Raw, `"file_id":"file-1"`) {
		t.Fatalf("user turn: %s", u.Raw)
	}
	if items[5].Get("content.0.text").Str != "next" {
		t.Fatalf("the user's own turn moved: %s", out)
	}

	anth := `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"png"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]},{"type":"text","text":"go on"}]}]}`
	out = string(toolImagesAsUserTurn(provider.Anthropic, []byte(anth)))
	blocks := gjson.Get(out, "messages.1.content").Array()
	if len(blocks) != 4 || blocks[0].Get("type").Str != "tool_result" || strings.Contains(blocks[0].Raw, `"image"`) ||
		!strings.Contains(blocks[0].Raw, "png") || blocks[2].Get("text").Str != "[From the result of Read (tool call t1):]" || blocks[3].Get("type").Str != "image" {
		t.Fatalf("anthropic: %s", out)
	}

	gem := `{"contents":[{"role":"model","parts":[{"functionCall":{"name":"shot","args":{}}}]},` +
		`{"role":"user","parts":[{"functionResponse":{"name":"shot","response":{"ok":true},"parts":[{"inlineData":{"mimeType":"image/png","data":"aGVsbG8="}}]}}]}]}`
	out = string(toolImagesAsUserTurn(provider.Gemini, []byte(gem)))
	cs := gjson.Get(out, "contents").Array()
	if len(cs) != 3 || cs[1].Get("parts.0.functionResponse.parts").Exists() || cs[2].Get("role").Str != "user" ||
		cs[2].Get("parts.0.text").Str != "[From the result of shot:]" || cs[2].Get("parts.1.inlineData.data").Str != "aGVsbG8=" {
		t.Fatalf("gemini: %s", out)
	}

	for proto, b := range map[provider.Protocol]string{
		provider.Responses: `{"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,aGVsbG8="}]}]}`,
		provider.Anthropic: `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]}]}`,
	} {
		if got := string(toolImagesAsUserTurn(proto, []byte(b))); got != b {
			t.Fatalf("%s: a user's own image moved: %s", proto, got)
		}
	}
}

// A model that takes no image at all, and says so of the tool's first
// ("Only text tool outputs are supported") and then of the image moved
// into a user turn, is given it omitted, as one its list calls text-only
// is: the image moved is the tool's still, not a new one of the user's
// that would end the turn.
func TestTextToolOutputsThenNoImageAtAllOmitted(t *testing.T) {
	fresh(t)
	noVision(t)
	up := &textToolsUp{blind: true}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "ds", Name: "Deepseek 2", Key: "k", Responses: srv.URL + "/v1", Models: []string{"dm"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("ds", srv.URL+"/v1", []catalog.Model{{ID: "dm", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := toolScreenshots[provider.Responses]
	rec := blindAsk(s, ask.path, ask.body)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "seen") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := up.sent()
	if len(got) != 3 || strings.Contains(got[2], "aGVsbG8=") || !strings.Contains(got[2], "Image omitted") {
		t.Fatalf("want refused in the output, refused in a user turn, then omitted: %q", got)
	}
}

// The same refusal in other words, from users' reports, gets the same
// move: OpenCode Go's Gemini model behind its Responses API (#5820, Codex's
// view_image) and its validator on a lone image in an output (#9361,
// Claude Code's Read of a PNG).
func TestToolImageRefusedInOtherWords(t *testing.T) {
	for _, c := range []struct {
		name, said string
		in         provider.Protocol
	}{
		{"model-turn", `{"error":{"message":"Upstream request failed: [400]\nRequests ending with a model turn are not supported.","type":"invalid_request_error"}}`, provider.Responses},
		{"must-be-string", `{"type":"error","error":{"type":"validation_error","message":"Validation failed: input/2/output: must be string; input/2/output: must be array; input/2/output: must match a schema in anyOf"}}`, provider.Anthropic},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			noVision(t)
			up := &textToolsUp{said: c.said}
			srv := httptest.NewServer(up)
			t.Cleanup(srv.Close)
			if err := provider.Save(provider.Provider{ID: "ds", Name: "OpenCode Go", Key: "k", Responses: srv.URL + "/v1", Models: []string{"dm"}}); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("ds", srv.URL+"/v1", []catalog.Model{{ID: "dm", Images: true, ImageInput: imageInputBool(true)}}); err != nil {
				t.Fatal(err)
			}
			s := New()
			ask := toolScreenshots[c.in]
			rec := blindAsk(s, ask.path, ask.body)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "seen") {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			got := up.sent()
			if last := got[len(got)-1]; toolOutputImage(last) || !userTurnImage(last) {
				t.Fatalf("not sent the image in a user turn: %q", got)
			}
		})
	}
}
