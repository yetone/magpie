package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// commandCodeStrict stands in for Command Code's Provider API as it
// answered plugins#2959: a custom tool call in the input is read while the
// request offers a tool, and is the 400 the reporter got when it offers
// none. It keeps the bodies it was sent.
func commandCodeStrict(t *testing.T, id, preset string, models ...string) *[][]byte {
	t.Helper()
	fresh(t)
	var mu sync.Mutex
	got := &[][]byte{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		*got = append(*got, b)
		mu.Unlock()
		var q struct {
			Tools []json.RawMessage `json:"tools"`
		}
		json.Unmarshal(b, &q)
		if len(q.Tools) == 0 && bytes.Contains(b, []byte(`"custom_tool_call`)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"The provider rejected this request","type":"invalid_request_error","param":"input"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"resp_1"}}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Patched main.go."}]}}`,
			`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":9,"output_tokens":2}}}`))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: id, Name: id, Preset: preset, Key: "k", Models: models,
		Responses: up.URL + "/provider/v1"}); err != nil {
		t.Fatal(err)
	}
	return got
}

// a thread's apply_patch and exec calls as Codex 0.180 keeps them, a
// function call beside them
const patchedThread = `{"type":"message","role":"user","content":[{"type":"input_text","text":"fix it"}]},` +
	`{"type":"custom_tool_call","id":"ctc_1","status":"completed","call_id":"call_1","name":"apply_patch","input":"*** Begin Patch\n+a < b && \"c\"\n*** End Patch"},` +
	`{"type":"custom_tool_call_output","id":"ctco_1","call_id":"call_1","output":"Done <ok>"},` +
	`{"type":"function_call","id":"fc_1","call_id":"call_2","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"},` +
	`{"type":"function_call_output","call_id":"call_2","output":"main.go"},` +
	`{"type":"custom_tool_call","id":"ctc_2","call_id":"call_3","name":"exec","namespace":"code","input":""},` +
	`{"type":"custom_tool_call_output","call_id":"call_3","output":[{"type":"input_text","text":"one "},{"type":"input_text","text":"two"}]},` +
	`{"type":"custom_tool_call","call_id":"call_4","name":"view","input":"a.png"},` +
	`{"type":"custom_tool_call_output","call_id":"call_4","output":[{"type":"input_text","text":"see"},{"type":"input_image","image_url":"data:image/png;base64,AAAA"}]}`

const summarise = `,{"type":"message","role":"user","content":[{"type":"input_text","text":"You are performing a CONTEXT CHECKPOINT COMPACTION."}]}`

// inputSent is the input of the one request that was sent, by item.
func inputSent(t *testing.T, got *[][]byte) []map[string]any {
	t.Helper()
	if len(*got) != 1 {
		t.Fatalf("%d requests were sent, want 1", len(*got))
	}
	var q struct {
		Input []map[string]any `json:"input"`
	}
	if err := json.Unmarshal((*got)[0], &q); err != nil {
		t.Fatal(err)
	}
	return q.Input
}

// Codex's own compaction of a thread that ran custom tools, on a Command
// Code model of another vendor's: it offers no tool, and its custom calls
// go as function calls, everything else as Codex sent it.
func TestCommandCodeCompactsAThreadWithCustomCalls(t *testing.T) {
	const flash = "deepseek/deepseek-v4.1-flash"
	for _, tools := range []string{`"tools":[],"tool_choice":"auto",`, `"tools":null,`, ``} {
		got := commandCodeStrict(t, "commandcode", "commandcode", flash)
		code, body := post(t, "/v1/responses", `{"model":"commandcode/`+flash+`","stream":true,"store":false,`+tools+
			`"input":[`+patchedThread+summarise+`]}`)
		if code != 200 || !strings.Contains(body, "Patched main.go.") {
			t.Fatalf("%s status %d: %s", tools, code, body)
		}
		// what a DeepSeek model needs before a call (its empty reasoning)
		// is not this test's
		var in []string
		for _, it := range inputSent(t, got) {
			if it["type"] != "reasoning" {
				b, _ := marshalPlain(it)
				in = append(in, string(b))
			}
		}
		want := []string{
			`{"arguments":"{\"input\":\"*** Begin Patch\\n+a < b && \\\"c\\\"\\n*** End Patch\"}","call_id":"call_1","name":"apply_patch","status":"completed","type":"function_call"}`,
			`{"call_id":"call_1","output":"Done <ok>","type":"function_call_output"}`,
			`{"arguments":"{\"cmd\":\"ls\"}","call_id":"call_2","id":"fc_1","name":"exec_command","type":"function_call"}`,
			`{"call_id":"call_2","output":"main.go","type":"function_call_output"}`,
			`{"arguments":"{\"input\":\"\"}","call_id":"call_3","name":"exec","namespace":"code","type":"function_call"}`,
			`{"call_id":"call_3","output":"one two","type":"function_call_output"}`,
			`{"arguments":"{\"input\":\"a.png\"}","call_id":"call_4","name":"view","type":"function_call"}`,
			`{"call_id":"call_4","output":[{"text":"see","type":"input_text"},{"image_url":"data:image/png;base64,AAAA","type":"input_image"}],"type":"function_call_output"}`,
		}
		if len(in) != len(want)+2 {
			t.Fatalf("%s %d items were sent, want %d: %s", tools, len(in), len(want)+2, (*got)[0])
		}
		for i, w := range want {
			if in[i+1] != w {
				t.Errorf("%s item %d went as\n %s\nwant\n %s", tools, i+1, in[i+1], w)
			}
		}
		if strings.Contains(tools, "auto") && !bytes.Contains((*got)[0], []byte(`"tool_choice":"auto"`)) {
			t.Errorf("tool_choice was lost: %s", (*got)[0])
		}
	}
}

