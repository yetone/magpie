package gateway

import (
	"bytes"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// A model can fall into a loop it never leaves: DeepSeek's reasoning went
// on as "Now." "Writing." "Go." "Let me write." "OK." "Producing." … over
// and over, with a word or two changing between rounds, until the reply's
// token limit, and dsh and Pi waited on it the whole time (#1359,
// Moody-Sin). loopGuard reads the reply as the agent is sent it, in any of
// the protocols, and says when its reasoning or its text has become such a
// loop, for the gateway to end the reply with an error the agent can act
// on (holdWriter.cutLoop) rather than let it run on.
//
// The reply is cut into units, its lines and sentences. A loop is a long
// run of units that are nearly all the same few: of the last loopWindow
// units of reasoning, or of text, no more than loopDistinct different
// ones. Ordinary writing doesn't come near it, even when lines repeat:
// code, a table, a list or a log differs from line to line in its names,
// numbers and cells, and a unit with no word in it (a brace, a rule, a
// row of 0x00 or of numbers) isn't counted at all, though numbers that
// change from line to line, the cells of a table written a tag a line,
// count as the different units they would be on their tags' line
// (unitCycle.dataDistinct). The cycle need not be exact,
// as the reporter's wasn't ("Here." "Produce." one round, "Final." or
// "Producing." the next).
// An exact cycle is found separately when old, different writing still
// fills the window or the block has more than loopDistinct sentences.
// At least 128 full units repeat a block at least four times. Numeric and
// code-only lines must match too; progress past unitKept bytes counts.
type loopGuard struct {
	pending  []byte // what came of an event not yet whole
	looked   int    // of pending, from its front: known to end no event (eventUnended)
	think    unitRun
	text     unitRun
	args     blankRun
	argLoop  *argRepeatRun
	argLoops map[int]*argRepeatRun // Chat Completions tool_calls[].index > 0
	// spoke: the reply has said something the agent acts on, a text or a
	// call, which a reply asked again would say twice
	spoke bool
}

const (
	// loopWindow is how many units of a channel are looked at: 256 of the
	// reporter's lines are about 600 tokens, a moment of a reply that runs
	// to its limit of tens of thousands.
	loopWindow     = 256
	loopWindowMask = loopWindow - 1
	// loopDistinct is the most different units the window may hold and
	// still be a loop: the reporter's has 9.
	loopDistinct = 24
	// unitMost is how long a unit grows without a break before it is
	// taken whole, and unitKept how much of it is told apart.
	unitMost = 4096
	unitKept = 256
	// pendingMost bounds an event that never ends, which isn't read.
	pendingMost = 1 << 20
)

// Compile-time guard: loopWindow must be a power of two for bitmask indexing.
var _ [loopWindow & (loopWindow - 1)]struct{}

// unitRun is one channel's units: its reasoning's, or its text's.
type unitRun struct {
	cur  []byte // the unit being written (backing buffer reused across units)
	stop bool   // cur ends in a sentence's stop: a space after it ends the unit
	// lettered: cur has a letter in it, for a stop after it to end a
	// sentence
	lettered bool
	ring     loopRing[uint64]
	n        int // units seen
	counts   map[uint64]*unitCount
	cycle    unitCycle
	// runOn is how many units in a row were cut at unitMost, with no break
	// in them, as the same few words over and over (runOnWords)
	runOn int
}

type unitCount struct {
	n    int
	text string // as it was first written, for the error to quote
	at   int    // when it first came, to quote them in order
}

// loopTrip is what loopGuard found: which channel looped, and on what.
type loopTrip struct {
	reasoning bool
	// tool: a tool call's arguments fell into sustained non-whitespace
	// repetition (argRepeatRun)
	tool   bool
	units  []string // the different units, the most frequent first
	window int
	// runOn: the loop had no break in it, and units are its words and
	// window how many characters it ran to
	runOn bool
	cycle int // units in a longer exact cycle, 0 for the other checks
	// blank: a tool call's arguments ran to window characters of blank
	// space in a row (blankRun)
	blank bool
}

// A model can also fall into blank space in a tool call's arguments:
// GPT on Codex, writing a JavaScript tool call of Pi's (codemode), wrote a
// few lines of code and then 2 to 3 million characters of spaces, tabs
// and newlines, over 6 to 10 minutes a call, until Pi gave up on it
// (我只会玩单机 on Discord). Arguments have no sentences for the units
// above, and blank space has no words, so nothing ended it. blankRun
// counts the blank characters in a row in what the calls' arguments say,
// in every protocol, and loopGuard ends the reply at argsBlankMost.
//
// argsBlankMost is far past anything a tool call writes: of the 1.34
// million tool calls in the Codex, Pi and Claude Code sessions on the
// owner's computer on 2026-12-12, the longest run of blank space in one's
// arguments was 189 characters. The reporter's ran at about 5,000 a
// second, so the reply is ended in seconds rather than minutes.
const argsBlankMost = 1 << 15

// blankRun is the blank space in a row in tool calls' arguments: a space,
// tab, newline or carriage return, and in arguments that are JSON text the
// escapes that are one (\n, \t, \r, \u0020), as a call's code is
// escaped into a JSON string there.
type blankRun struct {
	n   int  // blank characters in a row
	esc bool // the last character began an escape
	u   int  // hex digits of a \u escape read, 0 for none
	hex rune // their value so far
}

// add reads s, the next of a call's arguments, raw (a custom tool's
// input) or JSON text, and says whether the run has reached argsBlankMost.
func (r *blankRun) add(s string, js bool) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case r.u > 0:
			v := hexDigit(c)
			if v < 0 {
				r.u, r.n = 0, 0
				continue
			}
			r.hex = r.hex<<4 | rune(v)
			if r.u++; r.u <= 4 {
				continue
			}
			r.u = 0
			switch r.hex {
			case ' ', '\t', '\n', '\r':
				r.n++
			default:
				r.n = 0
			}
		case r.esc:
			r.esc = false
			switch c {
			case 'n', 't', 'r':
				r.n++
			case 'u':
				r.u, r.hex = 1, 0
				continue
			default:
				r.n = 0
			}
		case js && c == '\\':
			r.esc = true
			continue
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			r.n++
		default:
			r.n = 0
		}
		if r.n >= argsBlankMost {
			return true
		}
	}
	return false
}

