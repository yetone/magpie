package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// pieceStreams are Responses replies whose pieces are written in the ways
// upstreams write them.
var pieceStreams = map[string][]string{
	"text": {
		`{"type":"response.created","response":{"id":"r1","model":"m1"}}`,
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_1"}}`,
		`{"type":"response.output_text.delta","sequence_number":4,"item_id":"msg_1","output_index":0,"content_index":0,"delta":"Hello","logprobs":[],"obfuscation":"x9"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":" \"w\u00f6rld\"\n\ud83d\ude00"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":" 世界"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":""}`,
		`{"type":"response.output_text.delta","output_index":0,"delta":" no id"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","delta":" no place"}`,
		`{"delta":" type last","type":"response.output_text.delta"}`,
		`{"type":"response.output_text.done","item_id":"msg_1","output_index":0,"text":"Hello"}`,
		`{"type":"response.completed","response":{"id":"r1","model":"m1","status":"completed","usage":{"input_tokens":3,"output_tokens":4},"output":[{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"Hello"}]}]}}`,
	},
	"written another way": {
		`{"type":"response.output_text.delta","delta":"a","delta":"b"}`,
		`{"type":"response.output_text.delta","Delta":"folded"}`,
		`{"type":"response.output_text.delta","delta":"with more","name":"n"}`,
		`{"type":"response.output_text.delta","delta":7}`,
		`{"type":"response.output_text.delta","delta":null}`,
		`{"type":"response.output_text.delta"}`,
		`{"type":"response.output_text.delta","delta":"i","output_index":null,"item_id":null}`,
		`{"type":"response.output_text.delta","delta":"i","output_index":-1}`,
		`{"type":"response.output_text.delta","delta":"i","output_index":1e0}`,
		`{"type":"response.output_text.delta","delta":"i","output_index":"1"}`,
		`{"type":"response.output_text.delta","delta":"i","item_id":5}`,
		`{"type":"response.output_text\u002edelta","delta":"escaped type"}`,
		`{"type":"response.output_text.delta","delta":"escaped id","item_id":"m\u0031"}`,
		`{"type":"response.output_text.delta","delta":"mentions custom_tool_call and tool_search_call"}`,
		`{"type":"response.output_text.delta","delta":"\ud800 alone"}`,
		"{\"type\":\"response.output_text.delta\",\"delta\":\"not \xff text\"}",
		`{"type":"response.output_text.delta","delta":"cut`,
		`{"type":"response.refusal.delta","delta":"no"}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"reasoning": {
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":0,"summary_index":0,"delta":"**One**"}`,
		`{"type":"response.reasoning_summary_part.added","item_id":"rs_1","output_index":0,"summary_index":1}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":0,"summary_index":1,"delta":"two"}`,
		`{"type":"response.reasoning_text.delta","delta":"three"}`,
		`{"type":"response.reasoning.delta","delta":"four"}`,
		`{"type":"response.reasoning_summary.delta","delta":"five"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"**One**"}],"encrypted_content":"seal"}}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":1,"delta":"done"}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"calls side by side": {
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"read"}}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_2","call_id":"c2","name":"write"}}`,
		`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_3","call_id":"c3"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_2","output_index":1,"delta":"{\"b\":"}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"a\":"}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_3","output_index":2,"delta":"{\"c\":3}"}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_2","output_index":1,"delta":"2}"}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"1}"}`,
		`{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":0,"arguments":"{\"a\":1}"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"read","arguments":"{\"a\":1}"}}`,
		`{"type":"response.function_call_arguments.done","item_id":"fc_3","output_index":2,"name":"list","arguments":"{\"c\":3}"}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","id":"fc_3","call_id":"c3","name":"list","arguments":"{\"c\":3}"}}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","id":"fc_2","call_id":"c2","name":"write","arguments":"{\"b\":2}"}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"calls known by their place alone": {
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"c1","name":"read"}}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","call_id":"c2","name":"write"}}`,
		`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","call_id":"c3"}}`,
		`{"type":"response.function_call_arguments.delta","output_index":2,"delta":"{\"c\":3}"}`,
		`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"b\":2}"}`,
		`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"a\":1}"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","call_id":"c1","name":"read"}}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","call_id":"c2","name":"write"}}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","call_id":"c3","name":"list"}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"a call its text ends": {
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"read"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"a\":1}"}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"a\":1}"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":1,"delta":"so"}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"known by their ids alone": {
		`{"type":"response.output_item.added","item":{"type":"message","id":"msg_1"}}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","delta":"one"}`,
		`{"type":"response.output_item.added","item":{"type":"message","id":"msg_2"}}`,
		`{"type":"response.output_item.done","item":{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"one"}]}}`,
		`{"type":"response.output_item.done","item":{"type":"message","id":"msg_2","content":[{"type":"output_text","text":"two"}]}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	// no completed response: the reply is what the pieces made
	"cut short": {
		`{"type":"response.created","response":{"id":"resp_1","model":"m"}}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":0,"summary_index":0,"delta":"a thought"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":1,"content_index":0,"delta":"the first words"}`,
		`{"type":"response.output_text.delta","item_id":"msg_1","output_index":1,"content_index":0,"delta":" and the last"}`,
		`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`,
	},
	"arguments of no call": {
		`{"type":"response.function_call_arguments.delta","delta":"{}"}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"a custom call": {
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"c1","name":"apply_patch"}}`,
		`{"type":"response.custom_tool_call_input.delta","item_id":"ct_1","output_index":0,"delta":"*** Begin"}`,
		`{"type":"response.custom_tool_call_input.done","item_id":"ct_1","output_index":0,"input":"*** Begin Patch"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"c1","name":"apply_patch","input":"*** Begin Patch"}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	"an error part way": {
		`{"type":"response.output_text.delta","delta":"so far"}`,
		`{"type":"error","error":{"message":"overloaded"}}`,
	},
	"never ended": {
		`{"type":"response.output_text.delta","delta":"so far"}`,
	},
}

