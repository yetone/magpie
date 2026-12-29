package gateway

import (
	"bytes"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/shelf"
)

// An assistant message in a Responses reply says its phase, as OpenAI's
// own models' do: "commentary" for what the model said on the way (before
// a call), "final_answer" for the answer that ends the turn. Codex folds a
// finished turn's commentary and calls under "Worked for …" and leaves the
// final answer out, and reads a message with no phase as an answer, so a
// model magpie translates had every progress line left unfolded (#2437).
//
// A message's phase is known only from what comes after it: a call, a
// search or another message makes it commentary; the reply ending with
// nothing but reasoning after it makes it the final answer. A reply cut
// short (incomplete, failed, cut mid-stream) guesses no final answer, and
// a phase the upstream wrote is kept.

const (
	phaseCommentary = "commentary"
	phaseFinal      = "final_answer"
)

// heldMost is how many events may wait behind a message whose phase isn't
// known yet; past it, or past eventMost bytes of them, they go on, and the
// message without a phase.
const heldMost = 512

// unphased reports whether an output item is an assistant message with no
// phase of its own.
func unphased(it map[string]any) bool {
	if it == nil || it["type"] != "message" {
		return false
	}
	if r, ok := it["role"]; ok && r != "assistant" {
		return false
	}
	p, _ := it["phase"].(string)
	return p == ""
}

// anyUnphased reports whether a reply's output has an item unphased
// would give a phase, read in place: a reply whose messages all have one
// (OpenAI's own) goes as it came without being decoded whole.
func anyUnphased(output gjson.Result) bool {
	if !output.IsArray() {
		return false
	}
	found := false
	output.ForEach(func(_, it gjson.Result) bool {
		typ, role, phase := it.Get("type"), it.Get("role"), it.Get("phase")
		if typ.Type != gjson.String || typ.Str != "message" {
			return true
		}
		if role.Exists() && (role.Type != gjson.String || role.Str != "assistant") {
			return true
		}
		found = phase.Type != gjson.String || phase.Str == ""
		return !found
	})
	return found
}

// phaseOutput gives each assistant message in a reply's output its phase,
// and reports whether it gave any. done is whether the reply ended
// completed: only then is the last message the final answer.
func phaseOutput(output []any, done bool) bool {
	last := -1 // the last item that isn't reasoning
	for i, it := range output {
		if m, _ := it.(map[string]any); m != nil && m["type"] != "reasoning" {
			last = i
		}
	}
	changed := false
	for i, it := range output {
		m, _ := it.(map[string]any)
		if !unphased(m) {
			continue
		}
		switch {
		case i < last:
			m["phase"] = phaseCommentary
		case i == last && done:
			m["phase"] = phaseFinal
		default:
			continue
		}
		changed = true
	}
	return changed
}

// phaseTidy gives, in a relayed Responses reply, its assistant messages a
// phase where the upstream wrote none, and their output_text parts the
// annotations list an upstream left out (output_text_shape.go). In a stream a message's
// output_item.done waits, with what comes after it, until the next item
// that isn't reasoning (commentary) or the reply's end (final answer); a
// reply that isn't a stream is held whole and gone through at the end.
// An item can be added before the message before it is done (Grok adds a
// call while its message still streams, and ends the call first), so a
// message is commentary at once when an item after it was added already.
type phaseTidy struct {
	sse  bool
	buf  stageBuf // a stream's part of an event, or a whole reply
	held [][]byte // events waiting on the first's message's phase
	// heldAt is where the held message is in the reply
	heldAt place
	// heldSize is the bytes of held
	heldSize int
	// added is every item added so far that isn't reasoning
	added  addedItems
	places *relayPlaces
}

// place is where an output item is in a reply: its output_index (-1
// when its event gave none) and its id.
type place struct {
	index int64
	id    string
}

func placeOf(data []byte) place {
	at := place{index: -1, id: topGet(data, "item").Get("id").String()}
	if i := topGet(data, "output_index"); i.Type == gjson.Number {
		at.index = i.Int()
	}
	return at
}

// addedItems is what is asked of a reply's items in the order they were
// added, answered without going through them: a reply may have a hundred
// thousand, and each message done asks.
type addedItems struct {
	n int
	// first is the place in the order each id was first added at
	first map[string]int
	// top is the item furthest on by output_index, and next the furthest of
	// those with another id than it has
	top, next place
	// newest is the last of first, and bare the last of it among the items
	// whose event gave no output_index
	newest, bare int
}

