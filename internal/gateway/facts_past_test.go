package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
)

// factsGrown is an agent's conversation that grows, its messages raw, so
// that what was sent once is sent again byte for byte.
type factsGrown struct {
	r     *rand.Rand
	proto provider.Protocol
	els   []string
	open  []string // the calls not answered yet
	calls int
	wild  bool // it says the odd things a reader has a rule for
}

func newFactsGrown(proto provider.Protocol, seed uint64, wild bool) *factsGrown {
	return &factsGrown{r: rand.New(rand.NewPCG(seed, 29)), proto: proto, wild: wild}
}

// factsText is s as JSON.
func factsText(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// words is something said, now and then something a reader looks for.
func (g *factsGrown) words() string {
	n := g.r.IntN(1000)
	plain := strings.Repeat(fmt.Sprintf("word%d and ", n), 1+g.r.IntN(60))
	dir := fmt.Sprintf("/Users/kim/work/app%d", g.r.IntN(5))
	odd := 14
	if !g.wild {
		odd = 90
	}
	switch g.r.IntN(odd) {
	case 0:
		return "<environment_context>\n  <cwd>" + dir + "</cwd>\n  <shell>zsh</shell>\n</environment_context>"
	case 1:
		return "<env>\nWorking directory: " + dir + "\nIs directory a git repo: Yes\n</env>"
	case 2:
		return "<system-reminder>\nPrimary working directory: " + dir + "\n</system-reminder>" + plain
	case 3:
		return "This session is being continued from a previous conversation that ran out of context. " + plain
	case 4:
		return codexsummary.Prefix + "\n" + plain
	case 5:
		return "Your task is to create a detailed summary of the conversation so far. " + plain
	case 6:
		return ""
	case 7:
		return "<system-reminder>\n" + plain + "\n</system-reminder>"
	case 8:
		return titleFork + " " + plain
	case 9:
		return titleSystems[n%len(titleSystems)] + " " + plain
	}
	return plain
}

func (g *factsGrown) call() string {
	g.calls++
	id := fmt.Sprintf("call_%d", g.calls)
	if g.wild {
		switch g.r.IntN(40) {
		case 0:
			id = "call_1" // said before
		case 1:
			id = fetchCardMark + "1"
		}
	}
	g.open = append(g.open, id)
	return id
}

// name is a tool's; one of none now and then.
func (g *factsGrown) name() string {
	if g.wild && g.r.IntN(150) == 0 {
		return ""
	}
	return [...]string{"Bash", "Read", "shell"}[g.r.IntN(3)]
}

// user adds what the user says, and assistant what the model does.
func (g *factsGrown) user() {
	switch g.proto {
	case provider.Responses:
		g.add(`{"type":"message","role":"user","content":[{"type":"input_text","text":%s}]}`, factsText(g.words()))
	case provider.Chat:
		g.add(`{"role":"user","content":%s}`, factsText(g.words()))
	default:
		g.add(`{"role":"user","content":[{"type":"text","text":%s},{"type":"text","text":%s}]}`, factsText(g.words()), factsText(g.words()))
	}
}

func (g *factsGrown) add(format string, a ...any) { g.els = append(g.els, fmt.Sprintf(format, a...)) }

func (g *factsGrown) step() {
	if len(g.open) > 0 {
		g.results()
		return
	}
	if g.wild {
		g.odd()
	}
	calls := g.r.IntN(4)
	switch g.proto {
	case provider.Responses:
		if g.r.IntN(3) == 0 {
			g.add(`{"type":"reasoning","summary":[],"encrypted_content":%s}`, factsText(strings.Repeat("Q", g.r.IntN(300))))
		}
		if calls == 0 || g.r.IntN(2) == 0 {
			g.add(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":%s}]}`, factsText(g.words()))
		}
		for range calls {
			if g.r.IntN(3) == 0 {
				g.add(`{"type":"custom_tool_call","call_id":%q,"name":%q,"input":%s}`, g.call(), g.name(), factsText(g.words()))
				continue
			}
			g.add(`{"type":"function_call","call_id":%q,"name":%q,"arguments":%s}`, g.call(), g.name(), factsText(`{"a":`+factsText(g.words())+`}`))
		}
	case provider.Chat:
		var list []string
		for range calls {
			list = append(list, fmt.Sprintf(`{"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}`, g.call(), g.name(), factsText(`{"a":1}`)))
		}
		if len(list) == 0 {
			g.add(`{"role":"assistant","content":%s}`, factsText(g.words()))
		} else {
			g.add(`{"role":"assistant","content":%s,"tool_calls":[%s]}`, factsText(g.words()), strings.Join(list, ","))
		}
	default:
		list := []string{fmt.Sprintf(`{"type":"text","text":%s}`, factsText("said "+g.words()))}
		if g.r.IntN(3) == 0 {
			list = append([]string{`{"type":"thinking","thinking":"hm","signature":"c2ln"}`}, list...)
		}
		for range calls {
			list = append(list, fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":{"a":%s}}`, g.call(), g.name(), factsText(g.words())))
		}
		g.add(`{"role":"assistant","content":[%s]}`, strings.Join(list, ","))
	}
	if calls == 0 {
		g.user()
	}
}

// results answers the open calls.
func (g *factsGrown) results() {
	var list []string
	for _, id := range g.open {
		said := factsText(g.words())
		switch g.proto {
		case provider.Responses:
			kind := "function_call_output"
			if g.r.IntN(4) == 0 {
				kind = "custom_tool_call_output"
			}
			if g.r.IntN(12) == 0 {
				said = `[{"type":"input_text","text":` + said + `},{"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgo="}]`
			}
			g.add(`{"type":%q,"call_id":%q,"output":%s}`, kind, id, said)
		case provider.Chat:
			g.add(`{"role":"tool","tool_call_id":%q,"content":%s}`, id, said)
		default:
			list = append(list, fmt.Sprintf(`{"type":"tool_result","tool_use_id":%q,"content":%s}`, id, said))
		}
	}
	if g.proto == provider.Anthropic {
		if g.r.IntN(6) == 0 {
			list = append(list, fmt.Sprintf(`{"type":"text","text":%s}`, factsText(g.words())))
		}
		g.add(`{"role":"user","content":[%s]}`, strings.Join(list, ","))
	} else if g.r.IntN(8) == 0 {
		g.user()
	}
	g.open = g.open[:0]
}

// odd adds, now and then, a message some reader has a rule for.
func (g *factsGrown) odd() {
	if g.r.IntN(6) != 0 {
		return
	}
	switch n := g.r.IntN(12); g.proto {
	case provider.Responses:
		g.els = append(g.els, []string{
			`{"type":"message","role":"developer","content":[{"type":"input_text","text":"<collaboration_mode># Plan</collaboration_mode>"}]}`,
			`{"type":"message","role":"developer","content":[{"type":"input_text","text":"Be brief."}]}`,
			`{"role":"system","content":"Said late.\nWorking directory: /Users/kim/late"}`,
			`{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"q"}}`,
			`{"role":"user","content":"in short"}`,
			`{"type":"compaction","encrypted_content":"QUJD"}`,
			`{"type":"agent_message","content":[{"type":"input_text","text":"done"}]}`,
			`{"type":"message","r\u006fle":"assistant","content":"escaped"}`,
			`{"type":"message","role":"user","role":"assistant","content":"twice"}`,
			`{"type":"tool_search_call","call_id":"ts_1","arguments":{}}`,
			`{"type":"item_reference","id":"msg_1"}`,
			`{"type":"message","role":"assistant","content":[]}`,
		}[n])
	case provider.Chat:
		g.els = append(g.els, []string{
			`{"role":"system","content":"Late.\nWorking directory: /Users/kim/late"}`,
			`{"role":"developer","content":"Be brief."}`,
			`{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}`,
			`{"role":"user","Role":"assistant","content":"folded"}`,
			`{"role":"function","name":"f","content":"old"}`,
			`{"role":"assistant","content":null}`,
			`{"role":"user","content":""}`,
			`{"role":"us\u0065r","content":"escaped"}`,
			`{"role":"critic","content":"other"}`,
			`{"role":"tool","tool_call_id":"nobody","content":"lost"}`,
			`{"role":"assistant","content":"x","function_call":{"name":"f","arguments":"{}"}}`,
			`{"role":"user","content":"a","role":"user"}`,
		}[n])
	default:
		g.els = append(g.els, []string{
			`{"role":"system","content":"Late.\nWorking directory: /Users/kim/late"}`,
			`{"role":"user","content":"short"}`,
			`{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}`,
			`{"role":"user","Role":"assistant","content":"folded"}`,
			`{"role":"assistant","content":[]}`,
			`{"role":"user","content":[]}`,
			`{"role":"us\u0065r","content":"escaped"}`,
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + fetchCardMark + `1","content":"card"}]}`,
			`{"role":"assistant","content":[{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"q"}},{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[]}]}`,
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"nobody","content":"lost"}]}`,
			`{"role":"assistant","content":"plain"}`,
			`{"role":"user","content":"a","role":"user"}`,
		}[n])
	}
}

// begin adds what is said before the first turn.
func (g *factsGrown) begin() {
	if g.proto != provider.Anthropic {
		for range g.r.IntN(4) {
			role := [...]string{"system", "developer"}[g.r.IntN(2)]
			text := g.words()
			switch g.r.IntN(6) {
			case 0:
				text = "<collaboration_mode># Default</collaboration_mode>"
			case 1:
				text = "Working directory: /Users/kim/lead"
			}
			if g.proto == provider.Responses {
				g.add(`{"type":"message","role":%q,"content":[{"type":"input_text","text":%s}]}`, role, factsText(text))
			} else {
				g.add(`{"role":%q,"content":%s}`, role, factsText(text))
			}
			if g.r.IntN(4) == 0 {
				g.user()
			}
		}
	}
	if g.wild && g.proto == provider.Responses && g.r.IntN(3) == 0 {
		g.els = append([]string{`{"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"late","parameters":{"type":"object"}}]}`}, g.els...)
	}
	g.user()
}

// factsHeads are the rests of a request, "@" where the messages go.
var factsHeads = map[provider.Protocol][]string{
	provider.Responses: {
		`{"model":"m","instructions":"You are an agent.","input":@,"tools":[{"type":"function","name":"shell","parameters":{"type":"object"}}],"stream":true}`,
		`{"model":"m","input":@}`,
		"{ \"instructions\" : \"<env>\\nWorking directory: /Users/kim/head\\n</env>\" ,\n \"input\" : @ , \"tool_choice\":\"required\",\"tools\":[] }",
		`{"input":@,"Input":[],"model":"m"}`,
		`{"model":"m","input":@,"tools":[{"type":"function","name":"shell"},{"type":"web_search"}],"tool_choice":"auto"}`,
	},
	provider.Chat: {
		`{"model":"m","messages":@,"tools":[{"type":"function","function":{"name":"shell","parameters":{"type":"object"}}}]}`,
		"\n{ \"messages\" : @ ,\"model\":\"m\"}",
		`{"model":"m","messages":[],"messages":@}`,
		`{"model":"m","tool_choice":"required","messages":@}`,
	},
	provider.Anthropic: {
		`{"model":"m","system":[{"type":"text","text":"You are an agent.\nWorking directory: /Users/kim/head\nIs directory a git repo: No"}],"messages":@,"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"max_tokens":32000}`,
		`{"model":"m","messages":@,"max_tokens":10}`,
		`{"tools":[{"type":"advisor_20260301","name":"advisor","model":"x"}],"model":"m","messages":@,"system":"Be brief."}`,
		`{"model":"m","messages":@,"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"tools":[]}`,
	},
}

func (g *factsGrown) body(head string) []byte {
	return []byte(strings.Replace(head, "@", "["+strings.Join(g.els, ",")+"]", 1))
}

// factsKept is how many conversations are known, and how many of those
// are to be read whole.
func factsKept() (known, whole int) {
	factsPast.mu.Lock()
	defer factsPast.mu.Unlock()
	for _, k := range factsPast.kept {
		if known++; k.read.whole {
			whole++
		}
	}
	return known, whole
}

// The facts of a conversation read on from what is known of it are those
// of the whole of it, whatever is in it, as it grows, is rewound, is
// written over, or gets another head.
func TestFactsReadOnAreTheWholeRequests(t *testing.T) {
	seeds := uint64(60)
	if raceOn {
		seeds = 6
	}
	for proto := range factsHeads {
		t.Run(string(proto), func(t *testing.T) {
			t.Parallel()
			read, on := factsCompared(t, proto, 0, seeds)
			if on < read/4 {
				t.Fatalf("%d of %d requests were read on", on, read)
			}
		})
	}
}

// factsCompared compares the facts read on with the whole's in the
// conversations of proto numbered from to to: how many requests they made,
// and how many of those were read on.
func factsCompared(t *testing.T, proto provider.Protocol, from, to uint64) (read, on int) {
	heads := factsHeads[proto]
	for seed := from; seed < to; seed++ {
		g := newFactsGrown(proto, seed, seed%3 != 0)
		g.begin()
		for range 30 + g.r.IntN(200) {
			g.step()
		}
		head := heads[int(seed)%len(heads)]
		for round := range 14 {
			switch {
			case round > 2 && g.r.IntN(8) == 0: // rewound
				g.els, g.open = g.els[:len(g.els)-g.r.IntN(len(g.els)/3+1)], nil
			case round > 2 && g.r.IntN(8) == 0: // a message written over
				g.els[g.r.IntN(len(g.els))] = g.els[g.r.IntN(len(g.els))]
			case g.r.IntN(8) == 0:
				head = heads[g.r.IntN(len(heads))]
			}
			for range g.r.IntN(5) {
				g.step()
			}
			body := g.body(head)
			want := wholeFacts(proto, body)
			if f, ok := factsSoFar(proto, body); ok {
				if on++; f != want {
					t.Fatalf("seed %d, round %d, %d messages: read on %+v, whole %+v", seed, round, len(g.els), f, want)
				}
			}
			if read++; readFacts(proto, body) != want {
				t.Fatalf("seed %d, round %d: not the whole request's facts", seed, round)
			}
		}
	}
	return read, on
}

// plainFacts is a conversation of proto with nothing odd in it, n turns
// long, and one of its heads.
func plainFacts(proto provider.Protocol, seed uint64, n int) (*factsGrown, string) {
	g := newFactsGrown(proto, seed, false)
	g.begin()
	for range n {
		g.step()
	}
	return g, factsHeads[proto][0]
}

// A long conversation that grew by a message is parsed for its last
// messages alone.
func TestFactsReadOnReadsLittle(t *testing.T) {
	if raceOn {
		t.Skip("counts allocations")
	}
	for proto := range factsHeads {
		g, head := plainFacts(proto, 7, 1500)
		for range 3 {
			g.step()
			readFacts(proto, g.body(head))
		}
		body := g.body(head)
		if off := holdBodyScoped(body, nil); off != nil {
			defer off()
		}
		if _, ok := factsSoFar(proto, body); !ok {
			t.Fatalf("%s: the conversation isn't read on", proto)
		}
		whole := bytesAllocated(func() { wholeFacts(proto, body) })
		on := bytesAllocated(func() { factsSoFar(proto, body) })
		if on > whole/4 {
			t.Errorf("%s: %d bytes allocated reading on, %d for the whole", proto, on, whole)
		}
	}
}

// bytesAllocated is what f allocates a run, about.
func bytesAllocated(f func()) uint64 {
	const runs = 20
	var before, after runtime.MemStats
	f()
	runtime.ReadMemStats(&before)
	for range runs {
		f()
	}
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) / runs
}

// What is known of a conversation holds none of its bytes, is left alone
// by a request that goes on from it, and is given back at rest.
func TestFactsKnownAreTheirOwn(t *testing.T) {
	for proto := range factsHeads {
		factsPast.forget()
		g, head := plainFacts(proto, 11, 300)
		g.els[0] = strings.Replace(g.els[0], "word", "<cwd>/Users/kim/mine</cwd> word", 1)
		body := g.body(head)
		want := wholeFacts(proto, body)
		readFacts(proto, body)
		if known, whole := factsKept(); known != 1 || whole != 0 {
			t.Fatalf("%s: %d conversations known, %d to be read whole", proto, known, whole)
		}
		again := bytes.Clone(body)
		for i := range body {
			body[i] = 'x'
		}
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				if got, ok := factsSoFar(proto, again); !ok || got != want {
					t.Errorf("%s: %+v (%t) from what is known, %+v the whole", proto, got, ok, want)
				}
			})
		}
		all.Wait()
		factsPast.forget()
		if known, _ := factsKept(); known != 0 {
			t.Fatalf("%s: %d conversations known at rest", proto, known)
		}
	}
}

