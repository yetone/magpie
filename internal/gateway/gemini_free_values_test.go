package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// agy 1.5.24's lazy MCP declaration, captured in #9073: Arguments has no
// type, so an object, array, scalar or a literal string is valid there
const agyLazySchema = `{"$schema":"https://json-schema.org/draft/2020-12/schema","additionalProperties":false,"properties":{"Arguments":{"description":"Arguments to pass to the tool."},"ServerName":{"description":"Name of the MCP server.","type":"string"},"ToolName":{"description":"Name of the tool to call.","type":"string"}},"required":["ServerName","ToolName","Arguments"],"type":"object"}`

func TestGeminiUntypedValuesRoundTrip(t *testing.T) {
	tools := []Tool{{Name: "call_mcp_tool", Schema: json.RawMessage(agyLazySchema)}}
	paths := freeObjectPaths(tools)["call_mcp_tool"]
	body := []byte(`{"model":"gemini-4-neon","tools":[{"type":"function","function":{"name":"call_mcp_tool","parameters":` + agyLazySchema + `}}]}`)
	sent := geminiToolTypes(body)
	args := gjson.GetBytes(sent, "tools.0.function.parameters.properties.Arguments")
	if args.Get("type").String() != "string" || !strings.Contains(args.Get("description").String(), "JSON value") {
		t.Errorf("untyped arguments need a JSON value instruction, got %s", args.Raw)
	}
	for _, value := range []string{
		`{"libraryName":"react","query":"hooks"}`, `[1,{"nested":true}]`, `42`, `false`, `null`, `"42"`, `"{}"`, `"ordinary text"`,
	} {
		t.Run(value, func(t *testing.T) {
			quoted, _ := json.Marshal(value)
			in := `{"Arguments":` + string(quoted) + `,"ServerName":"42","ToolName":"{}"}`
			want := `{"Arguments":` + value + `,"ServerName":"42","ToolName":"{}"}`
			if got := freeArgs(in, paths); !freeSameJSON(t, got, want) {
				t.Errorf("decoded arguments = %s, want %s", got, want)
			}
		})
	}
	for _, value := range []string{`{bad`, `ordinary text`, ``} {
		quoted, _ := json.Marshal(value)
		in := `{"Arguments":` + string(quoted) + `}`
		if got := freeArgs(in, paths); got != in {
			t.Errorf("invalid JSON text changed: %s, want %s", got, in)
		}
	}
}

func TestGeminiLazyMCPArgumentsReachClient(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.test/v1", Models: []string{"gemini-4-neon", "gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		field := gjson.GetBytes(body, "tools.0.function.parameters.properties.Arguments")
		if field.Get("type").String() != "string" || !strings.Contains(field.Get("description").String(), "JSON value") {
			t.Errorf("relay arguments need a JSON value instruction, got %s", field.Raw)
		}
		args := `{"Arguments":"{\"libraryName\":\"react\",\"query\":\"hooks\"}","ServerName":"context7","ToolName":"resolve-library-id"}`
		quoted, _ := json.Marshal(args)
		ct := "application/json"
		reply := `{"id":"c","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"call_mcp_tool","arguments":` + string(quoted) + `}}]},"finish_reason":"tool_calls"}]}`
		if gjson.GetBytes(body, "stream").Bool() {
			ct = "text/event-stream"
			cut := len(args) / 2
			first, _ := json.Marshal(args[:cut])
			last, _ := json.Marshal(args[cut:])
			reply = sse(
				`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"call_mcp_tool","arguments":`+string(first)+`}}]}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":`+string(last)+`}}]}}]}`,
				`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
				`data: [DONE]`)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	for _, stream := range []bool{false, true} {
		for _, route := range []string{"gemini", "chat"} {
			t.Run(fmt.Sprintf("%s/stream=%t", route, stream), func(t *testing.T) {
				path := "/v1/chat/completions"
				body := fmt.Sprintf(`{"model":"relay/gemini-4-neon","stream":%t,"messages":[{"role":"user","content":"resolve react"}],"tools":[{"type":"function","function":{"name":"call_mcp_tool","parameters":%s}}]}`, stream, agyLazySchema)
				if route == "gemini" {
					method := "generateContent"
					if stream {
						method = "streamGenerateContent?alt=sse"
					}
					path = "/v1beta/models/relay/gemini-4-neon:" + method
					body = `{"contents":[{"role":"user","parts":[{"text":"resolve react"}]}],"tools":[{"functionDeclarations":[{"name":"call_mcp_tool","parametersJsonSchema":` + agyLazySchema + `}]}]}`
				}
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
				if rec.Code != 200 {
					t.Fatalf("%d %s", rec.Code, rec.Body.String())
				}
				var args string
				if route == "chat" {
					if stream {
						args = strings.Join(chatStreamArgs(rec.Body.String()), "")
					} else {
						args = gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.tool_calls.0.function.arguments").String()
					}
				} else {
					for _, line := range strings.Split(rec.Body.String(), "\n") {
						line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
						if v := gjson.Get(line, "candidates.0.content.parts.0.functionCall.args"); v.Exists() {
							args = v.Raw
						}
					}
				}
				want := `{"Arguments":{"libraryName":"react","query":"hooks"},"ServerName":"context7","ToolName":"resolve-library-id"}`
				if !freeSameJSON(t, args, want) {
					t.Errorf("client tool arguments = %s, want %s; reply %s", args, want, rec.Body.String())
				}
			})
		}
	}
}

func TestGeminiUntypedNativeStringsStayStrings(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "native", Name: "Native", Key: "k", Gemini: "https://native.test/v1beta", Models: []string{"gemini-4-neon"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		switch r.URL.Path {
		case "/v1beta/models/gemini-4-neon:generateContent", "/v1beta/models/gemini-4-neon:streamGenerateContent":
		default:
			return nil, fmt.Errorf("unexpected native Gemini endpoint: %s", r.URL.Path)
		}
		field := gjson.GetBytes(body, "tools.0.functionDeclarations.0.parametersJsonSchema.properties.Arguments")
		if field.Get("type").Exists() || field.Get("description").String() != "Arguments to pass to the tool." {
			t.Errorf("native Gemini schema changed: %s", field.Raw)
		}
		reply := `{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"call_mcp_tool","args":{"Arguments":"42","ServerName":"context7","ToolName":"resolve-library-id"}}}]},"finishReason":"STOP"}]}`
		ct := "application/json"
		if strings.Contains(r.URL.Path, "streamGenerateContent") {
			reply, ct = "data: "+reply+"\n\n", "text/event-stream"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			body := fmt.Sprintf(`{"model":"native/gemini-4-neon","stream":%t,"messages":[{"role":"user","content":"resolve react"}],"tools":[{"type":"function","function":{"name":"call_mcp_tool","parameters":%s}}]}`, stream, agyLazySchema)
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			args := gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.tool_calls.0.function.arguments").String()
			if stream {
				args = strings.Join(chatStreamArgs(rec.Body.String()), "")
			}
			want := `{"Arguments":"42","ServerName":"context7","ToolName":"resolve-library-id"}`
			if !freeSameJSON(t, args, want) {
				t.Errorf("native arguments changed: %s, want %s", args, want)
			}
		})
	}
}
