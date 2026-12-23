package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// A reply as OpenAI streams it: a message, two calls and a custom tool's,
// each ended. {n} is the event's number, put in by unendedStream.
var endedLines = []string{
	`{"type":"response.created","sequence_number":{n},"response":{"id":"resp_1","status":"in_progress","output":[]}}`,
	`{"type":"response.output_item.added","sequence_number":{n},"output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","status":"in_progress","content":[]}}`,
	`{"type":"response.content_part.added","sequence_number":{n},"item_id":"msg_1","output_index":0,"content_index":0,"part":{"type":"output_text","annotations":[],"text":""}}`,
	`{"type":"response.output_text.delta","sequence_number":{n},"item_id":"msg_1","output_index":0,"content_index":0,"delta":"Reading \"it"}`,
	`{"type":"response.output_text.delta","sequence_number":{n},"item_id":"msg_1","output_index":0,"content_index":0,"delta":"\" <now>\n"}`,
	`{"type":"response.output_text.done","sequence_number":{n},"item_id":"msg_1","output_index":0,"content_index":0,"text":"Reading \"it\" <now>\n","logprobs":[]}`,
	`{"type":"response.content_part.done","sequence_number":{n},"item_id":"msg_1","output_index":0,"content_index":0,"part":{"type":"output_text","annotations":[],"text":"Reading \"it\" <now>\n"}}`,
	`{"type":"response.output_item.done","sequence_number":{n},"output_index":0,"item":` + endedMessage + `}`,
	`{"type":"response.output_item.added","sequence_number":{n},"output_index":1,"item":{"id":"fc_1","type":"function_call","status":"in_progress","call_id":"call_1","name":"exec_command","arguments":""}}`,
	`{"type":"response.function_call_arguments.delta","sequence_number":{n},"item_id":"fc_1","output_index":1,"delta":"{\"cmd\":"}`,
	`{"type":"response.function_call_arguments.delta","sequence_number":{n},"item_id":"fc_1","output_index":1,"delta":"\"ls\"}"}`,
	`{"type":"response.function_call_arguments.done","sequence_number":{n},"item_id":"fc_1","output_index":1,"arguments":"{\"cmd\":\"ls\"}"}`,
	`{"type":"response.output_item.done","sequence_number":{n},"output_index":1,"item":` + endedCall1 + `}`,
	`{"type":"response.output_item.added","sequence_number":{n},"output_index":2,"item":{"id":"fc_2","type":"function_call","status":"in_progress","call_id":"call_2","name":"exec_command","arguments":""}}`,
	`{"type":"response.function_call_arguments.delta","sequence_number":{n},"item_id":"fc_2","output_index":2,"delta":"{\"n\":12345678901234567890}"}`,
	`{"type":"response.function_call_arguments.done","sequence_number":{n},"item_id":"fc_2","output_index":2,"arguments":"{\"n\":12345678901234567890}"}`,
	`{"type":"response.output_item.done","sequence_number":{n},"output_index":2,"item":` + endedCall2 + `}`,
	`{"type":"response.output_item.added","sequence_number":{n},"output_index":3,"item":{"id":"ctc_1","type":"custom_tool_call","status":"in_progress","call_id":"call_3","name":"apply_patch","input":""}}`,
	`{"type":"response.custom_tool_call_input.delta","sequence_number":{n},"item_id":"ctc_1","output_index":3,"delta":"*** Begin"}`,
	`{"type":"response.custom_tool_call_input.done","sequence_number":{n},"item_id":"ctc_1","output_index":3,"input":"*** Begin"}`,
	`{"type":"response.output_item.done","sequence_number":{n},"output_index":3,"item":` + endedCustom + `}`,
	endedLast,
}

const (
	endedMessage = `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","annotations":[],"text":"Reading \"it\" <now>\n"}]}`
	endedCall1   = `{"id":"fc_1","type":"function_call","status":"completed","call_id":"call_1","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"}`
	endedCall2   = `{"id":"fc_2","type":"function_call","status":"completed","call_id":"call_2","name":"exec_command","arguments":"{\"n\":12345678901234567890}"}`
	endedCustom  = `{"id":"ctc_1","type":"custom_tool_call","status":"completed","call_id":"call_3","name":"apply_patch","input":"*** Begin"}`
	endedLast    = `{"type":"response.completed","sequence_number":{n},"response":{"id":"resp_1","status":"completed","error":null,"incomplete_details":null,"output":[` +
		endedMessage + `,` + endedCall1 + `,` + endedCall2 + `,` + endedCustom + `],"usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}}`
)

