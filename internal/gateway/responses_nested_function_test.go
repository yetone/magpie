package gateway

import (
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// A Responses caller may reuse Chat's function declarations (#12015).
// Keep a flat declaration intact even when both shapes are present.
func TestResponsesNestedFunctionToChat(t *testing.T) {
	const fields = `"name":"get_weather","description":"Weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}},"strict":true`
	for name, tool := range map[string]string{
		"flat":   fields,
		"nested": `"function":{` + fields + `}`,
		"both":   fields + `,"function":{"name":"other","strict":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"model":"m","input":"weather?","tools":[{"type":"function",` + tool + `}]}`)
			req, err := parseResponses(body)
			if err != nil {
				t.Fatal(err)
			}
			chat := buildChat(req, "m", "relay.example", false)
			f := gjson.GetBytes(chat, "tools.0.function")
			if f.Get("name").String() != "get_weather" || f.Get("description").String() != "Weather" || f.Get("parameters.properties.city.type").String() != "string" {
				t.Fatalf("Chat function = %s", f.Raw)
			}
			if len(req.Tools) != 1 || !req.Tools[0].Strict {
				t.Fatalf("lost strict: %+v", req.Tools)
			}
		})
	}
}

func TestResponsesNestedFunctionAtChatRelay(t *testing.T) {
	fresh(t)
	srv, seen := relayOfEvery(t)
	if err := provider.Save(provider.Provider{ID: "vend", Name: "Vend", Key: "k", Chat: srv.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	seen()
	code, out := post(t, "/v1/responses", `{"model":"vend/m","input":"weather?","tools":[{"type":"function","function":{"name":"get_weather","parameters":{"type":"object"}}}]}`)
	if code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	paths, bodies := seen()
	if len(paths) != 1 || paths[0] != "/v1/chat/completions" || gjson.Get(bodies[0], "tools.0.function.name").String() != "get_weather" {
		t.Fatalf("sent %v to %v", bodies, paths)
	}
}

// A client that declares its tools in Chat's shape names the one it wants
// called in that shape too; the choice isn't dropped (#12015).
func TestResponsesNestedToolChoiceToChat(t *testing.T) {
	const tools = `"tools":[{"type":"function","function":{"name":"a"}},{"type":"function","function":{"name":"b"}}]`
	for name, c := range map[string]struct{ choice, want, tools string }{
		"flat":           {`{"type":"function","name":"b"}`, "b", `["a","b"]`},
		"nested":         {`{"type":"function","function":{"name":"b"}}`, "b", `["a","b"]`},
		"both":           {`{"type":"function","name":"b","function":{"name":"a"}}`, "b", `["a","b"]`},
		"allowed nested": {`{"type":"allowed_tools","mode":"auto","tools":[{"type":"function","function":{"name":"b"}}]}`, "", `["b"]`},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := parseResponses([]byte(`{"model":"m","input":"hi",` + tools + `,"tool_choice":` + c.choice + `}`))
			if err != nil {
				t.Fatal(err)
			}
			chat := buildChat(req, "m", "relay.example", false)
			if got := gjson.GetBytes(chat, "tool_choice.function.name").String(); got != c.want {
				t.Errorf("tool_choice names %q, want %q: %s", got, c.want, gjson.GetBytes(chat, "tool_choice").Raw)
			}
			if got := gjson.GetBytes(chat, "tools.#.function.name").Raw; got != c.tools {
				t.Errorf("tools = %s, want %s", got, c.tools)
			}
		})
	}
}
