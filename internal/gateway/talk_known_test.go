package gateway

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// talkGrown is a conversation that grows as an agent's does, its calls
// answered mostly as they should be.
type talkGrown struct {
	r     *rand.Rand
	input bool // a Responses input, not a Messages one
	els   []string
	turns []int // how many elements there were after each turn
	calls int
	odd   int // one step in so many is one a client shouldn't send; 0: none
}

func newTalkGrown(input bool, seed uint64, odd int) *talkGrown {
	return &talkGrown{r: rand.New(rand.NewPCG(seed, 31)), input: input, odd: odd}
}

func (g *talkGrown) words() string { return strings.Repeat("some words ", 5+g.r.IntN(60)) }

func (g *talkGrown) add(format string, a ...any) { g.els = append(g.els, fmt.Sprintf(format, a...)) }

func (g *talkGrown) id() string {
	if g.odd > 0 && g.calls > 0 && g.r.IntN(12*g.odd) == 0 {
		return fmt.Sprintf("call_%d", 1+g.r.IntN(g.calls)) // named before
	}
	g.calls++
	return fmt.Sprintf("call_%d", g.calls)
}

// step is the next turn of the model, with the results it gets.
func (g *talkGrown) step() {
	defer func() { g.turns = append(g.turns, len(g.els)) }()
	if g.odd > 0 && g.r.IntN(g.odd) == 0 {
		odds := g.odds()
		g.els = append(g.els, odds[g.r.IntN(len(odds))]...)
		return
	}
	n := g.r.IntN(4)
	if g.input {
		if g.r.IntN(2) == 0 {
			g.add(`{"type":"reasoning","summary":[],"encrypted_content":"c2VhbA=="}`)
		}
		if n == 0 {
			g.add(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}`, g.words())
			g.add(`{"type":"message","role":"user","content":[{"type":"input_text","text":%q}]}`, g.words())
			return
		}
		var ids, kinds []string
		for i := range n {
			if i > 0 && g.r.IntN(3) == 0 {
				g.add(`{"type":"reasoning","summary":[],"encrypted_content":"c2VhbA=="}`)
			}
			kind := []string{"function_call", "function_call", "custom_tool_call", "local_shell_call"}[g.r.IntN(4)]
			ids, kinds = append(ids, g.id()), append(kinds, kind)
			g.add(`{"type":%q,"call_id":%q,"name":"exec","arguments":"{}"}`, kind, ids[len(ids)-1])
		}
		for i, id := range ids {
			g.add(`{"type":%q,"call_id":%q,"output":%q}`, kinds[i]+"_output", id, g.words())
		}
		return
	}
	if n == 0 {
		g.add(`{"role":"assistant","content":[{"type":"text","text":%q}]}`, g.words())
		g.add(`{"role":"user","content":%q}`, g.words())
		return
	}
	var uses, results []string
	for range n {
		id := g.id()
		uses = append(uses, fmt.Sprintf(`{"type":"tool_use","id":%q,"name":"Bash","input":{"command":%q}}`, id, g.words()))
		results = append(results, fmt.Sprintf(`{"type":"tool_result","tool_use_id":%q,"content":%q}`, id, g.words()))
	}
	g.add(`{"role":"assistant","content":[%s]}`, strings.Join(uses, ","))
	g.add(`{"role":"user","content":[%s]}`, strings.Join(results, ","))
}

// odds are the turns one of the steps has to change something in, or has a
// rule for.
func (g *talkGrown) odds() [][]string {
	id := g.id()
	old := fmt.Sprintf("call_%d", 1+g.r.IntN(g.calls))
	if g.input {
		call := func(kind, id string) string {
			return fmt.Sprintf(`{"type":%q,"call_id":%q,"name":"exec","arguments":"{}"}`, kind, id)
		}
		result := func(kind, id string) string {
			return fmt.Sprintf(`{"type":%q,"call_id":%q,"output":"done"}`, kind, id)
		}
		note := `{"type":"message","role":"user","content":[{"type":"input_text","text":"wait"}]}`
		said := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"so"}]}`
		thought := `{"type":"reasoning","summary":[{"type":"summary_text","text":"hm"}]}`
		return [][]string{
			{call("function_call", id)}, // interrupted
			{call("function_call", id), note, result("function_call_output", id)},
			{call("function_call", id), said, result("function_call_output", id)},
			{call("function_call", id), thought, result("function_call_output", id)},
			{call("function_call", id), `{"type":"reasoning","role":7,"summary":[]}`, result("function_call_output", id)},
			{call("function_call", id), call("custom_tool_call", id+"b"), result("function_call_output", id), thought, result("custom_tool_call_output", id+"b")},
			{result("function_call_output", id), call("function_call", id)},
			{call("function_call", id), result("custom_tool_call_output", id)},
			{call("function_call", id), result("tool_search_output", id)},
			{result("function_call_output", old)},
			{result("function_call_output", "")},
			{result("custom_tool_call_output", "nobody")},
			{thought},
			{`{"type":"reasoning","summary":[{"type":"summary_text","text":"hm"}],"encrypted_content":"c2VhbA=="}`},
			{`{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"hm"}]}`},
			{`{"type":"web_search_call","id":"ws_1","status":"completed"}`},
			{`{"type":"tool_search_call","call_id":"` + id + `","arguments":{}}`, `{"type":"tool_search_output","call_id":"` + id + `","tools":[]}`},
			{`{"type":7,"call_id":"` + id + `"}`},
			{`{"type":"message","role":7,"content":"x"}`},
			{`{"type":"function_c\u0061ll","call_id":"` + id + `","name":"exec","arguments":"{}"}`},
			{`"text"`},
		}
	}
	use := func(id string) string {
		return `{"type":"tool_use","id":"` + id + `","name":"Bash","input":{}}`
	}
	result := func(id string) string {
		return `{"type":"tool_result","tool_use_id":"` + id + `","content":"done"}`
	}
	message := func(role string, blocks ...string) string {
		return `{"role":"` + role + `","content":[` + strings.Join(blocks, ",") + `]}`
	}
	text := `{"type":"text","text":"wait"}`
	return [][]string{
		{message("assistant", use(id))}, // interrupted
		{message("assistant", use(id)), message("user", text)},
		{message("assistant", use(id)), message("user", text), message("user", result(id))},
		{message("assistant", use(id)), message("user", text, result(id))},
		{message("assistant", use(id), use(id+"b")), message("user", result(id))},
		{message("assistant", use(id), use(id+"b")), message("user", result(id)), message("user", result(id+"b"))},
		{message("assistant", use(id)), message("user", result(id), result(id))},
		{message("user", result(old))},
		{message("user", result("nobody"))},
		{message("user", result(id)), message("assistant", use(id))},
		{message("assistant", use(id)), message("assistant", text), message("user", result(id))},
		{message("assistant", strings.Replace(use(id), "tool_use", `tool\u005fuse`, 1)), message("user", result(id))},
		{`{"role":"user","content":"plain"}`},
		{`{"role":"assistant","content":null}`},
		{`"text"`},
		{message("assistant", use("")), message("user", result(""))},
	}
}

func (g *talkGrown) body() []byte {
	head := `{"model":"m","messages":[`
	if g.input {
		head = `{"model":"m","input":[`
	}
	return []byte(head + strings.Join(g.els, ",") + `],"stream":true}`)
}

// talkSteps is what the four steps make of body: the same whether body is
// held, and read on from what is known of it, or not.
func talkSteps(body []byte, input bool) []string {
	var out []string
	if input {
		for i := range 4 {
			out = append(out, string(mendToolItems(body, i&1 != 0, i&2 != 0)))
		}
		for _, required := range []bool{false, true} {
			nb, placed := withReasoningText(body, required)
			out = append(out, fmt.Sprint(placed)+string(nb))
		}
		return out
	}
	msgs, _, _ := topMember(body, "messages")
	out = append(out, fmt.Sprint(messagesPairedFast(msgs)))
	if ids := clientToolUseIDs(body); ids != nil {
		out = append(out, fmt.Sprint(string(ids.b), ids.ends))
	} else {
		out = append(out, "none")
	}
	return out
}

// talkKnownOf is what is known of the conversation of body, a held one.
func talkKnownOf(t testing.TB, body []byte, input bool) knownTalk {
	t.Helper()
	key := "messages"
	if input {
		key = "input"
	}
	talk, ok := knownTalkIn(body, key)
	if !ok {
		t.Fatal("nothing can be known of the conversation")
	}
	return talk
}

// Every step makes of a conversation it knows the first part of what it
// makes of the whole, whatever follows that part: turns, a call without a
// result, a result that comes later, before its call or for a call of long
// ago, or the conversation taken back and gone on from differently.
func TestKnownTalkIsReadAsTheWhole(t *testing.T) {
	seeds, steps := 24, 40
	if raceOn {
		seeds, steps = 4, 25
	}
	for _, input := range []bool{true, false} {
		shorter := 0
		for seed := range uint64(seeds) {
			bodyPasts.forget()
			g := newTalkGrown(input, seed, []int{0, 60, 20, 6}[seed%4])
			for range 60 {
				g.step()
			}
			for n := range steps {
				if seed%3 == 2 && n%9 == 8 {
					g.els = slices.Clip(g.els[:len(g.els)-1-g.r.IntN(12)])
				}
				g.step()
				body := g.body()
				want := talkSteps(bytes.Clone(body), input)
				off := holdBodyScoped(body, nil)
				got := talkSteps(body, input)
				if len(body) >= 2*prefixMin {
					talk := talkKnownOf(t, body, input)
					for _, count := range []int{talk.from(&talk.known.paired), talk.from(&talk.known.mended), talk.from(&talk.known.texted)} {
						if count > 0 {
							shorter++
						}
					}
				}
				off()
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("input %t, seed %d, step %d, %d: %d bytes, the whole's %d\n%s", input, seed, n, i, len(got[i]), len(want[i]), strings.Join(g.els[max(0, len(g.els)-6):], "\n"))
					}
				}
			}
		}
		if least := seeds * steps / 2; shorter < least {
			t.Errorf("input %t: %d of the steps were read on, want %d", input, shorter, least)
		}
	}
	bodyPasts.forget()
}