// unendedStream is lines as a stream, numbered in their order, with event:
// lines as OpenAI has them.
func unendedStream(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		l = strings.Replace(l, "{n}", fmt.Sprint(i), 1)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", gjson.Get(l, "type").Str, l)
	}
	return b.String()
}

func without(lines []string, drop func(e gjson.Result) bool) []string {
	return slices.DeleteFunc(slices.Clone(lines), func(l string) bool {
		return drop(gjson.Parse(strings.Replace(l, "{n}", "0", 1)))
	})
}

// ending says whether an event ends an item, or a part of one.
func ending(e gjson.Result) bool { return strings.HasSuffix(e.Get("type").Str, ".done") }

// throughEnds is stream through an unendedTidy, step bytes a write.
func throughEnds(stream string, step int) string {
	t := &unendedTidy{}
	var got []byte
	for i := 0; i < len(stream); i += step {
		b := []byte(stream[i:min(i+step, len(stream))])
		got = append(got, t.write(b)...)
		clear(b) // the caller's buffer is read again for its next write
	}
	return string(append(got, t.flush()...))
}

// eventsIn is each event of a stream, decoded, its event: line checked
// against its type.
func eventsIn(t *testing.T, stream string) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := readSSE(strings.NewReader(stream), func(name, data string) error {
		var m map[string]any
		d := json.NewDecoder(strings.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&m); err != nil {
			return fmt.Errorf("%w: %s", err, data)
		}
		if name != "" && name != m["type"] {
			t.Errorf("event %s holds a %v", name, m["type"])
		}
		out = append(out, m)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// jinpwng on #11235: Infinitary refuses a reply with a call its stream
// never ended, and Codex never runs it. What the vendor left open is ended
// before response.completed, event for event as OpenAI ends it.
func TestUnendedItemsAreEnded(t *testing.T) {
	last := len(endedLines) - 1
	bare := strings.Replace(endedLast, `"output":[`+endedMessage+`,`+endedCall1+`,`+endedCall2+`,`+endedCustom+`],`, "", 1)
	otherIDs := endedLast
	for _, id := range []string{"msg_1", "fc_1", "fc_2", "ctc_1"} {
		otherIDs = strings.Replace(otherIDs, `"id":"`+id+`"`, `"id":"`+id+`_z"`, 1)
	}
	noDones := func(last string) []string {
		return append(without(endedLines[:len(endedLines)-1], ending), last)
	}
	sorted := func(evs []map[string]any) (out []string) {
		for _, e := range evs {
			delete(e, "sequence_number")
			if e["type"] == "response.completed" {
				continue
			}
			b, _ := json.Marshal(e)
			out = append(out, string(b))
		}
		slices.Sort(out)
		return out
	}
	for name, c := range map[string]struct {
		lines []string
		// want is what the client gets in all; ordered when what was left
		// out was the stream's last, so that it comes back in its place
		want    []string
		ordered bool
	}{
		"the last call never ended":           {slices.Delete(slices.Clone(endedLines), last-1, last), endedLines, true},
		"its input never said done either":    {slices.Delete(slices.Clone(endedLines), last-2, last), endedLines, true},
		"nothing ended":                       {noDones(endedLast), endedLines, false},
		"nothing ended, other ids at the end": {noDones(otherIDs), nil, false},
		"only the calls' items never ended": {without(endedLines, func(e gjson.Result) bool {
			return e.Get("type").Str == "response.output_item.done" && e.Get("item.type").Str == "function_call"
		}), endedLines, false},
		"nothing ended nor listed": {noDones(bare), without(endedLines, func(e gjson.Result) bool {
			// how much of a custom tool's input came can't be told
			return ending(e) && e.Get("output_index").Int() == 3
		}), false},
		"nothing listed, the inputs said done": {append(without(endedLines[:last], func(e gjson.Result) bool {
			return e.Get("type").Str == "response.output_item.done"
		}), bare), endedLines, false},
	} {
		t.Run(name, func(t *testing.T) {
			in := unendedStream(c.lines)
			got := throughEnds(in, 97)
			for _, step := range []int{1, len(in)} {
				if again := throughEnds(in, step); again != got {
					t.Fatalf("written %d bytes at a time:\n%s\nwant\n%s", step, again, got)
				}
			}
			evs := eventsIn(t, got)
			for i, e := range evs {
				if fmt.Sprint(e["sequence_number"]) != fmt.Sprint(i) {
					t.Errorf("event %d is numbered %v", i, e["sequence_number"])
				}
			}
			if evs[len(evs)-1]["type"] != "response.completed" {
				t.Errorf("the reply ends with %v", evs[len(evs)-1]["type"])
			}
			if c.want == nil {
				// every item ended, its call_id the one it was added with
				var ended []string
				for _, e := range evs {
					if item, ok := e["item"].(map[string]any); ok && e["type"] == "response.output_item.done" {
						ended = append(ended, fmt.Sprintf("%v %v", e["output_index"], item["call_id"]))
					}
				}
				if want := []string{"0 <nil>", "1 call_1", "2 call_2", "3 call_3"}; !slices.Equal(ended, want) {
					t.Errorf("ended %v, want %v", ended, want)
				}
				return
			}
			want := eventsIn(t, unendedStream(c.want))
			if c.ordered && !reflect.DeepEqual(evs, want) {
				t.Errorf("got\n%s\nwant\n%s", got, unendedStream(c.want))
			}
			if g, w := sorted(evs), sorted(want); !slices.Equal(g, w) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(g, "\n"), strings.Join(w, "\n"))
			}
		})
	}
}

