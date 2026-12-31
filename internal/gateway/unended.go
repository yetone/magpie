package gateway

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// unendedTidy ends, in a relayed Responses stream the vendor itself ended
// as completed, the items it added and never ended: a call streamed whole
// with no output_item.done after it. OpenAI's own API ends each, and its
// clients count on it: Pi (Infinitary) refuses the whole reply for an
// unfinished tool call, and Codex keeps only what an output_item.done
// carries, so the call never ran (found looking into #11235, jinpwng on
// X; not known to be the shape that reply had).
//
// The events go in before response.completed, and only for an item whose
// content is known to be whole: a call whose arguments are a whole JSON
// object, a custom tool's input that the vendor said was done or listed in
// response.completed. A reply that broke off, failed or ended incomplete
// gets nothing: a call cut short must not look finished. A stream that
// ends its items goes through as it came.
//
// Only what is open is kept, as the deltas wrote it: an item's end lets it
// go, and response.completed's output, the whole reply again, is looked
// into only when something is open.
//
// A message or a call that is only in response.completed's output, none of
// its kind in the stream, is given there as a real reply streams it
// (listedOnly).
type unendedTidy struct {
	buf  stageBuf
	open openList[*openItem]
	gave int64 // the events put in: later sequence_numbers move on by it
	// the stream had a message, a call: an item, or a delta of one
	message, call bool
	used          map[int64]bool // the output_index of each item it had
	last          int64          // the highest of them
	// listed and cut: the items given that only the last event had, and
	// the calls there that weren't, as they aren't whole
	listed, cut int
	places      *relayPlaces
}

// openItem is an output item whose output_item.done hasn't come.
type openItem struct {
	at      int64 // its output_index, -1 when its event gave none
	id, typ string
	callID  string
	item    []byte // the item as it was added
	// said is a call's arguments, or a custom tool's input, so far: the
	// insides of the JSON strings the deltas were, joined, so a delta is
	// copied and never decoded
	said     []byte
	saidDone bool // the vendor said it is whole (its …done event came)
	parts    []*openPart
	partOf   map[int64]*openPart // parts by place, once there are many
	// lost: it grew past openItemMost, and what is kept can't end it
	lost bool
	// clash: another item was added in its place while it was open, so
	// that an event there is about either, for the client too
	clash bool
	inOpen
}

// keys: the last is what an item added in its place has too.
func (it *openItem) keys() [3]foundBy {
	k := [3]foundBy{keyOfPlace(it.at), {}, it.clashKey()}
	if it.id != "" {
		k[1] = keyOfID(it.id)
	}
	return k
}

func (it *openItem) clashKey() foundBy {
	if it.at >= 0 {
		return foundBy{by: 'c', at: it.at}
	}
	return foundBy{by: 'c', at: it.at, id: it.id}
}

// openPart is a part of an open message.
type openPart struct {
	at          int64 // its content_index
	typ         string
	text        []byte // as openItem.said
	added       bool   // its content_part.added came
	said, ended bool   // its text's done event, its content_part.done
	part        []byte // as its content_part.done gave it
}

// openItemMost is the most of one open item's content kept. A longer item
// is ended only when response.completed lists it.
const openItemMost = 8 << 20

func (t *unendedTidy) write(b []byte) []byte {
	t.buf.add(b)
	return tidyEvents(&t.buf, t.event)
}

// flush is the stream's last event when no blank line came after it.
func (t *unendedTidy) flush() []byte {
	b := t.buf.take()
	if len(b) == 0 {
		return nil
	}
	return t.event(b)
}

