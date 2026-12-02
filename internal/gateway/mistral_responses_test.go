package gateway

import (
	"encoding/json"
	"fmt"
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
