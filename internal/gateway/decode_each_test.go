package gateway

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// chatKinds is a message of every kind a Chat conversation holds, each
// with fields the one after it doesn't have.
var chatKinds = []string{
	`{"role":"user","content":"hi \"there\""}`,
	`{"role":"assistant","content":"on it","reasoning_content":"think","tool_calls":[{"id":"a","type":"function","function":{"name":"sh","arguments":"{\"c\":1}"},"extra_content":{"google":{"thought_signature":"sig-a"}}},{"id":"b","function":{"name":"ls","arguments":"{}"}}]}`,
	`{"role":"tool","tool_call_id":"a","content":"out\nput"}`,
	`{"role":"tool","content":[{"type":"text","text":"seen"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}`,
	`{"role":"assistant","content":null,"tool_calls":[{"function":{"name":"rm"}}]}`,
	`{"role":"assistant"}`,
	`{"role":"assistant","content":"plain","reasoning_details":[{"type":"reasoning.text","text":"deep"}]}`,
	`{"role":"assistant","content":[{"type":"text","text":"one"},{"type":"text","text":"two"}],"tool_calls":[]}`,
	`{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"https://x.test/a.png"}},{"type":"file","file":{"file_id":"f"}}]}`,
	`null`,
	`{}`,
	`{"content":"no role"}`,
	`{"role":"user","content":""}`,
	`{"role":"user"}`,
	`{"role":"developer","content":"mind"}`,
	`{"role":"system","content":[{"type":"text","text":"and this"}]}`,
	`{"Role":"user","CONTENT":"folded"}`,
	`{"role":"assistant","content":"éa","tool_calls":[{"id":"c","function":{"name":"é","arguments":"not json"}},null,{"id":"d"}]}`,
	`{"role":"user","content":"tail","unknown":{"deep":[1,2,{"x":"y"}]}}`,
}

// chatOf is a Chat request of those messages.
func chatOf(messages ...string) []byte {
	return []byte(`{"model":"m","messages":[` + strings.Join(messages, ",") + `],"tools":[{"type":"function","function":{"name":"sh","parameters":{"type":"object"}}}]}`)
}

// Messages decoded one after another in one place say what each says
// alone: none has a field, a call or a part of the one before it, nor room
// in its array of parts that another's lie in.
func TestChatMessagesAsEachAlone(t *testing.T) {
	// what each says after a reply (a system turn is in the system prompt
	// before one)
	replied := `{"role":"assistant","content":"first"}`
	for _, facts := range []bool{false, true} {
		var all []string
		var want []Message
		var raws []json.RawMessage
		for turn := range 12 {
			for i := range chatKinds {
				m := chatKinds[(i*7+turn)%len(chatKinds)]
				all = append(all, m)
				alone, err := readChat(chatOf(replied, m), facts)
				if err != nil {
					t.Fatalf("%s: %v", m, err)
				}
				want = append(want, alone.Messages[1:]...)
				raws = append(raws, alone.systemRaw...)
			}
		}
		got, err := readChat(chatOf(append([]string{replied}, all...)...), facts)
		if err != nil {
			t.Fatal(err)
		}
		got.Messages = got.Messages[1:]
		if len(got.Messages) != len(want) {
			t.Fatalf("facts %v: %d messages, one at a time %d", facts, len(got.Messages), len(want))
		}
		for i := range want {
			if !reflect.DeepEqual(got.Messages[i], want[i]) {
				t.Fatalf("facts %v: message %d is\n%+v\nalone it is\n%+v", facts, i, got.Messages[i], want[i])
			}
		}
		if !reflect.DeepEqual(got.systemRaw, raws) {
			t.Fatalf("facts %v: the system turns' content is %s, one at a time %s", facts, got.systemRaw, raws)
		}
		for i := range got.Messages {
			_ = append(got.Messages[i].Parts, Part{Kind: Text, Text: "over the next"})
		}
		for i := range want {
			if !reflect.DeepEqual(got.Messages[i], want[i]) {
				t.Fatalf("facts %v: an append to a message's parts wrote over message %d's: %+v", facts, i, got.Messages[i])
			}
		}
	}
}

