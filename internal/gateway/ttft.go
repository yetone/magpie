package gateway

// Time to first token (#196): how long a streamed reply took to begin —
// the first of its text, reasoning or a tool call — and to show its first
// text, so how fast a model writes can be told from how long it thought
// or waited. Read off the stream as it goes to the agent, in the agent's
// protocol, whichever the vendor spoke: one place for every way a reply
// comes, translated or not. A reply that isn't streamed isn't timed.

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// firstMost is the most of a stream read for its first tokens: a reply
// that is all tool calls has no text to wait for.
const firstMost = 8 << 20

// firstToken times a stream's first content and first text from start,
// and when the rest of its content came (flowMs).
type firstToken struct {
	onFirst                  func(int64)
	start                    time.Time
	first                    time.Duration // to the first content; 0 until it comes
	text                     time.Duration // to the first text
	reasoning, lastReasoning time.Duration
	// think: the first sign of reasoning of any kind, seen or sealed — a
	// reasoning delta, a Responses reasoning item's start, an Anthropic
	// thinking block's start, a Gemini thought — before or after the first
	// text. A reply's speed is all its output over the time from its first
	// output of any kind, this or its first content, to its end
	// (usage.DecodeOf, Archivemylife on X: reasoning and tool calls are
	// tokens too); 0 when the reply showed no sign of when it reasoned
	think time.Duration
	// marked: think is a reasoning item's or thinking block's start, or
	// sealed thinking, which come as the model begins to think; else it is
	// a reasoning delta, which tells when only once the deltas span 100 ms
	// (reasoningMs)
	marked bool
	// lastThink: the last sign of reasoning, which with think says whether
	// the deltas were paced or one burst
	lastThink time.Duration
	hidden    bool // redacted thinking cannot be timed by its visible portion
	// sealed: the first sign of reasoning was sealed thinking that came
	// whole once the model had thought, not as it began: a redacted
	// thinking block, or a reasoning item that turned up already holding
	// its encrypted content (unseenReasoning)
	sealed bool
	// started: that sealed thinking came as a reasoning item's start,
	// which may then stream its reasoning beside its encrypted content,
	// a vendor's stand-in rather than a seal, one that does is timed from
	// the start, not from its request (unseenReasoning)
	started bool
	// shown: the bytes of reasoning text the stream showed, which beside
	// the reasoning tokens the vendor counted says whether the stream
	// showed the reasoning or only a summary of it (unseenReasoning)
	shown int
	// translated: the reply was translated from another protocol, so a
	// thinking block's or reasoning item's start the client saw is the
	// translator's, and tells nothing of when the model began; upThought:
	// the upstream sent a sign of reasoning, which, sealed first, sets
	// sealed (streamTranslated)
	translated, upThought bool
	// summarized: the reasoning shown was a summary translated from another
	// protocol (continuation's summaryUpstream), whose thinking block opens
	// at the summary's first words, after the reasoning it sums up began, so
	// it tells no start (#1463)
	summarized bool
	// again: the reply reasoned again after its first text (a Codex
	// preamble, "I'll look at the tests", then its thinking, then a tool
	// call: Archivemylife on X), and nothing has come after that
	// reasoning yet. The answer the speed is counted over starts at what
	// comes next, so text then moves to it: counted from the preamble, the
	// window held the thinking, and the reply read as one burst at its
	// end and told no speed
	again bool
	off   bool // not a stream, or read as far as it is
	began bool
	read  int
	pend  []byte
	// looked: of pend, from its front, known to end no event (eventUnended)
	looked int
	// flow: how many bytes of content events had come by each time, one
	// mark a millisecond, from the first content on
	flow []flowMark
	sum  int
}

// flowMark is how many bytes of content events had come by ms from
// start: int32s, half the size of a Duration and an int, as a stream is
// cut at firstMost (8 MiB) bytes long before a sum or a ms runs out
type flowMark struct {
	ms, sum int32
}

