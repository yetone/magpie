package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// jinpwng on #11235: a Responses upstream that isn't OpenAI may say an item
// only as it is done, or only in response.completed's output. Translated,
// the reply had nothing in it, and ended tool_calls with no call.

const (
	endCreated = `{"type":"response.created","response":{"id":"resp_1","model":"gpt-5.5","status":"in_progress","output":[]}}`

	endThought = `{"type":"reasoning","id":"rs_1","summary":[],"content":[{"type":"reasoning_text","text":"look first"}]}`
	endMessage = `{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Reading "},{"type":"output_text","text":"it."}]}`
	endCallA   = `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"exec_command","arguments":"{\"cmd\":\"ls\"}","status":"completed"}`
	endCallB   = `{"type":"function_call","id":"fc_2","call_id":"call_2","name":"exec_command","arguments":"{\"cmd\":\"pwd\"}","status":"completed"}`
)

func endDone(index int, item string) string {
	return fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, index, item)
}

func endLast(typ, status string, items ...string) string {
	why := "null"
	if status == "incomplete" {
		why = `{"reason":"max_output_tokens"}`
	}
	return fmt.Sprintf(`{"type":%q,"response":{"id":"resp_1","model":"gpt-5.5","status":%q,"incomplete_details":%s,"output":[%s],"usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}}`,
		typ, status, why, strings.Join(items, ","))
}

func endCompleted(items ...string) string {
	return endLast("response.completed", "completed", items...)
}

const (
	bothCalls = "call_1 exec_command {\"cmd\":\"ls\"}\ncall_2 exec_command {\"cmd\":\"pwd\"}\n"
	callAlone = "call_1 exec_command {\"cmd\":\"ls\"}\n"
)

