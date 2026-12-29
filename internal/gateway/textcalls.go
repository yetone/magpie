package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/yetone/magpie/internal/lazyre"
)

// A model deep into a long conversation may write its tool calls into its
// text instead of making them (#823, Dazzle-sys: DeepSeek through a group,
// in Pi, ~700k tokens in): Hermes' <tool_call>{"name": …, "arguments": …}
// </tool_call>, GLM's <tool_call>name<arg_key>…</arg_key><arg_value>…
// </arg_value></tool_call> (#906), or DeepSeek's own <｜DSML｜invoke
// name="…"> with its
// parameters, often with the other's closing tags strewn after it. The
// agent got it as text, ran nothing and ended the turn; told to go on, the
// model read its own text-written call back and wrote the next one the
// same way, so the session was lost. When the request offered tools, text
// from the first such tag on is held; at the reply's end each block in it
// that names an offered tool and whose arguments can be read becomes a
// real tool call, and the reply ends as one that called tools. Held text
// that isn't all such blocks goes on as the text it was.

// textCallMarks are what a call written into the text opens with, beside
// DeepSeek's DSML tags, which dsmlMark reads.
// The plain invoke (packinggoodsllc_07668 on Discord: a model of a
// routing group, in Claude Code, wrote <invoke name="ToolSearch">
// <parameter name="query">…</parameter></invoke>, then a "*Result: …*" of
// its own making and the next invoke) is the shape of Claude's own calls
// and of MiniMax's, which wraps it in <minimax:tool_call>; Claude's wraps
// it in <function_calls>.
var textCallMarks = []string{"<tool_call>", "<invoke name=", "<function_calls>", "<minimax:tool_call>"}

// nsOpens and nsCloses are the tags of a call written in a namespace of
// the model's own, <ns:function_calls>, <ns:invoke name=…> and their
// closes, which nsMark reads whatever the namespace: Muse's ATEM
// (#9967, sodaa-l, and Orang1soda on X: Muse Ember through OpenCode Go
// put <atem:function_calls><atem:invoke name="…"> into a Responses
// message), whose form vLLM's Muse parser and chat template give
// (vllm/tool_parsers/muse_tool_parser.py), and MiniMax's <minimax:
// tool_call>.
var (
	nsOpens  = []string{"function_calls>", "function_calls ", "invoke ", "parameter ", "tool_call>"}
	nsCloses = []string{"function_calls>", "invoke>", "parameter>", "tool_call>"}
)

// nsMark tells whether s begins with a namespaced call tag (nsOpens, and
// nsCloses too when closing is true): <, / for a close, a namespace of up
// to 32 letters, digits, _ and -, a colon, then the tag. n is the mark's
// length when s begins with one; more is whether s, too short for one,
// could be one's beginning still being written.
func nsMark(s string, closing bool) (n int, more bool) {
	if !strings.HasPrefix(s, "<") {
		return 0, false
	}
	i, tags := 1, nsOpens
	if closing && i < len(s) && s[i] == '/' {
		i, tags = 2, nsCloses
	}
	start := i
	for i < len(s) && i-start < 32 {
		c := s[i]
		letter := c == '_' || (c|0x20 >= 'a' && c|0x20 <= 'z')
		if !letter && (i == start || !(c == '-' || (c >= '0' && c <= '9'))) {
			break
		}
		i++
	}
	if i == len(s) {
		return 0, i-start < 32
	}
	if i == start || s[i] != ':' {
		return 0, false
	}
	i++
	rest := s[i:]
	for _, t := range tags {
		if strings.HasSuffix(t, " ") {
			base := t[:len(t)-1]
			if len(rest) > len(base) && strings.HasPrefix(rest, base) &&
				(rest[len(base)] == ' ' || rest[len(base)] == '\t' || rest[len(base)] == '\n' || rest[len(base)] == '\r') {
				return i + len(base) + 1, false
			}
			if strings.HasPrefix(base, rest) {
				more = true
			}
			continue
		}
		if strings.HasPrefix(rest, t) {
			return i + len(t), false
		}
		if strings.HasPrefix(t, rest) {
			more = true
		}
	}
	return 0, more
}

// dsmlMark tells whether s begins with a DSML tag's mark, read as the
// parse regexes read one (dsmlTag): <, spaces, / and spaces for a close
// when closing is true, a pipe, then a run of pipes and spaces, DSML and
// another run, which may be empty. A pipe is ASCII | or full-width ｜, in
// any number and any mix of widths: DeepSeek writes one or two
// (#2623, OKURBITO: <｜｜DSML｜｜invoke went out as text), and its widths
// don't always agree within a tag, so no spelling is listed. n is the
// mark's length when s begins with one; more is whether s, too short for
// one, could be one's beginning still being written, down to a full-width
// pipe's first bytes.
func dsmlMark(s string, closing bool) (n int, more bool) {
	if !strings.HasPrefix(s, "<") {
		return 0, false
	}
	i := 1
	space := func() {
		for i < len(s) && strings.ContainsRune(" \t\r\n", rune(s[i])) {
			i++
		}
	}
	// pipe steps over one pipe at i; part is whether s ends in the first
	// bytes of a full-width one
	pipe := func() (ok, part bool) {
		switch {
		case i < len(s) && s[i] == '|':
			i++
			return true, false
		case strings.HasPrefix(s[i:], "｜"):
			i += len("｜")
			return true, false
		}
		return false, i < len(s) && strings.HasPrefix("｜", s[i:])
	}
	// run reads pipes and spaces from i; part as for pipe
	run := func() (part bool) {
		for {
			space()
			if ok, part := pipe(); !ok {
				return part
			}
		}
	}
	space()
	if closing && i < len(s) && s[i] == '/' {
		i++
		space()
	}
	if i == len(s) {
		return 0, true
	}
	if ok, part := pipe(); !ok {
		return 0, part
	}
	if run() || i == len(s) {
		return 0, true
	}
	if rest := s[i:]; !strings.HasPrefix(rest, "DSML") {
		return 0, strings.HasPrefix("DSML", rest)
	}
	i += len("DSML")
	if run() || i == len(s) {
		// the run after DSML may go on in the next chunk
		return 0, true
	}
	return i, false
}

// writtenCall is one call read out of the text.
type writtenCall struct {
	Name string
	Args json.RawMessage
}

