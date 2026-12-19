package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// mistralUp is a Mistral preset's provider at a fake upstream, its Chat
// and Responses at the same base as Mistral's are, with key.
func mistralUp(t *testing.T, f *fake, key string) {
	t.Helper()
	up := setup(t, provider.Chat, f)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: key, Models: []string{"m1"},
		Preset: "mistral", Chat: up.URL + "/v1", Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
}

// Mistral serves the Responses API (uk.jent on Discord: magpie turned a
// Responses request to a Mistral model into Chat Completions). A Studio
// key's Responses request goes to Mistral's /v1/responses as it came; a
// Chat request stays on Chat. A Vibe plan's key, whose Chat completions
// carry call_source and which nothing says Mistral's Responses API
// serves, and a key whoami hasn't placed, stay on Chat as before.
func TestMistralResponsesRelayed(t *testing.T) {
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	defer provider.MistralKeyKindForTest("vibe-key", "chat")()
	const resp = `{"model":"m1","stream":false,"store":false,"reasoning":{"effort":"high"},"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Hi"}]}],"tools":[{"type":"function","name":"read","parameters":{"type":"object","properties":{}}}]}`
	for _, c := range []struct {
		name, key, path, body, reply, ctype, want string
	}{
		{"responses relayed", "studio-key", "/v1/responses", resp, responsesWholeOK, "application/json", "/v1/responses"},
		{"chat stays on chat", "studio-key", "/v1/chat/completions",
			`{"model":"m1","stream":false,"messages":[{"role":"user","content":"Hi"}]}`, chatWholeOK, "application/json", "/v1/chat/completions"},
		{"messages on chat", "studio-key", "/v1/messages",
			`{"model":"m1","max_tokens":100,"messages":[{"role":"user","content":"Hi"}]}`, chatSSEReply("OK"), "", "/v1/chat/completions"},
		{"vibe key on chat", "vibe-key", "/v1/responses", resp, chatSSEReply("OK"), "", "/v1/chat/completions"},
		{"unplaced key on chat", "other-key", "/v1/responses", resp, chatSSEReply("OK"), "", "/v1/chat/completions"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: c.reply, ctype: c.ctype}
			mistralUp(t, f, c.key)
			code, body := postTo(t, New(), c.path, c.body)
			if code != 200 || f.calls != 1 {
				t.Fatalf("%d after %d calls: %s", code, f.calls, body)
			}
			if f.path != c.want {
				t.Fatalf("went to %s, want %s: %s", f.path, c.want, f.got)
			}
			if c.want != "/v1/responses" {
				if c.key == "vibe-key" && gjson.GetBytes(f.got, "metadata.call_source").String() != "vibe_code" {
					t.Errorf("a Vibe key's request didn't say vibe_code: %s", f.got)
				}
				return
			}
			for _, k := range []string{"input", "tools", "reasoning", "store"} {
				if got, want := gjson.GetBytes(f.got, k).Raw, gjson.Get(c.body, k).Raw; got != want {
					t.Errorf("%s went as %s, want as it came: %s", k, got, want)
				}
			}
			if !strings.Contains(body, `"ok"`) {
				t.Errorf("client given %s", body)
			}
		})
	}
}

