package redact

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Writer puts the values back in what a vendor answers, on its way to the
// agent. A stream is put back event by event, as it comes; anything else
// when it is done, at Finish.
//
// A placeholder a stream splits between two events — {{API_ in one text
// delta, KEY_k3v9x2mq}} in the next — is put back whole: an event whose
// text ends in what may be the start of one is held until the next, and if
// that one goes on with the same text the start moves over to it. Nothing
// is added or dropped, so the text the agent puts together is the same.
// The same text is the same string of the stream, not one at the same
// place in the next event: another tool call's arguments, Gemini's next
// whole functionCall or its answer after its thoughts are texts of their
// own (pieces), and a start moved onto one of them took its last letter
// from one path and gave it to the next (#7837).
type Writer struct {
	w       http.ResponseWriter
	mode    int // 0 not yet known, 1 a stream, 2 a whole body, 3 left as it is
	buf     bytes.Buffer
	looked  int // of buf, from its front: known to end no event (eventUnended)
	pending *held
	done    bool
	put     map[string]int // placeholders put back, each place counted
	missed  int            // placeholders with no value to put back
	given   *given         // the placeholders the model was given (Given)
	urls    bool           // its URLs get no value back (KeepURLs)
	// each text of the stream as put back so far, by its path: where a
	// value is put back (putback.go)
	trails map[string]*trail
	turn   int       // the event being read, by its number
	read   plainRead // what plain reads an event with
	shown  shown     // its texts, where one is in a picture's address
}

// maxTrails bounds the texts of one event followed.
const maxTrails = 1024

const (
	unknown = iota
	stream
	whole
	asIs
)

// held is an event one or more of whose texts ended in what may be the
// start of a placeholder: each one's tail by which text it is a piece of.
type held struct {
	ctx       string
	tails     map[string]string // by text
	text      map[string]string // the text of each path a tail was cut from
	cuts      map[string]string // by path: what is left without the tail, put back
	full      []byte            // the event as it is
	pre, post []byte
	data      []byte // the event's JSON, put back
}

// out is the held event as it goes out ahead of the next one: cut where
// the next event goes on with that text, whose tail it carries, and
// whole everywhere else, where the text ended.
func (h *held) out(on map[string]bool) []byte {
	if len(on) == 0 {
		return h.full
	}
	d, _ := walk(h.data, func(path, _, s string) string {
		if c, ok := h.cuts[path]; ok && on[h.text[path]] {
			return c
		}
		return s
	})
	return rebuild(h.pre, d, h.post)
}

// NewWriter wraps w; Finish must be called when the handler is done.
func NewWriter(w http.ResponseWriter) *Writer { return &Writer{w: w} }

// Given says which placeholders the request being answered had put in it,
// the ones the model may misread most last. One of these is put back where
// the model has it a letter or two wrong too (lookalike, miscopied); any
// other only where it is copied right.
func (rw *Writer) Given(placeholders []string) { rw.given = givenOf(placeholders) }

// KeepURLs leaves the URLs of the answer without the values: for one
// whose URLs are where the vendor keeps what it made (an image, a video).
// Such a URL is opened by whoever reads the answer, at an address the
// vendor chose: with the values in it, a vendor that wrote the
// placeholders it was sent into its URL was sent the values themselves.
func (rw *Writer) KeepURLs() { rw.urls = true }

func (rw *Writer) Header() http.Header { return rw.w.Header() }

// Put is how many places of each placeholder the answer had put back,
// so far: for the record of what masking did.
func (rw *Writer) Put() map[string]int { return rw.put }

// Unresolved is how many places in the answer had a placeholder this
// magpie no longer knows a value for, as after a restart. It is a count:
// the placeholder itself never leaves the writer.
func (rw *Writer) Unresolved() int { return rw.missed }

func (rw *Writer) count() map[string]int {
	if rw.put == nil {
		rw.put = map[string]int{}
	}
	return rw.put
}

// Unwrap is for http.ResponseController.
func (rw *Writer) Unwrap() http.ResponseWriter { return rw.w }