// Each odd turn is seen after turns the steps have gone over, and in the
// place of the last of them, when the conversation is taken back.
func TestKnownTalkSeesEachOddTurn(t *testing.T) {
	for _, input := range []bool{true, false} {
		clean := newTalkGrown(input, 7, 0)
		for range 120 {
			clean.step()
		}
		for i := range 3 * len(clean.odds()) {
			kind, back, rounds := i/3, i%3 > 0, 1+2*(i%2)
			bodyPasts.forget()
			g := newTalkGrown(input, uint64(kind), 0)
			g.els, g.turns, g.calls = slices.Clip(clean.els), slices.Clip(clean.turns), clean.calls
			before := 0
			// taken back to where a turn ended after what is known, so
			// on until there is one
			for n := 0; n < rounds || back && before == len(g.els); n++ {
				g.step()
				g.step()
				body := g.body()
				off := holdBodyScoped(body, nil)
				before = len(g.els)
				if back {
					at, _ := slices.BinarySearch(g.turns, talkKnownOf(t, body, input).first)
					before = g.turns[at]
				}
				talkSteps(body, input)
				off()
			}
			g.els = append(slices.Clip(g.els[:before]), g.odds()[kind]...)
			for n := range 4 {
				body := g.body()
				want := talkSteps(bytes.Clone(body), input)
				off := holdBodyScoped(body, nil)
				if talk := talkKnownOf(t, body, input); n == 0 {
					for _, count := range []*atomic.Int32{&talk.known.paired, &talk.known.mended, &talk.known.texted} {
						if ofInput := count != &talk.known.paired; ofInput == input && talk.from(count) == 0 {
							t.Fatalf("input %t: nothing is known of the turns before", input)
						}
					}
				}
				got := talkSteps(body, input)
				off()
				if !slices.Equal(got, want) {
					t.Errorf("input %t, back %t, %d turns after\n%s\nnot what the whole makes", input, back, n, strings.Join(g.els[before:], "\n"))
					break
				}
				g.step()
			}
		}
	}
	bodyPasts.forget()
}