var (
	dsmlTag = `<\s*/?\s*[|｜][\s|｜]*DSML[\s|｜]*`
	// invokePre is what an invoke's or a parameter's tag name follows:
	// DeepSeek's DSML pipes, a namespace (minimax:), or nothing, the plain
	// invoke
	invokePre   = `(?:[|｜][\s|｜]*DSML[\s|｜]*|[A-Za-z_][\w-]*:)?`
	dsmlInvoke  = lazyre.New(`<\s*` + invokePre + `invoke\b[^<>]*?\bname\s*=\s*(?:"([^"]+)"|'([^']+)')[^<>]*>`)
	dsmlParam   = lazyre.New(`(?s)<\s*` + invokePre + `parameter\b([^<>]*?)\bname\s*=\s*(?:"([^"]+)"|'([^']+)')([^<>]*?)>(.*?)<\s*/?\s*` + invokePre + `parameter\s*>`)
	dsmlClose   = lazyre.New(`<\s*/\s*` + invokePre + `invoke\s*>`)
	dsmlString  = lazyre.New(`string\s*=\s*(?:"true"|'true')`)
	nsTailClose = lazyre.New(`<\s*/\s*([A-Za-z_][\w-]*):(?:invoke|function_calls)\s*>`)
	// what is left of the tags once the calls are read out, and the
	// braces, quotes or > GLM leaves before a close (#1945); and the
	// plain invoke's, with its wrappers
	textCallJunk = lazyre.New(dsmlTag + `[^<>]*>?|[}\]"'>]*\s*</tool_calls?>|<tool_calls?>|<\s*/?\s*(?:[A-Za-z_][\w-]*:)?(?:invoke|parameter|function_calls|tool_calls?)\b[^<>]*>`)
)

// textCallNames are the tools a request offers, by name (offer).
func textCallNames(tools []Tool) map[string]bool {
	if len(tools) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, t := range tools {
		if t.Name != "" {
			offer(m, t.Name)
		}
	}
	return m
}

// offer adds a tool's name to names: names[name] is true. For one with a
// dot, what is before the dot, the dot included, is in names too, as
// false, so calledAs sees that a tool named so is there without going
// through them all for every call a text holds.
func offer(names map[string]bool, name string) {
	names[name] = true
	if head, _, ok := strings.Cut(name, "."); ok && !names[head+"."] {
		names[head+"."] = false
	}
}

// dropPseudoCalls is a history's model turns with the call one of them
// wrote out in its text gone, the answer after it staying (#5091).
func dropPseudoCalls(msgs []Message, tools []Tool) []Message {
	names := textCallNames(tools)
	if names == nil {
		return msgs
	}
	var out []Message
	for i, m := range msgs {
		kept, ok := withoutPseudoCall(m, names)
		if ok && out == nil {
			out = append(make([]Message, 0, len(msgs)), msgs[:i]...)
		}
		if out != nil {
			out = append(out, kept)
		}
	}
	if out == nil {
		return msgs
	}
	return out
}

// withoutPseudoCall is m with the completion call it wrote out in its text
// gone, and whether it was. A turn is rewritten only when nothing
// structured is in it, the whole call written out is there — of a tool the
// request offers, its arguments readable, closed — and the text after it
// says the call's result again, up to punctuation and spaces; anything
// less, a bare tool name or a JSON fragment, stays as it is (#5091, as
// gemini-4-argon deep in a long session wrote its completion call into the
// text and the answer after it, and every later turn read its own wrapper
// back and wrote the next one the same way). The text's signatures go with
// the turn it was: history a client sends back carries none.
func withoutPseudoCall(m Message, names map[string]bool) (Message, bool) {
	if m.Role != "assistant" {
		return m, false
	}
	for _, p := range m.Parts {
		if p.Kind != Text && p.Kind != Thinking {
			// a real call, its result, a picture: they stand
			return m, false
		}
	}
	joined := false
	for _, p := range m.Parts {
		if p.Kind == Text && strings.Contains(p.Text, "<") {
			joined = true
			break
		}
	}
	if !joined {
		return m, false
	}
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == Text {
			b.WriteString(p.Text)
		}
	}
	said := b.String()
	at, _ := textCallAt(said)
	if at < 0 {
		return m, false
	}
	c, n, good := historyCall(said[at:], names)
	if !good {
		return m, false
	}
	if block := strings.TrimRight(said[at:at+n], " \t\r\n"); !strings.HasSuffix(block, ">") {
		// no close the model wrote: not a whole wrapper
		return m, false
	}
	res, ok := callResult(c.Args)
	if !ok || !saysAgain(said[at+n:], res) {
		// no result to compare, or the answer says something else
		return m, false
	}
	kept := strings.TrimLeft(said[:at]+said[at+n:], " \t\r\n")
	return Message{Role: m.Role, Parts: []Part{{Kind: Text, Text: kept}}}, true
}

// historyCall reads one call written out at the start of s, the way
// parseTextCalls reads a reply's: a <tool_call> block, Hermes' JSON, GLM's
// pairs, an invoke — of one of names, with arguments that can be read. n is
// how much of s the block took, its close included where it wrote one.
func historyCall(s string, names map[string]bool) (c writtenCall, n int, good bool) {
	if strings.HasPrefix(s, "<tool_call>") {
		s = s[len("<tool_call>"):]
		if c, n, good = paramCall(s, names); !good {
			closes := finder{s: s, next: tagAt("</tool_call>")}
			if c, n, good = hermesCall(s, names, &closes, 0); !good && !strings.HasPrefix(strings.TrimLeft(s, " \t\r\n"), "{") {
				c, n, good = glmCall(s, names)
			}
		}
		return c, n + len("<tool_call>"), good
	}
	if d := dsmlInvoke.FindStringSubmatchIndex(s); d != nil {
		if strings.TrimSpace(textCallJunk.ReplaceAllString(s[:d[0]], "")) != "" {
			// words before the invoke, not only its wrapper
			return writtenCall{}, 0, false
		}
		closes, invokes := invokeFinders(s)
		end, closed := invokeEnd(s, d[1], &closes, &invokes)
		if c, _, good = dsmlCall(s[d[0]:end], invokeName(s, d), d[1]-d[0], closed, names); !good {
			return writtenCall{}, 0, false
		}
		return c, end, good
	}
	return writtenCall{}, 0, false
}

// callResult is a written-out call's result: its result member, a string as
// it stands, any other JSON as it marshals. The completion call of #5091
// carries the answer it went on to repeat there.
func callResult(args json.RawMessage) (string, bool) {
	var a map[string]json.RawMessage
	if decodeJSON(args, &a) != nil {
		return "", false
	}
	r, ok := a["result"]
	if !ok {
		return "", false
	}
	var s string
	if decodeJSON(r, &s) == nil {
		return s, true
	}
	return string(r), true
}

// saysAgain says whether t says s again, up to the punctuation, spaces and
// case the answer and its result may differ by (#5091).
func saysAgain(t, s string) bool {
	if w := plainWords(s); w != "" {
		return strings.Contains(plainWords(t), w)
	}
	return false
}

