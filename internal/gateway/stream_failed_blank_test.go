package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// aixjjxjfjffj on X: a relay answered 200 with a stream that said a lone
// space and then failed in it, "upstream_error: Upstream request failed".
// The space was taken for the reply's start, so the failure went to the
// agent as it came and the next account or member was never asked. Text
// that says nothing is held as a reply's frames are: the failure after it
// fails the try, the next member answers, and nothing of the first
// reached the client. Real text before the failure still goes through,
// the failure with it, and nobody else is asked.
func TestBlankThenStreamFailureFailsOver(t *testing.T) {
	failedResp := `event: response.failed` + "\n" + `data: {"type":"response.failed","response":{"id":"r","status":"failed","error":{"code":"upstream_error","message":"Upstream request failed"}}}`
	respSaying := func(text string, item bool) string {
		ev := []string{
			`event: response.created` + "\n" + `data: {"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`,
			`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"m","role":"assistant","content":[]}}`,
			`event: response.content_part.added` + "\n" + `data: {"type":"response.content_part.added","output_index":0,"content_index":0,"part":{"type":"output_text","text":""}}`,
			`event: response.output_text.delta` + "\n" + `data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":` + jsonString(text) + `}`,
		}
		if item {
			ev = append(ev, `event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"m","role":"assistant","status":"completed","content":[{"type":"output_text","text":`+jsonString(text)+`}]}}`)
		}
		return sse(append(ev, failedResp)...)
	}
	// the reporter's bytes, word for word: an item of a space, no type
	literal := "event: response.output_item.done\ndata: {\"item\":{\"content\":[{\"text\":\" \"}],\"status\":\"completed\"},\"test\":true}\n\n" +
		"event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"upstream_error\",\"message\":\"Upstream request failed\"}}}\n\n"
	goodResp := sse(`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r2","status":"in_progress","output":[]}}`,
		`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"from b"}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r2","status":"completed","output":[{"type":"message","role":"assistant","id":"m1","content":[{"type":"output_text","text":"from b"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`)

	chatSaying := func(text string) string {
		return sse(`data: {"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
			`data: {"id":"c","choices":[{"index":0,"delta":{"content":`+jsonString(text)+`}}]}`,
			`data: {"error":{"code":"upstream_error","message":"Upstream request failed","type":"api_error"}}`)
	}
	goodChat := sse(`data: {"id":"c2","choices":[{"index":0,"delta":{"role":"assistant"}}]}`,
		`data: {"id":"c2","choices":[{"index":0,"delta":{"content":"from b"}}]}`,
		`data: {"id":"c2","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`)

	msgSaying := func(text string) string {
		return sse(`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m1","role":"assistant","content":[],"usage":{"input_tokens":3}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+jsonString(text)+`}}`,
			`event: error`+"\n"+`data: {"type":"error","error":{"type":"api_error","message":"Upstream request failed"}}`)
	}
	goodMsg := sse(`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m2","role":"assistant","content":[],"usage":{"input_tokens":3}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"from b"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)

	const (
		respIn  = `{"model":"group/g","stream":true,"input":"hi"}`
		chatIn  = `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`
		wholeIn = `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`
		msgIn   = `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	)
	type upCase struct {
		up         provider.Protocol
		good       string
		path, body string
	}
	cases := []struct {
		name string
		bad  string
		upCase
	}{
		{"reporter's bytes to a Responses client", literal, upCase{provider.Responses, goodResp, "/v1/responses", respIn}},
		{"Responses space to a Responses client", respSaying(" ", true), upCase{provider.Responses, goodResp, "/v1/responses", respIn}},
		{"Responses newline to a Chat client", respSaying("\n\n", true), upCase{provider.Responses, goodResp, "/v1/chat/completions", chatIn}},
		{"Responses space to a Messages client", respSaying(" ", false), upCase{provider.Responses, goodResp, "/v1/messages", msgIn}},
		{"Responses space to a Chat client answered whole", respSaying(" ", true), upCase{provider.Responses, goodResp, "/v1/chat/completions", wholeIn}},
		{"Chat error chunk to a Chat client", chatSaying(" "), upCase{provider.Chat, goodChat, "/v1/chat/completions", chatIn}},
		{"Chat error chunk to a Messages client", chatSaying("\n"), upCase{provider.Chat, goodChat, "/v1/messages", msgIn}},
		{"Messages error event to a Messages client", msgSaying(" "), upCase{provider.Anthropic, goodMsg, "/v1/messages", msgIn}},
		{"Messages error event to a Responses client", msgSaying("\n"), upCase{provider.Anthropic, goodMsg, "/v1/responses", respIn}},
	}
	ask := func(t *testing.T, c upCase, bad string) (int, string, *scripted, *scripted) {
		t.Helper()
		fresh(t)
		a := &scripted{replies: []reply{{200, "text/event-stream", bad}}}
		b := &scripted{replies: []reply{{200, "text/event-stream", c.good}}}
		scriptedOn(t, "a", c.up, a)
		scriptedOn(t, "b", c.up, b)
		if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		s := New()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		req.Header.Set("anthropic-version", "2023-06-01")
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String(), a, b
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, body, a, b := ask(t, c.upCase, c.bad)
			if code != 200 || a.n != 1 || b.n != 1 || !strings.Contains(body, "from b") || strings.Contains(body, "Upstream request failed") {
				t.Fatalf("%d (a %d, b %d): %s", code, a.n, b.n, body)
			}
		})
	}

	// real text before the failure: the client has it, and the failure
	// after it; asked again, it would hear the reply twice
	for _, c := range []struct {
		name string
		bad  string
		upCase
	}{
		{"Responses", respSaying("half", true), upCase{provider.Responses, goodResp, "/v1/responses", respIn}},
		{"Responses to Chat", respSaying(" half", false), upCase{provider.Responses, goodResp, "/v1/chat/completions", chatIn}},
		{"Chat", chatSaying("half"), upCase{provider.Chat, goodChat, "/v1/chat/completions", chatIn}},
		{"Messages", msgSaying("half "), upCase{provider.Anthropic, goodMsg, "/v1/messages", msgIn}},
	} {
		t.Run("text then failure, "+c.name, func(t *testing.T) {
			_, body, a, b := ask(t, c.upCase, c.bad)
			if a.n != 1 || b.n != 0 || !strings.Contains(body, "half") || !strings.Contains(body, "Upstream request failed") {
				t.Fatalf("a %d, b %d: %s", a.n, b.n, body)
			}
		})
	}

	for _, x := range []struct {
		ev   string
		kind int
	}{
		{`data: {"id":"c","choices":[{"index":0,"delta":{"content":" "}}]}`, eventBlank},
		{`data: {"id":"c","choices":[{"index":0,"delta":{"content":"\n"},"finish_reason":"stop"}]}`, eventContent},
		{`data: {"id":"c","choices":[{"index":0,"delta":{"content":" hi"}}]}`, eventContent},
		{`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"  "}}`, eventBlank},
		{`event: response.output_text.delta` + "\n" + `data: {"type":"response.output_text.delta","delta":"\n"}`, eventBlank},
		{`event: response.output_item.done` + "\n" + `data: {"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":" "}]}}`, eventBlank},
		{`event: response.output_item.done` + "\n" + `data: {"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":" a"}]}}`, eventContent},
		{`data: {"candidates":[{"content":{"parts":[{"text":" "}]}}]}`, eventBlank},
		{`data: {"candidates":[{"content":{"parts":[{"text":" "}]},"finishReason":"STOP"}]}`, eventContent},
	} {
		if k, _, _ := streamEvent([]byte(x.ev)); k != x.kind {
			t.Errorf("streamEvent(%s) = %d, want %d", x.ev, k, x.kind)
		}
	}
}

// A reply of blank text alone that ends well is still an answer, as it
// was: the hold doesn't fail a group member's whitespace as empty
// (emptyEnded), and the client is given it.
func TestBlankReplyStillAnswers(t *testing.T) {
	chat := sse(`data: {"id":"c","choices":[{"index":0,"delta":{"role":"assistant"}}]}`,
		`data: {"id":"c","choices":[{"index":0,"delta":{"content":" "}}]}`,
		`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`,
		`data: [DONE]`)
	resp := sse(`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`,
		`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":" "}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r","status":"completed","output":[{"type":"message","role":"assistant","id":"m1","content":[{"type":"output_text","text":" "}]}],"usage":{"input_tokens":5,"output_tokens":1,"total_tokens":6}}}`)
	for _, c := range []struct {
		name string
		up   provider.Protocol
		body string
	}{{"Chat", provider.Chat, chat}, {"Responses", provider.Responses, resp}} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", c.body}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", c.body}}}
			scriptedOn(t, "a", c.up, a)
			scriptedOn(t, "b", c.up, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || a.n != 1 || b.n != 0 || !strings.Contains(body, `"content":" "`) || !strings.Contains(body, `"finish_reason":"stop"`) {
				t.Fatalf("%d (a %d, b %d): %s", code, a.n, b.n, body)
			}
		})
	}
}
