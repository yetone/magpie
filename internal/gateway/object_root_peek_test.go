package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// Whether a request's tools need their roots folded is read from the
// bytes, and it is foldTools' own answer for every shape a root comes in:
// so tools whose unions are all deeper than the root, as Claude Code's
// are, aren't decoded and written again on every request.
func TestToolsFoldAsFoldTools(t *testing.T) {
	roots := []string{
		`{"type":"object","properties":{"a":{"anyOf":[{"type":"string"},{"type":"number"}]}}}`,
		`{"type":"object","anyOf":[{"properties":{"a":{}}},{"properties":{"b":{}}}]}`,
		`{"anyOf":[{"type":"object","properties":{"a":{}}},{"type":"object","properties":{"b":{}}}]}`,
		`{"oneOf":[{"type":"object","properties":{"a":{}}}]}`,
		`{"type":"object","allOf":[{"properties":{"a":{}}}]}`,
		`{"properties":{"a":{"oneOf":[{}]}}}`,
		`{"type":["object","null"],"properties":{"x":{"allOf":[]}}}`,
		`{"type":"object","type":"string","properties":{"x":{"anyOf":[]}}}`,
		`{"type":"string","type":"object","properties":{"x":{"anyOf":[]}}}`,
		`{"type":"object","properties":{"x":{"anyOf":[]}}}`,
		`{"type":"object","anyOf":[{"properties":{"a":{}}}]}`,
		`{"type":"object","properties":{"anyOf":{"type":"string"}}}`,
		`{}`,
		// escaped keys and values read as the decoder reads them
		`{"typ\u0065":"obj\u0065ct","properties":{"x":{"anyOf":[]}}}`,
		`{"type":"object","\u0061nyOf":[{"properties":{"a":{}}}],"properties":{"x":{"anyOf":[]}}}`,
		`{"type":"obj\"ect","properties":{"x":{"anyOf":[]}}}`,
	}
	wrap := map[provider.Protocol]func(root string) string{
		provider.Anthropic: func(r string) string {
			return `{"name":"t","description":"x anyOf\n\"quoted\" \u00e9","input_schema":` + r + `}`
		},
		provider.Chat:      func(r string) string { return `{"type":"function","function":{"name":"t","parameters":` + r + `}}` },
		provider.Responses: func(r string) string { return `{"type":"function","name":"t","parameters":` + r + `}` },
	}
	odd := []string{
		`{"type":"web_search_20250305","name":"web_search"}`,
		`"a string"`, `null`, `{"function":"no"}`, `{"input_schema":[1]}`, `{"parameters":null}`,
	}
	for proto, w := range wrap {
		var all []string
		for _, r := range roots {
			all = append(all, w(r))
		}
		var sets [][]string
		for _, r := range all {
			sets = append(sets, []string{odd[0], r}, []string{r, odd[1], odd[2], odd[3], odd[4], odd[5]})
		}
		sets = append(sets, odd, nil, all[:1], all)
		if proto == provider.Chat {
			// a function's parameters named twice: the last is read
			for _, pair := range [][2]string{{roots[2], roots[0]}, {roots[0], roots[2]}} {
				sets = append(sets, []string{`{"type":"function","function":{"name":"t","parameters":` + pair[0] + `,"parameters":` + pair[1] + `}}`})
			}
		}
		if proto == provider.Responses {
			for _, r := range all {
				sets = append(sets, []string{`{"type":"namespace","name":"ns","tools":[` + all[0] + `,` + r + `]}`})
				sets = append(sets, []string{`{"type":"namespace","tools":{"x":` + r + `}}`})
				sets = append(sets, []string{`{"type":"n\u0061mespace","tools":[` + r + `]}`})
			}
		}
		for _, set := range sets {
			raw := `[` + strings.Join(set, ",") + `]`
			var tools []any
			dec := json.NewDecoder(strings.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(&tools); err != nil {
				t.Fatalf("fixture %s: %v", raw, err)
			}
			if got, want := toolsFold(proto, []byte(raw)), foldTools(proto, tools); got != want {
				t.Errorf("%s %s: read in place %v, foldTools %v", proto, raw, got, want)
			}
		}
		// read in place: a description with escapes isn't decoded
		long := []byte(` [` + strings.Join(all[:1], ",") + `] `)
		if n := testenv.AllocsPerRun(10, func() { toolsFold(proto, long) }); n != 0 {
			t.Errorf("%s: %v allocations to read tools", proto, n)
		}
		for _, notArray := range []string{`{"a":1}`, `"x"`, `null`, ``, ` `} {
			if toolsFold(proto, []byte(notArray)) {
				t.Errorf("%s: tools %s fold", proto, notArray)
			}
		}
	}
}

// A long request whose tools have unions only below their roots goes as
// it came, with no copy of its tools decoded.
func TestObjectRootsBodyLeavesDeepUnionsUndecoded(t *testing.T) {
	tool := `{"name":"Edit","description":"` + strings.Repeat("Edits a file. ", 200) + `","input_schema":{"type":"object","properties":{"mode":{"anyOf":[{"type":"string"},{"type":"null"}]}}}}`
	tools := strings.Repeat(tool+",", 40) + tool
	body := []byte(`{"model":"m","tools":[` + tools + `],"messages":[{"role":"user","content":"` + strings.Repeat("hi ", 20000) + `"}]}`)
	defer holdBodyScoped(body, nil)()
	out, changed := objectRootsBody(provider.Anthropic, body)
	if changed || &out[0] != &body[0] {
		t.Fatal("tools with object roots were written again")
	}
	allocs := testenv.AllocsPerRun(5, func() { objectRootsBody(provider.Anthropic, body) })
	if allocs > 20 {
		t.Errorf("%v allocations to find nothing to fold in %d bytes of tools", allocs, len(tools))
	}
	// one root union among them is still folded
	folded := bytes.Replace(body, []byte(`"input_schema":{"type":"object","properties"`), []byte(`"input_schema":{"anyOf":[{"type":"object"}],"properties"`), 1)
	if out, changed := objectRootsBody(provider.Anthropic, folded); !changed || bytes.Equal(out, folded) {
		t.Fatal("a root union wasn't folded")
	}
}
