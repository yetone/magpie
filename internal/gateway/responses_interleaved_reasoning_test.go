package gateway

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Regression test for #10996: when an upstream Responses stream emits a
// reasoning item's output_item.done (with encrypted_content) after the final
// argument delta of an open function_call (or mid-arguments) and before the
// function_call's own done events, the decoder previously emitted KSealed
// while the call was still open, causing the encoder to close the ToolCall
// early and silently drop the held closing argument chunk ("}").
func TestResponsesWebSearchStreamReasoningDoneMidCallKeepsFinalArgsDelta(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setHome(t, t.TempDir())

	type caseSpec struct {
		name      string
		events    []string
		wantArgs  string
		wantEnc   string
		wantCalls int
	}

	cases := []caseSpec{
		{
			name: "reasoning_done_after_closing_brace_delta",
			events: []string{
				`{"type":"response.created","response":{"id":"resp_1","model":"gpt-5.4","status":"in_progress"}}`,
				`{"type":"response.output_item.added","output_index":0,"item":{"id":"rs_1","type":"reasoning","status":"in_progress","summary":[]}}`,
				`{"type":"response.output_item.added","output_index":1,"item":{"id":"fc_1","type":"function_call","status":"in_progress","call_id":"call_1","name":"probe","arguments":""}}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":1,"delta":"{"}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":1,"delta":"\"cmd\":\"pwd"}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":1,"delta":"\""}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":1,"delta":"}"}`,
				`{"type":"response.output_item.done","output_index":0,"item":{"id":"rs_1","type":"reasoning","status":"completed","summary":[],"encrypted_content":"enc_payload_1"}}`,
				`{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":1,"arguments":"{\"cmd\":\"pwd\"}"}`,
				`{"type":"response.output_item.done","output_index":1,"item":{"id":"fc_1","type":"function_call","status":"completed","call_id":"call_1","name":"probe","arguments":"{\"cmd\":\"pwd\"}"}}`,
				`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.4","status":"completed","output":[{"id":"rs_1","type":"reasoning","status":"completed","summary":[],"encrypted_content":"enc_payload_1"},{"id":"fc_1","type":"function_call","status":"completed","call_id":"call_1","name":"probe","arguments":"{\"cmd\":\"pwd\"}"}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
			},
			wantArgs:  `{"cmd":"pwd"}`,
			wantEnc:   "enc_payload_1",
			wantCalls: 1,
		},
		{
			name: "reasoning_done_between_argument_deltas",
			events: []string{
				`{"type":"response.created","response":{"id":"resp_2","model":"gpt-5.4","status":"in_progress"}}`,
				`{"type":"response.output_item.added","output_index":0,"item":{"id":"rs_2","type":"reasoning","status":"in_progress","summary":[]}}`,
				`{"type":"response.output_item.added","output_index":1,"item":{"id":"fc_2","type":"function_call","status":"in_progress","call_id":"call_2","name":"probe","arguments":""}}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_2","output_index":1,"delta":"{\"cmd\":"}`,
				`{"type":"response.output_item.done","output_index":0,"item":{"id":"rs_2","type":"reasoning","status":"completed","summary":[],"encrypted_content":"enc_payload_2"}}`,
				`{"type":"response.function_call_arguments.delta","item_id":"fc_2","output_index":1,"delta":"\"ls -la\"}"}`,
				`{"type":"response.function_call_arguments.done","item_id":"fc_2","output_index":1,"arguments":"{\"cmd\":\"ls -la\"}"}`,
				`{"type":"response.output_item.done","output_index":1,"item":{"id":"fc_2","type":"function_call","status":"completed","call_id":"call_2","name":"probe","arguments":"{\"cmd\":\"ls -la\"}"}}`,
				`{"type":"response.completed","response":{"id":"resp_2","model":"gpt-5.4","status":"completed","output":[{"id":"rs_2","type":"reasoning","status":"completed","summary":[],"encrypted_content":"enc_payload_2"},{"id":"fc_2","type":"function_call","status":"completed","call_id":"call_2","name":"probe","arguments":"{\"cmd\":\"ls -la\"}"}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
			},
			wantArgs:  `{"cmd":"ls -la"}`,
			wantEnc:   "enc_payload_2",
			wantCalls: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fl, _ := w.(http.Flusher)
				for _, line := range tc.events {
					fmt.Fprintf(w, "data: %s\n\n", line)
					if fl != nil {
						fl.Flush()
					}
				}
			}))
			defer up.Close()

			if err := provider.Save(provider.Provider{
				ID:        "custom-resp",
				Name:      "Custom Responses",
				Key:       "sk-test",
				Responses: up.URL + "/v1",
				Models:    []string{"gpt-5.4"},
			}); err != nil {
				t.Fatal(err)
			}

			// Declare web_search alongside the function tool so the gateway
			// takes the translated Responses->Responses streaming path.
			reqBody := `{
				"model": "custom-resp/gpt-5.4",
				"stream": true,
				"tool_choice": "auto",
				"include": ["reasoning.encrypted_content"],
				"input": [{"role": "user", "content": "run probe"}],
				"tools": [
					{"type": "function", "name": "probe", "parameters": {"type": "object", "properties": {"cmd": {"type": "string"}}, "required": ["cmd"]}},
					{"type": "web_search", "external_web_access": false}
				]
			}`
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(reqBody))
			req.Header.Set("Content-Type", "application/json")
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}

			var deltas strings.Builder
			var argsDone []string
			var itemDoneArgs []string
			var reasoningDoneCount int
			var completedOutput []struct {
				Type             string `json:"type"`
				Name             string `json:"name"`
				Arguments        string `json:"arguments"`
				EncryptedContent string `json:"encrypted_content"`
			}

			sc := bufio.NewScanner(strings.NewReader(rec.Body.String()))
			for sc.Scan() {
				line := sc.Text()
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				raw := strings.TrimPrefix(line, "data: ")
				var ev struct {
					Type      string `json:"type"`
					Delta     string `json:"delta"`
					Arguments string `json:"arguments"`
					Item      struct {
						Type             string `json:"type"`
						Name             string `json:"name"`
						Arguments        string `json:"arguments"`
						EncryptedContent string `json:"encrypted_content"`
					} `json:"item"`
					Response struct {
						Output []struct {
							Type             string `json:"type"`
							Name             string `json:"name"`
							Arguments        string `json:"arguments"`
							EncryptedContent string `json:"encrypted_content"`
						} `json:"output"`
					} `json:"response"`
				}
				if err := json.Unmarshal([]byte(raw), &ev); err != nil {
					t.Fatalf("bad SSE json %q: %v", raw, err)
				}
				switch ev.Type {
				case "response.function_call_arguments.delta":
					deltas.WriteString(ev.Delta)
				case "response.function_call_arguments.done":
					argsDone = append(argsDone, ev.Arguments)
				case "response.output_item.done":
					switch ev.Item.Type {
					case "function_call":
						itemDoneArgs = append(itemDoneArgs, ev.Item.Arguments)
					case "reasoning":
						if ev.Item.EncryptedContent != "" {
							reasoningDoneCount++
						}
					}
				case "response.completed":
					completedOutput = ev.Response.Output
				}
			}

			if got := deltas.String(); got != tc.wantArgs {
				t.Fatalf("concatenated argument deltas = %q, want %q\nfull SSE:\n%s", got, tc.wantArgs, rec.Body.String())
			}
			if len(argsDone) != tc.wantCalls || argsDone[0] != tc.wantArgs {
				t.Fatalf("function_call_arguments.done = %q, want [%q]", argsDone, tc.wantArgs)
			}
			if len(itemDoneArgs) != tc.wantCalls || itemDoneArgs[0] != tc.wantArgs {
				t.Fatalf("output_item.done function_call args = %q, want [%q]", itemDoneArgs, tc.wantArgs)
			}
			if reasoningDoneCount != 1 {
				t.Fatalf("reasoning output_item.done count = %d, want 1", reasoningDoneCount)
			}
			var gotCallArgs, gotEnc string
			var completedReasoning int
			for _, it := range completedOutput {
				if it.Type == "function_call" && it.Name == "probe" {
					gotCallArgs = it.Arguments
				}
				if it.Type == "reasoning" {
					completedReasoning++
					gotEnc = it.EncryptedContent
				}
			}
			if gotCallArgs != tc.wantArgs {
				t.Fatalf("response.completed function_call args = %q, want %q", gotCallArgs, tc.wantArgs)
			}
			if completedReasoning != 1 || gotEnc != tc.wantEnc {
				t.Fatalf("response.completed reasoning count=%d encrypted_content=%q, want 1 and %q", completedReasoning, gotEnc, tc.wantEnc)
			}
		})
	}
}