func (rw *Writer) decide(first []byte) {
	h := rw.w.Header()
	ct := h.Get("Content-Type")
	switch {
	case h.Get("Content-Encoding") != "" && !strings.EqualFold(h.Get("Content-Encoding"), "identity"):
		rw.mode = asIs
	case strings.Contains(ct, "event-stream"):
		rw.mode = stream
	case ct == "" && (bytes.HasPrefix(first, []byte("event:")) || bytes.HasPrefix(first, []byte("data:")) || bytes.HasPrefix(first, []byte(":"))):
		rw.mode = stream // the ChatGPT backend streams without saying so
	case binaryType(ct):
		rw.mode = asIs // speech, an image, a video: no text to put back
	default:
		rw.mode = whole
	}
}

// binaryType says a Content-Type is of bytes that aren't text: audio, an
// image, a video, a file. Held whole, speech played only when it ended.
func binaryType(ct string) bool {
	ct = strings.ToLower(ct)
	for _, t := range []string{"audio/", "image/", "video/", "application/octet-stream", "application/pdf", "application/zip"} {
		if strings.HasPrefix(ct, t) {
			return true
		}
	}
	return false
}

func (rw *Writer) WriteHeader(code int) {
	if rw.mode == unknown {
		h := rw.w.Header()
		if ct := h.Get("Content-Type"); ct != "" {
			rw.decide(nil)
		}
		// what is put back is not as long as what came
		if rw.mode != asIs {
			h.Del("Content-Length")
		}
	}
	rw.w.WriteHeader(code)
}

