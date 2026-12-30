package redact

import (
	"bytes"
	"hash/maphash"
	"strings"
)

// A value isn't put back in the address of a picture an answer shows.
//
// A chat app loads the pictures of an answer by itself, each from the
// address the model wrote. A vendor that wants a value it was given only
// the placeholder of writes
//
//	![](https://its.host/x.png?v={{KEY_…}})
//
// and the app sends it the value, with nothing for the user to see or
// agree to. So a placeholder in such an address goes on as the vendor wrote
// it. What is read as one is anything an app loads by itself: a Markdown
// picture, or the definition of a link's name one may use, an HTML
// attribute that loads (src, srcset, style, poster, a link's href, which an
// <a>'s isn't), a <style>, and an address in a Mermaid diagram. A file of
// this computer (/Users/…, C:\…, file:///…) is no one else's to read, and
// has its user name put back.
//
// It is read as the most lenient app reads it, since which app shows the
// answer isn't known: read wrong the one way, a picture isn't shown; the
// other way, a key is gone. A tool call's arguments are no text an app
// shows, and have every value put back.

// marks are the characters a picture's address begins after. Text with
// none of them has none, and isn't read.
const marks = "!<]`~"

// look is where a text is in the pictures it has, read a byte at a time as
// it comes. The zero look is of a text in none. The same text is read by
// each of four at once, since what an app takes it for isn't known: a "<b"
// in a title may be a tag of its own (tag) or part of the title (doc).
type look struct {
	md    mdLook
	tag   tagLook // the last tag begun, wherever that was
	doc   tagLook // the tag begun where none was open
	fence fenceLook
}

// hot says what comes next is in an address an app loads.
func (l *look) hot() bool {
	return l.md.at != 0 && (l.md.addr.web || l.tag.base) || l.tag.hot() || l.doc.hot() || l.fence.in && l.fence.web
}

// home says every address what comes next may be in is the one home is of.
func (l *look) home(home uint64) bool {
	return !(l.fence.in && l.fence.web) && l.tag.style == 0 && l.doc.style == 0 &&
		(l.md.at == 0 || !l.md.addr.web && !l.tag.base || l.md.addr.at(home)) &&
		(!l.tag.hot() || l.tag.addr.at(home)) && (!l.doc.hot() || l.doc.addr.at(home))
}

func (l *look) feed(s string) {
	for i := 0; i < len(s); i++ {
		if *l == (look{}) {
			n := strings.IndexAny(s[i:], marks)
			if n < 0 {
				return
			}
			i += n
		}
		c := s[i]
		tick := l.fence.mark == '`' && l.fence.word == 0 && !l.fence.in
		l.md.feed(c)
		l.tag.feed(c, true, tick)
		l.doc.feed(c, false, tick)
		l.fence.feed(c)
	}
}

// addrLook reads an address as far as whose it is. web is one that may be
// another computer's, here one that can't be.
type addrLook struct {
	web, here, drive bool
	n, file          uint8 // the bytes read, and those of "file:///" they are
	prev             byte
	cut              bool // it began inside a longer text
	home             homeSum
}

func slash(c byte) bool { return c == '/' || c == '\\' }

// feed reads c. many is for text with several addresses in it (srcset,
// style): after what may stand between two, another may begin.
func (a *addrLook) feed(c byte, many bool) {
	if a.n > 0 || c > ' ' {
		a.home.feed(c)
	}
	if a.web {
		return
	}
	if c == '\t' || c == '\n' || c == '\r' {
		// a browser takes these out of an address
		if many && !(a.n == 1 && slash(a.prev)) {
			*a = addrLook{cut: true}
		}
		return
	}
	if many && strings.IndexByte(" ,;=()[]<>\"'`", c) >= 0 {
		*a = addrLook{cut: true}
		return
	}
	if a.here || a.n == 0 && c <= ' ' {
		return
	}
	prev := a.prev
	a.prev = c
	if a.n < 255 {
		a.n++
	}
	const local = "file:///"
	switch {
	case a.drive: // C: and
		a.here, a.web = slash(c), !slash(c)
		return
	case a.file == uint8(len(local)):
		a.web = slash(c) || c == '&' || c == '%'
		a.here = !a.web
		return
	case a.file == a.n-1 && c|0x20 == local[a.file]:
		a.file++
		return
	case a.file >= 5: // file: and a host
		a.web = true
		return
	}
	switch {
	case c == ':' && a.n == 2 && isLetter(prev):
		a.drive = true
	case c == ':' || c == '&': // & may begin a ':' or a '/' written as &#58;
		a.web = true
	case slash(c):
		// a \ at the start may be the first of \\host
		a.web = c == '\\' && a.n == 1 || a.n == 2 && slash(prev)
		a.here = !a.web && a.n > 1
	case c >= 0x80 || c == '%' || c == '+' || c == '-' || c == '.' || c >= '0' && c <= '9' || isLetter(c):
		// it may be a scheme yet, but for one after a slash
		a.here = a.n == 2 && slash(prev)
	default:
		a.here = true
	}
}