func hexDigit(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

const (
	// Conservative thresholds for non-whitespace repetition in streamed
	// tool arguments (#10792): only exact case-sensitive repeating blocks
	// with words over a long span trip, leaving large code patches, tables,
	// hex/numeric dumps, and moderately repetitive fixtures alone.
	argCycleWindow   = 1024
	argCycleMask     = argCycleWindow - 1
	argCycleMinLines = 512
	argCycleMaxP     = 64
	argRepeatBytes   = 16384
	argRunOnUnits    = 4
	// argLoopsMost is how many calls written side by side are followed at
	// once: each is 17 KB, and the vendor picks the index, so a reply that
	// gave every few bytes one of their own took 400 times its size.
	argLoopsMost = 64
)

var _ [argCycleWindow & (argCycleWindow - 1)]struct{}

// argRepeatRun watches streamed tool call arguments (raw custom tool input
// or JSON function arguments) for sustained exact non-whitespace repetition.
type argRepeatRun struct {
	cur   []byte
	esc   bool
	u     int
	hex   rune
	ring  [argCycleWindow]uint64
	lens  [argCycleWindow]int
	words [argCycleWindow]bool
	n     int
	runOn int
}

func (r *argRepeatRun) add(s string, js bool) (loopTrip, bool) {
	for i := range len(s) {
		c := s[i]
		switch {
		case r.u > 0:
			v := hexDigit(c)
			if v < 0 {
				r.u = 0
				if t, ok := r.pushByte(c); ok {
					return t, true
				}
				continue
			}
			r.hex = r.hex<<4 | rune(v)
			if r.u++; r.u <= 4 {
				continue
			}
			r.u = 0
			if t, ok := r.pushRune(r.hex); ok {
				return t, true
			}
		case r.esc:
			r.esc = false
			switch c {
			case 'n':
				if t, ok := r.endLine(false); ok {
					return t, true
				}
			case 'r':
			case 't':
				if t, ok := r.pushByte('\t'); ok {
					return t, true
				}
			case 'u':
				r.u, r.hex = 1, 0
			default:
				if t, ok := r.pushByte(c); ok {
					return t, true
				}
			}
		case js && c == '\\':
			r.esc = true
		case c == '\n':
			if t, ok := r.endLine(false); ok {
				return t, true
			}
		case c == '\r':
		default:
			if t, ok := r.pushByte(c); ok {
				return t, true
			}
		}
	}
	return loopTrip{}, false
}

func (r *argRepeatRun) pushByte(b byte) (loopTrip, bool) {
	r.cur = append(r.cur, b)
	if len(r.cur) >= unitMost {
		return r.cutRunOn()
	}
	return loopTrip{}, false
}

func (r *argRepeatRun) pushRune(c rune) (loopTrip, bool) {
	if c == '\n' {
		return r.endLine(false)
	}
	if c == '\r' {
		return loopTrip{}, false
	}
	r.cur = utf8.AppendRune(r.cur, c)
	if len(r.cur) >= unitMost {
		return r.cutRunOn()
	}
	return loopTrip{}, false
}

func (r *argRepeatRun) cutRunOn() (loopTrip, bool) {
	if argHasWord(bytesStr(r.cur)) {
		if sample, ok := exactRunOn(bytesStr(r.cur)); ok {
			for k := range sample {
				sample[k] = strings.Clone(sample[k])
			}
			if r.runOn++; r.runOn >= argRunOnUnits {
				return loopTrip{tool: true, runOn: true, window: r.runOn * unitMost, units: sample}, true
			}
			return r.endLine(true)
		}
	}
	r.runOn = 0
	return r.endLine(true)
}

func (r *argRepeatRun) endLine(fromCap bool) (loopTrip, bool) {
	raw := r.cur
	if !fromCap {
		if len(raw) < unitMost/8 {
			r.runOn = 0
		} else if !argHasWord(bytesStr(raw)) {
			r.runOn = 0
		} else if _, ok := exactRunOn(bytesStr(raw)); !ok {
			r.runOn = 0
		}
	}
	trimmed := trimSpaceBytes(raw)
	if len(trimmed) == 0 {
		r.resetCur()
		return loopTrip{}, false
	}
	slot := r.n & argCycleMask
	r.ring[slot] = fnv64aBytes(trimmed)
	r.lens[slot] = len(trimmed)
	r.words[slot] = argHasWord(bytesStr(trimmed))
	r.n++
	r.resetCur()
	if r.n < argCycleMinLines {
		return loopTrip{}, false
	}
	last := (r.n - 1) & argCycleMask
	head, headLen := r.ring[last], r.lens[last]
	avail := min(r.n, argCycleWindow)
	maxP := min(argCycleMaxP, avail/8)
	for p := 1; p <= maxP; p++ {
		if r.ring[(last-p)&argCycleMask] != head || r.lens[(last-p)&argCycleMask] != headLen {
			continue
		}
		limit := avail - p
		match := 1
		for match < limit &&
			r.ring[(last-match)&argCycleMask] == r.ring[(last-match-p)&argCycleMask] &&
			r.lens[(last-match)&argCycleMask] == r.lens[(last-match-p)&argCycleMask] {
			match++
		}
		total := p + match
		if total < argCycleMinLines || total < 8*p {
			continue
		}
		bytesSum, wordCount := 0, 0
		for j := range total {
			idx := (last - j) & argCycleMask
			bytesSum += r.lens[idx]
			if r.words[idx] {
				wordCount++
			}
		}
		if wordCount >= total/2 && (bytesSum >= argRepeatBytes || total >= argCycleWindow) {
			return loopTrip{tool: true, window: total, cycle: p}, true
		}
	}
	return loopTrip{}, false
}

func (r *argRepeatRun) resetCur() {
	if cap(r.cur) > unitMost*2 {
		r.cur = nil
		return
	}
	r.cur = r.cur[:0]
}

// feed reads b, the next of the reply as the agent is sent it.
func (g *loopGuard) feed(b []byte) (loopTrip, bool) {
	// the events are read where they are, b itself when nothing is left
	// of the last write: what eventSays gives is read before feed returns
	// and the runs keep copies, so only an event's part to come is copied
	// (a copy of every write was an allocation an event of every reply)
	p, own, from := b, len(g.pending) > 0, 0
	if own {
		g.pending = append(g.pending, b...)
		p, from = g.pending, g.looked
	}
	g.looked = 0
	for {
		end := eventEndFrom(p, from)
		from = 0
		if end < 0 {
			break
		}
		ev := p[:end]
		if (g.argLoop != nil || len(g.argLoops) > 0 || g.args.n > 0) && eventArgBoundary(ev) {
			g.resetArgs()
		}
		think, text, args, raw := eventSays(ev)
		p = p[end:]
		if args != "" {
			if g.args.add(args, !raw) {
				g.keep(p, own)
				return loopTrip{blank: true, window: g.args.n}, true
			}
			if t, ok := g.addArgLoop(ev, args, raw); ok {
				g.keep(p, own)
				return t, true
			}
		}
		if think != "" {
			if t, ok := g.think.add(think); ok {
				t.reasoning = true
				g.keep(p, own)
				return t, true
			}
		}
		if !g.spoke {
			if text != "" {
				g.spoke = true
			} else {
				content, said, reasoning, _ := timingKind(ev)
				g.spoke = said || content && !reasoning
			}
		}
		if text != "" {
			if t, ok := g.text.add(text); ok {
				g.keep(p, own)
				return t, true
			}
		}
	}
	if len(p) > pendingMost {
		p = nil
	}
	g.looked = eventUnended(p)
	g.keep(p, own)
	return loopTrip{}, false
}

func (g *loopGuard) resetArgs() {
	g.args = blankRun{}
	g.argLoop = nil
	if len(g.argLoops) > 0 {
		clear(g.argLoops)
	}
}

func (g *loopGuard) argRun(idx int) *argRepeatRun {
	if idx <= 0 {
		if g.argLoop == nil {
			g.argLoop = &argRepeatRun{}
		}
		return g.argLoop
	}
	if g.argLoops == nil {
		g.argLoops = map[int]*argRepeatRun{}
	}
	r := g.argLoops[idx]
	if r == nil {
		if len(g.argLoops) >= argLoopsMost {
			// calls come one after another: the old ones are done
			clear(g.argLoops)
		}
		r = &argRepeatRun{}
		g.argLoops[idx] = r
	}
	return r
}

// addArgLoop feeds streamed tool-call arguments into argRepeatRun, isolating
// parallel Chat Completions tool_calls[].index streams (#10808).
func (g *loopGuard) addArgLoop(ev []byte, args string, raw bool) (loopTrip, bool) {
	if !raw && bodyHas(ev, `"tool_calls"`) {
		var trip loopTrip
		var tripped, handled bool
		if chatToolCallArgs(ev, func(idx int, piece string) bool {
			handled = true
			if t, ok := g.argRun(idx).add(piece, true); ok {
				trip, tripped = t, true
				return false
			}
			return true
		}) && handled {
			return trip, tripped
		}
	}
	return g.argRun(0).add(args, !raw)
}

// eventArgBoundary reports whether ev starts or ends an Anthropic content
// block or a Responses tool-call item so separate tool calls never share
// streamed argument state (#10808). Only top-level JSON "type" is checked,
// so literal marker text inside tool arguments cannot reset the guard.
func eventArgBoundary(ev []byte) bool {
	if !bodyHas(ev, "content_block_") && !bodyHas(ev, "output_item.") && !bodyHas(ev, "arguments.done") && !bodyHas(ev, "input.done") {
		return false
	}
	_, data := eventPartsBytes(ev)
	raw := trimJSON(data)
	if len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw) {
		return false
	}
	var typRaw []byte
	eachMember(raw, func(k, v []byte) bool {
		if keyIs(k, "type") {
			typRaw = v
			return false
		}
		return true
	})
	if len(typRaw) == 0 || typRaw[0] != '"' {
		return false
	}
	switch sseStr(typRaw) {
	case "content_block_start", "content_block_stop",
		"response.output_item.added", "response.output_item.done",
		"response.function_call_arguments.done", "response.custom_tool_call_input.done":
		return true
	}
	return false
}

