package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// asMap is the item as the map buildResponses made of it.
func (it *respItem) asMap() map[string]any {
	parts := func() []map[string]any {
		ms := []map[string]any{}
		for _, p := range it.parts {
			if p.media != nil {
				ms = append(ms, p.media)
				continue
			}
			ms = append(ms, map[string]any{"type": p.typ, "text": p.text})
		}
		return ms
	}
	switch it.kind {
	case respCall:
		return map[string]any{"type": "function_call", "call_id": it.callID, "name": it.name, "arguments": it.text}
	case respOutput:
		var out any = it.text
		if it.parts != nil {
			out = parts()
		}
		return map[string]any{"type": "function_call_output", "call_id": it.callID, "output": out}
	}
	return map[string]any{"type": "message", "role": it.name, "content": parts()}
}

// oddTexts are what a string can hold that JSON writes otherwise.
var oddTexts = []string{"", "plain words", "a\"b\\c", "<b>&amp;</b>", "line\nline\ttab\r\b\f\x01\x7f", "汉字 é 🐦", "\xff\xc3(", "\u2028\u2029", strings.Repeat("long ", 300) + "\""}

func madeItem(r *rand.Rand) respItem {
	text := func() string { return oddTexts[r.IntN(len(oddTexts))] + oddTexts[r.IntN(len(oddTexts))] }
	parts := func() []respPart {
		ps := make([]respPart, 0, 4)
		for range r.IntN(4) {
			switch r.IntN(4) {
			case 0:
				ps = append(ps, respPart{media: map[string]any{"type": "input_image", "detail": "auto", "image_url": dataText(Part{MediaType: text(), Data: text()})}})
			case 1:
				ps = append(ps, respPart{media: map[string]any{"type": "input_image", "detail": text(), "image_url": dataText(Part{URL: text() + "u"})}})
			default:
				ps = append(ps, respPart{typ: "input_text", text: text()})
			}
		}
		return ps
	}
	switch r.IntN(4) {
	case 0:
		return respItem{kind: respCall, name: text(), callID: text(), text: text()}
	case 1:
		return respItem{kind: respOutput, callID: text(), text: text()}
	case 2:
		return respItem{kind: respOutput, callID: text(), parts: parts()}
	}
	return respItem{kind: respMessage, name: text(), parts: parts()}
}

// TestRespItemIsWrittenAsItsMap: an item is written, and its size told, as
// json.Marshal writes the map of its fields.
func TestRespItemIsWrittenAsItsMap(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 9))
	for range 5000 {
		it := madeItem(r)
		want, err := json.Marshal(it.asMap())
		if err != nil {
			t.Fatal(err)
		}
		got, err := appendJSONValue(nil, &it)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("written %s (%v), want %s", got, err, want)
		}
		if n, ok := jsonSize(&it); !ok || n != len(want) {
			t.Fatalf("size %d (%v), want %d of %s", n, ok, len(want), want)
		}
		// and where json.Marshal writes the body
		if got, err = json.Marshal([]any{&it}); err != nil || !bytes.Equal(got[1:len(got)-1], want) {
			t.Fatalf("marshalled %s (%v), want %s", got, err, want)
		}
	}
}

// TestDataTextIsDataURL: a picture's data URL, never joined, is written as
// the joined one.
func TestDataTextIsDataURL(t *testing.T) {
	for _, p := range []Part{
		{MediaType: "image/png", Data: "aGVsbG8="}, {URL: "https://x/y.png?a=1&b=2"}, {URL: "https://x/y.png", Data: "aGk="},
		{}, {MediaType: "a\"b\xff<"}, {MediaType: "image/\u2028", Data: "\x00汉"},
	} {
		want, _ := json.Marshal(dataURL(p))
		d := dataText(p)
		got, err := appendJSONValue(nil, d)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%+v: %s (%v), want %s", p, got, err, want)
		}
		if n, ok := jsonSize(d); !ok || n != len(want) {
			t.Errorf("%+v: size %d (%v), want %d", p, n, ok, len(want))
		}
		if got, err = json.Marshal(d); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%+v: marshalled %s (%v), want %s", p, got, err, want)
		}
	}
}

// TestRespSlabKeepsItemsApart: an item keeps its own parts when others are
// made after it, over the edges of the arrays they share, and one spent
// takes nothing from the rest.
func TestRespSlabKeepsItemsApart(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 1))
	for _, guess := range []int{0, 1, 40, 1000} {
		s := &respSlab{items: slab[respItem]{left: guess}, parts: slab[respPart]{left: guess}}
		var made []*respItem
		var want []string
		for i := range 300 {
			n := r.IntN(5)
			if i%97 == 0 {
				n = slabMost + 7 // more than an array holds
			}
			for j := range n {
				s.parts.add(respPart{typ: "input_text", text: fmt.Sprint(i, "/", j)})
			}
			parts := s.parts.made()
			if (parts == nil) != (n == 0) || len(parts) != n || cap(parts) != n {
				t.Fatalf("item %d: %d parts of %d, room for %d", i, len(parts), n, cap(parts))
			}
			made = append(made, s.items.one(respItem{kind: respMessage, name: fmt.Sprint("r", i), parts: parts}))
			b, _ := json.Marshal(made[i].asMap())
			want = append(want, string(b))
		}
		for i, it := range made {
			if b, _ := json.Marshal(it); string(b) != want[i] {
				t.Fatalf("guess %d, item %d: %s, want %s", guess, i, b, want[i])
			}
			parts := it.parts
			it.spend()
			for _, p := range parts {
				if p.text != "" {
					t.Fatalf("item %d spent still holds %q", i, p.text)
				}
			}
			if it.name != "" || it.parts != nil {
				t.Fatalf("item %d spent still holds %+v", i, it)
			}
		}
	}
}

