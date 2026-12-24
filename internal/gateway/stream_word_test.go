package gateway

import (
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func plainJSON(s string) string {
	b, err := marshalPlain(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func cxWord(said string) string {
	return "event: response.output_text.delta\ndata: " +
		`{"type":"response.output_text.delta","content_index":0,"delta":` + plainJSON(said) +
		`,"item_id":"msg_1","logprobs":[],"obfuscation":"a1","output_index":0,"sequence_number":7}` + "\n\n"
}

func ccWord(said string) string {
	return "event: content_block_delta\ndata: " +
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + plainJSON(said) + "}}\n\n"
}

// What is a word, and what the readers must go on reading for themselves.
func TestStreamWordOf(t *testing.T) {
	bare := func(ev string) string { return ev[strings.IndexByte(ev, '\n')+1:] }
	for _, c := range []struct {
		name, b, text string
		proto         provider.Protocol
	}{
		{"responses", cxWord(" word"), `" word"`, provider.Responses},
		{"messages", ccWord(" word"), `" word"`, provider.Anthropic},
		{"no event line", bare(cxWord("a")), `"a"`, provider.Responses},
		{"no event line, messages", bare(ccWord("a")), `"a"`, provider.Anthropic},
		{"escapes", ccWord("a\n\"b\""), `"a\n\"b\""`, provider.Anthropic},
		{"a call's name inside a text", cxWord("the tool_use block"), `"the tool_use block"`, provider.Responses},

		{"nothing", "", "", ""},
		{"nothing said", cxWord(""), "", ""},
		{"nothing said, messages", ccWord(""), "", ""},
		{"no end", strings.TrimSuffix(cxWord("a"), "\n"), "", ""},
		{"no end after a space", strings.TrimSuffix(cxWord("a"), "\n\n") + " \n", "", ""},
		{"shorter than what is kept of it", `data: {"type":"response.output_text.delta","delta":"a"}` + "\n\n", "", ""},
		{"two events", cxWord("a") + cxWord("b"), "", ""},
		{"the end of one before it", "\n" + cxWord("a"), "", ""},
		{"a comment before it", ": keepalive\n\n" + cxWord("a"), "", ""},
		{"CRLF", strings.ReplaceAll(cxWord("a"), "\n", "\r\n"), "", ""},
		{"named as another", strings.Replace(cxWord("a"), "event: response.output_text.delta", "event: response.completed", 1), "", ""},
		{"named as nothing", "event: \n" + bare(cxWord("a")), "", ""},
		{"over two lines", strings.Replace(cxWord("a"), `,"item_id"`, "\ndata: "+`,"item_id"`, 1), "", ""},
		{"a line break in it", strings.Replace(cxWord("a"), `,"item_id"`, ",\n"+`"item_id"`, 1), "", ""},
		{"another line", strings.Replace(cxWord("a"), "\ndata: ", "\nid: 4\ndata: ", 1), "", ""},
		{"no space after data", strings.Replace(cxWord("a"), "data: ", "data:", 1), "", ""},
		{"another member", strings.Replace(cxWord("a"), `"logprobs":[]`, `"response":1`, 1), "", ""},
		{"a member with more in it", strings.Replace(cxWord("a"), `"logprobs":[]`, `"logprobs":[{"type":"function_call"}]`, 1), "", ""},
		{"delta twice", strings.Replace(cxWord("a"), `"logprobs":[]`, `"delta":"b"`, 1), "", ""},
		{"broken", strings.Replace(cxWord("a"), `"logprobs":[]`, `"logprobs":[`, 1), "", ""},
		{"delta no string", strings.Replace(cxWord("a"), `"delta":"a"`, `"delta":[1]`, 1), "", ""},
		{"arguments", strings.ReplaceAll(cxWord("a"), "output_text", "function_call_arguments"), "", ""},
		{"reasoning", strings.ReplaceAll(cxWord("a"), "output_text", "reasoning_text"), "", ""},
		{"thinking", strings.NewReplacer("text_delta", "thinking_delta", `"text"`, `"thinking"`).Replace(ccWord("a")), "", ""},
		{"a tool's input", strings.NewReplacer("text_delta", "input_json_delta", `"text"`, `"partial_json"`).Replace(ccWord("a")), "", ""},
		{"a delta with more", strings.Replace(ccWord("a"), `"text":`, `"stop_reason":"end_turn","text":`, 1), "", ""},
		{"a chat chunk", `data: {"id":"chatcmpl-1234567890","choices":[{"index":0,"delta":{"content":"a"}}]}` + "\n\n", "", ""},
		{"a call's kind said alone", cxWord("tool_use"), "", ""},
		{"a call's kind said alone, messages", ccWord("function_call"), "", ""},
		{"a stream's end said", cxWord("then data: [DONE]"), "", ""},
		{"an event's name said", ccWord("event: message_stop"), "", ""},
		{"a page", cxWord(strings.Repeat("word ", streamWordMost/5)), "", ""},
	} {
		w := streamWordOf([]byte(c.b))
		if string(w.text) != c.text || w.proto != c.proto || c.text != "" != (w.b != nil) || w.b != nil && string(w.b) != c.b {
			t.Errorf("%s: read as %q of %q, want %q of %q", c.name, w.text, w.proto, c.text, c.proto)
		}
	}
}

// wordStream is a reply as it is written to the agent: mostly words, and
// among them all that the readers look for.
func wordStream(r *rand.Rand, proto provider.Protocol) (out [][]byte) {
	pieces := []string{" word", "a", " the", "\n", "\n\n", ". ", "é", "“so”", "a\"b", "tab\t", "tool_use", "function_call",
		"tool_calls", "[DONE]", "data: [DONE]", "event: message_stop", "message_stop", " reasoning", "thinking", "<think>",
		strings.Repeat("long ", 40), "again and again. ", "again and again. ", "\u2028", "😀", "\x00", "response.completed", "error"}
	word, odd := cxWord, []string{
		`{"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"reasoning","id":"rs_1","summary":[]}}`,
		`{"type":"response.reasoning_text.delta","item_id":"rs_1","output_index":1,"delta":"let me see"}`,
		`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":1,"summary_index":0,"delta":"sum"}`,
		`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_1","call_id":"c1","name":"shell"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":2,"delta":"{\"a\""}`,
		`{"type":"response.output_text.delta","item_id":"m","output_index":0,"delta":"x","logprobs":[{"token":"x"}]}`,
		`{"type":"response.failed","response":{"id":"r1","status":"failed","error":{"code":"server_error","message":"no"}}}`,
		`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"function_call"}]}}`,
	}
	if proto == provider.Anthropic {
		word, odd = ccWord, []string{
			`{"type":"message_start","message":{"id":"m1","content":[],"usage":{"input_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"let me see"}}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"Bash","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"a\""}}`,
			`{"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":3}}`,
			`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			`{"type":"message_stop"}`,
		}
	}
	add := func(s string) { out = append(out, []byte(s)) }
	for n := 10 + r.Intn(60); n > 0; n-- {
		ev := word(pieces[r.Intn(len(pieces))])
		if r.Intn(6) == 0 {
			data := odd[r.Intn(len(odd)-r.Intn(4))] // its last ones seldom
			ev = "data: " + data + "\n\n"
			if r.Intn(3) > 0 {
				ev = "event: " + strings.Split(data, `"`)[3] + "\n" + ev
			}
		}
		switch r.Intn(12) {
		case 0: // cut, the rest in a write of its own
			i := 1 + r.Intn(len(ev)-1)
			add(ev[:i])
			add(ev[i:])
		case 1: // cut, the rest with the word after it
			i := 1 + r.Intn(len(ev)-1)
			add(ev[:i])
			add(ev[i:] + word(" on"))
		case 2:
			add(ev + word("b"))
		case 3:
			add(": keepalive\n\n")
			add(ev)
		case 4:
			add(strings.ReplaceAll(ev, "\n", "\r\n"))
		default:
			add(ev)
		}
	}
	if r.Intn(10) == 0 { // going round
		for range 2 * loopWindow {
			add(word("again and again.\n"))
		}
	}
	if r.Intn(4) == 0 {
		add("data: [DONE]\n\n")
	}
	return out
}

// Every reader is after a word just as it is after reading the word's
// bytes, wherever in a reply the word comes.
func TestWordReadAsItsBytes(t *testing.T) {
	seeds := 400
	if testing.Short() {
		seeds = 60
	}
	words, all, trips := 0, 0, 0
	for seed := range seeds {
		r := rand.New(rand.NewSource(int64(seed)))
		proto := []provider.Protocol{provider.Responses, provider.Anthropic}[seed%2]
		// a reply the agent asked for in one protocol is never of another's
		// events, yet a counter must not take one for its own
		counted := proto
		if seed%7 == 0 {
			counted = provider.Chat
		}
		a, b := newHoldWriter(httptest.NewRecorder(), false), newHoldWriter(httptest.NewRecorder(), false)
		a.status, b.status = http.StatusOK, http.StatusOK
		var loopA, loopB loopGuard
		scanA, scanB := &toolScan{}, &toolScan{}
		liveA, liveB := liveContentCounter{proto: counted}, liveContentCounter{proto: counted}
		firstA, firstB := &a.first, &b.first
		if seed%5 == 0 { // read almost as far as a reply is
			firstA.read, firstB.read = firstMost-3000, firstMost-3000
		}
		for i, p := range wordStream(r, proto) {
			// the clock moves between two writes, however coarse it is
			firstA.start, firstB.start = firstA.start.Add(-2*time.Millisecond), firstB.start.Add(-2*time.Millisecond)
			wasA, wasB := *firstA, *firstB
			w := streamWordOf(p)
			all++
			tripA, okA := loopA.feed(p)
			a.see(p)
			firstA.see(p)
			a.refusalAfter(p)
			scanA.add(p)
			liveA.add(p)
			var tripB loopTrip
			var okB bool
			if w.b != nil {
				words++
				tripB, okB = loopB.feedWord(w)
				b.seeWord(w)
				firstB.seeWord(w)
				b.refusalAfterWord(w)
				scanB.addWord(w)
				liveB.addWord(w)
			} else {
				tripB, okB = loopB.feed(p)
				b.see(p)
				firstB.see(p)
				b.refusalAfter(p)
				scanB.add(p)
				liveB.add(p)
			}
			if okB {
				trips++
			}
			for _, c := range []struct {
				reader string
				a, b   any
			}{
				{"loop", []any{tripA, okA, loopA}, []any{tripB, okB, loopB}},
				{"end", []any{a.ended, string(a.tail[:a.tailN])}, []any{b.ended, string(b.tail[:b.tailN])}},
				{"refusal", []any{a.calls, string(a.after)}, []any{b.calls, string(b.after)}},
				{"first text", firstTold(wasA, *firstA), firstTold(wasB, *firstB)},
				{"tools", []any{scanA.saw, scanA.cut, scanA.ended, string(scanA.tail[:scanA.tailN])},
					[]any{scanB.saw, scanB.cut, scanB.ended, string(scanB.tail[:scanB.tailN])}},
				{"live", []any{liveA.known, liveA.sse, liveA.skip, liveA.total, string(liveA.part), string(liveA.data)},
					[]any{liveB.known, liveB.sse, liveB.skip, liveB.total, string(liveB.part), string(liveB.data)}},
			} {
				if !reflect.DeepEqual(c.a, c.b) {
					t.Fatalf("seed %d, write %d %.200q: %s\nread as bytes %.400s\nas a word     %.400s", seed, i, p, c.reader,
						fmt.Sprintf("%+v", c.a), fmt.Sprintf("%+v", c.b))
				}
			}
		}
	}
	if words*4 < all || trips == 0 {
		t.Errorf("%d of %d writes were words, %d told of a loop", words, all, trips)
	}
}

// firstTold is what a write told of when a reply came: which times it set,
// as two readers' clocks differ, and the rest as it is.
func firstTold(was, now firstToken) []any {
	set := func(was, now time.Duration) string {
		switch {
		case now == 0:
			return "none"
		case now == was:
			return "as it was"
		}
		return "now"
	}
	sum := 0
	if len(now.flow) > 0 {
		sum = int(now.flow[len(now.flow)-1].sum)
	}
	return []any{set(was.first, now.first), set(was.text, now.text), set(was.reasoning, now.reasoning),
		set(was.lastReasoning, now.lastReasoning), set(was.think, now.think), set(was.lastThink, now.lastThink),
		now.marked, now.hidden, now.sealed, now.started, now.shown, now.again, now.off, now.began, now.read,
		string(now.pend), len(now.flow) - len(was.flow), sum, now.sum}
}

// wordRecorder keeps which writes came to it as words.
type wordRecorder struct {
	*httptest.ResponseRecorder
	words, writes int
}

func (w *wordRecorder) Write(p []byte) (int, error) { w.writes++; return w.ResponseRecorder.Write(p) }

func (w *wordRecorder) writeWord(word streamWord) (int, error) {
	w.words++
	return w.ResponseRecorder.Write(word.b)
}

// A word is read once and goes on as one, once the reply goes by as it
// comes and nothing in it is told anew.
func TestWordGoesOnAsAWord(t *testing.T) {
	stream := []string{cxWord("a"), cxWord(" b"), ": keepalive\n\n", cxWord(" c"), cxWord("d") + cxWord("e")}
	for _, c := range []struct {
		name          string
		retold        []retelling
		words, writes int
		said          string
	}{
		{"as it comes", nil, 3, 2, strings.Join(stream, "")},
		{"told anew", []retelling{{from: " b", to: " B"}}, 0, 5,
			strings.Replace(strings.Join(stream, ""), `" b"`, `" B"`, 1)},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := &wordRecorder{ResponseRecorder: httptest.NewRecorder()}
			h := newHoldWriter(rec, false)
			h.Header().Set("Content-Type", "text/event-stream")
			h.WriteHeader(http.StatusOK)
			h.passing, h.retold = true, c.retold
			for _, p := range stream {
				if n, err := h.Write([]byte(p)); n != len(p) || err != nil {
					t.Fatalf("Write = %d, %v", n, err)
				}
			}
			if rec.words != c.words || rec.writes != c.writes || rec.Body.String() != c.said {
				t.Errorf("%d words and %d writes, want %d and %d; wrote %q", rec.words, rec.writes, c.words, c.writes, rec.Body)
			}
		})
	}
}