// A stream that ends its items goes on byte for byte, however it is
// written, and so does one whose open items can't be told whole: a call
// cut short must not look finished.
func TestUnendedLeavesTheRest(t *testing.T) {
	last := len(endedLines) - 1
	open := func(end string) []string {
		return append(without(endedLines[:last], func(e gjson.Result) bool {
			return ending(e) && e.Get("output_index").Int() > 0
		}), end)
	}
	as := func(typ, old, new string) string {
		return strings.Replace(strings.Replace(endedLast, "response.completed", typ, 1), old, new, 1)
	}
	cut := func(s string) string {
		s = strings.Replace(s, endedCall1+",", strings.Replace(endedCall1, `"completed"`, `"incomplete"`, 1)+",", 1)
		return strings.Replace(s, `\"ls\"}`, `\"l`, 1)
	}
	// a message that ended, then a call
	oneCall := func(args, end string) []string {
		return append(slices.Clone(endedLines[:9]),
			`{"type":"response.function_call_arguments.delta","sequence_number":{n},"item_id":"fc_1","output_index":1,"delta":`+args+`}`, end)
	}
	const (
		noOutput = `{"type":"response.completed","sequence_number":{n},"response":{"id":"resp_1","status":"completed"}}`
		done     = `"id":"resp_1","status":"completed"`
	)
	for name, lines := range map[string][]string{
		"well formed":                     endedLines,
		"nothing after the calls":         open(`{"type":"response.in_progress","sequence_number":{n},"response":{"id":"resp_1"}}`),
		"failed":                          open(as("response.failed", done, `"id":"resp_1","status":"failed"`)),
		"incomplete":                      open(as("response.incomplete", done, `"id":"resp_1","status":"incomplete"`)),
		"cancelled":                       open(as("response.cancelled", done, `"id":"resp_1","status":"cancelled"`)),
		"completed, its status not so":    open(as("response.completed", done, `"id":"resp_1","status":"incomplete"`)),
		"completed, cut at its length":    open(as("response.completed", `"incomplete_details":null`, `"incomplete_details":{"reason":"max_output_tokens"}`)),
		"completed, with an error":        open(as("response.completed", `"error":null`, `"error":{"code":"server_error"}`)),
		"arguments cut":                   oneCall(`"{\"cmd\":\"l"`, noOutput),
		"arguments not an object":         oneCall(`"12"`, noOutput),
		"no arguments":                    {endedLines[0], endedLines[8], noOutput},
		"arguments cut, and listed so":    oneCall(`"{\"cmd\":\"l"`, cut(endedLast)),
		"a custom tool's input, half way": {endedLines[0], endedLines[17], endedLines[18], noOutput},
		"two calls in one place": append(slices.Clone(endedLines[:9]), strings.Replace(endedLines[13], `"output_index":2`, `"output_index":1`, 1),
			endedLines[9], endedLines[10], endedLast),
	} {
		t.Run(name, func(t *testing.T) {
			for form, in := range map[string]string{
				"as OpenAI writes it": unendedStream(lines),
				"no event lines":      strings.ReplaceAll(unendedStream(lines), "\ndata: ", "\ndata:"),
				"CRLF":                strings.ReplaceAll(unendedStream(lines), "\n", "\r\n"),
				"no last blank line":  ": hello\n\n" + strings.TrimSuffix(unendedStream(lines), "\n\n"),
			} {
				for _, step := range []int{1, 7, 64, len(in)} {
					if got := throughEnds(in, step); got != in {
						t.Fatalf("%s, written %d bytes at a time:\n%s\nwant\n%s", form, step, got, in)
					}
				}
			}
		})
	}
}

