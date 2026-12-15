package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// piCodemodeRequest is Pi 1.8.0's request with supportsOpenAIGrammarTools
// on, cut to its tools: codemode as the custom grammar tool it sends a
// Responses GPT, read as a function.
const piCodemodeRequest = `{"model":"relay/gpt-6.3-astra","stream":%t,"store":false,` +
	`"input":[{"role":"user","content":[{"type":"input_text","text":"run it"}]}],` +
	`"tools":[{"type":"custom","name":"codemode","description":"Run JavaScript.","format":{"type":"grammar","syntax":"lark","definition":"start: /.+/"}},` +
	`{"type":"function","name":"read","description":"Read a file.","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]},"strict":false},` +
	`{"type":"namespace","name":"tools","tools":[{"type":"custom","name":"apply_patch","description":"Patch.","format":{"type":"text"}}]}]}`

// relayedCallStream is a relay's model calling name as a function, the
// arguments in two pieces, as a relay that offered the custom tool as a
// function streams it, each event under its event: line.
func relayedCallStream(name, args string) string {
	half := len(args) / 2
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	call := `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"` + name + `","arguments":` + q(args) + `,"status":"completed"}`
	ev := func(typ, data string) string { return "event: " + typ + "\ndata: " + data }
	return sse(
		ev("response.created", `{"type":"response.created","response":{"id":"resp_1","status":"in_progress","output":[]}}`),
		ev("response.output_item.added", `{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+name+`","arguments":""}}`),
		ev("response.function_call_arguments.delta", `{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":`+q(args[:half])+`}`),
		ev("response.function_call_arguments.delta", `{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":`+q(args[half:])+`}`),
		ev("response.function_call_arguments.done", `{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":0,"arguments":`+q(args)+`}`),
		ev("response.output_item.done", `{"type":"response.output_item.done","output_index":0,"item":`+call+`}`),
		ev("response.completed", `{"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[`+call+`],"usage":{"input_tokens":10,"output_tokens":5}}}`),
	)
}

// A relay that offers its model a custom tool as a function hands the
// call back as a function_call with {"input": …}. magpie relayed it as it
// came, and Pi, which sent codemode as a custom tool since e8d63ca873 told
// it Responses models take grammar tools, stored {"input": …} where it
// reads {"code": …}: its next turn threw "Grammar tool call \"codemode\"
// requires argument \"code\" to be a string" (fylcr on Discord, a GPT-6.3
// Astra on two relays). The call now reaches the client as the custom
// tool's call, streamed as its input, as magpie's own translation gives
// it; Codex's apply_patch in a namespace likewise. A declared function's
// call, and a call the relay made custom itself, go as they came.
func TestRelayedFunctionCallToCustomToolGoesBackCustom(t *testing.T) {
	const code = "const r = await read({path: \"a.txt\"});\nconsole.log(\"done\\n\", r);"
	argsOf := func(key string) string { b, _ := json.Marshal(map[string]string{key: code}); return string(b) }
	for _, tt := range []struct {
		name, tool, args string
		stream           bool
		custom           bool // the client gets a custom_tool_call
		input            string
		namespace        string
	}{
		{name: "stream", tool: "codemode", args: argsOf("input"), stream: true, custom: true, input: code},
		{name: "whole", tool: "codemode", args: argsOf("input"), custom: true, input: code},
		{name: "another key", tool: "codemode", args: argsOf("code"), stream: true, custom: true, input: code},
		{name: "namespaced", tool: "tools__apply_patch", args: argsOf("input"), stream: true, custom: true, input: code, namespace: "tools"},
		{name: "declared function", tool: "read", args: `{"path":"a.txt"}`, stream: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fresh(t)
			noRests()
			t.Cleanup(noRests)
			relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				if !tt.stream {
					w.Header().Set("Content-Type", "application/json")
					b, _ := json.Marshal(tt.args)
					io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","output":[{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+tt.tool+`","arguments":`+string(b)+`,"status":"completed"}],"usage":{"input_tokens":10,"output_tokens":5}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, relayedCallStream(tt.tool, tt.args))
			}))
			t.Cleanup(relay.Close)
			if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-6.3-astra"}, Responses: relay.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(fmt.Sprintf(piCodemodeRequest, tt.stream)))
			req.Header.Set("User-Agent", "pi/1.8.0 (darwin; node/v22.22.0; arm64)")
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}

			var items []map[string]any // the call as each item the client got has it
			var streamed, doneInput string
			var sawArgs, sawInputDone bool
			if !tt.stream {
				var res struct {
					Output []map[string]any `json:"output"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
					t.Fatalf("%v: %s", err, rec.Body)
				}
				items = res.Output
			}
			for block := range strings.SplitSeq(rec.Body.String(), "\n\n") {
				var evName, data string
				for line := range strings.SplitSeq(block, "\n") {
					if v, ok := strings.CutPrefix(line, "event: "); ok {
						evName = v
					} else if v, ok := strings.CutPrefix(line, "data: "); ok {
						data = v
					}
				}
				if data == "" || data == "[DONE]" {
					continue
				}
				var ev map[string]any
				if err := json.Unmarshal([]byte(data), &ev); err != nil {
					t.Fatalf("%v: %s", err, data)
				}
				if evName != "" && evName != ev["type"] {
					t.Errorf("event: %s over a %v event", evName, ev["type"])
				}
				switch ev["type"] {
				case "response.output_item.added", "response.output_item.done":
					it, _ := ev["item"].(map[string]any)
					items = append(items, it)
				case "response.completed":
					out, _ := ev["response"].(map[string]any)["output"].([]any)
					for _, it := range out {
						im, _ := it.(map[string]any)
						items = append(items, im)
					}
				case "response.function_call_arguments.delta", "response.function_call_arguments.done":
					sawArgs = true
				case "response.custom_tool_call_input.delta":
					d, _ := ev["delta"].(string)
					streamed += d
				case "response.custom_tool_call_input.done":
					sawInputDone = true
					doneInput, _ = ev["input"].(string)
				}
			}
			if len(items) == 0 {
				t.Fatalf("no call reached the client:\n%s", rec.Body)
			}
			for _, it := range items {
				if !tt.custom {
					if it["type"] != "function_call" || it["name"] != tt.tool {
						t.Errorf("a declared function's call changed: %v", it)
					}
					continue
				}
				want := tt.tool
				if tt.namespace != "" {
					want = "apply_patch"
				}
				if it["type"] != "custom_tool_call" || it["name"] != want || it["arguments"] != nil {
					t.Fatalf("the client got %v, not a custom_tool_call to %s", it, want)
				}
				if ns, _ := it["namespace"].(string); ns != tt.namespace {
					t.Errorf("namespace %q, want %q", ns, tt.namespace)
				}
				if in, _ := it["input"].(string); in != tt.input && !(in == "" && it["status"] == nil) {
					t.Errorf("input %q, want %q", in, tt.input)
				}
			}
			if !tt.stream {
				return
			}
			if !tt.custom {
				if !sawArgs || sawInputDone {
					t.Errorf("a declared function's arguments events changed:\n%s", rec.Body)
				}
				return
			}
			if sawArgs {
				t.Errorf("a custom call's arguments went as a function's:\n%s", rec.Body)
			}
			if !sawInputDone || doneInput != tt.input {
				t.Errorf("custom_tool_call_input.done %v %q, want %q", sawInputDone, doneInput, tt.input)
			}
			if tt.args == argsOf("input") && streamed != tt.input {
				t.Errorf("streamed input %q, want %q", streamed, tt.input)
			}
		})
	}
}