// What Mistral's Responses API doesn't take (its client-python
// CreateResponseRequest, and its docs: function tools alone) goes the way
// a refused request goes, from the first ask: a tool other than a
// function is translated on Responses, a custom one offered as a
// function; an input item past Mistral's kinds is translated the same
// way; more images than Mistral takes go on Chat, where the oldest are
// left out; and the values its schema has no room for are left out.
func TestMistralResponsesFallBack(t *testing.T) {
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	images := make([]string, 0, mistralMaxImages+1)
	for i := 0; i <= mistralMaxImages; i++ {
		images = append(images, fmt.Sprintf(`{"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgo%d"}`, i))
	}
	for _, c := range []struct {
		name, body, reply, ctype, want string
		check                          func(t *testing.T, got []byte)
	}{
		{name: "custom tool", want: "/v1/responses", reply: responsesSSE("ok"),
			body: `{"model":"m1","stream":false,"input":"Hi","tools":[{"type":"custom","name":"apply_patch","description":"Patch files","format":{"type":"grammar","syntax":"lark","definition":"start: \"x\""}},{"type":"function","name":"read","parameters":{"type":"object","properties":{}}}]}`,
			check: func(t *testing.T, got []byte) {
				tools := gjson.GetBytes(got, "tools").Array()
				names := map[string]bool{}
				for _, tl := range tools {
					if tl.Get("type").String() != "function" {
						t.Errorf("a %s tool sent: %s", tl.Get("type"), got)
					}
					names[tl.Get("name").String()] = true
				}
				if !names["apply_patch"] || !names["read"] {
					t.Errorf("tools %v, want apply_patch offered as a function beside read: %s", names, got)
				}
			}},
		{name: "web search tool", want: "/v1/responses", reply: responsesSSE("ok"),
			body: `{"model":"m1","stream":false,"input":"Hi","tools":[{"type":"web_search"},{"type":"function","name":"read","parameters":{"type":"object","properties":{}}}]}`,
			check: func(t *testing.T, got []byte) {
				for _, tl := range gjson.GetBytes(got, "tools").Array() {
					if tl.Get("type").String() != "function" {
						t.Errorf("a %s tool sent: %s", tl.Get("type"), got)
					}
				}
			}},
		{name: "namespace of functions relayed", want: "/v1/responses", reply: responsesWholeOK, ctype: "application/json",
			body: `{"model":"m1","stream":false,"input":"Hi","tools":[{"type":"namespace","name":"ns","tools":[{"type":"function","name":"f","parameters":{"type":"object","properties":{}}}]}]}`,
			check: func(t *testing.T, got []byte) {
				if gjson.GetBytes(got, "tools.0.type").String() != "namespace" {
					t.Errorf("the namespace not relayed as it came: %s", got)
				}
			}},
		{name: "custom tool call item", want: "/v1/responses", reply: responsesSSE("ok"),
			body: `{"model":"m1","stream":false,"input":[{"type":"message","role":"user","content":"Patch it"},{"type":"custom_tool_call","call_id":"c1","name":"apply_patch","input":"*** Begin Patch"},{"type":"custom_tool_call_output","call_id":"c1","output":"done"}],"tools":[{"type":"function","name":"read","parameters":{"type":"object","properties":{}}}]}`,
			check: func(t *testing.T, got []byte) {
				for _, it := range gjson.GetBytes(got, "input").Array() {
					switch it.Get("type").String() {
					case "", "message", "function_call", "function_call_output", "reasoning":
					default:
						t.Errorf("a %s item sent: %s", it.Get("type"), got)
					}
				}
				if !strings.Contains(string(got), "Begin Patch") || !strings.Contains(string(got), "done") {
					t.Errorf("the call or its output lost: %s", got)
				}
			}},
		{name: "too many images", want: "/v1/chat/completions", reply: chatSSEReply("OK"),
			body: `{"model":"m1","stream":false,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Look"},` + strings.Join(images, ",") + `]}]}`,
			check: func(t *testing.T, got []byte) {
				n := 0
				for _, m := range gjson.GetBytes(got, "messages").Array() {
					for _, part := range m.Get("content").Array() {
						if part.Get("type").String() == "image_url" {
							n++
						}
					}
				}
				if n == 0 || n > mistralMaxImages {
					t.Errorf("%d images sent, want at most %d: %.300s", n, mistralMaxImages, got)
				}
			}},
		{name: "values fitted", want: "/v1/responses", reply: responsesWholeOK, ctype: "application/json",
			body: `{"model":"m1","stream":false,"store":true,"background":false,"truncation":"auto","top_logprobs":5,"reasoning":{"effort":"high","summary":"auto"},"include":["reasoning.encrypted_content"],"input":"Hi"}`,
			check: func(t *testing.T, got []byte) {
				for _, k := range []string{"store", "truncation", "top_logprobs"} {
					if gjson.GetBytes(got, k).Exists() {
						t.Errorf("%s sent: %s", k, got)
					}
				}
				if r := gjson.GetBytes(got, "reasoning").Raw; r != `{"effort":"high"}` {
					t.Errorf("reasoning sent as %s", r)
				}
				if gjson.GetBytes(got, "background").Raw != "false" || !gjson.GetBytes(got, "include").Exists() || gjson.GetBytes(got, "input").String() != "Hi" {
					t.Errorf("what fits not sent as it came: %s", got)
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: c.reply, ctype: c.ctype}
			mistralUp(t, f, "studio-key")
			code, body := postTo(t, New(), "/v1/responses", c.body)
			if code != 200 || f.calls != 1 {
				t.Fatalf("%d after %d calls: %s", code, f.calls, body)
			}
			if f.path != c.want {
				t.Fatalf("went to %s, want %s: %.400s", f.path, c.want, f.got)
			}
			c.check(t, f.got)
		})
	}
}

