package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/testenv"
)

func madeChatItem(r *rand.Rand) chatItem {
	text := func() string { return oddTexts[r.IntN(len(oddTexts))] + oddTexts[r.IntN(len(oddTexts))] }
	switch r.IntN(4) {
	case 0:
		return chatItem{role: "tool", callID: text(), text: text(), failed: r.IntN(2) == 0}
	case 1:
		m := chatItem{role: "user", text: text()}
		if r.IntN(3) > 0 {
			m = chatItem{role: "user", parts: make([]itemPart, 0, 4)}
		}
		for range cap(m.parts) - r.IntN(4) {
			p := itemPart{text: text()}
			if r.IntN(3) == 0 {
				p = itemPart{media: map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataText(Part{MediaType: text(), Data: text()})}}}
			}
			m.parts = append(m.parts, p)
		}
		return m
	case 2:
		return chatItem{role: "system", text: text()}
	}
	m := chatItem{role: "assistant", text: text(), prefill: []string{"", "", "partial", "prefix"}[r.IntN(4)]}
	if r.IntN(2) == 0 {
		m.reasoning = text()
	}
	for range r.IntN(4) {
		c := itemCall{id: text(), name: text(), args: text()}
		if r.IntN(3) == 0 {
			c.extra = map[string]any{"google": map[string]any{"thought_signature": text()}}
		}
		m.calls = append(m.calls, c)
	}
	if m.silent = len(m.calls) > 0 && r.IntN(2) == 0; m.silent {
		m.text = ""
	}
	return m
}

// TestChatItemIsWrittenAsItsMap: a message is written, and its size told, as
// json.Marshal writes the map of its fields.
func TestChatItemIsWrittenAsItsMap(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 8))
	for range 5000 {
		m := madeChatItem(r)
		want, err := json.Marshal(m.asMap())
		if err != nil {
			t.Fatal(err)
		}
		got, err := appendJSONValue(nil, &m)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("written %s (%v), want %s", got, err, want)
		}
		if n, ok := jsonSize(&m); !ok || n != len(want) {
			t.Fatalf("size %d (%v), want %d of %s", n, ok, len(want), want)
		}
		// and where json.Marshal writes the body
		if got, err = json.Marshal([]any{&m}); err != nil || !bytes.Equal(got[1:len(got)-1], want) {
			t.Fatalf("marshalled %s (%v), want %s", got, err, want)
		}
	}
}

// TestSettledChatNeedsNoMending: the messages written as they are, are those
// the mending would leave so.
func TestSettledChatNeedsNoMending(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 6))
	settled, mended := 0, 0
	for range 40000 {
		var msgs []any
		n := 0
		say := func(m chatItem) { msgs = append(msgs, &m) }
		for range r.IntN(5) {
			switch r.IntN(4) {
			case 0:
				say(chatItem{role: "user", text: "ask"})
			case 1:
				say(chatItem{role: "system", text: "be brief"})
			case 2:
				say(chatItem{role: "assistant", text: []string{"said", "said", " \n", ""}[r.IntN(4)], reasoning: []string{"", "thought"}[r.IntN(2)]})
			default:
				m := chatItem{role: "assistant", silent: r.IntN(2) == 0}
				for range 1 + r.IntN(3) {
					id := fmt.Sprint("c", n)
					if n++; r.IntN(15) == 0 {
						id = []string{"c0", ""}[r.IntN(2)]
					}
					m.calls = append(m.calls, itemCall{id: id, name: "ls", args: "{}"})
				}
				say(m)
				for _, c := range m.calls {
					if r.IntN(15) > 0 {
						say(chatItem{role: "tool", callID: c.id, text: "a b"})
					}
				}
				if r.IntN(15) == 0 {
					say(chatItem{role: "tool", callID: "c0", text: "again"})
				}
			}
		}
		if n := len(msgs); n > 1 && r.IntN(6) == 0 {
			i, j := r.IntN(n), r.IntN(n)
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
		was := make([]map[string]any, len(msgs))
		for i, m := range msgs {
			was[i] = m.(*chatItem).asMap()
		}
		after, _ := withoutSilentAssistants(was)
		after = pairToolMessages(after)
		same := len(after) == len(was) && (len(was) == 0 || reflect.DeepEqual(after, was))
		if !chatSettled(msgs) {
			mended++
			if got, ok := mendedChat(msgs).([]map[string]any); !ok || !reflect.DeepEqual(got, after) {
				t.Fatalf("mended to %v, want %v", got, after)
			}
			continue
		}
		if settled++; !same {
			b, _ := json.Marshal(was)
			a, _ := json.Marshal(after)
			t.Fatalf("settled, but %s\nis mended to %s", b, a)
		}
	}
	if settled < 10000 || mended < 5000 {
		t.Errorf("%d settled and %d mended: neither is tried enough", settled, mended)
	}

	// more calls than are looked through are left to the mending
	many := chatItem{role: "assistant", text: "x"}
	for i := range slabMost + 1 {
		many.calls = append(many.calls, itemCall{id: fmt.Sprint(i)})
	}
	if callsDiffer(many.calls) || !callsDiffer(many.calls[1:]) {
		t.Error("the bound on a turn's calls doesn't hold")
	}
}

