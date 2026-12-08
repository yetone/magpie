package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// zodJSONTool is a tool whose arguments hold zod 4's z.json(), as zod
// 4.6.7's toJSONSchema writes it (byte for byte, the plugins' fixture from
// plugins#2183, a required and an optional z.json()): Codex's
// request_environment_input has this shape. anyOf index 5 is the object
// branch whose additionalProperties refers back, and Vertex AI answered it
// 400 "a ref loop of required fields was found at
// $defs.__schema0.anyOf.5.additionalProperties" (viowai, #9463).
const zodJSONTool = `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"request":{"type":"string"},"value":{"$ref":"#/$defs/__schema0"},"extra":{"$ref":"#/$defs/__schema1"}},"required":["request","value"],"additionalProperties":false,"$defs":{"__schema0":{"anyOf":[{"type":"string"},{"type":"number"},{"type":"boolean"},{"type":"null"},{"type":"array","items":{"$ref":"#/$defs/__schema0"}},{"type":"object","propertyNames":{"type":"string"},"additionalProperties":{"$ref":"#/$defs/__schema0"}}]},"__schema1":{"anyOf":[{"type":"string"},{"type":"number"},{"type":"boolean"},{"type":"null"},{"type":"array","items":{"$ref":"#/$defs/__schema1"}},{"type":"object","propertyNames":{"type":"string"},"additionalProperties":{"$ref":"#/$defs/__schema1"}}]}}}`

// vertexLoopRefusal is Vertex AI's 400 to such a schema, as the reporter
// got it.
const vertexLoopRefusal = `{"error":{"code":400,"message":"Unable to submit request because ref loops are only supported if they include optional or nullable property values, or a potentially-zero-length array items, but a ref loop of required fields was found at $defs.__schema0.anyOf.5.additionalProperties","status":"INVALID_ARGUMENT"}}`

// refUp serves f, until the test ends, and is its URL.
func refUp(t *testing.T, f *fake) string {
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	return up.URL
}

func asJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return v
}

// breaks is refLoopsBroken on schema, checked to leave its input alone.
func breaks(t *testing.T, schema string) (string, bool) {
	t.Helper()
	in := []byte(schema)
	out, changed := refLoopsBroken(in, newRefWork())
	if string(in) != schema {
		t.Fatalf("the caller's bytes were written: %s", in)
	}
	return string(out), changed
}

// Codex's request_environment_input goes with its JSON value's object
// branch open, and the rest of it as it came: the array branch's loop
// already ends, since its items may be empty.
func TestRefLoopsZodJSON(t *testing.T) {
	out, changed := breaks(t, zodJSONTool)
	if !changed {
		t.Fatal("the z.json() loop went as it came")
	}
	want := asJSON(t, zodJSONTool).(map[string]any)
	defs := want["$defs"].(map[string]any)
	for _, k := range []string{"__schema0", "__schema1"} {
		delete(defs[k].(map[string]any)["anyOf"].([]any)[5].(map[string]any), "additionalProperties")
	}
	if got := asJSON(t, out); !reflect.DeepEqual(got, any(want)) {
		w, _ := json.Marshal(want)
		t.Errorf("sent\n%s\nwant\n%s", out, w)
	}
	if a := gjson.Get(out, "$defs.__schema0.anyOf.4").Raw; a != `{"items":{"$ref":"#/$defs/__schema0"},"type":"array"}` {
		t.Errorf("the array branch changed: %s", a)
	}
	// broken once, there is nothing left to break
	if again, changed := breaks(t, out); changed || again != out {
		t.Errorf("a broken schema was broken again: %s", again)
	}
}

