package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// endlessStream serves an event stream that goes on to most bytes, and says how
// often it was asked and how much it sent.
func endlessStream(t *testing.T, head string, most int, piece func(int) string) (url string, asked, sent *atomic.Int64) {
	t.Helper()
	asked, sent = new(atomic.Int64), new(atomic.Int64)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, head)
		for i, n := 0, 0; n < most && r.Context().Err() == nil; i++ {
			k, err := io.WriteString(w, piece(i))
			if n += k; err != nil {
				return
			}
			sent.Add(int64(k))
		}
	}))
	t.Cleanup(func() { up.CloseClientConnections(); up.Close() })
	return up.URL, asked, sent
}

// endlessWords is i's piece of a text that repeats nothing the loop guard
// would end the reply for.
func endlessWords(i int) string {
	var b strings.Builder
	for j := range 200 {
		fmt.Fprintf(&b, "word%d of piece %d, ", j*7919%1000+i, i)
	}
	return b.String()
}

// keptLess makes the bounds small enough to reach in a test.
func keptLess(t *testing.T, words, all, read int64) {
	t.Helper()
	w, a, r := wordsMost, wholeMost, streamMost
	wordsMost, wholeMost, streamMost = words, all, read
	t.Cleanup(func() { wordsMost, wholeMost, streamMost = w, a, r })
}

// A reply translated as it streams is kept until its end, the closing events
// saying it again: 400 MB sent by a vendor that never stops took 6.7 GB. Past
// the bounds it is given up on, the client told why, and it isn't gone on
// with nor asked for again.
func TestEndlessTranslatedStreamIsGivenUpOn(t *testing.T) {
	const most = 48 << 20 // where the vendor stops, should nobody stop it
	const (
		respStart = "event: response.created\n" + `data: {"type":"response.created","response":{"id":"r1","object":"response","status":"in_progress","output":[]}}` + "\n\n"
		msgStart  = "event: message_start\n" + `data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}` + "\n\n"
		textStart = "event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n"
		argsStart = "event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t1","name":"write","input":{}}}` + "\n\n"
		chatAsk   = `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`
		respAsk   = `{"model":"fake/m1","stream":true,"input":"hi"}`
		msgAsk    = `{"model":"fake/m1","stream":true,"max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
	)
	delta := func(what string) func(int) string {
		return func(i int) string {
			return `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"` + what + `":"` + endlessWords(i) + `"}}]}` + "\n\n"
		}
	}
	respText := func(i int) string {
		return "event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","item_id":"i","output_index":0,"content_index":0,"delta":"` + endlessWords(i) + `"}` + "\n\n"
	}
	msgText := func(i int) string {
		return "event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + endlessWords(i) + `"}}` + "\n\n"
	}
	msgArgs := func(i int) string {
		return "event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"` + endlessWords(i) + `"}}` + "\n\n"
	}
	calls := func(i int) string {
		var b strings.Builder
		for j := range 8 {
			fmt.Fprintf(&b, `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":"c%d","type":"function","function":{"name":"read","arguments":"{\"n\":%d}"}}]}}]}`+"\n\n", i*8+j, i*8+j, i*8+j)
		}
		return b.String()
	}
	nothing := func(i int) string {
		return strings.Repeat(`data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{}}],"pad":"`+strings.Repeat("-", 400)+`"}`+"\n\n", 8)
	}
	const mb = 1 << 20
	for _, c := range []struct {
		name, path, ask  string
		to               provider.Protocol
		head             string
		piece            func(int) string
		words, all, read int64
	}{
		{"messages of chat", "/v1/messages", msgAsk, provider.Chat, "", delta("content"), mb, 256 * mb, 1024 * mb},
		{"messages of chat, reasoning", "/v1/messages", msgAsk, provider.Chat, "", delta("reasoning_content"), mb, 256 * mb, 1024 * mb},
		{"messages of chat, calls", "/v1/messages", msgAsk, provider.Chat, "", calls, 64 * mb, mb, 1024 * mb},
		{"messages of chat, saying nothing", "/v1/messages", msgAsk, provider.Chat, delta("content")(0), nothing, 64 * mb, 256 * mb, mb},
		{"responses of chat", "/v1/responses", respAsk, provider.Chat, "", delta("content"), mb, 256 * mb, 1024 * mb},
		{"responses of messages", "/v1/responses", respAsk, provider.Anthropic, msgStart + textStart, msgText, mb, 256 * mb, 1024 * mb},
		{"responses of messages, a call's arguments", "/v1/responses", respAsk, provider.Anthropic, msgStart + argsStart, msgArgs, mb, 256 * mb, 1024 * mb},
		{"chat of messages", "/v1/chat/completions", chatAsk, provider.Anthropic, msgStart + textStart, msgText, mb, 256 * mb, 1024 * mb},
		{"messages of responses", "/v1/messages", msgAsk, provider.Responses, respStart, respText, mb, 256 * mb, 1024 * mb},
		{"chat of chat", "/v1/chat/completions", chatAsk, provider.Chat, "", delta("content"), 64 * mb, 256 * mb, mb},
		{"messages of messages", "/v1/messages", msgAsk, provider.Anthropic, msgStart + textStart, msgText, 64 * mb, 256 * mb, mb},
		{"responses of responses", "/v1/responses", respAsk, provider.Responses, respStart, respText, 64 * mb, 256 * mb, mb},
		{"messages of chat, whole", "/v1/messages", strings.Replace(msgAsk, `"stream":true,`, "", 1), provider.Chat, "", delta("content"), mb, 256 * mb, 1024 * mb},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			keptLess(t, c.words, c.all, c.read)
			up, asked, sent := endlessStream(t, c.head, most, c.piece)
			p := provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}}
			switch c.to {
			case provider.Chat:
				p.Chat = up + "/v1"
			case provider.Responses:
				p.Responses = up + "/v1"
			case provider.Anthropic:
				p.Anthropic = up
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.ask)))
			got := rec.Body.String()
			if !strings.Contains(got, "more than magpie holds") || strings.Contains(got, "connection lost") {
				t.Errorf("the client is told %d, %d bytes: …%s", rec.Code, len(got), got[max(0, len(got)-400):])
			}
			if n := asked.Load(); n != 1 {
				t.Errorf("the same provider was asked %d times", n)
			}
			if n := sent.Load(); n >= most {
				t.Errorf("all %d MB of it were read", n>>20)
			}
		})
	}
}