// see reads what was written of the reply.
func (f *firstToken) see(b []byte) {
	if f.off || len(b) == 0 {
		return
	}
	if !f.began {
		// a JSON reply is no stream
		if t := bytes.TrimLeft(b, " \t\r\n"); len(t) == 0 {
			return
		} else if t[0] == '{' || t[0] == '[' {
			f.off = true
			return
		}
		f.began = true
	}
	if f.read += len(b); f.read > firstMost {
		f.off, f.pend = true, nil
		return
	}
	// the events are read where they are, b itself when nothing is left
	// of the last write: what is read of them isn't kept, and only an
	// event's part to come is copied (a copy of every write was an
	// allocation an event of every reply)
	p, own, from := b, len(f.pend) > 0, 0
	if own {
		f.pend = append(f.pend, b...)
		p, from = f.pend, f.looked
	}
	d := max(time.Since(f.start), time.Millisecond)
	for !f.off {
		end := eventEndFrom(p, from)
		from = 0
		if end < 0 {
			break
		}
		ev := p[:end]
		p = p[end:]
		if f.text > 0 {
			// the first text is known: what is left to tell is when the
			// rest came, which a quicker look tells, and whether the reply
			// reasoned again after it (again)
			if mayReason(ev) {
				_, _, reasoning, hidden, said := timingParts(ev)
				f.hidden, f.shown = f.hidden || hidden, f.shown+said
				if reasoning || hidden || reasoningItem(ev) || thinkingBlock(ev) {
					f.again, f.lastReasoning = true, d
					if !reasoning || hidden || !summaryPart(ev) {
						f.seal(ev, hidden)
						f.thought(d, hidden || !reasoning)
					}
					if flowContent(ev) {
						f.mark(d, len(ev))
					}
					continue
				}
			}
			if flowContent(ev) {
				f.mark(d, len(ev))
				if f.again {
					f.text, f.again = d, false
				}
			}
			continue
		}
		content, text, reasoning, hidden, said := timingParts(ev)
		f.hidden, f.shown = f.hidden || hidden, f.shown+said
		if hidden || mayReason(ev) && (reasoningItem(ev) || thinkingBlock(ev)) {
			f.seal(ev, hidden)
			f.thought(d, true)
		} else if reasoning && !summaryPart(ev) {
			f.thought(d, false)
		}
		if reasoning {
			if f.reasoning == 0 {
				f.reasoning = d
			}
			f.lastReasoning = d
		}
		if !content && !text {
			continue
		}
		if f.first == 0 {
			f.first = d
			if f.onFirst != nil {
				f.onFirst(d.Milliseconds())
			}
		}
		f.mark(d, len(ev))
		if text {
			f.text = d
		}
	}
	f.looked = eventUnended(p)
	switch {
	case f.off || len(p) == 0:
		f.pend = nil
	case own:
		f.pend = p
	default:
		f.pend = append([]byte(nil), p...)
	}
}

// mayReason: an event that can carry reasoning, or a reasoning item's
// start or end, told by a look rather than a parse, so the events of an
// answer after its first text are still only looked at (see).
func mayReason(ev []byte) bool {
	return bodyHas(ev, "reasoning") || bodyHas(ev, "thinking") || bodyHas(ev, "encrypted_content") || bodyHas(ev, `"thought"`)
}

// summaryPart: a Responses reasoning summary's words or a Gemini thought,
// a summary written after some of the reasoning it sums up, so its first
// words tell no start of it (hidesReasoning, #1463). A Responses reasoning
// item's start, before its summary, does.
func summaryPart(ev []byte) bool {
	return bodyHas(ev, "reasoning_summary") || bodyHas(ev, `"candidates"`) && bodyHas(ev, `"thought"`)
}

// sseStrLen returns the decoded UTF-8 byte length of a JSON string token
// without allocating when the string contains no backslash escapes.
func sseStrLen(raw []byte) int {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return 0
	}
	inner := raw[1 : len(raw)-1]
	if len(inner) == 0 {
		return 0
	}
	if bytes.IndexByte(inner, '\\') < 0 {
		return len(inner)
	}
	n, _ := unquotedLen(raw)
	return n
}