// TestWrittenItemsAreLetGo: an item written in a body holds nothing more,
// though another of its array is still to be written.
func TestWrittenItemsAreLetGo(t *testing.T) {
	s, input := newRespSlab(nil)
	items := make([]*respItem, 5)
	for i := range items {
		s.parts.add(respPart{typ: "input_text", text: "said"})
		items[i] = s.items.one(respItem{kind: respMessage, name: "user", parts: s.parts.made()})
		input = append(input, items[i])
	}
	parts := items[2].parts
	got, err := marshalBody(map[string]any{"input": input}, "input")
	if err != nil || strings.Count(string(got), `{"content":[{"text":"said","type":"input_text"}],"role":"user","type":"message"}`) != 5 {
		t.Fatalf("wrote %s (%v)", got, err)
	}
	for i, it := range items {
		if it.name != "" || it.parts != nil {
			t.Errorf("item %d still holds %+v", i, *it)
		}
	}
	if parts[0].text != "" {
		t.Errorf("a part still holds %q", parts[0].text)
	}
}

// longResponses is a conversation of n turns, each a question, a call and
// its result.
func longResponses(n int) *Request {
	req := &Request{Stream: true}
	for i := range n {
		id := fmt.Sprint("call_", i)
		req.Messages = append(req.Messages,
			Message{Role: "user", Parts: []Part{{Kind: Text, Text: "look at it"}}},
			Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: "looking"}, {Kind: ToolCall, ID: id, Name: "ls", Args: json.RawMessage(`{"path":"/tmp"}`)}}},
			Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: "a b c"}}})
	}
	return req
}

// TestBuildResponsesAllocatesLittlePerTurn: a turn sent before costs no
// allocation of its own, nor does a picture in it a copy beside the body's.
func TestBuildResponsesAllocatesLittlePerTurn(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	allocs := func(n int) float64 {
		req := longResponses(n)
		return testenv.AllocsPerRun(5, func() {
			buildResponses(req, "gpt-5", "", false)
		})
	}
	small, big := allocs(100), allocs(1100)
	if per := (big - small) / 1000; per > 0.5 {
		t.Errorf("%.2f allocations a turn (%v for 100 turns, %v for 1100)", per, small, big)
	}

	pic := strings.Repeat("iVBORw0KGgo", 200_000) // 2.2 MB
	req := &Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Image, MediaType: "image/png", Data: pic}}}}}
	var built []byte
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			built = buildResponses(req, "gpt-5", "", false)
		}
	})
	if !bytes.Contains(built, []byte(`"image_url":"data:image/png;base64,iVBORw0KGgo`)) {
		t.Fatalf("the picture isn't in the body: %.200s", built)
	}
	if got := res.AllocedBytesPerOp(); got > int64(len(pic))*3/2 {
		t.Errorf("%d bytes allocated for a picture of %d", got, len(pic))
	}
}

func BenchmarkBuildResponses(b *testing.B) {
	req := longResponses(700)
	b.ReportAllocs()
	for b.Loop() {
		buildResponses(req, "gpt-5", "", false)
	}
}

// TestBuiltStepsLeadWithReasoning: an upstream that wants its reasoning
// back (DeepSeek) is given some before each step that calls a tool or
// follows a tool's result, the items being told apart by what they are.
func TestBuiltStepsLeadWithReasoning(t *testing.T) {
	said := func(role, text string) Message {
		return Message{Role: role, Parts: []Part{{Kind: Text, Text: text}}}
	}
	req := &Request{Messages: []Message{
		said("user", "look"),
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c1", Name: "ls"}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "c1", Text: "a b"}}},
		said("assistant", "two files"),
		said("user", "thanks"),
		said("assistant", "sure"),
	}}
	var q struct {
		Input []struct{ Type, Role string }
	}
	if err := json.Unmarshal(buildResponses(req, "deepseek-v4", "", false), &q); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range q.Input {
		got = append(got, strings.TrimSpace(it.Type+" "+it.Role))
	}
	want := []string{"message user", "reasoning", "function_call", "function_call_output",
		"reasoning", "message assistant", "message user", "message assistant"}
	if !slices.Equal(got, want) {
		t.Fatalf("built as\n%q, want\n%q", got, want)
	}
}

// TestBuiltCallWithoutArguments: a call whose arguments are missing or
// blank is given an empty object, and any other goes as it was written.
func TestBuiltCallWithoutArguments(t *testing.T) {
	for args, want := range map[string]string{"": "{}", " \n": "{}", `{"a": 1}`: `{"a": 1}`} {
		req := &Request{Messages: []Message{
			{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c1", Name: "ls", Args: json.RawMessage(args)}}},
			{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "c1", Text: "ok"}}},
		}}
		var q struct {
			Input []struct{ Arguments *string }
		}
		if err := json.Unmarshal(buildResponses(req, "gpt-5", "", false), &q); err != nil {
			t.Fatal(err)
		}
		if len(q.Input) != 2 || q.Input[0].Arguments == nil || *q.Input[0].Arguments != want {
			t.Errorf("arguments %q built as %+v, want %q", args, q.Input, want)
		}
	}
}
