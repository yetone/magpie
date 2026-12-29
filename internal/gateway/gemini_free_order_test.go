package gateway

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Several calls made at once by a Gemini model behind a Chat provider: the
// arguments of one with a parameter of any value were held to the end of the
// reply and said after the calls that followed it, so Antigravity, which
// takes a call as done when the next one opens, read "invalid character '{'
// after top-level value" or a call with none, and asked again and again
// (#11799, #11641). Now they are said as soon as they are whole.
func TestGeminiParallelCallsKeepTheirOrder(t *testing.T) {
	const ask = `{"model":"fake/gemini-3-pro","stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[` +
		`{"type":"function","function":{"name":"call_mcp_tool","parameters":{"type":"object","properties":{"ToolName":{"type":"string"},"Arguments":{"type":"object","properties":{}}}}}},` +
		`{"type":"function","function":{"name":"view_file","parameters":{"type":"object","properties":{"Path":{"type":"string"}}}}}]}`
	const (
		mcp  = `{"ToolName":"a \"}{ b\\","Arguments":"{\"q\":\"}\\\"{\"}"}`
		mcpN = `{"ToolName":"a \"}{ b\\","Arguments":{"q":"}\"{"}}`
		view = `{"Path":"/x"}`
	)
	call := func(i int, id, name, args string) string {
		a, _ := json.Marshal(args)
		n := ""
		if name != "" {
			n = fmt.Sprintf(`"name":%q,`, name)
		}
		return fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":%q,"type":"function","function":{%s"arguments":%s}}]}}]}`, i, id, n, a) + "\n\n"
	}
	const end = `data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"
	pieces := func(i int, id, name, args string, again bool) string {
		out := call(i, id, name, "")
		for _, c := range args {
			if !again {
				name = ""
			}
			out += call(i, id, name, string(c))
		}
		return out
	}
	for _, c := range []struct {
		name, reply string
		want        []string // each piece that says something, its call's index before it
	}{
		{"each in one piece", call(0, "c0", "call_mcp_tool", mcp) + call(1, "c1", "view_file", view) + call(2, "c2", "call_mcp_tool", mcp) + end,
			[]string{"0" + mcpN, "1" + view, "2" + mcpN}},
		{"letter by letter", pieces(0, "c0", "call_mcp_tool", mcp, false) + call(1, "c1", "view_file", view) + end,
			[]string{"0" + mcpN, "1" + view}},
		{"the name in every piece", pieces(0, "c0", "call_mcp_tool", mcp+"\n", true) + call(1, "c1", "view_file", view) + end,
			[]string{"0" + mcpN, "1" + view}},
		{"all under one index", call(0, "c0", "call_mcp_tool", mcp) + call(0, "c1", "call_mcp_tool", mcp) + call(0, "c2", "view_file", view) + end,
			[]string{"0" + mcpN, "1" + mcpN, "2" + view}}, // told apart by their ids
		{"never whole", call(0, "c0", "call_mcp_tool", `{"ToolName":"a"`) + call(1, "c1", "view_file", view) + end,
			[]string{"1" + view, "0" + `{"ToolName":"a"`}},
		{"no end said", call(0, "c0", "call_mcp_tool", mcp) + call(1, "c1", "view_file", view) + "data: [DONE]\n\n",
			[]string{"0" + mcpN, "1" + view}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, body := saidAsGemini(t, "/v1/chat/completions", ask, c.reply)
			var got []string
			for _, ev := range freeSSEData(body) {
				for _, tc := range ev.Get("choices.0.delta.tool_calls").Array() {
					if a := tc.Get("function.arguments").String(); strings.TrimSpace(a) != "" {
						got = append(got, tc.Get("index").Raw+a)
					}
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("the client was told\n%s\nwant\n%s\nreply:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"), body)
			}
		})
	}
}
