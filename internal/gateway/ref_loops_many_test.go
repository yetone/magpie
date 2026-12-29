package gateway

import (
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// A request may declare any number of tools whose schemas loop, and each is
// broken on the way to a Gemini model: the body is written once for them
// all, not once for each.
func TestManyLoopingToolsWrittenOnce(t *testing.T) {
	b64Home(t)
	f := &fake{t: t, reply: chatSSEReply("OK")}
	up := refUp(t, f)
	if err := provider.Save(provider.Provider{ID: "cc", Name: "CC", Key: "k", Chat: up + "/v1",
		Models: []string{"google/gemini-3.8-flash"}}); err != nil {
		t.Fatal(err)
	}
	const n = 45_000 // of 11 values each: as many as valuesMost lets in, near enough
	tool := `{"type":"function","function":{"name":"a","parameters":{"type":"object","required":["a"],"properties":{"a":{"$ref":"#"}}}}}`
	body := `{"model":"cc/google/gemini-3.8-flash","messages":[{"role":"user","content":"hi"}],"tools":[` +
		strings.Repeat(tool+",", n-1) + tool + `]}`
	inOneGo(t, "a request of 45,000 looping tools", func() {
		if code, said := post(t, "/v1/chat/completions", body); code != 200 {
			t.Fatalf("answered %d: %.200s", code, said)
		}
	})
	tools := gjson.GetBytes(f.got, "tools").Array()
	if len(tools) != n {
		t.Fatalf("%d tools were sent, want %d", len(tools), n)
	}
	for _, i := range []int{0, 1, n / 2, n - 1} {
		if p := tools[i].Get("function.parameters"); p.Get("required").Exists() || p.Get(`properties.a.\$ref`).String() != "#" {
			t.Errorf("tool %d was sent as %s", i, tools[i].Raw)
		}
	}
}

// What stands before, between and after the looping schemas goes byte for
// byte as it came.
func TestLoopingToolsLeaveTheRest(t *testing.T) {
	const loops = `{"type":"object","required":["a"],"properties":{"a":{"$ref":"#"}}}`
	const fine = `{ "type":"object", "properties":{"a":{"$ref":"#/$defs/a"}}, "$defs":{"a":{"type":"string"}} }`
	broken, changed := refLoopsBroken([]byte(loops), newRefWork())
	if !changed {
		t.Fatal("the schema's loop wasn't broken")
	}
	body := `{"contents":[ ],"tools":[ {"functionDeclarations":[{"name":"a","parametersJsonSchema":` + loops + `}, {"name":"b","parameters":` + fine +
		`}]} ,{"function_declarations":[{"parameters":` + loops + `,"name":"c"}]}], "generationConfig":{"topP":1}}`
	want := strings.ReplaceAll(body, loops, string(broken))
	if got := googleToolRefLoops(provider.Gemini, []byte(body)); string(got) != want {
		t.Errorf("went as\n%s\nwant\n%s", got, want)
	}
}