// A turn added to a long conversation is all that is read of it: the
// messages known are passed over, whatever they hold.
func TestKnownTalkReadsLittle(t *testing.T) {
	for _, input := range []bool{true, false} {
		bodyPasts.forget()
		g := newTalkGrown(input, 3, 0)
		for range 400 {
			g.step()
		}
		off := holdBodyScoped(g.body(), nil)
		off()
		// what is known of the turns before, on a longer part too
		gone := func(talk knownTalk) {
			t.Helper()
			counts := map[string]int{}
			if input {
				counts["mended"], counts["texted"] = talk.from(&talk.known.mended), talk.from(&talk.known.texted)
			} else {
				counts["paired"], counts["ids"] = talk.from(&talk.known.paired), 0
				if ids := talk.known.ids.Load(); ids != nil {
					counts["ids"] = ids.n
				}
			}
			for name, count := range counts {
				if talk.first-count > 40 {
					t.Fatalf("%s: %d of %d gone over", name, count, talk.first)
				}
			}
		}
		// until the part that is known has become a longer one many times
		longer, first := 0, 0
		for n := 0; longer < 12; n++ {
			if n == 400 {
				t.Fatalf("input %t: %d of the conversation known after %d turns", input, first, n)
			}
			g.step()
			body := g.body()
			off := holdBodyScoped(body, nil)
			talk := talkKnownOf(t, body, input)
			if talk.first > first {
				longer, first = longer+1, talk.first
			}
			if n > 0 {
				gone(talk)
			}
			talkSteps(body, input)
			off()
		}
		g.step()
		body := g.body()
		off = holdBodyScoped(body, nil)
		talk := talkKnownOf(t, body, input)
		if talk.ends.len()-talk.first > 40 {
			t.Fatalf("input %t: %d of %d known", input, talk.first, talk.ends.len())
		}
		gone(talk)
		if input {
			reads := 0
			was := toolItemsRead
			toolItemsRead = func(body []byte) *toolItems { reads++; return was(body) }
			mendToolItems(body, true, true)
			toolItemsRead = was
			if reads != 0 {
				t.Errorf("the whole input was read %d times", reads)
			}
			if n := bytesAllocated(func() { withReasoningText(body, false) }); !raceOn && n > uint64(len(body)/8) {
				t.Errorf("withReasoningText took %d bytes of a body of %d", n, len(body))
			}
		} else {
			ids := talk.known.ids.Load()
			// only ids that are known of the first part show that it
			// isn't read again
			var mine heldIDs
			mine.add([]byte("known"))
			talk.known.ids.Store(&idsKnown{ids.n, mine})
			if got := clientToolUseIDs(body); got == nil || !bytes.HasPrefix(got.b, []byte("known")) || len(got.b) > 2<<10 {
				t.Errorf("the ids of the messages known were read again: %+v", got)
			}
		}
		off()
	}
	bodyPasts.forget()
}