// Schemas Vertex already takes come back byte for byte: a $defs graph with
// no loop, and loops an optional, nullable or emptiable step ends.
func TestRefLoopsLeaveWhatEnds(t *testing.T) {
	for name, s := range map[string]string{
		"dag": `{"type":"object","properties":{"a":{"$ref":"#/$defs/a"},"again":{"$ref":"#/$defs/a"},"map":{"type":"object","additionalProperties":{"$ref":"#/$defs/c"}},"list":{"type":"array","minItems":2,"items":{"$ref":"#/$defs/b"}}},"required":["a","again","map","list"],` +
			`"$defs":{"a":{"type":"object","properties":{"b":{"$ref":"#/$defs/b"}},"required":["b"]},"b":{"type":"object","properties":{"c":{"$ref":"#/$defs/c"}},"required":["c"],"additionalProperties":{"$ref":"#/$defs/c"}},"c":{"anyOf":[{"type":"string"},{"type":"integer"}]}}}`,
		"optional":         `{"$defs":{"n":{"type":"object","properties":{"next":{"$ref":"#/$defs/n"}}}},"$ref":"#/$defs/n"}`,
		"nullable":         `{"$defs":{"n":{"type":"object","properties":{"next":{"anyOf":[{"$ref":"#/$defs/n"},{"type":"null"}]}},"required":["next"]}},"$ref":"#/$defs/n"}`,
		"type null":        `{"type":"object","properties":{"up":{"type":["object","null"],"properties":{"again":{"$ref":"#"}},"required":["again"]}},"required":["up"]}`,
		"openapi nullable": `{"type":"object","properties":{"up":{"type":"object","nullable":true,"properties":{"again":{"$ref":"#"}},"required":["again"]}},"required":["up"]}`,
		"emptiable":        `{"type":"array","minItems":0,"items":{"$ref":"#"}}`,
		"no ref":           `{"type":"object","properties":{"a":{"type":"string","description":"<b> & é"}},"required":["a"]}`,
		"not json":         `{"type":"object",`,
		"ref only":         `{"$ref":"https://example.com/schema.json"}`,
	} {
		if out, changed := breaks(t, s); changed || out != s {
			t.Errorf("%s: went as\n%s\nwant it as it came\n%s", name, out, s)
		}
	}
}

// A loop of required properties is ended by making the property that
// closes it optional, before anything is taken out.
func TestRefLoopsRequiredGoesOptional(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"linked list",
			`{"type":"object","properties":{"head":{"$ref":"#/$defs/item"}},"required":["head"],"$defs":{"item":{"type":"object","properties":{"name":{"type":"string"},"next":{"$ref":"#/$defs/item"}},"required":["name","next"]}}}`,
			`{"type":"object","properties":{"head":{"$ref":"#/$defs/item"}},"required":["head"],"$defs":{"item":{"type":"object","properties":{"name":{"type":"string"},"next":{"$ref":"#/$defs/item"}},"required":["name"]}}}`},
		{"through the root, its only required",
			`{"type":"object","properties":{"parent":{"$ref":"#"}},"required":["parent"]}`,
			`{"type":"object","properties":{"parent":{"$ref":"#"}}}`},
		{"of two required steps, the one nearest the closing $ref",
			`{"$defs":{"a":{"type":"object","properties":{"b":{"$ref":"#/$defs/b"}},"required":["b"]},"b":{"type":"object","properties":{"a":{"$ref":"#/$defs/a"}},"required":["a"]}},"$ref":"#/$defs/a"}`,
			`{"$defs":{"a":{"type":"object","properties":{"b":{"$ref":"#/$defs/b"}},"required":["b"]},"b":{"type":"object","properties":{"a":{"$ref":"#/$defs/a"}}}},"$ref":"#/$defs/a"}`},
		{"required before minItems",
			`{"$defs":{"t":{"type":"object","properties":{"kids":{"type":"array","minItems":1,"items":{"$ref":"#/$defs/t"}}},"required":["kids"]}},"$ref":"#/$defs/t"}`,
			`{"$defs":{"t":{"type":"object","properties":{"kids":{"type":"array","minItems":1,"items":{"$ref":"#/$defs/t"}}}}},"$ref":"#/$defs/t"}`},
		{"minItems before additionalProperties",
			`{"type":"object","properties":{"path":{"$ref":"#/$defs/segments"}},"$defs":{"segments":{"type":"array","minItems":1,"items":{"anyOf":[{"type":"string"},{"$ref":"#/$defs/segments"}]}}}}`,
			`{"type":"object","properties":{"path":{"$ref":"#/$defs/segments"}},"$defs":{"segments":{"type":"array","items":{"anyOf":[{"type":"string"},{"$ref":"#/$defs/segments"}]}}}}`},
		{"additionalProperties under a nullable anyOf still counts",
			`{"type":"object","properties":{"tree":{"$ref":"#/$defs/node"}},"required":["tree"],"$defs":{"node":{"type":"object","properties":{"label":{"type":"string"}},"additionalProperties":{"anyOf":[{"$ref":"#/$defs/node"},{"type":"null"}]}}}}`,
			`{"type":"object","properties":{"tree":{"$ref":"#/$defs/node"}},"required":["tree"],"$defs":{"node":{"type":"object","properties":{"label":{"type":"string"}}}}}`},
		{"one patternProperties entry",
			`{"type":"object","patternProperties":{"^x-":{"$ref":"#"},"^y-":{"type":"string"}}}`,
			`{"type":"object","patternProperties":{"^y-":{"type":"string"}}}`},
		{"a loop of unions alone: the $ref goes, its notes kept",
			`{"$defs":{"u":{"anyOf":[{"type":"string"},{"$ref":"#/$defs/u","description":"again"}]}},"$ref":"#/$defs/u"}`,
			`{"$defs":{"u":{"anyOf":[{"type":"string"},{"description":"again"}]}},"$ref":"#/$defs/u"}`},
	}
	for _, c := range cases {
		out, changed := breaks(t, c.in)
		if !changed || !reflect.DeepEqual(asJSON(t, out), asJSON(t, c.want)) {
			t.Errorf("%s: went as\n%s\nwant\n%s", c.name, out, c.want)
		}
	}
}