// sseStrEq reports whether raw is a JSON string equal to want without
// allocating for unescaped strings.
func sseStrEq(raw []byte, want string) bool {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return false
	}
	inner := raw[1 : len(raw)-1]
	if bytes.IndexByte(inner, '\\') < 0 {
		return string(inner) == want
	}
	s, ok := unquoteJSON(raw)
	return ok && s == want
}

// reasoningItem: a Responses reasoning item's start or end, which streams
// nothing of the thinking it holds when its summary is off.
func reasoningItem(ev []byte) bool {
	if !bodyHas(ev, "output_item.") {
		return false
	}
	_, data := eventPartsBytes(ev)
	raw := trimJSON(data)
	if len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw) {
		return false
	}
	var itemRaw []byte
	eachMember(raw, func(k, v []byte) bool {
		if keyIs(k, "item") {
			itemRaw = v
		}
		return true
	})
	if len(itemRaw) < 2 || itemRaw[0] != '{' {
		return false
	}
	var typRaw []byte
	eachMember(itemRaw, func(k, v []byte) bool {
		if keyIs(k, "type") {
			typRaw = v
		}
		return true
	})
	return sseStrEq(typRaw, "reasoning")
}

// reasoningItemStart: a Responses reasoning item's start, the event that
// opens it before its summary is written: testdata/workbuddy-responses-
// item-start.json has it and its first summary delta in the same
// millisecond, and testdata/codex-preamble-reasoning-tool.json at 3.2 s
// with its first summary part 7.3 s later. What the item carries there is a
// vendor's stand-in or nothing yet, not thinking that came whole, so only an
// item first seen at its done, or a redacted block, seals (seal). Its own
// type says which event it is, never the bytes of its values: a sealed
// item's encrypted content may spell an event's name
func reasoningItemStart(ev []byte) bool {
	_, data := eventParts(ev)
	var v struct {
		Type string `json:"type"`
		Item *struct {
			Type string `json:"type"`
		} `json:"item"`
	}
	return json.Unmarshal(data, &v) == nil && v.Type == "response.output_item.added" && v.Item != nil && v.Item.Type == "reasoning"
}

// seal notes sealed thinking at the first sign of reasoning, unless that
// sign is an item's start: one that opens and then streams its reasoning is
// timed from the opening, not from its request (started, unseenReasoning).
// A start after the reply's first content is a later thought (again), which
// DecodeOf never windows from, so it tells nothing
func (f *firstToken) seal(ev []byte, hidden bool) {
	if !hidden || f.think != 0 {
		return
	}
	f.sealed = true
	f.started = f.first == 0 && reasoningItemStart(ev)
}

// thinkingBlock: an Anthropic thinking block's start, which comes as the
// model begins to think, whether its thinking then streams or is omitted.
func thinkingBlock(ev []byte) bool {
	if !bodyHas(ev, "content_block_start") {
		return false
	}
	_, data := eventPartsBytes(ev)
	raw := trimJSON(data)
	if len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw) {
		return false
	}
	var cbRaw []byte
	eachMember(raw, func(k, v []byte) bool {
		if keyIs(k, "content_block") {
			cbRaw = v
		}
		return true
	})
	if len(cbRaw) < 2 || cbRaw[0] != '{' {
		return false
	}
	var typRaw []byte
	eachMember(cbRaw, func(k, v []byte) bool {
		if keyIs(k, "type") {
			typRaw = v
		}
		return true
	})
	return sseStrEq(typRaw, "thinking") || sseStrEq(typRaw, "redacted_thinking")
}

// thought notes a sign of reasoning at d, the first one kept; marked
// says it is a start or sealed thinking rather than a delta.
func (f *firstToken) thought(d time.Duration, marked bool) {
	if f.think == 0 {
		f.think, f.marked = d, marked
	}
	f.lastThink = d
}

// flowMost is the most marks kept: a reply that took longer than this many
// distinct milliseconds to come has its flow untold (flowMs).
const flowMost = 1 << 16