// TestJoinSplitCallsCopiesOnlyWhatItJoins: a conversation with nothing to
// join is handed back as it is, and a joined turn is written over none of
// the request's own.
func TestJoinSplitCallsCopiesOnlyWhatItJoins(t *testing.T) {
	said := func(role string, parts ...Part) Message { return Message{Role: role, Parts: parts} }
	call := func(id string) Part { return Part{Kind: ToolCall, ID: id, Name: "ls"} }
	word := func(s string) Part { return Part{Kind: Text, Text: s} }
	whole := []Message{said("user", word("q")), said("assistant", word("a")), said("assistant", call("1")), said("user", word("r"))}
	if got := joinSplitCalls(whole); &got[0] != &whole[0] || len(got) != len(whole) {
		t.Errorf("a conversation with nothing to join was copied: %v", got)
	}
	if got := joinSplitCalls(nil); len(got) != 0 {
		t.Errorf("nothing became %v", got)
	}

	roomy := append(make([]Part, 0, 8), call("1"))
	split := []Message{said("user", word("q")), said("assistant", roomy...), said("assistant", call("2")), said("assistant", word("so")), said("user", word("r")),
		said("assistant", call("3")), said("assistant", call("4"))}
	split[1].Parts = roomy
	before := fmt.Sprint(split)
	got := joinSplitCalls(split)
	want := []Message{said("user", word("q")), said("assistant", call("1"), call("2"), word("so")), said("user", word("r")), said("assistant", call("3"), call("4"))}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("joined to\n%v, want\n%v", got, want)
	}
	if after := fmt.Sprint(split); after != before {
		t.Errorf("the request became\n%s, was\n%s", after, before)
	}
	if spare := roomy[:2][1]; spare.ID != "" {
		t.Errorf("the request's own array was written over: %+v", spare)
	}
}

// TestBuiltChatMessages: the whole list, as each of these is sent.
func TestBuiltChatMessages(t *testing.T) {
	word := func(s string) Part { return Part{Kind: Text, Text: s} }
	next := func(p Part) Part { p.starts = true; return p }
	pic := Part{Kind: Image, MediaType: "image/png", Data: "aGk="}
	const picSent = `{"image_url":{"url":"data:image/png;base64,aGk="},"type":"image_url"}`
	call := Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "1", Name: "ls", Args: json.RawMessage("{}")}}}
	const callSent = `"tool_calls":[{"function":{"arguments":"{}","name":"ls"},"id":"1","type":"function"}]`
	user := func(ps ...Part) []Message { return []Message{{Role: "user", Parts: ps}} }
	for name, c := range map[string]struct {
		host string
		ms   []Message
		want string
	}{
		"a user's two messages": {"", user(word("a"), word("b"), next(word("c"))),
			`{"content":"ab\n\nc","role":"user"}`},
		"and one with a picture before": {"", user(pic, next(word("c"))),
			`{"content":[` + picSent + `,{"text":"\n\nc","type":"text"}],"role":"user"}`},
		"and one with a picture beside": {"", user(pic, word("a"), next(word("c"))),
			`{"content":[` + picSent + `,{"text":"a","type":"text"},{"text":"\n\nc","type":"text"}],"role":"user"}`},
		"an assistant's texts": {"", []Message{{Role: "assistant", Parts: []Part{word("a"), {Kind: Thinking, Text: "hm"}, word("b")}}},
			`{"content":"ab","role":"assistant"}`},
		"a call with no words": {"", []Message{call, {Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "1", Text: "x", IsError: true}, word("go on")}}},
			`{"role":"assistant",` + callSent + `},{"content":"x","role":"tool","tool_call_id":"1"},{"content":"go on","role":"user"}`},
		"one that failed, to Cursor": {"cursor", []Message{call, {Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "1", Text: "x", IsError: true}}}},
			`{"role":"assistant",` + callSent + `},{"content":"x","is_error":true,"role":"tool","tool_call_id":"1"}`},
		"a picture a tool returned": {"", []Message{call, {Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "1", Text: "x", Images: []Part{pic}}}}, {Role: "assistant", Parts: []Part{word("ok")}}, {Role: "user", Parts: []Part{word("and?")}}},
			`{"role":"assistant",` + callSent + `},{"content":"x\n\n[The tool returned an image; it follows in the next message.]","role":"tool","tool_call_id":"1"},` +
				`{"content":[{"text":"[From the result of ls (tool call 1):]","type":"text"},` + picSent + `],"role":"user"},` +
				`{"content":"ok","role":"assistant"},{"content":"and?","role":"user"}`},
	} {
		got := gjson.GetBytes(buildChat(&Request{Messages: c.ms}, "gpt-5", c.host, false), "messages").Raw
		if got != "["+c.want+"]" {
			t.Errorf("%s: sent\n%s, want\n[%s]", name, got, c.want)
		}
	}
}

