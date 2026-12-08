package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

var anthropicSearchChunks = []string{
	`{"type":"message_start","message":{"id":"msg_search","model":"m1","usage":{"input_tokens":12}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"Checking."}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"server_tool_use","id":"srv_first","name":"web_search","input":{}}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"Go "}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"releases\"}"}}`,
	`{"type":"content_block_stop","index":1}`,
	`{"type":"content_block_start","index":2,"content_block":{"type":"web_search_tool_result","tool_use_id":"srv_first","content":[{"type":"web_search_result","title":"Go releases","url":"https://go.dev/dl/","page_age":"December 1, 2026","encrypted_content":"UPSTREAM-SEALED"}]}}`,
	`{"type":"content_block_stop","index":2}`,
	`{"type":"content_block_start","index":3,"content_block":{"type":"server_tool_use","id":"srv_second","name":"web_search","input":{"query":"Go security"}}}`,
	`{"type":"content_block_stop","index":3}`,
	`{"type":"content_block_start","index":4,"content_block":{"type":"web_search_tool_result","tool_use_id":"srv_second","content":[]}}`,
	`{"type":"content_block_stop","index":4}`,
	`{"type":"content_block_start","index":5,"content_block":{"type":"text","text":"Found the release notes."}}`,
	`{"type":"content_block_stop","index":5}`,
	`{"type":"content_block_start","index":6,"content_block":{"type":"tool_use","id":"call_read","name":"read_file","input":{}}}`,
	`{"type":"content_block_delta","index":6,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"README.md\"}"}}`,
	`{"type":"content_block_stop","index":6}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":8,"server_tool_use":{"web_search_requests":2}}}`,
	`{"type":"message_stop"}`,
}

func TestAnthropicSearchDecoded(t *testing.T) {
	decode := decoder(provider.Anthropic)
	var searches []Event
	for _, chunk := range anthropicSearchChunks {
		if err := decode(chunk, func(ev Event) {
			if ev.Kind == KSearch {
				searches = append(searches, ev)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	want := []Event{
		{Kind: KSearch, Text: "Go releases", Hits: []Hit{{Title: "Go releases", URL: "https://go.dev/dl/", PageAge: "December 1, 2026"}}},
		{Kind: KSearch, Text: "Go security", Hits: []Hit{}},
	}
	if !reflect.DeepEqual(searches, want) {
		t.Fatalf("Anthropic searches lost their queries or pages: got %+v, want %+v", searches, want)
	}
}

func TestAnthropicSearchMatchedByID(t *testing.T) {
	decode := decoder(provider.Anthropic)
	var searches []Event
	for _, chunk := range []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"first","name":"web_search","input":{"query":"first query"}}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"server_tool_use","id":"second","name":"web_search","input":{"query":"second query"}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"second query\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"web_search_tool_result","tool_use_id":"second","content":[{"type":"web_search_result","title":"Second","url":"https://example.com/second","page_age":null}]}}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"web_search_tool_result","tool_use_id":"first","content":[{"type":"web_search_result","title":"First","url":"https://example.com/first"}]}}`,
		`{"type":"content_block_start","index":4,"content_block":{"type":"web_search_tool_result","tool_use_id":"first","content":[]}}`,
	} {
		if err := decode(chunk, func(ev Event) {
			if ev.Kind == KSearch {
				searches = append(searches, ev)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	want := []Event{
		{Kind: KSearch, Text: "second query", Hits: []Hit{{Title: "Second", URL: "https://example.com/second"}}},
		{Kind: KSearch, Text: "first query", Hits: []Hit{{Title: "First", URL: "https://example.com/first"}}},
	}
	if !reflect.DeepEqual(searches, want) {
		t.Fatalf("search results paired with another call or repeated: got %+v, want %+v", searches, want)
	}
}

func TestAnthropicSearchNotInvented(t *testing.T) {
	for _, c := range []struct {
		name, tool, input, result string
	}{
		{"another server tool", "code_execution", `{"query":"not a search"}`, `[]`},
		{"error result", "web_search", `{"query":"denied"}`, `{"type":"web_search_tool_result_error","error_code":"max_uses_exceeded"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			decode := decoder(provider.Anthropic)
			for _, chunk := range []string{
				`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"server_call","name":"` + c.tool + `","input":` + c.input + `}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"server_call","content":` + c.result + `}}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"web_search_tool_result","tool_use_id":"unknown","content":[]}}`,
			} {
				if err := decode(chunk, func(ev Event) {
					if ev.Kind == KSearch || ev.Kind == KToolStart || ev.Kind == KToolArgs {
						t.Errorf("a completed search or client tool call was invented: %+v", ev)
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAnthropicSearchReachesResponses(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "JSON", true: "SSE"}[stream], func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/models") {
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, `{"data":[{"id":"m1"}]}`)
					return
				}
				io.Copy(io.Discard, r.Body)
				if r.URL.Path != "/v1/messages" {
					t.Errorf("upstream request: %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, chunk := range anthropicSearchChunks {
					io.WriteString(w, "data: "+chunk+"\n\n")
				}
			}))
			t.Cleanup(up.Close)
			searchesOn(t, provider.Anthropic, up.URL)
			save(t, provider.Provider{ID: "fixture", Name: "Fixture", Key: "local-fixture", Anthropic: up.URL, Models: []string{"m1"}})
			body, err := json.Marshal(map[string]any{
				"model": "fixture/m1", "input": "Search Go releases", "stream": stream,
				"tools":   []any{map[string]any{"type": "web_search"}, map[string]any{"type": "function", "name": "read_file", "parameters": map[string]any{"type": "object"}}},
				"include": []string{"web_search_call.action.sources"},
			})
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("Responses reply: %d %s", rec.Code, rec.Body.String())
			}
			var response struct {
				Output []map[string]any `json:"output"`
			}
			if stream {
				for _, line := range strings.Split(rec.Body.String(), "\n") {
					data, ok := strings.CutPrefix(line, "data: ")
					if !ok {
						continue
					}
					var event struct {
						Type     string          `json:"type"`
						Response json.RawMessage `json:"response"`
					}
					if err := json.Unmarshal([]byte(data), &event); err != nil {
						t.Fatal(err)
					}
					if event.Type == "response.completed" {
						if err := json.Unmarshal(event.Response, &response); err != nil {
							t.Fatal(err)
						}
					}
				}
			} else if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			var kinds []string
			for _, item := range response.Output {
				kinds = append(kinds, item["type"].(string))
			}
			if !reflect.DeepEqual(kinds, []string{"message", "web_search_call", "web_search_call", "message", "function_call"}) {
				t.Fatalf("Anthropic search missing or reordered in Responses: %v\n%s", kinds, rec.Body.String())
			}
			for i, query := range []string{"Go releases", "Go security"} {
				action := response.Output[i+1]["action"].(map[string]any)
				want := []any{}
				if i == 0 {
					want = []any{map[string]any{"type": "url", "url": "https://go.dev/dl/"}}
				}
				if action["query"] != query || !reflect.DeepEqual(action["sources"], want) {
					t.Errorf("search %d: %v", i, action)
				}
			}
			call := response.Output[4]
			if call["name"] != "read_file" || call["call_id"] != "call_read" || call["arguments"] != `{"path":"README.md"}` {
				t.Errorf("server search changed the client's tool call: %v", call)
			}
			if strings.Contains(rec.Body.String(), "UPSTREAM-SEALED") {
				t.Error("the upstream's sealed search content reached another protocol")
			}
		})
	}
}