// add is at, added after all the others.
func (a *addedItems) add(at place) {
	if a.first == nil {
		a.first = map[string]int{}
		a.top.index, a.next.index, a.newest, a.bare = -1, -1, -1, -1
	}
	if at.id != "" {
		n, had := a.first[at.id]
		if !had {
			// a copy of its own: the event's would keep the event
			n, at.id = a.n, strings.Clone(at.id)
			a.first[at.id], a.newest = n, n
		}
		if at.index < 0 {
			a.bare = max(a.bare, n)
		}
	}
	a.n++
	switch {
	case at.index < 0:
	case a.top.index < 0 || at.id == a.top.id:
		a.top = place{index: max(a.top.index, at.index), id: strings.Clone(at.id)}
	case at.index > a.top.index:
		a.top, a.next = place{index: at.index, id: strings.Clone(at.id)}, a.top
	case at.index > a.next.index:
		a.next = place{index: at.index, id: strings.Clone(at.id)}
	}
}

// before reports whether the item at x comes before the item at y in the
// reply: by output_index where both have one, else by which was added
// first. ok is false when neither says.
func (a *addedItems) before(x, y place) (yes, ok bool) {
	if x.index >= 0 && y.index >= 0 {
		return x.index < y.index, true
	}
	xn, had := a.first[x.id]
	yn, has := a.first[y.id]
	return xn < yn, had && has
}

// after reports whether an item that isn't reasoning, after the message at
// msg in the reply, was added already: the message is then commentary,
// whatever comes after its done.
func (a *addedItems) after(msg place) bool {
	if a.n == 0 {
		return false
	}
	at, had := a.first[msg.id]
	if msg.index < 0 {
		return had && at < a.newest
	}
	far := a.top
	if msg.id != "" && far.id == msg.id {
		far = a.next
	}
	return msg.index < far.index || had && at < a.bare
}

func (t *phaseTidy) write(b []byte) []byte {
	t.buf.add(b)
	if !t.sse {
		return nil
	}
	return tidyEvents(&t.buf, t.event)
}

// stageBuf is what a stage of a relayed reply holds: the part of an
// event or line that hasn't ended. What a stage gives on unchanged is a
// view of these bytes, capped, so each event is not copied out only to be
// copied again by the stage after it (each copies what it holds into its
// own, as passthrough's write does into its pending). A view stays as it
// was through the stage's next write: what is left over then moves with
// the new bytes into a second array, and the first is written again only
// at the write after.
type stageBuf struct {
	b     []byte
	gone  int    // b's first gone bytes went on, as a view
	seen  int    // how many of the bytes after them no event ends in (tidyEvents)
	spare []byte // the array views were given from before b's
	// b's and spare's arrays when take gave what was held, for free
	taken, takenSpare []byte
	set               *stageSet // a finished stage's arrays, for this one's
}

// stageSet is the arrays one finished stage held, largest first, for the
// next reply's stage to take together.
type stageSet struct {
	a [4][]byte
}

// stageSets are the sets finished replies' stages held, for the next
// reply's: each stage grew two arrays afresh for every reply, doubling to
// the size of a read (~110 KB a stage, BenchmarkScratchLongStream). Not a
// sync.Pool: what one P put first sits in that P's private slot, where a
// reply's goroutine moved to another P never finds it, and half of long
// replies grew ~82 KB again (#10159). As a sync.Pool's, what isn't taken
// again goes at the second collection after it was given back: no reply's
// arrays are held for good.
var stageSets struct {
	mu        sync.Mutex
	sets, old []*stageSet // given back since the last collection, and before it
	armed     bool        // a collection's end is watched
}

// stageSetsMost is the most sets held: some ten long replies at once.
const stageSetsMost = 32

func takeStageSet() *stageSet {
	l := &stageSets
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, from := range [...]*[]*stageSet{&l.sets, &l.old} {
		if n := len(*from); n > 0 {
			set := (*from)[n-1]
			(*from)[n-1] = nil
			*from = (*from)[:n-1]
			return set
		}
	}
	return nil
}

func keepStageSet(set *stageSet) {
	l := &stageSets
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.sets) >= stageSetsMost {
		return
	}
	for len(l.sets)+len(l.old) >= stageSetsMost && len(l.old) > 0 {
		n := len(l.old) - 1
		l.old[n] = nil
		l.old = l.old[:n]
	}
	l.sets = append(l.sets, set)
	if !l.armed {
		l.armed = true
		afterStageGC()
	}
}

