package gateway

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// grownTalk is a conversation that grows, as raw messages with what is
// written between them, so that what was sent once is sent again byte for
// byte.
type grownTalk struct {
	r    *rand.Rand
	els  []string // each with what comes before it
	kind []string
}

func newGrownTalk(seed uint64, n int) *grownTalk {
	g := &grownTalk{r: rand.New(rand.NewPCG(seed, 11))}
	members := []string{
		`"type":"thinking"`, `"type" : "text"`, `"type":"tool_use"`, "\"type\":\n\"tool_result\"", `"name":""`, `"name": null`, `"name":"x"`,
		`"text":"a \"type\": \"thinking\" b"`, `"text":"\u005f\u4e2d"`, `"text":"工具 \\"`, `"n":[1,2.5e3,[],{}]`, `"b":true`, `"signature":"` + strings.Repeat("Ab3/", 40) + `"`,
		`"data":"iVBORw0KGgo` + strings.Repeat("QUJD", 60) + `"`, `"odd":"` + strings.Repeat("Q", 101) + `"`, `"url":"data:image/png;base64,` + strings.Repeat("QUJD", 40) + `"`,
	}
	// few kinds a conversation, so that most needles are absent from it
	g.r.Shuffle(len(members), func(i, j int) { members[i], members[j] = members[j], members[i] })
	g.kind = members[:2+g.r.IntN(6)]
	g.more(n)
	return g
}

func (g *grownTalk) message() string {
	var s strings.Builder
	s.WriteString([]string{"{", "{ ", "{\n"}[g.r.IntN(3)])
	for i := range 1 + g.r.IntN(5) {
		if i > 0 {
			s.WriteString([]string{",", " , "}[g.r.IntN(2)])
		}
		s.WriteString(g.kind[g.r.IntN(len(g.kind))])
	}
	fmt.Fprintf(&s, `,"said":"%s"}`, strings.Repeat("the quick brown fox ", g.r.IntN(120)))
	if g.r.IntN(12) == 0 {
		return []string{"12", `"loose"`, "null", "[]"}[g.r.IntN(4)]
	}
	return s.String()
}

func (g *grownTalk) more(n int) {
	for range n {
		gap := []string{"", " ", "\n\t"}[g.r.IntN(3)]
		if len(g.els) > 0 {
			gap = []string{",", ", ", "\n,\n"}[g.r.IntN(3)]
		}
		g.els = append(g.els, gap+g.message())
	}
}

// body is a request with the first n messages, and where they start in it.
func (g *grownTalk) body(n int) (b []byte, list int) {
	head := []string{"{", ` { "model":"m",`, `{"stream":true,"system":"type \"text\"","tools":[{"name":"Read"}],`, `{"system":[{"type":"text"}],`}[g.r.IntN(4)]
	key := []string{`"messages"`, `"input"`, `"contents"`}[g.r.IntN(3)]
	head += key + []string{":", " : "}[g.r.IntN(2)]
	tail := []string{"}", " }\n", `,"model":"m"}`, `,"tools":[{"type":"thinking","name":""}],"x":"\u00e9"}`, `,"input":[{"type":"text"}]}`}[g.r.IntN(5)]
	b = append([]byte(head+"["), strings.Join(g.els[:n], "")...)
	return slices.Clip(append(append(b, "]"...), tail...)), len(head)
}

// topIsRead fails when what is known of data's top level, held, isn't
// what a reading of the whole says.
func topIsRead(t *testing.T, what string, data []byte) heldLong {
	t.Helper()
	e, held := heldLongOf(data)
	if !held {
		t.Fatalf("%s: not held", what)
	}
	if want := jsonCheck(data); e.valid != want {
		t.Fatalf("%s: valid %v, want %v", what, e.valid, want)
	}
	var want []memberSpan
	if raw := trimJSON(data); e.valid && raw[0] == '{' {
		want = []memberSpan{}
		eachMemberAt(raw, func(k0, k1, v0, v1 int) bool {
			want = append(want, memberSpan{k0, k1, v0, v1})
			return true
		})
	}
	if !slices.Equal(e.members, want) || (e.members == nil) != (want == nil) {
		t.Fatalf("%s: members %v, want %v", what, e.members, want)
	}
	return e
}

func bodiesKept() int {
	bodyPasts.mu.Lock()
	defer bodyPasts.mu.Unlock()
	return len(bodyPasts.kept)
}

