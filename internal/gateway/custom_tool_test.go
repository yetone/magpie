package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// deepSeekCustomRefusal is DeepSeek's Responses API turning Codex's exec
// away, the message as #2656's reporter got it from api.deepseek.com.
const deepSeekCustomRefusal = `{"error":{"message":"Unsupported custom tool: 'exec'. Only 'apply_patch' is supported.","type":"invalid_request_error","param":null,"code":null}}`

const vllmGrammarRefusal = `{"error":{"message":"Custom tools with a grammar format are not supported; only free-form text custom tools are accepted.","type":"invalid_request_error","param":"tools","code":null}}`

// customExecRequest is #2656's request: Codex's exec offered as a custom
// tool, nothing called yet.
const customExecRequest = `{"model":%q,"stream":%t,"input":[{"role":"user","content":"Return ok."}],` +
	`"tools":[{"type":"custom","name":"exec","description":"Execute source text.","format":{"type":"text"}}]}`

// customUpstream is a Responses API that, like DeepSeek's, takes no custom
// tool but apply_patch, or like vLLM's, refuses grammar custom tools.
// It calls exec when it is offered as a function.
type customUpstream struct {
	mu      sync.Mutex
	asked   []map[string]any
	paths   []string
	grammar bool
}

func (u *customUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var q map[string]any
	json.Unmarshal(b, &q)
	u.mu.Lock()
	u.asked = append(u.asked, q)
	u.paths = append(u.paths, r.URL.Path)
	u.mu.Unlock()
	tools, _ := q["tools"].([]any)
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		format, _ := tm["format"].(map[string]any)
		if tm["type"] == "custom" && ((!u.grammar && tm["name"] != "apply_patch") || (u.grammar && format["type"] == "grammar")) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			if u.grammar {
				io.WriteString(w, vllmGrammarRefusal)
			} else {
				io.WriteString(w, deepSeekCustomRefusal)
			}
			return
		}
	}
	call := `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"exec","arguments":"{\"input\":\"print(1)\"}","status":"completed"}`
	if q["stream"] == true {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
			`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"exec","arguments":""}}`,
			`data: {"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_1","delta":"{\"input\":\"print(1)\"}"}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":`+call+`}`,
			`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[`+call+`],"usage":{"input_tokens":9,"output_tokens":3}}}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"r1","object":"response","status":"completed","output":[`+call+`],"usage":{"input_tokens":9,"output_tokens":3}}`)
}