// What is kept of a conversation is small: one whose system's words before
// the first reply, or whose folder, are too much to keep is read whole.
func TestFactsKnownAreBounded(t *testing.T) {
	lead := func(n, size int) []string {
		var els []string
		for range n {
			els = append(els, `{"type":"message","role":"developer","content":[{"type":"input_text","text":`+factsText(strings.Repeat("a", size))+`}]}`)
		}
		return els
	}
	folder := func(size int) []string {
		return []string{`{"role":"user","content":` + factsText("<cwd>/Users/"+strings.Repeat("k", size)+"</cwd>") + `}`}
	}
	mode := `{"type":"message","role":"developer","content":[{"type":"input_text","text":"<collaboration_mode># Plan</collaboration_mode>"}]}`
	replied := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Yes."}]}`
	for _, c := range []struct {
		name  string
		first []string
		on    bool
	}{
		{"a mode", []string{mode}, true},
		{"a mode said again", []string{mode, replied, mode}, false},
		{"a call of no tool", []string{`{"type":"function_call","call_id":"none","name":"","arguments":"{}"}`}, false},
		{"as many as are kept", lead(factsLeads, 10), true},
		{"one more", lead(factsLeads+1, 10), false},
		{"long ones", lead(4, factsLead/4-200), true},
		{"longer ones", lead(4, factsLead/4), false},
		{"a folder", folder(factsWords / 2), true},
		{"a longer folder", folder(factsWords + 1), false},
	} {
		factsPast.forget()
		g, head := plainFacts(provider.Responses, 5, 300)
		g.els = append(c.first, slices.DeleteFunc(g.els, func(el string) bool {
			return strings.Contains(el, "/Users/kim") // said after c's folder
		})...)
		body := g.body(head)
		got, ok := factsSoFar(provider.Responses, body)
		if ok != c.on {
			t.Errorf("%s: read on %t", c.name, ok)
		}
		if ok && got != wholeFacts(provider.Responses, body) {
			t.Errorf("%s: %+v isn't the whole's", c.name, got)
		}
		if known, whole := factsKept(); known != 1 || (whole == 0) != c.on {
			t.Errorf("%s: %d known, %d to be read whole", c.name, known, whole)
		}
	}
	factsPast.forget()
}

