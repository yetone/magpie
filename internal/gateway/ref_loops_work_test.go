package gateway

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// loopsBehindProperties is a tool schema of plain plain properties, then
// loops loops each a required property back to its own $defs entry.
func loopsBehindProperties(plain, loops int) string {
	var b strings.Builder
	b.WriteString(`{"type":"object","properties":{`)
	for i := range plain {
		fmt.Fprintf(&b, `"a%05d":{"type":"string"},`, i)
	}
	for i := range loops {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"z%05d":{"$ref":"#/$defs/d%05d"}`, i, i)
	}
	b.WriteString(`},"$defs":{`)
	for i := range loops {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"d%05d":{"type":"object","required":["x"],"properties":{"x":{"$ref":"#/$defs/d%05d"}}}`, i, i)
	}
	b.WriteString(`}}`)
	return b.String()
}

// loopsThroughRoot is a tool schema of n required properties, each a
// loop back to the schema itself: every loop passes through its n.
func loopsThroughRoot(n int) string {
	var b strings.Builder
	b.WriteString(`{"type":"object","properties":{`)
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"z%05d":{"$ref":"#"}`, i)
	}
	b.WriteString(`},"required":[`)
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"z%05d"`, i)
	}
	b.WriteString(`]}`)
	return b.String()
}

// Each break looked again from the start, so a schema of many loops behind
// many plain properties cost its loops times its size: the first 1.4MB
// schema here held a core for minutes, sent by any caller of a Google
// route. The look goes on from where it was now, so its loops are all
// broken. Loops that each pass through one large schema still cost its
// size each, so the second one runs past the request's bound and goes as
// it came. Either way the request isn't held.
func TestRefLoopsBoundedWork(t *testing.T) {
	behind := loopsBehindProperties(20000, 10000)
	through := loopsThroughRoot(20000)
	body := `{"model":"gemini-3.8-flash","tools":[{"type":"function","function":{"name":"behind","parameters":` + behind + `}},` +
		`{"type":"function","function":{"name":"through","parameters":` + through + `}}]}`
	done := make(chan []byte, 1)
	go func() { done <- googleToolRefLoops(provider.Chat, []byte(body)) }()
	var out []byte
	select {
	case out = <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("breaking the loops of two large schemas took over a minute")
	}
	tools := gjson.GetBytes(out, "tools")
	if got := tools.Get("1.function.parameters").Raw; got != through {
		t.Errorf("a schema past the bound was changed")
	}
	if r := gjson.Get(tools.Get("0.function.parameters").Raw, "$defs.d09999.required"); r.Exists() {
		t.Errorf("the loops behind plain properties weren't all broken: %s", r.Raw)
	}
}

// The bound leaves a large real schema whole: 300 loops behind 2,000
// properties are all broken.
func TestRefLoopsBoundFitsLargeSchemas(t *testing.T) {
	schema := loopsBehindProperties(2000, 300)
	out, changed := refLoopsBroken([]byte(schema), newRefWork())
	if !changed {
		t.Fatal("a schema within the bound was left with its loops")
	}
	for i := range 300 {
		if r := gjson.GetBytes(out, fmt.Sprintf("$defs.d%05d.required", i)); r.Exists() {
			t.Fatalf("d%05d still requires its loop: %s", i, r.Raw)
		}
	}
}

// Schemas of loops made at random come back with none left, and with
// nothing added: the look going on from where it was (refFind) misses
// no loop a look from the start would find.
func TestRefLoopsRandomSchemasEndLoopFree(t *testing.T) {
	rng := rand.New(rand.NewPCG(9463, 1))
	for n := range 400 {
		defs := 2 + rng.IntN(8)
		def := func(i int) string {
			var props []string
			var req []string
			for p := range 1 + rng.IntN(4) {
				name := fmt.Sprintf("p%d", p)
				var v string
				switch rng.IntN(5) {
				case 0:
					v = `{"type":"string"}`
				case 1:
					v = fmt.Sprintf(`{"type":"array","minItems":1,"items":{"$ref":"#/$defs/d%d"}}`, rng.IntN(defs))
				case 2:
					v = fmt.Sprintf(`{"anyOf":[{"$ref":"#/$defs/d%d"},{"$ref":"#/$defs/d%d"}]}`, rng.IntN(defs), rng.IntN(defs))
				case 3:
					v = fmt.Sprintf(`{"type":"object","additionalProperties":{"$ref":"#/$defs/d%d"}}`, rng.IntN(defs))
				default:
					v = fmt.Sprintf(`{"$ref":"#/$defs/d%d"}`, rng.IntN(defs))
				}
				props = append(props, fmt.Sprintf("%q:%s", name, v))
				if rng.IntN(3) > 0 {
					req = append(req, fmt.Sprintf("%q", name))
				}
			}
			out := `{"type":"object","properties":{` + strings.Join(props, ",") + `}`
			if len(req) > 0 {
				out += `,"required":[` + strings.Join(req, ",") + `]`
			}
			return out + `}`
		}
		var ds []string
		for i := range defs {
			ds = append(ds, fmt.Sprintf(`"d%d":%s`, i, def(i)))
		}
		schema := `{"type":"object","properties":{"top":{"$ref":"#/$defs/d0"}},"required":["top"],"$defs":{` + strings.Join(ds, ",") + `}}`
		out, _ := refLoopsBroken([]byte(schema), newRefWork())
		var root map[string]any
		dec := json.NewDecoder(strings.NewReader(string(out)))
		dec.UseNumber()
		if err := dec.Decode(&root); err != nil {
			t.Fatalf("#%d: %v", n, err)
		}
		if loop := refLoop(root, &refFind{w: newRefWork(), state: map[uintptr]int{}}); loop != nil {
			t.Fatalf("#%d: a loop is left in\n%s\nfrom\n%s", n, out, schema)
		}
		if len(out) > len(schema) {
			t.Fatalf("#%d: grew\n%s\nfrom\n%s", n, out, schema)
		}
	}
}
