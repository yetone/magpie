package gateway

import (
	"bytes"
	"strings"
)

// replyEvents keeps, in its spool, what of a reply prevReplyIn reads: of
// a stream, the events it may keep (an item done or the reply's end, by
// name or by type, prevSpanKept); of any other reply, all of it. The deltas, most of a long reply's bytes, went
// to the spool's file only to be passed over when it was read back.
//
// An event is held until the blank line that ends it, as readSSEViews
// reads one: a line ends at \n, and a blank one is empty or a lone \r. A
// held event that names nothing kept is dropped whole, blank line and
// all, which leaves every other event read as it was. One longer than
// replyEventHold is kept, as it comes. What is dropped still counts
// toward the spool's limit (cut), so a reply too long to keep is not
// kept, as before.
type replyEvents struct {
	sp    *spool
	ctype func() string // the reply's Content-Type, asked at its first write
	mode  int8          // 0 before the first write, 1 a stream, 2 a reply kept whole
	ev    []byte        // the event so far, while it may be dropped
	keep  bool          // the event so far is kept and went to the spool
	part  int           // bytes of the line so far, past its last newline
	cr    bool          // the line so far is a lone \r
	seen  int64         // every byte of the reply
}

// replyEventHold is the most of an event held to see whether it is kept:
// a delta is a few hundred bytes.
const replyEventHold = 4 << 10

func newReplyEvents(sp *spool, ctype func() string) *replyEvents {
	return &replyEvents{sp: sp, ctype: ctype}
}

func (r *replyEvents) add(p []byte) {
	r.seen += int64(len(p))
	if r.mode == 0 {
		r.mode = 2
		if strings.Contains(r.ctype(), "event-stream") {
			r.mode = 1
		}
	}
	if r.mode == 2 {
		r.sp.add(p)
		return
	}
	for len(p) > 0 {
		seg, blank := p, false
		if i := bytes.IndexByte(p, '\n'); i >= 0 {
			seg = p[:i+1]
			switch r.part + i {
			case 0:
				blank = true
			case 1:
				blank = r.part == 1 && r.cr || r.part == 0 && seg[0] == '\r'
			}
			r.part, r.cr = 0, false
		} else {
			r.cr = r.part == 0 && len(seg) == 1 && seg[0] == '\r'
			r.part += len(seg)
		}
		p = p[len(seg):]
		r.put(seg)
		if blank {
			r.done()
		}
	}
}

// put adds a piece of the event so far.
func (r *replyEvents) put(seg []byte) {
	if r.keep {
		r.sp.add(seg)
		return
	}
	if len(r.ev)+len(seg) > replyEventHold {
		r.keep = true
		r.sp.add(r.ev)
		r.sp.add(seg)
		r.ev = r.ev[:0]
		return
	}
	r.ev = append(r.ev, seg...)
}

// done ends the event so far: held, it is kept when it names what is.
func (r *replyEvents) done() {
	if !r.keep && len(r.ev) > 0 && prevSpanKept(r.ev) {
		r.sp.add(r.ev)
	}
	r.ev, r.keep = r.ev[:0], false
}

// end is the reply's end: its last event, with no blank line after it,
// is read as the others are.
func (r *replyEvents) end() { r.done() }

// cut is whether the reply isn't all there: more of it came than the
// spool keeps, or the spool failed.
func (r *replyEvents) cut() bool {
	return r.sp.cut() || r.sp.limit >= 0 && r.seen > r.sp.limit
}

// prevSpanKept is whether an event's bytes, its field names and all, may
// be one prevReplyIn keeps (prevEventKept, then the type it decodes): they
// name an item done or the reply's end, or escape a letter, '.' or '_'
// with \u, as a name of one could be written. A \u of anything else (the
// \u003c, \u003e and \u0026 of HTML that encoding/json writes in a delta)
// spells no name, and its event is passed over as when it was read back.
// Every name and data line of the event is in span, so an event read back
// as one of those is kept.
func prevSpanKept(span []byte) bool {
	for _, t := range prevKeptTypes[:3] {
		if bytes.Contains(span, t) {
			return true
		}
	}
	for s := span; ; {
		i := bytes.Index(s, prevKeptTypes[3])
		if i < 0 {
			return false
		}
		s = s[i+2:]
		if len(s) >= 4 && s[0] == '0' && s[1] == '0' {
			if x, y := hexDigit(s[2]), hexDigit(s[3]); x >= 0 && y >= 0 {
				if c := byte(x<<4 | y); c == '.' || c == '_' || 'a' <= c && c <= 'z' {
					return true
				}
			}
		}
	}
}