// What is known of a conversation holds for the request it was read as: the
// same messages in another protocol, or with Claude Code's advisor, whose
// words are then taken out of them, are read on their own.
func TestFactsKnownAreOfOneReading(t *testing.T) {
	g, plain := plainFacts(provider.Anthropic, 7, 300)
	// the folder is named in the advisor's instructions alone
	other := strings.NewReplacer("cwd", "pwd", "orking directory", "orking place")
	for i, el := range g.els {
		g.els[i] = other.Replace(el)
	}
	g.els[0] = `{"role":"user","content":[{"type":"text","text":` + factsText(advisorNote+"Ask it in <cwd>/Users/kim/asked</cwd>") + `}]}`
	at := slices.IndexFunc(g.els, func(el string) bool { return strings.Contains(el, "tool_result") })
	if at < 0 {
		t.Fatal("no tool answered")
	}
	advised := `{"tools":[{"type":"advisor_20260301","name":"advisor","model":"x"}],"model":"m","messages":@}`
	type asked struct {
		proto provider.Protocol
		head  string
	}
	for _, c := range [][2]asked{
		{{provider.Anthropic, plain}, {provider.Anthropic, advised}},
		{{provider.Anthropic, advised}, {provider.Anthropic, plain}},
		{{provider.Anthropic, plain}, {provider.Chat, plain}},
		{{provider.Chat, plain}, {provider.Anthropic, plain}},
	} {
		factsPast.forget()
		first := wholeFacts(c[0].proto, g.body(c[0].head))
		if got := readFacts(c[0].proto, g.body(c[0].head)); got != first {
			t.Fatalf("%+v: %+v, the whole %+v", c[0], got, first)
		}
		if known, whole := factsKept(); known != 1 || whole != 0 {
			t.Fatalf("%+v: %d known, %d to be read whole", c[0], known, whole)
		}
		want := wholeFacts(c[1].proto, g.body(c[1].head))
		if want == first {
			t.Fatalf("%+v and %+v are told apart by nothing: %+v", c[0], c[1], want)
		}
		if got := readFacts(c[1].proto, g.body(c[1].head)); got != want {
			t.Errorf("%+v after %+v: %+v, the whole %+v", c[1], c[0], got, want)
		}
	}
	factsPast.forget()
}