// A Responses API that takes no custom tool (DeepSeek's, #2656) turned
// every Codex turn offering exec away, and magpie gave the 400 back. The
// turn is now translated on the same API: exec offered as a function
// taking its input, the call back to Codex as the custom_tool_call it
// runs, exec's name kept. The next turn goes translated at once, and an
// upstream that takes custom tools still gets them as sent.
func TestCustomToolTranslatedWhereRefused(t *testing.T) {
	for _, tt := range []struct {
		name    string
		stream  bool
		grammar bool
	}{
		{"text", false, false},
		{"text stream", true, false},
		{"grammar", false, true},
		{"grammar stream", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stream := tt.stream
			request := customExecRequest
			if tt.grammar {
				request = strings.Replace(request, `"type":"text"`, `"type":"grammar","syntax":"lark","definition":"start: /.+/"`, 1)
			}
			fresh(t)
			noRests()
			t.Cleanup(noRests)
			refusing := &customUpstream{grammar: tt.grammar}
			ds := httptest.NewServer(refusing)
			t.Cleanup(ds.Close)
			var taking []map[string]any
			var mu sync.Mutex
			lax := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				var q map[string]any
				json.Unmarshal(b, &q)
				mu.Lock()
				taking = append(taking, q)
				mu.Unlock()
				answer(w, r)
			}))
			t.Cleanup(lax.Close)
			for _, p := range []provider.Provider{
				// Chat and Responses both, as DeepSeek's preset has them
				{ID: "ds", Name: "DeepSeek", Key: "k", Models: []string{"deepseek-flash"}, Chat: ds.URL + "/v1", Responses: ds.URL + "/v1"},
				{ID: "lax", Name: "Lax", Key: "k", Models: []string{"m1"}, Responses: lax.URL + "/v1"},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			ask := func(model string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(fmt.Sprintf(request, model, stream))))
				return rec
			}
			rec := ask("ds/deepseek-flash")
			if rec.Code != 200 {
				t.Fatalf("ds: %d %s", rec.Code, rec.Body)
			}
			if len(refusing.asked) != 2 || refusing.paths[1] != "/v1/responses" {
				t.Fatalf("ds asked %d times, at %v", len(refusing.asked), refusing.paths)
			}
			tool, _ := refusing.asked[1]["tools"].([]any)[0].(map[string]any)
			props, _ := tool["parameters"].(map[string]any)["properties"].(map[string]any)
			if tool["type"] != "function" || tool["name"] != "exec" || props["input"] == nil {
				t.Fatalf("asked again with %v", tool)
			}
			if tt.grammar && !strings.Contains(fmt.Sprint(tool["description"]), "lark grammar:\nstart: /.+/") {
				t.Fatalf("grammar lost in translation: %v", tool)
			}
			var call map[string]any
			if stream {
				for _, e := range events(rec.Body.String()) {
					if e["type"] == "response.output_item.done" {
						call, _ = e["item"].(map[string]any)
					}
				}
			} else {
				var out struct{ Output []map[string]any }
				json.Unmarshal(rec.Body.Bytes(), &out)
				for _, it := range out.Output {
					if it["type"] != "reasoning" {
						call = it
					}
				}
			}
			if call["type"] != "custom_tool_call" || call["name"] != "exec" || call["input"] != "print(1)" || call["call_id"] != "call_1" {
				t.Fatalf("Codex got %v\n%s", call, rec.Body)
			}

			// the next turn goes translated at once
			if rec = ask("ds/deepseek-flash"); rec.Code != 200 || len(refusing.asked) != 3 {
				t.Fatalf("next turn: %d, asked %d times: %s", rec.Code, len(refusing.asked), rec.Body)
			}
			if tool, _ := refusing.asked[2]["tools"].([]any)[0].(map[string]any); tool["type"] != "function" {
				t.Fatalf("next turn offered %v", tool)
			}

			// an upstream that takes them gets them as sent, the body not
			// read for them: it never turned them away (#8033)
			scans := customToolScans.Load()
			if rec = ask("lax/m1"); rec.Code != 200 || len(taking) != 1 {
				t.Fatalf("lax: %d, asked %d times", rec.Code, len(taking))
			}
			if n := customToolScans.Load() - scans; n != 0 {
				t.Fatalf("lax's body read %d times for custom tools it never turned away", n)
			}
			if tool, _ := taking[0]["tools"].([]any)[0].(map[string]any); tool["type"] != "custom" {
				t.Fatalf("lax offered %v", tool)
			}
		})
	}
}

// In a routing group the refusing member answers translated, and the
// next member isn't asked (#2656: the group gave the 400 back, its
// healthy member never asked).
func TestCustomToolRefusalInGroup(t *testing.T) {
	fresh(t)
	noRests()
	t.Cleanup(noRests)
	refusing := &customUpstream{}
	ds := httptest.NewServer(refusing)
	t.Cleanup(ds.Close)
	asked := 0
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		answer(w, r)
	}))
	t.Cleanup(next.Close)
	for _, p := range []provider.Provider{
		{ID: "ds", Name: "DeepSeek", Key: "k", Models: []string{"deepseek-flash"}, Responses: ds.URL + "/v1"},
		{ID: "next", Name: "Next", Key: "k", Models: []string{"m1"}, Responses: next.URL + "/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "repro", Name: "Reproduction", Routing: provider.Ordered, Members: []string{"ds/deepseek-flash", "next/m1"}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(fmt.Sprintf(customExecRequest, "group/repro", false))))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"custom_tool_call"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(refusing.asked) != 2 || asked != 0 {
		t.Fatalf("ds asked %d times, next %d", len(refusing.asked), asked)
	}
}

