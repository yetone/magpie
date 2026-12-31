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