// plainWords is s with its letters and digits kept, lowercased: everything
// the model's punctuation and spacing may differ by goes.
func plainWords(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// chatToolNames are the function tools of a Chat Completions request.
func chatToolNames(body []byte) map[string]bool {
	var q struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
			Name string `json:"name"`
		} `json:"tools"`
	}
	if decodeJSON(body, &q) != nil || len(q.Tools) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, t := range q.Tools {
		if n := t.Function.Name; n != "" {
			m[n] = true
		} else if t.Name != "" {
			m[t.Name] = true
		}
	}
	return m
}

// markMost is how long a mark still being written may be, its spaces and
// pipes counted: held back without a limit, a < and spaces without an end
// were read through again with every piece of the reply.
const markMost = 1 << 10

// textCallAt is where in s a call written into the text begins, -1 for
// nowhere; and, when it doesn't, how much of s's end could be one's
// beginning still being written. A namespaced tag (nsMark: <atem:
// function_calls>) begins one whatever its namespace, and a < followed by
// what could still grow into one is held back while it may. A DSML
// close, or a namespaced one, begins one too: DeepSeek
// writes its calls wrapper's close however it likes (</｜｜DSML｜｜ calls>,
// 喜欢一个人 on Discord), and one left behind with nothing before it, after
// calls an upstream made of the invokes, is held to be dropped, not shown.
func textCallAt(s string) (at, tail int) {
	at = -1
	for _, m := range textCallMarks {
		if i := strings.Index(s, m); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	for i := strings.IndexByte(s, '<'); i >= 0 && (at < 0 || i < at); {
		n, more := dsmlMark(s[i:], true)
		if n == 0 {
			var ns bool
			n, ns = nsMark(s[i:], true)
			more = more || ns
		}
		if n > 0 {
			at = i
			break
		}
		if more && tail == 0 && len(s)-i <= markMost {
			tail = len(s) - i
		}
		j := strings.IndexByte(s[i+1:], '<')
		if j < 0 {
			break
		}
		i += 1 + j
	}
	if at >= 0 {
		return at, 0
	}
	for _, m := range textCallMarks {
		for n := min(len(m)-1, len(s)); n > tail; n-- {
			if strings.HasSuffix(s, m[:n]) {
				tail = n
				break
			}
		}
	}
	return -1, tail
}

// plainCallTag is a tag a call written into the text begins or ends with
// that is a word in angle brackets, and so may be written about too;
// tokenCallTag is one no prose begins with: a call's own opening
// (<invoke name=, <function=) or a special token of a chat template left in
// the text (<|tool_call|>, Kimi's <|tool_calls_section_begin|>, DeepSeek's
// <｜tool▁calls▁begin｜>, Mistral's [TOOL_CALLS]).
var (
	plainCallTag = lazyre.New(`^</?(?:tool_calls?|function_calls?|invoke)\s*>`)
	tokenCallTag = lazyre.New(`^(?:<invoke\s+name=|<function=|<[|｜]\s*/?tool[_▁]calls?[^\s<>]*>|\[TOOL_CALLS\])`)
)

// callOpens tells whether line begins with a call written out as text, or
// with a close left of one. A plain tag with words after it on the line
// ("<tool_call> tags leak into titles") is prose about the tag, not a call.
func callOpens(line string) bool {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "<") && !strings.HasPrefix(line, "[") {
		return false
	}
	if m := plainCallTag.FindString(line); m != "" {
		rest := []rune(line[len(m):])
		return !(len(rest) > 1 && unicode.IsSpace(rest[0]) && unicode.IsLetter(rest[1]))
	}
	if tokenCallTag.MatchString(line) {
		return true
	}
	if n, _ := dsmlMark(line, true); n > 0 {
		return true
	}
	n, _ := nsMark(line, true)
	return n > 0
}

// beforeCall is t up to the first line a call written out as text begins
// (callOpens), "" when it begins with one. A model asked for a short text
// and offered no tools (a Codex title, description or summary) may write a
// call all the same, as plain text no parser reads: Qwen3.8 Flash answered
// a title request <tool_call>…, and the thread was named that (#11715,
// JJasonSun).
func beforeCall(t string) string {
	for at := 0; at < len(t); {
		end := len(t)
		if i := strings.IndexByte(t[at:], '\n'); i >= 0 {
			end = at + i + 1
		}
		if callOpens(t[at:end]) {
			return strings.TrimSpace(t[:at])
		}
		at = end
	}
	return t
}

// finder is where the next of something is in a text read from its start
// on. What it found stands until it is read past, and that there is no
// more of it stands too: looked for again at every call written in the
// text, the whole rest of it was read through for each, and a reply of a
// few thousand calls, under a megabyte, took seconds.
type finder struct {
	s string
	// next is where the first of it is in a text, nil for nowhere: a
	// regexp's match, or a tag's start and end. It looks at nothing before
	// the text it is given
	next   func(string) []int
	looked bool
	start  int   // where it looked from
	found  []int // what it found there, in s
}

// from is where the next of it is at i or after, nil for nowhere.
func (f *finder) from(i int) []int {
	if f.looked && i >= f.start && (f.found == nil || i <= f.found[0]) {
		return f.found
	}
	f.looked, f.start, f.found = true, i, f.next(f.s[i:])
	for k, at := range f.found {
		if at >= 0 {
			f.found[k] = at + i
		}
	}
	return f.found
}

// tagAt finds tag for a finder.
func tagAt(tag string) func(string) []int {
	return func(s string) []int {
		if i := strings.Index(s, tag); i >= 0 {
			return []int{i, i + len(tag)}
		}
		return nil
	}
}

// invokeFinders find the closes of invokes in s, and the invokes.
func invokeFinders(s string) (closes, invokes finder) {
	return finder{s: s, next: dsmlClose.FindStringIndex}, finder{s: s, next: dsmlInvoke.FindStringSubmatchIndex}
}

// invokeName is the name an invoke in s gives, d being dsmlInvoke's match
// of it: in double quotes or single ones.
func invokeName(s string, d []int) string {
	if d[2] >= 0 {
		return s[d[2]:d[3]]
	}
	return s[d[4]:d[5]]
}

// invokeEnd is where an invoke in s ends whose open tag ends at open:
// after its close, which closed says there is, else at the next invoke or
// the end of s.
func invokeEnd(s string, open int, closes, invokes *finder) (end int, closed bool) {
	end = len(s)
	if m := closes.from(open); m != nil {
		end, closed = m[1], true
	}
	if m := invokes.from(open); m != nil && m[0] < end {
		end, closed = m[0], false
	}
	return end, closed
}

