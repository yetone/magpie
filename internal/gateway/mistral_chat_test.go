package gateway

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// mistralChatTakes are the fields of Mistral's ChatCompletionRequest
// (https://docs.mistral.ai/openapi.yaml, additionalProperties false), and
// stream_options, which every streamed translation has sent it.
var mistralChatTakes = []string{"frequency_penalty", "guardrails", "logprobs", "max_tokens", "messages", "metadata", "min_tokens",
	"model", "n", "parallel_tool_calls", "prediction", "presence_penalty", "prompt_cache_key", "prompt_logprobs", "prompt_mode",
	"random_seed", "reasoning_effort", "repetition_penalty", "response_format", "safe_prompt", "service_tier", "stop", "stream",
	"temperature", "tool_choice", "tools", "top_k", "top_logprobs", "top_p", "top_prompt_logprobs", "watermarking", "stream_options"}

// mistralRefuseNamed answers as Mistral's chat completions now do a body
// with a field it doesn't know: 422, the first such field named in a plain
// message, code 3051, the shape CyberCaius's DeepSeek Harness got:
// "Mistral: store: Extra inputs are not permitted (HTTP 422, 3051)".
func mistralRefuseNamed(body []byte) (int, string) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return 0, ""
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return 0, ""
		}
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return 0, ""
		}
		if name, _ := k.(string); !slices.Contains(mistralChatTakes, name) {
			return 422, `{"object":"error","message":"` + name + `: Extra inputs are not permitted","type":"invalid_request_error","param":null,"code":"3051","raw_status_code":422}`
		}
	}
	return 0, ""
}

// mistralChatServer is a gateway whose provider is Mistral's preset, its
// Chat Completions the fake f.
func mistralChatServer(t *testing.T, f *fake, preset string) *Server {
	t.Helper()
	up := setup(t, provider.Chat, f)
	p, _ := provider.Find("fake")
	p.Preset, p.Chat = preset, up.URL+"/v1"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	return New()
}

var mistralOK = []string{
	`data: {"id":"c1","model":"m1","choices":[{"delta":{"content":"ok"}}]}`,
	`data: {"id":"c1","choices":[{"delta":{},"finish_reason":"stop"}]}`,
	`data: [DONE]`,
}

// DeepSeek Harness 0.3.0-rc.2's pi-ai asks an OpenAI-compatible endpoint
// with store false and max_completion_tokens (openai-completions.js
// buildParams), and Mistral turned it away: "store: Extra inputs are not
// permitted" (CyberCaius on Discord). It reaches Mistral in one call, with
// store left out whatever its value, the reply's length as max_tokens,
// and the rest as it was sent.
func TestDeepSeekHarnessStoreNeverReachesMistral(t *testing.T) {
	tools := `[{"type":"function","function":{"name":"read","description":"Read a file","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]},"strict":false}}]`
	for _, store := range []string{"false", "true", "null"} {
		f := &fake{t: t, reply: sse(mistralOK...), refuse: mistralRefuseNamed}
		srv := mistralChatServer(t, f, "mistral")
		body := `{"model":"m1","messages":[{"role":"system","content":"You are DeepSeek Harness."},{"role":"user","content":"keep the \"store\": false here"}],` +
			`"stream":true,"stream_options":{"include_usage":true},"store":` + store + `,"max_completion_tokens":32000,"reasoning_effort":"high","tools":` + tools + `}`
		code, reply := postTo(t, srv, "/v1/chat/completions", body)
		if code != 200 || !strings.Contains(reply, `"ok"`) {
			t.Fatalf("store %s: %d %s", store, code, reply)
		}
		if f.calls != 1 {
			t.Errorf("store %s: %d upstream calls, want 1", store, f.calls)
		}
		var sent map[string]json.RawMessage
		if err := json.Unmarshal(f.got, &sent); err != nil {
			t.Fatalf("Mistral was sent %s", f.got)
		}
		for _, k := range []string{"store", "max_completion_tokens"} {
			if _, ok := sent[k]; ok {
				t.Errorf("store %s: %s reached Mistral: %s", store, k, f.got)
			}
		}
		if string(sent["max_tokens"]) != "32000" {
			t.Errorf("store %s: max_tokens %s, want 32000", store, sent["max_tokens"])
		}
		if string(sent["tools"]) != tools || string(sent["reasoning_effort"]) != `"high"` || string(sent["stream_options"]) != `{"include_usage":true}` {
			t.Errorf("store %s: the rest didn't go as sent: %s", store, f.got)
		}
		if !strings.Contains(string(sent["messages"]), `keep the \"store\": false here`) {
			t.Errorf("store %s: a message's text was touched: %s", store, sent["messages"])
		}
	}
}