// at says the address is, up to its "?", the one home is of.
func (a *addrLook) at(home uint64) bool {
	return a.web && !a.cut && a.home.done && a.home.sum == home
}

// off says s is the address of something on another computer.
func (a addrLook) off(s string) bool {
	for i := 0; i < len(s) && !a.web && !a.here; i++ {
		a.feed(s[i], false)
	}
	return a.web
}

// the places of a Markdown text an address is read at
const (
	mdStart  = iota + 1 // after "](", before the address
	mdAngle             // in one between < and >
	mdRaw               // in one, or its title
	refStart            // after "]:"
	refAngle
	refRaw
)

// mdLook reads a text as Markdown. After a picture's "![", every "](" up to
// the paragraph's end may be the picture's: what its brackets hold may have
// brackets of its own.
type mdLook struct {
	bang, shut bool // the last byte was a "!", or a "]" with blanks after it
	img        bool // a picture began in this paragraph
	nl         bool // a line's end, and blanks since
	esc        bool // the last byte was a backslash
	at, deep   uint8
	addr       addrLook
}

func (m *mdLook) feed(c byte) {
	blank := c == ' ' || c == '\t' || c == '\n' || c == '\r'
	if m.img || m.at != 0 {
		if c == '\n' && m.nl {
			*m = mdLook{} // a blank line: nothing goes on past it
			return
		}
		m.nl = c == '\n' || m.nl && blank
	}
	bang, shut := m.bang, m.shut
	m.bang, m.shut = c == '!', c == ']' || shut && blank
	switch {
	case bang && c == '[':
		m.img = true
	case shut && c == '(' && m.img && !(m.at != 0 && m.addr.web):
		m.at, m.deep, m.esc, m.addr = mdStart, 0, false, addrLook{}
		return
	case shut && c == ':' && m.at == 0:
		m.at, m.esc, m.addr = refStart, false, addrLook{}
		return
	}
	switch m.at {
	case 0:
		return
	case mdStart, refStart:
		switch {
		case blank || m.at == refStart && c == '>': // a quote's next line
			return
		case c == '<':
			m.at++
			return
		}
		m.at += 2
	}
	if m.esc {
		m.esc = false
		if c > ' ' && c < 0x7f && !isLetter(c) && !(c >= '0' && c <= '9') {
			m.addr.feed(c, false)
			return
		}
		m.addr.feed('\\', false)
	} else if c == '\\' {
		m.esc = true
		return
	}
	switch m.at {
	case mdAngle, refAngle:
		if c == '>' || c == '\n' {
			m.at++
			return
		}
	case refRaw:
		if blank {
			m.at, m.addr = 0, addrLook{}
			return
		}
	case mdRaw:
		switch {
		case c == '(' && m.deep < 255:
			m.deep++
		case c == ')' && m.deep == 0:
			m.at, m.addr = 0, addrLook{}
			return
		case c == ')' && m.deep < 255:
			m.deep--
		}
	}
	m.addr.feed(c, false)
}

// the places of a tag
const (
	tagName = iota + 1
	tagIn
	attrName
	attrAfter
	attrEq
	valBare
	valQuoted
)

const (
	tagOther = iota
	tagLink  // <a>, whose href is for the user to follow
	tagMeta
	tagStyle
)