// parseTextCalls reads the calls written in s, which begins with one.
// ok is false unless every block in it is a call of one of names whose
// arguments can be read; rest is the text in it that is no call or tag.
//
// Text after a call read out of it, other than tags, ends the calls, and
// it and all after it go (packinggoodsllc_07668: "*Result: Tool loaded.*"
// after an invoke, then the next invoke, then "已用 magpie 的浏览器打开了
// 谷歌"): the model went on as if its call had run and wrote the result
// itself, before anything ran. The call runs, and the model reads its
// real result.
func parseTextCalls(s string, names map[string]bool) (calls []writtenCall, rest string, ok bool) {
	var left strings.Builder
	// text is the text before a block, or after the last; after a call,
	// other than tags, it ends the calls
	text := func(t string) bool {
		if len(calls) > 0 {
			t = strings.TrimSpace(textCallJunk.ReplaceAllString(t, ""))
			if strings.TrimSpace(strings.TrimSuffix(t, cutMark(t))) != "" {
				return false
			}
		}
		left.WriteString(t)
		return true
	}
	opens, ends := finder{s: s, next: tagAt("<tool_call>")}, finder{s: s, next: tagAt("</tool_call>")}
	closes, invokes := invokeFinders(s)
	for at := 0; at < len(s); {
		h, d := opens.from(at), invokes.from(at)
		switch {
		case h != nil && (d == nil || h[0] < d[0]):
			if !text(s[at:h[0]]) {
				at = len(s)
				continue
			}
			body := s[h[1]:]
			t := strings.TrimLeft(body, " \t\r\n")
			if t == "" || t[0] == '<' {
				// no JSON after it: DeepSeek's own tags, an invoke or the
				// closes of one (#823), or nothing; the opener is dropped
				// and what follows read as it is
				at = len(s) - len(t)
				continue
			}
			c, n, good := paramCall(body, names)
			if !good {
				c, n, good = hermesCall(body, names, &ends, h[1])
			}
			if !good && t[0] != '{' {
				// GLM's own: the name, then its arguments in pairs (#906)
				c, n, good = glmCall(body, names)
			}
			if !good {
				return nil, "", false
			}
			calls = append(calls, c)
			at = h[1] + n
		case d != nil:
			if !text(s[at:d[0]]) {
				at = len(s)
				continue
			}
			end, closed := invokeEnd(s, d[1], &closes, &invokes)
			c, cut, good := dsmlCall(s[d[0]:end], invokeName(s, d), d[1]-d[0], closed, names)
			if cut {
				// a namespaced invoke cut short: no call, and its tags go
				at = end
				continue
			}
			if !good {
				return nil, "", false
			}
			calls = append(calls, c)
			at = end
		default:
			text(s[at:])
			at = len(s)
		}
	}
	rest = strings.TrimSpace(textCallJunk.ReplaceAllString(left.String(), ""))
	rest = strings.TrimSpace(strings.TrimSuffix(rest, cutMark(rest)))
	if len(calls) == 0 && rest != "" && nsParamTail(left.String()) {
		return nil, "", true
	}
	// tags and nothing else (#823, Dazzle-sys: <tool_call></｜DSML｜parameter>
	// </｜DSML｜invoke></ was all a reply said) are dropped too: shown to the
	// agent and read back, they had the model write its next calls the same
	// way
	return calls, rest, len(calls) > 0 || rest == ""
}

// nsParamTail reports whether s is exclusively an orphan namespaced
// tool-call tail (one or more <ns:parameter ...>...</ns:parameter>
// elements ending at </ns:invoke> or </ns:function_calls> with no prose
// outside the tags): Muse occasionally omits the opening <atem:invoke>
// and starts a text block mid-call with <atem:parameter ...> (#9967).
func nsParamTail(s string) bool {
	m := nsTailClose.FindStringSubmatchIndex(s)
	if m == nil {
		return false
	}
	ns := s[m[2]:m[3]]
	openPre := "<" + ns + ":parameter"
	closeTag := "</" + ns + ":parameter>"
	closeInv := "</" + ns + ":invoke>"
	closeFC := "</" + ns + ":function_calls>"
	closes := finder{s: s, next: tagAt(closeTag)}
	invokeCloses, wrapCloses := finder{s: s, next: tagAt(closeInv)}, finder{s: s, next: tagAt(closeFC)}
	var rem strings.Builder
	stripped := 0
	for pos := 0; pos < len(s); {
		i := strings.Index(s[pos:], openPre)
		if i < 0 {
			rem.WriteString(s[pos:])
			break
		}
		abs := pos + i
		after := abs + len(openPre)
		if after >= len(s) || !(s[after] == ' ' || s[after] == '\t' || s[after] == '\n' || s[after] == '\r' || s[after] == '>') {
			rem.WriteString(s[pos:after])
			pos = after
			continue
		}
		gt := strings.IndexByte(s[after:], '>')
		if gt < 0 {
			rem.WriteString(s[pos:])
			break
		}
		rem.WriteString(s[pos:abs])
		bodyStart := after + gt + 1
		if c := closes.from(bodyStart); c != nil {
			stripped++
			pos = c[1]
			continue
		}
		end := invokeCloses.from(bodyStart)
		if w := wrapCloses.from(bodyStart); w != nil && (end == nil || w[0] < end[0]) {
			end = w
		}
		if end != nil {
			stripped++
			pos = end[0]
			continue
		}
		rem.WriteString(s[abs:])
		break
	}
	if stripped == 0 {
		return false
	}
	left := strings.TrimSpace(textCallJunk.ReplaceAllString(rem.String(), ""))
	left = strings.TrimSpace(strings.TrimSuffix(left, cutMark(left)))
	return left == ""
}

// tagsOnly reports whether held text is the tags of calls and nothing
// else: no call read out of it, and no text left once they go.
func tagsOnly(s string) bool {
	calls, rest, ok := parseTextCalls(s, nil)
	return ok && len(calls) == 0 && rest == ""
}

// spaceMost is how much white space is held back after a call; more than
// that is handed on.
const spaceMost = 64 << 10

// spaceBack keeps s, the text about to be handed on, back with what is
// held or pending when it is only spaces after a call the reply made
// itself (native).
func spaceBack(native, holding bool, pending, held, s string) (string, string, string) {
	if !native || s == "" || len(pending)+len(s) > spaceMost || strings.TrimSpace(s) != "" {
		return pending, held, s
	}
	if holding {
		return pending, s + held, ""
	}
	return s + pending, held, ""
}