// afterStageGC ages the sets at the end of the next collection: those
// given back before it go, those given back since are old.
func afterStageGC() {
	type tick struct{ _ *byte } // a pointer keeps it off the tiny allocator
	runtime.SetFinalizer(&tick{}, func(*tick) {
		l := &stageSets
		l.mu.Lock()
		defer l.mu.Unlock()
		clear(l.old)
		l.old, l.sets = l.sets, l.old[:0]
		if l.armed = len(l.old) > 0; l.armed {
			afterStageGC()
		}
	})
}

// stageArrayMost is the largest array kept for another reply: a stage
// holding a reply asked whole grows to that reply's size. stageArrayLeast
// is the smallest: a short reply's array would only grow again in a long
// one's stage, the long one's own array never kept.
const (
	stageArrayLeast = 16 << 10
	stageArrayMost  = 256 << 10
)

// stageStart is what a stage with no array left to take starts in: room
// for the few events a short reply's stage holds at once, which each of
// them grew afresh from nothing, a doubling at a time. They are kept apart
// from the sets, so none is in a long reply's way.
const stageStart = 4 << 10

var stageStarts = shelf.Of[[stageStart]byte]{New: func() *[stageStart]byte { return new([stageStart]byte) }}

// array is the largest array left in the stage's set, the set taken from
// the pool when the stage first needs one; when none is left a start, if
// the n bytes to be held fit in one, else nil.
func (s *stageBuf) array(n int) []byte {
	if s.set == nil {
		s.set = takeStageSet()
	}
	if s.set != nil {
		for i, a := range s.set.a {
			if a != nil {
				s.set.a[i] = nil
				return a
			}
		}
	}
	if n > stageStart {
		return nil
	}
	return stageStarts.Get()[:0]
}

// add puts p after what is held, and is what is held.
func (s *stageBuf) add(p []byte) []byte {
	if s.gone > 0 {
		if s.spare == nil {
			s.spare = s.array(len(s.b) - s.gone + len(p))
		}
		next := append(append(s.spare[:0], s.b[s.gone:]...), p...)
		s.spare, s.b, s.gone = s.b[:0], next, 0
		return s.b
	}
	if s.b == nil {
		s.b = s.array(len(p))
	}
	s.b = append(s.b, p...)
	return s.b
}

// give is the first n bytes of what is held, gone on.
func (s *stageBuf) give(n int) []byte {
	v := s.b[s.gone : s.gone+n : s.gone+n]
	s.gone += n
	s.seen = max(0, s.seen-n)
	return v
}

// take is what is held, the stage done with it. Its arrays stay the
// stage's until free, for what take gives, and what was given before it,
// is read after.
func (s *stageBuf) take() []byte {
	b := s.b[s.gone:]
	if s.taken == nil && s.takenSpare == nil {
		s.taken, s.takenSpare = s.b, s.spare
	}
	s.b, s.spare, s.gone, s.seen = nil, nil, 0, 0
	return b
}

// free gives the stage's arrays to the next reply's stage, as one set,
// once nothing it gave on is read again: the reply is over and its writes
// copied out.
func (s *stageBuf) free() {
	set := s.set
	var keep [4][]byte
	n := 0
	for _, a := range [...][]byte{s.b, s.spare, s.taken, s.takenSpare} {
		if c := cap(a); c >= stageArrayLeast && c <= stageArrayMost {
			keep[n] = a[:0]
			n++
		} else if c == stageStart {
			stageStarts.Put((*[stageStart]byte)(a[:stageStart]))
		}
	}
	if set != nil {
		// arrays the stage didn't take are still the set's, and kept
		for _, a := range set.a {
			if a != nil && n < len(keep) {
				keep[n] = a
				n++
			}
		}
	}
	*s = stageBuf{}
	if n == 0 {
		return // the set, if any, goes: a stage would take it for nothing
	}
	slices.SortFunc(keep[:n], func(x, y []byte) int { return cap(y) - cap(x) })
	if set == nil {
		set = new(stageSet)
	}
	set.a = keep
	keepStageSet(set)
}

// tidyEvents is each whole event held through event, the events gone from
// what is held. Events event gives back as they came go on as a view of
// the held bytes; from the first it changes or holds back, what goes on is
// built anew. What is left is looked through once, not again from its start
// at every write: an event of 24 MB, a picture in its data, comes in some
// 750 reads, and was 9 GB of looking for its end in each stage.
func tidyEvents(s *stageBuf, event func(ev []byte) []byte) (out []byte) {
	held := s.b[s.gone:]
	at, seen := 0, s.seen
	var built []byte
	for {
		n := eventEndFrom(held[at:], seen)
		if n < 0 {
			break
		}
		seen = 0
		ev := held[at : at+n : at+n]
		r := event(ev)
		if built == nil && sameBytes(r, ev) {
			at += n
			continue
		}
		if built == nil {
			built = append(make([]byte, 0, len(held)), held[:at]...)
		}
		built = append(built, r...)
		at += n
	}
	v := s.give(at)
	s.seen = eventUnended(held[at:])
	if built != nil {
		return built
	}
	if at == 0 {
		return nil
	}
	return v
}