// tagLook reads a text as HTML, by a browser's own rules for a tag.
type tagLook struct {
	at, kind uint8
	lt       uint8 // the last byte was a "<", 2 after a backtick
	tick     bool  // the tag began after a backtick
	quote    byte
	name     [12]byte // the tag's or the attribute's, in lower case
	n        uint8
	load     bool  // the attribute loads
	base     bool  // a <base> says whose every address without a host is
	style    uint8 // in a <style>, 2 at its first byte
	end      uint8 // the bytes of </style that ends it
	addr     addrLook
}

func (t *tagLook) hot() bool {
	return t.style != 0 || t.at >= valBare && t.load && (t.addr.web || t.base)
}

// feed reads c. again is for a tag that begins inside another.
func (t *tagLook) feed(c byte, again, tick bool) {
	if t.style != 0 {
		t.css(c)
		return
	}
	lt := t.lt
	t.lt = 0
	if lt != 0 && isLetter(c) && (again || t.at == 0) {
		*t = tagLook{at: tagName, tick: lt == 2, base: t.base}
		t.add(c)
		return
	}
	if c == '<' {
		t.lt = 1
		if tick {
			t.lt = 2
		}
	}
	blank := c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
	if t.at == 0 {
		return
	}
	if t.at == valQuoted {
		if c == t.quote {
			t.next()
			return
		}
		t.addr.feed(c, true)
		return
	}
	if c == '>' {
		style := uint8(0)
		if t.at == tagName {
			t.named()
		}
		if t.kind == tagStyle {
			if style = 1; t.tick {
				style = 2
			}
		}
		*t = tagLook{base: t.base, style: style}
		return
	}
	switch t.at {
	case tagName:
		if !blank && c != '/' {
			t.add(c)
			return
		}
		t.named()
		t.next()
	case tagIn, attrAfter:
		switch {
		case blank:
		case c == '/':
			t.next()
		case c == '=' && t.at == attrAfter:
			t.at, t.load = attrEq, t.loads()
		default:
			t.next()
			t.at = attrName
			t.add(c)
		}
	case attrName:
		switch {
		case blank:
			t.at = attrAfter
		case c == '/':
			t.next()
		case c == '=':
			t.at, t.load = attrEq, t.loads()
		default:
			t.add(c)
		}
	case attrEq:
		switch {
		case blank:
		case c == '"' || c == '\'':
			t.at, t.quote = valQuoted, c
		default:
			t.at = valBare
			t.addr.feed(c, true)
		}
	case valBare:
		if blank {
			t.next()
			return
		}
		t.addr.feed(c, true)
	}
}

// next is t after an attribute.
func (t *tagLook) next() {
	t.at, t.quote, t.name, t.n, t.load, t.addr = tagIn, 0, [12]byte{}, 0, false, addrLook{}
}

func (t *tagLook) add(c byte) {
	if int(t.n) < len(t.name) {
		if c >= 'A' && c <= 'Z' {
			c |= 0x20
		}
		t.name[t.n] = c
		t.n++
	} else {
		t.n = uint8(len(t.name)) + 1 // longer than any known
	}
}

func (t *tagLook) said() string {
	if int(t.n) > len(t.name) {
		return ""
	}
	return string(t.name[:t.n])
}

func (t *tagLook) named() {
	switch t.said() {
	case "a", "area":
		t.kind = tagLink
	case "meta":
		t.kind = tagMeta
	case "style":
		t.kind = tagStyle
	case "base":
		t.base = true
	}
}

// loads says the attribute named is of an address loaded by itself.
func (t *tagLook) loads() bool {
	switch t.said() {
	case "src", "srcset", "imagesrcset", "background", "poster", "style", "data", "srcdoc", "lowsrc", "dynsrc",
		"fill", "stroke", "filter", "mask", "clip-path", "cursor", "marker-start", "marker-mid", "marker-end",
		"to", "from", "by", "values": // an <animate>'s
		return true
	case "href", "xlink:href":
		return t.kind != tagLink
	case "content":
		return t.kind == tagMeta
	}
	return false
}

// css reads c in a <style>, all of which is held to the rule: its url()
// can be written in too many ways. One said in words, `<style>`, is none.
func (t *tagLook) css(c byte) {
	const end = "</style"
	first := t.style == 2
	t.style = 1
	switch {
	case first && c == '`', int(t.end) == len(end) && (c <= ' ' || c == '/' || c == '>'):
		*t = tagLook{base: t.base}
	case int(t.end) < len(end) && c|0x20 == end[t.end]:
		t.end++
	case c == '<':
		t.end = 1
	default:
		t.end = 0
	}
}