// chatToolCallArgs visits each non-empty function.arguments piece in a Chat
// Completions SSE event along with its tool_calls[].index.
func chatToolCallArgs(ev []byte, fn func(idx int, args string) bool) bool {
	_, data := eventPartsBytes(ev)
	raw := trimJSON(data)
	if len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw) {
		return false
	}
	var choicesRaw []byte
	eachMember(raw, func(k, v []byte) bool {
		if keyIs(k, "choices") {
			choicesRaw = v
			return false
		}
		return true
	})
	cs := trimJSON(choicesRaw)
	if len(cs) < 2 || cs[0] != '[' {
		return false
	}
	stop := false
	eachElement(cs, func(el []byte) bool {
		if stop || len(el) < 2 || el[0] != '{' {
			return !stop
		}
		dRaw := trimJSON(memberOrNil(el, "delta"))
		if len(dRaw) < 2 || dRaw[0] != '{' {
			return true
		}
		calls := trimJSON(memberOrNil(dRaw, "tool_calls"))
		if len(calls) < 2 || calls[0] != '[' {
			return true
		}
		eachElement(calls, func(c []byte) bool {
			if stop || len(c) < 2 || c[0] != '{' {
				return !stop
			}
			var idxRaw, fnRaw []byte
			eachMember(c, func(k, v []byte) bool {
				switch {
				case keyIs(k, "index"):
					idxRaw = v
				case keyIs(k, "function"):
					fnRaw = v
				}
				return true
			})
			fnObj := trimJSON(fnRaw)
			if len(fnObj) < 2 || fnObj[0] != '{' {
				return true
			}
			piece := sseStr(memberOrNil(fnObj, "arguments"))
			if piece == "" {
				return true
			}
			if !fn(parseJSONInt(idxRaw), piece) {
				stop = true
				return false
			}
			return true
		})
		return !stop
	})
	return true
}

