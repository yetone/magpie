package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// codemodeStart is how the reporter's calls began (我只会玩单机 on
// Discord): Pi's codemode tool, a few lines of JavaScript, and then blank
// space and nothing else, spaces in runs with a newline or a tab now and
// then, 2 to 3 million characters of it.
const codemodeStart = "const files = await tools.read({ path: \"src/index.ts\" });\nreturn files;\n"

// blankPiece is a piece of the blank space the reporter's calls ran on in:
// spaces, then a tab or a newline.
func blankPiece(i int) string {
	s := strings.Repeat(" ", 1+i%23)
	if i%5 == 0 {
		return s + "\n"
	}
	if i%7 == 0 {
		return s + "\t"
	}
	return s
}

// blankEvents are one protocol's events for a piece of a call's arguments:
// the function's JSON text, or a custom tool's input as written.
var blankEvents = map[string]func(piece string) string{
	"responses function": func(p string) string {
		b, _ := json.Marshal(p)
		return `event: response.function_call_arguments.delta` + "\n" + `data: {"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":1,"delta":` + string(b) + `,"obfuscation":""}` + "\n\n"
	},
	"responses custom": func(p string) string {
		b, _ := json.Marshal(p)
		return `event: response.custom_tool_call_input.delta` + "\n" + `data: {"type":"response.custom_tool_call_input.delta","item_id":"ctc_1","output_index":1,"delta":` + string(b) + `}` + "\n\n"
	},
	"anthropic": func(p string) string {
		b, _ := json.Marshal(p)
		return `event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":` + string(b) + `}}` + "\n\n"
	},
	"chat": func(p string) string {
		b, _ := json.Marshal(p)
		return `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":` + string(b) + `}}]}}]}` + "\n\n"
	},
}

// jsonArgs says whether a protocol's arguments are JSON text, where the
// code is a JSON string and its newlines and tabs are escapes.
func jsonArgs(name string) bool { return name != "responses custom" }

// argsText is the arguments a call of the protocol name writes for code:
// the code as a JSON string member, or the code itself.
func argsText(name, code string) string {
	if !jsonArgs(name) {
		return code
	}
	b, _ := json.Marshal(code)
	return `{"code":` + strings.TrimSuffix(string(b), `"`)
}

// A tool call whose arguments run on in blank space is found on every
// protocol, as JSON text (the blank space escaped in a string or between
// its tokens) or as a custom tool's input, once argsBlankMost of it has
// come and not before.
func TestLoopGuardFindsBlankArguments(t *testing.T) {
	for name, ev := range blankEvents {
		for _, outside := range []bool{false, true} {
			if outside && !jsonArgs(name) {
				continue
			}
			g := &loopGuard{}
			lead := argsText(name, codemodeStart)
			if outside {
				// blank space between the JSON's tokens, as a decoder
				// held to a schema can let a model write
				lead = `{"code":` + mustJSONString(codemodeStart)
			}
			if _, ok := g.feed([]byte(ev(lead))); ok {
				t.Fatalf("%s: the code alone tripped the guard", name)
			}
			blank := 0
			var trip loopTrip
			var found bool
			for i := 0; blank < 4*argsBlankMost; i++ {
				p := blankPiece(i)
				blank += len(p)
				code := p
				if jsonArgs(name) && !outside {
					b, _ := json.Marshal(p)
					code = string(b[1 : len(b)-1]) // inside the string: escaped
				}
				if trip, found = g.feed([]byte(ev(code))); found {
					break
				}
			}
			if !found {
				t.Fatalf("%s (outside a string %v): %d characters of blank space not found", name, outside, blank)
			}
			if !trip.blank || trip.reasoning || trip.window < argsBlankMost || blank < argsBlankMost-1 || blank > argsBlankMost+64 {
				t.Fatalf("%s (outside a string %v): trip %+v after %d blank characters", name, outside, trip, blank)
			}
		}
	}
}

func mustJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// What tool calls really write is never taken for it: code indented
// deep, a file of blank lines, a line of spaces as long as a call has
// on record, and backslashes, an escaped one before an n ("\\n", a
// backslash and a letter, not a newline) or alone, any number of times.
// Nor is blank space in a reply's text or reasoning, which isn't a call's.
func TestLoopGuardLeavesRealArgumentsAlone(t *testing.T) {
	var indented strings.Builder
	tabs := strings.Repeat("\t", 12)
	for i := range 4000 {
		fmt.Fprintf(&indented, "%sx := f(%d)\n", tabs, i)
	}
	cases := map[string]string{
		"indented code": indented.String(),
		"blank lines":   "header\n" + strings.Repeat("\n", argsBlankMost/2) + "footer",
		"spaces":        strings.Repeat(strings.Repeat(" ", 189)+"|", 400),
		"escaped n":     strings.Repeat(`\n`, argsBlankMost),
		"backslashes":   strings.Repeat(`\`, 2*argsBlankMost),
		"just under":    strings.Repeat(" ", argsBlankMost-1) + "x" + strings.Repeat(" ", argsBlankMost-1),
		"moderate dup":  strings.Repeat("repeat the same sentence.\n", 250),
		"braces only":   strings.Repeat("  },\n", 2000),
		"numbers only":  strings.Repeat("0x00, 0x01, 0x02, 0x03\n", 2000),
	}
	for name, ev := range blankEvents {
		for what, code := range cases {
			g := &loopGuard{}
			for _, p := range pieces(argsText(name, code), 11) {
				if trip, ok := g.feed([]byte(ev(p))); ok {
					t.Fatalf("%s, %s: tripped %+v", name, what, trip)
				}
			}
		}
	}
	for _, field := range []string{"content", "reasoning_content"} {
		g := &loopGuard{}
		for i := 0; i < 2*argsBlankMost/8; i++ {
			if trip, ok := g.feed([]byte(chatEvent(field, "        "))); ok {
				t.Fatalf("blank %s read as a call's: %+v", field, trip)
			}
		}
	}
}

// The reporter's route: Pi on /v1/responses, gpt on a Codex account,
// the ChatGPT backend writing codemode's arguments into blank space. The
// agent gets the call so far and then the stream's error, which says
// what happened, within argsBlankMost of the blank space and a read
// more; the backend's request is let go; nothing rests; usage keeps it
// as reply_loop. Before, the reply ran on for millions of characters
// until the agent gave up (499).
func TestBlankArgumentsEndTheReply(t *testing.T) {
	for _, custom := range []bool{false, true} {
		name := "function"
		if custom {
			name = "custom"
		}
		t.Run(name, func(t *testing.T) {
			var sent atomic.Int64
			letGo := make(chan bool, 1)
			codexUpstreamAt(t, func(w http.ResponseWriter, r *http.Request) {
				flusher := w.(http.Flusher)
				send := func(s string) bool {
					if _, err := w.Write([]byte(s)); err != nil {
						return false
					}
					flusher.Flush()
					return r.Context().Err() == nil
				}
				item := `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"codemode","arguments":""}`
				ev := blankEvents["responses function"]
				lead := argsText("responses function", codemodeStart)
				if custom {
					item = `{"type":"custom_tool_call","id":"ctc_1","call_id":"call_1","name":"codemode","input":""}`
					ev = blankEvents["responses custom"]
					lead = codemodeStart
				}
				send(`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.1-sol"}}` + "\n\n")
				send(`data: {"type":"response.output_item.added","output_index":1,"item":` + item + `}` + "\n\n")
				send(ev(lead))
				// at most 4 million characters, past the reporter's
				for i := 0; sent.Load() < 4<<20; i++ {
					p := blankPiece(i)
					if !custom {
						b, _ := json.Marshal(p)
						p = string(b[1 : len(b)-1])
					}
					sent.Add(int64(len(p)))
					if !send(ev(p)) {
						letGo <- true
						return
					}
				}
				letGo <- false
			})
			server := httptest.NewServer(New().Handler())
			t.Cleanup(server.Close)
			got := askStream(t, server.URL+"/v1/responses", `{"model":"codex/gpt-6.1-sol","stream":true,"input":"list the files","tools":[{"type":"function","name":"codemode","parameters":{"type":"object","properties":{"code":{"type":"string"}}}}]}`)
			if !strings.Contains(got, `"type":"response.failed"`) || !strings.Contains(got, "stuck writing blank space") || strings.Contains(got, `"type":"response.completed"`) {
				t.Fatalf("the stream doesn't end with the guard's error:\n%s", got[max(len(got)-1500, 0):])
			}
			if !strings.Contains(got, "tools.read") {
				t.Fatal("the call's code before the blank space didn't reach the agent")
			}
			select {
			case gone := <-letGo:
				if !gone {
					t.Fatalf("the backend's request was not let go (%d characters sent)", sent.Load())
				}
			case <-time.After(30 * time.Second):
				t.Fatal("the backend's request was not let go")
			}
			// what reached the agent of the blank space is argsBlankMost
			// and at most one read of the backend's stream more, however
			// far the backend got ahead of the gateway (#1443)
			if n := blankSent(t, got); n < argsBlankMost-1 || n > argsBlankMost+(64<<10) {
				t.Fatalf("%d characters of blank space reached the agent", n)
			}
			restingUntil.Lock()
			rests := len(restingUntil.m)
			restingUntil.Unlock()
			if rests != 0 {
				t.Fatal("an account rests for its model's blank space")
			}
			var rec usage.Record
			for i := 0; i < 50; i++ {
				if recs := usage.Load(time.Time{}); len(recs) > 0 {
					rec = recs[len(recs)-1]
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if rec.ErrType != loopErrType || !strings.Contains(rec.Error, "blank space") {
				t.Fatalf("usage record %+v", rec)
			}
		})
	}
}