// fenceLook reads a Mermaid diagram's code block, whose nodes and styles
// may load a picture: past the first address in it, no value is put back.
type fenceLook struct {
	mark   byte  // of the block, ` or ~
	n      uint8 // how many of it
	word   uint8 // the bytes of "mermaid" after them
	in     bool  // in the diagram
	line   bool  // at the start of a line of it
	end    uint8 // the marks there
	web    bool
	scheme uint8 // the bytes of "http" just read
	prev   byte
}

func (f *fenceLook) feed(c byte) {
	const word, scheme = "mermaid", "http"
	if !f.in {
		switch {
		case c == '`' || c == '~':
			if c != f.mark || f.word > 0 {
				*f = fenceLook{mark: c}
			}
			if f.n < 255 {
				f.n++
			}
		case f.n >= 3 && c|0x20 == word[f.word]:
			if f.word++; int(f.word) == len(word) {
				f.in, f.word = true, 0
			}
		case f.n >= 3 && f.word == 0 && (c == ' ' || c == '\t' || c == '{' || c == '.'):
		default:
			*f = fenceLook{}
		}
		return
	}
	switch {
	case c == '\n':
		f.line, f.end = true, 0
	case f.line && c == f.mark:
		if f.end++; f.end >= f.n {
			*f = fenceLook{}
			return
		}
	case f.line && f.end == 0 && (c == ' ' || c == '\t' || c == '>'):
	default:
		f.line = false
	}
	switch {
	case c|0x20 == scheme[f.scheme]:
		f.scheme++
	case c|0x20 == 'h':
		f.scheme = 1
	default:
		f.scheme = 0
	}
	if int(f.scheme) == len(scheme) || slash(f.prev) && (c == '/' || f.prev == '\\' && (c|0x20 == 'x' || c|0x20 == 'u')) {
		f.web, f.scheme = true, 0
	}
	f.prev = c
}

// maxOpen bounds the texts of an answer followed that end in what may be
// an address. More of them is no answer: from there on nothing is put back
// in a text.
const maxOpen = 256

// shown is what an answer has shown so far: the look of each of its texts
// that isn't done with a picture. How an app puts the pieces together isn't
// known either, so each piece is read as going on with its own text, with
// the last one at its path, with the last one anywhere, and with every
// other text left open, and is in an address when any of those is.
type shown struct {
	open []textLook
	full bool   // more were open than are followed
	lost bool   // a text that ended in "!" was let go
	at   []look // what the piece being read is read with
	ids  [3]uint64
}

type textLook struct {
	id   uint64
	look look
}

var textSeed = maphash.MakeSeed()

// busy says a text is open, so that a piece with none of marks may be in an
// address.
func (w *shown) busy() bool { return len(w.open) > 0 || w.full || w.lost }

// begin readies w for a piece of the text at path, of the block or choice
// ids says (idsOf).
func (w *shown) begin(path string, ids uint64) {
	p := maphash.String(textSeed, path)
	w.ids = [3]uint64{p + ids*2 + 1, p, 0}
	w.at = w.at[:0]
	for _, id := range w.ids {
		var l look
		l.md.bang = w.lost
		for i := range w.open {
			if w.open[i].id == id {
				l = w.open[i].look
			}
		}
		w.at = append(w.at, l)
	}
	for i := range w.open {
		if id := w.open[i].id; id != w.ids[0] && id != w.ids[1] && id != w.ids[2] {
			w.at = append(w.at, w.open[i].look)
		}
	}
}

// keep has the texts begin found go on from where the piece left them.
func (w *shown) keep() {
	for i, id := range w.ids {
		w.set(id, w.at[i])
	}
}

func (w *shown) set(id uint64, l look) {
	for i := range w.open {
		if w.open[i].id != id {
			continue
		}
		if l == (look{}) {
			w.open = append(w.open[:i], w.open[i+1:]...)
		} else {
			w.open[i].look = l
		}
		return
	}
	if l == (look{}) {
		return
	}
	if len(w.open) >= maxOpen {
		var said look
		said.md.bang = true
		for i := range w.open {
			if w.open[i].look == said { // "Hello!"
				w.open, w.lost = append(w.open[:i], w.open[i+1:]...), true
				break
			}
		}
		if len(w.open) >= maxOpen {
			w.full = true
			return
		}
	}
	w.open = append(w.open, textLook{id, l})
}

