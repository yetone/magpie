package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestResponsesTranslationKeepsOpaqueCallIDs(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(strconv.FormatBool(stream), func(t *testing.T) {
			fresh(t)
			ids := []string{"opaque_" + strings.Repeat("signature", 450) + ".call_first", "opaque_" + strings.Repeat("signature", 100) + ".call_next", "call_parallel_unsigned"}
			var mu sync.Mutex
			var received [][]string
			upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				var body struct {
					Input []struct {
						CallID string `json:"call_id"`
					} `json:"input"`
				}
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Errorf("decode request: %v", err)
					writer.WriteHeader(http.StatusBadRequest)
					return
				}
				var got []string
				for _, item := range body.Input {
					if item.CallID != "" {
						got = append(got, item.CallID)
					}
				}
				mu.Lock()
				received = append(received, got)
				mu.Unlock()
				writer.Header().Set("Content-Type", "text/event-stream")
				item := `{"type":"message","id":"msg_done","role":"assistant","content":[{"type":"output_text","text":"DONE"}]}`
				io.WriteString(writer, sse(
					`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_done","delta":"DONE"}`,
					`data: {"type":"response.output_item.done","output_index":0,"item":`+item+`}`,
					`data: {"type":"response.completed","response":{"id":"resp_done","status":"completed","output":[`+item+`],"usage":{"input_tokens":5,"output_tokens":1}}}`))
			}))
			t.Cleanup(upstream.Close)
			if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Responses: upstream.URL + "/v1", Models: []string{"gemini-4-neon"}}); err != nil {
				t.Fatal(err)
			}
			input := []any{map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "Run the simulated tools and finish."}}}}
			var tools []any
			for index, name := range []string{"exec_command", "write_stdin", "read_file"} {
				tools = append(tools, map[string]any{"type": "function", "name": name, "parameters": map[string]any{"type": "object", "properties": map[string]any{}}})
				input = append(input,
					map[string]any{"type": "function_call", "call_id": ids[index], "name": name, "arguments": "{}"},
					map[string]any{"type": "function_call_output", "call_id": ids[index], "output": "simulated"})
			}
			tools = append(tools, map[string]any{"type": "web_search"})
			body, err := json.Marshal(map[string]any{"model": "relay/gemini-4-neon", "stream": stream, "store": false, "input": input, "tools": tools})
			if err != nil {
				t.Fatal(err)
			}
			gateway := New()
			for range 2 {
				recorder := httptest.NewRecorder()
				gateway.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(string(body))))
				if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "DONE") {
					t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(received) != 2 {
				t.Fatalf("upstream requests = %d, want 2", len(received))
			}
			for turn, got := range received {
				if len(got) != 2*len(ids) {
					t.Fatalf("turn %d: got %d call IDs", turn, len(got))
				}
				for index, id := range got {
					if id != ids[index/2] {
						t.Errorf("turn %d item %d: opaque call ID changed (length %d -> %d)", turn, index, len(ids[index/2]), len(id))
					}
				}
			}
		})
	}
}
