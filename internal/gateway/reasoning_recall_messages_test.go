package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// kimiThinkingBack is the refusal kimiMessagesLoop answers a tool turn
// with no thinking with: thinkingBackRefusal's words without the
// backticks, as Kimi words it (thinking_back.go). Not captured from
// api.kimi.com: this test makes no real call.
const kimiThinkingBack = `{"type":"error","error":{"type":"invalid_request_error","message":"The content[].thinking in the thinking mode must be passed back to the API."}}`

// kimiMessagesLoop plays Kimi Code's Messages API (api.kimi.com/coding)
// for K3.1 Pro and K3.1 Pro Highspeed on a tool loop, in thinking mode: an
// assistant turn with a tool_use and no thinking block, or a reply to tool
// results without one, is refused (kimiThinkingBack); every other request
// is answered as a thinking model answers mid-loop, a thinking block
// (signed) and then a tool_use with a new id, streamed or whole, as asked.
// The ids count up as Kimi's Chat API's do (functions.Read:0, :1, ...),
// so two conversations make the same ones.
type kimiMessagesLoop struct {
	mu  sync.Mutex
	got [][]byte
	n   int
}

// kimiLoopThought is what K3.1 thinks before its call at step n.
func kimiLoopThought(n int) string {
	return fmt.Sprintf("Step %d. The user wants the login bug found. The handler is in main.go; read the file before saying anything about it.", n)
}

// plainMessagesStream is a Messages reply of text alone.
var plainMessagesStream = sse(
	"event: message_start\ndata: "+`{"type":"message_start","message":{"id":"msg_p","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":9,"output_tokens":1}}}`,
	"event: content_block_start\ndata: "+`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
	"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Found it."}}`,
	"event: content_block_stop\ndata: "+`{"type":"content_block_stop","index":0}`,
	"event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":3}}`,
	"event: message_stop\ndata: "+`{"type":"message_stop"}`)

func kimiSig(n int) string { return fmt.Sprintf("kimi-sig-%d-Eu8xQ2", n) }

func (u *kimiMessagesLoop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.got = append(u.got, body)
	u.mu.Unlock()
	if code, _ := deepseekRefuseAnthropic(body); code == 400 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, kimiThinkingBack)
		return
	}
	u.mu.Lock()
	n := u.n
	u.n++
	u.mu.Unlock()
	model := gjson.GetBytes(body, "model").String()
	id := fmt.Sprintf("functions.Read:%d", n)
	think, sig := kimiLoopThought(n), kimiSig(n)
	path := fmt.Sprintf("/repo/step%d.go", n)
	if !gjson.GetBytes(body, "stream").Bool() {
		w.Header().Set("Content-Type", "application/json")
		th, _ := json.Marshal(think)
		io.WriteString(w, `{"id":"msg_`+fmt.Sprint(n)+`","type":"message","role":"assistant","model":"`+model+`","content":[`+
			`{"type":"thinking","thinking":`+string(th)+`,"signature":"`+sig+`"},`+
			`{"type":"tool_use","id":"`+id+`","name":"Read","input":{"file_path":"`+path+`"}}],`+
			`"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":812,"output_tokens":64}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	half := len(think) / 2
	a, _ := json.Marshal(think[:half])
	b, _ := json.Marshal(think[half:])
	io.WriteString(w, sse(
		"event: message_start\ndata: "+`{"type":"message_start","message":{"id":"msg_`+fmt.Sprint(n)+`","type":"message","role":"assistant","model":"`+model+`","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":812,"output_tokens":1}}}`,
		"event: content_block_start\ndata: "+`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":`+string(a)+`}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":`+string(b)+`}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"`+sig+`"}}`,
		"event: content_block_stop\ndata: "+`{"type":"content_block_stop","index":0}`,
		"event: content_block_start\ndata: "+`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"`+id+`","name":"Read","input":{}}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":""}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"file_path\": "}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"`+path+`\"}"}}`,
		"event: content_block_stop\ndata: "+`{"type":"content_block_stop","index":1}`,
		"event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":64}}`,
		"event: message_stop\ndata: "+`{"type":"message_stop"}`))
}

func (u *kimiMessagesLoop) last() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.got[len(u.got)-1]
}

func (u *kimiMessagesLoop) asked() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.got)
}

// messagesClient posts a Messages request as a client that keeps no
// thinking block of a reply (it sends each tool turn back as its text
// and tool_use alone), on the key it is given.
func messagesClient(t *testing.T, srv *Server, key, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", "2023-06-01")
	srv.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// kimiTurn is one step of the loop as the client keeps it: the call the
// reply made (its id and input), without the reply's thinking.
type kimiTurn struct{ id, path string }

// kimiHistory is the loop's next request: the user's ask, then each step's
// tool_use and its tool_result.
func kimiHistory(model string, stream bool, turns []kimiTurn) string {
	var m strings.Builder
	m.WriteString(`{"role":"user","content":"where is the login bug?"}`)
	for _, c := range turns {
		fmt.Fprintf(&m, `,{"role":"assistant","content":[{"type":"text","text":"Reading %s."},{"type":"tool_use","id":%q,"name":"Read","input":{"file_path":%q}}]}`, c.path, c.id, c.path)
		fmt.Fprintf(&m, `,{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"package main"}]}`, c.id)
	}
	return fmt.Sprintf(`{"model":%q,"max_tokens":32000,"stream":%t,"thinking":{"type":"enabled","budget_tokens":16000},
		"system":[{"type":"text","text":"You are a coding agent."}],
		"tools":[{"name":"Read","description":"Read a file","input_schema":{"type":"object","properties":{"file_path":{"type":"string"}},"required":["file_path"]}}],
		"messages":[%s]}`, model, stream, m.String())
}

// replyCall is the id and input path of the call a Messages reply,
// streamed or whole, made.
func replyCall(t *testing.T, reply string) kimiTurn {
	t.Helper()
	i := strings.Index(reply, `"id":"functions.Read:`)
	j := strings.Index(reply, `/repo/step`)
	if i < 0 || j < 0 {
		t.Fatalf("no call in %s", reply)
	}
	id := reply[i+len(`"id":"`):]
	path := reply[j:]
	return kimiTurn{id[:strings.IndexByte(id, '"')], path[:strings.Index(path, ".go")+3]}
}

