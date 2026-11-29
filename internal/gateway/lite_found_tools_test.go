package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// Codex 0.169's real Lite capture offers only exec, wait and
// request_user_input in additional_tools. The lead searched for the five
// multi_agent_v1 tools, without offering tool_search in its current tools.
// A provider that cannot take Lite must still be offered those found tools
// (#6639), both relayed on Responses and translated to another API.
func TestLiteFoundToolsReachNonLiteProvider(t *testing.T) {
	capture, err := os.ReadFile("testdata/workdir/codex-0.169.0-lite-tool-search.json")
	if err != nil {
		t.Fatal(err)
	}
	body := bytes.Replace(capture, []byte(`"model":"gpt-5.6-luna"`), []byte(`"model":"fake/m1"`), 1)
	if bytes.Equal(capture, body) {
		t.Fatal("capture model was not replaced")
	}
	for _, proto := range []provider.Protocol{provider.Responses, provider.Chat} {
		t.Run(string(proto), func(t *testing.T) {
			f := &fake{t: t, ctype: "application/json", reply: `{"id":"r1","object":"response","status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":2}}`}
			if proto == provider.Chat {
				f.ctype = "text/event-stream"
				f.reply = sse(
					`data: {"id":"r1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":null}]}`,
					`data: {"id":"r1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`,
					`data: [DONE]`)
			}
			setup(t, proto, f)
			req := liteSent(string(body))
			req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:12345"
			rec := httptest.NewRecorder()
			New().Front().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			names := map[string]int{}
			for _, tool := range gjson.GetBytes(f.got, "tools").Array() {
				switch {
				case proto == provider.Chat:
					names[tool.Get("function.name").String()]++
				case tool.Get("type").String() == "namespace":
					for _, nested := range tool.Get("tools").Array() {
						names[tool.Get("name").String()+"__"+nested.Get("name").String()]++
					}
				default:
					names[tool.Get("name").String()]++
				}
			}
			for _, name := range []string{"exec", "wait", "request_user_input", "multi_agent_v1__spawn_agent", "multi_agent_v1__resume_agent", "multi_agent_v1__close_agent", "multi_agent_v1__wait_agent", "multi_agent_v1__send_input"} {
				if names[name] != 1 {
					t.Errorf("offered %s %d times, want once; offered tools: %v", name, names[name], names)
				}
			}
			if names["tool_search"] != 0 || strings.Contains(string(f.got), `"additional_tools"`) || strings.Contains(string(f.got), `"tool_search_output"`) || strings.Contains(string(f.got), `"tool_search_call"`) {
				t.Fatal("non-Lite provider received an unoffered search or unsupported input items")
			}
		})
	}
}

func TestLiteFoundToolsMergeWithoutReplacingCurrentTools(t *testing.T) {
	const history = `{"type":"message","role":"user","content":"keep <this> & 1.50"}`
	body := []byte(`{"model":"m","input":[{"type":"additional_tools","tools":[{"type":"namespace","name":"mcp__probe","tools":[{"type":"function","name":"read","description":"current"}]}]},` + history + `,
		{"type":"tool_search_output","tools":[{"type":"namespace","name":"mcp__probe","defer_loading":true,"tools":[{"type":"function","name":"read","description":"old"},{"type":"function","name":"write","defer_loading":true}]},{"type":"namespace","name":"functions","tools":[{"type":"function","name":"spawn_agent","defer_loading":true}]}]},
		{"type":"tool_search_output","tools":[{"type":"namespace","name":"mcp__probe","tools":[{"type":"function","name":"write"}]}]}]}`)
	out := fromLite(body)
	var q struct {
		Tools []rTool `json:"tools"`
	}
	if err := json.Unmarshal(out, &q); err != nil {
		t.Fatal(err)
	}
	if len(q.Tools) != 2 || q.Tools[0].Name != "mcp__probe" || len(q.Tools[0].Tools) != 2 || q.Tools[0].Tools[0].Description != "current" || q.Tools[0].Tools[1].Name != "write" || q.Tools[1].Name != "spawn_agent" {
		t.Fatalf("found tools lost, duplicated or replaced a current definition: %s", out)
	}
	if strings.Contains(gjson.GetBytes(out, "tools").Raw, "defer_loading") || !bytes.Contains(out, []byte(history)) {
		t.Fatalf("found tools stayed deferred or unrelated history changed: %s", out)
	}
}

func TestLiteFoundToolsStayUnavailableWithoutTools(t *testing.T) {
	for _, active := range []string{``, `"tools":[],`, `"tools":null,`} {
		body := []byte(`{"model":"m",` + active + `"input":[{"type":"additional_tools","tools":[]},{"type":"tool_search_output","tools":[{"type":"function","name":"spawn_agent"}]},{"type":"compaction_trigger"}]}`)
		out := fromLite(body)
		if len(gjson.GetBytes(out, "tools").Array()) != 0 {
			t.Fatalf("a request with no current tools was offered tools from its history: %s", out)
		}
	}
}