// blankSent counts the blank characters in the arguments the agent got.
func blankSent(t *testing.T, got string) int {
	t.Helper()
	// a JSON string's escapes of blank space are one character each
	unescape := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r")
	n := 0
	for _, ev := range strings.Split(got, "\n\n") {
		_, _, args, _ := eventSays([]byte(ev + "\n\n"))
		for _, c := range unescape.Replace(args) {
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				n++
			}
		}
	}
	return n
}

// The notice is told apart from an upstream's error in every language, as
// the other loop notices are.
func TestBlankNoticeIsTheGuards(t *testing.T) {
	for lang := range loopNotices {
		msg := loopTrip{blank: true, window: argsBlankMost}.message(lang)
		if !loopGuardMessage(msg) {
			t.Fatalf("%s: %q not taken for the guard's", lang, msg)
		}
		if strings.Contains(msg, "%!") || !strings.Contains(msg, "32768") {
			t.Fatalf("%s: %q", lang, msg)
		}
	}
}

// #10792: sustained exact non-whitespace repetition inside streamed tool
// call arguments (both raw custom_tool_call_input and JSON function args)
// trips the guard on every protocol, while short inputs and non-repeating
// or non-word content pass through.
func TestLoopGuardFindsRepetitiveNonBlankArguments(t *testing.T) {
	for name, ev := range blankEvents {
		t.Run(name+"/repeated-line", func(t *testing.T) {
			g := &loopGuard{}
			if _, ok := g.feed([]byte(ev(argsText(name, "hello\n")))); ok {
				t.Fatal("short greeting tripped")
			}
			line := "repeat the same sentence.\n"
			chunk := line
			if jsonArgs(name) {
				b, _ := json.Marshal(line)
				chunk = string(b[1 : len(b)-1])
			}
			var trip loopTrip
			var found bool
			for range 2500 {
				if trip, found = g.feed([]byte(ev(chunk))); found {
					break
				}
			}
			if !found {
				t.Fatalf("%s: 2500 repeated non-blank lines were not caught", name)
			}
			if !trip.tool || trip.blank || trip.reasoning || trip.cycle != 1 || trip.window < argCycleMinLines {
				t.Fatalf("%s: unexpected trip %+v", name, trip)
			}
		})
		t.Run(name+"/repeated-block", func(t *testing.T) {
			g := &loopGuard{}
			block := "step one: read file\nstep two: parse json\nstep three: retry call\nstep four: log status\n"
			chunk := block
			if jsonArgs(name) {
				b, _ := json.Marshal(block)
				chunk = string(b[1 : len(b)-1])
			}
			if _, ok := g.feed([]byte(ev(argsText(name, "")))); ok {
				t.Fatal("prefix tripped")
			}
			var trip loopTrip
			var found bool
			for range 400 {
				if trip, found = g.feed([]byte(ev(chunk))); found {
					break
				}
			}
			if !found || !trip.tool || trip.cycle != 4 {
				t.Fatalf("%s: multi-line block trip = %+v, found=%v", name, trip, found)
			}
		})
		t.Run(name+"/run-on-without-newlines", func(t *testing.T) {
			g := &loopGuard{}
			piece := "repeat the same sentence. "
			chunk := piece
			if jsonArgs(name) {
				b, _ := json.Marshal(piece)
				chunk = string(b[1 : len(b)-1])
			}
			if _, ok := g.feed([]byte(ev(argsText(name, "")))); ok {
				t.Fatal("prefix tripped")
			}
			var trip loopTrip
			var found bool
			for range 1200 {
				if trip, found = g.feed([]byte(ev(chunk))); found {
					break
				}
			}
			if !found || !trip.tool || !trip.runOn || trip.window < argRunOnUnits*unitMost {
				t.Fatalf("%s: unbroken run-on trip = %+v, found=%v", name, trip, found)
			}
		})
	}
	for lang := range loopNotices {
		for _, trip := range []loopTrip{
			{tool: true, window: 656, cycle: 1},
			{tool: true, runOn: true, window: 16384, units: []string{"repeat"}},
		} {
			msg := trip.message(lang)
			if !loopGuardMessage(msg) || !magpieSaid(msg) || strings.Contains(msg, "%!") {
				t.Fatalf("%s: bad tool loop notice %q", lang, msg)
			}
		}
	}
}