// A conversation is read on only where the user or a tool speaks after
// what is known of it. One that went back and had the model say something
// else there is read whole.
func TestFactsReadOnWhereTheModelIsAnswered(t *testing.T) {
	for proto, said := range map[provider.Protocol]string{
		provider.Anthropic: `{"role":"assistant","content":[{"type":"text","text":"And so."}]}`,
		provider.Chat:      `{"role":"assistant","content":"And so."}`,
		provider.Responses: `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"And so."}]}`,
	} {
		factsPast.forget()
		g, head := plainFacts(proto, 9, 300)
		body := g.body(head)
		if got, ok := factsSoFar(proto, body); !ok || got != wholeFacts(proto, body) {
			t.Fatalf("%s: %+v (%t), not the whole's", proto, got, ok)
		}
		// right after what is known of it
		known, at := factsPast.kept[0].n, 0
		for n := len("["); n < known; at++ {
			n += len(g.els[at]) + len(",")
		}
		g.els = slices.Insert(g.els, at, said)
		body = g.body(head)
		if got, ok := factsSoFar(proto, body); ok {
			t.Errorf("%s: read on from a reply that goes on: %+v", proto, got)
		}
		if got, want := readFacts(proto, body), wholeFacts(proto, body); got != want {
			t.Errorf("%s: %+v, the whole %+v", proto, got, want)
		}
	}
	factsPast.forget()
}

