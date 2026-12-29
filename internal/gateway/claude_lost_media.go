package gateway

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A client may send its conversation back with the images and files of
// earlier messages taken out (#1382): Hana's pre-step hook replaces each
// image before the last reply with a line of text, in the tool result or
// user message that held it, so pi-ai's Chat Completions body no longer
// has the user message of the tool results' images ("Attached image(s)
// from tool result:" and the images) and each result's text has the line
// added to its end. The run that had the conversation was given the
// images, and its Claude Code still holds them: told the conversation
// anew, it would write all of it to the prompt cache again, at each step
// after one that read an image. lostMedia tells this rewrite from any
// other by its shape, not the client's words for it.
//
// A client may also send the images back in a later request, and take
// them out again in the next (Yqihotaru on X): its history keeps them,
// and only some of its requests take them out. mediaMoved tells either
// way apart from any other change, in any turn of the conversation.

// wordPart is a part of a message as hashMessages reads it: its kind and
// its words, and for a tool result how many images it carried beside them.
type wordPart struct {
	kind  Kind
	words string
	media int
}

// messageParts is each message's parts as hashMessages reads them, those
// with no words left out. A call is told by its place among the
// conversation's calls, and a result by the call it answers.
func messageParts(msgs []Message) [][]wordPart {
	out := make([][]wordPart, len(msgs))
	n, calls := 0, map[string]int{} // a call's id → its place
	for i, m := range msgs {
		for _, p := range m.Parts {
			var s string
			media := 0
			switch p.Kind {
			case Text:
				if m.Role == "user" && contextNudge(p.Text) {
					continue
				}
				s = withoutContextTag(p.Text)
			case ToolCall:
				n++
				calls[p.ID] = n
				s = fmt.Sprintf("\x01call %s #%d", p.Name, n)
			case ToolResult:
				k := "?"
				if n, ok := calls[p.CallID]; ok {
					k = fmt.Sprint(n)
				}
				s = fmt.Sprintf("\x01result #%s %s", k, withoutContextTag(p.Text))
				media = len(p.Images)
			case File:
				s = fmt.Sprintf("\x01file %s %d %s", p.MediaType, len(p.Data), p.URL)
			case Image:
				s = fmt.Sprintf("\x01image %d %s", len(p.Data), p.URL)
			default:
				continue
			}
			if words := strings.Join(strings.Fields(s), " "); words != "" {
				out[i] = append(out[i], wordPart{p.Kind, words, media})
			}
		}
	}
	return out
}

// contextTagRe is the tag billion-context (bili, the Library's context
// middleware) puts at the start of each message's text, its own name for
// the message and its size: <acp tokens="984" type="text" time="2026-12-01
// 13:58:42">m00001</acp> and a newline (acpTag in its renderMessage; the
// time only with its message timestamps on, its default; the tokens as
// formatTokens writes them, 1.2K or 12K past a thousand).
var contextTagRe = lazyre.New(`^<acp tokens="[0-9]+(?:\.[0-9])?K?" type="[^"<>\n]*"(?: time="[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}")?>m[0-9]{4,}</acp>\n?`)

// withoutContextTag is s without the tag bili starts it with, if it has
// one (#8189). bili sits between Claude Code and magpie, and gives every
// message its tag, a reply too: but only once the reply is in the
// conversation, in the request after the one it answered. The run kept
// its reply as it said it, and the client's next turn came back with the
// reply tagged, so its conversation was none the run had: every turn was
// told to a new Claude Code in one message, 200K of it written to the
// 1h cache again for a four-token question, and only Claude Code's own
// prompt read from it. The tag is bili's alone, a name and a count it
// keeps the same in every request after; a run whose agent didn't see it
// on its own reply loses nothing it said.
func withoutContextTag(s string) string {
	if !strings.HasPrefix(s, "<acp ") {
		return s
	}
	if loc := contextTagRe.Regexp().FindStringIndex(s); loc != nil {
		return s[loc[1]:]
	}
	return s
}