// mark counts n bytes of content as come by d.
func (f *firstToken) mark(d time.Duration, n int) {
	f.sum += n
	ms := int32(d.Milliseconds())
	if k := len(f.flow); k > 0 && f.flow[k-1].ms == ms {
		f.flow[k-1].sum = int32(f.sum)
		return
	}
	if len(f.flow) >= flowMost {
		f.off, f.pend, f.flow = true, nil, nil
		return
	}
	f.flow = append(f.flow, flowMark{ms, int32(f.sum)})
}

// flowContent: a server-sent event of a reply that carries content, told by
// a look rather than a parse: a delta of any protocol, or Gemini's parts.
// The end of a reply (Responses' response.completed, which says the whole
// reply again) carries none.
func flowContent(ev []byte) bool {
	return bodyHas(ev, "delta") || bodyHas(ev, `"parts"`)
}

// flowMs is how long the content of a reply took to come from its decode's
// start from (its first content, or first text, as ms): the time its middle
// 80% of content bytes took, scaled to the whole, so a reply that came
// evenly gets its whole window, and one that came in a burst — the vendor
// wrote it all at once after its first content (John on Discord: 1,367
// tok/s from Kimi Code) — gets next to none, and tells no speed
// (usage.DecodeOf). At least 1 when told; 0 when it can't be: no content
// after from, or a stream read too far to keep (flowMost, firstMost).
func (f *firstToken) flowMs(from int64) int64 {
	if from <= 0 || len(f.flow) == 0 || f.read > firstMost {
		return 0
	}
	base := 0
	for _, m := range f.flow {
		if int64(m.ms) >= from {
			break
		}
		base = int(m.sum)
	}
	total := f.sum - base
	if total <= 0 {
		return 0
	}
	at := func(share int) int64 {
		for _, m := range f.flow {
			if (int(m.sum)-base)*100 >= total*share && int64(m.ms) >= from {
				return int64(m.ms)
			}
		}
		return int64(f.flow[len(f.flow)-1].ms)
	}
	return max((at(90)-at(10))*10/8, 1)
}

// ms are the two as milliseconds from start, 0 for none.
func (f *firstToken) ms() (first, text int64) {
	return f.first.Milliseconds(), f.text.Milliseconds()
}

// firstKind says whether a server-sent event of a reply, in any protocol an
// agent speaks, carries content — text, reasoning or a tool call — and
// whether that is text the reader sees.
func firstKind(ev []byte) (content, text bool) {
	content, text, _, _ = timingKind(ev)
	return
}

func timingKind(ev []byte) (content, text, reasoning, hidden bool) {
	content, text, reasoning, hidden, _ = timingParts(ev)
	return
}