// factsTalkIn is body's messages as factsSoFar takes them, and each alone.
func factsTalkIn(t *testing.T, proto provider.Protocol, els ...string) (*factsTalk, [][]byte) {
	t.Helper()
	long := `{"role":"assistant","content":"` + strings.Repeat("a", prefixMin) + `"}`
	name := "messages"
	if proto == provider.Responses {
		name = "input"
	}
	talk, ok := factsTalkOf(proto, []byte(`{"`+name+`":[`+strings.Join(append(els, long), ",")+`]}`))
	if !ok {
		t.Fatalf("%s: not read: %q", proto, els)
	}
	list := elementsAfter(talk.list, 0)
	if list == nil || len(list.els) != len(els)+1 {
		t.Fatalf("%s: not %d messages", proto, len(els)+1)
	}
	return &talk, list.els[:len(els)]
}

// What a request says of itself is taken only where every reader finds the
// same: a member said twice, or spelled another way, has it read whole.
func TestFactsOfOneList(t *testing.T) {
	list := `[{"role":"user","content":"` + strings.Repeat("a", prefixMin) + `"}]`
	for body, want := range map[string]bool{
		`{"model":"m","messages":@}`:            true,
		`{"model":"m","messages":@,"tools":[]}`: true,
		`{"messages":@,"messages":@}`:           false,
		`{"Messages":@}`:                        false,
		`{"messages":@,"Messages":[]}`:          false,
		`{"messages":@,"messag\u0065s":[]}`:     false,
		`{"messages":@,"tools":[],"tools":[]}`:  false,
		`{"messages":@,"Tools":[]}`:             false,
		`{"messages":"@"}`:                      false,
		`{"messages":[]}`:                       false,
		`{"messages":[],"input":@}`:             false,
	} {
		if strings.Contains(body, `"@"`) {
			body = strings.ReplaceAll(body, "@", strings.Repeat("a", prefixMin))
		} else {
			body = strings.ReplaceAll(body, "@", list)
		}
		if _, ok := factsTalkOf(provider.Anthropic, []byte(body)); ok != want {
			t.Errorf("%.60s…%s: %t, want %t", body, body[len(body)-12:], ok, want)
		}
	}
	advised := func(proto provider.Protocol, tools string) string {
		talk, ok := factsTalkOf(proto, []byte(`{"messages":`+list+`,"tools":`+tools+`}`))
		if !ok {
			t.Fatalf("%s: not read", tools)
		}
		return talk.advisor
	}
	for tools, want := range map[string]string{
		`[{"type":"advisor_20260301","name":"advisor"}]`:                                   "advisor_20260301",
		`[{"name":"Bash","input_schema":{}},{"type":"advisor_20260301","name":"advisor"}]`: "advisor_20260301",
		`[{"type":"advisor_20260301","name":"advisor","input_schema":{"type":"object"}}]`:  "",
		`[{"name":"Bash","description":"as advisor_20260301 does","input_schema":{}}]`:     "",
		`[]`: "",
	} {
		if got := advised(provider.Anthropic, tools); got != want {
			t.Errorf("%s: advisor %q, want %q", tools, got, want)
		}
		if got := advised(provider.Chat, tools); got != "" {
			t.Errorf("%s: advisor %q in Chat", tools, got)
		}
	}
}

