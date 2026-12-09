package gateway

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// customReplyPatch is the patch the upstream's apply_patch call carries,
// with what its escapes have to survive.
const customReplyPatch = "*** Begin Patch\n*** Add File: hello.go\n+package hello\n+\n+// Say \"hi\" <b>&</b> \\ é 😀\n+func Say() string { return \"hi\" }\n*** End Patch\n"

// customReplyStream is a Responses stream, as OpenAI's API writes one, in
// which the model says what it does, calls apply_patch (a custom tool, its
// input streamed in custom_tool_call_input deltas) and then exec_command.
func customReplyStream() string {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	p := customReplyPatch
	cuts := []string{p[:9], p[9:40], p[40:71], p[71:]}
	lines := []string{
		`event: response.created` + "\n" + `data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_0a1","object":"response","created_at":1765260000,"status":"in_progress","model":"vendor-coder","output":[]}}`,
		`event: response.in_progress` + "\n" + `data: {"type":"response.in_progress","sequence_number":1,"response":{"id":"resp_0a1","object":"response","created_at":1765260000,"status":"in_progress","model":"vendor-coder","output":[]}}`,
		`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","sequence_number":2,"output_index":0,"item":{"id":"msg_0a1","type":"message","status":"in_progress","content":[],"role":"assistant"}}`,
		`event: response.content_part.added` + "\n" + `data: {"type":"response.content_part.added","sequence_number":3,"item_id":"msg_0a1","output_index":0,"content_index":0,"part":{"type":"output_text","annotations":[],"text":""}}`,
		`event: response.output_text.delta` + "\n" + `data: {"type":"response.output_text.delta","sequence_number":4,"item_id":"msg_0a1","output_index":0,"content_index":0,"delta":"Adding hello.go."}`,
		`event: response.output_text.done` + "\n" + `data: {"type":"response.output_text.done","sequence_number":5,"item_id":"msg_0a1","output_index":0,"content_index":0,"text":"Adding hello.go."}`,
		`event: response.output_item.done` + "\n" + `data: {"type":"response.output_item.done","sequence_number":6,"output_index":0,"item":{"id":"msg_0a1","type":"message","status":"completed","content":[{"type":"output_text","annotations":[],"text":"Adding hello.go."}],"role":"assistant"}}`,
		`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","sequence_number":7,"output_index":1,"item":{"id":"ctc_0a1","type":"custom_tool_call","status":"in_progress","call_id":"call_Patch1","input":"","name":"apply_patch"}}`,
	}
	seq := 8
	for _, c := range cuts {
		lines = append(lines, `event: response.custom_tool_call_input.delta`+"\n"+`data: {"type":"response.custom_tool_call_input.delta","sequence_number":`+itoa(seq)+`,"output_index":1,"item_id":"ctc_0a1","delta":`+q(c)+`}`)
		seq++
	}
	item := `{"id":"ctc_0a1","type":"custom_tool_call","status":"completed","call_id":"call_Patch1","input":` + q(p) + `,"name":"apply_patch"}`
	call := `{"id":"fc_0a2","type":"function_call","status":"completed","arguments":"{\"cmd\":\"go build ./...\"}","call_id":"call_Exec2","name":"exec_command"}`
	lines = append(lines,
		`event: response.custom_tool_call_input.done`+"\n"+`data: {"type":"response.custom_tool_call_input.done","sequence_number":12,"output_index":1,"item_id":"ctc_0a1","input":`+q(p)+`}`,
		`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","sequence_number":13,"output_index":1,"item":`+item+`}`,
		`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","sequence_number":14,"output_index":2,"item":{"id":"fc_0a2","type":"function_call","status":"in_progress","arguments":"","call_id":"call_Exec2","name":"exec_command"}}`,
		`event: response.function_call_arguments.delta`+"\n"+`data: {"type":"response.function_call_arguments.delta","sequence_number":15,"item_id":"fc_0a2","output_index":2,"delta":"{\"cmd\":\"go build ./...\"}"}`,
		`event: response.function_call_arguments.done`+"\n"+`data: {"type":"response.function_call_arguments.done","sequence_number":16,"item_id":"fc_0a2","output_index":2,"arguments":"{\"cmd\":\"go build ./...\"}"}`,
		`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","sequence_number":17,"output_index":2,"item":`+call+`}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","sequence_number":18,"response":{"id":"resp_0a1","object":"response","created_at":1765260000,"status":"completed","model":"vendor-coder","output":[{"id":"msg_0a1","type":"message","status":"completed","content":[{"type":"output_text","annotations":[],"text":"Adding hello.go."}],"role":"assistant"},`+item+`,`+call+`],"usage":{"input_tokens":1200,"input_tokens_details":{"cached_tokens":0},"output_tokens":90,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":1290}}}`)
	return sse(lines...)
}