func (t *unendedTidy) event(ev []byte) []byte {
	data := eventData(ev)
	if len(data) == 0 {
		return ev
	}
	var h eventHead
	if h.read(data) && !h.more && h.is("response.output_text.delta") {
		t.message = true
		if it := t.at(h.get(h.out), h.get(h.id).Str); it != nil && it.typ == "message" {
			p := it.partAt(h.get(h.part).Int(), "output_text")
			it.keep(&p.text, inside(h.get(h.delta)))
		}
		return t.numbered(ev, data)
	}
	// read up to its type, which comes first: a response.completed holds the
	// whole reply again
	switch typ := gjson.Get(bytesStr(data), "type").Str; typ {
	case "response.output_item.added":
		t.had(data)
		t.add(data)
	case "response.output_item.done":
		t.had(data)
		t.done(data)
	case "response.completed":
		return t.completed(ev, data)
	case "response.function_call_arguments.delta", "response.custom_tool_call_input.delta":
		t.call = true
		if it := t.of(data); it != nil {
			it.keep(&it.said, inside(gjson.Get(bytesStr(data), "delta")))
		}
	case "response.function_call_arguments.done", "response.custom_tool_call_input.done":
		t.call = true
		if it := t.of(data); it != nil {
			if s := gjson.Get(bytesStr(data), it.key()); s.Type == gjson.String {
				it.said, it.saidDone = it.said[:0], true
				it.keep(&it.said, inside(s))
			}
		}
	case "response.content_part.added", "response.content_part.done",
		"response.output_text.delta", "response.output_text.done",
		"response.refusal.delta", "response.refusal.done":
		t.message = t.message || !strings.HasPrefix(typ, "response.content_part")
		if it := t.of(data); it != nil && it.typ == "message" {
			it.partEvent(typ, data)
		}
	}
	return t.numbered(ev, data)
}

// inside is a JSON string as it is written, without its quotes, in place.
func inside(s gjson.Result) string {
	if s.Type != gjson.String || len(s.Raw) < 2 {
		return ""
	}
	return s.Raw[1 : len(s.Raw)-1]
}

// jsonQuoted is what insides were joined into, as the JSON string it is.
func jsonQuoted(s []byte) json.RawMessage {
	b := make([]byte, 0, len(s)+2)
	return append(append(append(b, '"'), s...), '"')
}

func (it *openItem) keep(to *[]byte, s string) {
	if len(*to)+len(s) > openItemMost {
		it.lost, *to = true, nil
	}
	if !it.lost {
		*to = append(*to, s...)
	}
}

// key is where a call has what it was called with.
func (it *openItem) key() string {
	if it.typ == "custom_tool_call" {
		return "input"
	}
	return "arguments"
}

// of is the open item an event is about: by its output_index, or by its id
// when the event has none.
func (t *unendedTidy) of(data []byte) *openItem {
	if t.open.n == 0 {
		return nil
	}
	e := gjson.Parse(bytesStr(data))
	at, id := e.Get("output_index"), ""
	if at.Type != gjson.Number {
		if id = e.Get("item_id").Str; id == "" {
			id = e.Get("item.id").Str
		}
	}
	return t.at(at, id)
}

// at is the open item in the place at, or of the id for a place that is
// no number.
func (t *unendedTidy) at(at gjson.Result, id string) *openItem {
	if at.Type == gjson.Number {
		return t.open.find(keyOfPlace(at.Int()))
	}
	if id == "" {
		return nil
	}
	return t.open.find(keyOfID(id))
}

func (t *unendedTidy) add(data []byte) {
	e := gjson.Parse(bytesStr(data))
	item := e.Get("item")
	if !item.IsObject() {
		return
	}
	it := &openItem{at: -1, id: strings.Clone(item.Get("id").Str), typ: strings.Clone(item.Get("type").Str),
		callID: strings.Clone(item.Get("call_id").Str), item: []byte(item.Raw)}
	if at := e.Get("output_index"); at.Type == gjson.Number {
		it.at = at.Int()
	}
	it.keep(&it.said, inside(item.Get(it.key())))
	// of several there, those after the first said so as they came
	if o := t.open.find(it.clashKey()); o != nil {
		o.clash, it.clash = true, true
	}
	t.open.add(it)
	t.places.saw(t.open.n)
}

func (t *unendedTidy) done(data []byte) {
	if it := t.of(data); it != nil {
		t.open.drop(it)
	}
}

// partKey is where a message's part has its text.
func partKey(typ string) string {
	if typ == "refusal" {
		return "refusal"
	}
	return "text"
}

