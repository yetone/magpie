package gateway

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// chainedDefs is a schema whose property x names a $def that names the next
// one in each of width places, and so on levels deep: some KB that written
// out, or walked place by place, come to width to the power of levels.
// kind is where they are named: "properties", or a union's keyword.
func chainedDefs(kind string, width, levels int) string {
	names := func(next int) string {
		var at []string
		for i := range width {
			ref := fmt.Sprintf(`{"$ref":"#/$defs/d%d"}`, next)
			if kind == "properties" {
				ref = fmt.Sprintf(`"p%d":%s`, i, ref)
			}
			at = append(at, ref)
		}
		if kind == "properties" {
			return `{"type":"object","properties":{` + strings.Join(at, ",") + `}}`
		}
		return `{"` + kind + `":[` + strings.Join(at, ",") + `]}`
	}
	var defs []string
	for i := range levels {
		defs = append(defs, fmt.Sprintf(`"d%d":%s`, i, names(i+1)))
	}
	defs = append(defs, fmt.Sprintf(`"d%d":{"type":"object","properties":{"last":{"type":"string"}}}`, levels))
	return `{"type":"object","properties":{"x":{"$ref":"#/$defs/d0"}},"$defs":{` + strings.Join(defs, ",") + `}}`
}

// inTime ends the test when f, which takes milliseconds, isn't done in half
// a minute. What it guards against is work that wouldn't be done in a year.
func inTime(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("still at it after 30 seconds")
	}
}

// took is how many bytes f took on the heap, those let go since included.
func took(f func()) uint64 {
	var was, is runtime.MemStats
	runtime.ReadMemStats(&was)
	f()
	runtime.ReadMemStats(&is)
	return is.TotalAlloc - was.TotalAlloc
}

func toolBody(model, schema string) []byte {
	return []byte(`{"model":"` + model + `","tools":[{"type":"function","function":{"name":"a","parameters":` + schema + `}}]}`)
}

// A tool whose $defs each name the next in many places is given its types
// for Gemini and for Kimi in the time an ordinary one takes: a few KB of it,
// from a key holder or an MCP server, held a core for good.
func TestChainedDefsHoldNoCore(t *testing.T) {
	kimi := provider.Provider{ID: "kimi", Key: "k", Chat: "https://api.moonshot.ai/v1"}
	for _, kind := range []string{"anyOf", "oneOf", "allOf"} {
		body := toolBody("gemini-3-flash", chainedDefs(kind, 30, 8))
		t.Run(kind+" for Gemini", func(t *testing.T) {
			for _, keep := range []bool{false, true} {
				inTime(t, func() {
					if got := geminiTypes(body, keep); !json.Valid(got) {
						t.Errorf("not JSON: %.200s", got)
					}
				})
			}
		})
		if kind == "anyOf" {
			continue // Kimi takes it with no type
		}
		t.Run(kind+" for Kimi", func(t *testing.T) {
			inTime(t, func() {
				if got := kimiToolRefTypes(kimi, provider.Chat, body); !json.Valid(got) {
					t.Errorf("not JSON: %.200s", got)
				}
			})
		})
	}
}

