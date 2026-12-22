package gateway

import (
	"fmt"
	"hash/fnv"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// A one-shot request (no tools, no reply: a reviewer's verdict, a
// classifier's ask, a document asked about) that pastes a long text is
// asked afresh each call with the text grown at its end and a part after
// it that changes: DeepSeek Harness's auto review sends its policy and one
// user text of the session's history so far, then the action to judge
// (BoxMrChen on X: a fifth of a week's Claude plan in a morning). Claude
// Code marks only the end of what it is sent, so each call matched
// nothing past Claude Code's own prompt and wrote the whole text again.
// Such a request that repeats a long stretch of a recent one is cut into
// blocks at boundaries that depend only on the text before them, and
// marked where the next call can read it (ownMarks): it runs as claude -p
// with Claude Code's own marks off, as a client's marks do (clientCache).

// ownChunk is how long, at least, a block of a one-shot request's text
// is (ownCuts). Each call writes again up to a block past what the last
// one wrote.
const ownChunk = 4 << 10

// ownMarksAt is how much of an earlier one-shot request's text a request
// repeats before a run that is claude -p anyway marks it: about 1,000
// tokens, as little as Anthropic caches.
const ownMarksAt = 4 << 10

// ownFor is how long a one-shot request's text is remembered: an hour's
// cache, the longest a mark keeps.
const ownFor = time.Hour

// ownKept caps the boundaries remembered; past it the expired go, and
// then every one.
const ownKept = 1 << 15

// ownMarks are the blocks magpie cuts a one-shot request's text into, and
// which of them it marks: parts by message, each piece's end a block's.
type ownMarks struct {
	parts map[int][]ownPiece
	// repeated is how much of an earlier request's text this one repeats
	repeated int
	marks    int
}

type ownPiece struct {
	text string
	// cut: the piece ends at a boundary, which ends a block
	cut, mark bool
}

// ownSeen is a boundary of a one-shot request's text, by the hash of what
// comes before it: when it was last sent, and whether a run marked it.
type ownSeen struct {
	at     time.Time
	marked bool
}

// ownText is the text of a one-shot request that magpie can mark itself:
// messages from the user only, with no reply and no tools, their every
// part that goes as the human's words (movedParts) a text. ok is false
// for any other request.
func ownText(req *Request) (text []string, ok bool) {
	if len(req.Tools) > 0 || len(req.Messages) == 0 || hasReply(req.Messages) {
		return nil, false
	}
	moved := movedParts(req.Messages)
	for i, m := range req.Messages {
		if m.Role != "user" {
			return nil, false
		}
		for j, p := range m.Parts {
			if moved[i][j] {
				continue
			}
			if p.Kind != Text {
				return nil, false
			}
			text = append(text, p.Text)
		}
	}
	return text, true
}

// ownCuts are where text is cut into blocks: at the first line's end at
// least ownChunk after the last cut and within another ownChunk, else
// 2·ownChunk on, at the start of a character. A cut depends on the text
// up to it only (and, inside a long line, the rest of the character
// there), so a later request whose text repeats this one's so far is cut
// the same up to where they differ.
func ownCuts(text string) []int {
	var cuts []int
	for pos := 0; pos+ownChunk < len(text); {
		at := pos + ownChunk
		window := text[at:min(at+ownChunk, len(text))]
		if i := strings.IndexByte(window, '\n'); i >= 0 {
			at += i + 1
		} else if at+ownChunk < len(text) {
			at = runeCut(text, at+ownChunk)
		} else {
			break // decided by what comes after the text so far
		}
		if at >= len(text) {
			break
		}
		cuts = append(cuts, at)
		pos = at
	}
	return cuts
}

// runeCut is at, or the start of the character text[:at] ends part of:
// read from the bytes before at, so the cut depends on them only.
func runeCut(text string, at int) int {
	for s := at - 1; s >= 0 && s >= at-utf8.UTFMax; s-- {
		if utf8.RuneStart(text[s]) {
			if utf8.FullRuneInString(text[s:at]) {
				return at
			}
			return s
		}
	}
	return at
}

// ownMarks is how req's text is cut and marked by magpie, nil when it
// isn't: req must be one-shot (ownText) and repeat at least at bytes of a
// one-shot request sent within ownFor, by the same account under the same
// instructions and model. Every boundary of a long enough text is
// remembered, so the next call finds what this one repeats.
//
// The marks (four at most) go on the last boundary an earlier run marked,
// which this run reads; the last one it repeats, the end of what is
// likely the next call's too; and the last two of its own, read by a next
// call whose text changes after them only.
func (b *subscriptionBridge) ownMarks(req *Request, owner string, at int) *ownMarks {
	parts, ok := ownText(req)
	if !ok {
		return nil
	}
	text := strings.Join(parts, "")
	if len(text) < ownMarksAt {
		return nil
	}
	cuts := ownCuts(text)
	if len(cuts) == 0 {
		return nil
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%v\x00", owner, req.Model, withoutBillingHeader(req.System), callerContext(req.Messages), envNote(req), toolChoiceAsk(req), req.Effort, req.ThinkOff)
	hashes := make([]uint64, len(cuts))
	// a part's end is hashed too: the same words split otherwise are told
	// in other blocks
	var ends []int
	n := 0
	for _, p := range parts {
		n += len(p)
		ends = append(ends, n)
	}
	pos, e := 0, 0
	for i, c := range cuts {
		for ; e < len(ends) && ends[e] <= c; e++ {
			io.WriteString(h, text[pos:ends[e]])
			h.Write([]byte{0})
			pos = ends[e]
		}
		io.WriteString(h, text[pos:c])
		pos = c
		hashes[i] = h.Sum64()
	}

	now := time.Now()
	b.ownMu.Lock()
	defer b.ownMu.Unlock()
	if b.ownSeen == nil {
		b.ownSeen = map[uint64]ownSeen{}
	}
	if len(b.ownSeen)+len(hashes) > ownKept {
		for k, s := range b.ownSeen {
			if now.Sub(s.at) > ownFor {
				delete(b.ownSeen, k)
			}
		}
		if len(b.ownSeen)+len(hashes) > ownKept {
			clear(b.ownSeen)
		}
	}
	read, same := -1, -1
	for i := len(hashes) - 1; i >= 0 && read < 0; i-- {
		s, ok := b.ownSeen[hashes[i]]
		if !ok || now.Sub(s.at) > ownFor {
			continue
		}
		if same < 0 {
			same = i
		}
		if s.marked {
			read = i
		}
	}
	var marked map[int]bool
	if same >= 0 && cuts[same] >= at {
		marked = map[int]bool{}
		for _, i := range []int{read, same, len(cuts) - 1, len(cuts) - 2} {
			if i >= 0 && len(marked) < 4 {
				marked[i] = true
			}
		}
	}
	for i, k := range hashes {
		s := b.ownSeen[k]
		b.ownSeen[k] = ownSeen{at: now, marked: s.marked || marked[i]}
	}
	if marked == nil {
		return nil
	}

	plan := &ownMarks{parts: map[int][]ownPiece{}, repeated: cuts[same], marks: len(marked)}
	moved := movedParts(req.Messages)
	start, next := 0, 0
	for i, m := range req.Messages {
		for j, p := range m.Parts {
			if moved[i][j] {
				continue
			}
			end, from := start+len(p.Text), start
			for next < len(cuts) && cuts[next] <= end {
				plan.parts[i] = append(plan.parts[i], ownPiece{text: text[from:cuts[next]], cut: true, mark: marked[next]})
				from = cuts[next]
				next++
			}
			if from < end {
				plan.parts[i] = append(plan.parts[i], ownPiece{text: text[from:end]})
			}
			start = end
		}
	}
	return plan
}

// cut is message i's parts as magpie's own marks cut them: each piece
// ending at a boundary a block of its own, marked for ttl's cache where
// ownMarks marks it. parts are the message's that go as the human's words.
func (o *ownMarks) cut(i int, parts []Part, ttl string) []Part {
	pieces, ok := o.parts[i]
	if !ok {
		return parts
	}
	out := make([]Part, 0, len(pieces))
	for _, p := range pieces {
		part := Part{Kind: Text, Text: p.text, block: p.cut}
		if p.mark {
			part.cache, part.block = ttl, true
		}
		out = append(out, part)
	}
	return out
}