// eventReadWhole is d reading data as every event was read: decoded whole, a
// call's waiting lines too.
func eventReadWhole(d *responsesDecoder, data string, emit func(Event)) error {
	lines, ok := d.asFunctionCall(data)
	if !ok {
		lines = []string{data}
	}
	for _, l := range lines {
		if err := d.decodeWhole(l, emit); err != nil {
			return err
		}
	}
	return nil
}

func TestPiecesReadAsWholeEvents(t *testing.T) {
	for name, stream := range pieceStreams {
		var was, now []Event
		old, d := &responsesDecoder{}, &responsesDecoder{}
		for i, data := range stream {
			e1 := eventReadWhole(old, data, func(e Event) { was = append(was, e) })
			// the bytes the piece was read from are the reader's: written over
			// once the event is read
			line := []byte(data)
			var e2 error
			if p, ok := pieceOf(bytesStr(line)); ok {
				p.delta = strings.Clone(p.delta)
				e2 = d.decodePiece(p, bytesStr(line), func(e Event) { now = append(now, e) })
			} else {
				e2 = d.decode(string(line), func(e Event) { now = append(now, e) })
			}
			for j := range line {
				line[j] = '#'
			}
			if fmt.Sprint(e1) != fmt.Sprint(e2) || !reflect.DeepEqual(was, now) {
				t.Fatalf("%s: event %d, %s:\nread whole %+v %v\nread as a piece %+v %v", name, i, data, was, e1, now, e2)
			}
		}
	}
}

// TestPieceOfReadsPlainPieces: the events a reply is mostly made of are
// read in place, not turned to the whole decode.
func TestPieceOfReadsPlainPieces(t *testing.T) {
	for _, data := range pieceStreams["text"][2:9] {
		if _, ok := pieceOf(data); !ok {
			t.Errorf("not read as a piece: %s", data)
		}
	}
	for _, data := range pieceStreams["written another way"][:6] {
		if p, ok := pieceOf(data); ok {
			t.Errorf("read as the piece %+v: %s", p, data)
		}
	}
	if raceOn {
		t.Skip("allocations are counted without the race detector")
	}
	data := pieceStreams["text"][2]
	emit := func(Event) {}
	d := &responsesDecoder{}
	for name, dec := range map[string]func(string, func(Event)) error{
		"decoded":    d.decode,
		"translated": carryReasoning(signersNoted((&responsesDecoder{}).decode, "one"), provider.Anthropic, provider.Responses, "one"),
	} {
		dec(data, emit)
		if n := testenv.AllocsPerRun(200, func() { dec(data, emit) }); n > 0 {
			t.Errorf("%s, a piece of a reply's text made %.0f allocations", name, n)
		}
	}
}