func parseJSONInt(v []byte) int {
	v = trimJSON(v)
	if len(v) == 0 {
		return 0
	}
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// keep holds p, what is left unread, as pending: its own bytes when own
// (p is the rest of pending), else a copy of the rest of the write.
func (g *loopGuard) keep(p []byte, own bool) {
	switch {
	case len(p) == 0:
		g.pending = nil
	case own:
		g.pending = p
	default:
		g.pending = append([]byte(nil), p...)
	}
}

// sseStr is the string raw, a value of a valid event, holds; "" for any
// other kind of value. One with no escape, valid UTF-8, as nearly every
// type, text and argument piece is, is raw's own bytes, as unquoteJSON
// would give them but not copied: what eventSays gives lives as long as
// its event's bytes stay as they are, and feed reads it before its next
// write. Every event of every reply is read here, and the copies were
// ~3.5 allocations an event, two thirds of a native stream's.
func sseStr(raw []byte) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		if in := raw[1 : len(raw)-1]; plainJSONString(in) {
			return unsafe.String(unsafe.SliceData(in), len(in))
		}
	}
	if s, ok := unquoteJSON(raw); ok {
		return s
	}
	return ""
}

// plainJSONString says whether in, between a string token's quotes, is
// its text as written: no escape, quote or control byte, valid UTF-8.
func plainJSONString(in []byte) bool {
	for _, c := range in {
		if c < 0x20 || c == '"' || c == '\\' {
			return false
		}
	}
	return utf8.Valid(in)
}

// eventWords is what one event of a reply says, in any protocol: its
// reasoning and its text. Calls, starts, stops and usage say nothing here.
func eventWords(ev []byte) (think, text string) {
	think, text, _, _ = eventSays(ev)
	return think, text
}