// endedFor is the items a client was given as done, asking model.
func endedFor(t *testing.T, model string) (out []string) {
	t.Helper()
	code, body := post(t, "/v1/responses", `{"model":"`+model+`","stream":true,"input":"go","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}}]}`)
	if code != 200 || !strings.Contains(body, "response.completed") {
		t.Fatalf("status %d: %s", code, body)
	}
	for _, e := range eventsIn(t, body) {
		if item, ok := e["item"].(map[string]any); ok && e["type"] == "response.output_item.done" {
			out = append(out, fmt.Sprintf("%v %v %v%v", item["type"], item["call_id"], item["arguments"], item["input"]))
		}
	}
	return out
}

// A vendor's reply is mended on its way to the client. A ChatGPT account's
// isn't looked at: the backend ends every item itself.
func TestUnendedCallIsEndedForTheClient(t *testing.T) {
	fresh(t)
	var lines []string
	for i, l := range without(endedLines, ending) {
		lines = append(lines, strings.Replace(l, "{n}", fmt.Sprint(i), 1))
	}
	responsesCallsUpstream(t, lines)
	want := []string{"message <nil> <nil><nil>", `function_call call_1 {"cmd":"ls"}<nil>`, `function_call call_2 {"n":12345678901234567890}<nil>`, "custom_tool_call call_3 <nil>*** Begin"}
	if got := endedFor(t, "up/gpt-5.5"); !slices.Equal(got, want) {
		t.Errorf("ended\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	codexUpstreamAt(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range lines {
			io.WriteString(w, eventLine(l))
		}
	})
	if got := endedFor(t, "codex/gpt-6.1-sol"); len(got) != 0 {
		t.Errorf("a ChatGPT account's reply was given ends for %v", got)
	}
}

// BenchmarkUnendedLarge is a 24 MB reply, streamed 1 KB a delta and listed
// whole in response.completed, through the stage: well formed, and with
// its message never ended.
func BenchmarkUnendedLarge(b *testing.B) {
	const size, chunk = 24 << 20, 1 << 10
	text := strings.Repeat("0123456789abcde ", chunk/16)
	var s bytes.Buffer
	for _, l := range endedLines[1:3] {
		s.WriteString(unendedStream([]string{l}))
	}
	for range size / chunk {
		fmt.Fprintf(&s, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"%s\"}\n\n", text)
	}
	item := `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","annotations":[],"text":"` + strings.Repeat(text, size/chunk) + `"}]}`
	done := "event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":" + item + "}\n\n"
	last := "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"output\":[" + item + "]}}\n\n"
	for name, stream := range map[string]string{"ended": s.String() + done + last, "never ended": s.String() + last} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			in := []byte(stream)
			for b.Loop() {
				t := &unendedTidy{}
				for i := 0; i < len(in); i += 32 << 10 {
					t.write(in[i:min(i+32<<10, len(in))])
				}
				t.flush()
				t.buf.free()
			}
		})
	}
}