// partAt is the item's part in the place at, begun as one of typ when it
// has none there.
func (it *openItem) partAt(at int64, typ string) *openPart {
	if it.partOf != nil {
		if p := it.partOf[at]; p != nil {
			return p
		}
	} else {
		for _, p := range it.parts {
			if p.at == at {
				return p
			}
		}
	}
	p := &openPart{at: at, typ: typ}
	it.parts = append(it.parts, p)
	switch {
	case it.partOf != nil:
		it.partOf[at] = p
	case len(it.parts) > scanFew:
		it.partOf = map[int64]*openPart{}
		for _, p := range it.parts {
			it.partOf[p.at] = p
		}
	}
	return p
}

func (it *openItem) partEvent(typ string, data []byte) {
	e := gjson.Parse(bytesStr(data))
	begun := "output_text"
	if strings.HasPrefix(typ, "response.refusal") {
		begun = "refusal"
	}
	p := it.partAt(e.Get("content_index").Int(), begun)
	switch typ {
	case "response.content_part.added":
		p.added = true
		if s := e.Get("part.type").Str; s != "" {
			p.typ = strings.Clone(s)
		}
		it.keep(&p.text, inside(e.Get("part").Get(partKey(p.typ))))
	case "response.content_part.done":
		p.ended = true
		if part := e.Get("part"); part.IsObject() && len(part.Raw) <= openItemMost {
			p.part = []byte(part.Raw)
		}
	case "response.output_text.done", "response.refusal.done":
		p.said = true
		if s := e.Get(partKey(p.typ)); s.Type == gjson.String {
			p.text = p.text[:0]
			it.keep(&p.text, inside(s))
		}
	default:
		it.keep(&p.text, inside(e.Get("delta")))
	}
}

// completed is response.completed with the events that end what is still
// open before it.
func (t *unendedTidy) completed(ev, data []byte) []byte {
	open := t.open.all()
	t.open = openList[*openItem]{}
	// the list is the whole reply again: it is parsed only when something
	// is open, or when it names a kind the stream had none of
	if len(open) == 0 && !t.names(data) || !jsonread.ValidBytes(data) {
		return t.numbered(ev, data)
	}
	res := topView(data, "response")
	if !endedWhole(res) || len(open) == 0 && !t.unsaid(res) {
		return t.numbered(ev, data)
	}
	out := relayOut{named: bytes.HasPrefix(ev, []byte("event:")), seq: -1}
	if sq := topView(data, "sequence_number"); sq.Type == gjson.Number {
		out.seq = sq.Int() + t.gave
	}
	list := res.Get("output")
	if t.places.tooMany(list.Raw) {
		return t.numbered(ev, data)
	}
	output := list.Array()
	if len(open) > 0 {
		listed := listItems(output)
		for _, it := range open {
			if !it.clash {
				it.end(&out, listed.item(it))
			}
		}
	}
	t.listedOnly(&out, output)
	if out.n == 0 {
		return t.numbered(ev, data)
	}
	t.gave += out.n
	return append(out.b, t.numbered(ev, data)...)
}

// had notes an item the stream has, its end alone too.
func (t *unendedTidy) had(data []byte) {
	e := gjson.Parse(bytesStr(data))
	switch kindOf(e.Get("item.type").Str) {
	case "message":
		t.message = true
	case "call":
		t.call = true
	}
	if at := e.Get("output_index"); at.Type == gjson.Number {
		t.use(at.Int())
	}
}

func (t *unendedTidy) use(at int64) {
	if t.used == nil {
		t.used, t.last = map[int64]bool{}, at
	}
	t.used[at], t.last = true, max(t.last, at)
	t.places.saw(len(t.used))
}

// names says whether a response.completed may list an item of a kind the
// stream had none of: it names one, in the list or in what the reply says.
func (t *unendedTidy) names(data []byte) bool {
	return !t.message && bytes.Contains(data, []byte(`"message"`)) || !t.call && namesCall(data)
}

// namesCall says whether data names a kind of call listedOnly gives. It
// looks through data once for both: every reply without a call comes here
// with all of its text.
func namesCall(data []byte) bool {
	for end := []byte(`_call"`); ; {
		i := bytes.Index(data, end)
		if i < 0 {
			return false
		}
		if bytes.HasSuffix(data[:i], []byte(`"function`)) || bytes.HasSuffix(data[:i], []byte(`"custom_tool`)) {
			return true
		}
		data = data[i+len(end):]
	}
}