// eventSays is eventWords with what the event adds to a tool call's
// arguments too: JSON text, or a custom tool's input as written (raw).
// Gemini's calls come whole, never a piece at a time, and aren't read.
func eventSays(ev []byte) (think, text, args string, rawArgs bool) {
	if !bodyHas(ev, `delta`) && !bodyHas(ev, `candidates`) {
		return // most events that aren't content, without reading them
	}
	_, data := eventPartsBytes(ev)
	raw := trimJSON(data)
	var h eventHead
	read := h.read(raw) // whole and valid: not checked again
	if !read && (len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw)) {
		return
	}
	var typRaw, deltaRaw, choicesRaw, candRaw []byte
	if read && !h.more {
		typRaw, deltaRaw = h.raw(h.typ), h.raw(h.delta)
	} else {
		eachMember(raw, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				typRaw = v
			case keyIs(k, "delta"):
				deltaRaw = v
			case keyIs(k, "choices"):
				choicesRaw = v
			case keyIs(k, "candidates"):
				candRaw = v
			}
			return true
		})
	}
	var typ string
	if len(typRaw) > 0 && typRaw[0] == '"' {
		typ = sseStr(typRaw)
	}
	switch typ {
	case "content_block_delta": // Anthropic
		if d := trimJSON(deltaRaw); len(d) >= 2 && d[0] == '{' {
			var dt, tx, th, pj []byte
			eachMember(d, func(k, v []byte) bool {
				switch {
				case keyIs(k, "type"):
					dt = v
				case keyIs(k, "text"):
					tx = v
				case keyIs(k, "thinking"):
					th = v
				case keyIs(k, "partial_json"):
					pj = v
				}
				return true
			})
			switch sseStr(dt) {
			case "text_delta":
				return "", sseStr(tx), "", false
			case "thinking_delta":
				return sseStr(th), "", "", false
			case "input_json_delta":
				return "", "", sseStr(pj), false
			}
		}
		return
	case "response.output_text.delta": // Responses
		return "", sseStr(deltaRaw), "", false
	case "response.reasoning_text.delta", "response.reasoning_summary_text.delta",
		"response.reasoning.delta", "response.reasoning_summary.delta":
		return sseStr(deltaRaw), "", "", false
	case "response.function_call_arguments.delta":
		return "", "", sseStr(deltaRaw), false
	case "response.custom_tool_call_input.delta":
		return "", "", sseStr(deltaRaw), true
	case "":
	default:
		return
	}
	var argBuf strings.Builder
	var thFirst, txFirst string
	var thBuf, txBuf strings.Builder
	addTh := func(s string) {
		if s == "" {
			return
		}
		if thBuf.Len() > 0 {
			thBuf.WriteString(s)
		} else if thFirst == "" {
			thFirst = s
		} else {
			thBuf.Grow(len(thFirst) + len(s))
			thBuf.WriteString(thFirst)
			thBuf.WriteString(s)
		}
	}
	addTx := func(s string) {
		if s == "" {
			return
		}
		if txBuf.Len() > 0 {
			txBuf.WriteString(s)
		} else if txFirst == "" {
			txFirst = s
		} else {
			txBuf.Grow(len(txFirst) + len(s))
			txBuf.WriteString(txFirst)
			txBuf.WriteString(s)
		}
	}
	if cs := trimJSON(choicesRaw); len(cs) >= 2 && cs[0] == '[' { // Chat Completions
		eachElement(cs, func(el []byte) bool {
			if len(el) < 2 || el[0] != '{' {
				return true
			}
			var dRaw []byte
			eachMember(el, func(k, v []byte) bool {
				if keyIs(k, "delta") {
					dRaw = v
				}
				return true
			})
			if len(dRaw) < 2 || dRaw[0] != '{' {
				return true
			}
			var content, rc, r, rt, calls []byte
			eachMember(dRaw, func(k, v []byte) bool {
				switch {
				case keyIs(k, "content"):
					content = v
				case keyIs(k, "reasoning_content"):
					rc = v
				case keyIs(k, "reasoning"):
					r = v
				case keyIs(k, "reasoning_text"):
					rt = v
				case keyIs(k, "tool_calls"):
					calls = v
				}
				return true
			})
			if calls = trimJSON(calls); len(calls) >= 2 && calls[0] == '[' {
				eachElement(calls, func(c []byte) bool {
					if fn := trimJSON(memberOrNil(c, "function")); len(fn) >= 2 && fn[0] == '{' {
						argBuf.WriteString(sseStr(memberOrNil(fn, "arguments")))
					}
					return true
				})
			}
			addTh(cmpStr(cmpStr(sseStr(rc), sseStr(r)), sseStr(rt)))
			addTx(sseStr(content))
			return true
		})
	}
	if cs := trimJSON(candRaw); len(cs) >= 2 && cs[0] == '[' { // Gemini
		eachElement(cs, func(el []byte) bool {
			if len(el) < 2 || el[0] != '{' {
				return true
			}
			var contentRaw []byte
			eachMember(el, func(k, v []byte) bool {
				if keyIs(k, "content") {
					contentRaw = v
				}
				return true
			})
			if len(contentRaw) < 2 || contentRaw[0] != '{' {
				return true
			}
			var partsRaw []byte
			eachMember(contentRaw, func(k, v []byte) bool {
				if keyIs(k, "parts") {
					partsRaw = v
				}
				return true
			})
			if len(partsRaw) < 2 || partsRaw[0] != '[' {
				return true
			}
			eachElement(partsRaw, func(p []byte) bool {
				if len(p) < 2 || p[0] != '{' {
					return true
				}
				var txtRaw, thoughtRaw []byte
				eachMember(p, func(k, v []byte) bool {
					switch {
					case keyIs(k, "text"):
						txtRaw = v
					case keyIs(k, "thought"):
						thoughtRaw = v
					}
					return true
				})
				if len(thoughtRaw) == 4 && string(thoughtRaw) == "true" {
					addTh(sseStr(txtRaw))
				} else {
					addTx(sseStr(txtRaw))
				}
				return true
			})
			return true
		})
	}
	if thBuf.Len() > 0 {
		think = thBuf.String()
	} else {
		think = thFirst
	}
	if txBuf.Len() > 0 {
		text = txBuf.String()
	} else {
		text = txFirst
	}
	return think, text, argBuf.String(), false
}

// cmpStr is the first of a and b that isn't empty: a Chat delta carries
// its reasoning in one field or the other, as the vendor names it.
func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// add reads s, the next of the channel.
func (r *unitRun) add(s string) (loopTrip, bool) {
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			i++
			if b == '\n' || (r.stop && (b == ' ' || b == '\t' || b == '\r' || b == '\v' || b == '\f')) {
				if t, ok := r.end(); ok {
					return t, true
				}
				continue
			}
			r.cur = append(r.cur, b)
			switch b {
			case '.', '!', '?':
				// a sentence's stop, not a list's number (1.) or a decimal
				r.stop = r.lettered
			default:
				r.stop = false
				if !r.lettered && ((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')) {
					r.lettered = true
				}
			}
		} else {
			c, size := utf8.DecodeRuneInString(s[i:])
			i += size
			if r.stop && unicode.IsSpace(c) {
				if t, ok := r.end(); ok {
					return t, true
				}
				continue
			}
			r.cur = utf8.AppendRune(r.cur, c)
			switch c {
			case '。', '！', '？':
				if t, ok := r.end(); ok {
					return t, true
				}
				continue
			default:
				r.stop = false
				r.lettered = r.lettered || unicode.IsLetter(c)
			}
		}
		if len(r.cur) >= unitMost {
			// a unit this long has had no break: a loop with none in it
			// ("mcp mcp mcp …", #1489) is never 256 of them before the
			// reply's limit, so it is read on its own
			if words, ok := runOnWords(bytesStr(r.cur)); ok {
				// read in place: what it says outlives cur
				for k := range words {
					words[k] = strings.Clone(words[k])
				}
				if r.runOn++; r.runOn >= runOnUnits {
					return loopTrip{units: words, window: r.runOn * unitMost, runOn: true}, true
				}
			} else {
				r.runOn = 0
			}
			if t, ok := r.end(); ok {
				return t, true
			}
			continue
		}
	}
	return loopTrip{}, false
}

