package gateway

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
)

// placeholderNote tells a model that the placeholders masking put in a
// request stand for real values that are put back before anything runs,
// so it uses them as written: a less able model refused to search with
// one, asked to verify it, or wrote it as "an example name" (treeMan on
// Discord). It goes to the vendor, so it names neither magpie nor any
// vendor or client (LESSONS: text magpie adds to a prompt), and it is the
// same on every turn, so a cached prefix stays cached. Its example isn't
// a placeholder masking writes (a 1 isn't in its alphabet), so it is
// never taken for one or put back.
const placeholderNote = "Values written like {{NAME_ab12cd34}} are placeholders for real values. " +
	"Use them exactly as written, in replies and in tool calls alike: they are filled in with the real values before anything runs. " +
	"Don't ask to verify them, and don't replace them with examples."

// noteBlock is placeholderNote as a block or part after the text it
// follows: a translator that joins a message's blocks into one string
// (Anthropic or Gemini to Chat) keeps it a paragraph of its own.
const noteBlock = "\n\n" + placeholderNote

// notesPlaceholders says whether a request masked with a value swapped
// for a placeholder is told so (placeholderNote) on its way to p. Not on
// two paths, where the request is to look as its own client sent it:
//   - a Claude subscription, run through the Claude Code binary, which
//     puts the caller's instructions in the run's first message, the
//     content Anthropic classifies (claude-subscription-bridge.md);
//   - Codex's ChatGPT sign-in, whose instructions are Codex's own
//     base_instructions and are never changed.
//
// Nor a Responses turn that goes on from a stored response: its input is
// only the new items, and the note, said each turn, would pile up in the
// stored conversation.
func notesPlaceholders(p provider.Provider, from provider.Protocol, body []byte) bool {
	if p.Account != nil && (p.Account.Agent == "claude" || p.Account.Agent == "codex") {
		return false
	}
	if from == provider.Responses && topView(body, "previous_response_id").String() != "" {
		return false
	}
	return true
}

// withPlaceholderNote is body with placeholderNote said where the model
// takes instructions, or after the tool output that brought the first
// placeholder in, and never inside text a person wrote: a translator, or
// any client that sends text to be worked on, sends that text as the
// user's message, and a note added to it is translated with it (@CNSA0422
// on X: a page translated through a Hunyuan translation plugin came back
// with the note in Chinese in it).
//
// So the earliest message with a placeholder decides. A tool's output
// (Anthropic's tool_result, Chat's tool message, Gemini's
// functionResponse, Responses' *_call_output) is told after what it has,
// so a value first found halfway through a task leaves the conversation
// before it, and its cached prefix, as it went
// (TestMaskedConversationKeepsItsCachedPrefix). Anything else (a user's
// or an assistant's text, the instructions, the tools) is told in the
// instructions: the end of Anthropic's system, the end of Chat's first
// system (or developer) message or one of its own first, a part after
// Gemini's systemInstruction's or one of its own. A value a person first
// writes mid-conversation so changes the instructions once, and every
// later turn is told the same. Responses' instructions are never changed
// (Codex's base_instructions): a developer message of its own goes first
// when the instructions or tools hold one, right before the earliest
// user, system or developer message with one, or else after the earliest
// item with one and the tool outputs beside it. On a later turn the same
// message is the earliest, told the same, so the note never moves. A body
// it can't read, or with no placeholder or no place for it, is returned
// as it is; the edit is made in place in the bytes, the rest as the
// client wrote it.
func withPlaceholderNote(from provider.Protocol, body []byte) []byte {
	// read where it lies: gjson.ParseBytes and string(body) each copied
	// the whole conversation, on every request of a masked one
	if firstByte(body) != '{' || placeholderIn(body) < 0 {
		return body
	}
	if len(body) < validMemoMin {
		if !gjson.ValidBytes(body) {
			return body
		}
	} else if valid, _ := longBody(body); !valid {
		return body
	}
	switch from {
	case provider.Anthropic:
		return withNoteAnthropic(body)
	case provider.Chat:
		return withNoteChat(body)
	case provider.Responses:
		return withNoteResponses(body)
	case provider.Gemini:
		return withNoteGemini(body)
	}
	return body
}

// placeholderWalk finds the placeholders of a text, written as masking
// writes them, one after the other. An agent's own code is full of single
// braces, which a search for two of them stopped at each of.
type placeholderWalk struct {
	b  []byte
	at int // read up to here
	n  needle
}

func placeholdersOf(b []byte) placeholderWalk {
	n := needleIn(b, "{{")
	n.pair, n.l = true, 1-n.k
	return placeholderWalk{b: b, n: n}
}

// next is where the next placeholder is and how long; -1 when there is none.
func (w *placeholderWalk) next() (i, size int) {
	for {
		i := w.n.index(w.b[w.at:])
		if i < 0 {
			w.at = len(w.b)
			return -1, 0
		}
		i += w.at
		if size := redact.PlaceholderLen(bytesStr(w.b[i:])); size > 0 {
			w.at = i + size
			return i, size
		}
		w.at = i + 1
	}
}

