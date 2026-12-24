package redact

import (
	"hash/maphash"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// An agent sends its whole conversation with every request: a thousand
// messages masked a moment ago, and one or two new ones. What each text
// was found to hold is remembered (sentSpans, ruleMemo, the model's own
// cache), but every one was still unescaped, hashed several times over and
// looked up, a fifth of what a long request cost a gateway with masking on.
//
// So a message the walks went through whole and found nothing at all in is
// remembered itself, by its bytes, and passed over the next time: what
// sentSpans holds of its texts says the same, that nothing was in them.
// Anything found, whatever became of it (allowed, only warned of, an id
// after all), and the message is walked again each time.
//
// Where what is in one message changes what another is masked by, nothing
// is passed over: a request that declares a name (requestChineseNameSpans)
// is walked whole, and what a vendor signed (maskSigned, which looks for
// what the request masks elsewhere) is walked every time.

const (
	// cleanMin is how long a body is before its messages are remembered: a
	// shorter one is walked in no time.
	cleanMin = 32 << 10
	// cleanGen is how many messages a generation of cleanMemo holds; the
	// one before it is kept too.
	cleanGen = 1 << 15
	// cleanFor is how long a message is passed over, in seconds, before it
	// is walked once more: what the walks keep of its texts (sentMemo,
	// ruleMemo, the model's cache) stays in use, and is what it was.
	cleanFor = 10 * 60
)

// cleanKey is a message's bytes, under two seeds of this process, and what
// it was looked for by and the member it is in (cleanOf).
type cleanKey struct{ a, b, of uint64 }

var cleanSeeds = [3]maphash.Seed{maphash.MakeSeed(), maphash.MakeSeed(), maphash.MakeSeed()}

// cleanMemo holds the messages nothing was found in, and whether a vendor
// signed something in each.
var cleanMemo struct {
	sync.Mutex
	at       int64 // the cleanFor they are of
	cur, old map[cleanKey]bool
}

// cleanNow is the time cleanFor is counted by; a test holds it.
var cleanNow = time.Now

// resetClean forgets every message.
func resetClean() {
	cleanMemo.Lock()
	cleanMemo.cur, cleanMemo.old = nil, nil
	cleanMemo.Unlock()
}

// cleanMember says k is a member of a request whose elements, or whose
// whole value where it isn't a list, are remembered, and what the scan
// says of that member itself.
func cleanMember(k []byte) (flags uint8, ok bool) {
	switch string(k) {
	case "messages", "input", "contents", "system", "instructions", "systemInstruction", "system_instruction":
		return 0, true
	case "tools":
		return flagDefs, true
	}
	return 0, false
}

// cleanPart is one message, or a tool, or an instruction.
type cleanPart struct {
	start, end int
	key        cleanKey
	known      bool // nothing was found in it before
	signed     bool // a vendor signed something in it
	touched    bool // something was found in it now
}

// cleanList is a member's parts, body's parts[from:to]; one is the whole
// value of a member that isn't a list. The value is body[start:end].
type cleanList struct {
	name       string
	flags      uint8
	from, to   int
	one        bool
	start, end int
}

// partRun is n parts side by side in a list, first to last body[start:end].
type partRun struct{ start, end, n int }

// partsPast is what a walk needn't find again: the parts it passes over, a
// run of them at once, and where each member they are of ends. An agent sends
// its whole conversation with every request, 1,800 messages and more, all
// of them known but the last few, and each walk looked for the end of every
// one of them, up to three times.
type partsPast struct {
	runs  []partRun // in order, those ahead of the walk
	lists []cleanList
}

// over is where the parts passed over at i end, and how many they are; none
// where i isn't the first of a run. The runs before i are taken off.
func (p *partsPast) over(i int) (end, n int) {
	l := p.runs
	if len(l) == 0 || i < l[0].start {
		return i, 0
	}
	for len(l) > 0 && l[0].start < i {
		l = l[1:]
	}
	if p.runs = l; len(l) > 0 && l[0].start == i {
		return l[0].end, l[0].n
	}
	return i, 0
}

// valueEnd is where the value at i ends, when it is one the parts are of.
func (p *partsPast) valueEnd(i int) (int, bool) {
	for _, l := range p.lists {
		if l.start == i {
			return l.end, true
		}
	}
	return i, false
}

// add takes in the part el, the next of its list when more.
func (p *partsPast) add(el *cleanPart, more bool) {
	if n := len(p.runs); more && n > 0 {
		p.runs[n-1].end = el.end
		p.runs[n-1].n++
		return
	}
	p.runs = append(p.runs, partRun{el.start, el.end, 1})
}

// cleanPass is what is known of a request's messages, and what a walk of
// it finds.
type cleanPass struct {
	parts []cleanPart
	lists []cleanList
	// past are the known parts; plain those with nothing signed in them
	past, plain partsPast
	// found is set where something is found in the text a walk is at
	found bool
}

// cleanOf are body's messages and which of them are known, or nil where
// they aren't remembered: a short body, one whose members can't be told
// apart by name, a caller that doesn't say whether the model read all of
// it (Options.Unread).
func cleanOf(body []byte, o *Options) *cleanPass {
	if len(body) < cleanMin || o.at != nil ||
		(o.Model != nil || len(o.ExtraModels) > 0) && o.Unread == nil {
		return nil
	}
	p := &cleanPass{}
	if !p.split(body) || len(p.parts) == 0 {
		return nil
	}
	of := appendCleanHeader(make([]byte, 0, 512), o)
	for _, l := range p.lists {
		name := append(of, l.name...)
		if l.one {
			name = append(name, 0) // one level higher than in a list
		}
		in := maphash.Bytes(cleanSeeds[2], name)
		for i := l.from; i < l.to; i++ {
			el := &p.parts[i]
			b := body[el.start:el.end]
			el.key = cleanKey{maphash.Bytes(cleanSeeds[0], b), maphash.Bytes(cleanSeeds[1], b), in}
		}
	}
	at := cleanNow().Unix() / cleanFor
	cleanMemo.Lock()
	if cleanMemo.at != at {
		cleanMemo.at, cleanMemo.cur, cleanMemo.old = at, nil, nil
	}
	for i := range p.parts {
		el := &p.parts[i]
		if el.signed, el.known = cleanMemo.cur[el.key]; !el.known {
			if el.signed, el.known = cleanMemo.old[el.key]; el.known {
				keepClean(el) // still in use: kept past the next turnover
			}
		}
	}
	cleanMemo.Unlock()
	p.past.lists, p.plain.lists = p.lists, p.lists
	for _, l := range p.lists {
		var past, plain bool // the part before was one
		for i := l.from; i < l.to; i++ {
			el := &p.parts[i]
			if el.known {
				p.past.add(el, past)
			}
			if past = el.known; past && !el.signed {
				p.plain.add(el, plain)
			}
			plain = past && !el.signed
		}
	}
	return p
}

// appendCleanHeader appends all that what is found in a text is by, beside
// the text and its place in the request.
func appendCleanHeader(b []byte, o *Options) []byte {
	b = appendSentHeader(b, sentModel, *o)
	b = appendRuleHeader(b, dateClock().Format("2006-01-02"), o)
	for _, l := range [2][]string{o.Words, o.Allow} {
		b = strconv.AppendInt(b, int64(len(l)), 10)
		for _, w := range l {
			b = strconv.AppendQuote(append(b, 0), w)
		}
		b = append(b, 0)
	}
	for _, on := range [3]bool{o.WordsAnyCase, o.WordsWhole, o.Shape} {
		b = append(strconv.AppendBool(b, on), 0)
	}
	return b
}

// keepClean remembers el; cleanMemo is locked.
func keepClean(el *cleanPart) {
	if len(cleanMemo.cur) >= cleanGen {
		cleanMemo.old, cleanMemo.cur = cleanMemo.cur, nil
	}
	if cleanMemo.cur == nil {
		cleanMemo.cur = map[cleanKey]bool{}
	}
	cleanMemo.cur[el.key] = el.signed
}

// split finds the parts of body, an object, and says whether each is at a
// path of its own: a member written twice, or with an escape in its name,
// has paths another's look like.
func (p *cleanPass) split(body []byte) bool {
	s := byteScanner{in: body}
	i := s.ws(0)
	if i >= len(body) || body[i] != '{' {
		return false
	}
	for i = s.ws(i + 1); i < len(body) && body[i] == '"'; i = s.ws(i + 1) {
		end, esc, ok := scanStr(body, i)
		if !ok || esc {
			return false
		}
		k := body[i+1 : end-1]
		if i = s.ws(end); i >= len(body) || body[i] != ':' {
			return false
		}
		i = s.ws(i + 1)
		if flags, in := cleanMember(k); !in {
			i, ok = s.skipValue(i)
		} else if slices.ContainsFunc(p.lists, func(l cleanList) bool { return l.name == string(k) }) {
			return false
		} else {
			l := cleanList{name: string(k), flags: flags, from: len(p.parts), start: i}
			l.one = i < len(body) && body[i] != '['
			i, ok = p.list(&s, i, l.one)
			l.to, l.end = len(p.parts), i
			p.lists = append(p.lists, l)
		}
		if !ok {
			return false
		}
		if i = s.ws(i); i < len(body) && body[i] == '}' {
			return s.ws(i+1) == len(body)
		}
		if i >= len(body) || body[i] != ',' {
			return false
		}
	}
	return false
}

// list adds the elements of the list at i, or what is at i, one.
func (p *cleanPass) list(s *byteScanner, i int, one bool) (int, bool) {
	if one {
		end, ok := s.skipValue(i)
		p.parts = append(p.parts, cleanPart{start: i, end: end})
		return end, ok
	}
	i = s.ws(i + 1)
	if i < len(s.in) && s.in[i] == ']' {
		return i + 1, true
	}
	for {
		end, ok := s.skipValue(i)
		if !ok {
			return i, false
		}
		p.parts = append(p.parts, cleanPart{start: i, end: end})
		if i = s.ws(end); i >= len(s.in) {
			return i, false
		}
		switch s.in[i] {
		case ',':
			i = s.ws(i + 1)
		case ']':
			return i + 1, true
		default:
			return i, false
		}
	}
}

// asScanned says whether the scan found of the request, and of each member
// its parts are in, what cleanMember says of it: the flags a part was
// walked under before are then those it has now, its own being in its
// bytes.
func (p *cleanPass) asScanned(ri *rootIndex) bool {
	if ri.rootFlags != 0 {
		return false
	}
	for _, l := range p.lists {
		if ri.exact[l.name] != l.flags {
			return false
		}
	}
	return true
}

// touch marks the part at is in: something was found there.
func (p *cleanPass) touch(at int) {
	p.found = false
	i, ok := slices.BinarySearchFunc(p.parts, at, func(el cleanPart, at int) int { return el.start - at })
	if !ok {
		i--
	}
	if i >= 0 && at < p.parts[i].end {
		p.parts[i].touched = true
	}
}

// keep remembers the parts nothing was found in, signed being the paths of
// what the vendor signed.
func (p *cleanPass) keep(signed []string) {
	for _, path := range signed {
		name, rest, _ := strings.Cut(path, ".")
		for _, l := range p.lists {
			if l.name != name {
				continue
			}
			at := l.from
			if !l.one {
				n, _, _ := strings.Cut(rest, ".")
				i, err := strconv.Atoi(n)
				if err != nil || l.from+i >= l.to {
					break
				}
				at += i
			}
			p.parts[at].signed = true
		}
	}
	cleanMemo.Lock()
	defer cleanMemo.Unlock()
	for i := range p.parts {
		if el := &p.parts[i]; !el.known && !el.touched {
			keepClean(el)
		}
	}
}

// unread says there is some of what the model was asked of this request
// that it didn't read.
func (o *Options) unread() bool { return o.Unread != nil && o.Unread.Load() }

// touch says something was found in the text o masks.
func (o *Options) touch() {
	if o.touched != nil {
		*o.touched = true
	}
}