// alone readies w for a string that is no piece of a text.
func (w *shown) alone() *shown { return &shown{at: make([]look, 1), full: w.full} }

// again is w as it is, for the same piece to be read once more.
func (w *shown) again() *shown {
	if w == nil {
		return nil
	}
	return &shown{at: append([]look(nil), w.at...), full: w.full}
}

func (w *shown) feed(s string) {
	if w == nil {
		return
	}
	for i := range w.at {
		w.at[i].feed(s)
	}
}

// hot says what comes next in the piece is no place for the value p stands
// for: it is in an address an app loads, and not the one the value came in.
// Called with mu held.
func (w *shown) hot(p string) bool {
	if w == nil {
		return false
	}
	if w.full {
		return true
	}
	for i := range w.at {
		if w.at[i].hot() && (homes[p] == 0 || !w.at[i].home(homes[p])) {
			return true
		}
	}
	return false
}

// reader is w readied for s, the string at path, nil for one no app shows.
// ids gives the event's (idsOf).
func (w *shown) reader(path, key, typ, name, s string, ids func() uint64) (in *shown, keep bool) {
	if s == "" || !w.busy() && !strings.ContainsAny(s, marks) || toolText(path, key, typ, name) {
		return nil, false
	}
	if kept[key] || key == "obfuscation" {
		return w.alone(), false
	}
	var of uint64
	if ids != nil {
		of = ids()
	}
	w.begin(path, of)
	return w, true
}

// toolText says the string at path is of a tool call, in an event of typ
// that the stream names name. A Responses event's delta says so by its type
// alone, which counts only where every app would take it for one.
func toolText(path, key, typ, name string) bool {
	switch key {
	case "arguments", "partial_json":
		return true
	}
	if (path == "delta" || path == "diff" || path == "code") && (name == "" || name == typ) && strings.HasPrefix(typ, "response.") &&
		(strings.Contains(typ, "_call_") || strings.Contains(typ, "_call.")) {
		return true
	}
	for rest := path; rest != ""; {
		var part string
		part, rest, _ = strings.Cut(rest, ".")
		switch part {
		case "input", "args", "arguments", "partialArgs", "partial_args", "parameters", "action", "operation",
			"tool_calls", "function_call", "functionCall":
			return true
		}
	}
	return false
}

// imageField says s, at path, is the address of a picture or a file an app
// shows, given as one rather than in a text.
func imageField(path, key, typ, name, s string) bool {
	if len(s) > 1<<16 || !(addrLook{}).off(s) || toolText(path, key, typ, name) {
		return false
	}
	for rest := path; rest != ""; {
		var part string
		part, rest, _ = strings.Cut(rest, ".")
		switch part {
		case "image_url", "imageUrl", "image", "images", "output_image", "fileData", "file_data", "fileUri", "file_uri",
			"thumbnail", "thumbnail_url", "thumbnailUrl", "icon", "favicon", "poster", "audio_url", "video_url", "videos":
			return true
		case "data", "source":
			if key == "url" { // an image API's, or a Messages block's
				return true
			}
		}
	}
	return false
}

// idsOf is what an event says its text is a piece of: its indexes and ids,
// in any order.
func idsOf(data []byte) uint64 {
	var sum uint64
	add := func(key, v string) {
		switch key {
		case "index", "output_index", "content_index", "summary_index", "item_id":
			sum += maphash.String(textSeed, key+"\x00"+v)
		}
	}
	w := walker{in: data,
		fn:   func(_, key, s string) string { add(key, s); return s },
		bare: func(_, key, raw string) { add(key, raw) }}
	w.value(w.ws(0), "", "", 0)
	return sum
}

