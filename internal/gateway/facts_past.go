package gateway

import (
	"bytes"
	"encoding/json"
	"hash/maphash"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// readFacts parsed the whole of a long conversation on every request for a
// turn's number and a folder's name, most of it messages it had parsed the
// request before. What it found in the first of them is kept by their
// bytes (prefixMemo), and only the messages after are parsed, by the same
// readers, in a body that has the request's head and them.
//
// The conversation is only ever cut where the model has just spoken and
// the user or a tool speaks next: no reader joins or moves anything over
// such a place. What can't be told apart so is read whole, as before.

const (
	// factsBack is how many messages back from the newest that may be kept
	// a place to cut is looked for: more calls than that made at once are
	// waited out.
	factsBack = 64
	// factsStep is how much of a conversation not known yet is read at a
	// time. All of one of megabytes, copied and parsed at once, was more
	// than the request itself.
	factsStep = 256 << 10
	// factsLead is how many bytes, and factsLeads how many messages, of
	// what the system said before the first reply are read again with
	// every request, for the system prompt they are part of.
	factsLead  = 64 << 10
	factsLeads = 64
	// factsWords is how long the folder kept may be.
	factsWords = 4 << 10
	// modeWord is in every message that says Codex's collaboration mode.
	modeWord = "collaboration_mode"
)

// factsRead is what the first messages of a conversation say of its
// bodyFacts. It holds none of the request's bytes, and is never written
// once kept.
type factsRead struct {
	turn     int
	within   bool
	dir, git string // of the messages alone; the system prompt's is read again
	summary  bool
	summed   uint64 // which one, the last (summedOf)
	asked    string // what the user said last (askedKept)
	wordy    bool
	// lead is where in the list the system's messages before the first
	// reply are: the system prompt is made of them too.
	lead [][2]int
	// moded: one of them says a collaboration mode, which a later message
	// may write over (latestModeInSystem).
	moded bool
	// whole: these messages can't be read apart from the rest.
	whole bool
}

// factsPast is what was read of each conversation's first messages. A
// gateway at rest keeps none of it (releaseIfResting).
var factsPast prefixMemo[*factsRead]

// factsTalk is a body whose messages are read a part at a time.
type factsTalk struct {
	proto   provider.Protocol
	body    []byte
	members []memberSpan
	at      int // the list's in members
	list    []byte
	from    int // where the list begins in body
	// advisor is the type of the client's advisor tool, whose words the
	// Messages reader takes out of every message (advisorGoneIn); "" when
	// it has none.
	advisor string
	// room is what the last messages were read in, for the next
	// (readUpTo). Nothing kept of them points into it.
	room []byte
}

// factsSoFar is body's bodyFacts, of its last messages read and what is
// known of the ones before; false when it has to be read whole.
func factsSoFar(proto provider.Protocol, body []byte) (bodyFacts, bool) {
	t, ok := factsTalkOf(proto, body)
	if !ok {
		return bodyFacts{}, false
	}
	of := maphash.String(prefixSeed, "facts\x00"+string(proto)+"\x00"+t.advisor)
	was, past := factsPast.find(of, t.list)
	if past != nil && past.whole {
		return bodyFacts{}, false
	}
	rest := elementsAfter(t.list, was.n)
	defer rest.done()
	els := rest.els
	if past != nil && (len(els) == 0 || !t.asks(els[0])) {
		return bodyFacts{}, false
	}
	if n, end := t.cut(was.n, els); n > 0 {
		now := t.readUpTo(past, els[:n], end, factsStep)
		factsPast.keep(prefixKeyOf(of, t.list[:end]), was, now)
		if past, els = now, els[n:]; now.whole {
			return bodyFacts{}, false
		}
	}
	if past == nil {
		return bodyFacts{}, false
	}
	return t.last(past, els[0])
}

// factsTalkOf is body as a factsTalk; false when it is short, or its list
// of messages isn't one every reader finds in the same place.
func factsTalkOf(proto provider.Protocol, body []byte) (factsTalk, bool) {
	t := factsTalk{proto: proto, body: body, at: -1}
	name := "messages"
	switch proto {
	case provider.Responses:
		name = "input"
	case provider.Chat, provider.Anthropic:
	default:
		return t, false
	}
	if len(body) < max(prefixMin, validMemoMin) {
		return t, false
	}
	valid, members := longBody(body)
	if !valid || members == nil {
		return t, false
	}
	start := skipJSONSpace(body, 0)
	raw := body[start:]
	tools := -1
	for i, m := range members {
		key := raw[m.k0+1 : m.k1-1]
		switch {
		case bytes.IndexByte(key, '\\') >= 0:
			return t, false
		case bytes.EqualFold(key, []byte(name)):
			if t.at >= 0 || string(key) != name {
				return t, false
			}
			t.at = i
		case bytes.EqualFold(key, []byte("tools")):
			if tools >= 0 || string(key) != "tools" {
				return t, false
			}
			tools = i
		}
	}
	if t.at < 0 {
		return t, false
	}
	m := members[t.at]
	t.members, t.list, t.from = members, raw[m.v0:m.v1:m.v1], start+m.v0
	if len(t.list) < prefixMin || t.list[0] != '[' {
		return t, false
	}
	if proto == provider.Anthropic && tools >= 0 {
		t.advisor = advisorOffered(raw[members[tools].v0:members[tools].v1])
	}
	return t, true
}

// advisorOffered is the type of the advisor tool among tools, as the
// Messages reader finds it: one with no schema of its own.
func advisorOffered(tools []byte) string {
	if tools[0] != '[' || !bodyHas(tools, "advisor_") {
		return ""
	}
	var list []struct {
		Type        string          `json:"type"`
		InputSchema json.RawMessage `json:"input_schema"`
	}
	if decodeJSON(tools, &list) != nil {
		return ""
	}
	for _, tool := range list {
		if strings.HasPrefix(tool.Type, "advisor_") && len(tool.InputSchema) == 0 {
			return tool.Type
		}
	}
	return ""
}

// talkItem is the role and type of el, a message or an item; false when a
// reader may read them otherwise: escaped, said twice, or not in words.
func talkItem(el []byte) (role, kind string, ok bool) {
	if el[0] != '{' {
		return "", "", false
	}
	ok = true
	roles, kinds := 0, 0
	eachMemberAt(el, func(k0, k1, v0, v1 int) bool {
		key, val := el[k0+1:k1-1], el[v0:v1]
		var to *string
		switch {
		case string(key) == "role":
			to = &role
			roles++
		case string(key) == "type":
			to = &kind
			kinds++
		case bytes.IndexByte(key, '\\') >= 0, bytes.EqualFold(key, []byte("role")), bytes.EqualFold(key, []byte("type")):
			ok = false
		}
		if to == nil {
			return ok
		}
		if val[0] != '"' || bytes.IndexByte(val, '\\') >= 0 || roles > 1 || kinds > 1 {
			ok = false
			return false
		}
		*to = string(val[1 : len(val)-1])
		return true
	})
	return role, kind, ok
}

// asks says el is the user's or a tool's word to the model for certain.
func (t *factsTalk) asks(el []byte) bool {
	role, kind, ok := talkItem(el)
	if !ok {
		return false
	}
	switch t.proto {
	case provider.Chat:
		return role == "user" || role == "tool"
	case provider.Responses:
		return kind == "function_call_output" || kind == "custom_tool_call_output" ||
			(kind == "message" || kind == "") && role == "user"
	}
	return role == "user"
}

// replies says el is the model's words or its call for certain.
func (t *factsTalk) replies(el []byte) bool {
	role, kind, ok := talkItem(el)
	if !ok {
		return false
	}
	if t.proto == provider.Responses {
		return kind == "function_call" || kind == "custom_tool_call" ||
			(kind == "message" || kind == "") && role == "assistant"
	}
	return role == "assistant"
}

// cut is how many of els, the messages after the first n bytes of the
// list, are to be kept as read, and where they end: 0 when none are yet.
func (t *factsTalk) cut(n int, els [][]byte) (count, end int) {
	count = len(els) - prefixRest
	for least := max(0, count-factsBack); count > least; count-- {
		if t.asks(els[count]) && t.replies(els[count-1]) {
			break
		}
	}
	if count <= 0 || !t.replies(els[count-1]) || !t.asks(els[count]) {
		return 0, 0
	}
	at, ok := offsetIn(t.list, els[count-1])
	if end = at + len(els[count-1]); !ok || !prefixWorth(t.list, n, count, end) {
		return 0, 0
	}
	return count, end
}

// leads is where in the list the system's messages of els before the first
// reply are, and whether one says a collaboration mode; false when el says
// what isn't known, or there is too much of it.
func (t *factsTalk) leads(els [][]byte) (lead [][2]int, moded, ok bool) {
	size := 0
	for _, el := range els {
		role, kind, ok := talkItem(el)
		if !ok {
			return nil, false, false
		}
		switch {
		case role == "assistant", t.proto == provider.Chat && role == "tool":
			return lead, moded, true
		case t.proto == provider.Responses && (strings.HasPrefix(kind, "function_call") || strings.HasPrefix(kind, "custom_tool_call") ||
			strings.HasPrefix(kind, "tool_search") || kind == "reasoning"):
			return lead, moded, true
		case role != "system" && role != "developer":
			continue
		case t.proto == provider.Responses && kind != "message" && kind != "":
			continue
		}
		at, ok := offsetIn(t.list, el)
		if size += len(el); !ok || size > factsLead || len(lead) == factsLeads {
			return nil, false, false
		}
		lead = append(lead, [2]int{at, at + len(el)})
		moded = moded || bodyHas(el, modeWord)
	}
	return lead, moded, true
}

// readUpTo is readOn of all of els, about size bytes at a time: each as if
// the ones before had been read with an earlier request. Where a piece can't
// be read by itself they are all read in one go.
func (t *factsTalk) readUpTo(past *factsRead, els [][]byte, end, size int) *factsRead {
	now, rest := past, els
	for {
		n, to := t.step(rest, end, size)
		if n == 0 {
			n, to = len(rest), end
		} else if t.room == nil {
			t.room = make([]byte, 0, 2*size)
		}
		now = t.readOn(now, rest[:n], to)
		if now.whole && n < len(els) {
			return t.readOn(past, els, end)
		}
		if rest = rest[n:]; len(rest) == 0 || now.whole {
			return now
		}
	}
}

// step is the first place after size bytes of els where a conversation is
// cut: how many of them are before it, and where they end in the list. 0
// when what is left, up to end, is read at once.
func (t *factsTalk) step(els [][]byte, end, size int) (count, to int) {
	from, ok := offsetIn(t.list, els[0])
	if !ok || end-from < size+size/2 {
		return 0, 0
	}
	for i, el := range els[:len(els)-1] {
		at, ok := offsetIn(t.list, el)
		if !ok {
			return 0, 0
		}
		if to = at + len(el); to-from >= size && t.replies(el) && t.asks(els[i+1]) {
			return i + 1, to
		}
	}
	return 0, 0
}

// readOn is past, nil when nothing is known, with els read too, the
// messages from where it ends to end.
func (t *factsTalk) readOn(past *factsRead, els [][]byte, end int) *factsRead {
	whole := &factsRead{whole: true}
	first, ok := offsetIn(t.list, els[0])
	if !ok {
		return whole
	}
	now := &factsRead{}
	said := first // from here a mode said is one said after a reply
	if past != nil {
		*now = *past
	} else if t.proto != provider.Anthropic { // which has no such messages
		if now.lead, now.moded, ok = t.leads(els); !ok {
			return whole
		}
		if n := len(now.lead); n > 0 {
			said = now.lead[n-1][1]
		}
	}
	if now.moded && bodyHas(t.list[said:end], modeWord) {
		return whole
	}
	// {"messages":[…]}, and the advisor whose words are taken out of them
	m := t.members[t.at]
	key := t.body[t.from-m.v0+m.k0 : t.from-m.v0+m.k1]
	part := t.room[:0]
	if n := len(key) + end - first + 128; cap(part) < n {
		part = make([]byte, 0, n)
		if t.room != nil {
			t.room = part
		}
	}
	part = append(append(append(part, '{'), key...), ':', '[')
	at := memberSpan{k0: 1, k1: 1 + len(key), v0: len(part) - 1}
	if past != nil {
		part = append(append(part, t.replied()...), ',')
	}
	part = append(append(part, t.list[first:end]...), ']')
	at.v1 = len(part)
	members := []memberSpan{at}
	if t.advisor != "" {
		part = append(part, `,"tools":`...)
		at = memberSpan{k0: at.v1 + 1, k1: len(part) - 1, v0: len(part)}
		part = append(appendJSONString(append(part, `[{"type":`...), t.advisor), `}]`...)
		at.v1 = len(part)
		members = append(members, at)
	}
	part = append(part, '}')
	req, ok := t.parse(part, members)
	if !ok || len(req.Messages) == 0 || req.Messages[len(req.Messages)-1].Role != "assistant" {
		return whole
	}
	msgs := req.Messages
	if past != nil {
		if msgs[0].Role != "assistant" {
			return whole
		}
		msgs = msgs[1:]
	}
	now.read(msgs, past != nil)
	if summed := summedOf(&Request{Messages: msgs}); summed != 0 {
		now.summary, now.summed = true, summed
	}
	if len(now.dir)+len(now.git) > factsWords {
		return whole
	}
	now.dir, now.git = strings.Clone(now.dir), strings.Clone(now.git)
	return now
}

// read adds what msgs say of the turn, the folder and the user's last
// words. answered says the
// model spoke just before them.
func (f *factsRead) read(msgs []Message, answered bool) {
	turn := turnFold{turn: f.turn, within: f.within, answered: answered}
	for n, m := range msgs {
		turn.add(n, m)
	}
	f.turn, f.within = turn.turn, turn.within
	place := placeSaid{dir: f.dir, git: f.git}
	place.read(msgs)
	f.dir, f.git = place.dir, place.git
	if q := gatewayQuery(&Request{Messages: msgs}); q != "" {
		f.asked, f.wordy = askedKept(q)
	}
}

// last is the bodyFacts of the conversation whose first messages are past,
// el the first after them.
func (t *factsTalk) last(past *factsRead, el []byte) (bodyFacts, bool) {
	from, ok := offsetIn(t.list, el)
	if !ok {
		return bodyFacts{}, false
	}
	rest := t.list[from:]
	size := len(rest) + 64
	for _, l := range past.lead {
		size += l[1] - l[0] + 1
	}
	// the request as it came, but for the messages known
	m := t.members[t.at]
	end := t.from + len(t.list)
	part := make([]byte, 0, len(t.body)-len(t.list)+size)
	part = append(append(part, t.body[:t.from]...), '[')
	for _, l := range past.lead {
		part = append(append(part, t.list[l[0]:l[1]]...), ',')
	}
	part = append(append(append(part, t.replied()...), ','), rest...)
	moved := len(part) - end
	part = append(part, t.body[end:]...)
	members := make([]memberSpan, len(t.members))
	for i, o := range t.members {
		if o.k0 > m.k0 {
			o.k0, o.k1, o.v0 = o.k0+moved, o.k1+moved, o.v0+moved
		}
		if o.v0 >= m.v0 {
			o.v1 += moved
		}
		members[i] = o
	}
	req, ok := t.parse(part, members)
	if !ok || len(req.Messages) == 0 || req.Messages[0].Role != "assistant" {
		return bodyFacts{}, false
	}
	msgs := req.Messages[1:]
	asked := false
	for i := range msgs {
		asked = asked || msgs[i].Role == "user"
	}
	if !asked {
		return bodyFacts{}, false // whose last message is among those known
	}
	var place placeSaid
	place.look(req.System, true)
	now := *past
	if now.dir == "" {
		now.dir, now.git = place.dir, place.git
	}
	now.read(msgs, true)
	f := bodyFacts{turn: now.turn, within: now.within, dir: strings.Clone(now.dir), git: strings.Clone(now.git), compact: compacting(req), title: titling(req), asked: now.asked, wordy: now.wordy, summary: now.summary, summed: now.summed}
	if summed := summedOf(req); summed != 0 {
		f.summary, f.summed = true, summed
	}
	return f, true
}

// replied is the model's word that stands for the messages known.
func (t *factsTalk) replied() string {
	if t.proto == provider.Responses {
		return `{"type":"message","role":"assistant"}`
	}
	return `{"role":"assistant"}`
}

// parse reads part, valid JSON whose members are known, for its facts;
// false when it can't be, or it calls a tool with no name: the answers of
// one are left out wherever they are (withoutNamelessCalls).
func (t *factsTalk) parse(part []byte, members []memberSpan) (*Request, bool) {
	if off := holdBodyScoped(part, &heldLong{n: len(part), valid: true, members: members}); off != nil {
		defer off()
	}
	req, err := readRequest(t.proto, part, true, false)
	if err != nil || holdsNameless(req) {
		return nil, false
	}
	req, err = afterParse(t.proto, part, req)
	return req, err == nil
}