// The rounds of a reply that searches are kept too, each for the next: they
// count together.
func TestEndlessRoundIsGivenUpOn(t *testing.T) {
	fresh(t)
	keptLess(t, 1<<20, 256<<20, 1<<30)
	const each = 600 << 10
	up, asked, _ := endlessStream(t, "", each, func(i int) string {
		return `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"` + endlessWords(i) + `"}}]}` + "\n\n"
	})
	p := provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up + "/v1"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	ask := New().askTranslated(p, provider.Chat, "m1", http.Header{}, http.Header{})
	var said []string
	for range 2 {
		in, code, msg := ask(context.Background(), &Request{Model: "m1", Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}}}})
		if in == nil {
			t.Fatalf("the round is refused: %d %s", code, msg)
		}
		last := ""
		for ev := range in {
			if ev.Kind == KError {
				last = ev.Text
			}
		}
		said = append(said, last)
	}
	if said[0] != "" || !strings.Contains(said[1], "more than magpie holds") || asked.Load() != 2 {
		t.Errorf("asked %d times, the rounds end with %q", asked.Load(), said)
	}
}

// What a model may say stays under the bounds with room: the longest output
// there is, each token an event of its own of a relay that writes long ones.
func TestLongReplyIsKept(t *testing.T) {
	const tokens = 1_000_000
	if perEvent := streamMost / tokens; perEvent < 1000 {
		t.Errorf("a reply of %d tokens has %d bytes for each one's event", tokens, perEvent)
	}
	if perToken := wordsMost / tokens; perToken < 30 {
		t.Errorf("a reply of %d tokens has %d bytes of text for each", tokens, perToken)
	}
	var k replyKept
	dec := k.of(func(_ string, emit func(Event)) error {
		emit(Event{Kind: KUsage, Usage: Usage{Output: 1}})
		emit(Event{Kind: KAlive})
		return nil
	})
	for range 10_000 {
		if err := dec("{}", func(Event) {}); err != nil {
			t.Fatal(err)
		}
	}
	if n := k.all.Load(); n != 0 {
		t.Errorf("counts of tokens and keepalives are taken for %d bytes kept", n)
	}
}