// end takes the unit written so far, and says whether the window has
// become a loop with it.
func (r *unitRun) end() (loopTrip, bool) {
	raw := r.cur
	if len(raw) < unitMost {
		// a break; a long unit before it that still runs on keeps the count
		// (a loop broken into lines longer than unitMost)
		if len(raw) < unitMost/8 {
			r.runOn = 0
		} else if _, ok := runOnWords(bytesStr(raw)); !ok {
			r.runOn = 0
		}
	}
	r.stop, r.lettered = false, false
	sum, ok := unitKeyHashBytes(raw)
	r.cycle.addBytes(raw, ok, !ok && hasDigitBytes(raw))
	if !ok {
		r.resetCur()
		return loopTrip{}, false
	}
	if r.counts == nil {
		r.counts = map[uint64]*unitCount{}
	}
	slot := r.n & loopWindowMask
	if r.n >= loopWindow {
		old := r.ring[slot]
		if c := r.counts[old]; c != nil {
			if c.n--; c.n == 0 {
				delete(r.counts, old)
			}
		}
	}
	r.ring.put(slot, sum)
	c := r.counts[sum]
	if c == nil {
		trimmed := trimSpaceBytes(raw)
		var text string
		if utf8.RuneCount(trimmed) > 40 {
			// its first 40 runes, as []rune would give them, read in
			// place: the whole unit was turned into runes, four bytes
			// each (~180 KB of a long reply)
			var head [40*utf8.UTFMax + len("…")]byte
			h := head[:0]
			for range 40 {
				c, size := utf8.DecodeRune(trimmed)
				h = utf8.AppendRune(h, c)
				trimmed = trimmed[size:]
			}
			text = string(append(h, "…"...))
		} else {
			text = string(trimmed)
		}
		c = &unitCount{text: text, at: r.n}
		r.counts[sum] = c
	}
	r.resetCur()
	c.n++
	r.n++
	if len(r.counts) > loopDistinct {
		if period, window := r.cycle.period(); period != 0 {
			return loopTrip{window: window, cycle: period}, true
		}
		return loopTrip{}, false
	}
	if r.n < loopWindow {
		return loopTrip{}, false
	}
	if r.cycle.dataDistinct(loopDistinct - len(r.counts)) {
		// markup whose cells are numbers on lines of their own: the tags
		// repeat, the data between them doesn't (rgb_cn on X)
		return loopTrip{}, false
	}
	all := make([]*unitCount, 0, len(r.counts))
	for _, c := range r.counts {
		all = append(all, c)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].at < all[j].at
	})
	t := loopTrip{window: loopWindow}
	for _, c := range all {
		t.units = append(t.units, c.text)
	}
	return t, true
}

func (r *unitRun) resetCur() {
	if cap(r.cur) > unitMost*2 {
		r.cur = nil
		return
	}
	r.cur = r.cur[:0]
}

const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

func fnv64aBytes(b []byte) uint64 {
	var h uint64 = fnvOffset64
	for _, c := range b {
		h ^= uint64(c)
		h *= fnvPrime64
	}
	return h
}

func fnv64aString(s string) uint64 {
	var h uint64 = fnvOffset64
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	return h
}

func isASCIISpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

func trimSpaceBytes(b []byte) []byte {
	i, j := 0, len(b)
	for i < j && b[i] < utf8.RuneSelf && isASCIISpace(b[i]) {
		i++
	}
	for j > i && b[j-1] < utf8.RuneSelf && isASCIISpace(b[j-1]) {
		j--
	}
	if i < j && (b[i] >= utf8.RuneSelf || b[j-1] >= utf8.RuneSelf) {
		return bytes.TrimSpace(b[i:j])
	}
	return b[i:j]
}

// unitCycle keeps full, case-sensitive units for an exact repeating
// block. The low-diversity check's shortened, case-folded keys aren't
// enough here: lines can share a prefix but change in their final cells.
// Non-word units count too, so changing numbers or code-only lines break
// the cycle rather than disappear from the comparison.
//
// data marks a unit with no word but a digit in it (a number, a price, a
// date, 0x1f): left out of the low-diversity window like any unit with no
// word, but a different one each time is progress (dataDistinct).
type unitCycle struct {
	ring  loopRing[uint64]
	words loopRing[bool]
	data  loopRing[bool]
	n     int
}

// loopRing is a channel's last loopWindow units, by the unit's place among
// all of them & loopWindowMask. It grows with the units: a guard of whole
// windows was 9 KB for every reply, most of a few lines.
type loopRing[T any] []T

// put is r[slot] = v, slot being at most one past the last put.
func (r *loopRing[T]) put(slot int, v T) {
	if slot == len(*r) {
		*r = append(*r, v)
		return
	}
	(*r)[slot] = v
}

func (c *unitCycle) put(slot int, sum uint64, word, data bool) {
	c.ring.put(slot, sum)
	c.words.put(slot, word)
	c.data.put(slot, data)
	c.n++
}

func (c *unitCycle) add(raw string, word bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return
	}
	slot := c.n & loopWindowMask
	c.put(slot, fnv64aString(s), word, false)
}

func (c *unitCycle) addBytes(raw []byte, word, data bool) {
	s := trimSpaceBytes(raw)
	if len(s) == 0 {
		return
	}
	slot := c.n & loopWindowMask
	c.put(slot, fnv64aBytes(s), word, data)
}