// What an event says of its reply's end is told from its type read once as
// it was from the event.
func TestAnEventsTypeReadOnce(t *testing.T) {
	events := []string{
		`[DONE]`, ``, `{}`, `[1]`, `{"type":"error"}`, `{"type":7}`,
		`{"type":"message_stop"}`, `{"type":"message\u005fstop"}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		`{"type":"response.completed","response":{}}`, `{"type":"response.incomplete"}`, `{"type":"response.failed"}`,
		`{"type":"response.output_text.delta","delta":"message_stop"}`, `{"type":"response.completed"`,
		`{"candidates":[{"finishReason":"STOP"}]}`, `{"choices":[{"finish_reason":"stop"}]}`,
	}
	over := map[provider.Protocol][]string{
		provider.Chat:      {`[DONE]`},
		provider.Anthropic: {`{"type":"message_stop"}`, `{"type":"message\u005fstop"}`},
		provider.Responses: {`{"type":"response.completed","response":{}}`, `{"type":"response.incomplete"}`, `{"type":"response.failed"}`},
	}
	ends := map[provider.Protocol][]string{
		provider.Anthropic: append([]string{`{"type":"error"}`}, over[provider.Anthropic]...),
		provider.Responses: append([]string{`{"type":"error"}`}, over[provider.Responses]...),
	}
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses, provider.Gemini} {
		for _, data := range events {
			typ := typeIn(proto, data)
			if got, want := saidOver(proto, typ, data), slices.Contains(over[proto], data); got != want {
				t.Errorf("%s: %s says the reply over: %v, want %v", proto, data, got, want)
			}
			if got, want := typeEnds(proto, typ, data, ""), slices.Contains(ends[proto], data) || proto == provider.Gemini && geminiEnds([]byte(data)); got != want {
				t.Errorf("%s: %s ends the reply: %v, want %v", proto, data, got, want)
			}
		}
	}
	if d := events[8]; !typeEnds(provider.Anthropic, typeIn(provider.Anthropic, d), d, "end_turn") {
		t.Error("a message_delta with its stop reason doesn't end the reply")
	}
}

// wholeReplyOf is a Responses stream's reply with every event decoded whole.
func wholeReplyOf(body []byte) (json.RawMessage, error) {
	var c collector
	var completed json.RawMessage
	d := &responsesDecoder{}
	ended := false
	err := readSSE(bytes.NewReader(bytes.TrimSpace(body)), func(_, data string) error {
		if data == "[DONE]" {
			ended = true
			return nil
		}
		if !json.Valid([]byte(data)) {
			return errors.New("invalid model stream")
		}
		var e struct {
			Type     string          `json:"type"`
			Response json.RawMessage `json:"response"`
		}
		if json.Unmarshal([]byte(data), &e) == nil && e.Type == "response.completed" && len(e.Response) > 0 {
			completed = e.Response
		}
		return eventReadWhole(d, data, func(e Event) { ended = ended || e.Kind == KStop; c.add(e) })
	})
	switch {
	case err != nil:
		return nil, err
	case !ended:
		return nil, errors.New("incomplete model stream")
	case c.err != "":
		return nil, errors.New(c.err)
	case completed != nil:
		return completed, nil
	}
	res := c.finish()
	return render(provider.Responses, res, &Request{Model: res.Model}), nil
}

func streamOfEvents(events []string) string {
	var b strings.Builder
	for _, e := range events {
		b.WriteString("event: x\ndata: " + e + "\n\n")
	}
	return b.String()
}

func TestSpooledReplyIsTheReplyRead(t *testing.T) {
	filler := strings.Repeat(": keepalive\n\n", 60)
	bodies := map[string]string{
		"empty": "", "blank": " \n ", "short json": `{"id":"r","status":"completed"}`,
		"long json":     "\n " + `{"id":"r","status":"completed","pad":"` + strings.Repeat("x", 70<<10) + `"}` + "\n",
		"a list":        `[` + strings.Repeat("1,", 600) + `1]`,
		"not a stream":  strings.Repeat("no such thing ", 100),
		"cut json":      `{"id":"` + strings.Repeat("x", 900),
		"comment first": filler + streamOfEvents(pieceStreams["reasoning"]),
		"blank first":   "\n\n" + filler + streamOfEvents(pieceStreams["reasoning"]),
		"only done":     filler + "data: [DONE]\n\n",
	}
	for name, s := range pieceStreams {
		bodies[name] = streamOfEvents(s)
		// a completed event with no response in it: the reply is rendered
		s = append(s[:len(s)-1:len(s)-1], `[DONE]`)
		bodies[name+", rendered"] = streamOfEvents(s)
		bodies[name+", long"] = filler + strings.Repeat(streamOfEvents(s[:len(s)-1]), 40) + "data: [DONE]"
	}
	for name, body := range bodies {
		want, wantErr := gatewayReply(provider.Responses, []byte(body))
		if !json.Valid(bytes.TrimSpace([]byte(body))) {
			want, wantErr = wholeReplyOf([]byte(body))
		}
		s := &spool{limit: conversationBodyMax, pattern: "magpie-hook-*"}
		for b := body; b != ""; {
			n := min(len(b), 700)
			s.add([]byte(b[:n]))
			b = b[n:]
		}
		kept, size, err := s.open()
		if err != nil {
			t.Fatal(err)
		}
		got, gotErr := spooledReply(provider.Responses, kept, size)
		s.discard()
		if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || !sameReply(got, want) {
			t.Errorf("%s:\ngot  %.300s %v\nwant %.300s %v", name, got, gotErr, want, wantErr)
		}
	}
}

// madeUp is what render makes up: ids, a repeated call's too, and times.
var madeUp = regexp.MustCompile(`_[0-9a-f]{24}|` + distinctMark + `[0-9a-f]{8}|"(created|completed)_at":\d+`)

// sameReply compares two replies but for what render makes up.
func sameReply(a, b json.RawMessage) bool {
	return bytes.Equal(madeUp.ReplaceAll(a, nil), madeUp.ReplaceAll(b, nil))
}

// TestSpooledReplyIsNotReadBackWhole: a long stream's reply is found with
// less than a copy of the stream made.
func TestSpooledReplyIsNotReadBackWhole(t *testing.T) {
	if raceOn {
		t.Skip("allocations are counted without the race detector")
	}
	var b strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&b, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":%d,\"item_id\":\"msg_0123456789abcdef0123456789abcdef\",\"output_index\":0,\"content_index\":0,\"delta\":\" word\"}\n\n", i)
	}
	b.WriteString(streamOfEvents(pieceStreams["text"][10:]))
	s := &spool{limit: conversationBodyMax, pattern: "magpie-hook-*"}
	s.add([]byte(b.String()))
	defer s.discard()
	r := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			kept, size, err := s.open()
			if err != nil {
				b.Fatal(err)
			}
			if _, err := spooledReply(provider.Responses, kept, size); err != nil {
				b.Fatal(err)
			}
		}
	})
	if got := r.AllocedBytesPerOp(); got > int64(b.Len())/3 {
		t.Errorf("the reply of a %d-byte stream allocated %d bytes", b.Len(), got)
	}
}