// Who a message is from is known only where it says so once, in its own
// letters.
func TestFactsWhoSpeaks(t *testing.T) {
	const user, model, neither = "user", "model", "neither"
	for _, c := range []struct {
		proto provider.Protocol
		el    string
		want  string
	}{
		{provider.Anthropic, `{"role":"user","content":"a"}`, user},
		{provider.Anthropic, `{"role":"assistant","content":"a"}`, model},
		{provider.Anthropic, `{"role":"system","content":"a"}`, neither},
		{provider.Anthropic, `{"role":"user","r\u006fle":"assistant"}`, neither},
		{provider.Anthropic, `{"role":"user","Role":"assistant"}`, neither},
		{provider.Anthropic, `{"role":"user","Type":"message"}`, neither},
		{provider.Anthropic, `{"role":"us\u0065r","content":"a"}`, neither},
		{provider.Anthropic, `{"role":"user","role":"user"}`, neither},
		{provider.Anthropic, `{"role":"user","type":"a","type":"b"}`, neither},
		{provider.Anthropic, `{"role":7,"content":"a"}`, neither},
		{provider.Anthropic, `"text"`, neither},
		{provider.Chat, `{"role":"user","content":"a"}`, user},
		{provider.Chat, `{"role":"tool","tool_call_id":"c","content":"a"}`, user},
		{provider.Chat, `{"role":"assistant","content":"a"}`, model},
		{provider.Chat, `{"role":"developer","content":"a"}`, neither},
		{provider.Chat, `{"role":"function","name":"f","content":"a"}`, neither},
		{provider.Responses, `{"role":"user","content":"a"}`, user},
		{provider.Responses, `{"type":"message","role":"user","content":"a"}`, user},
		{provider.Responses, `{"type":"function_call_output","call_id":"c","output":"a"}`, user},
		{provider.Responses, `{"type":"custom_tool_call_output","call_id":"c","output":"a"}`, user},
		{provider.Responses, `{"role":"assistant","content":"a"}`, model},
		{provider.Responses, `{"type":"message","role":"assistant","content":"a"}`, model},
		{provider.Responses, `{"type":"function_call","call_id":"c","name":"f","arguments":"{}"}`, model},
		{provider.Responses, `{"type":"custom_tool_call","call_id":"c","name":"f","input":"a"}`, model},
		{provider.Responses, `{"type":"reasoning","summary":[]}`, neither},
		{provider.Responses, `{"type":"web_search_call","id":"w"}`, neither},
		{provider.Responses, `{"type":"additional_tools","role":"user","tools":[]}`, neither},
		{provider.Responses, `{"type":"agent_message","role":"assistant","content":[]}`, neither},
		{provider.Responses, `{"type":"message","role":"system","content":"a"}`, neither},
	} {
		talk, els := factsTalkIn(t, c.proto, c.el)
		if got := talk.asks(els[0]); got != (c.want == user) {
			t.Errorf("%s: %s: the user's or a tool's %t, want %s", c.proto, c.el, got, c.want)
		}
		if got := talk.replies(els[0]); got != (c.want == model) {
			t.Errorf("%s: %s: the model's %t, want %s", c.proto, c.el, got, c.want)
		}
	}
}