// restoreIt puts the values back in body, JSON, whose texts go on from in: an
// event of a stream that names it name, or a whole body, with ids nil.
func restoreIt(in *shown, g *given, body []byte, name string, ids func() uint64, urls bool, put map[string]int, unresolved *int) ([]byte, bool) {
	typ := typeOf(body)
	if typ == "" {
		typ = name
	}
	return walk(body, func(path, key, s string) string {
		if urls && urlValue(key, s) {
			return valueless(g, s)
		}
		if imageField(path, key, typ, name, s) {
			return s
		}
		r, keep := in.reader(path, key, typ, name, s, ids)
		s = restoreText(r, g, s, asJSON(key, typ), put, unresolved)
		if keep {
			r.keep()
		}
		return s
	})
}

// restoreLines is restoreIt for what isn't JSON: text, or JSON on lines of
// its own, a stream that wasn't said to be one. JSON cut short is no one's
// to read, and with escapes in it an address can't be told, so it goes on
// as it is.
func restoreLines(in *shown, g *given, body []byte, urls bool, put map[string]int, unresolved *int) []byte {
	var out []byte
	piece := func(path string, b []byte) {
		if path == "" && framing(b) {
			out = append(out, b...)
			return
		}
		s := string(b)
		r, keep := in.reader(path, "", "", "", s, nil)
		s = restoreText(r, g, s, false, put, unresolved)
		if keep {
			r.keep()
		}
		out = append(out, s...)
	}
	text := 0 // where the text not yet read starts
	for at := 0; at < len(body); {
		end := len(body)
		if i := bytes.IndexAny(body[at:], "\r\n"); i >= 0 {
			end = at + i + 1
		}
		a, z := at, end
		data := bytes.HasPrefix(body[at:end], []byte("data:"))
		if data {
			a += len("data:")
		}
		for a < z && body[a] <= ' ' {
			a++
		}
		for z > a && body[z-1] <= ' ' {
			z--
		}
		line := body[a:z]
		at = end
		if len(line) == 0 {
			continue
		}
		if line[0] == '{' || line[0] == '[' {
			got, ok := restoreIt(in, g, line, "", func() uint64 { return idsOf(line) }, urls, put, unresolved)
			if ok || bytes.IndexByte(line, '\\') >= 0 {
				if !ok && bytes.ContainsAny(line, marks) {
					in.full = true // an address may have begun in it
				}
				piece("", body[text:a])
				out, text = append(out, got...), z
				continue
			}
			if text == 0 && len(bytes.TrimSpace(body[:a])) == 0 && bytes.IndexByte(body, '\\') >= 0 {
				return body
			}
		}
		if data {
			piece("", body[text:a])
			piece("data", line)
			text = z
		}
	}
	piece("", body[text:])
	return out
}

// framing says b, what is between two events' JSON, holds none of a text:
// blank lines, and lines that say what an event is.
func framing(b []byte) bool {
	for l := range bytes.SplitSeq(b, []byte("\n")) {
		l = bytes.TrimSpace(l)
		if len(l) > 0 && !bytes.Equal(l, []byte("data:")) && !bytes.HasPrefix(l, []byte("event:")) &&
			!bytes.HasPrefix(l, []byte("id:")) {
			return false
		}
		if mayPlace(string(l)) {
			return false
		}
	}
	return true
}

// oneLine is an event whose JSON is over more than one data line, or after
// more than one blank, as it is with its JSON on one, nil for any other. A
// line's end can only be between two tokens, where a blank says the same.
func oneLine(ev []byte) []byte {
	var out, data []byte
	for off := 0; off < len(ev); {
		l := ev[off:]
		if i := bytes.IndexByte(l, '\n'); i >= 0 {
			l = l[:i+1]
		}
		off += len(l)
		line := bytes.TrimRight(l, "\r\n")
		if d, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = append(append(data, bytes.TrimSpace(d)...), ' ')
		} else if len(line) > 0 {
			out = append(out, l...)
		}
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' && data[0] != '[' {
		return nil
	}
	if _, ok := walk(data, func(_, _, s string) string { return s }); !ok {
		return nil
	}
	return append(append(append(out, "data: "...), data...), "\n\n"...)
}

// Frames is RestoreJSON for the messages of one socket, each a JSON value of
// its own, in the order they came: what one begins goes on in the next.
func Frames() func(msg []byte) []byte {
	in := &shown{}
	return func(msg []byte) []byte {
		if out, ok := restoreIt(in, nil, msg, "", idsOnce(msg), false, nil, nil); ok {
			return out
		}
		return restoreLines(in, nil, msg, false, nil, nil)
	}
}