// dataDistinct says whether the last loopWindow units hold more than room
// different data units (unitCycle.data). A line with a word and a number,
// "<td>42</td>" or "1. Check it.", is a different unit for each number, so
// a table or a list written that way is never among a few; written with
// each number on a line of its own between tags ("<td>", "42", "</td>"),
// only its tags were counted, and an HTML table, a JSX list or an XML
// dump of numbers read as a loop of its tags (rgb_cn on X). Its numbers
// count toward the different units here, as they would on the tags' line.
// A loop's own lines with no word in them, a rule, a brace or the same
// number, add one or none.
func (c *unitCycle) dataDistinct(room int) bool {
	if room < 0 {
		return true
	}
	var seen [loopDistinct + 1]uint64
	k := 0
	for j := range min(c.n, loopWindow) {
		slot := (c.n - 1 - j) & loopWindowMask
		if !c.data[slot] {
			continue
		}
		h := c.ring[slot]
		i := 0
		for i < k && seen[i] != h {
			i++
		}
		if i < k {
			continue
		}
		if k >= room {
			return true
		}
		seen[k] = h
		k++
	}
	return false
}

// hasDigitBytes says whether b has a digit in it.
func hasDigitBytes(b []byte) bool {
	for i := 0; i < len(b); {
		if c := b[i]; c < utf8.RuneSelf {
			if c >= '0' && c <= '9' {
				return true
			}
			i++
			continue
		}
		c, size := utf8.DecodeRune(b[i:])
		if unicode.IsDigit(c) {
			return true
		}
		i += size
	}
	return false
}

func (c *unitCycle) period() (int, int) {
	if c.n < loopWindow/2 {
		return 0, 0
	}
	last := (c.n - 1) & loopWindowMask
	head := c.ring[last]
	maxP := min(loopWindow/4, c.n/4)
	for p := 1; p <= maxP; p++ {
		if c.ring[(last-p)&loopWindowMask] != head {
			continue
		}
		window := max(loopWindow/2, 4*p)
		limit := window - p
		i := 1
		for ; i < limit; i++ {
			if c.ring[(last-i)&loopWindowMask] != c.ring[(last-i-p)&loopWindowMask] {
				break
			}
		}
		if i == limit {
			words := 0
			for j := 0; j < window; j++ {
				if c.words[(last-j)&loopWindowMask] {
					words++
				}
			}
			if words >= window/2 {
				return p, window // writing, not rules, hex or numeric rows
			}
		}
	}
	return 0, 0
}

// minBytePeriod returns the smallest p >= 1 such that s[i] == s[i-p] for all
// p <= i < len(s), computed in O(len(s)) time via the KMP prefix function.
func minBytePeriod(s string) int {
	n := len(s)
	if n <= 1 {
		return n
	}
	var stack [unitMost + 8]uint16
	if n <= len(stack) {
		pi := stack[:n]
		j := 0
		for i := 1; i < n; i++ {
			b := s[i]
			for j > 0 && b != s[j] {
				j = int(pi[j-1])
			}
			if b == s[j] {
				j++
			}
			pi[i] = uint16(j)
		}
		return n - j
	}
	pi := make([]int, n)
	j := 0
	for i := 1; i < n; i++ {
		b := s[i]
		for j > 0 && b != s[j] {
			j = pi[j-1]
		}
		if b == s[j] {
			j++
		}
		pi[i] = j
	}
	return n - j
}

// runOnUnits is how many units cut at unitMost in a row, each the same
// few words over and over, are a loop: some 2,000 tokens of it.
const runOnUnits = 2

// exactRunOn reports whether s is a word-bearing exact byte-periodic
// repetition of at least four full rounds, returning a short sample.
func exactRunOn(s string) ([]string, bool) {
	if len(s) < 4 || !hasWord(s) {
		return nil, false
	}
	p := minBytePeriod(s)
	if 4*p > len(s) {
		return nil, false
	}
	start := 0
	for start < p && !utf8.RuneStart(s[start]) {
		start++
	}
	if p > 64 {
		// a long round: the start of one, which the error quotes
		round := []rune(strings.TrimSpace(s[start : start+p]))
		if len(round) > 40 {
			return []string{string(round[:40]) + "…"}, true
		}
		return []string{string(round)}, true
	}
	// a few rounds of it, which a word cut anywhere is whole in
	end := min(start+3*p, len(s))
	for end < len(s) && !utf8.RuneStart(s[end]) {
		end++
	}
	return []string{strings.TrimSpace(s[start:end])}, true
}

// runOnWords says whether s, written with no break, is the same few words
// over and over ("mcp mcp mcp …", #1489, or "mcpmcpmcp…"), or one round
// of a longer piece repeated exactly, and which. A long line of prose,
// code, JSON, base64 or a table row has many different words (its names,
// numbers and cells) or none, and doesn't repeat itself byte for byte.
func runOnWords(s string) ([]string, bool) {
	if !hasWord(s) {
		return nil, false
	}
	// one piece repeated, at least four rounds of it: a word or a few with
	// no space between, or a clause or a paragraph of any length up to a
	// quarter of the unit (a round of more than runOnDistinct words, or of
	// Chinese, too long for the count of its words below)
	if sample, ok := exactRunOn(s); ok {
		return sample, true
	}
	// the words, lowered, counted as they are read: prose has more than
	// runOnDistinct of them within a few dozen, and a lowered copy of the
	// whole unit and a slice of every word in it were made first (~370 KB
	// of a long reply, BenchmarkScratchLongStream)
	var seen [runOnDistinct]struct {
		w string
		n int
	}
	distinct, words := 0, 0
	for i := 0; i < len(s); {
		c, size := utf8.DecodeRuneInString(s[i:])
		if !isWordRune(c) {
			i += size
			continue
		}
		j := i + size
		for j < len(s) {
			c, size := utf8.DecodeRuneInString(s[j:])
			if !isWordRune(c) {
				break
			}
			j += size
		}
		w := s[i:j]
		i = j
		words++
		k := 0
		for k < distinct && !sameLowered(seen[k].w, w) {
			k++
		}
		if k == distinct {
			if distinct == runOnDistinct {
				return nil, false
			}
			seen[k].w = w
			distinct++
		}
		seen[k].n++
	}
	if words*32 < len(s) {
		return nil, false // a few long words: not read as a loop
	}
	// most counted first, ties as first read; an insertion sort of at most
	// runOnDistinct, where sort.SliceStable moved seen to the heap
	byCount := seen[:distinct]
	for k := 1; k < len(byCount); k++ {
		for j := k; j > 0 && byCount[j].n > byCount[j-1].n; j-- {
			byCount[j], byCount[j-1] = byCount[j-1], byCount[j]
		}
	}
	order := make([]string, distinct)
	for k := range order {
		order[k] = strings.ToLower(byCount[k].w)
	}
	return order, true
}