// A body whose conversation goes on from an earlier one's answers every
// question as a reading of the whole does: it, a part of it, and a changed
// copy of it, wherever the change is.
func TestGrownBodyAnswersAsASearch(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	known, went := 0, 0
	for seed := range uint64(16) {
		bodyPasts.forget()
		g := newGrownTalk(seed, 25+int(seed%20))
		r := g.r
		for n := len(g.els); len(g.els) < 80; n = len(g.els) {
			b, list := g.body(n)
			if len(b) < validMemoMin {
				g.more(5)
				continue
			}
			what := fmt.Sprintf("seed %d, %d messages", seed, n)
			off := holdBodyScoped(b, nil)
			e := topIsRead(t, what, b)
			needles := seenNeedles(r, b)
			ends := []int{list, len(b) - 1}
			if e.past != nil {
				if e.list != list {
					t.Fatalf("%s: the messages are at %d, not %d", what, list, e.list)
				}
				known++
				ends = append(ends, list+e.past.n, list+e.past.wasN)
			}
			for _, at := range ends { // what lies over each end of a part
				for range 6 {
					i := max(0, at-r.IntN(12))
					needles = append(needles, string(b[i:min(len(b), i+2+r.IntN(20))]))
				}
			}
			needles = slices.DeleteFunc(needles, func(s string) bool { return len(s) < 2 })
			seenAnswers(t, what, b, needles)
			r.Shuffle(len(needles), func(i, j int) { needles[i], needles[j] = needles[j], needles[i] })
			needles = needles[:min(len(needles), 60)]
			seenAnswers(t, what+", from the messages", b[list:], needles)
			for range 2 {
				from := r.IntN(list + 2)
				seenAnswers(t, what+", a part", b[from:len(b)-r.IntN(len(b)/3)], needles)
			}

			at := ends[r.IntN(len(ends))] + r.IntN(9) - 4
			if at = min(max(at, 0), len(b)); r.IntN(3) == 0 {
				at = r.IntN(len(b) + 1)
			}
			old, now := min(r.IntN(12), len(b)-at), seenWords(r)[r.IntN(20)]
			out := slices.Concat(b[:at], []byte(now), b[at+old:])
			seen := seenAfter(b, out, bodyEdit{at, old, len(now)})
			if seen.past != nil {
				went++
			}
			offOut := holdBodyScoped(out, &heldLong{n: len(out), seen: seen})
			seenAnswers(t, fmt.Sprintf("%s, %d bytes at %d now %q", what, old, at, now), out, needles)
			offOut()
			off()

			if r.IntN(6) == 0 { // the user went back and said something else
				g.els = g.els[:n-r.IntN(20)]
				g.more(1)
			}
			g.more(1 + r.IntN(9))
		}
	}
	if known < 80 || went < 40 {
		t.Errorf("something was known of %d conversations, and of %d changed", known, went)
	}
}