// What is kept of a reply for the archive, a hook and a kept turn, and
// what the agent gets, is the same of a word as of its bytes.
func TestWordKeptAsItsBytes(t *testing.T) {
	kept := func(asWord bool) []string {
		rec := httptest.NewRecorder()
		w := &captureResponseWriter{ResponseWriter: rec, tools: &toolScan{},
			full: &spool{limit: 1 << 20, pattern: "magpie-word-*"}, whole: &spool{limit: 1 << 20, pattern: "magpie-word-*"},
			live: &liveRow{f: &inflight{}, counter: liveContentCounter{proto: provider.Responses}}}
		defer w.full.discard()
		defer w.whole.discard()
		for _, s := range []string{"a", " b", " c"} {
			p := []byte(cxWord(s))
			n, err := 0, error(nil)
			if word := streamWordOf(p); asWord {
				n, err = w.writeWord(word)
			} else {
				n, err = w.Write(p)
			}
			if n != len(p) || err != nil {
				t.Fatalf("wrote %d of %d, %v", n, len(p), err)
			}
		}
		out := []string{rec.Body.String(), string(w.body.bytes()), string(w.tools.tail[:w.tools.tailN]),
			fmt.Sprint(w.live.counter.total, w.live.bytes, w.live.firstAt > 0, w.live.contentAt > 0)}
		for _, s := range []*spool{w.full, w.whole} {
			b, err := s.read()
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(b))
		}
		return out
	}
	was, now := kept(false), kept(true)
	if !reflect.DeepEqual(was, now) {
		t.Errorf("kept of the bytes %q\nkept of the words %q", was, now)
	}
	if whole := cxWord("a") + cxWord(" b") + cxWord(" c"); now[0] != whole || now[1] != whole || now[4] != whole || now[5] != whole {
		t.Errorf("the reply is %q, want %q in the agent's, the kept one and both spools", now, whole)
	}
	if !strings.HasPrefix(now[3], "5 ") { // a, b and c with their spaces
		t.Errorf("counted %q, want 5 bytes said", now[3])
	}
}