// TestWrittenMessagesAreLetGo: a message written in a body holds nothing
// more, though another of its array is still to be written.
func TestWrittenMessagesAreLetGo(t *testing.T) {
	turns := []Message{{Role: "user"}, {Role: "assistant", Parts: []Part{{Kind: ToolCall}}}, {Role: "assistant", Parts: []Part{{Kind: ToolCall}}}}
	s, msgs := newChatSlab(turns)
	made := make([]*chatItem, 3)
	for i := range made {
		s.calls.add(itemCall{id: "1", name: "ls", args: "{}"})
		made[i] = s.msgs.one(chatItem{role: "assistant", text: "said", calls: s.calls.made()})
		msgs = append(msgs, made[i])
	}
	parts := []itemPart{{text: "asked"}}
	msgs = append(msgs, &chatItem{role: "user", parts: parts})
	calls := made[1].calls
	got, err := marshalBody(map[string]any{"messages": msgs}, "messages")
	if err != nil || strings.Count(string(got), `{"content":"said","role":"assistant","tool_calls":[{"function":{"arguments":"{}","name":"ls"},"id":"1","type":"function"}]}`) != 3 {
		t.Fatalf("wrote %s (%v)", got, err)
	}
	for i, m := range made {
		if m.text != "" || m.calls != nil {
			t.Errorf("message %d still holds %+v", i, *m)
		}
	}
	if calls[0].name != "" || parts[0].text != "" {
		t.Errorf("a call still holds %+v, a part %+v", calls[0], parts[0])
	}
}

// TestBuildChatAllocatesLittlePerTurn: a turn sent before costs no
// allocation of its own, nor does a picture in it a copy beside the body's.
func TestBuildChatAllocatesLittlePerTurn(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	for _, host := range []string{"", "api.deepseek.com"} {
		allocs := func(n int) float64 {
			req := longResponses(n)
			return testenv.AllocsPerRun(5, func() {
				buildChat(req, "deepseek-reasoner", host, false)
			})
		}
		small, big := allocs(100), allocs(1100)
		if per := (big - small) / 1000; per > 0.5 {
			t.Errorf("%s: %.2f allocations a turn (%v for 100 turns, %v for 1100)", host, per, small, big)
		}
	}

	pic := strings.Repeat("iVBORw0KGgo", 200_000) // 2.2 MB
	req := &Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Image, MediaType: "image/png", Data: pic}}}}}
	var built []byte
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			built = buildChat(req, "gpt-5", "", false)
		}
	})
	if !bytes.Contains(built, []byte(`"url":"data:image/png;base64,iVBORw0KGgo`)) {
		t.Fatalf("the picture isn't in the body: %.200s", built)
	}
	if got := res.AllocedBytesPerOp(); got > int64(len(pic))*3/2 {
		t.Errorf("%d bytes allocated for a picture of %d", got, len(pic))
	}
}

func BenchmarkBuildChat(b *testing.B) {
	req := longResponses(700)
	b.ReportAllocs()
	for b.Loop() {
		buildChat(req, "gpt-5", "", false)
	}
}
