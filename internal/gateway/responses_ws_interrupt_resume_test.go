package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

func TestInterruptedSocketOnlyKeepsDeliveredCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := &socketTurnWriter{ctx: ctx, rs: &responsesSocket{}}
	err := w.event([]byte(`{"type":"response.output_item.done","item":{"type":"function_call","call_id":"call_unseen"}}`))
	if err == nil || len(w.items) != 0 {
		t.Errorf("failed write recorded %d items, error %v", len(w.items), err)
	}
	items := []json.RawMessage{
		json.RawMessage(`{"type":"function_call_output","call_id":"out"}`),
		json.RawMessage(`{"type":"reasoning","id":"rs_1"}`),
		json.RawMessage(`{"type":"message","call_id":"metadata"}`),
		json.RawMessage(`{"type":"function_call","call_id":"seen"}`),
		json.RawMessage(`{"type":"reasoning","id":"rs_2"}`),
		json.RawMessage(`{"type":"message","role":"assistant"}`),
	}
	calls := interruptedCalls(items)
	if len(calls) != 2 || string(calls[0]) != string(items[1]) || string(calls[1]) != string(items[3]) {
		t.Fatalf("interrupted history, want rs_1 and the call: %s", calls)
	}
	if got := interruptedCalls(items[4:]); len(got) != 0 {
		t.Fatalf("reasoning and a message with no call kept: %s", got)
	}
}

func TestResponsesSocketInterruptedResponseContinues(t *testing.T) {
	for _, prior := range []bool{false, true} {
		name := "fresh"
		if prior {
			name = "with_completed_history"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			u := &respUp{}
			sockUp(t, u)
			_, ts := sockServer(t)
			c, _, err := dialSock(t, ts, CodexPath+"/responses", http.Header{"User-Agent": {"codex_cli_rs/0.166.0"}})
			if err != nil {
				t.Fatal(err)
			}
			previous, initial := "", userHi
			want := []string{"hi", "continue"}
			if prior {
				got := c.turn(create("", userHi))
				if last(got).Get("type").String() != "response.completed" {
					t.Fatal(got)
				}
				previous, initial = last(got).Get("response.id").String(), userMore
				want = []string{"hi", "answer 1", "and more", "continue"}
			}
			gone := make(chan struct{}, 1)
			u.mu.Lock()
			u.reply = func(w http.ResponseWriter, r *http.Request, n int) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(
					`data: {"type":"response.created","response":{"id":"resp_interrupted","object":"response","status":"in_progress","output":[]}}`,
					`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_partial","role":"assistant","phase":"commentary","status":"in_progress","content":[]}}`,
					`data: {"type":"response.output_text.delta","item_id":"msg_partial","output_index":0,"content_index":0,"delta":"discard-partial-output"}`,
					`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_partial","role":"assistant","phase":"commentary","status":"completed","content":[{"type":"output_text","text":"discard-partial-output"}]}}`))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				gone <- struct{}{}
			}
			u.mu.Unlock()
			c.send(create(previous, initial))
			if _, err := c.until("response.output_item.done"); err != nil {
				t.Fatal(err)
			}
			c.send(`{"type":"response.interrupt","response_id":"resp_other","mode":"discard_partial_items"}`)
			if refused, err := c.until("response.interrupt.failed"); err != nil || last(refused).Get("response_id").String() != "resp_other" {
				t.Fatalf("wrong response interrupt: %v %v", refused, err)
			}
			c.send(`{"type":"response.interrupt","response_id":"resp_interrupted","mode":"discard_partial_items"}`)
			got, err := c.until("response.incomplete")
			if err != nil {
				t.Fatal(err)
			}
			accepted := false
			for _, e := range got {
				accepted = accepted || e.Get("type").String() == "response.interrupt.accepted" && e.Get("response_id").String() == "resp_interrupted"
			}
			if !accepted || last(got).Get("response.id").String() != "resp_interrupted" || last(got).Get("response.incomplete_details.reason").String() != "interrupted" || len(last(got).Get("response.output").Array()) != 0 {
				t.Fatalf("interrupt: %v", got)
			}
			select {
			case <-gone:
			case <-time.After(30 * time.Second):
				t.Fatal("upstream did not cancel")
			}
			u.mu.Lock()
			u.reply = nil
			u.mu.Unlock()
			calls := u.calls()
			next := `{"type":"message","role":"user","content":[{"type":"input_text","text":"continue"}]}`
			other, _, err := dialSock(t, ts, CodexPath+"/responses", http.Header{"User-Agent": {"codex_cli_rs/0.166.0"}})
			if err != nil {
				t.Fatal(err)
			}
			for _, probe := range []struct {
				client *sockClient
				id     string
			}{{other, "resp_interrupted"}, {c, "resp_other"}} {
				refused := probe.client.turn(create(probe.id, next))
				if last(refused).Get("error.code").String() != "previous_response_not_found" || u.calls() != calls {
					t.Fatalf("an unowned interruption ID reached upstream: %v", refused)
				}
			}
			got = c.turn(create("resp_interrupted", next))
			if last(got).Get("type").String() != "response.completed" {
				t.Fatalf("interrupted response could not continue: %v", got)
			}
			if u.calls() != calls+1 {
				t.Fatalf("upstream calls=%d, want %d", u.calls(), calls+1)
			}
			body := u.body(calls)
			input := gjson.GetBytes(body, "input").Array()
			if len(input) != len(want) {
				t.Fatalf("input count=%d, want %d", len(input), len(want))
			}
			for i, text := range want {
				if input[i].Get("content.0.text").String() != text {
					t.Fatalf("input %d changed: %s", i, body)
				}
			}
			if strings.Contains(string(body), "discard-partial-output") || gjson.GetBytes(body, "previous_response_id").Exists() {
				t.Fatal("discarded output or local response ID went upstream")
			}
			id := last(got).Get("response.id").String()
			got = c.turn(create(id, userMore))
			if last(got).Get("type").String() != "response.completed" || len(gjson.GetBytes(u.body(calls+1), "input").Array()) != len(want)+2 {
				t.Fatal("normal continuation after interrupt lost or duplicated history")
			}
		})
	}
}