// Mistral reads prompt_cache_key on its Responses API too: a Responses
// turn without one gets the same opaque hash of its session a Chat turn
// gets.
func TestMistralResponsesCacheKey(t *testing.T) {
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	keyOf := func(path, body string) string {
		f := &fake{t: t, reply: responsesWholeOK, ctype: "application/json"}
		if path == "/v1/chat/completions" {
			f.reply = chatWholeOK
		}
		mistralUp(t, f, "studio-key")
		if code, out := postWith(t, path, body, map[string]string{"X-Session-Id": "sess-1"}); code != 200 || f.calls != 1 {
			t.Fatalf("%d after %d calls: %s", code, f.calls, out)
		}
		return gjson.GetBytes(f.got, "prompt_cache_key").String()
	}
	r := keyOf("/v1/responses", `{"model":"m1","stream":false,"input":"Hi"}`)
	c := keyOf("/v1/chat/completions", `{"model":"m1","stream":false,"messages":[{"role":"user","content":"Hi"}]}`)
	if r == "" || r != c {
		t.Errorf("responses key %q, chat key %q: want the session's one", r, c)
	}
}

// Mistral keeps no response ("Responses are not stored"), so a turn
// naming the one before is sent whole, never as a delta after its id.
func TestMistralResponsesNoDelta(t *testing.T) {
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	up := newPrevUp(t, func(n int, body []byte) (int, string, string) {
		return 200, "application/json", keptReplyAfter(n, body)
	})
	s := prevSandbox(t, provider.Provider{ID: "mis", Name: "Mistral", Key: "studio-key", Models: []string{"m1"},
		Preset: "mistral", Chat: up.srv.URL + "/v1", Responses: up.srv.URL + "/v1"})
	responseID(t, askResponses(t, s, "", `{"model":"mis/m1","input":"first turn"}`))
	responseID(t, askResponses(t, s, "", `{"model":"mis/m1","previous_response_id":"resp_up1","input":"second turn"}`))
	q := up.last()
	in, _ := json.Marshal(q["input"])
	if up.calls() != 2 || q["previous_response_id"] != nil || !strings.Contains(string(in), "first turn") || !strings.Contains(string(in), "second turn") {
		t.Fatalf("%d calls, prev %v, input %s: want the second turn whole", up.calls(), q["previous_response_id"], in)
	}
}

// mistralSealRefusal is Mistral's answer, in its error shape, to a
// Responses input with a reasoning item that carries encrypted_content
// (jtbbtnt54249 on X: "Mistral: input: Value error, Reasoning items with
// encrypted_content are not supported; replay reasoning as plaintext
// content.").
const mistralSealRefusal = `{"object":"error","message":"input: Value error, Reasoning items with encrypted_content are not supported; replay reasoning as plaintext content.","type":"invalid_request_error","param":null,"code":"3051","raw_status_code":422}`

// codexSealedTurn is a Codex turn after an OpenAI model's: its reasoning
// as Codex keeps it (no id, content null, the summary and the seal), a
// call and its output, a reasoning item that is a seal alone, and the
// answer.
const codexSealedTurn = `{"type":"message","role":"user","content":[{"type":"input_text","text":"list the files"}]},` +
	`{"type":"reasoning","summary":[{"type":"summary_text","text":"**Listing files**\n\nI'll run ls in the workspace."}],"content":null,"encrypted_content":"gAAAAABpQ1x7sealed-by-openai-1"},` +
	`{"type":"function_call","name":"shell","arguments":"{\"command\":[\"ls\"]}","call_id":"call_1"},` +
	`{"type":"function_call_output","call_id":"call_1","output":"main.go\nREADME.md"},` +
	`{"type":"reasoning","summary":[],"content":null,"encrypted_content":"gAAAAABpQ1x9sealed-by-openai-2"},` +
	`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Two files: main.go and README.md."}]},` +
	`{"type":"message","role":"user","content":[{"type":"input_text","text":"open the readme"}]}`