// timingParts is timingKind, and how many bytes of reasoning text the
// event carries (said): a delta's text, as the wire wrote it.
func timingParts(ev []byte) (content, text, reasoning, hidden bool, said int) {
	name, data := eventPartsBytes(ev)
	// only deltas, a tool call's start and Gemini's parts carry any: the
	// rest go by unread
	if len(data) == 0 || !(bodyHas(data, "delta") || bodyHas(data, `"parts"`) ||
		bodyHas(data, "content_block_start") || bodyHas(data, "output_item.added") || bodyHas(data, "encrypted_content")) {
		return false, false, false, hidden, 0
	}
	raw := trimJSON(data)
	var h eventHead
	read := h.read(raw) // whole and valid: not checked again
	if !read && (len(raw) < 2 || raw[0] != '{' || !jsonCheck(raw)) {
		return false, false, false, hidden, 0
	}
	var typRaw, deltaRaw, cbRaw, itemRaw, choicesRaw, candRaw []byte
	if read && !h.more {
		typRaw, deltaRaw = h.raw(h.typ), h.raw(h.delta)
	} else {
		eachMember(raw, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				typRaw = v
			case keyIs(k, "delta"):
				deltaRaw = v
			case keyIs(k, "content_block"):
				cbRaw = v
			case keyIs(k, "item"):
				itemRaw = v
			case keyIs(k, "choices"):
				choicesRaw = v
			case keyIs(k, "candidates"):
				candRaw = v
			}
			return true
		})
	}
	var itemTypeRaw, itemEncRaw []byte
	if len(itemRaw) >= 2 && itemRaw[0] == '{' {
		eachMember(itemRaw, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				itemTypeRaw = v
			case keyIs(k, "encrypted_content"):
				itemEncRaw = v
			}
			return true
		})
		if sseStrLen(itemEncRaw) > 0 {
			hidden = true
		}
	}
	var cbTypeRaw []byte
	if len(cbRaw) >= 2 && cbRaw[0] == '{' {
		eachMember(cbRaw, func(k, v []byte) bool {
			if keyIs(k, "type") {
				cbTypeRaw = v
			}
			return true
		})
		if sseStrEq(cbTypeRaw, "redacted_thinking") {
			hidden = true
		}
	}
	var typBytes []byte
	if len(typRaw) >= 2 && typRaw[0] == '"' {
		inner := typRaw[1 : len(typRaw)-1]
		if bytes.IndexByte(inner, '\\') < 0 {
			typBytes = inner
		} else if s, ok := unquoteJSON(typRaw); ok {
			typBytes = []byte(s)
		}
	}
	if len(typBytes) == 0 {
		typBytes = name
	}
	switch string(typBytes) {
	case "content_block_delta": // Anthropic
		if len(deltaRaw) >= 2 && deltaRaw[0] == '{' {
			var txtRaw, thinkRaw, partialRaw []byte
			eachMember(deltaRaw, func(k, v []byte) bool {
				switch {
				case keyIs(k, "text"):
					txtRaw = v
				case keyIs(k, "thinking"):
					thinkRaw = v
				case keyIs(k, "partial_json"):
					partialRaw = v
				}
				return true
			})
			switch {
			case sseStrLen(txtRaw) > 0:
				return true, true, reasoning, hidden, 0
			case len(thinkRaw) > 2:
				if tl := sseStrLen(thinkRaw); tl > 0 {
					return true, false, true, false, tl
				}
			}
			if sseStrLen(partialRaw) > 0 {
				return true, false, reasoning, hidden, 0
			}
		}
		return false, false, false, hidden, 0
	case "content_block_start":
		if sseStrEq(cbTypeRaw, "tool_use") || sseStrEq(cbTypeRaw, "server_tool_use") {
			return true, false, reasoning, hidden, 0
		}
		return false, false, false, hidden, 0
	case "response.output_text.delta", "response.refusal.delta": // Responses
		ok := filled(deltaRaw)
		return ok, ok, false, false, 0
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta",
		"response.reasoning.delta", "response.reasoning_summary.delta",
		"response.function_call_arguments.delta", "response.custom_tool_call_input.delta":
		ok := filled(deltaRaw)
		switch string(typBytes) {
		case "response.reasoning_text.delta", "response.reasoning_summary_text.delta",
			"response.reasoning.delta", "response.reasoning_summary.delta":
			return ok, false, ok, false, reasoningBytes(deltaRaw)
		}
		return ok, false, false, false, 0
	case "response.output_item.added":
		if sseStrEq(itemTypeRaw, "function_call") || sseStrEq(itemTypeRaw, "custom_tool_call") {
			return true, false, reasoning, hidden, 0
		}
		return false, false, false, hidden, 0
	}
	if len(choicesRaw) >= 2 && choicesRaw[0] == '[' { // Chat
		early := false
		eachElement(choicesRaw, func(el []byte) bool {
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
			var cRaw, refRaw, rcRaw, rRaw, rtRaw, tcRaw, fcRaw []byte
			eachMember(dRaw, func(k, v []byte) bool {
				switch {
				case keyIs(k, "content"):
					cRaw = v
				case keyIs(k, "refusal"):
					refRaw = v
				case keyIs(k, "reasoning_content"):
					rcRaw = v
				case keyIs(k, "reasoning"):
					rRaw = v
				case keyIs(k, "reasoning_text"):
					rtRaw = v
				case keyIs(k, "tool_calls"):
					tcRaw = v
				case keyIs(k, "function_call"):
					fcRaw = v
				}
				return true
			})
			hasR := filled(rcRaw) || filled(rRaw) || filled(rtRaw)
			reasoning = reasoning || hasR
			said += reasoningBytes(rcRaw) + reasoningBytes(rRaw) + reasoningBytes(rtRaw)
			if filled(cRaw) || filled(refRaw) {
				early = true
				return false
			}
			if hasR || filled(tcRaw) || filled(fcRaw) {
				content = true
			}
			return true
		})
		if early {
			return true, true, reasoning, hidden, said
		}
	}
	if len(candRaw) >= 2 && candRaw[0] == '[' { // Gemini
		early := false
		eachElement(candRaw, func(el []byte) bool {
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
				var txtRaw, thoughtRaw, fcRaw []byte
				eachMember(p, func(k, v []byte) bool {
					switch {
					case keyIs(k, "text"):
						txtRaw = v
					case keyIs(k, "thought"):
						thoughtRaw = v
					case keyIs(k, "functionCall"):
						fcRaw = v
					}
					return true
				})
				thought := len(thoughtRaw) == 4 && string(thoughtRaw) == "true"
				tl := sseStrLen(txtRaw)
				switch {
				case tl > 0 && !thought:
					early = true
					return false
				case tl > 0, filled(fcRaw):
					content = true
					reasoning = reasoning || thought && tl > 0
					if thought {
						said += tl
					}
				}
				return true
			})
			return !early
		})
		if early {
			return true, true, reasoning, hidden, said
		}
	}
	return content, false, reasoning, hidden, said
}

