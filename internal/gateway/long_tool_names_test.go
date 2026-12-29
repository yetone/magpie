package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// longNameAsk is a Responses request with tools functions, a0 and on, in a
// namespace called space.
func longNameAsk(space string, tools int, stream bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"model":"m1","stream":%v,"input":"hi","tools":[{"type":"namespace","name":"%s","tools":[`, stream, space)
	for i := range tools {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"type":"function","name":"a%d"}`, i)
	}
	b.WriteString(`]}]}`)
	return b.String()
}

// longNameReply is a Chat reply calling the tool name calls times.
func longNameReply(name string, calls int) string {
	var l []string
	for i := range calls {
		l = append(l, fmt.Sprintf(`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":"call_%d","type":"function","function":{"name":%q,"arguments":"{}"}}]}}]}`, i, i, name))
	}
	return sse(append(l, `data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`, `data: [DONE]`)...)
}

// A namespace's name stands in the request once, and was copied and hashed
// whole for each tool in it: a 2 MB one over 8,000 tools of a few bytes
// each was 64 GB copied, 15.8 s.
func TestLongNamespaceOfManyTools(t *testing.T) {
	f := &fake{t: t, reply: sse(`data: {"id":"c","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`, `data: [DONE]`)}
	setup(t, provider.Chat, f)
	body := longNameAsk(strings.Repeat("n", 2<<20), 8000, true)
	inOneGo(t, "8,000 tools of a namespace with a 2 MB name", func() {
		if code, said := post(t, "/v1/responses", body); code != 200 {
			t.Fatalf("%d %.200s", code, said)
		}
	})
	names := map[string]bool{}
	for _, n := range gjson.GetBytes(f.got, "tools.#.function.name").Array() {
		if len(n.String()) > 64 {
			t.Fatalf("offered as %.100q", n.String())
		}
		names[n.String()] = true
	}
	if len(names) != 8000 {
		t.Errorf("%d names offered, want 8000", len(names))
	}
}

// A call's name is short on the way in and was the namespace's whole one on
// the way out, once per call and once more per event: a request with a 1 MB
// name and a hundred calls in the reply was 400 MB of answer.
func TestLongNamespaceInAReply(t *testing.T) {
	space := strings.Repeat("n", 1<<20)
	name := provider.FlatName(space, "a0")
	for _, stream := range []bool{true, false} {
		f := &fake{t: t, reply: longNameReply(name, 100)}
		setup(t, provider.Chat, f)
		code, said := post(t, "/v1/responses", longNameAsk(space, 1, stream))
		if code != 200 || strings.Count(said, name) < 100 {
			t.Fatalf("stream %v: %d, %d bytes, %.300s", stream, code, len(said), said)
		}
		if len(said) > 1<<20 {
			t.Errorf("stream %v: a reply of 100 calls is %d MB", stream, len(said)>>20)
		}
	}
}

// Each list of names the client's tools are given back by leaves out the
// ones too long to be said once per call, and keeps the rest.
func TestLongNamesAreNotGivenBack(t *testing.T) {
	for _, c := range []struct {
		n    int
		back bool
	}{{100, true}, {200, true}, {300, false}, {1 << 20, false}} {
		space := strings.Repeat("n", c.n)
		fn := []byte(longNameAsk(space, 1, true))
		custom := []byte(strings.Replace(string(fn), `"type":"function"`, `"type":"custom"`, 1))
		called := []byte(`{"model":"m1","input":[{"type":"function_call","namespace":"` + space + `","name":"a0","call_id":"c","arguments":"{}"}]}`)
		read, err := parseResponses(fn)
		if err != nil {
			t.Fatal(err)
		}
		odd := strings.Repeat("é", c.n/2) // no backend takes it
		zen := zenFreeTools(&Request{Tools: []Tool{{Name: odd, Schema: json.RawMessage(`{"type":"object"}`)}}})
		zenBack := false
		for _, own := range zen.back {
			zenBack = zenBack || own == odd
		}
		for what, got := range map[string]bool{
			"a Responses request's":        len(read.Namespaced) > 0,
			"a relayed request's":          len(namespacedIn(fn)) > 0,
			"a relayed request's calls'":   len(namespacedIn(called)) > 0,
			"a relayed request's freeform": len(customsIn(nil, custom)) > 0,
			"a run of Claude Code's":       len(bridgeNames([]Tool{{Name: odd}})) > 0,
			"the ChatGPT backend's":        len(provider.CodexToolNamesBack([]string{odd})) > 0,
			"OpenCode Zen's":               zenBack,
		} {
			if got != c.back {
				t.Errorf("%s names, one of %d bytes: given back %v, want %v", what, c.n, got, c.back)
			}
		}
	}
	// a freeform tool of its own name stays one, however long: its name is
	// the vendor's to say
	own := strings.Repeat("n", 300)
	if got := customsIn(nil, []byte(`{"tools":[{"type":"custom","name":"`+own+`"}]}`)); !got[own].Custom {
		t.Error("a freeform tool with a long name isn't one any more")
	}
}