// kindOf is which of what listedOnly gives an item is.
func kindOf(typ string) string {
	switch typ {
	case "message":
		return "message"
	case "function_call", "custom_tool_call":
		return "call"
	}
	return ""
}

// unsaid says whether res lists an item of a kind the stream had none of.
func (t *unendedTidy) unsaid(res gjson.Result) bool {
	found := false
	res.Get("output").ForEach(func(_, l gjson.Result) bool {
		k := kindOf(l.Get("type").Str)
		found = k == "message" && !t.message || k == "call" && !t.call
		return !found
	})
	return found
}

// listedOnly gives, as a real reply streams them, the messages output
// lists when the stream had no message at all, and the calls when it had
// no call at all: a client reads its stream and not the list, so Pi
// refused such a reply as empty, and a call there never ran. A stream that
// had one of the kind is trusted to have had all of it, however the list
// names them. A call that isn't whole is left out, and counted.
func (t *unendedTidy) listedOnly(out *relayOut, output []gjson.Result) {
	message, call := !t.message, !t.call
	ids := map[string]bool{}
	for i, l := range output {
		typ := l.Get("type").Str
		switch kindOf(typ) {
		case "message":
			if !message || listedShort(l) || !saysText(l) {
				continue
			}
		case "call":
			if !call {
				continue
			}
			id := l.Get("call_id").Str
			if id == "" || l.Get("name").Str == "" || ids[id] || !listedWhole(l) {
				t.cut++
				continue
			}
			ids[id] = true
		default:
			continue
		}
		at := int64(i)
		if t.used[at] {
			// the stream had another item in its place
			at = t.last + 1
		}
		t.use(at)
		giveListed(out, at, typ, l)
		t.listed++
	}
}

// saysText says whether a listed message has any text.
func saysText(l gjson.Result) bool {
	said := false
	l.Get("content").ForEach(func(_, p gjson.Result) bool {
		said = p.Get(partKey(p.Get("type").Str)).Str != ""
		return !said
	})
	return said
}

// listedWhole says whether a listed call is known to be whole: its arguments
// a whole JSON object, or, for a custom tool, whose input is any text,
// listed as completed.
func listedWhole(l gjson.Result) bool {
	if l.Get("type").Str == "custom_tool_call" {
		return l.Get("status").Str == "completed" && l.Get("input").Type == gjson.String
	}
	return !listedShort(l) && wholeObject(l.Get("arguments").Str)
}

// giveListed gives a listed item as a reply streams it.
func giveListed(out *relayOut, at int64, typ string, l gjson.Result) {
	id, item := l.Get("id").Str, json.RawMessage(l.Raw)
	began := func(key string, v any) bool {
		b := (&openItem{item: []byte(l.Raw)}).with(key, v, "in_progress")
		if b != nil {
			out.event("output_item.added", at, "", map[string]any{"item": b})
		}
		return b != nil
	}
	if typ == "message" {
		if !began("content", []any{}) {
			return
		}
		for i, p := range l.Get("content").Array() {
			ptyp := p.Get("type").Str
			key := partKey(ptyp)
			text := p.Get(key)
			var part map[string]any
			if text.Type != gjson.String || decodeNumbers([]byte(p.Raw), &part) != nil {
				continue
			}
			part[key] = ""
			in := func(m map[string]any) map[string]any {
				m["content_index"] = i
				if _, whole := m["part"]; !whole && ptyp == "output_text" {
					m["logprobs"] = []any{}
				}
				return m
			}
			out.event("content_part.added", at, id, in(map[string]any{"part": part}))
			out.event(ptyp+".delta", at, id, in(map[string]any{"delta": json.RawMessage(text.Raw)}))
			out.event(ptyp+".done", at, id, in(map[string]any{key: json.RawMessage(text.Raw)}))
			out.event("content_part.done", at, id, in(map[string]any{"part": json.RawMessage(p.Raw)}))
		}
	} else {
		key, ev := "arguments", "function_call_arguments"
		if typ == "custom_tool_call" {
			key, ev = "input", "custom_tool_call_input"
		}
		if !began(key, "") {
			return
		}
		said := json.RawMessage(l.Get(key).Raw)
		out.event(ev+".delta", at, id, map[string]any{"delta": said})
		out.event(ev+".done", at, id, map[string]any{key: said})
	}
	out.event("output_item.done", at, "", map[string]any{"item": item})
}