// reasoningBytes is the length of a delta's text as the wire wrote it, its quotes
// left out: escapes count as written, which only ever counts more.
func reasoningBytes(raw json.RawMessage) int {
	if !filled(raw) {
		return 0
	}
	return max(len(bytes.TrimSpace(raw))-2, 0)
}

// eventPartsBytes returns an SSE event's name and joined data bytes without
// allocating on the common single-data-line case.
func eventPartsBytes(ev []byte) (name, data []byte) {
	copied := false
	for len(ev) > 0 {
		var ln []byte
		if nl := bytes.IndexByte(ev, '\n'); nl >= 0 {
			ln, ev = ev[:nl], ev[nl+1:]
		} else {
			ln, ev = ev, nil
		}
		for len(ln) > 0 && ln[len(ln)-1] == '\r' {
			ln = ln[:len(ln)-1]
		}
		switch {
		case len(ln) >= 6 && string(ln[:6]) == "event:":
			name = bytes.TrimSpace(ln[6:])
		case len(ln) >= 5 && string(ln[:5]) == "data:":
			part := bytes.TrimSpace(ln[5:])
			if len(part) == 0 {
				continue
			}
			if len(data) == 0 {
				data = part
			} else {
				if !copied {
					buf := make([]byte, len(data), len(data)+len(part))
					copy(buf, data)
					data = buf
					copied = true
				}
				data = append(data, part...)
			}
		}
	}
	return name, data
}

// eventParts are a server-sent event's name and its data lines joined.
func eventParts(ev []byte) (name string, data []byte) {
	nb, db := eventPartsBytes(ev)
	if len(nb) > 0 {
		name = string(nb)
	}
	return name, db
}

// filled is a JSON value with something in it.
func filled(raw json.RawMessage) bool {
	switch string(bytes.TrimSpace(raw)) {
	case "", "null", `""`, "[]", "{}":
		return false
	}
	return true
}

// flowFor is flowMs from where a reply's speed is counted from, as
// usage.DecodeOf counts it: its first text when it reasoned, else its
// first content.
func (f *firstToken) flowFor(reasoning int) int64 {
	if reasoning > 0 && f.text > 0 {
		return f.flowMs(f.text.Milliseconds())
	}
	return f.flowMs(f.first.Milliseconds())
}

