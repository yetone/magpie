package gateway

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// madeBy is how many bytes f allocated.
func madeBy(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// manyMessages is n messages, each made by its place.
func manyMessages(n int, of func(i int) Message) []Message {
	ms := make([]Message, n)
	for i := range ms {
		ms[i] = of(i)
	}
	return ms
}

// growing joins as + does, moving between texts too, and a text it gave
// stays as it was.
func TestGrowing(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 1))
	pieces := []string{"", "a", "bc", " ", "\n", "déjà"}
	for range 3000 {
		var g growing
		texts := make([]string, 2)
		type one struct{ got, want string }
		var all []one
		for range r.IntN(12) {
			k := r.IntN(2)
			if r.IntN(4) > 0 {
				k = 0
			}
			between, more := []string{"", "\n\n"}[r.IntN(2)], pieces[r.IntN(len(pieces))]
			want := more
			if texts[k] != "" {
				want = texts[k] + between + more
			}
			texts[k] = g.add(texts[k], between, more)
			all = append(all, one{texts[k], strings.Clone(want)})
		}
		for _, o := range all {
			if o.got != o.want {
				t.Fatalf("got %q, want %q", o.got, o.want)
			}
		}
	}
}

// A request of many messages takes room for what it says, not for what it
// says times how many there are: one of a few megabytes made gigabytes of
// copies, and held a core for as long as they took. Each of these made 0.7
// to 5.9 GB before.
func TestManyMessagesTakeTheirOwnRoom(t *testing.T) {
	const n, most = 8000, 64 << 20
	words := strings.Repeat("word ", 12)
	item := func(role string) string {
		return `{"type":"message","role":"` + role + `","content":[{"type":"input_text","text":"` + words + `"}]}`
	}
	many := func(one string) string { return strings.TrimSuffix(strings.Repeat(one+",", n), ",") }
	for _, c := range []struct {
		name string
		do   func() int // the length of the text it came to
	}{
		{"a run of a slab", func() int {
			s := slab[[40]uint64]{left: n * 4}
			for range n * 4 {
				s.add([40]uint64{})
			}
			return len(s.made()) * 15
		}},
		{"system messages in place of instructions", func() int {
			r, err := parseRequest(provider.Responses, []byte(`{"model":"m","input":[`+many(item("developer"))+`]}`), false, false)
			if err != nil {
				t.Fatal(err)
			}
			return len(r.System)
		}},
		{"system messages kept, then lifted", func() int {
			return len(responseInstructions(&Request{Messages: manyMessages(n, func(int) Message {
				return Message{Role: "system", Parts: []Part{{Kind: Text, Text: words}}}
			})}).System)
		}},
		{"tool results no call asked for", func() int {
			ms := make([]map[string]any, n)
			for i := range ms {
				ms[i] = map[string]any{"role": "tool", "tool_call_id": fmt.Sprint(i), "content": words}
			}
			out := pairToolMessages(ms)
			return len(out[0]["content"].(string))
		}},
		{"user messages with silent turns between", func() int {
			var ms []map[string]any
			for range n {
				ms = append(ms, map[string]any{"role": "user", "content": words}, map[string]any{"role": "assistant", "content": ""})
			}
			out, _ := withoutSilentAssistants(ms)
			return len(out[0]["content"].(string))
		}},
		{"user messages of parts with silent turns between", func() int {
			var ms []map[string]any
			for range n {
				ms = append(ms, map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": words}}},
					map[string]any{"role": "assistant", "content": ""})
			}
			out, _ := withoutSilentAssistants(ms)
			return len(out[0]["content"].([]any)) * len(words)
		}},
		{"a function response's texts", func() int {
			parts, said := make([]gPart, n), ""
			for i := range parts {
				parts[i].Text = words
			}
			functionResponseParts(parts, &said)
			return len(said)
		}},
		{"a tool's recordings", func() int {
			text, _, _ := toolOutput(json.RawMessage(`[` + many(`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}`) + `]`))
			return len(text) * 2
		}},
		{"Gemini contents as Interactions steps", func() int {
			steps, err := gxSteps(json.RawMessage(`[{"role":"user","parts":[` + many(`{"text":"`+words+`"}`) + `]}]`))
			if err != nil {
				t.Fatal(err)
			}
			return len(steps[0]["content"].([]map[string]any)[0]["text"].(string))
		}},
		{"a reply's parts told whole", func() int {
			parts := make([]map[string]any, n)
			for i := range parts {
				parts[i] = map[string]any{"text": words}
			}
			return len(mergedParts(parts)[0]["text"].(string))
		}},
		{"an Interactions reply's deltas", func() int {
			x := &ixWriter{open: -1}
			x.output()
			for range n {
				x.delta(map[string]any{"type": "text", "text": words})
			}
			return len(x.steps[0]["content"].([]map[string]any)[0]["text"].(string))
		}},
		{"skills' words after one result", func() int {
			body := "Base directory for this skill: /x\n" + words
			ms := []Message{{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "a", CallID: "a", Name: "Skill"}}},
				{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "a", Text: "Launching skill: x"}}}}
			for range n {
				ms[1].Parts = append(ms[1].Parts, Part{Kind: Text, Text: body})
			}
			return len(withSkillBodies([]Part{ms[1].Parts[0]}, ms)[0].Text)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			said := 0
			if made := madeBy(func() { said = c.do() }); made > most {
				t.Errorf("%d MB made", made>>20)
			}
			if said < n*len(words)/3 {
				t.Errorf("it came to %d bytes: not what was sent", said)
			}
		})
	}
}

