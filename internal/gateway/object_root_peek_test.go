package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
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
	}
	wrap := map[provider.Protocol]func(root string) string{
		provider.Anthropic: func(r string) string { return `{"name":"t","description":"x anyOf","input_schema":` + r + `}` },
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
		if proto == provider.Responses {
			for _, r := range all {
				sets = append(sets, []string{`{"type":"namespace","name":"ns","tools":[` + all[0] + `,` + r + `]}`})
				sets = append(sets, []string{`{"type":"namespace","tools":{"x":` + r + `}}`})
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
			if got, want := toolsFold(proto, gjson.Parse(raw)), foldTools(proto, tools); got != want {
				t.Errorf("%s %s: read in place %v, foldTools %v", proto, raw, got, want)
			}
		}
		for _, notArray := range []string{`{"a":1}`, `"x"`, `null`} {
			if toolsFold(proto, gjson.Parse(notArray)) {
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
	allocs := testing.AllocsPerRun(5, func() { objectRootsBody(provider.Anthropic, body) })
	if allocs > 20 {
		t.Errorf("%v allocations to find nothing to fold in %d bytes of tools", allocs, len(tools))
	}
	// one root union among them is still folded
	folded := bytes.Replace(body, []byte(`"input_schema":{"type":"object","properties"`), []byte(`"input_schema":{"anyOf":[{"type":"object"}],"properties"`), 1)
	if out, changed := objectRootsBody(provider.Anthropic, folded); !changed || bytes.Equal(out, folded) {
		t.Fatal("a root union wasn't folded")
	}
}
