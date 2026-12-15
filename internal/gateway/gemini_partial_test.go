package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

const streamToolConfig = `"toolConfig":{"functionCallingConfig":{"streamFunctionCallArguments":true}}`

func TestGeminiPartialArguments(t *testing.T) {
	decode := decoder(provider.Gemini)
	var starts int
	var args, stop string
	for _, chunk := range []string{
		`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write","partialArgs":[{"jsonPath":"$.items[0].label","stringValue":"A","willContinue":true}],"willContinue":true}}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write","partialArgs":[{"jsonPath":"$.items[0].label","stringValue":"B"},{"jsonPath":"$.items[0].value","numberValue":0},{"jsonPath":"$.items[1].label","stringValue":""}],"willContinue":true}}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.items[1].value","nullValue":"NULL_VALUE"},{"jsonPath":"$.flags[0]","boolValue":false},{"jsonPath":"$.flags[1]","boolValue":true},{"jsonPath":"$.total","numberValue":9007199254740993}]}}]},"finishReason":"STOP"}]}`,
	} {
		before := len(args)
		err := decode(chunk, func(e Event) {
			switch e.Kind {
			case KToolStart:
				starts++
			case KToolArgs:
				args += e.Text
			case KStop:
				stop = e.Stop
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(args) == before {
			t.Fatal("no argument delta before the next chunk")
		}
	}
	const want = `{"items":[{"label":"AB","value":0},{"label":"","value":null}],"flags":[false,true],"total":9007199254740993}`
	if starts != 1 || stop != "tool" || args != want {
		t.Errorf("%d starts, stop %q, args %s", starts, stop, args)
	}
}

// Relays can serialize an unused field with its default value. The
// response still has just one set of arguments.
func TestGeminiPartialArgumentsEmptyFields(t *testing.T) {
	for _, fields := range []string{
		`"args":{"content":"ok"},"partialArgs":null`,
		`"args":{"content":"ok"},"partialArgs":[]`,
		`"args":null,"partialArgs":[{"jsonPath":"$.content","stringValue":"ok"}]`,
		`"args":{},"partialArgs":[{"jsonPath":"$.content","stringValue":"ok"}]`,
		`"args":{ },"partialArgs":[{"jsonPath":"$.content","stringValue":"ok"}]`,
	} {
		var args string
		err := decoder(provider.Gemini)(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write",`+fields+`}}]},"finishReason":"STOP"}]}`, func(e Event) {
			if e.Kind == KToolArgs {
				args += e.Text
			}
		})
		if err != nil || args != `{"content":"ok"}` {
			t.Errorf("%s yielded %s, %v", fields, args, err)
		}
	}
}

func TestGeminiPartialArgumentsCutShort(t *testing.T) {
	for _, tail := range []string{
		`{"candidates":[{"finishReason":"STOP"}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{}}]},"finishReason":"STOP"}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.other","stringValue":"B"}]}}]},"finishReason":"STOP"}]}`,
	} {
		decode := decoder(provider.Gemini)
		emit := func(e Event) {
			if e.Kind == KStop && e.Stop == "tool" {
				t.Error("unfinished call offered as complete")
			}
		}
		if err := decode(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write","partialArgs":[{"jsonPath":"$.content","stringValue":"A","willContinue":true}],"willContinue":true}}]}}]}`, emit); err != nil {
			t.Fatal(err)
		}
		if err := decode(tail, emit); err == nil {
			t.Errorf("accepted a truncated argument before %s", tail)
		}
	}
}

func TestGeminiPartialInvalidPaths(t *testing.T) {
	// A gap, a repeated key or a different type of container would
	// silently change the arguments a tool receives.
	for _, args := range []string{
		`{"jsonPath":"$.ids[1]","numberValue":1}`,
		`{"jsonPath":"$.a","numberValue":1},{"jsonPath":"$.b","numberValue":2},{"jsonPath":"$.a","numberValue":3}`,
		`{"jsonPath":"$.a[0]","numberValue":1},{"jsonPath":"$.a.field","numberValue":2}`,
		`{"jsonPath":"$.a","numberValue":1,"stringValue":"2"}`,
	} {
		decode := decoder(provider.Gemini)
		if err := decode(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write","partialArgs":[`+args+`]}}]},"finishReason":"STOP"}]}`, func(Event) {}); err == nil {
			t.Errorf("accepted invalid partial arguments: %s", args)
		}
	}
}

func TestGeminiPartialArgumentsBracketPath(t *testing.T) {
	var args string
	decode := decoder(provider.Gemini)
	for _, chunk := range []string{
		`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write","partialArgs":[{"jsonPath":"$['file.name']","stringValue":"a.txt"},{"jsonPath":"$.meta['[0]']","stringValue":"x","willContinue":true}],"willContinue":true}}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.meta['[0]']","stringValue":"y"}]}}]},"finishReason":"STOP"}]}`,
	} {
		if err := decode(chunk, func(e Event) {
			if e.Kind == KToolArgs {
				args += e.Text
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	const want = `{"file.name":"a.txt","meta":{"[0]":"xy"}}`
	if args != want {
		t.Errorf("args = %s, want %s", args, want)
	}
}

func TestGeminiPartialArgumentsStreamOffAndTargets(t *testing.T) {
	r, err := readChat([]byte(`{"stream":true,`+streamToolConfig+`,"tools":[{"type":"function","function":{"name":"write"}}],"messages":[{"role":"user","content":"Hello."}]}`), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		p    provider.Provider
		want bool
	}{
		{"relay stream", provider.Provider{ID: "relay", Gemini: "https://example.invalid/v1beta", Key: "k"}, true},
		{"relay whole", provider.Provider{ID: "relay", Gemini: "https://example.invalid/v1beta", Key: "k", StreamOff: true}, false},
		{"ai studio", provider.Provider{ID: "google", Gemini: "https://generativelanguage.googleapis.com/v1beta", Key: "k"}, false},
		{"vertex stream", provider.Provider{ID: "vx", Vertex: &provider.Vertex{Project: "p", Location: "global"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := buildFor(tc.p, provider.Gemini, r, "gemini-3.8-flash")
			if err != nil {
				t.Fatal(err)
			}
			flag := gjson.GetBytes(b, "toolConfig.functionCallingConfig.streamFunctionCallArguments")
			if flag.Exists() != tc.want || tc.want && flag.Type != gjson.True {
				t.Errorf("%s: streamFunctionCallArguments = %s, want %t", tc.name, flag.Raw, tc.want)
			}
		})
	}
	// Code Assist (Gemini CLI / Antigravity) does not receive streamFunctionCallArguments.
	for _, agent := range []string{"gemini", "antigravity"} {
		ca := buildCodeAssist(r, "gemini-3.8-flash", agent)
		if flag := gjson.GetBytes(ca, "request.toolConfig.functionCallingConfig.streamFunctionCallArguments"); flag.Exists() {
			t.Errorf("codeassist %s: unexpected streamFunctionCallArguments = %s", agent, flag.Raw)
		}
	}
}

// A Chat client on Vertex AI (#9072). Google names the call once. The
// following parts may have only the next piece of an argument, then an
// empty functionCall to end the call.
func TestVertexChatArgumentStream(t *testing.T) {
	v := &vertexUp{reply: func(_ int, _ map[string]any) (int, string) {
		return 200, vertexSSE(
			`{"candidates":[{"content":{"parts":[{"functionCall":{"id":"call_1","name":"write","willContinue":true},"thoughtSignature":"`+vertexCallSig+`"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.content","stringValue":"青灯\"\n","willContinue":true}],"willContinue":true}}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.content","stringValue":"\\渡桥","willContinue":true}],"willContinue":true}}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"partialArgs":[{"jsonPath":"$.content"}],"willContinue":true}},{"functionCall":{}}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"write","id":"call_2","args":{"content":"end"}}}]},"finishReason":"STOP"}]}`,
		)
	}}
	s := vertexServe(t, v, vertexLevels)
	out := vertexAsk(t, s, "/v1/chat/completions", `{"model":"google-vertex/gemini-4-carbon","stream":true,`+streamToolConfig+`,
		"messages":[{"role":"user","content":"Write two notes."}],
		"tools":[{"type":"function","function":{"name":"write","parameters":{"type":"object","properties":{"content":{"type":"string"}}}}}],
		"tool_choice":{"type":"function","function":{"name":"write"}}}`)
	body, _ := json.Marshal(v.last(t).body)
	fc := gjson.GetBytes(body, "toolConfig.functionCallingConfig")
	if fc.Get("streamFunctionCallArguments").Type != gjson.True || fc.Get("mode").Str != "ANY" || fc.Get("allowedFunctionNames.0").Str != "write" {
		t.Errorf("functionCallingConfig = %s", fc)
	}
	var ids, chunks []string
	var args [2]string
	var finish string
	err := readSSE(strings.NewReader(out), func(_, data string) error {
		choice := gjson.Get(data, "choices.0")
		for _, call := range choice.Get("delta.tool_calls").Array() {
			i := call.Get("index").Int()
			if i < 0 || i >= 2 || !call.Get("index").Exists() {
				t.Fatalf("unexpected call index: %s", call)
			}
			if call.Get("function.name").Str == "write" {
				ids = append(ids, call.Get("id").Str)
			}
			piece := call.Get("function.arguments").Str
			args[i] += piece
			if i == 0 && piece != "" {
				chunks = append(chunks, piece)
			}
		}
		if reason := choice.Get("finish_reason").Str; reason != "" {
			finish = reason
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != signedID("call_1", vertexCallSig) || ids[1] != "call_2" || finish != "tool_calls" {
		t.Errorf("calls %q, finish %q", ids, finish)
	}
	if len(chunks) < 2 || !strings.Contains(chunks[0], "青灯") || !strings.Contains(chunks[1], "渡桥") ||
		args[0] != `{"content":"青灯\"\n\\渡桥"}` || args[1] != `{"content":"end"}` {
		t.Errorf("first call in pieces: %q, second: %s", chunks, args[1])
	}
}

func TestVertexChatArgumentStreamOptIn(t *testing.T) {
	v := &vertexUp{}
	s := vertexServe(t, v, vertexLevels)
	const extra = `"extra_body":{"google":{"tool_config":{"function_calling_config":{"stream_function_call_arguments":true}}}}`
	for _, tc := range []struct {
		name, model, options string
		want                 bool
	}{
		{"extra_body", "gemini-3.8-flash", `"stream":true,` + extra, true},
		{"default", "gemini-3.8-flash", `"stream":true`, false},
		{"string", "gemini-3.8-flash", `"stream":true,"toolConfig":{"functionCallingConfig":{"streamFunctionCallArguments":"true"}}`, false},
		{"off", "gemini-3.8-flash", `"stream":true,"toolConfig":{"functionCallingConfig":{"streamFunctionCallArguments":false}},` + extra, false},
		{"whole", "gemini-3.8-flash", `"stream":false,` + streamToolConfig, false},
		{"none", "gemini-3.8-flash", `"stream":true,"tool_choice":"none",` + streamToolConfig, false},
		{"older", "gemini-2.5-pro", `"stream":true,` + streamToolConfig, false},
		{"flash-lite", "gemini-3.1-flash-lite-preview", `"stream":true,` + streamToolConfig, false},
		{"flash-lite-mixed-case", "Gemini-3.1-Flash-Lite-Preview", `"stream":true,` + streamToolConfig, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vertexAsk(t, s, "/v1/chat/completions", `{"model":"google-vertex/`+tc.model+`",`+tc.options+`,
				"messages":[{"role":"user","content":"Hello."}],"tools":[{"type":"function","function":{"name":"write"}}]}`)
			body, _ := json.Marshal(v.last(t).body)
			flag := gjson.GetBytes(body, "toolConfig.functionCallingConfig.streamFunctionCallArguments")
			if flag.Exists() != tc.want || tc.want && flag.Type != gjson.True {
				t.Errorf("streamFunctionCallArguments = %s, want present and true only if %t", flag.Raw, tc.want)
			}
		})
	}
}