// Antigravity takes no $ref, so what one names is written out where it is
// named. A schema that comes to more than any model reads that way keeps
// its first levels, says the same each time, and leaves the tools beside it
// as they are.
func TestChainedDefsAreWrittenOutWithinBounds(t *testing.T) {
	ag := provider.Provider{ID: "antigravity", Account: &provider.Account{Agent: "antigravity"}}
	ordinary := `{"type":"object","properties":{"to":{"$ref":"#/$defs/place"}},"$defs":{` +
		`"place":{"type":"object","properties":{"at":{"$ref":"#/$defs/point"}}},` +
		`"point":{"type":"object","properties":{"lat":{"type":"number"}}}}}`
	send := func(schemas ...string) string {
		r := &Request{Model: "gemini-3-flash", Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}}}}
		for i, s := range schemas {
			r.Tools = append(r.Tools, Tool{Name: fmt.Sprintf("t%d", i), Schema: json.RawMessage(s)})
		}
		return string(codeAssistBody(ag, r, "gemini-3-flash", nil))
	}
	decl := func(body, name string) string {
		return gjson.Get(body, `request.tools.0.functionDeclarations.#(name=="`+name+`").parameters`).Raw
	}
	alone := decl(send(ordinary), "t0")
	if gjson.Get(alone, "properties.to.properties.at.properties.lat.type").String() == "" {
		t.Fatalf("an ordinary $ref isn't written out: %s", alone)
	}
	heavy := chainedDefs("properties", 4, 9) // 4^9 = 262,144 at the bottom
	body := send(heavy, heavy, ordinary)
	if len(body) > 8<<20 {
		t.Errorf("%d bytes of schema came to %d", 2*len(heavy)+len(ordinary), len(body))
	}
	if gjson.Get(decl(body, "t0"), "properties.x.properties.p0.type").String() == "" {
		t.Errorf("the first level is gone: %.300s", decl(body, "t0"))
	}
	if got := decl(body, "t2"); got != alone {
		t.Errorf("the tool beside it went as\n%.300s\nand alone as\n%.300s", got, alone)
	}
	if again := send(heavy, heavy, ordinary); again != body {
		t.Error("the same tools went out as something else the second time")
	}
}

// A union on Copilot's Gemini is folded from a copy of each $def its
// branches name. 5,000 branches that name one of 50 KB took 4.6 GB.
func TestCopilotUnionOfOneDefTakesNoRoom(t *testing.T) {
	copilot := provider.Provider{Account: &provider.Account{Agent: "copilot"}}
	var props, refs []string
	for i := range 1000 {
		props = append(props, fmt.Sprintf(`"p%d":{"type":"string","description":"%s"}`, i, strings.Repeat("d", 8)))
	}
	for range 5000 {
		refs = append(refs, `{"$ref":"#/$defs/big"}`)
	}
	schema := func(refs []string) string {
		return `{"type":"object","properties":{"x":{"anyOf":[` + strings.Join(refs, ",") + `]}},"$defs":{"big":{"type":"object","properties":{` + strings.Join(props, ",") + `}}}}`
	}
	var got []byte
	body := toolBody("gemini-3-flash", schema(refs))
	if n := took(func() { got = copilotGeminiToolShapes(copilot, provider.Chat, body) }); n > 400<<20 {
		t.Errorf("%d KB of tools took %d MB", len(body)>>10, n>>20)
	}
	if string(got) != string(body) {
		t.Error("a schema there was no room to fold went out changed")
	}
	// as ordinary a union as before is folded
	got = copilotGeminiToolShapes(copilot, provider.Chat, toolBody("gemini-3-flash", schema(refs[:3])))
	x := gjson.GetBytes(got, "tools.0.function.parameters.properties.x")
	if x.Get("anyOf").Exists() || x.Get("properties.p999.type").String() != "string" {
		t.Errorf("a union of three isn't folded: %.300s", x.Raw)
	}
}

// The values of a union's enums are joined, each once, in the time it takes
// to read them: 160,000 numbers were each compared with all before it.
func TestCopilotUnionOfLongEnums(t *testing.T) {
	copilot := provider.Provider{Account: &provider.Account{Agent: "copilot"}}
	var ns []string
	for i := range 160000 {
		ns = append(ns, fmt.Sprint(i))
	}
	half := len(ns) / 2
	enum := func(ns []string) string { return `{"type":"integer","enum":[` + strings.Join(ns, ",") + `]}` }
	inTime(t, func() {
		got := copilotGeminiToolShapes(copilot, provider.Chat, toolBody("gemini-3-flash",
			`{"type":"object","properties":{"n":{"anyOf":[`+enum(ns[:half+10])+`,`+enum(ns[half:])+`]}}}`))
		es := gjson.GetBytes(got, "tools.0.function.parameters.properties.n.enum").Array()
		if len(es) != len(ns) || es[half+9].Raw != ns[half+9] || es[len(ns)-1].Raw != ns[len(ns)-1] {
			t.Errorf("%d values, want %d in order", len(es), len(ns))
		}
	})
}