// Every OpenAI field Mistral's schema has no room for is left out, and
// OpenAI's names for what it takes under its own are given as its: a body
// that names both keeps Mistral's.
func TestMistralChatFieldsFit(t *testing.T) {
	f := &fake{t: t, reply: sse(mistralOK...), refuse: mistralRefuseNamed}
	srv := mistralChatServer(t, f, "mistral")
	tools := `[{"type":"function","function":{"name":"read","parameters":{"type":"object"}}}]`
	body := `{"model":"m1","messages":[{"role":"user","content":"hi"}],"stream":true,"store":true,"user":"u1","safety_identifier":"s1",` +
		`"prompt_cache_retention":"24h","verbosity":"low","logit_bias":{"1":2},"seed":7,"metadata":{"call_source":"x"},` +
		`"tools":` + tools + `,"parallel_tool_calls":false,"prompt_cache_key":"k"}`
	if code, reply := postTo(t, srv, "/v1/chat/completions", body); code != 200 || f.calls != 1 {
		t.Fatalf("%d after %d calls: %s", code, f.calls, reply)
	}
	var sent map[string]json.RawMessage
	json.Unmarshal(f.got, &sent)
	for k := range sent {
		if !slices.Contains(mistralChatTakes, k) {
			t.Errorf("%s reached Mistral", k)
		}
	}
	for k, want := range map[string]string{"random_seed": "7", "metadata": `{"call_source":"x"}`, "parallel_tool_calls": "false",
		"prompt_cache_key": `"k"`, "tools": tools} {
		if string(sent[k]) != want {
			t.Errorf("%s = %s, want %s: %s", k, sent[k], want, f.got)
		}
	}
	// the other vendors' switches and OpenAI's audio and search
	f.calls = 0
	other := `{"model":"m1","messages":[{"role":"user","content":"hi"}],"stream":true,"prompt_cache_options":{"x":1},"modalities":["text"],` +
		`"audio":null,"web_search_options":{},"thinking":{"type":"enabled"},"enable_thinking":true}`
	if code, reply := postTo(t, srv, "/v1/chat/completions", other); code != 200 || f.calls != 1 {
		t.Fatalf("other fields: %d after %d calls: %s", code, f.calls, reply)
	}

	// the rest of them, which the gateway reads on the way (a reasoning
	// object, legacy functions), are left out by the fit itself, and
	// every other byte keeps its place
	in := `{"model":"m1", "functions":[{"name":"f"}],"function_call":"auto","messages":[{"role":"user","content":"\"store\":true"}],` +
		`"reasoning":{"effort":"low"},"store":null,"seed" : 5,"top_k":3}`
	want := `{"model":"m1", "messages":[{"role":"user","content":"\"store\":true"}],"random_seed" : 5,"top_k":3}`
	if got := string(mistralChatFit([]byte(in))); got != want {
		t.Errorf("fit:\n%s\nwant\n%s", got, want)
	}

	both := `{"model":"m1","messages":[{"role":"user","content":"hi"}],"max_tokens":10,"max_completion_tokens":20,"seed":1,"random_seed":2}`
	f.calls = 0
	if code, _ := postTo(t, srv, "/v1/chat/completions", both); code != 200 || f.calls != 1 {
		t.Fatalf("both names: %d after %d calls", code, f.calls)
	}
	json.Unmarshal(f.got, &sent)
	if string(sent["max_tokens"]) != "10" || string(sent["random_seed"]) != "2" || sent["max_completion_tokens"] != nil || sent["seed"] != nil {
		t.Errorf("both names: %s", f.got)
	}
}

// A request on another API is translated to Mistral's Chat without them
// too: a Responses client's store and user, and a Messages client's.
func TestMistralTranslatedChatFits(t *testing.T) {
	for _, c := range []struct{ path, body string }{
		{"/v1/responses", `{"model":"m1","input":"hi","stream":true,"store":true,"user":"u1","safety_identifier":"s1","max_output_tokens":100}`},
		{"/v1/responses", `{"model":"m1","input":"hi","stream":true,"store":false}`},
		{"/v1/messages", `{"model":"m1","max_tokens":100,"stream":true,"metadata":{"user_id":"u1"},"messages":[{"role":"user","content":"hi"}]}`},
	} {
		f := &fake{t: t, reply: sse(mistralOK...), refuse: mistralRefuseNamed}
		srv := mistralChatServer(t, f, "mistral")
		code, reply := postTo(t, srv, c.path, c.body)
		if code != 200 || f.calls != 1 {
			t.Errorf("%s %s: %d after %d calls: %s", c.path, c.body, code, f.calls, reply)
			continue
		}
		var sent map[string]json.RawMessage
		json.Unmarshal(f.got, &sent)
		for k := range sent {
			if !slices.Contains(mistralChatTakes, k) {
				t.Errorf("%s: %s reached Mistral: %s", c.path, k, f.got)
			}
		}
	}
}

