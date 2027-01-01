package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// toolsSent is the names of the tools a request offers, in whichever API's
// shape, and a hosted one's type.
func toolsSent(body []byte) []string {
	var names []string
	top := gjson.ParseBytes(body)
	if r := top.Get("request"); r.Exists() {
		top = r
	}
	var add func(t gjson.Result)
	add = func(t gjson.Result) {
		if in := t.Get("tools"); in.Exists() {
			for _, x := range in.Array() {
				add(x)
			}
			return
		}
		if d := t.Get("functionDeclarations"); d.Exists() {
			for _, x := range d.Array() {
				add(x)
			}
			return
		}
		for _, k := range []string{"function.name", "custom.name", "name", "type"} {
			if n := t.Get(k).String(); n != "" {
				names = append(names, n)
				return
			}
		}
	}
	for _, t := range top.Get("tools").Array() {
		add(t)
	}
	return names
}

const chatSquareCube = `"tools":[{"type":"function","function":{"name":"square","parameters":{"type":"object"}}},{"type":"function","function":{"name":"cube","parameters":{"type":"object"}}},{"type":"custom","custom":{"name":"run"}},{"type":"web_search"}]`

// A Chat client's list of allowed tools holds the model to it on every API
// it is translated to, nested as OpenAI's Chat has it or flat as Responses'
// (#12146). Read as no choice, the tools it left out were called.
func TestParseChatAllowedTools(t *testing.T) {
	for name, tc := range map[string]struct {
		choice string
		want   []string
		mode   string
		web    bool
	}{
		"required one":      {`{"type":"allowed_tools","allowed_tools":{"mode":"required","tools":[{"type":"function","function":{"name":"square"}}]}}`, []string{"square"}, "required", false},
		"auto one":          {`{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"function","function":{"name":"square"}}]}}`, []string{"square"}, "auto", false},
		"custom":            {`{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"custom","custom":{"name":"run"}}]}}`, []string{"run"}, "auto", false},
		"web search":        {`{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"web_search"}]}}`, nil, "auto", true},
		"auto, none of":     {`{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[]}}`, nil, "auto", false},
		"flat":              {`{"type":"allowed_tools","mode":"required","tools":[{"type":"function","name":"cube"}]}`, []string{"cube"}, "required", false},
		"flat, nested name": {`{"type":"allowed_tools","mode":"auto","tools":[{"type":"function","function":{"name":"cube"}}]}`, []string{"cube"}, "auto", false},
		"a word":            {`"auto"`, []string{"square", "cube", "run"}, "auto", true},
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],` + chatSquareCube + `,"tool_choice":` + tc.choice + `}`)
			r, err := parseChat(body)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, x := range r.Tools {
				names = append(names, x.Name)
			}
			if !slices.Equal(names, tc.want) || r.ToolChoice != tc.mode || r.WebSearch != tc.web {
				t.Fatalf("tools %v, choice %q, web %v; want %v, %q, %v", names, r.ToolChoice, r.WebSearch, tc.want, tc.mode, tc.web)
			}
			if _, ok := r.Namespaced["run"]; ok != slices.Contains(tc.want, "run") {
				t.Errorf("custom tools kept: %v", r.Namespaced)
			}
			for api, out := range map[string][]byte{
				"chat":       buildChat(r, "up", "example.com", false),
				"responses":  buildResponses(r, "up", "example.com", false),
				"codex":      buildResponses(r, "up", "chatgpt.com", false),
				"anthropic":  buildAnthropic(r, "up"),
				"codeassist": buildCodeAssist(r, "up", "gemini"),
			} {
				for _, n := range toolsSent(out) {
					if (n == "square" || n == "cube" || n == "run") && !slices.Contains(tc.want, n) {
						t.Errorf("%s offers %s, which the client held back: %s", api, n, out)
					}
				}
				for _, n := range tc.want {
					if !slices.Contains(toolsSent(out), n) {
						t.Errorf("%s has no %s: %s", api, n, out)
					}
				}
			}
		})
	}
	// Chat's web_search_options is no tool: a list says nothing of it
	r, err := parseChat([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"web_search_options":{},` + chatSquareCube + `,"tool_choice":{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"function","function":{"name":"square"}}]}}}`))
	if err != nil || !r.WebSearch || len(r.Tools) != 1 {
		t.Errorf("web_search_options beside a list: web %v, tools %v, %v", r.WebSearch, r.Tools, err)
	}
	// one of Google's own tools is offered without a list, and held back by
	// one, which has no name for it
	for choice, want := range map[string]int{
		`"auto"`: 1,
		`{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"function","function":{"name":"square"}}]}}`: 0,
	} {
		r, err := parseChat([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"square","parameters":{"type":"object"}}},{"url_context":{}}],"tool_choice":` + choice + `}`))
		if err != nil || len(r.GoogleTools) != want || len(r.Tools) != 1 {
			t.Errorf("%s: %d of Google's tools, want %d; tools %v, %v", choice, len(r.GoogleTools), want, r.Tools, err)
		}
	}
}

// A list that can't be read is an error on both APIs, never a request with
// every tool free to call.
func TestAllowedToolsUnread(t *testing.T) {
	for _, choice := range []string{
		`{"type":"allowed_tools"}`,
		`{"type":"allowed_tools","mode":"any","tools":[]}`,
		`{"type":"allowed_tools","mode":"auto","tools":["square"]}`,
		`{"type":"allowed_tools","mode":"auto","tools":{"name":"square"}}`,
		`{"type":"allowed_tools","allowed_tools":{"tools":[]}}`,
		`{"type":"allowed_tools","allowed_tools":["square"]}`,
		`{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"function","function":"square"}]}}`,
	} {
		if r, err := parseChat([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],` + chatSquareCube + `,"tool_choice":` + choice + `}`)); err == nil {
			t.Errorf("Chat read %s as %q with %d tools", choice, r.ToolChoice, len(r.Tools))
		}
		if r, err := parseResponses([]byte(`{"model":"m","input":"hi","tools":[{"type":"function","name":"square"},{"type":"function","name":"cube"}],"tool_choice":` + choice + `}`)); err == nil {
			t.Errorf("Responses read %s as %q with %d tools", choice, r.ToolChoice, len(r.Tools))
		}
	}
}