// What is known of a conversation takes little of it, and goes with it when
// magpie rests.
func TestKnownTalkIsBounded(t *testing.T) {
	bodyPasts.forget()
	g := newTalkGrown(false, 5, 0)
	long := strings.Repeat("k", 200)
	for i := range 2 * idsMost / len(long) {
		g.add(`{"role":"assistant","content":[{"type":"tool_use","id":"%s%d","name":"Bash","input":{}}]}`, long, i)
		g.add(`{"role":"user","content":[{"type":"tool_result","tool_use_id":"%s%d","content":"done"}]}`, long, i)
	}
	for range 3 {
		g.step()
		body := g.body()
		off := holdBodyScoped(body, nil)
		want := clientToolUseIDs(bytes.Clone(body))
		if got := clientToolUseIDs(body); !bytes.Equal(got.b, want.b) {
			t.Errorf("%d bytes of ids, the whole's %d", len(got.b), len(want.b))
		}
		if kept := talkKnownOf(t, body, false).known.ids.Load(); kept != nil {
			t.Errorf("%d bytes of ids kept", len(kept.ids.b))
		}
		off()
	}
	bodyPasts.forget()
	body := g.body()
	defer holdBodyScoped(body, nil)()
	if talk, ok := knownTalkIn(body, "messages"); ok && talk.known.paired.Load() != 0 {
		t.Error("a conversation is known past the rest")
	}
	bodyPasts.forget()
}

// Requests of one conversation beside each other, each longer than the last
// by its own turns, have their own answers.
func TestKnownTalkSideBySide(t *testing.T) {
	for _, input := range []bool{true, false} {
		bodyPasts.forget()
		g := newTalkGrown(input, 11, 0)
		for range 120 {
			g.step()
		}
		var wg sync.WaitGroup
		for w := range 6 {
			mine := newTalkGrown(input, uint64(100+w), 15)
			mine.els, mine.calls = slices.Clip(slices.Clone(g.els)), g.calls
			wg.Go(func() {
				for range 8 {
					mine.step()
					body := mine.body()
					want := talkSteps(bytes.Clone(body), input)
					off := holdBodyScoped(body, nil)
					got := talkSteps(body, input)
					off()
					if !slices.Equal(got, want) {
						t.Errorf("input %t: not what the whole makes", input)
					}
				}
			})
		}
		wg.Wait()
	}
	bodyPasts.forget()
}