// TestTextEndsTheCallBeforeIt: a call left open is given the
// rest of its arguments before the text or the thought that ends it.
func TestTextEndsTheCallBeforeIt(t *testing.T) {
	for typ, kind := range map[string]EventKind{
		"response.output_text.delta":            KText,
		"response.reasoning_summary_text.delta": KThink,
	} {
		d := &responsesDecoder{}
		var got []EventKind
		args := ""
		for _, line := range []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"look"}}`,
			`{"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_1","delta":"{\"at"}`,
			`{"type":"response.function_call_arguments.done","output_index":0,"item_id":"fc_1","arguments":"{\"at\":1}"}`,
			`{"type":"` + typ + `","output_index":1,"item_id":"x_1","delta":"so"}`,
		} {
			if err := d.decode(line, func(e Event) {
				got = append(got, e.Kind)
				if e.Kind == KToolArgs {
					args += e.Text
				}
			}); err != nil {
				t.Fatal(err)
			}
		}
		if want := []EventKind{KToolStart, KToolArgs, KToolArgs, kind}; !slices.Equal(got, want) || args != `{"at":1}` {
			t.Errorf("%s: events %v with arguments %q, want %v", typ, got, args, want)
		}
	}
}

// TestCarriedEventsGoWhereTheyAreAsked: each event is emitted to the
// function its own decode was given.
func TestCarriedEventsGoWhereTheyAreAsked(t *testing.T) {
	dec := carryReasoning((&responsesDecoder{}).decode, provider.Anthropic, provider.Responses, "")
	for i := range 2 {
		n := 0
		if err := dec(`{"type":"response.output_text.delta","item_id":"m","output_index":0,"delta":"a"}`, func(Event) { n++ }); err != nil || n != 1 {
			t.Fatalf("event %d: emitted %d times to its own function (%v)", i, n, err)
		}
	}
}

// TestOneCallCarriesTheReasoning: reasoning goes with the first call after
// it, and a second call of the same reply doesn't carry it again.
func TestOneCallCarriesTheReasoning(t *testing.T) {
	c := &reasonCarrier{}
	var ids []string
	c.emit = func(ev Event) {
		if ev.Kind == KToolStart {
			ids = append(ids, ev.ID)
		}
	}
	c.carry(Event{Kind: KSealed, Name: sealResponses, Text: `{"type":"reasoning","encrypted_content":"x"}`})
	c.carry(Event{Kind: KToolStart, ID: "call_a"})
	c.carry(Event{Kind: KToolStart, ID: "call_b"})
	if len(ids) != 2 || ids[1] != "call_b" {
		t.Fatalf("ids %q: the second call carries the reasoning too", ids)
	}
	if id, items := unreasonedID(ids[0]); id != "call_a" || len(items) != 1 {
		t.Fatalf("the first call is %q with %d items, want call_a with one", id, len(items))
	}
}