// The refusal is known as DeepSeek words it, decoded or not, and as a
// vendor may name the type; a 400 over something else about a tool is
// not taken for one. A group's next member is asked over it where it
// reaches the group untranslated.
func TestCustomToolRefusalWordings(t *testing.T) {
	known := []string{
		deepSeekCustomRefusal,
		vllmGrammarRefusal,
		`{"error":{"message":"Unsupported custom tool: 'exec'. Only 'apply_patch' is supported."}}`,
		`{"error":{"message":"DeepSeek: Unsupported custom tool: 'exec'. Only 'apply_patch' is supported.","type":"invalid_request_error"}}`,
		`{"error":{"message":"Invalid tool type: 'custom'"}}`,
		`{"error":{"message":"custom tools are not supported"}}`,
		// xAI 422s the type with Rust's own wording (#3392, kongkongklng),
		// in an error body and bare, as magpie reads it off a reply's words
		`{"error":{"message":"xAI: Failed to deserialize the JSON body into the target type: tools[6].type: unknown variant ` + "`custom`" + `, expected one of ` + "`function`" + `, ` + "`web_search`" + `","type":"invalid_request_error"}}`,
		`Failed to deserialize the JSON body into the target type: tools[6].type: unknown variant ` + "`custom`" + `, expected one of ` + "`function`" + `, ` + "`shell`" + `, ` + "`tool_search`" + ``,
	}
	for _, b := range known {
		if !customToolRefusal.Match(wordsOf([]byte(b))) {
			t.Errorf("not known: %s", b)
		}
		if !shapeRefused(400, []byte(b)) {
			t.Errorf("no next member over: %s", b)
		}
	}
	for _, b := range []string{
		`{"error":{"message":"Invalid schema for function 'exec': 'input' is required"}}`,
		`{"error":{"message":"tools[0].function.strict is not supported"}}`,
		`{"error":{"message":"Invalid grammar format for custom tool 'exec'"}}`,
		`{"error":{"message":"Custom tools with a grammar format require a valid definition"}}`,
		`{"error":{"message":"temperature must be between 0 and 2","param":"temperature"}}`,
		`{"error":{"message":"Insufficient Balance"}}`,
		// a variant other than the type itself says nothing of custom tools
		`{"error":{"message":"tools[2].type: unknown variant ` + "`web_search_2025`" + `"}}`,
	} {
		if customToolRefusal.Match([]byte(b)) {
			t.Errorf("taken for one: %s", b)
		}
	}
}

// beforeHasCustomTool is hasCustomTool as it was before #8033: the whole
// body decoded into a map[string]any.
func beforeHasCustomTool(body []byte) bool {
	if !bodyHas(body, `"custom"`) {
		return false
	}
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	if beforeCustomIn(m["tools"]) {
		return true
	}
	items, _ := m["input"].([]any)
	for _, it := range items {
		if im, _ := it.(map[string]any); im != nil && beforeCustomIn(im["tools"]) {
			return true
		}
	}
	return false
}

func beforeCustomIn(v any) bool {
	tools, _ := v.([]any)
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		if tm == nil {
			continue
		}
		if tm["type"] == "custom" || tm["type"] == "namespace" && beforeCustomIn(tm["tools"]) {
			return true
		}
	}
	return false
}

// customToolBodies are bodies hasCustomTool must read as the decode did:
// custom tools where Codex puts them, "custom" where it means nothing, a
// type written with an escape, names given twice, and bodies that are
// not an object.
var customToolBodies = []string{
	`{"tools":[{"type":"custom","name":"apply_patch"}],"input":[]}`,
	`{"tools":[{"type":"function","name":"ls"},{"type":"custom","name":"exec"}]}`,
	`{"tools":[{"type":"namespace","name":"ns","tools":[{"type":"custom","name":"x"}]}],"input":[]}`,
	`{"tools":[{"type":"namespace","name":"a","tools":[{"type":"namespace","name":"b","tools":[{"type":"custom","name":"x"}]}]}]}`,
	`{"tools":[{"type":"namespace","name":"a","tools":[{"type":"function","name":"custom"}]}]}`,
	`{"tools":[{"type":"namespace","name":"a","tools":{"type":"custom"}}]}`,
	`{"tools":[],"input":[{"type":"additional_tools","tools":[{"type":"custom","name":"exec"}]}]}`,
	`{"input":[{"type":"tool_search_output","tools":[{"type":"namespace","tools":[{"type":"custom"}]}]}]}`,
	`{"input":[{"type":"message","content":[{"type":"input_text","text":"\"custom\""}],"tools":[{"type":"function"}]}]}`,
	`{"tools":[{"type":"function","name":"ls"}],"input":[{"type":"message","role":"user","content":"a \"custom\" string"}]}`,
	`{"tools":[{"type":"function","name":"custom"}],"input":[{"type":"message","meta":{"type":"custom"}}]}`,
	`{"tools":[{"type":"cust` + `\` + `u006fm","name":"custom"}]}`,
	`{"tools":[{"type":"cust` + `\` + `u006fm","name":"exec"}]}`,
	`{"tools":[{"t` + `\` + `u0079pe":"custom","name":"exec"}]}`,
	`{"t` + `\` + `u006fols":[{"type":"custom","name":"exec"}]}`,
	`{"tools":[{"type":"function","name":"custom"},{"type":"cust` + `\` + `u006fm","name":"exec"}]}`,
	`{"input":[{"type":"additional_tools","tools":[{"type":"namespace","tools":[{"type":"cust` + `\` + `u006fm"}]}]}],"note":"custom"}`,
	`{"tools":[{"type":"custom\u0000","name":"exec"}],"x":"\"custom\""}`,
	`{"tools":[{"type":"custom","type":"function"}]}`,
	`{"tools":[{"type":"function","type":"custom"}]}`,
	`{"tools":[{"type":"custom"}],"tools":[]}`,
	`{"tools":[],"tools":[{"type":"custom"}]}`,
	`{"input":[{"tools":[{"type":"custom"}]}],"input":{"tools":[{"type":"custom"}]}}`,
	`{"input":{"tools":[{"type":"custom"}]}}`,
	`{"input":"\"custom\"","tools":null}`,
	`{"input":null,"tools":[null,1,"custom",{"type":"custom"}]}`,
	`{"tools":{"type":"custom"}}`,
	`{"tools":[{"type":["custom"]}]}`,
	`[{"tools":[{"type":"custom"}]}]`,
	`null`,
	`"custom"`,
	``,
	`{"tools":[{"type":"custom"}]`,
	`{"tools":[{"type":"custom"}]} trailing`,
	`{"tools":[{"type":"custom",}]}`,
	"{\"tools\":[{\"type\":\"custom\",\"name\":\"\xff\"}]}",
	" \n{\"tools\" : [ { \"type\" : \"custom\" } ] }\n",
}