// loopAt is the z.json() object branch's additionalProperties in a tool
// schema sent upstream: what Vertex AI turns away.
func loopAt(sent gjson.Result) bool {
	return sent.Get(`$defs.__schema0.anyOf.5.additionalProperties`).Exists()
}

// vertexRefLoops answers as Vertex AI does: 400 for a body that declares
// the z.json() loop anywhere in its tools.
func vertexRefLoops(body []byte) (int, string) {
	looped := false
	gjson.GetBytes(body, "tools").ForEach(func(_, tool gjson.Result) bool {
		for _, k := range []string{"function.parameters", "parameters", "input_schema"} {
			looped = looped || loopAt(tool.Get(k))
		}
		for _, dk := range []string{"functionDeclarations", "function_declarations"} {
			tool.Get(dk).ForEach(func(_, d gjson.Result) bool {
				for _, pk := range []string{"parametersJsonSchema", "parameters_json_schema", "parameters"} {
					looped = looped || loopAt(d.Get(pk))
				}
				return true
			})
		}
		return true
	})
	if looped {
		return 400, vertexLoopRefusal
	}
	return 0, ""
}

// Codex's request_environment_input reaches Google with the loop broken,
// on every route that sends a Gemini model its tools: a Gemini client's
// request relayed as it came (each spelling of the declaration's schema),
// the Interactions API, and Chat, Messages and Responses translated to a
// Gemini API. The shell tool beside it goes as it came.
func TestRefLoopsBrokenOnTheWayToGoogle(t *testing.T) {
	shell := `{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`
	geminiReply := `data: {"candidates":[{"content":{"parts":[{"text":"OK"}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1}}` + "\n\n"
	geminiAsk := func(decls, key string) string {
		return `{"contents":[{"role":"user","parts":[{"text":"set up the environment"}]}],"tools":[{"` + decls + `":[` +
			`{"name":"shell","description":"Runs a command","` + key + `":` + shell + `},` +
			`{"name":"request_environment_input","description":"Asks the user for input","` + key + `":` + zodJSONTool + `}]}]}`
	}
	chatTools := `"tools":[{"type":"function","function":{"name":"shell","parameters":` + shell + `}},{"type":"function","function":{"name":"request_environment_input","parameters":` + zodJSONTool + `}}]`
	cases := []struct{ name, path, body string }{
		{"gemini as it came", "/v1beta/models/gemini-2/gemini-3.8-flash:streamGenerateContent?alt=sse", geminiAsk("functionDeclarations", "parametersJsonSchema")},
		{"gemini parameters", "/v1beta/models/gemini-2/gemini-3.8-flash:streamGenerateContent?alt=sse", geminiAsk("functionDeclarations", "parameters")},
		{"gemini snake_case", "/v1beta/models/gemini-2/gemini-3.8-flash:streamGenerateContent?alt=sse", geminiAsk("function_declarations", "parameters_json_schema")},
		{"interactions", interactionsPath, `{"model":"gemini-2/gemini-3.8-flash","input":"set up the environment","tools":[` +
			`{"type":"function","name":"shell","parameters":` + shell + `},{"type":"function","name":"request_environment_input","parameters":` + zodJSONTool + `}]}`},
		{"chat to gemini", "/v1/chat/completions", `{"model":"gemini-2/gemini-3.8-flash","messages":[{"role":"user","content":"set up the environment"}],` + chatTools + `}`},
		{"messages to gemini", "/v1/messages", `{"model":"gemini-2/gemini-3.8-flash","max_tokens":100,"messages":[{"role":"user","content":"set up the environment"}],` +
			`"tools":[{"name":"shell","input_schema":` + shell + `},{"name":"request_environment_input","input_schema":` + zodJSONTool + `}]}`},
		{"responses to gemini", "/v1/responses", `{"model":"gemini-2/gemini-3.8-flash","input":"set up the environment",` +
			`"tools":[{"type":"function","name":"shell","parameters":` + shell + `},{"type":"function","name":"request_environment_input","parameters":` + zodJSONTool + `}]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b64Home(t)
			f := &fake{t: t, reply: geminiReply, refuse: vertexRefLoops}
			up := refUp(t, f)
			if err := provider.Save(provider.Provider{ID: "gemini-2", Name: "Gemini 2", Key: "AIza-test", Gemini: up + "/v1beta", Models: []string{"gemini-3.8-flash"}}); err != nil {
				t.Fatal(err)
			}
			code, body := post(t, c.path, c.body)
			if f.calls == 0 {
				t.Fatalf("the upstream was never asked: %d %s", code, body)
			}
			if code != 200 || !strings.Contains(body, "OK") {
				t.Fatalf("%d %s\nsent: %s", code, body, f.got)
			}
			decls := gjson.GetBytes(f.got, "tools.0.functionDeclarations")
			if !decls.Exists() {
				decls = gjson.GetBytes(f.got, "tools.0.function_declarations")
			}
			first := decls.Get("0")
			for _, k := range []string{"parametersJsonSchema", "parameters_json_schema", "parameters"} {
				if s := first.Get(k); s.Exists() && !reflect.DeepEqual(asJSON(t, s.Raw), asJSON(t, shell)) {
					t.Errorf("the shell tool went as %s", s.Raw)
				}
			}
		})
	}
}

// A Gemini model's Chat, Messages or Responses body, which a relay turns
// into Vertex AI's request, goes with the loop broken; another model's
// body keeps it, byte for byte.
func TestRefLoopsGeminiModelOnARelay(t *testing.T) {
	b64Home(t)
	f := &fake{t: t, reply: chatSSEReply("OK")}
	up := refUp(t, f)
	if err := provider.Save(provider.Provider{ID: "cc", Name: "CC", Key: "k", Chat: up + "/v1",
		Models: []string{"google/gemini-3.8-flash", "openai/gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"google/gemini-3.8-flash", "openai/gpt-5.5"} {
		f.got, f.calls = nil, 0
		tools := `"tools":[{"type":"function","function":{"name":"request_environment_input","parameters":` + zodJSONTool + `}}]`
		code, body := post(t, "/v1/chat/completions", `{"model":"cc/`+model+`","messages":[{"role":"user","content":"hi"}],`+tools+`}`)
		if f.calls == 0 {
			t.Fatalf("%s: the upstream was never asked: %d %s", model, code, body)
		}
		sent := gjson.GetBytes(f.got, "tools.0.function.parameters")
		gemini := strings.HasPrefix(model, "google/")
		switch {
		case gemini && loopAt(sent):
			t.Errorf("%s was sent the loop: %s", model, sent.Raw)
		case gemini && !sent.Get(`$defs.__schema0.anyOf.4.items`).Exists():
			t.Errorf("%s lost the array branch's items: %s", model, sent.Raw)
		case !gemini && !strings.Contains(string(f.got), tools):
			t.Errorf("%s's tools changed:\n%s\nwant\n%s", model, f.got, tools)
		}
	}
}

// Code Assist, Vertex AI and a Gemini API are each built the request with
// the loop broken; Antigravity's plainSchema inlines every $ref, so it
// has none.
func TestRefLoopsBrokenInBuiltRequests(t *testing.T) {
	r := &Request{
		Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "set up the environment"}}}},
		Tools:    []Tool{{Name: "request_environment_input", Schema: json.RawMessage(zodJSONTool)}},
	}
	vertex, err := buildVertex(r, "gemini-3.8-flash")
	if err != nil {
		t.Fatal(err)
	}
	gemini, err := buildGemini(r, "gemini-3.8-flash")
	if err != nil {
		t.Fatal(err)
	}
	for name, at := range map[string]gjson.Result{
		"code assist": gjson.GetBytes(buildCodeAssist(r, "gemini-3-pro", "gemini"), "request.tools.0.functionDeclarations.0.parametersJsonSchema"),
		"vertex":      gjson.GetBytes(vertex, "tools.0.functionDeclarations.0.parametersJsonSchema"),
		"gemini api":  gjson.GetBytes(gemini, "tools.0.functionDeclarations.0.parametersJsonSchema"),
	} {
		if !at.Exists() || loopAt(at) {
			t.Errorf("%s was sent %s", name, at.Raw)
		}
	}
	if string(r.Tools[0].Schema) != zodJSONTool {
		t.Errorf("the request's own schema was written: %s", r.Tools[0].Schema)
	}
	ag := gjson.GetBytes(buildCodeAssist(r, "gemini-3-pro", "antigravity"), "request.tools.0.functionDeclarations.0.parameters")
	if !ag.Exists() || strings.Contains(ag.Raw, `"$ref"`) {
		t.Errorf("antigravity was sent %s", ag.Raw)
	}
}

// googleToolRefLoops writes only the schemas it breaks, and gives every
// other body back as it came.
func TestGoogleToolRefLoopsBody(t *testing.T) {
	fine := `{"type":"object","properties":{"a":{"$ref":"#/$defs/a"}},"$defs":{"a":{"type":"string"}}}`
	body := fmt.Sprintf(`{"contents":[{"role":"user","parts":[{"text":"x"}]}],"tools":[{"functionDeclarations":[{"name":"a","parametersJsonSchema":%s},{"name":"b","parametersJsonSchema":%s}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`, fine, zodJSONTool)
	out := googleToolRefLoops(provider.Gemini, []byte(body))
	if loopAt(gjson.GetBytes(out, "tools.0.functionDeclarations.1.parametersJsonSchema")) {
		t.Errorf("the loop went: %s", out)
	}
	if !strings.HasPrefix(string(out), body[:strings.Index(body, zodJSONTool)]) || !strings.HasSuffix(string(out), `}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`) {
		t.Errorf("more than the looping schema changed:\n%s", out)
	}
	for _, b := range []string{
		strings.Replace(body, zodJSONTool, fine, 1),
		`{"tools":"x"}`,
		`{"tools":[null,1,{"functionDeclarations":[null,{"name":"n"}]}],"x":"$ref"}`,
	} {
		if got := googleToolRefLoops(provider.Gemini, []byte(b)); string(got) != b {
			t.Errorf("went as\n%s\nwant\n%s", got, b)
		}
	}
	// a Chat body for a model no one calls Gemini goes as it came
	chat := `{"model":"gpt-5.5","tools":[{"type":"function","function":{"name":"x","parameters":` + zodJSONTool + `}}]}`
	if got := googleToolRefLoops(provider.Chat, []byte(chat)); string(got) != chat {
		t.Errorf("gpt's body changed: %s", got)
	}
}