// placeholderIn is where b first has a placeholder, in JSON or not; -1 for
// none.
func placeholderIn(b []byte) int {
	w := placeholdersOf(b)
	i, _ := w.next()
	return i
}

// holdsPlaceholder says whether r's text has a placeholder.
func holdsPlaceholder(r gjson.Result) bool { return placeholderIn(eventBytes(r.Raw)) >= 0 }

// earliest is the first element of the list r of body with a placeholder.
// ok is false when r has none; el is nil when r has one and is no list. A
// placeholder lies in one string, and so in one element: the first one's
// place says which, and no element is read for it.
func earliest(body []byte, r gjson.Result) (el []byte, ok bool) {
	fromEarliest(body, r, func(e []byte) bool {
		el, ok = e, true
		return false
	})
	return el, ok
}

// fromEarliest calls f with the element earliest is and those after it,
// until f returns false.
func fromEarliest(body []byte, r gjson.Result, f func(el []byte) bool) {
	if !at(body, r) {
		return
	}
	list := body[r.Index : r.Index+len(r.Raw)]
	p := placeholderIn(list)
	if p < 0 {
		return
	}
	if list[0] != '[' {
		f(nil)
		return
	}
	first := startOf(list) + uintptr(p)
	eachElement(list, func(el []byte) bool {
		return startOf(el)+uintptr(len(el)) <= first || f(el)
	})
}

// memberIn is el's value of key, placed in body, which el is a part of.
func memberIn(body, el []byte, key string) gjson.Result {
	r := gjson.Get(bytesStr(el), key)
	if from, ok := offsetIn(body, el); ok && r.Index > 0 {
		r.Index += from
	}
	return r
}

// anyHolds says whether an element of the array r that ok picks holds a
// placeholder.
func anyHolds(r gjson.Result, ok func(gjson.Result) bool) bool {
	for _, e := range r.Array() {
		if ok(e) && holdsPlaceholder(e) {
			return true
		}
	}
	return false
}

func withNoteAnthropic(body []byte) []byte {
	s := topView(body, "system")
	if !holdsPlaceholder(s) && !holdsPlaceholder(topView(body, "tools")) {
		el, ok := earliest(body, topView(body, "messages"))
		if !ok {
			return body
		}
		// a tool's output, tool_result or a server tool's own
		// (web_search_tool_result, mcp_tool_result…), is told after it
		c := memberIn(body, el, "content")
		if c.IsArray() && anyHolds(c, func(b gjson.Result) bool { return strings.HasSuffix(b.Get("type").String(), "tool_result") }) {
			return appended(body, c, textPart("text"))
		}
	}
	switch {
	case !s.Exists():
		return withTopField(body, "system", noteQuoted(placeholderNote))
	case s.Type == gjson.Null:
		return spliced(body, s, noteQuoted(placeholderNote))
	case s.Type == gjson.String:
		return spliced(body, s, noteQuoted(withLine(s.String(), placeholderNote)))
	case s.IsArray():
		return appended(body, s, textPart("text"))
	}
	return body
}

func withNoteChat(body []byte) []byte {
	msgs := topView(body, "messages")
	if !msgs.IsArray() {
		return body
	}
	tools := holdsPlaceholder(topView(body, "tools"))
	if !tools {
		el, ok := earliest(body, msgs)
		if !ok {
			return body
		}
		// a tool's output is told after what it has
		if role := roleOf(el); role == "tool" || role == "function" {
			return withNoteOnChatMessage(body, el)
		}
	}
	// the instructions: the first system message, or one of their own
	var system []byte
	eachElement(body[msgs.Index:msgs.Index+len(msgs.Raw)], func(el []byte) bool {
		if systemRole(roleOf(el)) {
			system = el
		}
		return system == nil
	})
	if system != nil {
		return withNoteOnChatMessage(body, system)
	}
	return prepended(body, msgs, noteJSON(map[string]any{"role": "system", "content": placeholderNote}))
}

// withNoteOnChatMessage is body with the note after the content of its Chat
// message el.
func withNoteOnChatMessage(body, el []byte) []byte {
	c := memberIn(body, el, "content")
	switch {
	case c.Type == gjson.String:
		return spliced(body, c, noteQuoted(withLine(c.String(), placeholderNote)))
	case c.IsArray():
		return appended(body, c, textPart("text"))
	case c.Type == gjson.Null:
		return spliced(body, c, noteQuoted(placeholderNote))
	}
	return body
}

// roleOf is the role of the message el.
func roleOf(el []byte) string { return gjson.Get(bytesStr(el), "role").String() }

func isSystemRole(m gjson.Result) bool { return systemRole(m.Get("role").String()) }

func systemRole(role string) bool { return role == "system" || role == "developer" }