// endedWhole says whether a response.completed's response is one the
// vendor ended as completed, and not another end under that name.
func endedWhole(res gjson.Result) bool {
	if st := res.Get("status"); st.Exists() && st.Str != "completed" {
		return false
	}
	return !res.Get("error").IsObject() && !res.Get("incomplete_details").IsObject()
}

// numbered is ev with its sequence_number moved on past the events put in
// before it; ev itself while there were none.
func (t *unendedTidy) numbered(ev, data []byte) []byte {
	if t.gave == 0 {
		return ev
	}
	sq := topView(data, "sequence_number")
	if sq.Type != gjson.Number || sq.Index <= 0 {
		return ev
	}
	nd := append([]byte(nil), data[:sq.Index]...)
	nd = strconv.AppendInt(nd, sq.Int()+t.gave, 10)
	return withData(ev, append(nd, data[sq.Index+len(sq.Raw):]...))
}

// listedItems is response.completed's output, by what its items are found by.
type listedItems struct {
	output []gjson.Result
	under  map[foundBy]*listedUnder
}

// listedUnder is the places of the items under one id, and how many times
// one of them was looked into.
type listedUnder struct {
	at     []int
	looked int
}

// listedLooks is how many times the items under one id are looked into: a
// reply gives each its own, and each look reads the item.
const listedLooks = 64

// listedKey is what an item is found by: its call_id, which is one's own,
// or, for one that has none, its id.
func listedKey(callID, id string) foundBy {
	switch {
	case callID != "":
		return foundBy{by: 'c', id: callID}
	case id != "":
		return keyOfID(id)
	}
	return foundBy{}
}

func listItems(output []gjson.Result) listedItems {
	o := listedItems{output, map[foundBy]*listedUnder{}}
	for i, l := range output {
		k := listedKey(l.Get("call_id").Str, l.Get("id").Str)
		if k.isNone() {
			continue
		}
		if o.under[k] == nil {
			o.under[k] = &listedUnder{}
		}
		o.under[k].at = append(o.under[k].at, i)
	}
	return o
}

// item is the open item as response.completed lists it: under its call_id
// or its id, or as the same kind of item in its place (GitHub Copilot gives
// an item another id in every event, itemids.go). An item listed as cut
// short, a call under another call_id than the client was given, and a
// message that reads otherwise than it streamed are not it.
func (o listedItems) item(it *openItem) gjson.Result {
	if u := o.under[listedKey(it.callID, it.id)]; u != nil {
		for _, i := range u.at {
			if u.looked++; u.looked > listedLooks {
				break
			}
			if it.is(o.output[i]) {
				return o.output[i]
			}
		}
	}
	if it.at >= 0 && it.at < int64(len(o.output)) && it.is(o.output[it.at]) {
		return o.output[it.at]
	}
	return gjson.Result{}
}

func (it *openItem) is(l gjson.Result) bool {
	if l.Get("type").Str != it.typ || l.Get("call_id").Str != it.callID || listedShort(l) {
		return false
	}
	content := l.Get("content").Array()
	for i, p := range it.parts {
		if len(p.text) > 0 && (i >= len(content) || content[i].Get(partKey(p.typ)).Str != gjson.ParseBytes(jsonQuoted(p.text)).Str) {
			return false
		}
	}
	return true
}

// listedShort says whether an item is listed as one that didn't finish.
func listedShort(item gjson.Result) bool {
	st := item.Get("status").Str
	return st != "" && st != "completed"
}

// end puts in the events that end the item, when it can be told whole.
func (it *openItem) end(out *relayOut, listed gjson.Result) {
	switch it.typ {
	case "function_call", "custom_tool_call":
		it.endCall(out, listed)
	case "message":
		it.endMessage(out, listed)
	default:
		// what else a reply holds (a sealed thought, a search the vendor
		// ran) is ended only as the vendor lists it
		if listed.Exists() {
			out.event("output_item.done", it.at, "", map[string]any{"item": json.RawMessage(listed.Raw)})
		}
	}
}