// Reading many messages takes the time of reading each once. A hundred
// thousand of the user's in a row took most of a minute: before each,
// everything before it was looked through for a tool's result.
func TestManyMessagesAreReadOnce(t *testing.T) {
	const n, most = 100_000, 5 * time.Second
	for _, c := range []struct {
		name string
		do   func() int
	}{
		{"the user's messages in a row", func() int {
			return len(mergeTurns(manyMessages(n, func(int) Message {
				return Message{Role: "user", Parts: []Part{{Kind: Text, Text: "x"}}}
			}))[0].Parts)
		}},
		{"a turn going on after its calls", func() int {
			ms := manyMessages(n, func(int) Message {
				return Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: "x"}}}
			})
			first := make([]Part, n, n+1)
			for i := range first {
				first[i] = Part{Kind: Text, Text: "x"}
			}
			ms[0].Parts = append(first, Part{Kind: ToolCall, CallID: "a", Name: "f"})
			return len(joinSplitCalls(ms)[0].Parts) - n
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			if got := c.do(); got != n {
				t.Errorf("%d parts, want %d", got, n)
			}
			if took := time.Since(start); took > most {
				t.Errorf("took %v", took)
			}
		})
	}
}

// joinSplitCalls joins what it joined when it looked for the calls anew for
// each message.
func TestJoinSplitCallsAsBefore(t *testing.T) {
	before := func(ms []Message) []Message {
		var out []Message
		for i := range ms {
			if n := len(out) - 1; n >= 0 && goesOn(&out[n], &ms[i]) {
				out[n].Parts = append(slices.Clone(out[n].Parts), ms[i].Parts...)
				continue
			}
			out = append(out, ms[i])
		}
		return out
	}
	r := rand.New(rand.NewPCG(3, 9))
	for range 20_000 {
		ms := manyMessages(r.IntN(9), func(i int) Message {
			m := Message{Role: []string{"assistant", "assistant", "user"}[r.IntN(3)]}
			for k := range r.IntN(3) {
				m.Parts = append(m.Parts, Part{Kind: []Kind{Text, ToolCall}[r.IntN(2)], Text: fmt.Sprint(i, k)})
			}
			return m
		})
		want := before(slices.Clone(ms))
		if got := joinSplitCalls(ms); !(len(got) == 0 && len(want) == 0) && !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v\ngave %+v\nwant %+v", ms, got, want)
		}
	}
}