// What was added to a conversation is still checked: a body that isn't
// JSON is never said to be, whatever is known of its first part.
func TestGrownBodyThatIsNotJSON(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	marks := []string{`"`, "}", "]", ",", ":", "{", "[", "x", " ", `\`, "\x01", "},{", "]]"}
	known, bad := 0, 0
	read := func(what string, b []byte) {
		if b = slices.Clip(b); len(b) < validMemoMin {
			return
		}
		off := holdBodyScoped(b, nil)
		defer off()
		if e := topIsRead(t, what, b); !e.valid {
			bad++
		} else if e.past != nil {
			known++
		}
	}
	// each place around the conversation
	bodyPasts.forget()
	g := newGrownTalk(1, 60)
	for range 6 {
		b, list := g.body(60)
		read("whole", slices.Clone(b))
		for at := range len(b) + 1 {
			if at > list+1 && at < len(b)-60 {
				continue
			}
			for _, m := range marks {
				read(fmt.Sprintf("%q put in at %d", m, at), slices.Insert(slices.Clone(b), at, []byte(m)...))
			}
			if at < len(b) {
				read(fmt.Sprintf("without the byte at %d", at), slices.Delete(slices.Clone(b), at, at+1))
				read(fmt.Sprintf("cut off at %d", at), slices.Clone(b[:at]))
			}
		}
	}
	read("no member", []byte("{"+strings.Repeat(" ", validMemoMin)+"}"))
	// a conversation of no messages, beside something long
	for _, none := range []string{"[]", "[ ]", "[,]", "[", "[}", "[]]"} {
		read("a list "+none, []byte(`{"messages":`+none+`,"tools":[`+strings.Repeat(`{"name":"Read"},`, 3000)+`{}]}`))
	}
	// what is between two messages, one of those known and one that is new
	for _, n := range []int{20, 59} {
		bodyPasts.forget()
		g := newGrownTalk(2, 60)
		b, list := g.body(45)
		off := holdBodyScoped(b, nil)
		topIsRead(t, "whole", b)
		off()
		b, list = g.body(60)
		at := list + 1 + len(strings.Join(g.els[:n], ""))
		at += strings.IndexByte(g.els[n], ',')
		read("whole", slices.Clone(b))
		for _, m := range append(marks, ";", ", ,", "") {
			read(fmt.Sprintf("%q for the comma before %d", m, n), slices.Replace(slices.Clone(b), at, at+1, []byte(m)...))
		}
	}
	// and within it
	for seed := range uint64(25) {
		bodyPasts.forget()
		g := newGrownTalk(seed, 60)
		b, _ := g.body(45)
		off := holdBodyScoped(b, nil)
		topIsRead(t, "whole", b)
		off()
		for i := range 60 {
			b, list := g.body(46 + g.r.IntN(15))
			from := list
			if len(b)-list > 6000 && i%4 != 0 { // most of them where it is new
				from = len(b) - 6000
			}
			at := from + g.r.IntN(len(b)-from)
			switch now := marks[g.r.IntN(len(marks))]; i % 5 {
			case 0:
				b = b[:at] // cut off
			case 1:
				b = slices.Delete(b, at, at+1)
			case 2:
				b = slices.Insert(b, at, []byte(now)...)
			case 3:
				b = slices.Replace(b, at, at+1, []byte(now)...)
			}
			read(fmt.Sprintf("seed %d, change %d", seed, i), b)
		}
	}
	if known < 200 || bad < 200 {
		t.Errorf("%d bodies were JSON with something known of them, %d weren't JSON", known, bad)
	}
}

// Messages nested as deep as encoding/json reads, and one deeper.
func TestGrownBodyNestedTooDeep(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	for _, extra := range []int{0, 1} {
		bodyPasts.forget()
		g := newGrownTalk(3, 60)
		n := jsonMaxDepth - 3 + extra // the body, the list and the message
		g.els[40] = `,{"deep":` + strings.Repeat("[", n) + strings.Repeat("]", n) + "}"
		for _, count := range []int{41, 50, 60} {
			b, _ := g.body(count)
			off := holdBodyScoped(b, nil)
			if e := topIsRead(t, fmt.Sprint(count, " messages, ", extra, " too deep"), b); e.valid != (extra == 0) {
				t.Errorf("%d messages, %d too deep: valid %v", count, extra, e.valid)
			}
			off()
		}
		// and beside the conversation, where one bracket more fits
		b, list := g.body(40)
		b = slices.Clip(append([]byte(`{"metadata":`+strings.Repeat("[", n+2)+strings.Repeat("]", n+2)+`,"messages":`), b[list:]...))
		off := holdBodyScoped(b, nil)
		if e := topIsRead(t, fmt.Sprint("a member ", extra, " too deep"), b); e.valid != (extra == 0) {
			t.Errorf("a member %d too deep: valid %v", extra, e.valid)
		}
		off()
	}
}

// What is known of a conversation's first part is not read again, by any
// of what is asked of a body: here it is known wrongly, and believed.
func TestKnownPartIsNotReadAgain(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	first := `[{"said":nonsense,"x":"` + strings.Repeat("a ", prefixMin/2) + `"}`
	past := &bodyPast{n: len(first), escapes: true, at: map[string]int{`"said"`: 9, "\"x\"\x00\"one\"": 3, "needle no quotes": 11}}
	past.words.add([]byte(first), 0, len(first))
	bodyPasts.keep(prefixKeyOf(0, []byte(first)), prefixKey{}, past)

	// the tools are a long list too, and no conversation
	tools := strings.Repeat(`,{"name":"read"}`, prefixMin/8)[1:]
	b := []byte(`{"messages":` + first + `,{"say":"and","one":1}],"tools":[` + tools + `]}`)
	list := bytes.Index(b, []byte(first))
	off := holdBodyScoped(b, nil)
	defer off()
	e, held := heldLongOf(b)
	if !held || !e.valid || len(e.members) != 2 {
		t.Fatalf("held %v, valid %v, %d members: the first part was read again", held, e.valid, len(e.members))
	}
	if e.past != past {
		t.Fatal("what is known of the first part wasn't found")
	}
	if at := bodyIndex(b, `"said"`); at != list+9 {
		t.Errorf(`"said" is at %d: looked for in the first part again`, at)
	}
	if at := bodyIndex(b, "needle no quotes"); at != list+11 {
		t.Errorf("a needle of no quotes is at %d: looked for in the first part again", at)
	}
	if !bodyHasValue(b, `"x"`, `"one"`) {
		t.Error("a member was looked for in the first part again")
	}
	if !mayEscapeASCII(b) {
		t.Error("an escape was looked for in the first part again")
	}
	if c := cursorIn(b, `"said"`); c.at != list+9 {
		t.Errorf("a cursor starts at %d: looked for in the first part again", c.at)
	}
}

// What is asked of the next request is known of all that this one was
// asked about, and only of that: one request's ids don't pile up.
func TestKnownPartGoesOn(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	g := newGrownTalk(5, 60)
	ask := func(n int, sep string) *bodyPast {
		b, _ := g.body(n)
		off := holdBodyScoped(b, nil)
		defer off()
		if got, want := bodyIndex(b, sep), bytes.Index(b, []byte(sep)); got != want {
			t.Fatalf("%d messages: %q is at %d, not %d", n, sep, want, got)
		}
		e, _ := heldLongOf(b)
		if e.past == nil {
			t.Fatalf("nothing is known of %d messages", n)
		}
		return e.past
	}
	p1 := ask(40, "missing in all")
	if at, ok := p1.at["missing in all"]; !ok || at != -1 {
		t.Fatalf("it is at %d, asked %v", at, ok)
	}
	if ask(42, "missing in all") != p1 {
		t.Error("two messages more were taken into what is kept")
	}
	p2 := ask(50, "missing as well")
	if at, ok := p2.was["missing in all"]; p2 == p1 || !ok || at != -1 || p2.wasN != p1.n {
		t.Fatalf("what the shorter part was asked about didn't come along (%d, %v)", at, ok)
	}
	p1.first("asked later", 0, func(int) int { return -1 })
	if _, ok := p2.was["asked later"]; ok {
		t.Error("what the shorter part is asked now got into what the longer one took from it")
	}
	p3 := ask(60, "missing as well")
	if _, ok := p3.was["missing in all"]; p3 == p2 || ok || len(p3.was) != 1 {
		t.Errorf("%d answers came along of what was asked once, two parts ago", len(p3.was))
	}
	last := g.els[59]
	g.els[59] = `,{"only in the last":1}`
	if ask(60, `"only in the last"`) != p3 {
		t.Error("a changed last message made another part")
	}
	if _, ok := p3.at[`"only in the last"`]; ok {
		t.Error("a word that isn't in the part's table was searched for in it")
	}
	g.els[59] = last
	b, _ := g.body(60)
	off := holdBodyScoped(b, nil)
	defer off()
	for i := range 3 * seenMost {
		bodyIndex(b, fmt.Sprint("id ", i))
	}
	if len(p3.at) > seenMost {
		t.Errorf("%d answers are kept, over %d", len(p3.at), seenMost)
	}
}

// An edit before the conversation, as of the model or the system prompt,
// or after its known part, leaves that known.
func TestEditKeepsWhatIsKnown(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	g := newGrownTalk(7, 50)
	b, list := g.body(50)
	off := holdBodyScoped(b, nil)
	defer off()
	e, _ := heldLongOf(b)
	if e.past == nil {
		t.Fatal("nothing is known")
	}
	end := list + e.past.n
	for _, c := range []struct {
		at, old int
		now     string
		keeps   bool
	}{
		{1, 0, `"a":1,`, true}, {list, 0, " ", true}, {list - 1, 1, ": ", true}, {end, 0, " ", true}, {end, 1, "", true},
		{list, 1, "[ ", false}, {list + 1, 0, " ", false}, {list - 1, 2, ":[ ", false}, {end - 1, 1, "}", false}, {list + e.past.n/2, 0, " ", false},
	} {
		out := slices.Concat(b[:c.at], []byte(c.now), b[c.at+c.old:])
		seen := seenAfter(b, out, bodyEdit{c.at, c.old, len(c.now)})
		if (seen.past != nil) != c.keeps {
			t.Errorf("%d bytes at %d now %q: known %v, want %v", c.old, c.at, c.now, seen.past != nil, c.keeps)
		}
		if seen.past != nil && !bytes.Equal(out[seen.list:seen.list+e.past.n], b[list:end]) {
			t.Errorf("%d bytes at %d now %q: the messages aren't at %d", c.old, c.at, c.now, seen.list)
		}
	}
}

// What a shorter part was asked is answered from there: a needle that was in
// it is where it was, and one that wasn't is looked for in what came after.
func TestKnownPartIsAskedOnce(t *testing.T) {
	p := &bodyPast{n: 200, wasN: 100, was: map[string]int{"there": 7, "gone": -1}}
	from := -1
	find := func(at int) int {
		from = at
		return 150
	}
	for _, c := range []struct {
		name     string
		at, from int
	}{{"there", 7, -1}, {"gone", 150, 97}, {"new", 150, 0}} {
		from = -1
		name := []byte(c.name)
		if at := p.first(bytesStr(name), 3, find); at != c.at || from != c.from {
			t.Errorf("%s: at %d, looked for from %d; want %d and %d", c.name, at, from, c.at, c.from)
		}
		clear(name) // the caller's bytes are another request's next
		from = -1
		if at := p.first(c.name, 3, find); at != c.at || from != -1 {
			t.Errorf("%s again: at %d, looked for from %d; want %d and no look", c.name, at, from, c.at)
		}
	}
}

// What is kept of a body stays when its request has ended, so a request's
// own words can't make it large.
func TestKnownPartIsBounded(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	b, _ := newGrownTalk(5, 60).body(60)
	off := holdBodyScoped(b, nil)
	defer off()
	e, _ := heldLongOf(b)
	if e.past == nil {
		t.Fatal("nothing is known of the conversation")
	}
	long := strings.Repeat("needle ", pastName)
	for i := range 2 * seenMost {
		bodyIndex(b, fmt.Sprint("needle ", i))
		bodyIndex(b, fmt.Sprint(long, i))
		bodyHasValue(b, `"type"`, long+strconv.Itoa(i))
	}
	size := 0
	for name := range e.past.at {
		size += len(name)
	}
	if n := len(e.past.at); n < 10 || n > seenMost || size > n*pastName {
		t.Errorf("%d names of %d bytes are kept", n, size)
	}
}

// A word written with a \u escape is seen wherever in the body the escape is:
// in what is known, in what was taken into it later, or around it.
func TestKnownPartEscapes(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	for at := range 61 { // the last one before the messages
		bodyPasts.forget()
		g := newGrownTalk(5, 60)
		for i, el := range g.els {
			g.els[i] = strings.ReplaceAll(el, `\u00`, `\u4e`)
		}
		const escaped = `{"\u0074ype":"text",`
		if at < 60 {
			g.els[at] = strings.Replace(g.els[at], "{", escaped, 1)
		}
		for _, n := range []int{40, 50, 60} {
			b, list := g.body(n)
			if at == 60 {
				b = bytes.Replace(b, []byte("{"), []byte(escaped), 1)
				list += len(escaped) - 1
			}
			off := holdBodyScoped(b, nil)
			e, _ := heldLongOf(b)
			if e.past == nil {
				t.Fatalf("nothing is known of %d messages", n)
			}
			end := list + e.past.n
			for _, part := range [][]byte{b, b[list:], b[:end], b[list:end]} {
				if got, want := mayEscapeASCII(part), bytes.Contains(part, []byte(`\u00`)); got != want {
					t.Fatalf("the escape in message %d of %d, %d bytes: %v", at, n, len(part), got)
				}
			}
			off()
		}
	}
}

// Requests of one conversation at once, at different lengths, are each
// answered as alone.
func TestGrownBodyAtOnce(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	bodyPasts.forget()
	g := newGrownTalk(9, 110)
	var bodies [][]byte
	for n := 50; n <= 110; n += 4 {
		b, _ := g.body(n)
		bodies = append(bodies, b)
	}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			for k := range bodies {
				b := bytes.Clone(bodies[(k*(i+1))%len(bodies)])
				off := holdBodyScoped(b, nil)
				if e, held := heldLongOf(b); !held || !e.valid {
					t.Errorf("%d bytes: held %v, valid %v", len(b), held, e.valid)
				}
				for _, sep := range []string{`"type"`, `"said"`, `thinking"`, "missing", `"n"`, "工具"} {
					if got, want := bodyIndex(b, sep), bytes.Index(b, []byte(sep)); got != want {
						t.Errorf("%q is at %d, not %d", sep, want, got)
					}
				}
				if got, want := mayEscapeASCII(b), escapesASCII(b); got != want {
					t.Errorf("escapes: %v, want %v", got, want)
				}
				off()
			}
		})
	}
	wg.Wait()
}

// A gateway at rest keeps nothing of the conversations it served.
func TestRestingGatewayForgetsBodies(t *testing.T) {
	t.Cleanup(bodyPasts.forget)
	b, _ := newGrownTalk(1, 60).body(60)
	off := holdBodyScoped(b, nil)
	heldLongOf(b)
	off()
	if bodiesKept() == 0 {
		t.Fatal("nothing was kept of a long conversation")
	}
	s := &Server{}
	s.idle.rest = time.Nanosecond
	kept := -1
	s.idle.release = func() { kept = bodiesKept() }
	s.releaseIfResting()
	if kept != 0 {
		t.Errorf("%d conversations were still kept as the memory was handed back", kept)
	}
}