// hidesReasoning excludes sealed thinking and Responses summaries even when
// the upstream omits a separate reasoning-token count. It also marks a
// reply whose reasoning streamed while counted, its usage's reasoning
// tokens, is 0 (#4545): that count is unknown, not none. Anthropic's usage
// never splits thinking out of output_tokens (DeepSeek's Anthropic endpoint
// streamed 33 thinking deltas and said only output_tokens 35), and a Chat
// vendor may send reasoning_content with no completion_tokens_details. The
// record's Reasoning stays the vendor's 0, never an estimate.
func (f *firstToken) hidesReasoning(proto provider.Protocol, counted int) bool {
	return f.hidden || f.reasoning > 0 && (counted <= 0 || proto == provider.Responses || proto == provider.Gemini || proto == provider.CodeAssist || proto == ixProto)
}

// reasoningMs is when the reply first showed it was reasoning, as ms from
// start (think), in any protocol: 0 when it showed no sign of it, or its
// only signs were reasoning deltas that came at once, a buffered burst
// whose writing the stream didn't show, or a summary (summaryPart, or one
// translated from another protocol: summarized).
func (f *firstToken) reasoningMs() int64 {
	if f.think == 0 || f.summarized || (!f.marked || f.translated) && f.lastThink-f.think < 100*time.Millisecond {
		return 0
	}
	return f.think.Milliseconds()
}

// shownPerToken is the fewest bytes of reasoning text a stream shows for
// each reasoning token its vendor counted when it shows the reasoning
// itself. Raw reasoning comes to about 3 bytes a token or more (WorkBuddy
// DeepSeek's, testdata/reasoning-speed-visible.json: 108 bytes for 37
// tokens), a summary to a fraction of one (gpt-6.1-sol's,
// testdata/codex-preamble-reasoning-tool.json: 112 bytes for 609).
const shownPerToken = 1

// unseenReasoning says the reply reasoned where its stream didn't show the
// reasoning being written, so that its first sign, if any, came after some
// of it, and its speed's window has to begin before it (reasonedFrom,
// Anotiaww on X: a hidden-reasoning model's speed counted every output
// token over a window from its first visible event and read many times
// its pace, and the replies that showed no sign and no text, over half of
// them, were left out). That is reasoning its vendor counted with no sign
// of when it was written (none of it streamed, a summary, or deltas that
// came at once); sealed thinking that came whole, or an item's start that
// then showed nothing of it (one that did stream its reasoning is told by
// when it began); or deltas, with no
// thinking block or reasoning item begun before them, that showed under
// shownPerToken bytes for each counted reasoning token: a summary passed
// on as plain reasoning, as a plugin's Gemini thoughts are. counted is the
// vendor's reasoning tokens. Reasoning the stream showed beginning (a
// thinking block's or reasoning item's start) or the whole of as it went
// is told by its first sign, as before.
func (f *firstToken) unseenReasoning(counted int) bool {
	switch {
	case counted <= 0 && f.reasoning == 0 && !f.hidden:
		return false // it showed no reasoning, and none was counted
	case f.reasoningMs() == 0:
		return true
	case f.sealed && (f.shown == 0 || !f.started):
		// sealed thinking that came whole, or an item's start with nothing
		// of its reasoning shown after it
		return true
	}
	return (!f.marked || f.translated) && counted > 0 && f.read <= firstMost && f.shown < shownPerToken*counted
}

// reasonedFrom is the reply's first reasoning as ms from base: its first
// sign, or, when its stream didn't show the reasoning being written
// (unseenReasoning), the time its request went to the vendor (out), the
// earliest the vendor could have begun it, at least 1 and never after its
// first content. 0 when it showed no sign and that can't be told: it wasn't
// streamed, or there was no reasoning.
func (f *firstToken) reasonedFrom(base, out time.Time, counted int) int64 {
	if f.first > 0 && f.unseenReasoning(counted) {
		return min(max(out.Sub(base).Milliseconds(), 1), max(f.start.Add(f.first).Sub(base).Milliseconds(), 1))
	}
	if f.reasoningMs() == 0 {
		return 0
	}
	return max(sinceStart(f.start.Sub(base), f.think), 1)
}