func withNoteResponses(body []byte) []byte {
	in := topView(body, "input")
	dev := noteJSON(map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": placeholderNote}}})
	if in.Type == gjson.String {
		user := noteJSON(map[string]any{"role": "user", "content": in.String()})
		return spliced(body, in, []byte("["+string(dev)+","+string(user)+"]"))
	}
	if !in.IsArray() {
		return body
	}
	if holdsPlaceholder(topView(body, "instructions")) || holdsPlaceholder(topView(body, "tools")) {
		return prepended(body, in, dev)
	}
	// a person's message is told right before it: what follows it is the
	// model's to answer. An assistant's message or a call stays beside
	// what it belongs with (a reasoning item before it), told after it and
	// the outputs beside it: a call's run of outputs stays whole
	var last []byte
	before := false
	fromEarliest(body, in, func(el []byte) bool {
		if last != nil && !strings.HasSuffix(gjson.Get(bytesStr(el), "type").String(), "_call_output") {
			return false
		}
		if last == nil {
			role := roleOf(el)
			before = systemRole(role) || role == "user"
		}
		last = el
		return !before
	})
	i, ok := offsetIn(body, last)
	switch {
	case !ok:
		return body
	case before:
		return insertAt(body, i, string(dev)+",")
	}
	return insertAt(body, i+len(last), ","+string(dev))
}

func withNoteGemini(body []byte) []byte {
	key, si := "systemInstruction", gjson.Result{}
	for _, k := range []string{"systemInstruction", "system_instruction"} {
		if r := topView(body, k); r.Exists() && (!si.Exists() || si.Type == gjson.Null) {
			key, si = k, r
		}
	}
	if !holdsPlaceholder(si) && !holdsPlaceholder(topView(body, "tools")) {
		el, ok := earliest(body, topView(body, "contents"))
		if !ok {
			return body
		}
		// a tool's output (functionResponse) is told after what it has,
		// unless the client sent it as role "model" (Antigravity CLI,
		// #10836): appending a text part to a model turn turns it into a
		// trailing model prefill that Gemini upstreams reject with 400
		// ("Requests ending with a model turn are not supported"). Fall
		// through to systemInstruction instead.
		parts := memberIn(body, el, "parts")
		if !strings.EqualFold(roleOf(el), "model") && parts.IsArray() && anyHolds(parts, func(p gjson.Result) bool {
			return p.Get("functionResponse").Exists() || p.Get("function_response").Exists()
		}) {
			return appended(body, parts, noteJSON(map[string]any{"text": noteBlock}))
		}
	}
	own := noteJSON(map[string]any{"parts": []any{map[string]any{"text": placeholderNote}}})
	switch {
	case !si.Exists():
		return withTopField(body, key, own)
	case si.Type == gjson.Null:
		return spliced(body, si, own)
	}
	if parts := si.Get("parts"); parts.IsArray() {
		return appended(body, parts, noteJSON(map[string]any{"text": noteBlock}))
	}
	return body
}

// textPart is placeholderNote as a content part of the given type.
func textPart(typ string) []byte {
	return noteJSON(map[string]any{"type": typ, "text": noteBlock})
}

// quoted is s as a JSON string, <, > and & as written.
func noteQuoted(s string) []byte { return noteJSON(s) }

func noteJSON(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// at says whether r's raw text is where its Index says in body: gjson
// sets no Index for a value it can't place.
func at(body []byte, r gjson.Result) bool {
	return r.Index > 0 && r.Index+len(r.Raw) <= len(body) && string(body[r.Index:r.Index+len(r.Raw)]) == r.Raw
}

// spliced is body with r's value replaced by v.
func spliced(body []byte, r gjson.Result, v []byte) []byte {
	if !at(body, r) {
		return body
	}
	out := make([]byte, 0, len(body)+len(v))
	out = append(out, body[:r.Index]...)
	out = append(out, v...)
	return append(out, body[r.Index+len(r.Raw):]...)
}

// appended is body with item added at the end of the array r.
func appended(body []byte, r gjson.Result, item []byte) []byte {
	if !at(body, r) {
		return body
	}
	end := r.Index + len(r.Raw) - 1 // its ]
	sep := ","
	if firstByte(body[r.Index+1:]) == ']' {
		sep = ""
	}
	return insertAt(body, end, sep+string(item))
}

// prepended is body with item put first in the array r.
func prepended(body []byte, r gjson.Result, item []byte) []byte {
	if !at(body, r) {
		return body
	}
	sep := ","
	if firstByte(body[r.Index+1:]) == ']' {
		sep = ""
	}
	return insertAt(body, r.Index+1, string(item)+sep)
}

// withTopField is the object body with a field it doesn't have added
// first.
func withTopField(body []byte, key string, v []byte) []byte {
	i := bytes.IndexByte(body, '{')
	if i < 0 {
		return body
	}
	sep := ","
	if firstByte(body[i+1:]) == '}' {
		sep = ""
	}
	return insertAt(body, i+1, string(noteQuoted(key))+":"+string(v)+sep)
}

// firstByte is b's first byte that isn't JSON's white space, 0 for none.
func firstByte(b []byte) byte {
	for _, c := range b {
		switch c {
		case ' ', '\t', '\n', '\r':
		default:
			return c
		}
	}
	return 0
}

func insertAt(body []byte, i int, s string) []byte {
	out := make([]byte, 0, len(body)+len(s))
	out = append(out, body[:i]...)
	out = append(out, s...)
	return append(out, body[i:]...)
}
