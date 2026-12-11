package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// emptyNameRefusal is what Google answers a request carrying a
// functionResponse or functionCall with no name (#9765, GMI's Gemini
// endpoint): the whole request is turned away.
const emptyNameRefusal = `{"error":{"code":400,"message":"* GenerateContentRequest.contents[2].parts[0].function_response.name: Name cannot be empty.\n","status":"INVALID_ARGUMENT"}}`

// namelessFunctionPart is the first functionCall or functionResponse of
// a Gemini body that names nothing, as "contents[i].parts[j].kind", or
// "" when every one has a name.
func namelessFunctionPart(body []byte) string {
	found := ""
	gjson.GetBytes(body, "contents").ForEach(func(i, c gjson.Result) bool {
		c.Get("parts").ForEach(func(j, p gjson.Result) bool {
			for _, k := range []string{"functionCall", "functionResponse"} {
				if f := p.Get(k); f.Exists() && f.Get("name").String() == "" {
					found = "contents[" + i.String() + "].parts[" + j.String() + "]." + k
					return false
				}
			}
			return true
		})
		return found == ""
	})
	return found
}

// googleNamesUp is a Gemini upstream that refuses, as Google does, a
// request with a function part that names nothing, and answers any
// other with text.
type googleNamesUp struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (g *googleNamesUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	g.bodies = append(g.bodies, b)
	g.mu.Unlock()
	if namelessFunctionPart(b) != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, emptyNameRefusal)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":1,"totalTokenCount":8}}`))
}

func (g *googleNamesUp) last(t *testing.T) []byte {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.bodies) == 0 {
		t.Fatal("the upstream was never asked")
	}
	return g.bodies[len(g.bodies)-1]
}

// Every functionCall and functionResponse the Gemini build writes names
// a function, whatever the history it is built from left unnamed: a
// result whose call isn't in the history, one that answers no call, a
// call with no name and the answer a call left unanswered is given. Google
// turns the request away over any one of them (#9765).
func TestGeminiFunctionPartsAlwaysNamed(t *testing.T) {
	r := &Request{Messages: []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "go"}}},
		// a call that names nothing, built here past afterParse's
		// withoutNamelessCalls, and left unanswered: pairFunctionTurns
		// answers it
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c0", Args: json.RawMessage(`{}`)}}},
		{Role: "user", Parts: []Part{{Kind: Text, Text: "and then"}}},
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c1", Name: "exec_command", Args: json.RawMessage(`{"cmd":"ls"}`)}}},
		{Role: "user", Parts: []Part{
			{Kind: ToolResult, CallID: "c1", Text: "a.txt"},
			// its call compacted away
			{Kind: ToolResult, CallID: "gone", Text: "old"},
		}},
		// a result that names its tool itself (a Gemini client's
		// functionResponse) and answers no call in the history
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "elsewhere", Name: "read_notes", Text: "notes"}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, Text: "nothing names it"}}},
	}}
	for _, agent := range []string{"gemini", "vertex"} {
		req, err := geminiRequest(r, "gemini-4-neon", agent)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(req)
		if at := namelessFunctionPart(body); at != "" {
			t.Errorf("%s: %s names nothing: %s", agent, at, gjson.GetBytes(body, "contents").Raw)
		}
		names := map[string]string{}
		gjson.GetBytes(body, "contents.#.parts").ForEach(func(_, ps gjson.Result) bool {
			ps.ForEach(func(_, p gjson.Result) bool {
				if fr := p.Get("functionResponse"); fr.Exists() {
					names[fr.Get("response.output").String()] = fr.Get("name").String()
				}
				return true
			})
			return true
		})
		for out, want := range map[string]string{
			"a.txt":             "exec_command",
			"old":               unnamedTool,
			"notes":             "read_notes",
			"nothing names it":  unnamedTool,
			interruptedToolNote: unnamedTool,
		} {
			if names[out] != want {
				t.Errorf("%s: the response with %q went as %q, want %q", agent, out, names[out], want)
			}
		}
	}
}