func TestResponsesSocketInterruptedResponseKeepsCompletedToolCalls(t *testing.T) {
	for _, completed := range []bool{false, true} {
		name := "before_response_completed"
		if completed {
			name = "after_response_completed"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			u := &respUp{}
			gone := make(chan struct{}, 1)
			u.reply = func(w http.ResponseWriter, r *http.Request, n int) {
				call := `{"type":"custom_tool_call","id":"ctc_1","call_id":"call_repro_exec","name":"exec","input":"{}","status":"completed"}`
				reasoning := `{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"enc"}`
				events := []string{
					`data: {"type":"response.created","response":{"id":"resp_interrupted","object":"response","status":"in_progress","output":[]}}`,
					`data: {"type":"response.output_item.done","output_index":0,"item":` + reasoning + `}`,
					`data: {"type":"response.output_item.done","output_index":1,"item":` + call + `}`,
				}
				if completed {
					events = append(events, `data: {"type":"response.completed","response":{"id":"resp_interrupted","object":"response","status":"completed","output":[`+reasoning+`,`+call+`],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(events...))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				gone <- struct{}{}
			}
			sockUp(t, u)
			_, ts := sockServer(t)
			c, _, err := dialSock(t, ts, CodexPath+"/responses", http.Header{"User-Agent": {"codex_cli_rs/0.166.0"}})
			if err != nil {
				t.Fatal(err)
			}
			c.send(create("", userHi))
			for range 2 {
				if _, err := c.until("response.output_item.done"); err != nil {
					t.Fatal(err)
				}
			}
			if completed {
				if _, err := c.until("response.completed"); err != nil {
					t.Fatal(err)
				}
			}
			c.send(`{"type":"response.interrupt","response_id":"resp_interrupted","mode":"discard_partial_items"}`)
			if _, err := c.until("response.incomplete"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-gone:
			case <-time.After(30 * time.Second):
				t.Fatal("upstream did not cancel")
			}
			u.mu.Lock()
			u.reply = nil
			u.mu.Unlock()
			output := `{"type":"custom_tool_call_output","call_id":"call_repro_exec","output":"ok"}`
			got := c.turn(create("resp_interrupted", output+","+userMore))
			if last(got).Get("type").String() != "response.completed" {
				t.Fatalf("interrupted response could not continue: %v", got)
			}
			body := u.body(1)
			input := gjson.GetBytes(body, "input").Array()
			want := []string{"message", "reasoning", "custom_tool_call", "custom_tool_call_output", "message"}
			if len(input) != len(want) {
				t.Fatalf("input count=%d, want %d: %s", len(input), len(want), body)
			}
			for i, typ := range want {
				if input[i].Get("type").String() != typ {
					t.Fatalf("input %d type=%q, want %q: %s", i, input[i].Get("type").String(), typ, body)
				}
			}
			if input[2].Get("call_id").String() != "call_repro_exec" || input[3].Get("call_id").String() != "call_repro_exec" {
				t.Fatalf("tool call and output do not pair: %s", body)
			}
		})
	}
}