// Separate tool calls in one Anthropic response must not share argRepeatRun
// state (#10808); a single call that loops still trips even if its argument
// text literally mentions "content_block_stop".
func TestLoopGuardArgLoopResetsAcrossAnthropicToolCalls(t *testing.T) {
	line := "repeat the exact same forty byte line!!\n"
	enc, _ := json.Marshal(line)
	chunk := string(enc[1 : len(enc)-1])
	ev := blankEvents["anthropic"]

	g := &loopGuard{}
	for call := range 2 {
		if _, ok := g.feed([]byte(fmt.Sprintf("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":{\"type\":\"tool_use\",\"id\":\"tu_%d\",\"name\":\"write\",\"input\":{}}}\n\n", call, call))); ok {
			t.Fatalf("call %d start tripped", call)
		}
		if _, ok := g.feed([]byte(ev(`{"code":"`))); ok {
			t.Fatalf("call %d prefix tripped", call)
		}
		for range 300 {
			if trip, ok := g.feed([]byte(ev(chunk))); ok {
				t.Fatalf("call %d tripped below threshold: %+v", call, trip)
			}
		}
		if _, ok := g.feed([]byte(fmt.Sprintf("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":%d}\n\n", call))); ok {
			t.Fatalf("call %d stop tripped", call)
		}
	}

	// Single call looping with literal "content_block_stop" inside payload still trips.
	g2 := &loopGuard{}
	decoy := "content_block_stop repeated line value!\n"
	dEnc, _ := json.Marshal(decoy)
	dChunk := string(dEnc[1 : len(dEnc)-1])
	var tripped bool
	for range 700 {
		if trip, ok := g2.feed([]byte(ev(dChunk))); ok && trip.tool {
			tripped = true
			break
		}
	}
	if !tripped {
		t.Fatal("single looping Anthropic tool call containing literal content_block_stop did not trip")
	}
}

// Separate tool calls in one Responses stream reset argRepeatRun at item /
// argument completion boundaries (#10808).
func TestLoopGuardArgLoopResetsAcrossResponsesToolCalls(t *testing.T) {
	line := "repeat the exact same forty byte line!!\n"
	enc, _ := json.Marshal(line)
	chunk := string(enc[1 : len(enc)-1])
	ev := blankEvents["responses function"]

	g := &loopGuard{}
	for call := range 2 {
		if _, ok := g.feed([]byte(fmt.Sprintf("event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"output_index\":%d,\"item\":{\"type\":\"function_call\",\"id\":\"fc_%d\",\"name\":\"write\"}}\n\n", call, call))); ok {
			t.Fatalf("call %d added tripped", call)
		}
		if _, ok := g.feed([]byte(ev(`{"code":"`))); ok {
			t.Fatalf("call %d prefix tripped", call)
		}
		for range 300 {
			if trip, ok := g.feed([]byte(ev(chunk))); ok {
				t.Fatalf("call %d tripped below threshold: %+v", call, trip)
			}
		}
		if _, ok := g.feed([]byte(fmt.Sprintf("event: response.function_call_arguments.done\ndata: {\"type\":\"response.function_call_arguments.done\",\"output_index\":%d,\"arguments\":\"\"}\n\n", call))); ok {
			t.Fatalf("call %d done tripped", call)
		}
	}
}

// Interleaved Chat Completions parallel tool_calls[].index streams track
// repetition independently (#10808): two calls of 300 lines each stay safe,
// while one call reaching 600 repeated lines still trips even interleaved.
func TestLoopGuardArgLoopIsolatesChatToolCallIndices(t *testing.T) {
	line := "repeat the exact same forty byte line!!\n"
	enc, _ := json.Marshal(line)
	chunk := string(enc[1 : len(enc)-1])
	chatIdx := func(idx int, arg string) []byte {
		b, _ := json.Marshal(arg)
		return []byte(fmt.Sprintf(`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"function":{"arguments":%s}}]}}]}`+"\n\n", idx, b))
	}

	g := &loopGuard{}
	_, _ = g.feed(chatIdx(0, `{"a":"`))
	_, _ = g.feed(chatIdx(1, `{"b":"`))
	for range 300 {
		if trip, ok := g.feed(chatIdx(0, chunk)); ok {
			t.Fatalf("index 0 tripped below threshold: %+v", trip)
		}
		if trip, ok := g.feed(chatIdx(1, chunk)); ok {
			t.Fatalf("index 1 tripped below threshold: %+v", trip)
		}
	}

	// One looping parallel tool call (index 1) still trips when interleaved with index 0.
	g2 := &loopGuard{}
	var tripped bool
	for i := range 700 {
		if i < 10 {
			_, _ = g2.feed(chatIdx(0, fmt.Sprintf("unique line %d\n", i)))
		}
		if trip, ok := g2.feed(chatIdx(1, chunk)); ok && trip.tool {
			tripped = true
			break
		}
	}
	if !tripped {
		t.Fatal("interleaved looping Chat tool call index 1 did not trip")
	}
}