// The lines bili ends each of its nudges with, as it writes them
// (MARKER_INTEGRITY_NOTE and MARKER_SILENCE_CLAUSE, 0.1.218): every nudge
// goes out through withMarkerIntegrityNote, the second only with its
// visibility markers on, its default.
const (
	biliIntegrityNote = "\n\n[ACP marker integrity: lines shaped like '📦 [ACP] Compressed …' or '❌ [ACP] … FAILED' are CONFIRMATION MARKERS emitted by the bili proxy itself, right after it executes a compress/decompress/search_context/acp_status call. They are not something you write. NEVER emit such a line as your own text — writing one fakes a state change that did not happen, and the proxy strips it. To compress, call the compress tool. To verify a compression landed, call acp_status and confirm the block count increased — a confirmation line you wrote yourself proves nothing."
	biliSilenceClause = " Execute these calls silently: no announcement or preamble before the call, and no completion summary, status line, or marker-style line after it — when the tool returns, continue the task directly as if the call had not happened.]"
)

// contextNudge says a user's text is a nudge bili added to the request
// for this turn alone (Xia5ai on X): its hint to call compress, a few
// thousand tokens put in as a user message of its own after the turn's
// last (insertBeforeTrailingSystemRun), or a part of it on Gemini's
// wire. bili never keeps it in the conversation: the next request is
// without it, whether the model compressed or not. The run that was told
// it kept it in the conversation it heard, so the next turn's, or the
// results of the calls the model made instead, were none the run had:
// "earlier messages changed", a new Claude Code told everything again,
// and the cache read fell from 99% to under 20%. hashMessages leaves it
// out on both sides. The run's agent has seen the hint once, which is
// what bili sent it for; the conversation is the same one either way.
// It is told by the end bili gives every nudge, the same test bili's
// isNudgeEchoText takes its own nudges out of a conversation by; a user's
// text that quotes the lines before words of its own is not one.
func contextNudge(s string) bool {
	t := strings.TrimSuffix(strings.TrimSpace(s), biliSilenceClause)
	return len(t) > len(biliIntegrityNote) && strings.HasSuffix(t, biliIntegrityNote)
}

// heardPart is a wordPart as a run keeps it: the hash and length of its
// words. words is set only on the conversation compared with what a run
// kept, which is a request's own. tail is a tool result's last words, as
// a run keeps them too: a request that sent the images back has a
// result's words without the text its client had added in their place,
// and the kept words are those with it (grown).
type heardPart struct {
	kind  Kind
	n     int
	sum   [sha256.Size]byte
	media int
	words string
	tail  string
}

// heardTail is how much of a tool result's words a run keeps: room for
// the lines a client adds in place of a result's images.
const heardTail = 2048

// heardRun is a role's messages in a row, as hashMessages runs them
// together: how a reply is split into messages is left out.
type heardRun struct {
	role  string
	parts []heardPart
}

// heardRuns is msgs as lostMedia compares them; sealed keeps no words.
//
// A reply's texts in a row are one part, their words with no whitespace,
// as messageWords reads them: the run keeps its reply as the one text it
// said, and the client as Anthropic's stream told it, a text block for
// each run of words between thinking blocks (#5705). Compared block by
// block, the next turn whose client had also taken out an earlier image
// (omp keeps 5 in a request to a provider it has no budget for) was none
// the run had, and went to a new Claude Code told all of it from a
// transcript (Yqihotaru on X). A user's texts stay apart: the text an
// image left between them is what lostFromRun reads.
func heardRuns(msgs []Message, sealed bool) []heardRun {
	type run struct {
		role  string
		parts []wordPart
	}
	var runs []run
	// said is the texts in a row of the last run's last part
	var said []string
	joined := func() {
		if len(said) > 1 {
			parts := runs[len(runs)-1].parts
			parts[len(parts)-1].words = strings.Join(said, "")
		}
		said = said[:0]
	}
	for i, parts := range messageParts(msgs) {
		if len(parts) == 0 {
			continue
		}
		if len(runs) == 0 || runs[len(runs)-1].role != msgs[i].Role {
			joined()
			runs = append(runs, run{role: msgs[i].Role})
		}
		r := &runs[len(runs)-1]
		for _, p := range parts {
			if r.role == "assistant" && p.kind == Text {
				p.words = strings.Join(strings.Fields(p.words), "")
				if len(said) == 0 {
					r.parts = append(r.parts, p)
				}
				said = append(said, p.words)
				continue
			}
			joined()
			r.parts = append(r.parts, p)
		}
	}
	joined()
	out := make([]heardRun, len(runs))
	for i, r := range runs {
		out[i].role = r.role
		for _, p := range r.parts {
			h := heardPart{kind: p.kind, n: len(p.words), sum: sha256.Sum256([]byte(p.words)), media: p.media}
			if !sealed {
				h.words = p.words
			} else if p.kind == ToolResult {
				h.tail = p.words[max(0, len(p.words)-heardTail):]
			}
			out[i].parts = append(out[i].parts, h)
		}
	}
	return out
}