// magpie's own summary ask of a Codex thread (compaction_trigger) offers no
// tool either.
func TestCommandCodeSummaryAskWithCustomCalls(t *testing.T) {
	const flash = "deepseek/deepseek-v4.1-flash"
	got := commandCodeStrict(t, "commandcode", "commandcode", flash)
	code, body := post(t, "/v1/responses", `{"model":"commandcode/`+flash+`","stream":true,"store":false,
		"tools":[{"type":"custom","name":"apply_patch","format":{"type":"grammar","syntax":"lark","definition":"start: /.+/"}}],
		"input":[`+patchedThread+`,{"type":"compaction_trigger"}]}`)
	if code != 200 || !strings.Contains(body, "response.completed") || strings.Contains(body, "rejected") {
		t.Fatalf("status %d: %s", code, body)
	}
	if len(*got) != 1 {
		t.Fatalf("%d requests were sent, want 1, no refusal: %s", len(*got), bytes.Join(*got, []byte("\n")))
	}
}

// What keeps its custom calls as Codex sent them: a turn that offers a
// tool, OpenAI's models on Command Code, and another vendor.
func TestCustomCallsKeptWhereTheyAreRead(t *testing.T) {
	const flash = "deepseek/deepseek-v4.1-flash"
	offered := `"tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}}],`
	for _, tc := range []struct{ name, id, preset, model, tools string }{
		{"a turn with tools", "commandcode", "commandcode", flash, offered},
		{"OpenAI's model", "commandcode", "commandcode", "gpt-6-luna", `"tools":[],`},
		{"OpenAI's model with its vendor", "commandcode", "commandcode", "openai/GPT-6-luna", `"tools":[],`},
		{"another vendor", "relay", "", flash, `"tools":[],`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := commandCodeStrict(t, tc.id, tc.preset, tc.model)
			post(t, "/v1/responses", `{"model":"`+tc.id+`/`+tc.model+`","stream":true,"store":false,`+tc.tools+
				`"input":[`+patchedThread+summarise+`]}`)
			if len(*got) == 0 {
				t.Fatal("nothing was sent")
			}
			b := (*got)[0]
			if n := bytes.Count(b, []byte(`"custom_tool_call"`)); n != 3 || !bytes.Contains(b, []byte(`"ctc_1"`)) {
				t.Fatalf("%d of 3 custom calls were sent as they came: %s", n, b)
			}
		})
	}
}

// A request with nothing to write otherwise is the very bytes that came.
func TestCustomCallsAsFunctionsLeavesTheRest(t *testing.T) {
	p := provider.Provider{ID: "commandcode", Preset: "commandcode"}
	for _, body := range []string{
		`{"input":[{"type":"message","role":"user","content":"what is a \"custom_tool_call\"?"}],"tools":[]}`,
		`{"input":"about \"custom_tool_call\"","tools":[]}`,
		`{"input":[{"type":"custom_tool_call","call_id":"c","name":"n","input":"i"}],"tools":{"a":1}}`,
		`{"input":[{"type":"custom_tool_call"`,
	} {
		if b := customCallsAsFunctions(p, "deepseek/x", []byte(body)); string(b) != body {
			t.Errorf("%s was written as %s", body, b)
		}
	}
}