// lineEnded is where held's last newline is, or -1. Only its last n bytes
// are looked through, what this write added: a stage that sends on whole
// lines holds none before them.
func lineEnded(held []byte, n int) int {
	from := max(0, len(held)-n)
	if i := bytes.LastIndexByte(held[from:], '\n'); i >= 0 {
		return from + i
	}
	return -1
}

// lineEdits is a stage's lines with some of their data written anew: nil
// until a line changes, then the lines before it and every one after.
type lineEdits struct{ b []byte }

// same is line, gone on as it came.
func (e *lineEdits) same(line []byte) {
	if e.b != nil {
		e.b = append(e.b, line...)
	}
}

// data is the line at at in lines, its data now nb, ending in end.
func (e *lineEdits) data(lines []byte, at int, nb, end []byte) {
	if e.b == nil {
		e.b = append(make([]byte, 0, len(lines)+len(nb)), lines[:at]...)
	}
	e.b = append(append(append(e.b, "data: "...), nb...), end...)
}

// event is the line at at in lines, its SSE event name now name, ending in end.
func (e *lineEdits) event(lines []byte, at int, name string, end []byte) {
	if e.b == nil {
		e.b = append(make([]byte, 0, len(lines)+len(name)), lines[:at]...)
	}
	e.b = append(append(append(e.b, "event: "...), name...), end...)
}

// or is the lines written anew, or lines when none changed.
func (e *lineEdits) or(lines []byte) []byte {
	if e.b == nil {
		return lines
	}
	return e.b
}

// nextLine is b's first line, with its newline, or all of b.
func nextLine(b []byte) []byte {
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		return b[: i+1 : i+1]
	}
	return b
}

func (t *phaseTidy) flush() []byte {
	b := t.buf.take()
	if !t.sse {
		if out, ok := phaseWhole(b); ok {
			return out
		}
		return b
	}
	// a stream that ended with a message still waiting: nothing says it
	// ended the turn, so it goes as it came
	out := t.release("")
	return append(out, b...)
}

// eventData is an event's data, joined as SSE joins it. An event of one
// data line, as nearly every upstream's is, gets ev's own bytes, so what
// it gives is only read.
func eventData(ev []byte) []byte {
	var data, first []byte
	n := 0
	for rest := ev; len(rest) > 0; {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte("\n"))
		d, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), []byte("data:"))
		if !ok {
			continue
		}
		d = bytes.TrimPrefix(d, []byte(" "))
		switch n {
		case 0:
			first = d
		case 1:
			data = append(append(append([]byte(nil), first...), '\n'), d...)
		default:
			data = append(append(data, '\n'), d...)
		}
		n++
	}
	if n == 1 {
		return first
	}
	return data
}

// withData is ev with its data lines put back as data.
func withData(ev, data []byte) []byte {
	put := false
	if bytes.IndexByte(data, '\n') >= 0 {
		// data of an event that came over several data lines (eventData
		// joined them): each stays a data line of its own
		data = bytes.ReplaceAll(data, []byte("\n"), []byte("\ndata: "))
	}
	out := make([]byte, 0, len(ev)+len("data: ")+len(data))
	for len(ev) > 0 {
		line := ev
		if i := bytes.IndexByte(ev, '\n'); i >= 0 {
			line = ev[:i+1]
		}
		ev = ev[len(line):]
		body := bytes.TrimRight(line, "\r\n")
		if bytes.HasPrefix(body, []byte("data:")) {
			if !put {
				out = append(append(append(out, "data: "...), data...), line[len(body):]...)
				put = true
			}
			continue
		}
		out = append(out, line...)
	}
	return out
}

// eventTypeIn is an event's type read where it lies in data, for a
// reader that only compares it while data is there (phaseTidy.event):
// topGet's copy of it was one allocation every event of a relayed reply,
// most of what a Codex turn allocated on its way back.
func eventTypeIn(data []byte) string {
	if len(data) >= validMemoMin {
		return topView(data, "type").String()
	}
	return gjson.Get(bytesStr(data), "type").String()
}