// hasCustomTool reads a body as the decode it replaces did, a truncated
// one at every length too (#8033).
func TestHasCustomToolSameAsBefore(t *testing.T) {
	long := []byte(`{"model":"gpt-6","input":[` + strings.Repeat(`{"type":"message","role":"user","content":"`+strings.Repeat("x", 4096)+`"},`, 12) +
		`{"type":"additional_tools","tools":[{"type":"namespace","tools":[{"type":"custom","name":"exec"}]}]}],"tools":[{"type":"function"}]}`)
	bodies := append([]string{string(long), string(long[:len(long)-1])}, customToolBodies...)
	for _, b := range bodies {
		for n := 0; n <= len(b); n++ {
			if n < len(b) && len(b) > 1024 && n%97 != 0 {
				continue
			}
			body := []byte(b[:n])
			if got, want := hasCustomTool(body), beforeHasCustomTool(body); got != want {
				t.Fatalf("%.300q (%d bytes): %v, before %v", body, len(body), got, want)
			}
		}
	}
	for _, c := range []struct {
		body string
		want bool
	}{
		{customToolBodies[2], true},
		{customToolBodies[3], true},
		{customToolBodies[6], true},
		{customToolBodies[9], false},
		{customToolBodies[11], true},
		{customToolBodies[12], false},
		{customToolBodies[15], true},
		{customToolBodies[16], true},
		{customToolBodies[19], true},
		{customToolBodies[20], false},
		{string(long), true},
	} {
		if got := hasCustomTool([]byte(c.body)); got != c.want {
			t.Errorf("%q: %v, want %v", c.body, got, c.want)
		}
	}
}

// BenchmarkHasCustomToolLarge is a ~21MB Codex turn of 35 screenshots,
// with a custom tool and without one, "custom" in a value only. (From
// Alchemilla1's #8033 branch.)
func BenchmarkHasCustomToolLarge(b *testing.B) {
	makeBody := func(customInTools bool) []byte {
		var sb strings.Builder
		if customInTools {
			sb.WriteString(`{"model":"gpt-6","tools":[{"type":"custom","name":"apply_patch"}],"input":[`)
		} else {
			sb.WriteString(`{"model":"gpt-6","tools":[{"type":"function","name":"ls"}],"input":[`)
		}
		chunk := strings.Repeat("x", 600*1024)
		for i := range 35 {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(`{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`)
			sb.WriteString(chunk)
			sb.WriteString(`"}]}`)
		}
		sb.WriteString(`,{"type":"message","role":"user","meta":{"kind":"custom"},"content":"ok"}]}`)
		return []byte(sb.String())
	}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"tool-present", true},
		{"value-only", false},
	} {
		body := makeBody(tc.want)
		for _, f := range []struct {
			name string
			f    func([]byte) bool
		}{{"now", hasCustomTool}, {"before", beforeHasCustomTool}} {
			b.Run(tc.name+"/"+f.name, func(b *testing.B) {
				b.SetBytes(int64(len(body)))
				b.ReportAllocs()
				for range b.N {
					if got := f.f(body); got != tc.want {
						b.Fatalf("got %v, want %v", got, tc.want)
					}
				}
			})
		}
	}
}