// settled is what is held and pending once the reply ends or makes a
// call: held tags and nothing else go, and so do calls written of tools
// the reply called itself (called; echoed), and what is only spaces after
// a call the reply made itself.
func settled(native, holding bool, pending, held string, names, called map[string]bool) (string, string, bool) {
	if holding {
		if rest, ok := echoed(held, names, called); ok {
			held, holding = rest, false
		}
	}
	if native && strings.TrimSpace(pending+held) == "" {
		pending, held, holding = "", "", false
	}
	return pending, held, holding
}

// cutMark is the end of s that is a mark's beginning cut short (</ of
// </tool_call>), "" when there's none; a lone < may be text.
func cutMark(s string) string {
	for _, m := range append([]string{"</tool_call>", "</parameter>", "</invoke>", "</function_calls>", "</minimax:tool_call>"}, textCallMarks...) {
		for n := len(m) - 1; n >= 2; n-- {
			if strings.HasSuffix(s, m[:n]) {
				return m[:n]
			}
		}
	}
	// a DSML tag's, open or close, however many its pipes; a run of
	// them holds no <, so only the last can be one cut short. It has
	// begun its pipes (a full-width one's first bytes too): "x < " is text
	if i := strings.LastIndexByte(s, '<'); i >= 0 && strings.IndexAny(s[i:], "|｜\xef") >= 0 {
		if _, more := dsmlMark(s[i:], true); more {
			return s[i:]
		}
	}
	// a namespaced tag's (</atem:inv), once its colon is written
	if i := strings.LastIndexByte(s, '<'); i >= 0 && strings.IndexByte(s[i:], ':') >= 0 {
		if _, more := nsMark(s[i:], true); more {
			return s[i:]
		}
	}
	return ""
}

// hermesCall reads the JSON object a <tool_call> opens, and says how much
// of s it took. closes finds the </tool_call>s of the text s is in from at
// on.
func hermesCall(s string, names map[string]bool, closes *finder, at int) (writtenCall, int, bool) {
	lead := len(s) - len(strings.TrimLeft(s, " \t\r\n"))
	body := s[lead:]
	if !strings.HasPrefix(body, "{") {
		return writtenCall{}, 0, false
	}
	// a file's content written raw puts real newlines and tabs inside
	// the JSON's strings, which JSON doesn't allow: they are read as the
	// escapes they stand for
	raw := &rawControls{s: body}
	dec := json.NewDecoder(raw)
	dec.UseNumber()
	var v struct {
		Name       string          `json:"name"`
		Arguments  json.RawMessage `json:"arguments"`
		Parameters json.RawMessage `json:"parameters"`
		Input      json.RawMessage `json:"input"`
	}
	if dec.Decode(&v) != nil || !names[v.Name] {
		return writtenCall{}, 0, false
	}
	args := v.Arguments
	if len(args) == 0 {
		args = v.Parameters
	}
	if len(args) == 0 {
		args = v.Input
	}
	args, ok := callArgs(args)
	if !ok {
		return writtenCall{}, 0, false
	}
	n := lead + raw.back(int(dec.InputOffset()))
	// what follows the object up to its close: GLM leaves braces,
	// brackets, quotes or a > of its own there (}}</tool_call>,
	// "></tool_call>, #1945), taken with the close. Other text right
	// after the object, before a close, means the object ended early, at
	// a quote a string's content left unescaped (a heredoc's command cut
	// short, #1945): no call, rather than one cut wrong
	junk := len(s[n:]) - len(strings.TrimLeft(s[n:], " \t\r\n}]\"'>"))
	next := s[n+junk:]
	if strings.HasPrefix(next, "</tool_call>") {
		return writtenCall{Name: v.Name, Args: args}, n + junk + len("</tool_call>"), true
	}
	if strings.TrimLeft(s[n:n+junk], " \t\r\n") != "" || (junk == 0 && next != "" && next[0] != '<') {
		if closes.from(at+n+junk) != nil {
			return writtenCall{}, 0, false
		}
	}
	return writtenCall{Name: v.Name, Args: args}, n, true
}

var (
	paramHead = lazyre.New(`^\s*\{\s*"name"\s*:\s*"([^"]+)"\s*\}?\s*>?`)
	paramOpen = lazyre.New(`^\s*<parameter(?:\s+name\s*=\s*"([^"]+)"|=([^\s>]+))\s*>`)
)

// paramCall reads a call DeepSeek wrote half as Hermes' block and half as
// its own template (#917, Moody-Sin: DeepSeek through a group, in Pi): the
// name as JSON, closed with } or > or not at all, then each argument as
// <parameter name="k">v</parameter> (or Qwen's <parameter=k>), the closes
// often missing, as DeepSeek's are tokens of its own the API drops. A
// value runs to its close, the next parameter, </tool_call> or the end;
// one that is JSON is taken as it, else it is the text it says. It says
// how much of s it took.
func paramCall(s string, names map[string]bool) (writtenCall, int, bool) {
	m := paramHead.FindStringSubmatchIndex(s)
	if m == nil || !names[s[m[2]:m[3]]] {
		return writtenCall{}, 0, false
	}
	name, n := s[m[2]:m[3]], m[1]
	args := map[string]any{}
	for {
		p := paramOpen.FindStringSubmatchIndex(s[n:])
		if p == nil {
			break
		}
		var key string
		if p[2] >= 0 {
			key = s[n+p[2] : n+p[3]]
		} else {
			key = s[n+p[4] : n+p[5]]
		}
		n += p[1]
		end, next := len(s), len(s)
		for i := n; end == len(s); i++ {
			j := strings.IndexByte(s[i:], '<')
			if j < 0 {
				break
			}
			i += j
			switch t := s[i:]; {
			case strings.HasPrefix(t, "</parameter>"):
				end, next = i, i+len("</parameter>")
			case strings.HasPrefix(t, "<parameter"), strings.HasPrefix(t, "</tool_call>"), strings.HasPrefix(t, "<tool_call>"):
				end, next = i, i
			}
		}
		val := strings.Trim(s[n:end], "\r\n")
		val = strings.TrimSuffix(val, cutMark(val))
		var v any
		if decodeJSON([]byte(strings.TrimSpace(val)), &v) == nil {
			args[key] = v
		} else {
			args[key] = val
		}
		n = next
	}
	if len(args) == 0 {
		return writtenCall{}, 0, false
	}
	if t := strings.TrimLeft(s[n:], " \t\r\n"); strings.HasPrefix(t, "</tool_call>") {
		n = len(s) - len(t) + len("</tool_call>")
	}
	b, err := json.Marshal(args)
	if err != nil {
		return writtenCall{}, 0, false
	}
	return writtenCall{Name: name, Args: b}, n, true
}