// A word counts for what its bytes do, whatever came before it: nothing, a
// reply that is no stream, half a line, the rest of one too long to read,
// an event not yet ended.
func TestWordCountedAsItsBytes(t *testing.T) {
	for _, c := range []struct {
		name, before string
		counted      int64
	}{
		{"nothing", "", 2},
		{"blank lines", "\n \r\n", 2},
		{"a word", cxWord("abc"), 5},
		{"a whole reply", `{"output":`, 0},
		{"half a line", "event: x\ndata: {", 1},
		{"a line's half too long", "data: " + strings.Repeat("a", liveLineMost), 2},
		{"an event not ended", "data: {\n", 1},
	} {
		for _, proto := range []provider.Protocol{provider.Responses, provider.Anthropic} {
			word := cxWord
			if proto == provider.Anthropic {
				word = ccWord
			}
			was, now := &liveContentCounter{proto: proto}, &liveContentCounter{proto: proto}
			before := c.before
			if before == cxWord("abc") {
				before = word("abc")
			}
			was.add([]byte(before))
			now.add([]byte(before))
			for _, said := range []string{"d", "e"} {
				w := streamWordOf([]byte(word(said)))
				if w.b == nil {
					t.Fatalf("%q isn't read as a word", word(said))
				}
				was.add(w.b)
				now.addWord(w)
			}
			if !reflect.DeepEqual(was, now) {
				t.Errorf("%s, after %s: by the words %+v, by their bytes %+v", proto, c.name, now, was)
			}
			if now.total != c.counted {
				t.Errorf("%s, after %s: counted %d, want %d", proto, c.name, now.total, c.counted)
			}
		}
	}
}