// What each kind of message is read as, said outright: the test above
// compares readChat with itself.
func TestChatMessageKinds(t *testing.T) {
	r, err := readChat(chatOf(
		`{"role":"system","content":"be brief"}`,
		`{"role":"user","content":"hi"}`,
		`{"role":"assistant","content":"on it","reasoning_content":"think","tool_calls":[{"id":"a","function":{"name":"sh","arguments":"{\"c\":1}"}}]}`,
		`{"role":"tool","tool_call_id":"a","content":"out"}`,
		`{"role":"system","content":"remember"}`,
		`{"role":"assistant","content":""}`,
	), false)
	if err != nil {
		t.Fatal(err)
	}
	want := []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}},
		{Role: "assistant", Parts: []Part{{Kind: Thinking, Text: "think"}, {Kind: Text, Text: "on it"},
			{Kind: ToolCall, ID: "a", Name: "sh", Args: json.RawMessage(`{"c":1}`)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "a", Text: "out"}}},
		{Role: "system", Parts: []Part{{Kind: Text, Text: "remember"}}},
		{Role: "assistant"},
	}
	if r.System != "be brief" || !reflect.DeepEqual(r.Messages, want) {
		t.Fatalf("system %q, messages %+v", r.System, r.Messages)
	}
	if f, err := readChat(chatOf(`{"role":"assistant","content":"said","tool_calls":[{"id":"a"}]}`,
		`{"role":"tool","tool_call_id":"a","content":"out"}`, `{"role":"user","content":"next"}`), true); err != nil ||
		!reflect.DeepEqual(f.Messages, []Message{{Role: "assistant"}, {Role: "user", Parts: []Part{{Kind: ToolResult}}},
			{Role: "user", Parts: []Part{{Kind: Text, Text: "next"}}}}) {
		t.Fatalf("for facts: %+v, %v", f, err)
	}
}

// A request with no messages has none; one whose messages can't be read is
// refused with encoding/json's reason and where in the request it is.
func TestChatMessagesMisread(t *testing.T) {
	for _, body := range []string{`{"model":"m"}`, `{"model":"m","messages":null}`, `{"model":"m","messages":[]}`, `{"model":"m","messages": [ ] }`} {
		if r, err := readChat([]byte(body), false); err != nil || len(r.Messages) != 0 {
			t.Errorf("%s: %+v, %v", body, r, err)
		}
	}
	long := strings.Repeat(`{"role":"user","content":"x"},`, 300)
	for body, where := range map[string]string{
		`{"messages":5}`:               "messages",
		`{"messages":"x"}`:             "messages",
		`{"messages":{"role":"user"}}`: "messages",
		`{"messages":[7]}`:             "messages",
		`{"messages":[{"role":5}]}`:    "messages.role",
		`{"messages":[{"role":"assistant","tool_calls":[{"id":3}]}]}`:            "messages.tool_calls.id",
		`{"messages":[` + long + `{"role":"tool","tool_call_id":["a"]}]}`:        "messages.tool_call_id",
		`{"messages":[` + long + `{"role":"assistant","tool_calls":{"a":"b"}}]}`: "messages.tool_calls",
	} {
		r, err := readChat([]byte(body), false)
		if err == nil || r != nil || !strings.HasPrefix(err.Error(), "invalid request: json: cannot unmarshal ") || !strings.Contains(err.Error(), where+" of type ") {
			t.Errorf("%.60s: %v, want encoding/json's error at %s", body, err, where)
		}
		if newPromptBuilder().chatCompletions([]byte(body)) {
			t.Errorf("%.60s: read as a prompt", body)
		}
	}
}