var (
	glmPair = lazyre.New(`(?s)^\s*<arg_key>(.*?)</arg_key>\s*<arg_value>(.*?)</arg_value>`)
	glmName = lazyre.New(`^\s*([^\s<>{}"]+)\s*`)
)

// glmCall reads GLM's own call (#906, nullburn: GLM-5.3-Flash through
// vLLM wrote them into its text in Codex): the tool's name right after
// <tool_call>, then <arg_key>…</arg_key><arg_value>…</arg_value> for
// each argument, then </tool_call>. A value that is JSON (a number, an
// object, a list, true) is taken as it, as GLM's template writes them;
// else it is the string it says. It says how much of s it took.
func glmCall(s string, names map[string]bool) (writtenCall, int, bool) {
	m := glmName.FindStringSubmatchIndex(s)
	if m == nil || !names[s[m[2]:m[3]]] {
		return writtenCall{}, 0, false
	}
	name, n := s[m[2]:m[3]], m[1]
	args := map[string]any{}
	for {
		p := glmPair.FindStringSubmatchIndex(s[n:])
		if p == nil {
			break
		}
		key, val := strings.TrimSpace(s[n+p[2]:n+p[3]]), s[n+p[4]:n+p[5]]
		var v any
		if decodeJSON([]byte(strings.TrimSpace(val)), &v) == nil {
			args[key] = v
		} else {
			args[key] = val
		}
		n += p[1]
	}
	t := strings.TrimLeft(s[n:], " \t\r\n")
	switch {
	case strings.HasPrefix(t, "</tool_call>"):
		n = len(s) - len(t) + len("</tool_call>")
	case t != "" && !strings.HasPrefix(t, "<tool_call>"):
		// something else follows the name: not a call of GLM's
		return writtenCall{}, 0, false
	}
	b, err := json.Marshal(args)
	if err != nil {
		return writtenCall{}, 0, false
	}
	return writtenCall{Name: name, Args: b}, n, true
}

// dsmlCall reads DeepSeek's <｜DSML｜invoke name="…"> and its parameters,
// s being the invoke up to its close, the next invoke or the end of the
// text (invokeEnd), its open tag up to open. An invoke in a
// namespace of the model's own (Muse's <atem:invoke>) is read only up to
// its close: one cut short before it (the reply ran out, or the model
// went on to the next invoke) is no call, as vLLM's Muse parser has it,
// and comes back as cut, so its tags go (#9967: an empty invoke ended the
// turn as text). DeepSeek's and the plain invoke may go without their
// close, which their APIs drop.
func dsmlCall(s, name string, open int, closed bool, names map[string]bool) (c writtenCall, cut, good bool) {
	if !closed && nsInvoke(s[:open]) {
		return writtenCall{}, true, false
	}
	if name = calledAs(name, names); !names[name] {
		return writtenCall{}, false, false
	}
	args := map[string]any{}
	for _, p := range dsmlParam.FindAllStringSubmatch(s[open:], -1) {
		key := p[2]
		if key == "" {
			key = p[3]
		}
		val := p[5]
		if dsmlString.MatchString(p[1]) || dsmlString.MatchString(p[4]) {
			args[key] = val
			continue
		}
		var v any
		if decodeJSON([]byte(strings.TrimSpace(val)), &v) == nil {
			args[key] = v
		} else {
			args[key] = val
		}
	}
	b, err := json.Marshal(args)
	if err != nil {
		return writtenCall{}, false, false
	}
	return writtenCall{Name: name, Args: b}, false, true
}

// nsInvoke tells whether tag, an invoke's open tag, is in a namespace of
// the model's own (<atem:invoke …>), not DeepSeek's DSML or the plain one.
func nsInvoke(tag string) bool {
	head, _, _ := strings.Cut(tag, "invoke")
	return strings.IndexByte(head, ':') >= 0
}

// calledMost is the longest name calledAs reads the parts of.
const calledMost = 4 << 10

// calledAs is the offered tool an invoke's name stands for: the name
// itself when it is one, else the head of name.rest when that is offered
// and rest says it again or no offered name lives under head. (vLLM's
// Muse parser, _normalize_name: Muse's template lists a bare tool name's
// recipients as "name.*", and the model fills the * with the name again,
// a parameter or a verb: Write.Write, Write.path.) A leaf alone is never
// matched, which could call the wrong tool. Any other name stays as it
// is, to be turned away, and so does one longer than any tool's.
func calledAs(name string, names map[string]bool) string {
	if len(name) > calledMost || names[name] {
		return name
	}
	for _, pre := range []string{"functions.", "functions:", "default_api:", "tools.", "tool:"} {
		if sub, ok := strings.CutPrefix(name, pre); ok && sub != "" {
			if got := calledAs(sub, names); names[got] {
				return got
			}
		}
	}
	head, tail, ok := strings.Cut(name, ".")
	if !ok || !names[head] {
		return name
	}
	if head == tail {
		return head
	}
	if _, more := names[head+"."]; more { // offer
		return name
	}
	return head
}

// echoed tells whether held, text held from where a call written in it
// begins, says only what the reply did itself (called, the names of the
// calls it made): tags and nothing else, or calls of tools it called, as
// #9967's Muse wrote a call into its message beside the function_call
// made of it. rest is the text of it that is no call or tag. A call of a
// tool it didn't call goes on as the text it was.
func echoed(held string, names, called map[string]bool) (rest string, ok bool) {
	if tagsOnly(held) {
		return "", true
	}
	if len(called) == 0 {
		return "", false
	}
	if names == nil {
		names = called
	}
	calls, rest, ok := parseTextCalls(held, names)
	if !ok || len(calls) == 0 {
		return "", false
	}
	for _, c := range calls {
		if !called[c.Name] {
			return "", false
		}
	}
	return rest, true
}

// callArgs is a call's arguments as a JSON object: one given as a string
// of JSON is read, none is {}.
func callArgs(raw json.RawMessage) (json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}"), true
	}
	if raw[0] == '"' {
		var s string
		if decodeJSON(raw, &s) != nil {
			return nil, false
		}
		if s = strings.TrimSpace(s); strings.ContainsAny(s, "\n\r\t") {
			fixed, _ := io.ReadAll(&rawControls{s: s})
			raw = fixed
		} else {
			raw = json.RawMessage(s)
		}
	}
	var m map[string]any
	if decodeJSON(raw, &m) != nil {
		return nil, false
	}
	b, err := json.Marshal(m)
	return b, err == nil
}

// rawControls reads the JSON text s with the newlines, carriage returns
// and tabs inside its strings escaped. It goes only as far as it is read:
// a reply of many calls had all that was left of it copied for each.
type rawControls struct {
	s       string
	at      int
	in, esc bool // inside a string, after a backslash
	half    byte // the rest of an escape the last read had no room for
	gave    int
	grew    []int // offsets in what it gave after which that is one byte longer
}