// The translation has its own deferred-tool placement. A Lite reshape
// must not promote its found tools into that route's cached prefix.
func TestLiteFoundToolsTranslationKeepsLoadPosition(t *testing.T) {
	body, err := os.ReadFile("testdata/workdir/codex-0.169.0-lite-tool-search.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseResponses(body)
	if err != nil {
		t.Fatal(err)
	}
	r.LoadedInPlace = true
	out := buildResponses(r, "m", "api.openai.com", false)
	if strings.Contains(gjson.GetBytes(out, "tools").Raw, "spawn_agent") {
		t.Fatal("a tool loaded by a search changed the translated request's leading tools")
	}
	loaded := false
	for _, item := range gjson.GetBytes(out, "input").Array() {
		if item.Get("type").String() == "additional_tools" && strings.Contains(item.Get("tools").Raw, "multi_agent_v1__spawn_agent") {
			loaded = true
		}
	}
	if !loaded {
		t.Fatal("the translated request lost the tool's loading position")
	}
}

func TestLiteFoundCurrentToolsCanBeCalled(t *testing.T) {
	for _, namespace := range []string{"", "mcp__probe", liteNamespace} {
		t.Run("namespace_"+namespace, func(t *testing.T) {
			fresh(t)
			wireNamespace := namespace
			if wireNamespace == liteNamespace {
				wireNamespace = ""
			}
			const current = `{"type":"function","name":"run","description":"current","defer_loading":true,"parameters":{"type":"object","properties":{"current":{"type":"string"}}}}`
			const previous = `{"type":"function","name":"run","description":"old","defer_loading":true,"parameters":{"type":"object","properties":{"old":{"type":"string"}}}}`
			currentTools, foundTools := current, previous
			if namespace != "" {
				currentTools = `{"type":"namespace","name":"` + namespace + `","defer_loading":true,"tools":[` + current + `,{"type":"function","name":"not_found","defer_loading":true}]}`
				foundTools = `{"type":"namespace","name":"` + namespace + `","defer_loading":true,"tools":[` + previous + `]}`
			}
			var mu sync.Mutex
			var sent []byte
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				sent = body
				mu.Unlock()
				tool := gjson.GetBytes(body, "tools.0")
				callable := !tool.Get("defer_loading").Bool()
				if wireNamespace != "" {
					tool = tool.Get("tools.0")
					callable = callable && !tool.Get("defer_loading").Bool()
				}
				item := map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "no callable tool"}}}
				if callable {
					item = map[string]any{"type": "function_call", "call_id": "call_run", "name": "run", "arguments": `{"current":"value"}`}
					if wireNamespace != "" {
						item["namespace"] = wireNamespace
					}
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"id": "r1", "object": "response", "status": "completed", "output": []any{item}, "usage": map[string]any{"input_tokens": 5, "output_tokens": 2}})
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Responses: up.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			body := `{"model":"fake/m1","input":[{"type":"additional_tools","tools":[` + currentTools + `]},{"type":"tool_search_call","call_id":"search_1","execution":"client","arguments":{"query":"run"}},{"type":"tool_search_output","call_id":"search_1","execution":"client","status":"completed","tools":[` + foundTools + `]}]}`
			req := liteSent(body)
			req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:12345"
			rec := httptest.NewRecorder()
			New().Front().ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"type":"function_call"`) || !strings.Contains(rec.Body.String(), `"call_id":"call_run"`) {
				t.Fatalf("the found current tool was not callable: %d %s", rec.Code, rec.Body.String())
			}
			mu.Lock()
			got := append([]byte(nil), sent...)
			mu.Unlock()
			tool := gjson.GetBytes(got, "tools.0")
			if namespace != "" {
				sibling := gjson.GetBytes(got, "tools.1")
				if wireNamespace != "" {
					sibling = tool.Get("tools.1")
					tool = tool.Get("tools.0")
				}
				if !sibling.Get("defer_loading").Bool() {
					t.Fatal("a tool the search did not find was also loaded")
				}
			}
			if tool.Get("description").String() != "current" || !tool.Get("parameters.properties.current").Exists() || tool.Get("parameters.properties.old").Exists() {
				t.Fatalf("an older search result replaced the current tool: %s", got)
			}
		})
	}
}

func TestFromLiteWithoutAdditionalToolsKeepsSearchHistory(t *testing.T) {
	body := []byte(`{"model":"m","tools":[{"type":"function","name":"exec"}],"input":[{"type":"tool_search_call","call_id":"s1","arguments":{"query":"run"}},{"type":"tool_search_output","call_id":"s1","tools":[{"type":"function","name":"run","defer_loading":true}]}]}`)
	if out := fromLite(body); !bytes.Equal(out, body) {
		t.Fatalf("a non-Lite request changed: %s", out)
	}
	out, offered := searchAsFunction(body)
	if offered || len(gjson.GetBytes(out, "tools").Array()) != 1 || gjson.GetBytes(out, "tools.0.name").String() != "exec" || strings.Contains(string(out), `"tool_search_output"`) {
		t.Fatalf("normal search-history handling changed: %s", out)
	}
}