func (it *openItem) endCall(out *relayOut, listed gjson.Result) {
	key := it.key()
	said := jsonQuoted(it.said)
	if l := listed.Get(key); l.Type == gjson.String {
		said = json.RawMessage(l.Raw)
	} else {
		listed = gjson.Result{}
	}
	if !listed.Exists() && (it.lost || it.typ == "custom_tool_call" && !it.saidDone) {
		// a custom tool's input is any text: a part of it can't be told
		// from all of it, unless the vendor says so
		return
	}
	if it.typ == "function_call" && !wholeObject(gjson.ParseBytes(said).Str) {
		return
	}
	item := json.RawMessage(listed.Raw)
	if !listed.Exists() {
		if item = it.with(key, said, "completed"); item == nil {
			return
		}
	}
	if !it.saidDone {
		done := "function_call_arguments.done"
		if it.typ == "custom_tool_call" {
			done = "custom_tool_call_input.done"
		}
		out.event(done, it.at, it.id, map[string]any{key: said})
	}
	out.event("output_item.done", it.at, "", map[string]any{"item": item})
}

// wholeObject says whether a call's arguments are a whole JSON object.
func wholeObject(s string) bool {
	return jsonread.Valid(s) && gjson.Parse(s).IsObject()
}

// with is the item as it was added, its key now v and its status status.
func (it *openItem) with(key string, v any, status string) json.RawMessage {
	var m map[string]any
	if decodeNumbers(it.item, &m) != nil {
		return nil
	}
	m[key], m["status"] = v, status
	b, err := marshalPlain(m)
	if err != nil {
		return nil
	}
	return b
}

func (it *openItem) endMessage(out *relayOut, listed gjson.Result) {
	if !listed.Exists() && it.lost {
		return
	}
	content := []any{}
	listedParts := listed.Get("content").Array()
	for i, p := range it.parts {
		key := partKey(p.typ)
		part := json.RawMessage(p.part)
		if len(part) == 0 && i < len(listedParts) {
			part = json.RawMessage(listedParts[i].Raw)
		}
		if len(part) == 0 {
			m := map[string]any{"type": p.typ, key: jsonQuoted(p.text)}
			if p.typ == "output_text" {
				m["annotations"] = []any{}
			}
			b, err := marshalPlain(m)
			if err != nil {
				return
			}
			part = b
		}
		if !p.said && (p.typ == "output_text" || p.typ == "refusal") {
			f := map[string]any{"content_index": p.at, key: jsonQuoted(p.text)}
			if p.typ == "output_text" {
				f["logprobs"] = []any{}
			}
			out.event(p.typ+".done", it.at, it.id, f)
		}
		if p.added && !p.ended {
			out.event("content_part.done", it.at, it.id, map[string]any{"content_index": p.at, "part": part})
		}
		content = append(content, part)
	}
	item := json.RawMessage(listed.Raw)
	if !listed.Exists() {
		if item = it.with("content", content, "completed"); item == nil {
			return
		}
	}
	out.event("output_item.done", it.at, "", map[string]any{"item": item})
}

// relayOut is events of magpie's own put into a relayed Responses stream:
// numbered from seq on when the stream numbers its events (-1 when it
// doesn't), and with an event: line when it has them.
type relayOut struct {
	b     []byte
	n     int64
	seq   int64
	named bool
}

func (o *relayOut) event(typ string, at int64, itemID string, fields map[string]any) {
	fields["type"] = "response." + typ
	if at >= 0 {
		fields["output_index"] = at
	}
	if itemID != "" {
		fields["item_id"] = itemID
	}
	if o.seq >= 0 {
		fields["sequence_number"] = o.seq + o.n
	}
	b, err := marshalPlain(fields)
	if err != nil {
		return
	}
	if o.named {
		o.b = append(o.b, "event: response."+typ+"\n"...)
	}
	o.b = append(append(append(o.b, "data: "...), b...), "\n\n"...)
	o.n++
}