// The prompt of messages read one after another is that of the list of them
// decoded whole, with the pieces' text and without.
func TestChatPromptAsTheListWhole(t *testing.T) {
	var all []string
	for turn := range 12 {
		for i := range chatKinds {
			all = append(all, chatKinds[(i*7+turn)%len(chatKinds)])
		}
	}
	body := chatOf(all...)
	for _, keep := range []bool{false, true} {
		builder := func() *promptBuilder {
			b := newPromptBuilder()
			if b.keep = keep; keep {
				b.pieces = map[string][]PromptPiece{}
			}
			return b
		}
		got, want := builder(), builder()
		if !got.chatCompletions(body) {
			t.Fatal("not read")
		}
		var whole struct {
			Messages []chatPromptMessage `json:"messages"`
			Tools    []json.RawMessage   `json:"tools"`
			Model    string              `json:"model"`
		}
		if err := json.Unmarshal(body, &whole); err != nil {
			t.Fatal(err)
		}
		want.from, want.model = provider.Chat, whole.Model
		for _, tool := range whole.Tools {
			want.responsesTool(tool)
		}
		for i := range whole.Messages {
			if !want.chatMessage(&whole.Messages[i]) {
				t.Fatalf("message %d isn't read", i)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("keep %v: the prompt is\n%+v\nfrom the list whole\n%+v", keep, got, want)
		}
	}
}

// A turn whose reasoning isn't a string leaves the whole prompt unread, as
// it did with the messages in a list, wherever it stands.
func TestChatPromptUnreadTurn(t *testing.T) {
	odd := `{"role":"assistant","reasoning_content":5,"content":"x"}`
	for at := range len(chatKinds) + 1 {
		if body := chatOf(slices.Insert(slices.Clone(chatKinds), at, odd)...); newPromptBuilder().chatCompletions(body) {
			t.Errorf("read as a prompt with the odd turn at %d of %d", at, len(chatKinds))
		}
	}
}

// A list decodes the same through a borrowed list of its elements as
// through encoding/json, at every length around the one the stack holds,
// nested too, and what one list borrowed isn't in the next.
func TestListsOfEveryLength(t *testing.T) {
	type row struct {
		Name string  `json:"name"`
		In   [][]int `json:"in"`
	}
	for n := range 40 {
		var rows []string
		for i := range n {
			rows = append(rows, fmt.Sprintf(`{"name":"r%d","in":[%s]}`, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("[%d,2,3,4,5,6,7,8,9,10],", i), i), ",")))
		}
		body := []byte(`[` + strings.Join(rows, ",") + `]`)
		var got, want []row
		if err := decodeJSON(body, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(body, &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%d rows: %+v, encoding/json's %+v", n, got, want)
		}
		els := elementsOf(body)
		if len(els) != n || cap(els) != n || n == 0 && els != nil {
			t.Fatalf("%d elements in room for %d of %d", len(els), cap(els), n)
		}
		for i, el := range els {
			if string(el) != rows[i] {
				t.Fatalf("element %d of %d is %s", i, n, el)
			}
		}
	}
	// one that fails partway gives its list back as well
	var bad []int
	if err := decodeJSON([]byte(`[1,2,3,4,5,6,7,8,9,"x",11]`), &bad); err == nil {
		t.Fatal("a string was read as a number")
	}
	l := listElements([]byte(`[1]`))
	if len(l.els) != 1 {
		t.Fatalf("a borrowed list came with %q in it", l.els)
	}
	for _, el := range l.els[1:min(cap(l.els), 16)] {
		if el != nil {
			t.Fatalf("a list given back held on to %q", el)
		}
	}
	l.done()
}

// A list is read into the room of an emptied one, and into an array of its
// own when the one there has anything in it: the elements someone may still
// hold are not written over.
func TestListsLeaveWhatIsHeld(t *testing.T) {
	var v struct{ L []int }
	v.L = []int{7, 8, 9}
	held := v.L
	if err := fillJSON([]byte(`{"L":[1,2]}`), reflect.ValueOf(&v).Elem(), copyAll); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(held, []int{7, 8, 9}) || !reflect.DeepEqual(v.L, []int{1, 2}) {
		t.Fatalf("the list there before is %v, the one read %v", held, v.L)
	}
	was := emptied(v.L)
	v.L = was
	if err := fillJSON([]byte(`{"L":[5]}`), reflect.ValueOf(&v).Elem(), copyAll); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(v.L, []int{5}) || &v.L[0] != &was[:1][0] {
		t.Fatalf("read %v, not in the emptied list's room", v.L)
	}
}

