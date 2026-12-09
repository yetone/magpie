package gateway

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// decodeResponsesLines runs a Responses stream's data lines through one
// decoder and gives what it said.
func decodeResponsesLines(t *testing.T, lines ...string) []Event {
	t.Helper()
	var d responsesDecoder
	var got []Event
	for _, l := range lines {
		if err := d.decode(l, func(ev Event) { got = append(got, ev) }); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

// callsOf is the calls among events, each as name(arguments), and whether
// the reply ended as one (KStop) or as an error.
func callsOf(events []Event) (calls []string, end string) {
	for _, ev := range events {
		switch ev.Kind {
		case KToolStart:
			calls = append(calls, ev.Name+"(")
		case KToolArgs:
			calls[len(calls)-1] += ev.Text
		case KStop:
			end = "stop:" + ev.Stop
		case KError:
			end = "error"
		}
	}
	for i := range calls {
		calls[i] += ")"
	}
	return calls, end
}

const respCompleted = `{"type":"response.completed","response":{"id":"r","status":"completed","output":[],"usage":{"input_tokens":3,"output_tokens":3}}}`

// Every output item kind a Responses upstream can answer with has a fate
// in responsesItemFate: given the client, left out because the upstream
// ran it, or a call the client had to run that magpie can't give, which
// ends the reply with an error rather than as a reply with nothing more
// to do. The kinds are the ones magpie meets elsewhere, as OpenAI's SDK
// lists them (itemKindPrefix, idOptional): one added there and not here
// fails.
func TestEveryResponsesItemKindHasAFate(t *testing.T) {
	kinds := map[string]bool{}
	for k := range itemKindPrefix {
		kinds[k] = true
	}
	for k := range idOptional {
		if k != "" && !strings.HasSuffix(k, "_output") && k != "additional_tools" && k != "mcp_approval_response" {
			kinds[k] = true
		}
	}
	for k := range kinds {
		if responsesItemFate[k] == 0 {
			t.Errorf("output item %q has no fate in responsesItemFate", k)
		}
	}
	for k, fate := range responsesItemFate {
		if fate == itemGiven && (k == "message" || k == "reasoning") {
			continue // text and thinking have tests of their own
		}
		item := map[string]any{"type": k, "id": "it_1", "call_id": "call_1", "name": "apply_patch", "status": "completed"}
		switch k {
		case "function_call", "tool_search_call":
			item["arguments"] = `{"q":"x"}`
		case "custom_tool_call":
			item["input"] = "*** Begin Patch\n*** End Patch\n"
		case "web_search_call":
			item["action"] = map[string]any{"type": "search", "query": "go 1.26 release notes"}
		}
		raw, _ := json.Marshal(item)
		events := decodeResponsesLines(t,
			`{"type":"response.created","response":{"id":"r","model":"m"}}`,
			`{"type":"response.output_item.added","output_index":0,"item":`+string(raw)+`}`,
			`{"type":"response.output_item.done","output_index":0,"item":`+string(raw)+`}`,
			respCompleted)
		calls, end := callsOf(events)
		searched := false
		for _, ev := range events {
			searched = searched || ev.Kind == KSearch
		}
		switch fate {
		case itemGiven:
			if len(calls) != 1 && !searched {
				t.Errorf("%s: given nothing: %v", k, events)
			}
			if end == "error" {
				t.Errorf("%s: ended with an error", k)
			}
		case itemServer:
			if len(calls) != 0 || end != "stop:stop" {
				t.Errorf("%s: calls %v, end %q; want none and a stop", k, calls, end)
			}
		case itemClientOnly:
			if end != "error" {
				t.Errorf("%s: a call left out ended as %q, not an error", k, end)
			}
		}
	}
}

// A kind magpie doesn't know is assumed run where it was, and a reply of
// text beside it ends as one; a reply of nothing else ends with an error,
// not as an empty answer.
func TestUnknownItemAloneIsAnError(t *testing.T) {
	item := `{"type":"vendor_magic_call","id":"vm_1","status":"completed"}`
	_, end := callsOf(decodeResponsesLines(t,
		`{"type":"response.output_item.added","output_index":0,"item":`+item+`}`,
		`{"type":"response.output_item.done","output_index":0,"item":`+item+`}`,
		respCompleted))
	if end != "error" {
		t.Errorf("alone: ended %q", end)
	}
	events := decodeResponsesLines(t,
		`{"type":"response.output_item.done","output_index":0,"item":`+item+`}`,
		`{"type":"response.output_text.delta","output_index":1,"item_id":"msg_1","delta":"Done."}`,
		respCompleted)
	if _, end := callsOf(events); end != "stop:stop" {
		t.Errorf("with text: ended %q", end)
	}
}

// A custom call is given as the function it was offered as, {"input"}
// streamed as its input streams: whole only from its done item (as
// conversations_test's upstream gives it), two added before either is
// streamed (#3985's order), and with ids that change per event (#2974),
// told by output_index.
func TestCustomCallsDecoded(t *testing.T) {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	p1, p2 := "*** Begin Patch\n*** Add File: a.go\n+package a\n*** End Patch\n", "*** Begin Patch\n*** Delete File: b.go\n*** End Patch\n"
	args := func(p string) string { return customArgs(p) }
	for _, c := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{"done only", []string{
			`{"type":"response.output_item.done","item":{"type":"custom_tool_call","call_id":"t","name":"apply_patch","input":` + q(p1) + `}}`,
			`{"type":"response.completed","response":{"status":"completed","output":[]}}`,
		}, []string{"apply_patch(" + args(p1) + ")"}},
		{"both added first", []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ctc_1","call_id":"c1","name":"apply_patch","input":""}}`,
			`{"type":"response.output_item.added","output_index":1,"item":{"type":"custom_tool_call","id":"ctc_2","call_id":"c2","name":"apply_patch","input":""}}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ctc_2","delta":` + q(p2[:10]) + `}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"ctc_1","delta":` + q(p1[:12]) + `}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"ctc_1","delta":` + q(p1[12:]) + `}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ctc_2","delta":` + q(p2[10:]) + `}`,
			`{"type":"response.custom_tool_call_input.done","output_index":0,"item_id":"ctc_1","input":` + q(p1) + `}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"ctc_1","call_id":"c1","name":"apply_patch","input":` + q(p1) + `}}`,
			`{"type":"response.custom_tool_call_input.done","output_index":1,"item_id":"ctc_2","input":` + q(p2) + `}`,
			`{"type":"response.output_item.done","output_index":1,"item":{"type":"custom_tool_call","id":"ctc_2","call_id":"c2","name":"apply_patch","input":` + q(p2) + `}}`,
			respCompleted,
		}, []string{"apply_patch(" + args(p1) + ")", "apply_patch(" + args(p2) + ")"}},
		{"ids change per event", []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"a1","call_id":"c1","name":"apply_patch","input":""}}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"a2","delta":` + q(p1[:20]) + `}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"a3","delta":` + q(p1[20:]) + `}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"a4","call_id":"c1","name":"apply_patch","input":` + q(p1) + `}}`,
			respCompleted,
		}, []string{"apply_patch(" + args(p1) + ")"}},
		{"namespaced, input only on done", []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"x1","call_id":"c1","namespace":"mcp__fs","name":"write","input":""}}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"x1","call_id":"c1","namespace":"mcp__fs","name":"write","input":"hello"}}`,
			respCompleted,
		}, []string{flatName("mcp__fs", "write") + "(" + args("hello") + ")"}},
		{"Codex's tool search", []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"tool_search_call","id":"tsc_1","call_id":"c1","execution":"client","status":"in_progress"}}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"tool_search_call","id":"tsc_1","call_id":"c1","execution":"client","status":"completed","arguments":{"query":"calendar"}}}`,
			respCompleted,
		}, []string{toolSearch + `({"query":"calendar"})`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			events := decodeResponsesLines(t, c.lines...)
			calls, end := callsOf(events)
			// in the order the decoder gives waiting calls in, which
			// isn't what this is about
			slices.Sort(calls)
			slices.Sort(c.want)
			if strings.Join(calls, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("calls\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(c.want, "\n"))
			}
			if end != "stop:tool" {
				t.Errorf("ended %q, want stop:tool", end)
			}
			for _, call := range calls {
				in := strings.TrimSuffix(call[strings.Index(call, "(")+1:], ")")
				if strings.HasPrefix(in, "{\"input\"") && !json.Valid([]byte(in)) {
					t.Errorf("arguments %q aren't JSON", in)
				}
			}
		})
	}
}