// endReplies are replies as an upstream streams them, and what each is.
// Those named "streamed" gave everything as it was made too, and nothing
// of theirs may be given twice.
var endReplies = map[string]struct {
	lines              []string
	think, text, calls string
	finish, stop       string // Chat's and Messages'
}{
	"all in the last event": {
		[]string{endCreated, endCompleted(endThought, endMessage, endCallA, endCallB)},
		"look first", "Reading it.", bothCalls, "tool_calls", "tool_use"},
	"each whole as it is done": {
		[]string{endCreated, endDone(0, endThought), endDone(1, endMessage), endDone(2, endCallA), endDone(3, endCallB), endCompleted(endThought, endMessage, endCallA, endCallB)},
		"look first", "Reading it.", bothCalls, "tool_calls", "tool_use"},
	"two messages, each whole as it is done": {
		[]string{endCreated, endDone(0, endMessage), endDone(1, strings.Replace(endMessage, "msg_1", "msg_2", 1)), endCompleted()},
		"", "Reading it.Reading it.", "", "stop", "end_turn"},
	"the text streamed, the calls listed": {
		[]string{endCreated,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","content":[]}}`,
			`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":"Reading it."}`,
			endCompleted(endMessage, endCallA, endCallB)},
		"", "Reading it.", bothCalls, "tool_calls", "tool_use"},
	"the calls added, their arguments listed": {
		[]string{endCreated,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"exec_command","arguments":""}}`,
			`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_2","call_id":"call_2","name":"exec_command","arguments":""}}`,
			endCompleted(endCallA, endCallB)},
		"", "", bothCalls, "tool_calls", "tool_use"},
	"the reasoning streamed, the text listed": {
		[]string{endCreated,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[]}}`,
			`{"type":"response.reasoning_text.delta","item_id":"rs_1","output_index":0,"delta":"look first"}`,
			endDone(0, endThought),
			endCompleted(endThought, endMessage)},
		"look first", "Reading it.", "", "stop", "end_turn"},
	"a custom call listed": {
		[]string{endCreated, endCompleted(`{"type":"custom_tool_call","id":"ctc_1","call_id":"call_1","name":"exec_command","input":"ls"}`)},
		"", "", "call_1 exec_command {\"input\":\"ls\"}\n", "tool_calls", "tool_use"},
	"cut at its length, a call listed": {
		[]string{endCreated, endLast("response.incomplete", "incomplete", endMessage, strings.Replace(endCallA, `"completed"`, `"incomplete"`, 1))},
		"", "Reading it.", "", "length", "max_tokens"},
	"completed, its call cut short": {
		[]string{endCreated, endCompleted(endMessage, strings.Replace(endCallA, `"completed"`, `"incomplete"`, 1))},
		"", "Reading it.", "", "stop", "end_turn"},
	"streamed": {
		endStreamed("rs_1", "msg_1", "fc_1", 0, true),
		"look first", "Reading it.", callAlone, "tool_calls", "tool_use"},
	"streamed, an id of its own per event": {
		endStreamed("rs_%d", "msg_%d", "fc_%d", 0, true),
		"look first", "Reading it.", callAlone, "tool_calls", "tool_use"},
	"streamed, every index 0": {
		endStreamed("rs_1", "msg_1", "fc_1", -1, true),
		"look first", "Reading it.", callAlone, "tool_calls", "tool_use"},
	"streamed, its events naming nothing": {
		endStreamed("", "", "", 0, false),
		"look first", "Reading it.", callAlone, "tool_calls", "tool_use"},
}

// endStreamed is a reply of reasoning, text and a call, each streamed and
// then said whole as it is done and in the last event. An id with a %d is
// another in every event; first -1 gives every event index 0; named false
// leaves the events' item_id and output_index out.
func endStreamed(rs, msg, fc string, first int, named bool) []string {
	n := 0
	id := func(form string) string {
		n++
		if strings.Contains(form, "%d") {
			return fmt.Sprintf(form, n)
		}
		return form
	}
	line := func(typ string, index int, itemID string, m map[string]any) string {
		m["type"] = typ
		if named {
			m["output_index"] = max(index*(1+first), 0)
			if itemID != "" {
				m["item_id"] = itemID
			}
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	item := func(raw, own, id string) json.RawMessage {
		return json.RawMessage(strings.Replace(raw, `"id":"`+own+`"`, `"id":"`+id+`"`, 1))
	}
	last := endCompleted(string(item(endThought, "rs_1", id(rs))), string(item(endMessage, "msg_1", id(msg))), string(item(endCallA, "fc_1", id(fc))))
	return []string{endCreated,
		line("response.output_item.added", 0, "", map[string]any{"item": map[string]any{"type": "reasoning", "id": id(rs), "summary": []any{}}}),
		line("response.reasoning_text.delta", 0, id(rs), map[string]any{"delta": "look "}),
		line("response.reasoning_text.delta", 0, id(rs), map[string]any{"delta": "first"}),
		line("response.output_item.done", 0, "", map[string]any{"item": item(endThought, "rs_1", id(rs))}),
		line("response.output_item.added", 1, "", map[string]any{"item": map[string]any{"type": "message", "id": id(msg), "role": "assistant", "content": []any{}}}),
		line("response.output_text.delta", 1, id(msg), map[string]any{"delta": "Reading "}),
		line("response.output_text.delta", 1, id(msg), map[string]any{"delta": "it."}),
		line("response.output_item.done", 1, "", map[string]any{"item": item(endMessage, "msg_1", id(msg))}),
		line("response.output_item.added", 2, "", map[string]any{"item": map[string]any{"type": "function_call", "id": id(fc), "call_id": "call_1", "name": "exec_command", "arguments": ""}}),
		line("response.function_call_arguments.delta", 2, id(fc), map[string]any{"delta": `{"cmd":"ls"}`}),
		line("response.function_call_arguments.done", 2, id(fc), map[string]any{"arguments": `{"cmd":"ls"}`}),
		line("response.output_item.done", 2, "", map[string]any{"item": item(endCallA, "fc_1", id(fc))}),
		last}
}

func TestResponsesItemsGivenOnlyAtTheEnd(t *testing.T) {
	for name, c := range endReplies {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			responsesCallsUpstream(t, c.lines)

			code, body := post(t, "/v1/chat/completions", `{"model":"up/gpt-5.5","stream":true,"messages":[{"role":"user","content":"go"}],`+execChatTool+`}`)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			var think, text, finish string
			for _, ev := range events(body) {
				for _, ch := range choices(ev) {
					d, _ := ch["delta"].(map[string]any)
					s, _ := d["reasoning_content"].(string)
					think += s
					s, _ = d["content"].(string)
					text += s
					if s, _ = ch["finish_reason"].(string); s != "" {
						finish = s
					}
				}
			}
			if calls := strictChatCalls(t, body); think != c.think || text != c.text || calls != c.calls || finish != c.finish {
				t.Errorf("Chat: %q, %q, calls %q, %s\n%s", think, text, calls, finish, body)
			}

			code, body = post(t, "/v1/messages", `{"model":"up/gpt-5.5","stream":true,"max_tokens":99,"thinking":{"type":"enabled","budget_tokens":2048},"messages":[{"role":"user","content":"go"}],"tools":[{"name":"exec_command","input_schema":{"type":"object"}}]}`)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			think, text, finish = "", "", ""
			for _, ev := range events(body) {
				d, _ := ev["delta"].(map[string]any)
				s, _ := d["thinking"].(string)
				think += s
				s, _ = d["text"].(string)
				text += s
				if s, _ = d["stop_reason"].(string); s != "" {
					finish = s
				}
			}
			if calls := messagesCalls(events(body)); think != c.think || text != c.text || calls != c.calls || finish != c.stop {
				t.Errorf("Messages: %q, %q, calls %q, %s\n%s", think, text, calls, finish, body)
			}

			// and whole, as a client that doesn't stream gets it
			code, body = post(t, "/v1/chat/completions", `{"model":"up/gpt-5.5","messages":[{"role":"user","content":"go"}],`+execChatTool+`}`)
			var whole struct {
				Choices []struct {
					Finish  string `json:"finish_reason"`
					Message struct {
						Content string `json:"content"`
						Think   string `json:"reasoning_content"`
						Calls   []struct {
							ID       string `json:"id"`
							Function struct{ Name, Arguments string }
						} `json:"tool_calls"`
					} `json:"message"`
				} `json:"choices"`
			}
			if err := json.Unmarshal([]byte(body), &whole); code != 200 || err != nil || len(whole.Choices) != 1 {
				t.Fatalf("status %d: %v %s", code, err, body)
			}
			calls := ""
			for _, x := range whole.Choices[0].Message.Calls {
				calls += x.ID + " " + x.Function.Name + " " + x.Function.Arguments + "\n"
			}
			if m := whole.Choices[0].Message; m.Think != c.think || m.Content != c.text || calls != c.calls || whole.Choices[0].Finish != c.finish {
				t.Errorf("whole: %s", body)
			}
		})
	}
}

// A completed reply that lists its text or a call is no empty reply: a
// group doesn't go to its next member for it. One that lists reasoning
// alone, or a message with no text, still is.
func TestListedOnlyInTheLastEventIsNoEmptyEnd(t *testing.T) {
	for name, c := range map[string]struct {
		item string
		kind int
	}{
		"text":          {endMessage, eventContent},
		"a call":        {endCallA, eventContent},
		"reasoning":     {endThought, eventEmptyEnd},
		"an empty text": {`{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":""}]}`, eventEmptyEnd},
	} {
		if kind, _, _ := eventOf("response.completed", []byte(endCompleted(c.item))); kind != c.kind {
			t.Errorf("%s: kind %d, want %d", name, kind, c.kind)
		}
	}
}