// An Interactions function_result may leave its name out; Google's
// generateContent may not. It goes with the name of the function_call it
// answers, and the request is served instead of refused with "Name cannot
// be empty" (#9765's error).
func TestInteractionsResultWithoutNameIsNamed(t *testing.T) {
	up := &googleNamesUp{}
	srv := httptest.NewServer(up)
	defer srv.Close()
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "gem", Name: "Gem", Key: "k-gem", KeyProtocol: provider.Gemini,
		Gemini: srv.URL + "/v1beta", Models: []string{"gemini-3.8-flash"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	w := ixPost(t, h, "", `{"model":"gemini-3.8-flash","stream":true,"input":[`+
		`{"type":"user_input","content":"weather in Paris?"},`+
		`{"type":"function_call","id":"call_1","name":"get_weather","arguments":{"city":"Paris"}},`+
		`{"type":"function_result","call_id":"call_1","result":"sunny"},`+
		`{"type":"function_call","id":"call_2","name":"get_time","arguments":{}},`+
		`{"type":"function_result","call_id":"call_9","result":"noon"}]}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "Name cannot be empty") {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	sent := up.last(t)
	if at := namelessFunctionPart(sent); at != "" {
		t.Fatalf("%s names nothing: %s", at, gjson.GetBytes(sent, "contents").Raw)
	}
	got := map[string]string{}
	gjson.GetBytes(sent, "contents.#.parts").ForEach(func(_, ps gjson.Result) bool {
		ps.ForEach(func(_, p gjson.Result) bool {
			if fr := p.Get("functionResponse"); fr.Exists() {
				got[fr.Get("response.output").String()] = fr.Get("name").String()
			}
			return true
		})
		return true
	})
	if got["sunny"] != "get_weather" {
		t.Errorf("the answer to get_weather went as %q: %s", got["sunny"], gjson.GetBytes(sent, "contents").Raw)
	}
	if got["noon"] == "" {
		t.Errorf("an answer to no call went with no name: %s", gjson.GetBytes(sent, "contents").Raw)
	}
}

// A Gemini client's own request, relayed, goes with every functionResponse
// named: "" and null take the name of the call they answer by id, or
// unnamedTool, in either spelling of the key. A body with no such
// response goes byte for byte.
func TestGeminiRelayNamesItsResults(t *testing.T) {
	whole := []byte(`{"contents":[{"role":"model","parts":[{"functionCall":{"id":"a","name":"read","args":{}}}]},{"role":"user","parts":[{"functionResponse":{"id":"a","name":"read","response":{"output":"x"}}}]}],"note":"name \"\""}`)
	if got := geminiResultNamesOut(whole); string(got) != string(whole) {
		t.Errorf("a body with every response named changed:\n%s", got)
	}
	body := []byte(`{"contents":[` +
		`{"role":"model","parts":[{"functionCall":{"id":"a","name":"read","args":{}},"thoughtSignature":"sig"},{"function_call":{"id":"b","name":"write","args":{}}}]},` +
		`{"role":"user","parts":[{"functionResponse":{"id":"a","name":"","response":{"output":"x"}}},{"function_response":{"id":"b","name":null,"response":{"output":"y"}}},{"functionResponse":{"id":"z","name":"","response":{"output":"w"}}}]}],` +
		`"generationConfig":{"temperature":0}}`)
	got := geminiResultNamesOut(body)
	if at := namelessFunctionPart(got); at != "" {
		t.Fatalf("%s names nothing: %s", at, got)
	}
	for path, want := range map[string]string{
		"contents.1.parts.0.functionResponse.name":  "read",
		"contents.1.parts.1.function_response.name": "write",
		"contents.1.parts.2.functionResponse.name":  unnamedTool,
		"contents.0.parts.0.thoughtSignature":       "sig",
		"contents.1.parts.0.functionResponse.id":    "a",
		"generationConfig.temperature":              "0",
	} {
		if v := gjson.GetBytes(got, path).String(); v != want {
			t.Errorf("%s = %q, want %q: %s", path, v, want, got)
		}
	}
}