func (r *rawControls) Read(p []byte) (n int, err error) {
	for ; n < len(p); n++ {
		if r.half != 0 {
			p[n], r.half = r.half, 0
			continue
		}
		if r.at == len(r.s) {
			break
		}
		c := r.s[r.at]
		r.at++
		switch {
		case r.esc:
			r.esc = false
		case r.in && c == '\\':
			r.esc = true
		case c == '"':
			r.in = !r.in
		case r.in && (c == '\n' || c == '\r' || c == '\t'):
			r.half = map[byte]byte{'\n': 'n', '\r': 'r', '\t': 't'}[c]
			r.grew = append(r.grew, r.gave+n+2)
			c = '\\'
		}
		p[n] = c
	}
	r.gave += n
	if n == 0 && len(p) > 0 {
		return 0, io.EOF
	}
	return n, nil
}

// back is the offset in s of n in what it gave: n less one for each escape
// that ends by n. n itself is what they are compared with, not what is
// left of it so far: that stopped the count short after many newlines, and
// the offset was past the object's end, or past the end of s.
func (r *rawControls) back(n int) int {
	return n - sort.SearchInts(r.grew, n+1)
}

var textCallSeq atomic.Int64

func textCallID() string { return fmt.Sprintf("call_text_%d", textCallSeq.Add(1)) }

// textCallSee holds, in a translated reply, the text from where a call
// written into it begins, and at the reply's end hands see the calls it
// held, or the text when it held no calls.
type textCallSee struct {
	names   map[string]bool
	aliases map[string]string // pre-rename client tool name → offered name (zenFreeTools)
	see     func(Event)
	pending string // the text's end, which may be a mark begun
	held    string
	holds   growing // where held is joined
	holding bool
	// the reply made a call itself: no call is read out of its text, but
	// tags left in it (an upstream that made calls of DeepSeek's invokes
	// left the wrapper's </｜｜DSML｜｜ calls>) are still dropped, and so
	// are calls written of the tools it called (called, echoed)
	native bool
	called map[string]bool

	// made once a reply (allowed), not for every call it makes
	all    map[string]bool     // names and aliases
	before map[string][]string // a tool's aliases, by its offered name
}

// allowed is every name a call may be written with: names and aliases.
func (t *textCallSee) allowed() map[string]bool {
	if len(t.aliases) == 0 {
		return t.names
	}
	if t.all == nil {
		t.all = make(map[string]bool, len(t.names)+len(t.aliases))
		for k, v := range t.names {
			t.all[k] = v
		}
		t.before = make(map[string][]string, len(t.aliases))
		for alias, offered := range t.aliases {
			offer(t.all, alias)
			t.before[offered] = append(t.before[offered], alias)
		}
	}
	return t.all
}

// calls adds a tool the reply called itself to called, by each name a call
// of it may be written with.
func (t *textCallSee) calls(name string) {
	calledName(&t.called, name)
	if len(t.aliases) > 0 {
		t.allowed()
		for _, alias := range t.before[name] {
			calledName(&t.called, alias)
		}
	}
}

// calledName adds name to called, the tools a reply called itself.
func calledName(called *map[string]bool, name string) {
	if name == "" {
		return
	}
	if *called == nil {
		*called = map[string]bool{}
	}
	offer(*called, name)
}

func (t *textCallSee) event(ev Event) {
	switch ev.Kind {
	case KText:
		s := t.pending + ev.Text
		t.pending = ""
		if t.holding {
			t.held = t.holds.add(t.held, "", s)
			return
		}
		at, tail := textCallAt(s)
		if at >= 0 {
			t.holding, t.held, s = true, s[at:], s[:at]
		} else {
			t.pending, s = s[len(s)-tail:], s[:len(s)-tail]
		}
		s = t.keepSpace(s)
		if s != "" {
			t.see(Event{Kind: KText, Text: s})
		}
		return
	case KToolStart:
		t.calls(ev.Name)
		t.settle()
		t.native = true
	case KStop:
		if t.native {
			t.settle()
		}
		if t.holding && !t.native {
			if calls, rest, ok := parseTextCalls(t.held, t.allowed()); ok {
				t.holding, t.held = false, ""
				if rest != "" {
					t.see(Event{Kind: KText, Text: rest})
				}
				for _, c := range calls {
					name := c.Name
					if mapped, ok := t.aliases[name]; ok {
						name = mapped
					}
					t.see(Event{Kind: KToolStart, ID: textCallID(), Name: name})
					t.see(Event{Kind: KToolArgs, Text: string(c.Args)})
				}
				if len(calls) > 0 {
					ev.Stop = "tool"
				}
			}
		}
		t.release()
	case KError:
		t.release()
	}
	t.see(ev)
}

// keepSpace keeps back text that is only spaces after a call the reply
// made itself: the line break before tags left after the calls goes with
// them. What it gives is the text to hand on now.
func (t *textCallSee) keepSpace(s string) string {
	t.pending, t.held, s = spaceBack(t.native, t.holding, t.pending, t.held, s)
	return s
}

// settle drops what is held when it is tags and nothing else, or after a
// call the reply made only spaces, and hands it on as text when it isn't.
func (t *textCallSee) settle() {
	t.pending, t.held, t.holding = settled(t.native, t.holding, t.pending, t.held, t.allowed(), t.called)
	t.release()
}

// release hands on as text what is held.
func (t *textCallSee) release() {
	if s := t.pending + t.held; s != "" {
		t.see(Event{Kind: KText, Text: s})
	}
	t.pending, t.held, t.holding = "", "", false
}

// textCallTidy does the same in a relayed Chat Completions stream.
type textCallTidy struct {
	names   map[string]bool
	buf     []byte
	pending string
	held    string
	holds   growing // where held is joined
	holding bool
	native  bool
	called  map[string]bool // the tools the reply called itself
	last    map[string]any  // the last chunk read, for the ones made
}

func (t *textCallTidy) write(b []byte) []byte {
	t.buf = append(t.buf, b...)
	i := lineEnded(t.buf, len(b))
	if i < 0 {
		return nil
	}
	var out []byte
	for _, line := range bytes.SplitAfter(t.buf[:i+1], []byte("\n")) {
		out = append(out, t.line(line)...)
	}
	t.buf = append(t.buf[:0], t.buf[i+1:]...)
	return out
}

func (t *textCallTidy) flush() []byte {
	var out []byte
	if len(t.buf) > 0 {
		out = t.line(t.buf)
		t.buf = nil
	}
	return append(out, t.release()...)
}