// sameLowered is whether words a and b are one word lowered, as
// strings.ToLower(a) == strings.ToLower(b) is, with neither lowered into
// a copy: a capital in a word was a new string every time it was read.
func sameLowered(a, b string) bool {
	for a != "" && b != "" {
		if a[0] < utf8.RuneSelf && b[0] < utf8.RuneSelf {
			x, y := a[0], b[0]
			if 'A' <= x && x <= 'Z' {
				x += 'a' - 'A'
			}
			if 'A' <= y && y <= 'Z' {
				y += 'a' - 'A'
			}
			if x != y {
				return false
			}
			a, b = a[1:], b[1:]
			continue
		}
		x, n := utf8.DecodeRuneInString(a)
		y, m := utf8.DecodeRuneInString(b)
		if x != y && unicode.ToLower(x) != unicode.ToLower(y) {
			return false
		}
		a, b = a[n:], b[m:]
	}
	return a == b
}

// isWordRune is whether c is of a word runOnWords counts.
func isWordRune(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' }

// runOnDistinct is the most different words a run-on loop has.
const runOnDistinct = 8

func isASCIIUnitTrim(c byte) bool {
	return isASCIISpace(c) || c == '.' || c == '!' || c == '?' || c == ',' || c == ';' || c == ':'
}

func unitKeyHashBytes(raw []byte) (uint64, bool) {
	s := trimSpaceBytes(raw)
	for len(s) > 0 && s[len(s)-1] < utf8.RuneSelf && isASCIIUnitTrim(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] >= utf8.RuneSelf {
		s = bytes.TrimRightFunc(s, func(c rune) bool {
			return strings.ContainsRune(".!?。！？,，;；:：…", c) || unicode.IsSpace(c)
		})
	}
	ascii := true
	letters, digits, foundWord := false, false, false
	for _, c := range s {
		if c >= utf8.RuneSelf {
			ascii = false
			break
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			letters = true
		} else if c >= '0' && c <= '9' {
			digits = true
		} else if c != '_' {
			if letters && !digits {
				foundWord = true
			}
			letters, digits = false, false
		}
	}
	if ascii {
		if !foundWord && !(letters && !digits) {
			return 0, false
		}
		limit := min(len(s), unitKept)
		var h uint64 = fnvOffset64
		for i := 0; i < limit; i++ {
			c := s[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			h ^= uint64(c)
			h *= fnvPrime64
		}
		return h, true
	}
	key, ok := unitKey(string(s))
	if !ok {
		return 0, false
	}
	return fnv64aString(key), true
}

// unitKey is what tells a unit apart from others, and whether it counts:
// its words, without case or its closing stop. A unit with no word in it
// — a brace, a rule, box drawing, a row of numbers or hex — is no
// sentence, and is left out.
func unitKey(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimRightFunc(s, func(c rune) bool {
		return strings.ContainsRune(".!?。！？,，;；:：…", c) || unicode.IsSpace(c)
	})
	if !hasWord(s) {
		return "", false
	}
	s = strings.ToLower(s)
	if len(s) > unitKept {
		s = s[:unitKept]
	}
	return s, true
}

// argHasWord says whether s contains a real word for tool-argument loop
// detection: either a non-ASCII letter or an ASCII word of at least two
// letters with no digits. Single-letter escapes like repeated `\n` or
// delimiter runs return false.
func argHasWord(s string) bool {
	letters, digits := 0, false
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			i++
			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
				letters++
				continue
			}
			if b >= '0' && b <= '9' {
				digits = true
				continue
			}
			if b == '_' {
				continue
			}
			if letters >= 2 && !digits {
				return true
			}
			letters, digits = 0, false
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if unicode.IsLetter(c) {
			letters += 2
			continue
		}
		if unicode.IsDigit(c) {
			digits = true
			continue
		}
		if letters >= 2 && !digits {
			return true
		}
		letters, digits = 0, false
	}
	return letters >= 2 && !digits
}

// hasWord says whether s has a word in it: a run of letters with no digit
// in it (Now, Writing, 好), not 0x00, v2 or a hash.
func hasWord(s string) bool {
	letters, digits := false, false
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			i++
			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
				letters = true
				continue
			}
			if b >= '0' && b <= '9' {
				digits = true
				continue
			}
			if b == '_' {
				continue
			}
			if letters && !digits {
				return true
			}
			letters, digits = false, false
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if unicode.IsLetter(c) {
			letters = true
			continue
		}
		if unicode.IsDigit(c) {
			digits = true
			continue
		}
		if letters && !digits {
			return true
		}
		letters, digits = false, false
	}
	return letters && !digits
}