// Copilot's Interactions replies too: its calls are kept until each ends,
// the data lines of an event until it ends, and a client that doesn't
// stream has the whole of it kept.
func TestEndlessInteractionsReplyIsGivenUpOn(t *testing.T) {
	const kb = 1 << 10
	keptLess(t, 256*kb, 1024*kb, 2048*kb)
	was := eventMost
	eventMost = 512 * kb
	t.Cleanup(func() { eventMost = was })
	const (
		head = "data: {\"interaction\":{\"object\":\"interaction\"},\"event_type\":\"interaction.created\"}\n\n"
		tail = "data: {\"interaction\":{\"status\":\"completed\"},\"event_type\":\"interaction.completed\"}\n\ndata: [DONE]\n\n"
		call = "data: {\"index\":1,\"step\":{\"type\":\"function_call\",\"id\":\"a\",\"name\":\"f\"},\"event_type\":\"step.start\"}\n\n"
		stop = "data: {\"index\":1,\"event_type\":\"step.stop\"}\n\n"
	)
	args := "data: {\"index\":1,\"delta\":{\"arguments\":\"" + strings.Repeat("a", kb) + "\",\"type\":\"arguments_delta\"},\"event_type\":\"step.delta\"}\n\n"
	text := func(size int) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, "data: {\"index\":0,\"delta\":{\"text\":\"%s\",\"type\":\"text\"},\"event_type\":\"step.delta\"}\n\n", endlessWords(i))
		}
		return b.String()
	}
	for _, c := range []struct {
		name, ix string
		stream   bool
		long     bool
	}{
		{"a call's arguments", head + call + strings.Repeat(args, 400) + stop + tail, true, true},
		{"calls that never end", head + manySteps(400) + tail, true, true},
		{"an event of many lines", head + strings.Repeat("data: \n", 4000) + "\n" + tail, true, true},
		{"text, whole", head + text(1500*kb) + tail, false, true},
		{"a stream with no end", head + text(3000*kb) + tail, true, true},
		{"many calls, each ended", head + strings.Repeat(call+strings.Repeat(args, 100)+stop, 10) + tail, true, false},
		{"a long text", head + text(1200*kb) + tail, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := &copilotIxUp{ix: c.ix}
			s := copilotIx(t, u)
			var body map[string]any
			if err := json.Unmarshal([]byte(ixAs(t, "text.req.json", "copilot/gemini-3.8-flash")), &body); err != nil {
				t.Fatal(err)
			}
			body["stream"] = c.stream
			b, _ := json.Marshal(body)
			got := ixPost(t, s.Handler(), "", string(b)).Body.String()
			if said := strings.Contains(got, "more than magpie holds") || strings.Contains(got, "longer than magpie holds"); said != c.long {
				t.Errorf("said too long: %v, want %v: %d bytes, …%q", said, c.long, len(got), got[max(0, len(got)-400):])
			}
			if asked := len(u.asked()); asked != 1 {
				t.Errorf("Copilot was asked %d times", asked)
			}
		})
	}
}

// manySteps is n calls begun and never ended.
func manySteps(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "data: {\"index\":%d,\"step\":{\"type\":\"function_call\",\"id\":\"%s\",\"name\":\"f\"},\"event_type\":\"step.start\"}\n\n", i+2, strings.Repeat("a", 1<<10))
	}
	return b.String()
}