// A Responses choice of one custom tool is that tool, as a function's is.
func TestResponsesCustomToolChoice(t *testing.T) {
	r, err := parseResponses([]byte(`{"model":"m","input":"hi","tools":[{"type":"custom","name":"run"},{"type":"function","name":"cube"}],"tool_choice":{"type":"custom","name":"run"}}`))
	if err != nil || r.ToolChoice != "name:run" {
		t.Fatalf("choice %q, %v", r.ToolChoice, err)
	}
}

// A Responses-shaped body on the Chat route (Cursor's) keeps its list, as
// Chat has it, and so does a flat one in a Chat body.
func TestChatAllowedToolsShape(t *testing.T) {
	const want = `{"type":"allowed_tools","allowed_tools":{"mode":"auto","tools":[{"type":"function","function":{"name":"square"}},{"type":"custom","custom":{"name":"run"}},{"type":"web_search"},{"type":"mcp","server_label":"docs"}]}}`
	const flat = `{"type":"allowed_tools","mode":"auto","tools":[{"type":"function","name":"square"},{"type":"custom","name":"run"},{"type":"web_search"},{"type":"mcp","server_label":"docs"}]}`
	out, err := chatFromResponses([]byte(`{"model":"m","input":"hi","tools":[{"type":"function","name":"square"},{"type":"function","name":"cube"}],"tool_choice":` + flat + `}`))
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, json.RawMessage(gjson.GetBytes(out, "tool_choice").Raw), want)
	r, err := parseChat(out)
	if err != nil || len(r.Tools) != 1 || r.Tools[0].Name != "square" {
		t.Fatalf("read back as %v, %v", r.Tools, err)
	}
	sameJSON(t, json.RawMessage(gjson.GetBytes(shapeChatChoice([]byte(`{"tool_choice":`+flat+`}`)), "tool_choice").Raw), want)
	for _, body := range []string{`{"tool_choice":` + want + `}`, `{"tool_choice":{"type":"allowed_tools","mode":"bad"}}`} {
		got := shapeChatChoice([]byte(body))
		if string(got) != body {
			sameJSON(t, json.RawMessage(got), body)
		}
	}
}