// A message's parts lie in an array with others', and no array is larger
// than a few messages' worth, nor than what is left to read.
func TestPartSlab(t *testing.T) {
	s := partSlab{left: 100}
	if s.of() != nil {
		t.Fatal("no parts have an array")
	}
	a, b := s.of(Part{Text: "a"}), s.take(3)
	if len(a) != 1 || cap(a) != 1 || len(b) != 0 || cap(b) != 3 || cap(s.free) != slabParts || len(s.free) != 4 {
		t.Fatalf("took %d/%d and %d/%d of %d/%d", len(a), cap(a), len(b), cap(b), len(s.free), cap(s.free))
	}
	if big := s.take(slabParts + 1); cap(big) != slabParts+1 || len(s.free) != 4 {
		t.Fatalf("a turn of more parts than a slab has got %d, the slab at %d", cap(big), len(s.free))
	}
	s = partSlab{left: 5}
	s.take(1)
	if cap(s.free) != 5 {
		t.Fatalf("5 messages left got room for %d parts", cap(s.free))
	}
}

// Reading a long conversation allocates what it keeps, and little beside:
// not a list of the messages as they came, nor one of where they lie.
func TestChatReadAllocatesWhatItKeeps(t *testing.T) {
	const turns = 1000
	var all []string
	for i := range turns {
		all = append(all, `{"role":"user","content":"go"}`,
			fmt.Sprintf(`{"role":"assistant","content":"on it","tool_calls":[{"id":"c%d","type":"function","function":{"name":"sh","arguments":"{}"}}]}`, i),
			fmt.Sprintf(`{"role":"tool","tool_call_id":"c%d","content":"ok"}`, i))
	}
	body := chatOf(all...)
	least := func(f func()) (bytes, objects uint64) {
		for i := range 4 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			if n := b.TotalAlloc - a.TotalAlloc; i == 0 || n < bytes {
				bytes, objects = n, b.Mallocs-a.Mallocs
			}
		}
		return bytes, objects
	}
	kept := uint64(turns) * (3*uint64(reflect.TypeFor[Message]().Size()) + 4*uint64(reflect.TypeFor[Part]().Size()))
	for _, c := range []struct {
		name  string
		f     func()
		bytes uint64
		each  uint64 // objects a turn
	}{
		{"the whole request", func() { _, _ = readChat(body, false) }, kept + kept/4, 20},
		{"its facts", func() { _, _ = readChat(body, true) }, uint64(turns) * (3*uint64(reflect.TypeFor[Message]().Size()) + 2*uint64(reflect.TypeFor[Part]().Size())), 3},
	} {
		n, objects := least(c.f)
		t.Logf("%s: %d bytes in %d objects for %d messages; %d are kept", c.name, n, objects, 3*turns, kept)
		if raceOn { // sync.Pool drops some of what it is given
			continue
		}
		if n > c.bytes {
			t.Errorf("%s: %d bytes allocated, want at most %d", c.name, n, c.bytes)
		}
		if objects > c.each*turns {
			t.Errorf("%s: %d objects allocated, want at most %d a turn", c.name, objects, c.each)
		}
	}
}

func BenchmarkReadConversation(b *testing.B) {
	body := largeConversation(provider.Chat, "m", 1<<20)
	for _, facts := range []bool{false, true} {
		b.Run(fmt.Sprintf("facts=%v", facts), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := readChat(body, facts); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("prompt", func(b *testing.B) {
		b.SetBytes(int64(len(body)))
		b.ReportAllocs()
		for b.Loop() {
			if promptOf(provider.Chat, body) == nil {
				b.Fatal("not read")
			}
		}
	})
}