// mistralSealRefuser answers as Mistral does: 422 for a request with a
// reasoning item that carries encrypted_content.
func mistralSealRefuser(body []byte) (int, string) {
	for _, it := range gjson.GetBytes(body, "input").Array() {
		if it.Get("type").String() == "reasoning" && it.Get("encrypted_content").Exists() && it.Get("encrypted_content").Type != gjson.Null {
			return 422, mistralSealRefusal
		}
	}
	return 0, ""
}

// mistralGotPlainReasoning checks what Mistral was sent of
// codexSealedTurn: no seal, the first reasoning's summary as its
// reasoning_text, the seal-only one left out, the rest as it came.
func mistralGotPlainReasoning(t *testing.T, got []byte) {
	t.Helper()
	// include (reasoning.encrypted_content) goes as it came: Mistral's
	// schema takes properties it doesn't name, and seals nothing
	if in := gjson.GetBytes(got, "input").Raw; strings.Contains(in, "encrypted_content") || strings.Contains(in, "gAAAAAB") {
		t.Fatalf("a seal went to Mistral: %s", in)
	}
	var kinds []string
	for _, it := range gjson.GetBytes(got, "input").Array() {
		kinds = append(kinds, it.Get("type").String())
		if it.Get("type").String() != "reasoning" {
			continue
		}
		if c := it.Get("content"); len(c.Array()) != 1 || c.Get("0.type").String() != "reasoning_text" || c.Get("0.text").String() != "**Listing files**\n\nI'll run ls in the workspace." {
			t.Errorf("reasoning went as %s, want its summary as reasoning_text", it.Raw)
		}
		if it.Get("summary.0.text").String() == "" {
			t.Errorf("its summary was lost: %s", it.Raw)
		}
	}
	if strings.Count(strings.Join(kinds, ","), "reasoning") != 1 {
		t.Errorf("input kinds %v: want the worded reasoning alone, the seal-only one left out", kinds)
	}
	for _, want := range []string{"list the files", "main.go\\nREADME.md", "Two files: main.go and README.md.", "open the readme", `"call_id":"call_1"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("Mistral wasn't sent %s: %s", want, got)
		}
	}
}

// A Codex conversation an OpenAI model began, carried on to a Mistral
// model (jtbbtnt54249 on X): Mistral refuses reasoning with
// encrypted_content on every request, so every one failed. Each route a
// Responses body takes to Mistral sends the reasoning as plaintext
// content, its summary its words, and a reasoning item with nothing but
// the seal goes; relayed or streamed, translated for a custom tool, on
// Codex's own route and on a Responses WebSocket.
func TestMistralSealedReasoningGoesPlain(t *testing.T) {
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	plain := `{"model":"m1","stream":%s,"store":false,"include":["reasoning.encrypted_content"],"reasoning":{"effort":"high","summary":"auto"},"input":[` + codexSealedTurn + `]%s}`
	fn := `,"tools":[{"type":"function","name":"shell","parameters":{"type":"object","properties":{}}}]`
	custom := `,"tools":[{"type":"custom","name":"apply_patch","format":{"type":"grammar","syntax":"lark","definition":"start: /.+/"}}]`
	for _, c := range []struct {
		name, path, body, reply, ctype string
	}{
		{"relayed", "/v1/responses", fmt.Sprintf(plain, "false", fn), responsesWholeOK, "application/json"},
		{"relayed stream", "/v1/responses", fmt.Sprintf(plain, "true", fn), responsesSSE("ok"), ""},
		{"translated for a custom tool", "/v1/responses", fmt.Sprintf(plain, "true", custom), responsesSSE("ok"), ""},
		{"codex route", CodexPath + "/responses", strings.Replace(fmt.Sprintf(plain, "true", fn), `"model":"m1"`, `"model":"fake/m1"`, 1), responsesSSE("ok"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: c.reply, ctype: c.ctype, refuse: mistralSealRefuser}
			mistralUp(t, f, "studio-key")
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
			if c.path != "/v1/responses" {
				req.Header.Set("Authorization", "Bearer chatgpt-token")
			}
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != 200 || f.calls != 1 || f.path != "/v1/responses" {
				t.Fatalf("%d after %d calls to %s: %s (sent %s)", rec.Code, f.calls, f.path, rec.Body, f.got)
			}
			mistralGotPlainReasoning(t, f.got)
		})
	}
	t.Run("websocket", func(t *testing.T) {
		f := &fake{t: t, reply: responsesSSE("ok"), refuse: mistralSealRefuser}
		mistralUp(t, f, "studio-key")
		_, ts := sockServer(t)
		sc, _, err := dialSock(t, ts, "/v1/responses", nil)
		if err != nil {
			t.Fatal(err)
		}
		got := sc.turn(create("", codexSealedTurn))
		if end := last(got); end.Get("type").String() != "response.completed" || f.calls != 1 {
			t.Fatalf("%d calls, ended %v (sent %s)", f.calls, got, f.got)
		}
		mistralGotPlainReasoning(t, f.got)
	})
}

// A routing group whose first member is OpenAI's (sealing its reasoning)
// and whose next is Mistral: while the first answers, its seal goes to it
// as it came; when it is down, Mistral takes the conversation over with
// the reasoning as plaintext. The rule is Mistral's: no other vendor's
// request changes.
func TestMistralSealedReasoningInAGroup(t *testing.T) {
	defer provider.MistralKeyKindForTest("studio-key", "api")()
	mis := &fake{t: t, reply: responsesSSE("from mistral"), refuse: mistralSealRefuser}
	mistralUp(t, mis, "studio-key")
	down := false
	oai := &fake{t: t, reply: responsesSSE("from openai")}
	oai.refuse = func([]byte) (int, string) {
		if down {
			return 429, `{"error":{"message":"Rate limit reached","type":"requests","code":"rate_limit_exceeded"}}`
		}
		return 0, ""
	}
	up := httptest.NewServer(oai)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "oai", Name: "OpenAI", Key: "sk-oai", Models: []string{"gpt-5"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"oai/gpt-5", "fake/m1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	body := `{"model":"group/mixed","stream":true,"store":false,"include":["reasoning.encrypted_content"],"input":[` + codexSealedTurn + `]}`

	code, out := postTo(t, New(), "/v1/responses", body)
	if code != 200 || !strings.Contains(out, "from openai") || mis.calls != 0 {
		t.Fatalf("first member: %d, Mistral asked %d times: %s", code, mis.calls, out)
	}
	if got, want := gjson.GetBytes(oai.got, "input").Raw, gjson.Get(body, "input").Raw; got != want {
		t.Errorf("OpenAI's input went as\n%s\nwant as it came\n%s", got, want)
	}

	down = true
	code, out = postTo(t, New(), "/v1/responses", body)
	if code != 200 || !strings.Contains(out, "from mistral") || mis.calls != 1 {
		t.Fatalf("after the switch: %d, Mistral asked %d times: %s (sent %s)", code, mis.calls, out, mis.got)
	}
	mistralGotPlainReasoning(t, mis.got)
}

// Reasoning Mistral can take goes byte for byte: its own reasoning_text
// with no seal, and a sealed item whose content is reasoning_text already
// keeps that content, the seal alone left out.
func TestMistralPlainReasoningKeepsWhatFits(t *testing.T) {
	p := provider.Provider{ID: "mis", Preset: "mistral", Key: "k", Responses: "https://api.mistral.ai/v1"}
	own := `{"model":"m1","input":[{"type":"reasoning","id":"rs_1","summary":[],"content":[{"type":"reasoning_text","text":"mine"}]},{"type":"message","role":"user","content":"go on"}]}`
	if got := mistralResponsesFit(p, []byte(own)); string(got) != own {
		t.Errorf("Mistral's own reasoning changed: %s", got)
	}
	sealed := `{"model":"m1","input":[{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"short"}],"content":[{"type":"reasoning_text","text":"the whole thought"}],"encrypted_content":"seal"}]}`
	got := mistralResponsesFit(p, []byte(sealed))
	if it := gjson.GetBytes(got, "input.0"); it.Get("encrypted_content").Exists() || it.Get("content.0.text").String() != "the whole thought" || it.Get("id").String() != "rs_1" || it.Get("summary.0.text").String() != "short" {
		t.Errorf("sealed reasoning with its text went as %s", got)
	}
	other := provider.Provider{ID: "oai", Key: "k", Responses: "https://api.openai.com/v1"}
	if got := mistralResponsesFit(other, []byte(sealed)); string(got) != sealed {
		t.Errorf("another vendor's body changed: %s", got)
	}
}