// A request relayed in the client's own API offers only the tools on its
// list to a vendor that isn't known to read one, and goes as it came to
// OpenAI, Azure and the ChatGPT backend, whose prompt cache it keeps.
func TestAllowedAsTools(t *testing.T) {
	const fn = `{"type":"function","name":"square"}`
	const tools = `"tools":[` + fn + `,{"type":"function","name":"cube"},{"type":"namespace","name":"crm","tools":[{"type":"function","name":"read"},{"type":"function","name":"wipe"}]},{"type":"namespace","name":"ops","tools":[{"type":"function","name":"stop"}]},{"type":"web_search"},{"type":"mcp","server_label":"docs"},{"type":"mcp","server_label":"bank"},{"type":"code_interpreter"}]`
	body := func(mode, list string) []byte {
		return []byte(`{"model":"m","input":"hi","parallel_tool_calls":true,` + tools + `,"tool_choice":{"type":"allowed_tools","mode":"` + mode + `","tools":[` + list + `]}}`)
	}
	other := provider.Provider{ID: "x", Responses: "https://example.com/v1"}
	for name, tc := range map[string]struct {
		list string
		want []string
	}{
		"a function":    {fn, []string{"square"}},
		"a namespace's": {`{"type":"function","name":"read","namespace":"crm"}`, []string{"read"}},
		"web search":    {`{"type":"web_search_preview"}`, []string{"web_search"}},
		"an MCP server": {`{"type":"mcp","server_label":"docs"}`, []string{"mcp"}},
	} {
		out := allowedAsTools(other, body("required", tc.list))
		if got := toolsSent(out); !slices.Equal(got, tc.want) || gjson.GetBytes(out, "tool_choice").String() != "required" {
			t.Errorf("%s: offers %v, choice %s", name, got, gjson.GetBytes(out, "tool_choice").Raw)
		}
	}
	if out := allowedAsTools(other, body("auto", `{"type":"mcp","server_label":"docs"}`)); gjson.GetBytes(out, "tools.0.server_label").String() != "docs" {
		t.Errorf("the other MCP server went: %s", out)
	}
	out := allowedAsTools(other, body("auto", `{"type":"function","name":"gone"}`))
	for _, k := range []string{"tools", "tool_choice", "parallel_tool_calls"} {
		if gjson.GetBytes(out, k).Exists() {
			t.Errorf("none of its tools listed, and %s went: %s", k, out)
		}
	}
	for name, p := range map[string]provider.Provider{
		"OpenAI":  {ID: "o", Responses: "https://api.openai.com/v1"},
		"ChatGPT": {ID: "c", Account: &provider.Account{Agent: "codex"}},
	} {
		if b := body("auto", fn); string(allowedAsTools(p, b)) != string(b) {
			t.Errorf("%s isn't sent the list as it came", name)
		}
	}
	for _, b := range []string{
		`{"input":"about \"allowed_tools\"",` + tools + `,"tool_choice":"auto"}`,
		`{"input":"hi",` + tools + `,"tool_choice":{"type":"allowed_tools","mode":"bad"}}`,
	} {
		if got := allowedAsTools(other, []byte(b)); string(got) != b {
			t.Errorf("changed %s", got)
		}
	}
}

// The same from the client's side: Chat to a vendor's Chat API relayed, and
// to its Responses API translated, is offered square alone; a required list
// with none of the declared tools is the client's error.
func TestChatAllowedToolsServed(t *testing.T) {
	for _, api := range []string{"chat", "responses", "anthropic"} {
		t.Run(api, func(t *testing.T) {
			fresh(t)
			var sent []byte
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent, _ = io.ReadAll(r.Body)
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"id":"x","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"status":"completed","output":[],"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
			}))
			t.Cleanup(up.Close)
			p := provider.Provider{ID: "probe", Name: "Probe", Key: "k", Models: []string{"m"}}
			switch api {
			case "chat":
				p.Chat = up.URL + "/v1"
			case "responses":
				p.Responses = up.URL + "/v1"
			case "anthropic":
				p.Anthropic = up.URL
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			ask := func(name string) int {
				body := `{"model":"probe/m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"square","parameters":{"type":"object"}}},{"type":"function","function":{"name":"cube","parameters":{"type":"object"}}}],"tool_choice":{"type":"allowed_tools","allowed_tools":{"mode":"required","tools":[{"type":"function","function":{"name":"` + name + `"}}]}}}`
				rec := httptest.NewRecorder()
				New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
				return rec.Code
			}
			ask("square")
			if got := toolsSent(sent); !slices.Equal(got, []string{"square"}) || strings.Contains(string(sent), "allowed_tools") {
				t.Fatalf("offered %v: %s", got, sent)
			}
			sent = nil
			if code := ask("gone"); api != "chat" && (code != 400 || sent != nil) {
				t.Errorf("a required list with none of its tools: %d, sent %s", code, sent)
			} else if api == "chat" && len(toolsSent(sent)) > 0 {
				t.Errorf("relayed with %v", toolsSent(sent))
			}
		})
	}
}