func (t *phaseTidy) event(ev []byte) []byte {
	data := eventData(ev)
	typ := eventTypeIn(data)
	if nb, ok := annotatedEvent(typ, data); ok {
		ev, data = withData(ev, nb), nb
	}
	if t.held != nil {
		switch typ {
		case "response.output_item.added":
			if topGet(data, "item").Get("type").String() == "reasoning" {
				return t.hold(ev)
			}
			return append(t.release(phaseCommentary), t.event(ev)...)
		case "response.output_item.done":
			if !unphasedDone(data) {
				break
			}
			// another message, added before the held one was done
			at := placeOf(data)
			if yes, ok := t.added.before(t.heldAt, at); ok && yes {
				return append(t.release(phaseCommentary), t.event(ev)...)
			}
			if yes, ok := t.added.before(at, t.heldAt); ok && yes {
				if nb, ok := phasedEvent(data, phaseCommentary); ok {
					ev = withData(ev, nb)
				}
			}
		case "response.completed":
			return append(t.release(phaseFinal), t.ended(ev, data, true)...)
		case "response.incomplete", "response.failed", "error":
			return append(t.release(""), t.ended(ev, data, false)...)
		}
		return t.hold(ev)
	}
	switch typ {
	case "response.output_item.added":
		if topGet(data, "item").Get("type").String() != "reasoning" {
			t.added.add(placeOf(data))
			t.places.saw(len(t.added.first))
		}
	case "response.output_item.done":
		if unphasedDone(data) {
			at := placeOf(data)
			if t.added.after(at) {
				if nb, ok := phasedEvent(data, phaseCommentary); ok {
					return withData(ev, nb)
				}
				return ev
			}
			t.held, t.heldAt, t.heldSize = [][]byte{append([]byte(nil), ev...)}, at, len(ev)
			return nil
		}
	case "response.completed":
		return t.ended(ev, data, true)
	case "response.incomplete":
		return t.ended(ev, data, false)
	}
	return ev
}

// unphasedDone reports whether an output_item.done event's item is a
// message with no phase of its own.
func unphasedDone(data []byte) bool {
	it := topGet(data, "item")
	return it.Get("type").String() == "message" && it.Get("role").String() != "user" && it.Get("phase").String() == ""
}

func (t *phaseTidy) hold(ev []byte) []byte {
	t.held = append(t.held, append([]byte(nil), ev...))
	t.heldSize += len(ev)
	if len(t.held) > heldMost || t.heldSize > eventMost {
		return t.release("")
	}
	return nil
}

// release is the waiting events, the message among them given phase (or
// left as it came, for "").
func (t *phaseTidy) release(phase string) []byte {
	held := t.held
	t.held = nil
	if len(held) == 0 {
		return nil
	}
	if phase != "" {
		if nb, ok := phasedEvent(eventData(held[0]), phase); ok {
			held[0] = withData(held[0], nb)
		}
	}
	return bytes.Join(held, nil)
}

// ended is the reply's last event, its output's messages given their phase
// as the stream gave them.
func (t *phaseTidy) ended(ev, data []byte, done bool) []byte {
	if output := topGet(data, "response").Get("output"); !anyUnphased(output) && !anyBareText(output) {
		return ev
	}
	var e map[string]any
	if decodeNumbers(data, &e) != nil {
		return ev
	}
	res, _ := e["response"].(map[string]any)
	out, _ := res["output"].([]any)
	phased := phaseOutput(out, done)
	if !annotateOutput(out) && !phased {
		return ev
	}
	nb, err := marshalPlain(e)
	if err != nil {
		return ev
	}
	return withData(ev, nb)
}

// phasedEvent is an output_item.done event with its message given phase.
func phasedEvent(data []byte, phase string) ([]byte, bool) {
	var e map[string]any
	if decodeNumbers(data, &e) != nil {
		return nil, false
	}
	it, _ := e["item"].(map[string]any)
	if !unphased(it) {
		return nil, false
	}
	it["phase"] = phase
	nb, err := marshalPlain(e)
	return nb, err == nil
}

// phaseWhole is a whole Responses reply with its messages' phases and
// their parts' annotations.
func phaseWhole(b []byte) ([]byte, bool) {
	var res map[string]any
	if decodeNumbers(b, &res) != nil || res == nil || res["object"] != "response" {
		return nil, false
	}
	out, _ := res["output"].([]any)
	phased := phaseOutput(out, res["status"] == "completed")
	if !annotateOutput(out) && !phased {
		return nil, false
	}
	nb, err := marshalPlain(res)
	return nb, err == nil
}

func decodeNumbers(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	return dec.Decode(v)
}