// sentThinkingOf is the assistant message with the call id's thinking blocks,
// as sent: their raw bytes, and the message's own.
func sentThinkingOf(t *testing.T, body []byte, id string) (blocks []string, msg string) {
	t.Helper()
	for _, raw := range sentAnthropicMessages(t, body) {
		m := gjson.ParseBytes(raw)
		if m.Get("role").String() != "assistant" || !m.Get(`content.#(id=="`+id+`")`).Exists() {
			continue
		}
		for _, b := range m.Get("content").Array() {
			if b.Get("type").String() == "thinking" {
				blocks = append(blocks, b.Raw)
			}
		}
		return blocks, string(raw)
	}
	t.Fatalf("no assistant message with %s in %s", id, body)
	return nil, ""
}

// #9211 (LoneFireBlossom): Kimi Code's K3.1 Pro on the Messages path, a
// client that sends its tool turns back without their thinking. Kimi
// asks for it back; magpie learns that and fills a blank. Now the thinking
// Kimi gave with each call goes back with it, signed as Kimi signed it,
// the same bytes on every later request (the prompt cache's prefix), and
// on Highspeed when the conversation moves there. A turn magpie never saw
// the thinking of still goes with the blank.
func TestKimiMessagesToolLoopGetsItsThinkingBack(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{})
			up := &kimiMessagesLoop{}
			us := httptest.NewServer(up)
			defer us.Close()
			if err := provider.Save(provider.Provider{ID: "kimi", Name: "Kimi Code", Key: "k", Anthropic: us.URL + "/coding",
				Models: []string{"k3.1-pro", "k3.1-pro-highspeed"}}); err != nil {
				t.Fatal(err)
			}
			srv := New()
			key := TokenFor("claude")
			ask := func(model string, turns []kimiTurn) kimiTurn {
				t.Helper()
				code, reply := messagesClient(t, srv, key, kimiHistory(model, stream, turns))
				if code != 200 {
					t.Fatalf("%s after %d turns: %d %s", model, len(turns), code, reply)
				}
				if !stream && !strings.Contains(reply, kimiLoopThought(up.n - 1)[:20]) {
					t.Fatalf("the reply lost its thinking: %s", reply)
				}
				return replyCall(t, reply)
			}

			// step 0: nothing asked of the class yet
			c0 := ask("kimi/k3.1-pro", nil)
			// step 1: refused for the blank turn, learned, asked again
			// with the blank (nothing was remembered of step 0)
			before := up.asked()
			c1 := ask("kimi/k3.1-pro", []kimiTurn{c0})
			if up.asked()-before != 2 {
				t.Fatalf("step 1 asked %d times, want the refusal and once more", up.asked()-before)
			}
			if th, _ := sentThinkingOf(t, up.last(), c0.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != noReasoning {
				t.Fatalf("step 0's turn, never seen with thinking, went with %v, want the blank", th)
			}

			// step 2: step 1's thinking goes back on its call, signed
			before = up.asked()
			c2 := ask("kimi/k3.1-pro", []kimiTurn{c0, c1})
			if up.asked()-before != 1 {
				t.Fatalf("step 2 asked %d times, want once", up.asked()-before)
			}
			step2 := up.last()
			th, msg1 := sentThinkingOf(t, step2, c1.id)
			if len(th) != 1 || gjson.Get(th[0], "thinking").String() != kimiLoopThought(1) || gjson.Get(th[0], "signature").String() != kimiSig(1) {
				t.Fatalf("step 1's turn went with %v, want Kimi's own thinking and signature", th)
			}
			if gjson.Get(msg1, "content.0.type").String() != "thinking" {
				t.Errorf("the thinking isn't first in its turn: %s", msg1)
			}
			if th, _ := sentThinkingOf(t, step2, c0.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != noReasoning {
				t.Errorf("step 0's turn went with %v, want the blank still", th)
			}

			// step 3, on Highspeed (learned again for it): the turns go
			// as they went at step 2, byte for byte
			c3 := ask("kimi/k3.1-pro-highspeed", []kimiTurn{c0, c1, c2})
			step3 := up.last()
			if gjson.GetBytes(step3, "model").String() != "k3.1-pro-highspeed" {
				t.Fatalf("step 3 went to %s", gjson.GetBytes(step3, "model"))
			}
			was, now := sentAnthropicMessages(t, step2), sentAnthropicMessages(t, step3)
			for i := range was {
				if string(was[i]) != string(now[i]) {
					t.Errorf("message %d changed between steps:\n%s\n%s", i, was[i], now[i])
				}
			}
			if th, _ := sentThinkingOf(t, step3, c2.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != kimiLoopThought(2) {
				t.Errorf("step 2's turn went with %v on Highspeed, want its thinking", th)
			}

			// step 4: and again, now learned for Highspeed too
			before = up.asked()
			ask("kimi/k3.1-pro-highspeed", []kimiTurn{c0, c1, c2, c3})
			if up.asked()-before != 1 {
				t.Errorf("step 4 asked %d times, want once", up.asked()-before)
			}
			was, now = sentAnthropicMessages(t, step3), sentAnthropicMessages(t, up.last())
			for i := range was {
				if string(was[i]) != string(now[i]) {
					t.Errorf("message %d changed between steps 3 and 4:\n%s\n%s", i, was[i], now[i])
				}
			}

			// another agent's key sending the same turns is given none of it
			before = up.asked()
			if code, reply := messagesClient(t, srv, TokenFor("opencode"), kimiHistory("kimi/k3.1-pro", stream, []kimiTurn{c0, c1})); code != 200 {
				t.Fatalf("another agent: %d %s", code, reply)
			}
			if th, _ := sentThinkingOf(t, up.last(), c1.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != noReasoning {
				t.Errorf("another agent was given %v", th)
			}

			// another conversation whose call has the same id (Kimi's ids
			// count up) and another input is given the blank, not this
			// one's thinking
			other := kimiTurn{c1.id, "/repo/other.go"}
			messagesClient(t, srv, key, kimiHistory("kimi/k3.1-pro", stream, []kimiTurn{c0, other}))
			if th, _ := sentThinkingOf(t, up.last(), c1.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != noReasoning {
				t.Errorf("a call of another input under the id was given %v", th)
			}

			// a turn that kept its own thinking goes as it came
			own := strings.Replace(kimiHistory("kimi/k3.1-pro", stream, []kimiTurn{c0, c1}),
				`{"type":"text","text":"Reading `+c1.path,
				`{"type":"thinking","thinking":"my own","signature":"s1"},{"type":"text","text":"Reading `+c1.path, 1)
			messagesClient(t, srv, key, own)
			if th, _ := sentThinkingOf(t, up.last(), c1.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != "my own" {
				t.Errorf("a turn's own thinking went as %v", th)
			}
		})
	}
}

// What another vendor is sent doesn't change: the same turns, with
// Kimi's thinking remembered for them, to a Messages provider that never
// asked for thinking back go with no thinking block, byte for byte as
// before; and to a Claude model (here behind a relay that asked, as in
// TestThinkingBackLearnedBehindAnotherName) with the blank alone, never
// another vendor's thinking.
func TestRecalledThinkingStaysInItsClass(t *testing.T) {
	setup(t, provider.Anthropic, &fake{})
	up := &kimiMessagesLoop{}
	us := httptest.NewServer(up)
	defer us.Close()
	glm := &fake{t: t, reply: plainMessagesStream}
	gs := httptest.NewServer(glm)
	defer gs.Close()
	relay := &fake{t: t, reply: plainMessagesStream, refuse: func(b []byte) (int, string) {
		if code, _ := deepseekRefuseAnthropic(b); code == 400 {
			return 400, kimiThinkingBack
		}
		return 0, ""
	}}
	rs := httptest.NewServer(relay)
	defer rs.Close()
	for _, p := range []provider.Provider{
		{ID: "kimi", Name: "Kimi Code", Key: "k", Anthropic: us.URL + "/coding", Models: []string{"k3.1-pro"}},
		{ID: "glm", Name: "GLM", Key: "k", Anthropic: gs.URL, Models: []string{"glm-5.2"}},
		{ID: "relay", Name: "My Claude", Key: "k", Anthropic: rs.URL, Models: []string{"claude-sonnet-4-6"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	srv := New()
	key := TokenFor("claude")
	_, reply := messagesClient(t, srv, key, kimiHistory("kimi/k3.1-pro", true, nil))
	c0 := replyCall(t, reply)
	_, reply = messagesClient(t, srv, key, kimiHistory("kimi/k3.1-pro", true, []kimiTurn{c0}))
	c1 := replyCall(t, reply)
	// remembered: Kimi is given it back
	messagesClient(t, srv, key, kimiHistory("kimi/k3.1-pro", true, []kimiTurn{c0, c1}))
	if th, _ := sentThinkingOf(t, up.last(), c1.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != kimiLoopThought(1) {
		t.Fatalf("Kimi wasn't given its thinking back: %v", th)
	}

	plain := kimiHistory("glm/glm-5.2", true, []kimiTurn{c0, c1})
	if code, reply := messagesClient(t, srv, key, plain); code != 200 {
		t.Fatalf("glm: %d %s", code, reply)
	}
	if th, _ := sentThinkingOf(t, glm.got, c1.id); len(th) != 0 || strings.Contains(string(glm.got), "kimi-sig") {
		t.Errorf("a vendor that never asked was given thinking: %s", glm.got)
	}
	want := sentAnthropicMessages(t, []byte(plain))
	got := sentAnthropicMessages(t, glm.got)
	for i := range want {
		var a, b any
		json.Unmarshal(want[i], &a)
		json.Unmarshal(got[i], &b)
		wa, _ := json.Marshal(a)
		wb, _ := json.Marshal(b)
		if string(wa) != string(wb) {
			t.Errorf("glm's message %d changed:\n%s\n%s", i, wa, wb)
		}
	}

	if code, reply := messagesClient(t, srv, key, kimiHistory("relay/claude-sonnet-4-6", true, []kimiTurn{c0, c1})); code != 200 {
		t.Fatalf("relay: %d %s", code, reply)
	}
	if th, _ := sentThinkingOf(t, relay.got, c1.id); len(th) != 1 || gjson.Get(th[0], "thinking").String() != noReasoning {
		t.Errorf("a Claude model was given %v, want the blank alone", th)
	}
	if strings.Contains(string(relay.got), "kimi-sig") {
		t.Errorf("a Claude model was given Kimi's signature: %s", relay.got)
	}
}

// recalledReasoning on the Messages path leaves a body it has nothing for
// as it came, and gives nothing to Anthropic's own API, even for a model
// it holds as asking.
func TestRecalledThinkingLeavesBodyAlone(t *testing.T) {
	setup(t, provider.Anthropic, &fake{})
	s := New()
	kimi := provider.Provider{ID: "kimi", Anthropic: "https://api.kimi.com/coding", Models: []string{"k3.1-pro"}}
	ant := provider.Provider{ID: "ant", Anthropic: "https://api.anthropic.com", Models: []string{"k3.1-pro"}}
	ctx := context.WithValue(context.Background(), recallScopeKey{}, "k/claude")
	body := []byte(kimiHistory("k3.1-pro", true, []kimiTurn{{"functions.Read:1", "/repo/step1.go"}}))
	same := func(name string, got []byte, body []byte) {
		t.Helper()
		if !sameBytes(got, body) {
			t.Errorf("%s: the body was rewritten: %s", name, got)
		}
	}
	s.markUnfit("kimi", thinkingBackNeeded("k3.1-pro"), provider.Anthropic)
	s.markUnfit("ant", thinkingBackNeeded("k3.1-pro"), provider.Anthropic)
	same("nothing remembered", s.recalledReasoning(ctx, kimi, provider.Anthropic, "k3.1-pro", body), body)
	s.recall.keep("k/claude", recallEntry{think: "Read it.", sig: "s", from: "kimi",
		calls: []recallCall{{"functions.Read:1", "Read"}}, ins: []string{callInput(json.RawMessage(`{"file_path":"/repo/step1.go"}`))}})
	same("no scope", s.recalledReasoning(context.Background(), kimi, provider.Anthropic, "k3.1-pro", body), body)
	same("Anthropic's API", s.recalledReasoning(ctx, ant, provider.Anthropic, "k3.1-pro", body), body)
	k3 := []byte(strings.Replace(string(body), "k3.1-pro", "k3", 1))
	same("a model that never asked", s.recalledReasoning(ctx, kimi, provider.Anthropic, "k3", k3), k3)
	got := s.recalledReasoning(ctx, kimi, provider.Anthropic, "k3.1-pro", body)
	th, _ := sentThinkingOf(t, got, "functions.Read:1")
	if len(th) != 1 || th[0] != `{"type":"thinking","thinking":"Read it.","signature":"s"}` {
		t.Errorf("remembered, given back as %v", th)
	}
	// to another provider of the class, unsigned
	other := kimi
	other.ID = "kimi2"
	s.markUnfit("kimi2", thinkingBackNeeded("k3.1-pro"), provider.Anthropic)
	if th, _ := sentThinkingOf(t, s.recalledReasoning(ctx, other, provider.Anthropic, "k3.1-pro", body), "functions.Read:1"); len(th) != 1 || th[0] != `{"type":"thinking","thinking":"Read it.","signature":""}` {
		t.Errorf("given to another provider as %v, want unsigned", th)
	}
}

// A Messages reply's signature counts toward what is kept, as its text
// does.
func TestRecalledThinkingBounds(t *testing.T) {
	rr := &reasoningRecall{}
	rr.keep("a", recallEntry{think: "t", sig: strings.Repeat("s", recallOne), calls: []recallCall{{"c", "f"}}})
	if rr.has("a") {
		t.Error("an entry over recallOne with its signature was kept")
	}
	rr.keep("a", recallEntry{think: "t", sig: "sig", calls: []recallCall{{"c", "f"}}})
	if rr.size != len("t")+len("sig")+len("c")+len("f")+recallCallCost {
		t.Errorf("size %d, want text, signature and call", rr.size)
	}
	if e, _ := rr.recall("a", "c", "f"); e != nil {
		rr.mu.Lock()
		rr.dropLocked(e)
		rr.mu.Unlock()
	}
	if rr.size != 0 {
		t.Errorf("size %d after the drop", rr.size)
	}
}