// customReplyWhole is the same reply as one JSON body, for a request asked
// whole.
func customReplyWhole() string {
	for _, l := range strings.Split(customReplyStream(), "\n") {
		if d, ok := strings.CutPrefix(l, "data: "); ok && gjson.Get(d, "type").String() == "response.completed" {
			return gjson.Get(d, "response").Raw
		}
	}
	return ""
}

// Codex's turn with web_search among its tools is translated (the search
// is done for it), and the upstream's reply came back with its
// custom_tool_call left out: Codex got the text and response.completed,
// saw a turn with nothing more to do, and stopped (Axel Burks on Discord,
// 0.1.6012: a vendor's model through a plugin stopped after a few tool
// calls, "继续" didn't help). Streamed and whole, the call reaches Codex as
// the custom_tool_call it runs, its input whole, beside the function call
// after it.
func TestUpstreamCustomCallReachesCodex(t *testing.T) {
	for _, stream := range []bool{true, false} {
		name := "whole"
		if stream {
			name = "streamed"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			var asked []byte
			vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked, _ = io.ReadAll(r.Body)
				if gjson.GetBytes(asked, "stream").Bool() {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, customReplyStream())
					return
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, customReplyWhole())
			}))
			t.Cleanup(vendor.Close)
			if err := provider.Save(provider.Provider{ID: "ven", Name: "Ven", Key: "k", Responses: vendor.URL + "/v1", Models: []string{"vendor-coder"}}); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(New().Handler())
			t.Cleanup(srv.Close)
			body := `{"model":"ven/vendor-coder","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `,
				"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"add hello.go and build"}]}],
				"tools":[{"type":"function","name":"exec_command","description":"Runs a command.","strict":false,
				  "parameters":{"type":"object","properties":{"cmd":{"type":"string"}},"required":["cmd"]}},
				 {"type":"custom","name":"apply_patch","description":"Edits files.","format":{"type":"grammar","syntax":"lark","definition":"start: begin_patch hunk+ end_patch"}},
				 {"type":"web_search","external_web_access":false}],"tool_choice":"auto","parallel_tool_calls":true}`
			res, err := http.Post(srv.URL+"/v1/responses", "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				b, _ := io.ReadAll(res.Body)
				t.Fatalf("%d %s", res.StatusCode, b)
			}
			// the translated path, which offers apply_patch as a function
			if !gjson.GetBytes(asked, `tools.#(name=="apply_patch").type`).Exists() {
				t.Fatalf("the upstream wasn't offered apply_patch: %s", asked)
			}
			var output []map[string]any
			var deltas strings.Builder
			end := ""
			if stream {
				sc := bufio.NewScanner(res.Body)
				sc.Buffer(make([]byte, 1<<20), 1<<20)
				for sc.Scan() {
					data, ok := strings.CutPrefix(sc.Text(), "data: ")
					if !ok {
						continue
					}
					var ev struct {
						Type     string         `json:"type"`
						Delta    string         `json:"delta"`
						Item     map[string]any `json:"item"`
						Response struct {
							Status string `json:"status"`
						} `json:"response"`
					}
					if json.Unmarshal([]byte(data), &ev) != nil {
						continue
					}
					switch ev.Type {
					case "response.custom_tool_call_input.delta":
						deltas.WriteString(ev.Delta)
					case "response.output_item.done":
						output = append(output, ev.Item)
					case "response.completed", "response.incomplete", "response.failed":
						end = ev.Type
					}
				}
				if end != "response.completed" {
					t.Errorf("ended by %q", end)
				}
			} else {
				var whole struct {
					Status string           `json:"status"`
					Output []map[string]any `json:"output"`
				}
				b, _ := io.ReadAll(res.Body)
				if err := json.Unmarshal(b, &whole); err != nil {
					t.Fatalf("%v: %s", err, b)
				}
				output = whole.Output
				end = whole.Status
				if end != "completed" {
					t.Errorf("status %q", end)
				}
			}
			var kinds []string
			var patch, exec map[string]any
			for _, it := range output {
				kinds = append(kinds, it["type"].(string))
				switch it["type"] {
				case "custom_tool_call":
					patch = it
				case "function_call":
					exec = it
				}
			}
			if patch == nil {
				t.Fatalf("no custom_tool_call reached Codex; items %v", kinds)
			}
			if patch["name"] != "apply_patch" || patch["call_id"] != "call_Patch1" || patch["input"] != customReplyPatch {
				t.Errorf("custom_tool_call %v, want apply_patch call_Patch1 with the patch", patch)
			}
			if stream && deltas.String() != customReplyPatch {
				t.Errorf("input deltas %q, want the patch", deltas.String())
			}
			if exec == nil || exec["name"] != "exec_command" || exec["arguments"] != `{"cmd":"go build ./..."}` || exec["call_id"] != "call_Exec2" {
				t.Errorf("function_call %v", exec)
			}
			if want := "message,custom_tool_call,function_call"; strings.Join(kinds, ",") != want {
				t.Errorf("items %v, want %s", kinds, want)
			}
		})
	}
}