// chunk is a Chat chunk like the last one read, with delta and finish.
func (t *textCallTidy) chunk(delta map[string]any, finish any) []byte {
	c := map[string]any{"object": "chat.completion.chunk"}
	for _, k := range []string{"id", "object", "created", "model"} {
		if v, ok := t.last[k]; ok {
			c[k] = v
		}
	}
	c["choices"] = []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}
	b, _ := marshalPlain(c)
	return append(append([]byte("data: "), b...), '\n', '\n')
}

// settle is release, but what is held goes as textCallSee's settle has
// it go.
func (t *textCallTidy) settle() []byte {
	t.pending, t.held, t.holding = settled(t.native, t.holding, t.pending, t.held, t.names, t.called)
	return t.release()
}

func (t *textCallTidy) release() []byte {
	s := t.pending + t.held
	t.pending, t.held, t.holding = "", "", false
	if s == "" {
		return nil
	}
	return t.chunk(map[string]any{"content": s}, nil)
}

func (t *textCallTidy) line(line []byte) []byte {
	body := bytes.TrimRight(line, "\r\n")
	data, ok := bytes.CutPrefix(body, []byte("data:"))
	if !ok {
		return line
	}
	data = bytes.TrimSpace(data)
	if string(data) == "[DONE]" {
		return append(t.release(), line...)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var ev map[string]any
	if dec.Decode(&ev) != nil || ev == nil {
		return line
	}
	t.last = ev
	choices, _ := ev["choices"].([]any)
	if len(choices) != 1 {
		return line
	}
	ch, _ := choices[0].(map[string]any)
	delta, _ := ch["delta"].(map[string]any)
	if ch == nil {
		return line
	}
	var pre []byte
	changed := false
	if calls, _ := delta["tool_calls"].([]any); len(calls) > 0 {
		for _, c := range calls {
			if c, _ := c.(map[string]any); c != nil {
				f, _ := c["function"].(map[string]any)
				n, _ := f["name"].(string)
				calledName(&t.called, n)
			}
		}
		if !t.native {
			pre, t.native = t.settle(), true
		}
	}
	if s, isStr := delta["content"].(string); isStr && s != "" {
		s = t.pending + s
		t.pending = ""
		if t.holding {
			t.held = t.holds.add(t.held, "", s)
			s = ""
		} else if at, tail := textCallAt(s); at >= 0 {
			t.holding, t.held, s = true, s[at:], s[:at]
		} else {
			t.pending, s = s[len(s)-tail:], s[:len(s)-tail]
		}
		t.pending, t.held, s = spaceBack(t.native, t.holding, t.pending, t.held, s)
		if s == "" {
			delete(delta, "content")
		} else {
			delta["content"] = s
		}
		changed = true
	}
	if f, _ := ch["finish_reason"].(string); f != "" && (t.holding || t.pending != "") {
		if calls, rest, ok := parseTextCalls(t.held, t.names); t.holding && !t.native && ok {
			t.holding, t.held = false, ""
			if rest != "" {
				pre = append(pre, t.chunk(map[string]any{"content": rest}, nil)...)
			}
			tcs := make([]any, len(calls))
			for i, c := range calls {
				tcs[i] = map[string]any{"index": i, "id": textCallID(), "type": "function",
					"function": map[string]any{"name": c.Name, "arguments": string(c.Args)}}
			}
			pre = append(pre, t.release()...)
			if len(tcs) > 0 {
				pre = append(pre, t.chunk(map[string]any{"tool_calls": tcs}, nil)...)
				ch["finish_reason"] = "tool_calls"
				changed = true
			}
		} else {
			pre = append(pre, t.settle()...)
		}
	}
	if !changed {
		return append(pre, line...)
	}
	if len(delta) == 0 && ch["finish_reason"] == nil && ev["usage"] == nil {
		return pre // nothing left to say
	}
	nb, err := marshalPlain(ev)
	if err != nil {
		return append(pre, line...)
	}
	return append(append(append(pre, "data: "...), nb...), line[len(body):]...)
}

// mayWriteCalls tells whether a whole Chat reply b could carry a call
// written into its text, for a request that offered names: one of
// textCallMarks' words is in it, however its JSON escapes the brackets.
func mayWriteCalls(b []byte, names map[string]bool) bool {
	return names != nil && (bodyHas(b, "tool_call") || bodyHas(b, "DSML") ||
		bodyHas(b, "invoke name=") || bodyHas(b, "function_calls"))
}

// wholeTextCalls reads the calls written into the content of a whole Chat
// reply's message, as textCallTidy reads a stream's: the text before the
// first is kept, the blocks become tool_calls and what is left of their
// tags goes. wrote is whether msg changed, called whether it now calls
// tools. A message that made a call itself has only tags and the calls
// it wrote of the tools it called taken out of its text (echoed); one
// whose written blocks aren't all calls of names with arguments that can
// be read is left as it came.
func wholeTextCalls(msg map[string]json.RawMessage, names map[string]bool) (wrote, called bool) {
	if names == nil {
		return false, false
	}
	var native []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	made := decodeJSON(msg["tool_calls"], &native) == nil && len(native) > 0
	var s string
	if decodeJSON(msg["content"], &s) != nil {
		return false, false
	}
	at, _ := textCallAt(s)
	if at < 0 {
		return false, false
	}
	if made {
		// the upstream made the calls itself: only tags left in its
		// text go (</｜｜DSML｜｜ calls>, 喜欢一个人 on Discord), and the
		// calls it wrote of the tools it called (#9967)
		var did map[string]bool
		for _, c := range native {
			calledName(&did, c.Function.Name)
		}
		rest, ok := echoed(s[at:], names, did)
		if !ok {
			return false, false
		}
		if text := strings.TrimRight(s[:at]+rest, " \t\r\n"); text != "" {
			msg["content"], _ = marshalPlain(text)
		} else {
			msg["content"] = json.RawMessage("null")
		}
		return true, true
	}
	calls, rest, ok := parseTextCalls(s[at:], names)
	if !ok {
		return false, false
	}
	text := s[:at] + rest
	if len(calls) == 0 {
		// tags and nothing else, dropped as a stream drops them
		msg["content"], _ = marshalPlain(text)
		return true, false
	}
	tcs := make([]map[string]any, len(calls))
	for i, c := range calls {
		tcs[i] = map[string]any{"id": textCallID(), "type": "function",
			"function": map[string]any{"name": c.Name, "arguments": string(c.Args)}}
	}
	if text != "" {
		msg["content"], _ = marshalPlain(text)
	} else {
		msg["content"] = json.RawMessage("null")
	}
	msg["tool_calls"], _ = marshalPlain(tcs)
	return true, true
}