func isMedia(k Kind) bool { return k == Image || k == File }

// lostMedia says now, a request's conversation (heardRuns unsealed), is
// was, the one a run had (sealed), with images or files taken out, and
// that alone, as far as was goes: now may go on after it. Each image or
// file of was is in now, or gone, or text is in its place; a tool result
// may have text added to its end when it carried images or the user
// message of images after it went; that message, a text and images right
// after the results, may go whole when a result before it had text added.
// Nothing else changed, and something was taken out. A conversation told
// to another run, compacted or edited, is never this.
func lostMedia(was, now []heardRun) bool {
	if len(now) < len(was) {
		return false
	}
	lost := 0
	for i, w := range was {
		if now[i].role != w.role {
			return false
		}
		n, ok := lostFromRun(w.parts, now[i].parts)
		if !ok {
			return false
		}
		lost += n
	}
	return lost > 0
}

// mediaMoved says now, a request's conversation (heardRuns unsealed), is
// kept, the one a run had (sealed), with images or files taken out of it
// or put back into it, as lostMedia tells them, a role's run of messages
// at a time, and nothing else changed: now may go on after it. A client
// that keeps its history's images and takes them out of some requests
// (Yqihotaru on X) sends back what the run had been told, then what it
// was told the turn before.
func mediaMoved(kept, now []heardRun) bool {
	if len(now) < len(kept) {
		return false
	}
	moved := 0
	for i, k := range kept {
		if now[i].role != k.role {
			return false
		}
		if n, ok := lostFromRun(k.parts, now[i].parts); ok {
			moved += n
		} else if n, ok := lostFromRun(now[i].parts, k.parts); ok {
			moved += n // put back
		} else {
			return false
		}
	}
	return moved > 0
}

// lostFromRun is lostMedia for a role's run of messages: how many images
// or files were taken out of was to make now, and whether that is all
// that changed.
func lostFromRun(was, now []heardPart) (int, bool) {
	lost, j := 0, 0
	grew := false // a result of the results just before had text added
	for i, w := range was {
		switch {
		case j < len(now) && same(w, now[j]):
			if w.kind != ToolResult {
				grew = false
			}
			j++
		case isMedia(w.kind):
			// gone, or the text in its place: up to the part of was's
			// that is no image or file next
			lost++
			next := i + 1
			for next < len(was) && isMedia(was[next].kind) {
				next++
			}
			for j < len(now) && now[j].kind == Text && (next == len(was) || !same(was[next], now[j])) {
				j++
			}
		case w.kind == ToolResult && j < len(now) && now[j].kind == ToolResult && w.media > now[j].media && grown(w, now[j]):
			// its images, text in their place
			lost += w.media - now[j].media
			grew = true
			j++
		case w.kind == ToolResult && j < len(now) && now[j].kind == ToolResult && w.media == now[j].media && mediaAfter(was, i) && grown(w, now[j]):
			// the images sent after the results, text in their place
			grew = true
			j++
		case w.kind == Text && grew && i > 0 && was[i-1].kind == ToolResult && i+1 < len(was) && isMedia(was[i+1].kind):
			// the line before the results' images, gone with them
		default:
			return 0, false
		}
	}
	return lost, j == len(now)
}

// mediaAfter says the results was[i] is among are followed by images or
// files: the user message a Chat Completions client sends a tool's images
// in, a line of text before them.
func mediaAfter(was []heardPart, i int) bool {
	k := i + 1
	for k < len(was) && was[k].kind == ToolResult {
		k++
	}
	if k < len(was) && was[k].kind == Text {
		k++
	}
	return k < len(was) && isMedia(was[k].kind)
}

// same says now's part is w.
func same(w, now heardPart) bool {
	return w.kind == now.kind && w.n == now.n && w.sum == now.sum
}

// grown says now's words are w's with text added to their end: read from
// now's words when it has them, else, for a part a run kept (sealed),
// from w's words and the end of now's (tail).
func grown(w, now heardPart) bool {
	if now.n <= w.n {
		return false
	}
	if now.words != "" {
		return w.sum == sha256.Sum256([]byte(now.words[:w.n]))
	}
	d := now.n - w.n
	if len(w.words) != w.n || d > len(now.tail) {
		return false
	}
	return now.sum == sha256.Sum256([]byte(w.words+now.tail[len(now.tail)-d:]))
}