// The system's messages kept are those before the model first says or does
// something, and those alone.
func TestFactsLead(t *testing.T) {
	const (
		says  = `{"type":"message","role":"developer","content":"Be brief."}`
		mode  = `{"type":"message","role":"developer","content":"<collaboration_mode># Plan</collaboration_mode>"}`
		more  = `{"type":"message","role":"system","content":"Be quick."}`
		asked = `{"type":"message","role":"user","content":"a"}`
	)
	for _, c := range []struct {
		proto provider.Protocol
		els   []string
		want  []int
		moded bool
	}{
		{provider.Responses, []string{says, asked, more}, []int{0, 2}, false},
		{provider.Responses, []string{says, mode, asked}, []int{0, 1}, true},
		{provider.Responses, []string{says, `{"role":"assistant","content":"b"}`, mode}, []int{0}, false},
		{provider.Responses, []string{says, `{"type":"function_call","call_id":"c","name":"f"}`, mode}, []int{0}, false},
		{provider.Responses, []string{says, `{"type":"function_call_output","call_id":"c"}`, mode}, []int{0}, false},
		{provider.Responses, []string{says, `{"type":"custom_tool_call","call_id":"c","name":"f"}`, mode}, []int{0}, false},
		{provider.Responses, []string{says, `{"type":"tool_search_call","call_id":"c"}`, mode}, []int{0}, false},
		{provider.Responses, []string{says, `{"type":"reasoning","summary":[]}`, mode}, []int{0}, false},
		{provider.Responses, []string{`{"type":"additional_tools","role":"developer","tools":[]}`, says}, []int{1}, false},
		{provider.Chat, []string{`{"role":"system","content":"a"}`, `{"role":"user","content":"b"}`, `{"role":"developer","content":"c"}`}, []int{0, 2}, false},
		{provider.Chat, []string{`{"role":"system","content":"a"}`, `{"role":"assistant","content":"b"}`, `{"role":"developer","content":"c"}`}, []int{0}, false},
		{provider.Chat, []string{`{"role":"system","content":"a"}`, `{"role":"tool","content":"b"}`, `{"role":"developer","content":"c"}`}, []int{0}, false},
	} {
		talk, els := factsTalkIn(t, c.proto, c.els...)
		lead, moded, ok := talk.leads(els)
		if !ok {
			t.Errorf("%s: %q: not known", c.proto, c.els)
			continue
		}
		var got []int
		for _, l := range lead {
			got = append(got, slices.Index(c.els, string(talk.list[l[0]:l[1]])))
		}
		if !slices.Equal(got, c.want) || moded != c.moded {
			t.Errorf("%s: %q: %v, a mode %t; want %v, %t", c.proto, c.els, got, moded, c.want, c.moded)
		}
	}
	// a role a reader may read as the system's isn't passed over
	for _, el := range []string{
		`{"role":"syst\u0065m","content":"a"}`,
		`{"rol\u0065":"system","content":"a"}`,
		`{"role":"user","role":"system","content":"a"}`,
	} {
		talk, els := factsTalkIn(t, provider.Chat, el, `{"role":"user","content":"b"}`)
		if lead, _, ok := talk.leads(els); ok {
			t.Errorf("%s: known, with %v", el, lead)
		}
	}
}

