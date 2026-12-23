package gateway

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// listedCall is a call as a reply lists it, asked with args (JSON).
func listedCall(n int, status, args string) string {
	return fmt.Sprintf(`{"id":"fc_%d","type":"function_call","status":%q,"call_id":"call_%d","name":"exec_command","arguments":%s}`, n, status, n, args)
}

// endedWith is a response.completed listing items.
func endedWith(items ...string) string {
	return `{"type":"response.completed","sequence_number":{n},"response":{"id":"resp_1","status":"completed","error":null,"incomplete_details":null,"output":[` + strings.Join(items, ",") + `]}}`
}

// deltasJoined is lines with each item's deltas as one, without the logprobs
// OpenAI's have.
func deltasJoined(t *testing.T, evs []map[string]any) (out []map[string]any) {
	t.Helper()
	for _, e := range evs {
		delete(e, "sequence_number")
		d, delta := e["delta"].(string)
		if delta {
			delete(e, "logprobs")
			if last := len(out) - 1; last >= 0 && out[last]["type"] == e["type"] && out[last]["output_index"] == e["output_index"] {
				out[last]["delta"] = out[last]["delta"].(string) + d
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// Looking into #11235 (jinpwng): a message or a call that is only in
// response.completed is given to the client as a reply streams it. A
// client reads the events: Infinitary refused such a reply as empty, and
// the call never ran in Codex.
func TestListedOnlyIsStreamed(t *testing.T) {
	text, call1, call2 := endedLines[1:8], endedLines[8:13], endedLines[13:17]
	const reasoning = `{"id":"rs_1","type":"reasoning","summary":[]}`
	at := func(lines []string, from, to int) (out []string) {
		for _, l := range lines {
			out = append(out, strings.Replace(l, fmt.Sprintf(`"output_index":%d`, from), fmt.Sprintf(`"output_index":%d`, to), 1))
		}
		return out
	}
	begin := endedLines[:1]
	cutOff := listedCall(2, "completed", `"{\"n\":123"`)
	for name, c := range map[string]struct {
		lines, want []string
		listed, cut int
	}{
		"the whole reply": {slices.Concat(begin, []string{endedLast}), endedLines, 4, 0},
		"two calls, one with its arguments cut off": {
			slices.Concat(begin, text, []string{endedWith(endedMessage, endedCall1, cutOff)}),
			slices.Concat(begin, text, call1, []string{endedWith(endedMessage, endedCall1, cutOff)}), 1, 1},
		"the one cut off first": {
			slices.Concat(begin, text, []string{endedWith(endedMessage, cutOff, endedCall1)}),
			slices.Concat(begin, text, at(call1, 1, 2), []string{endedWith(endedMessage, cutOff, endedCall1)}), 1, 1},
		"a call listed as cut short": {
			slices.Concat(begin, text, []string{endedWith(endedMessage, listedCall(1, "incomplete", `"{\"cmd\":\"ls\"}"`), endedCall2)}),
			slices.Concat(begin, text, call2, []string{endedWith(endedMessage, listedCall(1, "incomplete", `"{\"cmd\":\"ls\"}"`), endedCall2)}), 1, 1},
		"one call twice": {
			slices.Concat(begin, text, []string{endedWith(endedMessage, endedCall1, endedCall1)}),
			slices.Concat(begin, text, call1, []string{endedWith(endedMessage, endedCall1, endedCall1)}), 1, 1},
		"its place taken by the text": {
			slices.Concat(begin, at(text, 0, 1), []string{endedWith(endedMessage, endedCall1)}),
			slices.Concat(begin, at(text, 0, 1), at(call1, 1, 2), []string{endedWith(endedMessage, endedCall1)}), 1, 0},
		"the text, its call streamed": {
			slices.Concat(begin, call1, []string{endedWith(endedMessage, endedCall1)}),
			slices.Concat(begin, call1, text, []string{endedWith(endedMessage, endedCall1)}), 1, 0},
		"the text, its call streamed and never ended": {
			slices.Concat(begin, call1[:2], []string{endedWith(endedMessage, listedCall(1, "completed", `"{\"cmd\":"`), endedCall2)}),
			slices.Concat(begin, call1[:2], text, []string{endedWith(endedMessage, listedCall(1, "completed", `"{\"cmd\":"`), endedCall2)}), 1, 0},
		// what isn't known to be missing, or isn't whole, is left as it came
		"a call streamed, another listed too":   {slices.Concat(begin, text, call1, []string{endedWith(endedMessage, endedCall1, endedCall2)}), nil, 0, 0},
		"text streamed, other text listed":      {slices.Concat(begin, text, []string{endedWith(strings.ReplaceAll(endedMessage, "Reading", "Wrote"))}), nil, 0, 0},
		"only a thought":                        {slices.Concat(begin, []string{endedWith(reasoning)}), nil, 0, 0},
		"an empty message":                      {slices.Concat(begin, []string{endedWith(strings.Replace(endedMessage, `Reading \"it\" <now>\n`, "", 1))}), nil, 0, 0},
		"a call named in the text":              {slices.Concat(begin, text, []string{endedWith(strings.Replace(endedMessage, `<now>`, `\"function_call\"`, 1))}), nil, 0, 0},
		"a custom tool's input, not said whole": {slices.Concat(begin, text, []string{endedWith(endedMessage, strings.Replace(endedCustom, `"status":"completed",`, "", 1))}), nil, 0, 1},
		"a call with no name":                   {slices.Concat(begin, text, []string{endedWith(endedMessage, strings.Replace(endedCall1, `"exec_command"`, `""`, 1))}), nil, 0, 1},
		"a call with no id":                     {slices.Concat(begin, text, []string{endedWith(endedMessage, strings.Replace(endedCall1, `"call_1"`, `""`, 1))}), nil, 0, 1},
		"failed":                                {slices.Concat(begin, []string{strings.Replace(endedLast, "response.completed", "response.failed", 1)}), nil, 0, 0},
		"incomplete":                            {slices.Concat(begin, []string{strings.Replace(endedLast, "response.completed", "response.incomplete", 1)}), nil, 0, 0},
		"completed, cut at its length":          {slices.Concat(begin, []string{strings.Replace(endedLast, `"incomplete_details":null`, `"incomplete_details":{"reason":"max_output_tokens"}`, 1)}), nil, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			in := unendedStream(c.lines)
			tidy := &unendedTidy{}
			got := string(append(tidy.write([]byte(in)), tidy.flush()...))
			if tidy.listed != c.listed || tidy.cut != c.cut {
				t.Errorf("gave %d items and left out %d, want %d and %d", tidy.listed, tidy.cut, c.listed, c.cut)
			}
			for _, step := range []int{1, 97} {
				if again := throughEnds(in, step); again != got {
					t.Fatalf("written %d bytes at a time:\n%s\nwant\n%s", step, again, got)
				}
			}
			if c.want == nil {
				if got != in {
					t.Errorf("got\n%s\nwant it as it came\n%s", got, in)
				}
				return
			}
			evs := eventsIn(t, got)
			for i, e := range evs {
				if fmt.Sprint(e["sequence_number"]) != fmt.Sprint(i) {
					t.Errorf("event %d is numbered %v", i, e["sequence_number"])
				}
			}
			if g, w := deltasJoined(t, evs), deltasJoined(t, eventsIn(t, unendedStream(c.want))); !reflect.DeepEqual(g, w) {
				t.Errorf("got\n%s\nwant\n%s", got, unendedStream(c.want))
			}
		})
	}
}

// A stream that numbers no event and names none in an event: line gets
// events of the same kind.
func TestListedOnlyWritesAsTheStreamDoes(t *testing.T) {
	var in strings.Builder
	for _, l := range []string{endedLines[0], endedWith(endedMessage, endedCall1)} {
		fmt.Fprintf(&in, "data: %s\n\n", strings.Replace(l, `"sequence_number":{n},`, "", 1))
	}
	got := throughEnds(in.String(), 64)
	if strings.Contains(got, "event:") || strings.Contains(got, "sequence_number") {
		t.Errorf("got\n%s", got)
	}
	if n := strings.Count(got, `"type":"response.output_item.done"`); n != 2 {
		t.Errorf("%d items ended, want 2:\n%s", n, got)
	}
}

// The call only the last event had reaches the agent, the one cut off
// there doesn't, and the log says so. A ChatGPT account's reply isn't
// looked at.
func TestListedOnlyCallReachesTheClient(t *testing.T) {
	fresh(t)
	logged := catchLog(t)
	var lines []string
	for i, l := range slices.Concat(endedLines[:8], []string{endedWith(endedMessage, listedCall(1, "completed", `"{\"cmd\":\"secret-path\"}"`), listedCall(2, "completed", `"{\"cmd\":"`))}) {
		lines = append(lines, strings.Replace(l, "{n}", fmt.Sprint(i), 1))
	}
	responsesCallsUpstream(t, lines)
	want := []string{"message <nil> <nil><nil>", `function_call call_1 {"cmd":"secret-path"}<nil>`}
	if got := endedFor(t, "up/gpt-5.5"); !slices.Equal(got, want) {
		t.Errorf("ended\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if l := logged.String(); !strings.Contains(l, "up listed 1 item(s) of a reply for gpt-5.5 only in its last event") || !strings.Contains(l, "1 call(s) there weren't whole") || strings.Contains(l, "secret-path") {
		t.Errorf("logged %q", l)
	}

	codexUpstreamAt(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range lines {
			io.WriteString(w, eventLine(l))
		}
	})
	if got := endedFor(t, "codex/gpt-6.1-sol"); !slices.Equal(got, want[:1]) {
		t.Errorf("a ChatGPT account's reply was given ends for %v", got)
	}
}

// What a well-formed reply says goes on as it came, a tool's name in its
// text too: only its list is asked for a call, and only when one is named.
func TestListedOnlyLooksOnlyWhenNamed(t *testing.T) {
	tidy := &unendedTidy{message: true}
	if tidy.names([]byte(endedWith(endedMessage))) {
		t.Error("a reply of text alone was taken to list a call")
	}
	for _, item := range []string{endedCall1, endedCustom} {
		if !tidy.names([]byte(endedWith(endedMessage, item))) {
			t.Errorf("not seen: %s", gjson.Get(item, "type").Str)
		}
		searched := `{"id":"ws_1","type":"web_search_call","status":"completed"}`
		if tidy.names([]byte(endedWith(endedMessage, searched))) {
			t.Error("the vendor's own search was taken for a call")
		}
		if !tidy.names([]byte(endedWith(searched, item))) {
			t.Errorf("not seen after a search: %s", gjson.Get(item, "type").Str)
		}
	}
}
