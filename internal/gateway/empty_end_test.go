package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// emptyStop is #6712's stream, as aistudio2api (magpie-gemini-web) sent
// it when Google's every regeneration came back malformed: keepalive
// comments while it waited, its role chunk with an empty content, then
// finish_reason "stop" and usage that counted the prompt and no output.
var emptyStop = sse(`: keepalive`,
	`data: {"id":"chatcmpl_1794688838638417321_17","object":"chat.completion.chunk","model":"gemini-4-hydrogen","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
	`: keepalive`,
	`data: {"id":"chatcmpl_1794688838638417321_17","object":"chat.completion.chunk","model":"gemini-4-hydrogen","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	`data: {"id":"chatcmpl_1794688838638417321_17","object":"chat.completion.chunk","model":"gemini-4-hydrogen","choices":[],"usage":{"prompt_tokens":2048,"completion_tokens":0,"total_tokens":2048,"prompt_tokens_details":{"cached_tokens":61004}}}`,
	`data: [DONE]`)

var chatFromB = sse(`data: {"id":"c2","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant"}}]}`,
	`data: {"id":"c2","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"from b"}}]}`,
	`data: {"id":"c2","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`,
	`data: [DONE]`)

// threeGroup saves group/g of a, b and c, each a scripted Chat provider
// answering with its own replies.
func threeGroup(t *testing.T, a, b, c *scripted) {
	t.Helper()
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	scriptedOn(t, "c", provider.Chat, c)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m", "c/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
}

// A group member's 200 stream that ends with finish_reason "stop" having
// said nothing at all — no text, no reasoning, no call — is no answer
// (#6712): the held stream fails before anything of it reaches the agent,
// the group's next member answers, and nobody rests. So in each protocol
// an agent speaks, the reply relayed as it came (Chat) or translated.
func TestEmptyStopFailsOverToTheNextMember(t *testing.T) {
	for _, x := range []struct {
		name, path, body string
	}{
		{"chat", "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"messages", "/v1/messages", `{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"responses", "/v1/responses", `{"model":"group/g","stream":true,"input":"hi"}`},
		{"gemini", "/v1beta/models/group/g:streamGenerateContent?alt=sse", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", emptyStop}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			c := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			threeGroup(t, a, b, c)
			s := New()
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", x.path, strings.NewReader(x.body)))
			code, body := rec.Code, rec.Body.String()
			if code != 200 || !strings.Contains(body, "from b") || strings.Contains(body, "chatcmpl_1794688838638417321_17") {
				t.Fatalf("%d %s %+v", code, body, lastRoute(s))
			}
			if b.n != 1 || c.n != 0 {
				t.Fatalf("a asked %d, b asked %d, c asked %d", a.n, b.n, c.n)
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Status != 502 || r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil ||
				!strings.Contains(r.Tries[0].Error, emptyReply) {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// The same reply given whole, to an agent that didn't ask for a stream,
// goes to the next member too.
func TestEmptyWholeReplyFailsOverToTheNextMember(t *testing.T) {
	fresh(t)
	empty := `{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":""},"finish_reason":"stop"}],"usage":{"prompt_tokens":2048,"completion_tokens":0,"total_tokens":2048}}`
	a := &scripted{replies: []reply{{200, "", empty}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	c := &scripted{replies: []reply{{200, "", chatOK}}}
	threeGroup(t, a, b, c)
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || b.n != 1 || c.n != 0 {
		t.Fatalf("%d %s (a %d, b %d, c %d)", code, body, a.n, b.n, c.n)
	}
	r := lastRoute(s)
	if len(r.Tries) != 2 || r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil || !strings.Contains(r.Tries[0].Error, emptyReply) {
		t.Fatalf("tries: %+v", r.Tries)
	}
}

// A reply meant to be empty doesn't go round for ever: every member is
// asked once, and the last one's empty reply is the agent's, a 200 as it
// came. A model asked alone, outside a group, answers empty as before.
func TestEmptyStopEndsAtTheLastMember(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", emptyStop}}}
	b := &scripted{replies: []reply{{200, "text/event-stream", emptyStop}}}
	c := &scripted{replies: []reply{{200, "text/event-stream", emptyStop}}}
	threeGroup(t, a, b, c)
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, `"finish_reason":"stop"`) || strings.Contains(body, emptyReply) {
		t.Fatalf("%d %s", code, body)
	}
	if a.n != 1 || b.n != 1 || c.n != 1 {
		t.Fatalf("a asked %d, b asked %d, c asked %d", a.n, b.n, c.n)
	}

	fresh(t)
	a = &scripted{replies: []reply{{200, "text/event-stream", emptyStop}}}
	scriptedOn(t, "a", provider.Chat, a)
	code, body = postAs(t, New(), "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, `"finish_reason":"stop"`) || a.n != 1 {
		t.Fatalf("alone: %d %s (asked %d)", code, body, a.n)
	}
}

// longcatThought is #7446's turn as catpaw/longcat-2.5 sent it through a
// routing group (paom-x): its role chunk, reasoning whose last line says
// a tool call is next — paom-x's own three lines — then finish_reason
// "stop" with no text and no call, and usage that counted the reasoning.
// The chunks are as ggbdpq wrote them down from it.
var longcatThought = sse(
	`data: {"choices":[{"index":0,"delta":{"content":"","role":"assistant"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{"reasoning_content":"Let me output tool calls. Let me start with reads."}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{"reasoning_content":"Let me read core.py's APP_VERSION line quickly via grep."}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{"reasoning_content":"让我做。"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[],"created":1763600000,"id":"c1","usage":{"completion_tokens":811,"prompt_tokens":50000,"total_tokens":50811},"model":"longcat-2.5"}`,
	`data: [DONE]`)

// longcatThoughtStopped is the same turn with its last reasoning and its
// stop in one chunk, as a relay that folds them together sends it.
var longcatThoughtStopped = sse(
	`data: {"choices":[{"index":0,"delta":{"content":"","role":"assistant"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{"reasoning_content":"Let me output tool calls. Let me start with reads."}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{"reasoning_content":"让我做。"},"finish_reason":"stop"}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[],"created":1763600000,"id":"c1","usage":{"completion_tokens":811,"prompt_tokens":50000,"total_tokens":50811},"model":"longcat-2.5"}`,
	`data: [DONE]`)

// thoughtGroup is threeGroup with each member serving model.
func thoughtGroup(t *testing.T, model string, a, b, c *scripted) {
	t.Helper()
	for id, s := range map[string]*scripted{"a": a, "b": b, "c": c} {
		up := httptest.NewServer(s)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: []string{model}, Chat: up.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/" + model, "b/" + model, "c/" + model}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
}

// A member's reply that only reasoned and then stopped said nothing an
// agent shows or acts on — thinking is not said (#2972) — so it is an
// empty reply (#7446): paom-x's longcat-2.5 in a group spent seven of
// fifteen turns so, each a 200 with no text and no call, and the agent
// stalled with the group's other members never asked. The group's next
// member answers now, as for a reply with nothing at all (#6712), and
// nobody rests. Reasoning shown as it comes (longcat's, GLM's) stays
// with the agent and the next member's answer follows it in the same
// stream (refusalHandover); reasoning held (DeepSeek's while it isn't
// trusted, holdsThinking) never reaches it. A relayed Chat stream holds
// the read its stop is in (passthrough's holdTail), and here the whole
// reply is one read, so whether a's reasoning shows is not asked of it.
// So in each protocol an agent speaks, relayed or translated, and with
// the stop in a chunk of its own or in the reasoning's.
func TestReasonedThenStoppedGoesToTheNextMember(t *testing.T) {
	for _, x := range []struct {
		name, model, reply, path, body string
		shown                          int // 1 shown, 0 not, -1 either
	}{
		{"chat", "m", longcatThought, "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`, -1},
		{"chat/one-chunk", "m", longcatThoughtStopped, "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`, -1},
		{"messages", "m", longcatThought, "/v1/messages", `{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, 1},
		{"messages/one-chunk", "m", longcatThoughtStopped, "/v1/messages", `{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, 1},
		{"responses", "m", longcatThought, "/v1/responses", `{"model":"group/g","stream":true,"input":"hi"}`, 1},
		{"chat/held", "deepseek-v4.1-flash", longcatThought, "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`, -1},
		{"messages/held", "deepseek-v4.1-flash", longcatThought, "/v1/messages", `{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, 0},
		// no usage frame: not chatThoughtEmpty's (7a2d0b6879), the hold's
		{"chat/uncounted", "m", longcatThoughtUncounted, "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`, -1},
		{"messages/uncounted", "m", longcatThoughtUncounted, "/v1/messages", `{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, 1},
		{"responses/uncounted", "m", longcatThoughtUncounted, "/v1/responses", `{"model":"group/g","stream":true,"input":"hi"}`, 1},
		{"chat/held/uncounted", "deepseek-v4.1-flash", longcatThoughtUncounted, "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`, -1},
		{"messages/held/uncounted", "deepseek-v4.1-flash", longcatThoughtUncounted, "/v1/messages", `{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, 0},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", x.reply}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			c := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			thoughtGroup(t, x.model, a, b, c)
			s := New()
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", x.path, strings.NewReader(x.body)))
			code, body := rec.Code, rec.Body.String()
			shown := strings.Contains(body, "让我做")
			if code != 200 || !strings.Contains(body, "from b") || strings.Contains(body, "an empty reply") ||
				x.shown == 1 && !shown || x.shown == 0 && shown {
				t.Fatalf("%d %s %+v", code, body, lastRoute(s))
			}
			// a's end went to nobody: the agent's stream ends once, at b's
			for _, end := range []string{`"finish_reason":"stop"`, `data: [DONE]`, `"stop_reason":"end_turn"`, `event: message_stop`, `event: response.completed`} {
				if n := strings.Count(body, end); n > 1 {
					t.Fatalf("%s %d times: %s", end, n, body)
				}
			}
			// a's numbers as a JSON value: the reply's own ids are random
			// hex, which spell "811" now and then (rs_…03811…)
			if strings.Contains(body, ":811") || strings.Contains(body, ":50811") || strings.Contains(body, ":50000") {
				t.Fatalf("a's usage reached the agent: %s", body)
			}
			if b.n != 1 || c.n != 0 {
				t.Fatalf("a asked %d, b asked %d, c asked %d", a.n, b.n, c.n)
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Status != 502 || r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil ||
				!strings.Contains(r.Tries[0].Error, emptyReply) || r.Tries[1].Status != 200 {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// A Messages or Responses upstream's turn that only reasoned and then
// ended (takomitkm's zcode turns counted 279 to 401 output tokens) is no
// answer either.
func TestReasonedThenEndedFromEachUpstreamFailsOver(t *testing.T) {
	for _, x := range []struct {
		name  string
		proto provider.Protocol
		body  string
	}{
		{"messages", provider.Anthropic, sse(
			"event: message_start\ndata: "+`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":50000,"output_tokens":0}}}`,
			"event: content_block_start\ndata: "+`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me read core.py's APP_VERSION line quickly via grep."}}`,
			"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
			"event: content_block_stop\ndata: "+`{"type":"content_block_stop","index":0}`,
			"event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":279}}`,
			"event: message_stop\ndata: "+`{"type":"message_stop"}`)},
		{"responses", provider.Responses, sse(
			"event: response.created\ndata: "+`{"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`,
			"event: response.output_item.added\ndata: "+`{"type":"response.output_item.added","output_index":0,"item":{"id":"rs","type":"reasoning","summary":[]}}`,
			"event: response.reasoning_summary_text.delta\ndata: "+`{"type":"response.reasoning_summary_text.delta","item_id":"rs","output_index":0,"summary_index":0,"delta":"让我做。"}`,
			"event: response.output_item.done\ndata: "+`{"type":"response.output_item.done","output_index":0,"item":{"id":"rs","type":"reasoning","summary":[{"type":"summary_text","text":"让我做。"}]}}`,
			"event: response.completed\ndata: "+`{"type":"response.completed","response":{"id":"r","status":"completed","output":[{"id":"rs","type":"reasoning","summary":[{"type":"summary_text","text":"让我做。"}]}],"usage":{"input_tokens":50000,"output_tokens":401,"total_tokens":50401}}}`)},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", x.body}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			scriptedOn(t, "a", x.proto, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 1 || strings.Count(body, `"finish_reason":"stop"`) != 1 {
				t.Fatalf("%d %s (a %d, b %d) %+v", code, body, a.n, b.n, lastRoute(s).Tries)
			}
			if r := lastRoute(s); r.Tries[0].Rest != nil || !strings.Contains(r.Tries[0].Error, emptyReply) {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// The same turn given whole, to an agent that didn't ask for a stream,
// goes to the next member too, relayed or translated.
func TestReasonedWholeReplyFailsOverToTheNextMember(t *testing.T) {
	thought := `{"id":"c1","object":"chat.completion","created":1763600000,"model":"longcat-2.5","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":"Let me output tool calls. Let me start with reads."},"finish_reason":"stop"}],"usage":{"prompt_tokens":50000,"completion_tokens":811,"total_tokens":50811}}`
	for _, x := range []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/messages", `{"model":"group/g","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/responses", `{"model":"group/g","input":"hi"}`},
	} {
		t.Run(x.path, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "", thought}}}
			b := &scripted{replies: []reply{{200, "", chatOK}}}
			c := &scripted{replies: []reply{{200, "", chatOK}}}
			threeGroup(t, a, b, c)
			s := New()
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", x.path, strings.NewReader(x.body)))
			code, body := rec.Code, rec.Body.String()
			if code != 200 || !strings.Contains(body, "hello") || strings.Contains(body, "Let me output") || b.n != 1 || c.n != 0 {
				t.Fatalf("%d %s (a %d, b %d, c %d)", code, body, a.n, b.n, c.n)
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil || !strings.Contains(r.Tries[0].Error, emptyReply) {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// longcatThoughtUncounted is longcatThought with no usage frame.
var longcatThoughtUncounted = sse(
	`data: {"choices":[{"index":0,"delta":{"content":"","role":"assistant"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{"reasoning_content":"让我做。"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
	`data: [DONE]`)

// A reply that reasoned and then ended without a word is still the
// agent's where an empty reply is (TestEmptyStopEndsAtTheLastMember): at
// the group's last member, each member asked once, and asked of one
// model alone. A relayed Chat one that counted its usage is the empty
// reply's error there instead (7a2d0b6879, chatThoughtEmpty). One that
// reasoned and then answered is the answer.
func TestReasonedThenStoppedEndsAtTheLastMember(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", longcatThoughtUncounted}}}
	b := &scripted{replies: []reply{{200, "text/event-stream", longcatThoughtUncounted}}}
	c := &scripted{replies: []reply{{200, "text/event-stream", longcatThoughtUncounted}}}
	threeGroup(t, a, b, c)
	code, body := postAs(t, New(), "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || strings.Count(body, `"finish_reason":"stop"`) != 1 || !strings.Contains(body, "让我做") || strings.Contains(body, emptyReply) {
		t.Fatalf("%d %s", code, body)
	}
	if a.n != 1 || b.n != 1 || c.n != 1 {
		t.Fatalf("a asked %d, b asked %d, c asked %d", a.n, b.n, c.n)
	}

	fresh(t)
	a = &scripted{replies: []reply{{200, "text/event-stream", longcatThought}}}
	b = &scripted{replies: []reply{{200, "text/event-stream", longcatThought}}}
	c = &scripted{replies: []reply{{200, "text/event-stream", longcatThought}}}
	threeGroup(t, a, b, c)
	code, body = postAs(t, New(), "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "C: "+emptyReply) || strings.Contains(body, `"finish_reason":"stop"`) {
		t.Fatalf("counted: %d %s", code, body)
	}
	if a.n != 1 || b.n != 1 || c.n < 1 {
		t.Fatalf("counted: a asked %d, b asked %d, c asked %d", a.n, b.n, c.n)
	}

	fresh(t)
	a = &scripted{replies: []reply{{200, "text/event-stream", longcatThoughtUncounted}}}
	scriptedOn(t, "a", provider.Chat, a)
	code, body = postAs(t, New(), "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, `"finish_reason":"stop"`) || !strings.Contains(body, "让我做") || a.n != 1 {
		t.Fatalf("alone: %d %s (asked %d)", code, body, a.n)
	}

	fresh(t)
	answered := sse(
		`data: {"choices":[{"index":0,"delta":{"content":"","role":"assistant"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
		`data: {"choices":[{"index":0,"delta":{"reasoning_content":"让我做。"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
		`data: {"choices":[{"index":0,"delta":{"content":"done from a"}}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"created":1763600000,"id":"c1","model":"longcat-2.5"}`,
		`data: [DONE]`)
	a = &scripted{replies: []reply{{200, "text/event-stream", answered}}}
	b = &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	c = &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	threeGroup(t, a, b, c)
	code, body = postAs(t, New(), "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "done from a") || !strings.Contains(body, "让我做") || b.n != 0 {
		t.Fatalf("answered: %d %s (b asked %d)", code, body, b.n)
	}
}

// streamEvent tells a reply's end with nothing in its event apart, in
// each protocol, from one that ends a reply with something in it or for
// a reason of its own.
func TestStreamEventEmptyEnd(t *testing.T) {
	for _, x := range []struct {
		ev   string
		kind int
	}{
		{`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, eventEmptyEnd},
		{`data: {"choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":"stop"}]}`, eventEmptyEnd},
		{`data: {"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`, eventContent},
		{`data: {"choices":[{"index":0,"delta":{"reasoning_content":"hm"},"finish_reason":"stop"}]}`, eventEmptyEnd},
		{`data: {"choices":[{"index":0,"delta":{"reasoning_content":"hm"},"finish_reason":"length"}]}`, eventContent},
		{`data: {"choices":[{"index":0,"delta":{"reasoning_content":"hm"}}]}`, eventThinking},
		{`data: {"choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`, eventContent},
		{`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}`, eventEmptyEnd},
		{`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`, eventContent},
		{`event: response.completed` + "\n" + `data: {"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":0}}}`, eventEmptyEnd},
		{`event: response.completed` + "\n" + `data: {"type":"response.completed","response":{"status":"incomplete","output":[]}}`, eventContent},
		{"event: response.output_item.done\ndata: " + `{"type":"response.output_item.done","item":{"type":"compaction","encrypted_content":"s"}}`, eventCompacted},
		{"event: response.output_item.done\ndata: " + `{"type":"response.output_item.done","item":{"type":"compaction","encrypted_content":""}}`, eventLead},
		{"event: response.output_item.added\ndata: " + `{"type":"response.output_item.added","item":{"type":"compaction","encrypted_content":"s"}}`, eventLead},
		{"event: response.output_item.done\ndata: " + `{"type":"response.output_item.done","item":{"type":"reasoning","summary":[],"encrypted_content":"s"}}`, eventThinking},
		{"event: response.completed\ndata: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"compaction","encrypted_content":"s"}]}}`, eventContent},
		{`data: {"candidates":[{"content":{"role":"model","parts":[{"text":""}]},"finishReason":"STOP"}]}`, eventEmptyEnd},
		{`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}]}`, eventContent},
		{`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hm","thought":true}]},"finishReason":"STOP"}]}`, eventEmptyEnd},
		{`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hm","thought":true},{"text":"hi"}]},"finishReason":"STOP"}]}`, eventContent},
		{`data: {"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"MAX_TOKENS"}]}`, eventContent},
	} {
		if k, _, _ := streamEvent([]byte(x.ev)); k != x.kind {
			t.Errorf("streamEvent(%s) = %d, want %d", x.ev, k, x.kind)
		}
	}
}

// readWhole tells a whole reply with nothing in it apart from one with
// something, or one cut at its length, in each protocol.
func TestReadWholeEmpty(t *testing.T) {
	for _, x := range []struct {
		body  string
		empty bool
	}{
		{`{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"stop"}]}`, true},
		{`{"choices":[{"message":{"role":"assistant","content":null},"finish_reason":"stop"}]}`, true},
		{`{"choices":[{"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`, false},
		{`{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"t"}]},"finish_reason":"tool_calls"}]}`, false},
		{`{"choices":[{"message":{"role":"assistant","content":"","reasoning_content":"hm"},"finish_reason":"stop"}]}`, true},
		{`{"choices":[{"message":{"role":"assistant","content":null,"reasoning":"hm"},"finish_reason":"stop"}]}`, true},
		{`{"choices":[{"message":{"role":"assistant","content":"hi","reasoning_content":"hm"},"finish_reason":"stop"}]}`, false},
		{`{"choices":[{"message":{"role":"assistant","content":"","reasoning_content":"hm"},"finish_reason":"length"}]}`, false},
		{`{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}]}`, false},
		{`{"type":"message","content":[],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":0}}`, true},
		{`{"type":"message","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn"}`, false},
		{`{"type":"message","content":[{"type":"thinking","thinking":"hm","signature":"s"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":279}}`, true},
		{`{"type":"message","content":[{"type":"thinking","thinking":"hm"},{"type":"tool_use","id":"t","name":"Read","input":{}}],"stop_reason":"tool_use"}`, false},
		{`{"type":"message","content":[],"stop_reason":"max_tokens"}`, false},
		{`{"status":"completed","output":[]}`, true},
		{`{"status":"completed","output":[{"type":"compaction","encrypted_content":"s"}]}`, false},
		{`{"status":"completed","output":[{"type":"compaction","encrypted_content":""}]}`, true},
		{`{"status":"completed","output":[{"type":"reasoning","summary":[],"encrypted_content":"s"}]}`, true},
		{`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hi"}]}]}`, false},
		{`{"status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"hm"}]}]}`, true},
		{`{"status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"hm"}]},{"type":"function_call","name":"f","arguments":"{}"}]}`, false},
		{`{"candidates":[{"content":{"parts":[{"text":""}]},"finishReason":"STOP"}]}`, true},
		{`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"f"}}]},"finishReason":"STOP"}]}`, false},
		{`{"candidates":[{"content":{"parts":[{"text":"hm","thought":true}]},"finishReason":"STOP"}]}`, true},
		{`{"candidates":[{"content":{"parts":[{"text":"hm","thought":true},{"text":"hi"}]},"finishReason":"STOP"}]}`, false},
		{`{"error":{"message":"boom"}}`, false},
	} {
		if _, _, empty := readWhole([]byte(x.body)); empty != x.empty {
			t.Errorf("readWhole(%s) empty = %v, want %v", x.body, empty, x.empty)
		}
	}
}

// A Messages or Responses upstream that ends its turn with nothing in it,
// though it counted the prompt's tokens, is no answer either: the
// group's next member gives the agent its reply.
func TestEmptyEndFromEachUpstreamFailsOver(t *testing.T) {
	for _, x := range []struct {
		name  string
		proto provider.Protocol
		body  string
	}{
		{"messages", provider.Anthropic, sse(
			"event: message_start\ndata: "+`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":2048,"output_tokens":0}}}`,
			"event: ping\ndata: "+`{"type":"ping"}`,
			"event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}`,
			"event: message_stop\ndata: "+`{"type":"message_stop"}`)},
		{"responses", provider.Responses, sse(
			"event: response.created\ndata: "+`{"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`,
			"event: response.completed\ndata: "+`{"type":"response.completed","response":{"id":"r","status":"completed","output":[],"usage":{"input_tokens":2048,"output_tokens":0,"total_tokens":2048}}}`)},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", x.body}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			scriptedOn(t, "a", x.proto, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 1 {
				t.Fatalf("%d %s (a %d, b %d) %+v", code, body, a.n, b.n, lastRoute(s).Tries)
			}
			if r := lastRoute(s); r.Tries[0].Rest != nil || !strings.Contains(r.Tries[0].Error, emptyReply) {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}