// withoutSilentAssistants joins as it did with a copy for each message, and
// leaves the messages it was given as they were.
func TestSilentAssistantsJoinAsBefore(t *testing.T) {
	part := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	before := func(msgs []map[string]any) []map[string]any {
		var out []map[string]any
		dropped := false
		for _, m := range msgs {
			if silentAssistant(m) {
				dropped = true
				continue
			}
			if n := len(out); dropped && n > 0 && m["role"] == "user" && out[n-1]["role"] == "user" {
				if joined, ok := joinedUserContent(out[n-1]["content"], m["content"], new(growing), false); ok {
					out[n-1] = map[string]any{"role": "user", "content": joined}
					continue
				}
			}
			dropped = false
			out = append(out, m)
		}
		return out
	}
	r := rand.New(rand.NewPCG(5, 2))
	for range 20_000 {
		var ms []map[string]any
		for i := range r.IntN(9) {
			switch r.IntN(5) {
			case 0, 1:
				ms = append(ms, map[string]any{"role": "assistant", "content": ""})
			case 2:
				ms = append(ms, map[string]any{"role": "user", "content": fmt.Sprint("t", i)})
			case 3:
				// room to spare, which a join may not write into
				ms = append(ms, map[string]any{"role": "user", "content": append(make([]any, 0, 8), part(fmt.Sprint("p", i)))})
			default:
				ms = append(ms, map[string]any{"role": "user", "content": []map[string]any{part(fmt.Sprint("m", i))}})
			}
		}
		was, _ := json.Marshal(ms)
		want, _ := json.Marshal(before(ms))
		out, _ := withoutSilentAssistants(ms)
		got, _ := json.Marshal(out)
		if string(got) != string(want) && len(out) > 0 {
			t.Fatalf("%s\ngave %s\nwant %s", was, got, want)
		}
		if now, _ := json.Marshal(ms); string(now) != string(was) {
			t.Fatalf("%s\nbecame %s", was, now)
		}
	}
}

// Each skill's words go to the result they went to when every result was
// looked through for each: its Skill call's, else the one it follows, else
// the last.
func TestSkillBodiesGoWhereTheyWent(t *testing.T) {
	const head = "Base directory for this skill: "
	r := rand.New(rand.NewPCG(11, 4))
	for range 20_000 {
		ids := []string{"a", "b", "c", "d", ""}
		ask := Message{Role: "assistant"}
		skills := map[string]bool{}
		for _, id := range ids[:4] {
			name := "Read"
			if r.IntN(2) == 0 {
				name = "Skill"
				skills[id] = true
			}
			ask.Parts = append(ask.Parts, Part{Kind: ToolCall, ID: id, CallID: id, Name: name})
		}
		skills[""] = false
		ms, results, want := []Message{ask}, []Part(nil), []Part(nil)
		for range 1 + r.IntN(3) {
			m := Message{Role: "user"}
			for range r.IntN(5) {
				if r.IntN(2) == 0 {
					p := Part{Kind: ToolResult, CallID: ids[r.IntN(len(ids))], Text: []string{"", "Launching", head + "/had"}[r.IntN(3)]}
					m.Parts = append(m.Parts, p)
					results = append(results, p)
				} else {
					m.Parts = append(m.Parts, Part{Kind: Text, Text: []string{"hello", head + fmt.Sprint("/", len(m.Parts))}[r.IntN(2)]})
				}
			}
			ms = append(ms, m)
		}
		if len(results) == 0 {
			continue
		}
		want = slices.Clone(results)
		seen := false
		for _, m := range ms[1:] {
			last := ""
			for _, p := range m.Parts {
				if p.Kind == ToolResult {
					seen, last = true, p.CallID
					continue
				}
				if !seen || !strings.HasPrefix(p.Text, head) {
					continue
				}
				k := slices.IndexFunc(want, func(r Part) bool { return skills[r.CallID] && !strings.Contains(r.Text, head) })
				if k < 0 {
					k = slices.IndexFunc(want, func(r Part) bool { return r.CallID == last })
				}
				if k < 0 {
					k = len(want) - 1
				}
				if want[k].Text != "" {
					want[k].Text += "\n\n"
				}
				want[k].Text += p.Text
			}
		}
		if got := withSkillBodies(results, ms); !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v\ngave %+v\nwant %+v", ms, got, want)
		}
	}
}

// A function response's texts have a blank line between them, but not after
// what is blank, as before.
func TestFunctionResponseTextsJoinAsBefore(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 8))
	texts := []string{"a", " ", "\n", "b c", " d "}
	for range 5000 {
		said := []string{"", " ", "out"}[r.IntN(3)]
		want := said
		parts := make([]gPart, r.IntN(6))
		for i := range parts {
			parts[i].Text = texts[r.IntN(len(texts))]
			if strings.TrimSpace(want) != "" {
				want += "\n\n"
			}
			want += parts[i].Text
		}
		functionResponseParts(parts, &said)
		if said != want {
			t.Fatalf("%+v gave %q, want %q", parts, said, want)
		}
	}
}