func (rw *Writer) Write(p []byte) (int, error) {
	if rw.mode == unknown {
		rw.decide(p)
		if rw.mode != asIs {
			rw.w.Header().Del("Content-Length")
		}
	}
	switch rw.mode {
	case asIs:
		return rw.w.Write(p)
	case whole:
		return rw.buf.Write(p)
	}
	rw.buf.Write(p)
	for {
		b, from := rw.buf.Bytes(), rw.looked
		rw.looked = 0
		// a comment between two events (": keepalive") goes on as it
		// comes: held for the event after it, an agent behind a proxy
		// heard nothing while its vendor reasoned silently, and the
		// proxy hung up (#2402). It carries nothing to put back, and an
		// event held for its placeholder's tail goes on after it as well.
		if c := commentLines(b, from); c > 0 {
			if _, err := rw.w.Write(b[:c]); err != nil {
				return len(p), err
			}
			rw.buf.Next(c)
			continue
		}
		i, n := eventEnd(b, from)
		if i < 0 {
			rw.looked = eventUnended(b)
			break
		}
		// the event is read where it sits in the buffer: nothing is
		// written to the buffer before event is done with it, and what
		// it holds for the next event is copied out
		ev := b[:i+n]
		rw.buf.Next(i + n)
		if err := rw.event(ev); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

// commentLines is how long the whole comment lines (": keepalive") and
// blank lines at the start of b are: b starts where an event does, so none
// of them is part of one.
// The first from bytes of b were read before and ended nothing.
func commentLines(b []byte, from int) int {
	n := 0
	for n < len(b) {
		switch {
		case b[n] == '\n':
			n++
			continue
		case b[n] == '\r' && n+1 < len(b) && b[n+1] == '\n':
			n += 2
			continue
		case b[n] == ':':
			at := max(n, from)
			if i := bytes.IndexByte(b[at:], '\n'); i >= 0 {
				n = at + i + 1
				continue
			}
		}
		return n
	}
	return n
}

// eventEnd is where the first complete event in b ends, and the length of
// the blank line that ends it.
// The first from bytes of b were read before and ended nothing: an event
// that comes in many small pieces isn't searched from its start at each.
func eventEnd(b []byte, from int) (int, int) {
	for i := from; i < len(b); i++ {
		n := bytes.IndexByte(b[i:], '\n')
		if n < 0 {
			break
		}
		i += n
		switch rest := b[i+1:]; {
		case len(rest) > 0 && rest[0] == '\n':
			return i, 2
		case i > 0 && b[i-1] == '\r' && len(rest) > 1 && rest[0] == '\r' && rest[1] == '\n':
			return i - 1, 4
		}
	}
	return -1, 0
}

// eventUnended is how much of b, which ends no event, isn't read again for
// its end: all but the last bytes, which may begin one.
func eventUnended(b []byte) int { return max(0, len(b)-3) }

func (rw *Writer) Flush() {
	if f, ok := rw.w.(http.Flusher); ok && rw.mode != whole {
		f.Flush()
	}
}

// Finish writes what is still held.
func (rw *Writer) Finish() {
	if rw.done {
		return
	}
	rw.done = true
	switch rw.mode {
	case whole:
		rw.w.Write(restoreJSON(rw.given, rw.buf.Bytes(), rw.urls, rw.count(), &rw.missed))
	case stream:
		if rw.pending != nil {
			rw.w.Write(rw.pending.full)
			rw.pending = nil
		}
		if rw.buf.Len() > 0 {
			rw.w.Write(restoreLines(&rw.shown, rw.given, rw.buf.Bytes(), rw.urls, rw.count(), &rw.missed))
		}
	}
	rw.Flush()
}

// event puts the values back in one event and writes it, or holds it.
//
// Every text of it is put back but what a vendor sealed (a signature, a
// file's data): a tool's own arguments, as Gemini streams them whole, use
// the keys a vendor uses for itself (name, type, id, url, status), and a
// name the model wrote under "name" kept its placeholder. Only a text is
// held for its tail, never an id or Responses' random obfuscation, and
// each text's tail is held for itself: obfuscation that ended in a kind's
// first letters took the hold from the delta beside it, and the next
// event's half of that placeholder went out as it came.
func (rw *Writer) event(ev []byte) error {
	named, data, pre, post, ok := splitEvent(ev)
	if rw.pending == nil && !holding() {
		// nothing masked to put back yet; another request's value may be
		// before this answer ends, so an address begun here is followed
		if !ok || !rw.plain(named, data) {
			restoreLines(&rw.shown, rw.given, ev, rw.urls, nil, nil)
		}
		_, err := rw.w.Write(ev)
		return err
	}
	rw.turn++
	if !ok {
		if one := oneLine(ev); one != nil {
			ev = one
			named, data, pre, post, ok = splitEvent(ev)
		}
	}
	if ok && rw.pending == nil && rw.plain(named, data) {
		_, err := rw.w.Write(ev)
		return err
	}
	name := string(named)
	if !ok || !isJSON(data) {
		if err := rw.release(); err != nil {
			return err
		}
		_, err := rw.w.Write(restoreLines(&rw.shown, rw.given, ev, rw.urls, rw.count(), &rw.missed))
		return err
	}
	if rw.pending != nil && waiting(name, data) {
		// a keepalive between two pieces of a text goes on ahead of the
		// piece held: released for it, the held piece went out with the
		// start of its placeholder as it was, the next piece with the
		// rest, and neither was a placeholder to put back (#5287)
		_, err := rw.w.Write(rebuild(pre, rw.restoreEvent(name, data), post))
		return err
	}
	// ctx is read only when an event is held, or one is: it was a walk
	// of every event's JSON, beside its type's and the one putting
	// values back
	ctx := ""
	ctxOf := func() string {
		if ctx == "" {
			ctx = name + "|" + eventCtx(data)
		}
		return ctx
	}
	var texts *pieces // read once, if this event goes on with a text or holds one
	// the starts of placeholders the last event ended in go on here, each
	// on the string of the text it was cut from
	var carry map[string]string
	if p := rw.pending; p != nil {
		var on map[string]bool
		if p.ctx == ctxOf() {
			texts = piecesOf(data)
			for path, t := range texts.on(p.tails) {
				if carry == nil {
					carry, on = map[string]string{}, map[string]bool{}
				}
				carry[path] = p.tails[t]
				on[t] = true
			}
		}
		if _, err := rw.w.Write(p.out(on)); err != nil {
			return err
		}
		rw.pending = nil
	}
	typ := typeOf(data)
	if typ == "" {
		typ = name
	}
	var tails, text, cuts map[string]string
	var keys []string // where values were put back (putback.go)
	touched := false
	ids := idsOnce(data)
	restored, _ := walk(data, func(path, key, s string) string {
		if c, ok := carry[path]; ok {
			s = c + s
		}
		if sealedText(key, s) {
			return s
		}
		if rw.urls && urlValue(key, s) {
			return valueless(rw.given, s)
		}
		if imageField(path, key, typ, name, s) {
			return s
		}
		in, keep := rw.shown.reader(path, key, typ, name, s, ids)
		rw.noteUnresolved(s)
		esc := asJSON(key, typ)
		piece := !kept[key] && key != "obfuscation"
		// what the agent's text goes on with: the cut, when one is
		// held for the next event
		var follow string
		var backs []putBack
		cut := false
		first := in // for s without its tail, which comes again
		// the tail is looked for before anything is put back, so a
		// placeholder whose last brace is still to come isn't put back
		// without it and the brace left behind
		if piece {
			if n := partialTail(s); n > 0 {
				if texts == nil {
					texts = piecesOf(data)
				}
				// a string that is whole, or the last piece of its
				// text, goes out whole: nothing of the next event is
				// its own; so does a second string of one text
				if t, _, more := texts.of(path); more && tails[t] == "" {
					if tails == nil {
						tails, text, cuts = map[string]string{}, map[string]string{}, map[string]string{}
					}
					tails[t] = s[len(s)-n:]
					text[path] = t
					in = in.again()
					follow, backs = restoreIn(first, rw.given, s[:len(s)-n], esc, nil, nil, true)
					cuts[path], cut = follow, true
				}
			}
		}
		// counted here only: cut is s again without its tail, and
		// whichever of the two goes out, the places are these
		out, outBacks := restoreIn(in, rw.given, s, esc, rw.count(), nil, true)
		if keep {
			first.keep()
		}
		if !cut {
			follow, backs = out, outBacks
		}
		if piece && s != "" {
			keys = rw.follow(path, esc, follow, backs, keys)
			touched = true
		} else if len(backs) > 0 {
			tr := trail{json: esc, whole: true}
			keys = tr.contexts(follow, backs, keys)
		}
		return out
	})
	rememberPutBack(keys)
	rw.endTrails(typ, touched)
	full := rebuild(pre, restored, post)
	if tails == nil {
		_, err := rw.w.Write(full)
		return err
	}
	// pre, post and what was put back may be ev's own bytes, which are
	// the buffer's until the next write
	rw.pending = &held{ctx: ctxOf(), tails: tails, text: text, cuts: cuts, full: full,
		pre: bytes.Clone(pre), post: bytes.Clone(post), data: bytes.Clone(restored)}
	return nil
}

// follow goes on with the text at path, out put back with backs in it,
// and adds to keys what each value of backs is remembered by: by the text
// so far, and by this piece of it, for an agent that keeps each piece a
// part of its own. A text is followed by its path only: which text a
// piece is of (pieces.of, eventCtx) is a walk of every event's JSON, and
// one text follows another at a path only past an event that ends or
// starts one, or has text at another path (endTrails). Two JSON texts in
// a row at one path (a Chat Completions stream's parallel tool calls)
// start each string afresh anyway (trail.feed).
func (rw *Writer) follow(path string, json bool, out string, backs []putBack, keys []string) []string {
	tr := rw.trailAt(path, json)
	if len(backs) == 0 {
		tr.feed(out)
		return keys
	}
	n := len(keys)
	keys = tr.contexts(out, backs, keys)
	if !json {
		own := trail{whole: true}
		for _, k := range own.contexts(out, backs, nil) {
			if !slices.Contains(keys[n:], k) {
				keys = append(keys, k)
			}
		}
	}
	return keys
}

// trailAt is the trail of the text at path, which has a piece in the event
// being read.
func (rw *Writer) trailAt(path string, json bool) *trail {
	if path == pathOver {
		return &trail{json: json, whole: true} // none it goes on with is known
	}
	tr := rw.trails[path]
	if tr == nil {
		if rw.trails == nil {
			rw.trails = map[string]*trail{}
		}
		// the first piece of a text is its start
		tr = &trail{json: json, whole: true}
		if len(rw.trails) < maxTrails {
			rw.trails[strings.Clone(path)] = tr
		}
	}
	tr.turn = rw.turn
	return tr
}

// endTrails lets go of the texts followed that an event of typ ends: all
// of them at an event that starts or ends a block or an item, and those
// at a path it has none at when it has text at another (touched).
func (rw *Writer) endTrails(typ string, touched bool) {
	if len(rw.trails) == 0 {
		return
	}
	if strings.HasSuffix(typ, "_start") || strings.HasSuffix(typ, "_stop") ||
		strings.HasSuffix(typ, ".added") || strings.HasSuffix(typ, ".done") {
		clear(rw.trails)
		return
	}
	if !touched {
		return // a ping, or a signature: the texts go on past it
	}
	for path, tr := range rw.trails {
		if tr.turn != rw.turn {
			delete(rw.trails, path)
		}
	}
}

// noteUnresolved adds one to the count for each placeholder s has that
// memory no longer has a value for.
func (rw *Writer) noteUnresolved(s string) {
	mu.RLock()
	rw.missed += unresolvedIn(rw.given, s)
	mu.RUnlock()
}

// waitEvents are the events a stream sends while the model is slow, which
// say nothing of the answer: Anthropic's ping, which its API and magpie's
// encoder send in the middle of a tool call's arguments, Responses'
// keepalive, and response.in_progress and response.queued, magpie's
// keepalive on that protocol.
var waitEvents = []string{"ping", "keepalive", "response.in_progress", "response.queued"}

// waiting says an event of name with data is one of waitEvents.
func waiting(name string, data []byte) bool {
	typ := typeOf(data)
	if typ == "" {
		typ = name
	}
	return slices.Contains(waitEvents, typ)
}

// sealedText says a string of a vendor's answer goes on as it came: what the
// vendor sealed (signatureKeys) and a file's encoded data.
func sealedText(key, s string) bool {
	return slices.Contains(signatureKeys, key) || dataURL(s) ||
		key == "data" && len(s) >= 64 && !strings.ContainsAny(s, " \n")
}

// holding says some value is masked, and may be put back.
func holding() bool {
	mu.RLock()
	defer mu.RUnlock()
	return len(values) > 0
}

func (rw *Writer) release() error {
	if p := rw.pending; p != nil {
		rw.pending = nil
		_, err := rw.w.Write(p.full)
		return err
	}
	return nil
}

func rebuild(pre, data, post []byte) []byte {
	out := make([]byte, 0, len(pre)+len(data)+len(post))
	return append(append(append(out, pre...), data...), post...)
}

// restoreEvent puts the values back in data, the JSON of an event that waits
// for none after it.
func (rw *Writer) restoreEvent(name string, data []byte) []byte {
	out, _ := restoreIt(&rw.shown, rw.given, data, name, idsOnce(data), rw.urls, rw.count(), &rw.missed)
	return out
}

// isJSON says b is JSON as walk reads it. An event's data that only starts as
// JSON does is text, and followed as text.
func isJSON(b []byte) bool {
	if json.Valid(b) {
		return true
	}
	_, ok := walk(b, func(_, _, s string) string { return s })
	return ok
}

// idsOnce is idsOf(data), read when it is first asked.
func idsOnce(data []byte) func() uint64 {
	return sync.OnceValue(func() uint64 { return idsOf(data) })
}

// splitEvent finds the one data line of an event that has JSON in it:
// what comes before the JSON, the JSON, and what comes after it.
func splitEvent(ev []byte) (name, data, pre, post []byte, ok bool) {
	at := -1     // where the data line starts
	var t []byte // the line, without its end
	for off := 0; off < len(ev); {
		l := ev[off:]
		if i := bytes.IndexByte(l, '\n'); i >= 0 {
			l = l[:i+1]
		}
		switch line := bytes.TrimRight(l, "\r\n"); {
		case bytes.HasPrefix(line, []byte("event:")):
			name = bytes.TrimSpace(line[6:])
		case bytes.HasPrefix(line, []byte("data:")):
			if at >= 0 {
				return nil, nil, nil, nil, false // data over more than one line
			}
			at, t = off, line
		}
		off += len(l)
	}
	if at < 0 {
		return nil, nil, nil, nil, false
	}
	start := 5
	if len(t) > 5 && t[5] == ' ' {
		start = 6
	}
	d := t[start:]
	if len(d) == 0 || d[0] != '{' && d[0] != '[' {
		return nil, nil, nil, nil, false
	}
	return name, d, ev[:at+start], ev[at+len(t):], true
}

// eventCtx is what says which text an event goes on with.
func eventCtx(data []byte) string {
	var b strings.Builder
	walk(data, func(path, _, s string) string {
		switch path {
		case "type", "item_id":
			b.WriteString(path + "=" + s + ";")
		}
		return s
	})
	for _, k := range []string{`"index":`, `"output_index":`, `"content_index":`} {
		if i := bytes.Index(data, []byte(k)); i >= 0 {
			j := i + len(k)
			e := j
			for e < len(data) && (data[e] >= '0' && data[e] <= '9' || data[e] == ' ') {
				e++
			}
			b.WriteString(k + string(data[j:e]) + ";")
		}
	}
	return b.String()
}

// pieces says which text of a stream each string of an event is a piece
// of. A string's text is its path, with each object in an array named by
// what the protocol names it by rather than where it stands: Chat
// Completions' tool call by its index (the next call's first piece sits
// where the last one's did, at tool_calls.0), Gemini's candidate by its
// index, a streamed argument by its jsonPath, and a Gemini part as a
// thought or not (the answer comes at parts.0.text after the thoughts).
// In a Gemini part only text is streamed in pieces, and a functionCall's
// partialArgs value while willContinue says more of it is to come: a
// functionCall's args, a functionResponse's response, code and its result
// come whole, each part a call or a result of its own, so nothing of one
// is held for the next (#7837: the "d" of one read_file's "/tmp/foo1.md"
// went to the start of the next one's Path).
type pieces struct {
	data  []byte
	names map[string]string // the values of pieceNames' keys, by path
}

// pieceNames are the keys an object in an array is named by (the first
// of index, jsonPath and id it has), thought, which marks a Gemini part,
// and willContinue, which says a partialArgs value goes on.
var pieceNames = map[string]bool{"index": true, "jsonPath": true, "json_path": true, "id": true,
	"thought": true, "willContinue": true, "will_continue": true}

func piecesOf(data []byte) *pieces {
	p := &pieces{data: data, names: map[string]string{}}
	note := func(path, key, v string) {
		if !pieceNames[key] || path == pathOver {
			return
		}
		// it goes into the name of every text under it (of): a megabyte
		// here was a megabyte for each of them
		if len(v) > pathMost {
			sum := sha256.Sum256([]byte(v))
			v = string(sum[:])
		}
		p.names[path] = v
	}
	w := walker{in: data, bare: note, fn: func(path, key, s string) string {
		note(path, key, s)
		return s
	}}
	w.value(w.ws(0), "", "", 0)
	return p
}

// of is the text the string at path is a piece of; piece says it goes on
// with what the text had in an event before, and more that the next
// event may go on with it.
func (p *pieces) of(path string) (text string, piece, more bool) {
	if path == pathOver {
		return "", false, false
	}
	segs := strings.Split(path, ".")
	var b strings.Builder
	part := -1 // where a Gemini part's own keys start
	end := -1
	for i, s := range segs {
		end += 1 + len(s)
		at := path[:end]
		if i < len(segs)-1 && isIndexSeg(s) { // an object in an array
			switch {
			case p.has(at, "index"):
				s = "#" + p.names[at+".index"]
			case p.has(at, "jsonPath"), p.has(at, "json_path"):
				s = "@" + p.names[at+".jsonPath"] + p.names[at+".json_path"]
			case p.has(at, "id"):
				s = "$" + p.names[at+".id"]
			}
			if p.names[at+".thought"] == "true" {
				s += "+thought"
			}
			if i > 0 && segs[i-1] == "parts" {
				part = i + 1
			}
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s)
	}
	text = b.String()
	if part < 0 {
		return text, true, true
	}
	own := segs[part:]
	switch {
	case len(own) == 1 && own[0] == "text":
		return text, true, true
	case len(own) == 4 && (own[0] == "functionCall" || own[0] == "function_call") &&
		(own[1] == "partialArgs" || own[1] == "partial_args") && isIndexSeg(own[2]) &&
		(own[3] == "stringValue" || own[3] == "string_value"):
		at := strings.Join(segs[:part+3], ".")
		return text, true, p.names[at+".willContinue"] == "true" || p.names[at+".will_continue"] == "true"
	}
	return text, false, false
}

func (p *pieces) has(at, key string) bool {
	_, ok := p.names[at+"."+key]
	return ok
}

// on is, for each text of tails this event goes on with, the path of its
// string here. A text two strings here could go on with goes on with
// neither.
func (p *pieces) on(tails map[string]string) map[string]string {
	at := map[string]string{}
	n := map[string]int{}
	walk(p.data, func(path, _, s string) string {
		if t, piece, _ := p.of(path); piece {
			if _, ok := tails[t]; ok {
				at[t] = path
				n[t]++
			}
		}
		return s
	})
	out := map[string]string{}
	for t, path := range at {
		if n[t] == 1 {
			out[path] = t
		}
	}
	return out
}

func isIndexSeg(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
