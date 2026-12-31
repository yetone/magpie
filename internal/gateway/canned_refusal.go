package gateway

import (
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// cannedRefusals are lines a vendor's word-list filter answers with in
// place of a reply, as an ordinary 200 whose whole text is the line:
// Huawei Cloud CodeArts' (#5075: deepseek-v4.1-flash, 10 of 10 on one
// body, with finish_reason content_filter; #10389: kimi-k3 in a routing
// group, to ZCode). It says the request was filtered, not that the model
// can't answer, and the group's next member answered the same body. Only
// a reply that is, whole and trimmed, one of these lines counts: a reply
// that begins with its words and says more is the model's, and goes as
// it came.
var cannedRefusals = []string{
	"作为一个人工智能语言模型，我还没学习如何回答这个问题，您可以向我问一些其它的问题，我会尽力帮您解决的。",
}

// cannedLongest is the most of a reply's text read for a canned line: a
// reply longer than every line is none of them.
var cannedLongest = func() int {
	n := 0
	for _, l := range cannedRefusals {
		n = max(n, len(l))
	}
	return n + 64 // room for the whitespace around it
}()

// cannedNote is what a try that answered with a canned line fails with: a
// refusal, as the filter's own finish code is (#248), with the vendor's
// words.
func cannedNote(line string) string {
	return refusedNote("content_filter") + " — " + line
}

// isCanned says whether a reply's whole text is a canned line.
func isCanned(text string) bool {
	return slices.Contains(cannedRefusals, strings.TrimSpace(text))
}

// What cannedRead.read says of a reply so far.
const (
	cannedNot   = iota // not a canned line: it goes as it came
	cannedSoFar        // its text so far begins one: held for the rest
	cannedWhole        // it ended, and its whole text is one
)

// cannedRead reads a held reply's events, one at a time, for a canned
// line said as its whole text (cannedRefusals).
type cannedRead struct {
	text string
	off  bool // read as no canned line: nothing more is read
}

// read takes the reply's next event. A reply with no text yet is no canned
// line so far: what isn't text goes on as it did.
func (c *cannedRead) read(ev []byte) int {
	if c.off {
		return cannedNot
	}
	text, end, ok := replyText(ev)
	c.text += text
	if !ok || len(c.text) > cannedLongest {
		c.off = true
		return cannedNot
	}
	said := strings.TrimSpace(c.text)
	switch {
	case end:
		if said != "" && isCanned(said) {
			return cannedWhole
		}
	case said != "" && slices.ContainsFunc(cannedRefusals, func(l string) bool { return strings.HasPrefix(l, said) }):
		return cannedSoFar
	}
	c.off = true
	return cannedNot
}

// said is the canned line read, trimmed.
func (c *cannedRead) said() string {
	return strings.TrimSpace(c.text)
}

// replyText is the answer's text one event of a stream adds, in any
// protocol, and whether the event ends the reply (Chat's finish_reason and
// Gemini's finishReason beside the text, Anthropic's message_delta,
// Responses' response.completed). ok is false for
// anything a canned line has none of: a call, reasoning, an image, a
// reply cut at its length, what isn't JSON ([DONE], message_stop, which
// come only after the end). Frames that carry no new text (a block's
// stop, a Responses part's done with the text said already, a usage
// chunk) are ok with none.
func replyText(ev []byte) (text string, end, ok bool) {
	data := eventData(ev)
	if len(data) == 0 || !jsonread.ValidBytes(data) {
		return "", false, false
	}
	v := gjson.ParseBytes(data)
	typ := v.Get("type").String()
	switch {
	case typ == "" && v.Get("choices").IsArray():
		// a Chat chunk
		cs := v.Get("choices").Array()
		if len(cs) == 0 {
			return "", false, true // its usage
		}
		if len(cs) > 1 {
			return "", false, false
		}
		ok = true
		v.Get("choices.0.delta").ForEach(func(k, val gjson.Result) bool {
			switch {
			case k.String() == "role":
			case k.String() == "content" && val.Type == gjson.String:
				text = val.String()
			case val.Type == gjson.Null, val.Type == gjson.String && val.String() == "":
			default:
				ok = false // a call, reasoning, anything but text
			}
			return ok
		})
		if fin := v.Get("choices.0.finish_reason").String(); fin != "" {
			_, filtered := filterReasons[fin]
			end, ok = true, ok && (filtered || endsEmptyChat(fin))
		}
		return text, end, ok
	case typ == "" && v.Get("candidates").IsArray():
		// a Gemini chunk
		cs := v.Get("candidates").Array()
		if len(cs) != 1 {
			return "", false, len(cs) == 0
		}
		ok = true
		var said growing
		cs[0].Get("content.parts").ForEach(func(_, p gjson.Result) bool {
			t := p.Get("text")
			if t.Type != gjson.String || p.Get("thought").Bool() || len(p.Map()) != 1 {
				ok = false
				return false
			}
			text = said.add(text, "", t.String())
			return true
		})
		if fin := cs[0].Get("finishReason").String(); fin != "" {
			end, ok = true, ok && endsEmptyGemini(fin)
		}
		return text, end, ok
	// Anthropic's
	case typ == "content_block_start":
		cb := v.Get("content_block")
		return cb.Get("text").String(), false, cb.Get("type").String() == "text"
	case typ == "content_block_delta":
		d := v.Get("delta")
		return d.Get("text").String(), false, d.Get("type").String() == "text_delta"
	case typ == "content_block_stop", typ == "ping", typ == "message_start":
		return "", false, true
	case typ == "message_delta":
		return "", true, endsEmptyAnthropic(v.Get("delta.stop_reason").String())
	// Responses'
	case typ == "response.output_text.delta":
		return v.Get("delta").String(), false, true
	case typ == "response.output_text.done", typ == "response.created", typ == "response.in_progress":
		return "", false, true
	case typ == "response.completed":
		// it lists the text said already; a call listed here alone
		// (giveListed) is one all the same
		ok = true
		v.Get("response.output").ForEach(func(_, it gjson.Result) bool {
			t := it.Get("type").String()
			ok = t == "message" || t == "reasoning"
			return ok
		})
		return "", v.Get("response.status").String() == "completed", ok
	case typ == "response.content_part.added", typ == "response.content_part.done":
		return "", false, v.Get("part.type").String() == "output_text"
	case typ == "response.output_item.added", typ == "response.output_item.done":
		return "", false, v.Get("item.type").String() == "message"
	}
	return "", false, false
}

// endsOrFiltered says whether a whole reply's stop reason ends it as a
// reply ends, or is the filter's own code (a translated content_filter is
// Anthropic's "refusal").
func endsOrFiltered(reason string, ends func(string) bool) bool {
	_, filtered := filterReasons[reason]
	return filtered || ends(reason)
}

// wholeCanned says whether a reply given whole, not streamed, is only a
// canned line: its one answer's text, with no call or anything else in
// it, ended as a whole reply ends. Read only for a reply small enough to
// be one.
func wholeCanned(b []byte) (string, bool) {
	if len(b) > 4*cannedLongest+4096 || !jsonread.ValidBytes(b) {
		return "", false
	}
	v := gjson.ParseBytes(b)
	var text string
	var said growing
	ok := true
	texts := func(parts gjson.Result, textType string, thought func(gjson.Result) bool) {
		parts.ForEach(func(_, p gjson.Result) bool {
			switch {
			case thought(p):
			case p.Get("type").String() == textType:
				text = said.add(text, "", p.Get("text").String())
			default:
				ok = false
			}
			return ok
		})
	}
	switch {
	case v.Get("choices").IsArray():
		cs := v.Get("choices").Array()
		m := v.Get("choices.0.message")
		fin := v.Get("choices.0.finish_reason").String()
		_, filtered := filterReasons[fin]
		if len(cs) != 1 || m.Get("content").Type != gjson.String || len(m.Get("tool_calls").Array()) > 0 || m.Get("function_call").Exists() || !filtered && !endsEmptyChat(fin) {
			return "", false
		}
		text = m.Get("content").String()
	case v.Get("candidates").IsArray():
		cs := v.Get("candidates").Array()
		if len(cs) != 1 || !endsOrFiltered(cs[0].Get("finishReason").String(), endsEmptyGemini) {
			return "", false
		}
		cs[0].Get("content.parts").ForEach(func(_, p gjson.Result) bool {
			if p.Get("thought").Bool() {
				return true
			}
			if t := p.Get("text"); t.Type != gjson.String || len(p.Map()) != 1 {
				ok = false
			} else {
				text = said.add(text, "", t.String())
			}
			return ok
		})
	case v.Get("stop_reason").Exists():
		if !endsOrFiltered(v.Get("stop_reason").String(), endsEmptyAnthropic) {
			return "", false
		}
		texts(v.Get("content"), "text", func(p gjson.Result) bool {
			t := p.Get("type").String()
			return t == "thinking" || t == "redacted_thinking"
		})
	case v.Get("output").IsArray():
		if st := v.Get("status").String(); st != "completed" && (st != "incomplete" || !endsOrFiltered(v.Get("incomplete_details.reason").String(), func(string) bool { return false })) {
			return "", false
		}
		v.Get("output").ForEach(func(_, item gjson.Result) bool {
			switch item.Get("type").String() {
			case "reasoning":
			case "message":
				texts(item.Get("content"), "output_text", func(gjson.Result) bool { return false })
			default:
				ok = false
			}
			return ok
		})
	default:
		return "", false
	}
	if !ok || !isCanned(text) {
		return "", false
	}
	return strings.TrimSpace(text), true
}