// What a conversation says at its start alone, what the last messages say
// nothing of, and what a request is refused for are the whole's too.
func TestFactsReadOnKeepWhatIsSaidOnce(t *testing.T) {
	defer factsPast.forget()
	message := func(proto provider.Protocol, role, text string) string {
		if proto == provider.Responses {
			return fmt.Sprintf(`{"type":"message","role":%q,"content":%s}`, role, factsText(text))
		}
		return fmt.Sprintf(`{"role":%q,"content":%s}`, role, factsText(text))
	}
	long := strings.Repeat("some words ", 4000)
	for proto := range factsHeads {
		list := "messages"
		if proto == provider.Responses {
			list = "input"
		}
		plain := `{"model":"m",` + factsText(list) + `:@}`
		talk := func(first ...string) []string {
			els := append(first, message(proto, "user", long))
			for i := range 12 {
				els = append(els, message(proto, "assistant", fmt.Sprint("so ", i)), message(proto, "user", fmt.Sprint("and ", i)))
			}
			return els
		}
		type asked struct {
			name, head string
			els        []string
			want       bodyFacts
			on         bool
		}
		// the turn goes on where the user says nothing
		quiet := []string{message(proto, "user", long), message(proto, "assistant", "a"), message(proto, "user", "")}
		for range 6 {
			quiet = append(quiet, message(proto, "assistant", "b"))
		}
		cases := []asked{
			{"a turn that goes on", plain, quiet, bodyFacts{turn: 1, within: true, wordy: true}, true},
			{"turns that ended", plain, talk(), bodyFacts{turn: 13, asked: "and 11"}, true},
		}
		if proto != provider.Anthropic {
			cases = append(cases, asked{"the folder of the system's message", plain,
				talk(message(proto, "system", "<cwd>/Users/kim/lead</cwd>")), bodyFacts{turn: 13, dir: "/Users/kim/lead", asked: "and 11"}, true})
		}
		if proto == provider.Responses {
			cases = append(cases, asked{"no tool to choose", `{"input":@,"tools":[],"tool_choice":{"type":"allowed_tools","mode":"required","tools":[]}}`,
				talk(), bodyFacts{}, false})
		}
		for _, c := range cases {
			factsPast.forget()
			body := (&factsGrown{els: c.els}).body(c.head)
			if got := wholeFacts(proto, body); got != c.want {
				t.Errorf("%s: %s: the whole's %+v, want %+v", proto, c.name, got, c.want)
			}
			if got, on := factsSoFar(proto, body); on != c.on || got != c.want {
				t.Errorf("%s: %s: read on %t: %+v, want %+v", proto, c.name, on, got, c.want)
			}
		}
	}
}

// What is known ends with the model's words, and is read on from the
// user's: anything else is read whole.
func TestFactsKnownEndWithTheModel(t *testing.T) {
	asked, replied := `{"role":"user","content":"a"}`, `{"role":"assistant","content":"b"}`
	for proto := range factsHeads {
		talk, els := factsTalkIn(t, proto, asked, replied, asked, replied)
		read := func(n int) *factsRead {
			at, ok := offsetIn(talk.list, els[n-1])
			if !ok {
				t.Fatalf("%s: message %d is not of the list", proto, n)
			}
			return talk.readOn(nil, els[:n], at+len(els[n-1]))
		}
		if got := read(2); got.whole || got.turn != 1 {
			t.Errorf("%s: after the model's words: %+v", proto, got)
		}
		if got := read(3); !got.whole {
			t.Errorf("%s: after the user's words: %+v, not read whole", proto, got)
		}
		if got, ok := talk.last(read(2), els[2]); !ok || got.turn != 2 {
			t.Errorf("%s: read on from the user's words %t: %+v", proto, ok, got)
		}
		if got, ok := talk.last(read(2), els[3]); ok {
			t.Errorf("%s: read on where nobody asks: %+v", proto, got)
		}
	}
}

// The folder known is a copy: it holds none of the conversation.
func TestFactsKnownHoldNoConversation(t *testing.T) {
	factsPast.forget()
	defer factsPast.forget()
	long := strings.Repeat("some words ", 100_000)
	held := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	was := held()
	for i := range prefixMost {
		els := []string{fmt.Sprintf(`{"role":"user","content":"<cwd>/Users/kim/app%d</cwd> %s"}`, i, long)}
		for range 6 {
			els = append(els, `{"role":"assistant","content":"b"}`, `{"role":"user","content":"a"}`)
		}
		body := (&factsGrown{els: els}).body(`{"model":"m","messages":@}`)
		if got, ok := factsSoFar(provider.Chat, body); !ok || got.dir != fmt.Sprint("/Users/kim/app", i) {
			t.Fatalf("read on %t: %+v", ok, got)
		}
	}
	if known, whole := factsKept(); known != prefixMost || whole != 0 {
		t.Fatalf("%d known, %d to be read whole", known, whole)
	}
	if now := held(); now > was+uint64(prefixMost*len(long)/4) {
		t.Errorf("%d conversations known hold %d KB", prefixMost, (now-was)>>10)
	}
}

// Nothing is known of any conversation once magpie rests.
func TestFactsForgottenAtRest(t *testing.T) {
	factsPast.forget()
	defer factsPast.forget()
	g, head := plainFacts(provider.Chat, 4, 300)
	readFacts(provider.Chat, g.body(head))
	if known, _ := factsKept(); known != 1 {
		t.Fatalf("%d known", known)
	}
	s := &Server{}
	s.idle.rest = time.Nanosecond
	kept := -1
	s.idle.release = func() { kept, _ = factsKept() }
	s.releaseIfResting()
	if kept != 0 {
		t.Errorf("%d still known as the memory was handed back", kept)
	}
}