// The rule is Mistral's: another vendor's Chat request keeps store,
// max_completion_tokens, seed, user and the rest as they were sent.
func TestOtherVendorsKeepStore(t *testing.T) {
	for _, preset := range []string{"", "openai", "deepseek"} {
		f := &fake{t: t, reply: sse(mistralOK...)}
		srv := mistralChatServer(t, f, preset)
		body := `{"model":"m1","messages":[{"role":"user","content":"hi"}],"stream":true,"store":false,"user":"u1","seed":3,"verbosity":"low"}`
		if code, reply := postTo(t, srv, "/v1/chat/completions", body); code != 200 {
			t.Fatalf("%q: %d %s", preset, code, reply)
		}
		var sent map[string]json.RawMessage
		json.Unmarshal(f.got, &sent)
		for k, want := range map[string]string{"store": "false", "user": `"u1"`, "seed": "3", "verbosity": `"low"`} {
			if string(sent[k]) != want {
				t.Errorf("%q: %s = %s, want %s: %s", preset, k, sent[k], want, f.got)
			}
		}
		if _, ok := sent["random_seed"]; ok {
			t.Errorf("%q: seed renamed for another vendor: %s", preset, f.got)
		}
	}
	// and OpenAI's max_completion_tokens goes to it as it came
	f := &fake{t: t, reply: sse(mistralOK...)}
	srv := mistralChatServer(t, f, "openai")
	if code, _ := postTo(t, srv, "/v1/chat/completions", `{"model":"m1","messages":[{"role":"user","content":"hi"}],"store":true,"max_completion_tokens":50}`); code != 200 {
		t.Fatalf("openai: %d", code)
	}
	if !strings.Contains(string(f.got), `"max_completion_tokens":50`) || !strings.Contains(string(f.got), `"store":true`) {
		t.Errorf("openai was sent %s", f.got)
	}
}

// An upstream that isn't known as Mistral (a relay before it) and answers
// Mistral's new refusal is asked again without the field it names, and
// not sent it again: the refusal is read as the extra_forbidden list was.
func TestExtraInputsRefusalAskedAgain(t *testing.T) {
	f := &fake{t: t, reply: sse(mistralOK...), refuse: mistralRefuseNamed}
	setup(t, provider.Chat, f)
	srv := New()
	body := `{"model":"m1","stream":true,"store":false,"messages":[{"role":"user","content":"hi"}],"max_tokens":20}`
	for i, want := range []int{2, 1} {
		calls := f.calls
		code, reply := postTo(t, srv, "/v1/chat/completions", body)
		if code != 200 || !strings.Contains(reply, `"ok"`) {
			t.Fatalf("ask %d: %d %s", i, code, reply)
		}
		if n := f.calls - calls; n != want {
			t.Errorf("ask %d: %d upstream calls, want %d", i, n, want)
		}
	}
}

// The words Pydantic's refusal of an extra field comes in, read as the
// refusal of that top-level field and no other: a nested field of the
// same name is a message's, not the request's.
func TestExtraInputsFieldRead(t *testing.T) {
	body := []byte(`{"model":"m","store":false,"metadata":{},"user":"u"}`)
	for _, c := range []struct {
		msg  string
		want []string
	}{
		{`{"object":"error","message":"store: Extra inputs are not permitted","type":"invalid_request_error","param":null,"code":"3051"}`, []string{"store"}},
		{`{"error":{"message":"store: Extra inputs are not permitted","type":"invalid_request_error","param":"store","code":"3051"}}`, []string{"store"}},
		{`{"error":{"message":"body.store: Extra inputs are not permitted","param":"body.store"}}`, []string{"store"}},
		{`{"message":"store: Extra inputs are not permitted; metadata: Extra inputs are not permitted"}`, []string{"store", "metadata"}},
		{`{"detail":"1 validation error for ChatCompletionRequest\nstore\n  Extra inputs are not permitted [type=extra_forbidden, input_value=False, input_type=bool]"}`, []string{"store"}},
		{`{"message":"messages.1.store: Extra inputs are not permitted"}`, nil},
		{`{"detail":"1 validation error\nmessages.0.store\n  Extra inputs are not permitted [type=extra_forbidden]"}`, nil},
		{`{"message":"store: Input should be false"}`, nil},
	} {
		got := refusedOptional(422, []byte(c.msg), body)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.msg, got, c.want)
		}
	}
}
