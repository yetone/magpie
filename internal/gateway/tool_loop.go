package gateway

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A model can also loop across turns: it asks for the same tool call, the
// agent runs it and sends back the same result, and the model asks for it
// again. Codex Desktop on WorkBuddy's deepseek-v4-pro read the same code
// 308 times in half an hour, and 340 times that evening, 537 credits for
// nothing (audie on Discord). Every turn of such a loop carries the whole
// conversation, so the loop is in the request itself: its newest turns are
// the same calls with the same arguments answered with the same results.
//
// toolLoopGuard first tells the model: a request whose last
// toolLoopRepeats turns are all that one exchange goes on to the model
// with a short line added to its newest tool result, saying the call has
// come back the same that many times and to change course (yummypyrus on
// X: a pause ended a task the model could have turned around itself).
// The agent keeps the result as it ran it, so its next request carries
// the same turns without the line: if the model asks for the same call
// again and gets the same result, that request (toolLoopStops turns) is
// answered here, in the agent's own API, with a notice that ends the
// agent's turn, and sent nowhere. A turn that got a different result (a
// poll whose answer moved, a file that changed) is progress and starts
// the count again, as does anything the user says: the notice itself is
// a turn without calls, so the user's next word goes on with the
// conversation. Both are on with Settings' Stop looping replies
// (settings.NoLoopGuard off), as loopGuard is.

// toolLoopRepeats is how many turns in a row of the same calls answered
// with the same results have the model told so, on the next request.
const toolLoopRepeats = 8

// toolLoopStops is how many such turns stop the next request: the one
// after the model was told, which it asked the same call again.
const toolLoopStops = toolLoopRepeats + 1

// toolLoopWho is who answered such a turn, as the Routing view names it.
const toolLoopWho = "Tool loop stopped"

// toolResultMarks are what each API's tool result is written with, for a
// body with fewer than toolLoopRepeats of them to be let by unparsed.
var toolResultMarks = map[provider.Protocol][]string{
	provider.Responses: {`_output"`}, // function_call_output, custom_tool_call_output, …
	provider.Chat:      {`"tool_call_id"`},
	provider.Anthropic: {`"tool_result"`},
	provider.Gemini:    {`"functionResponse"`, `"function_response"`},
}

// toolLoopGuard is body as r goes on, with the model told of the tool
// loop its conversation is in, or stopped true when r was answered here,
// its loop having gone on after the model was told.
func (s *Server) toolLoopGuard(w http.ResponseWriter, r *http.Request, from provider.Protocol, body []byte) (_ []byte, stopped bool) {
	if settings.Ref().NoLoopGuard || !mayLoop(from, body) {
		return body, false
	}
	req, loop, ok := loopIn(from, body)
	if !ok {
		return body, false
	}
	if loop.turns < toolLoopStops {
		if told, ok := nudged(from, body, fmt.Sprintf(toolLoopNudge, loop.turns)); ok {
			log.Printf("gateway: tool loop: the same tool call got the same result %d turns in a row (%s); the model is told so on its newest result", loop.turns, loop.called())
			return told, false
		}
		// a result nothing can be added to: stopped, as before the
		// model was told first
	}
	why := loop.why()
	req.startAlone = readsStartAlone(r)
	s.answeredHere(r, from, body, toolLoopWho, why, func() {
		writeLocalText(w, from, req, loop.notice(conversationLang(from, body)))
	})
	return body, true
}

// loopIn is the tool loop body's conversation ends in, with the parse of
// the tail it was found in, or ok false.
func loopIn(from provider.Protocol, body []byte) (_ *Request, _ toolLoop, ok bool) {
	// the newest few items first: a conversation whose newest two turns
	// differ is in no loop, and that is most turns of most conversations
	tail, whole := peekOf(from, body)
	if !whole {
		if req, err := parse(from, tail); err == nil && !mayRepeat(req.Messages) {
			return nil, toolLoop{}, false
		}
		tail = tailOf(from, body)
	}
	if (from == provider.Anthropic || from == provider.Chat) && !textToolNotes(tail) {
		return nil, toolLoop{}, false
	}
	req, err := parse(from, tail)
	if err != nil {
		return nil, toolLoop{}, false // serve says what is wrong with it
	}
	loop, ok := toolLoopOf(req.Messages)
	if !ok {
		return nil, toolLoop{}, false
	}
	return req, loop, true
}

// mayLoop: body has results enough to hold a loop.
func mayLoop(from provider.Protocol, body []byte) bool {
	n := 0
	for _, m := range toolResultMarks[from] {
		n += bodyCount(body, m, toolLoopRepeats-n)
	}
	return n >= toolLoopRepeats
}

// textToolNotes checks the raw notes before the parser can leave an
// unfamiliar block out. Only text or a genuinely empty marker can be
// compared safely; an instruction in any other shape lets this turn by.
func textToolNotes(body []byte) bool {
	known := true
	getIn(body, "messages").ForEach(func(_, m gjson.Result) bool {
		if role := m.Get("role").String(); role != "system" && role != "developer" {
			return true
		}
		content := m.Get("content")
		if content.Type == gjson.String {
			return true
		}
		if !content.IsArray() {
			known = false
			return false
		}
		content.ForEach(func(_, p gjson.Result) bool {
			known = p.Get("type").String() == "text" && p.Get("text").Type == gjson.String
			return known
		})
		return known
	})
	return known
}

// conversationKey is where each API keeps a request's conversation.
var conversationKey = map[provider.Protocol]string{
	provider.Responses: "input",
	provider.Chat:      "messages",
	provider.Anthropic: "messages",
	provider.Gemini:    "contents",
}

// tailItems is how many of a conversation's newest messages (a Responses
// input's items) are read for a loop: toolLoopStops turns are 18
// messages, or 63 Responses items with reasoning and three calls a turn.
// A loop of more calls a turn than fit isn't seen.
const tailItems = 8 * toolLoopStops

// tailOf is body with only the newest tailItems of its conversation, for
// the guard to parse a turn's end and not the whole of a long one, which
// took ~30ms and 20MB a turn of 1.5MB; gjson finds the items without
// decoding them. A body whose conversation isn't such a list is as it came.
func tailOf(from provider.Protocol, body []byte) []byte {
	b, _ := tailOfN(from, body, tailItems)
	return b
}

// peekItems is how many of a conversation's newest items the guard reads
// first, for its newest two turns (mayRepeat). Each turn the guard parsed
// the newest tailItems to compare two turns: ~0.55 MB a 370 KB Claude Code
// request, a sixth of all the gateway allocated for it.
const peekItems = 2 * 8

// peekOf is the body the guard reads first: a request of the newest
// peekItems of its conversation and nothing else, as mayRepeat reads the
// messages only, and the messages are read alone. With the request's
// tools and system beside them (~73 KB a Claude Code request), they were
// copied and parsed on every turn of a long conversation. whole is
// tailOfN's.
func peekOf(from provider.Protocol, body []byte) (_ []byte, whole bool) {
	return tailOfIn(from, body, peekItems, true)
}

// tailOfN is tailOf with the newest keep items (at most tailItems), and
// whole true when the list had no more than keep, the body as it came.
func tailOfN(from provider.Protocol, body []byte, keep int) (_ []byte, whole bool) {
	return tailOfIn(from, body, keep, false)
}

// tailOfIn is tailOfN; bare, the conversation alone, under its key.
func tailOfIn(from provider.Protocol, body []byte, keep int, bare bool) (_ []byte, whole bool) {
	list := getIn(body, conversationKey[from])
	if !list.IsArray() || list.Index <= 0 {
		return body, true
	}
	head, rest := body[:list.Index], body[list.Index+len(list.Raw):]
	if bare {
		head, rest = append(append([]byte(`{"`), conversationKey[from]...), `":`...), []byte("}")
	}
	talk := body[list.Index : list.Index+len(list.Raw)]
	if ends, ok := talkEndsOf(talk); ok {
		n := ends.len()
		if n <= keep {
			return body, true
		}
		out := make([]byte, 0, len(head)+len(talk)-ends.at(n-keep-1)+2+len(rest))
		out = append(append(out, head...), '[')
		ends.each(talk, n-keep, func(el []byte) bool {
			if out[len(out)-1] != '[' {
				out = append(out, ',')
			}
			out = append(out, el...)
			return true
		})
		out = append(out, ']')
		return append(out, rest...), false
	}
	// the newest tailItems items, in a ring: a list of every item was
	// some 90 KB a 1,000-item Codex input, made on every agent turn
	type item struct {
		raw   string
		index int
	}
	var ring [tailItems]item
	n := 0
	list.ForEach(func(_, v gjson.Result) bool {
		ring[n%keep] = item{v.Raw, v.Index}
		n++
		return true
	})
	if n <= keep {
		return body, true
	}
	first, last := ring[n%keep], ring[(n-1)%keep]
	items := last.index + len(last.raw) - first.index + 2
	// a slice made to its size, not a bytes.Buffer: under -race the
	// Buffer's Grow allocates its slice twice
	out := make([]byte, 0, len(head)+items+len(rest))
	out = append(out, head...)
	out = append(out, '[')
	for i := range keep {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, ring[(n+i)%keep].raw...)
	}
	out = append(out, ']')
	return append(out, rest...), false
}

// toolLoop is a conversation's newest exchange and how many turns in a row
// it was made.
type toolLoop struct {
	calls   []Part // the turn's calls, for the notice to name
	turns   int
	refusal string
}

// toolLoopOf is the loop msgs end in, when their last toolLoopRepeats
// turns are one exchange: the same calls answered with the same results.
// The turns are summed newest first and only back to the first that
// differs from the newest: a conversation in no loop has two summed, not
// every turn of its tail, each call's arguments decoded and written again
// and each result copied into a key (a Claude Code turn of 370 KB spent
// ~0.6 MB a request summing turns it never compared).
func toolLoopOf(msgs []Message) (toolLoop, bool) {
	runs := turnRuns(msgs)
	last, n := repeats(runs, len(runs))
	if n < toolLoopRepeats {
		return toolLoop{}, false
	}
	return toolLoop{calls: last.calls, turns: n, refusal: toolRefusal(last.calls, runs[len(runs)-1].parts)}, true
}

var customToolName = lazyre.New(`^[a-zA-Z0-9_-]+$`)

// Codex can refuse a custom tool in plain text, without an error flag
// (#7099). Only after finding a loop, recognize the complete diagnostic
// for a call in its newest turn. Never quote a snippet of arbitrary
// output in the log or in a reply the agent can send on its next turn.
func toolRefusal(calls, said []Part) string {
	const prefix = "unsupported custom tool call: "
	type call struct{ id, name string }
	var made map[call]bool
	for _, p := range said {
		if p.Kind != ToolResult || p.CallID == "" || len(p.Images) != 0 || len(p.Audio) != 0 {
			continue
		}
		name, ok := strings.CutPrefix(p.Text, prefix)
		if !ok || name == "" || len(name) > 64 || !customToolName.MatchString(name) {
			continue
		}
		if made == nil {
			made = make(map[call]bool, len(calls))
			for _, c := range calls {
				made[call{c.ID, c.Name}] = true
			}
		}
		// A function call to exec_command can carry the refusal
		// of exec too, as in the original #7099 regression test.
		if made[call{p.CallID, name}] || name == "exec" && made[call{p.CallID, "exec_command"}] {
			return prefix + name
		}
	}
	return ""
}

// mayRepeat is false when msgs, a conversation's newest items, end in two
// turns that aren't one exchange (or in a turn of waits), so are in no
// loop: what toolLoopOf finds of every longer tail of the conversation.
// It can't tell when the oldest of the four runs it compares may be cut
// short at the items' start, the first run.
func mayRepeat(msgs []Message) bool {
	runs := turnRuns(msgs)
	if len(runs) < 5 {
		return true
	}
	_, n := repeats(runs, 2)
	return n >= 2
}

// repeats is runs' newest exchange and how many turns in a row, newest
// first and at most most, made it; 0 when the newest is all waits.
func repeats(runs []turnRun, most int) (last exchange, n int) {
	for i := len(runs) - 1; i >= 1 && n < most; i -= 2 {
		said, asked := runs[i], runs[i-1]
		if said.role != "user" || asked.role != "assistant" {
			break
		}
		e, ok := exchangeOf(asked.parts, said.parts)
		if !ok {
			break
		}
		if n == 0 {
			if allWaits(e.calls) {
				return exchange{}, 0
			}
			last = e
		} else if e.sum != last.sum {
			break
		}
		n++
	}
	return last, n
}

// A call made to wait (clock__sleep {"duration_ms":60000} while CI runs)
// is asked again with the same arguments and answered the same by design;
// the time it takes is the progress, which a request doesn't carry. A turn
// whose calls are all waits is never a loop. A turn that waits and also
// runs another call is judged as before.

// waitWords are the words in a tool's name that make it a wait.
var waitWords = map[string]bool{"sleep": true, "wait": true, "delay": true, "pause": true, "poll": true}

// durationKeys are the argument names of a bare wait.
var durationKeys = map[string]bool{"duration": true, "duration_ms": true, "duration_s": true, "duration_seconds": true, "ms": true, "milliseconds": true, "seconds": true, "secs": true, "sec": true, "timeout": true, "timeout_ms": true, "delay": true, "delay_ms": true, "minutes": true}

func allWaits(calls []Part) bool {
	for _, c := range calls {
		if !isWait(c) {
			return false
		}
	}
	return len(calls) > 0
}

// isWait: the tool's own name (after any server__ or namespace prefix, so
// a server called "wait" doesn't make its tools waits) has a wait word, or
// its arguments are only a duration.
func isWait(c Part) bool {
	name := c.Name
	for _, sep := range []string{"__", ".", "/", ":"} {
		if i := strings.LastIndex(name, sep); i >= 0 {
			name = name[i+len(sep):]
		}
	}
	// split on anything but a letter, and before a capital (waitForCi)
	var words []string
	cur := []rune{}
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z':
			flush()
			cur = append(cur, r)
		case r >= 'a' && r <= 'z':
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	for _, w := range words {
		if waitWords[w] {
			return true
		}
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(c.Args, &args) != nil || len(args) == 0 {
		return false
	}
	for k, v := range args {
		var n float64
		if !durationKeys[strings.ToLower(k)] || json.Unmarshal(v, &n) != nil {
			return false
		}
	}
	return true
}

// exchange is one turn of tool use: the assistant's calls and the results
// the agent sent back, summed without their ids, which differ every turn.
type exchange struct {
	sum   uint64
	calls []Part
}

// turnRun is one turn of a conversation: consecutive messages of one role.
type turnRun struct {
	role  string
	parts []Part
}

// turnRuns are msgs' turns, oldest first, for toolLoopOf to read the
// turns of tool use the conversation ends in, back to the newest turn that
// wasn't one: an assistant turn with no call, or a user turn with no
// result. Consecutive messages of one role are one turn (a Responses
// reasoning item and its call, a call's several outputs). Text-only
// system/developer notes after results belong to that exchange for this
// scan: Claude Desktop adds a style reminder there every turn. Their text
// is summed too, so a changed instruction starts the count anew. A turn
// of one message shares its parts, capped, so a later message of its
// role is appended to a copy.
func turnRuns(msgs []Message) []turnRun {
	runs := make([]turnRun, 0, len(msgs))
	for _, m := range msgs {
		if m.Role == "system" || m.Role == "developer" {
			if len(m.Parts) == 0 {
				continue // a Claude effort marker, with no message content
			}
			if n := len(runs); n > 0 && runs[n-1].role == "user" && !slices.ContainsFunc(m.Parts, func(p Part) bool { return p.Kind != Text }) {
				for _, p := range m.Parts {
					p.Kind = Kind(m.Role) // a side note, not user text or a result
					runs[n-1].parts = append(runs[n-1].parts, p)
				}
				continue
			}
		}
		if n := len(runs); n > 0 && runs[n-1].role == m.Role {
			runs[n-1].parts = append(runs[n-1].parts, m.Parts...)
			continue
		}
		runs = append(runs, turnRun{m.Role, slices.Clip(m.Parts)})
	}
	return runs
}

// loopSeed seeds the sums of exchanges, which are compared only with
// each other, within one request.
var loopSeed = maphash.MakeSeed()

// exchangeOf sums one turn: each call by its name and arguments, with the
// result the agent gave it, and anything else the user's side said beside
// the results (a reminder an agent adds to each, a word of the user's).
// The calls are summed apart and their sums sorted, so their order doesn't
// count; what else was said is summed in order. Nothing is copied to be
// summed: each part is written into the hash where it is.
func exchangeOf(asked, said []Part) (exchange, bool) {
	var calls []Part
	for _, p := range asked {
		if p.Kind == ToolCall {
			calls = append(calls, p)
		}
	}
	if len(calls) == 0 || !slices.ContainsFunc(said, func(p Part) bool { return p.Kind == ToolResult }) {
		return exchange{}, false
	}
	var h maphash.Hash
	h.SetSeed(loopSeed)
	// each call with its results, in the order they came; then the
	// results of no call here, grouped by the id they answer
	keys := make([]uint64, 0, len(calls)+1)
	// each id's first result, and each result's next one of its id, as
	// places in said counted from 1: a look through every result for each
	// call took 12 s of a core for forty thousand of each
	results := map[string]int{}
	next := make([]int, len(said))
	for j := len(said) - 1; j >= 0; j-- {
		if p := &said[j]; p.Kind == ToolResult {
			next[j], results[p.CallID] = results[p.CallID], j+1
		}
	}
	sum := func(id string) {
		first := results[id]
		for j := first; j != 0; j = next[j-1] {
			if j != first {
				h.WriteByte(1)
			}
			writeResultSum(&h, said[j-1])
		}
		delete(results, id)
	}
	for _, c := range calls {
		h.Reset()
		h.WriteString(c.Name)
		h.WriteByte(0)
		h.WriteString(steadyArgs(c.Args))
		h.WriteByte(0)
		sum(c.ID)
		keys = append(keys, h.Sum64())
	}
	for id := range results { // of no call here
		h.Reset()
		h.WriteByte(0)
		h.WriteByte(0)
		sum(id)
		keys = append(keys, h.Sum64())
	}
	slices.Sort(keys)
	h.Reset()
	var n [8]byte
	for _, k := range keys {
		binary.LittleEndian.PutUint64(n[:], k)
		h.Write(n[:])
		h.WriteByte(0xff)
	}
	for _, p := range said {
		switch p.Kind {
		case ToolResult:
			continue
		case Text:
			h.WriteString("text")
			h.WriteByte(0)
			h.WriteString(p.Text)
		default:
			h.WriteString(string(p.Kind))
			h.WriteByte(0)
			h.WriteString(p.Text)
			h.WriteString(p.Data)
			h.WriteString(p.URL)
		}
		h.WriteByte(0xfe)
	}
	return exchange{sum: h.Sum64(), calls: calls}, true
}

// steadyArgs is a call's arguments with their keys in one order, as two
// turns asking the same may write them differently.
func steadyArgs(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

// writeResultSum writes a result as told apart from another into h: its
// text without what an agent writes of the run itself rather than of what
// it found, and its images.
func writeResultSum(h *maphash.Hash, p Part) {
	if p.IsError {
		h.WriteString("error")
		h.WriteByte(0)
	}
	h.WriteString(steadyResult(p.Text))
	for _, ims := range [2][]Part{p.Images, p.Audio} {
		for _, im := range ims {
			h.WriteByte(0)
			h.WriteString(im.MediaType)
			h.WriteString(im.Data)
			h.WriteString(im.URL)
		}
	}
}

// runNoise is what an agent's result says of the run, which differs every
// time the same command is run: Codex's wall time ("Wall time: 0.0246
// seconds", its exec's "Wall time 0.1 seconds"), its unified exec's chunk
// id, and its shell's duration_seconds.
var runNoise = []struct {
	mark string // in a result the expression may change
	re   *lazyre.RE
	with string
}{
	{"Wall time", lazyre.New(`(?m)^(Wall time:? )[0-9.]+( seconds?)`), "${1}#${2}"},
	{"Chunk ID: ", lazyre.New(`(?m)^(Chunk ID: )\S+`), "${1}#"},
	{`"duration_seconds"`, lazyre.New(`("duration_seconds"\s*:\s*)[0-9.eE+-]+`), "${1}#"},
}

// benchLine and benchOk are what go test -bench writes of the run itself
// rather than of what it found, which differs every time the same
// benchmark runs: the iteration count and every number-with-unit column of
// a result line, and the package summary's elapsed seconds. The
// benchmark's name, its status (ok, FAIL) and the package stay, so a
// benchmark whose code changed is still a different result.
var (
	// benchLine is a result line's jittered numbers: "BenchmarkParse-8
	// 1000 123.4 ns/op 5.1 MB/s 320 B/op 2 allocs/op", a custom metric
	// (MB/req, B/op-saved) among them. Only a number with a unit Go's
	// testing writes is taken, so "ns/operations" and prose after the
	// numbers are left alone.
	benchLine = lazyre.New(`(?m)^(Benchmark\S*)[ \t]+[0-9]+(?:[ \t]+[0-9.]+ [A-Za-zµ]+/(?:op(?:-[A-Za-z0-9]+)*|s|sec|req|iter|ns|ms|µs))+(\r?)$`)
	// benchOk is a summary line's elapsed time: Go's cmd/go prints "ok  \t"
	// (two spaces, a tab) before the package, FAIL a plain tab.
	benchOk = lazyre.New(`(?m)^(ok|FAIL)([ \t]*\t)([^\t\n]+)[ \t]+[0-9.]+s([ \r]*)$`)
)

func steadyResult(s string) string {
	for _, n := range runNoise {
		if strings.Contains(s, n.mark) {
			s = n.re.ReplaceAllString(s, n.with)
		}
	}
	// benchmark noise only where the result really is a benchmark's: a
	// plain TSV whose rows start with ok, or source that mentions ns/op,
	// is left as it is
	if strings.Contains(s, "ns/op") && benchLine.MatchString(s) {
		s = benchLine.ReplaceAllString(s, "${1} #${2}")
		s = benchOk.ReplaceAllString(s, "${1}${2}${3}\t#${4}")
	}
	return s
}

// callsNamed is how many of a turn's calls the notice names.
const callsNamed = 10

// called is a turn's calls as the notice names them, each cut short.
func (l toolLoop) called() string {
	names := make([]string, 0, min(len(l.calls), callsNamed+1))
	for i, c := range l.calls {
		if i == callsNamed {
			names = append(names, "…")
			break
		}
		args := steadyArgs(c.Args)
		if r := []rune(args); len(r) > 120 {
			args = string(r[:120]) + "…"
		}
		names = append(names, budget.Name(c.Name)+" "+args)
	}
	return strings.Join(names, "; ")
}

// why is what the Routing, Usage and Sessions views say of the turn.
func (l toolLoop) why() string {
	if l.refusal != "" {
		return fmt.Sprintf("tool loop: the client refused the call %d turns in a row (%s; %s); answered by magpie, sent nowhere", l.turns, l.refusal, l.called())
	}
	return fmt.Sprintf("tool loop: the same tool call got the same result %d turns in a row (%s); answered by magpie, sent nowhere", l.turns, l.called())
}

// notice is what the agent shows the user, as the turn's answer, in lang
// (conversationLang). It goes to the vendor with the conversation's next
// turn, so it names neither magpie nor a vendor's limits; the setting is
// named as the GUI in that language names it (Korean, which the GUI
// hasn't, as English does).
func (l toolLoop) notice(lang string) string {
	if _, ok := toolLoopNotices[lang]; !ok {
		lang = langEN
	}
	if l.refusal != "" {
		return fmt.Sprintf(toolRefusalNotices[lang], l.turns, l.refusal, l.called())
	}
	return fmt.Sprintf(toolLoopNotices[lang], l.turns, l.called())
}

var toolRefusalNotices = map[string]string{
	langEN:   "This turn was stopped before it reached the model. The client refused the same tool call %d times in a row: %s (%s). Ask the agent to use a tool the client supports.",
	langZH:   "这一轮在发给模型之前已被停止。客户端拒绝了同一个工具调用，连续 %d 次返回同一错误：%s（%s）。请让 Agent 改用客户端支持的工具。",
	langZHTW: "這一輪在送給模型之前已被停止。用戶端拒絕了同一個工具呼叫，連續 %d 次傳回相同的錯誤：%s（%s）。請讓 Agent 改用用戶端支援的工具。",
	langJA:   "このターンはモデルに送る前に止めました。クライアントが同じツール呼び出しを %d 回続けて拒否しました：%s（%s）。クライアントが対応するツールを使うようエージェントに伝えてください。",
	langKO:   "이 turn은 모델에 보내기 전에 중단했어요. 클라이언트가 같은 툴콜을 %d번 연속으로 거부했어요: %s (%s). 에이전트에게 클라이언트가 지원하는 툴을 사용해 달라고 해 주세요.",
	langDE:   "Dieser Zug wurde angehalten, bevor er das Modell erreichte. Der Client hat denselben Tool-Aufruf %d-mal hintereinander abgelehnt: %s (%s). Bitte den Agenten, ein vom Client unterstütztes Tool zu verwenden.",
}

// toolLoopNotices are the notice in each language, given the turns and
// the calls.
var toolLoopNotices = map[string]string{
	langEN:   "This turn was stopped before it reached the model: the agent ran the same tool call %d times in a row and got the same result every time (%s). The model is stuck repeating it, and each further turn would be one more request with no progress, so this turn was sent nowhere. Tell the agent how to go on and the conversation continues; Settings › Models › Replies › Stop looping replies turns this check off.",
	langZH:   "这一轮在发给模型之前已被停止：Agent 连续 %d 次调用了同一个工具，每次得到的结果都一样（%s）。模型陷入了重复，再继续每一轮都只是多一次请求而没有进展，所以这一轮没有发出。告诉 Agent 接下来怎么做，对话就会继续；在 设置 › 模型 › 回复 › 停止循环的回复 中可以关闭这项检查。",
	langZHTW: "這一輪在送給模型之前已被停止：Agent 連續 %d 次呼叫了同一個工具，每次得到的結果都一樣（%s）。模型陷入了重複，再繼續每一輪都只是多一次請求而沒有進展，所以這一輪沒有送出。告訴 Agent 接下來怎麼做，對話就會繼續；在 設定 › 模型 › 回覆 › 停止循環的回覆 中可以關閉這項檢查。",
	langJA:   "このターンはモデルに送る前に止めました：エージェントが同じツール呼び出しを %d 回続けて実行し、毎回同じ結果を受け取りました（%s）。モデルが同じことを繰り返しており、続けても進展のないリクエストが増えるだけなので、このターンはどこにも送っていません。次にどうするかをエージェントに伝えれば会話は続きます。設定 › モデル › 応答 › ループする応答を止める でこのチェックをオフにできます。",
	langKO:   "이 turn은 모델에 보내기 전에 중단했어요. 에이전트가 같은 툴콜을 %d번 연속으로 실행했고 매번 같은 결과를 받았어요(%s). 모델이 같은 동작을 반복하고 있어서, 계속하면 turn마다 진전 없는 request만 하나씩 늘어나요. 그래서 이 turn은 어디에도 보내지 않았어요. 에이전트에게 어떻게 진행할지 알려 주면 대화가 이어져요. 설정 › 모델 › 답변 › 반복되는 답변 중단에서 이 검사를 끌 수 있어요.",
	langDE:   "Dieser Zug wurde angehalten, bevor er das Modell erreichte: Der Agent hat denselben Tool-Aufruf %d-mal hintereinander ausgeführt und jedes Mal dasselbe Ergebnis erhalten (%s). Das Modell wiederholt sich, und jeder weitere Zug wäre eine weitere Anfrage ohne Fortschritt, daher wurde dieser Zug nirgendwohin gesendet. Sag dem Agenten, wie es weitergeht, und das Gespräch läuft weiter; Einstellungen › Modelle › Antworten › Schleifende Antworten beenden schaltet diese Prüfung aus.",
}

// toolLoopNudge is the line the model is told on its newest tool result,
// given the turns. It goes to the vendor as part of the result, so it
// names neither magpie nor a vendor's limits, and says only what the
// conversation itself shows; English, as a tool's own words often are.
const toolLoopNudge = "[This tool call has now been made %d times in a row with the same arguments and returned the same result each time. Making it again will not change the result: take a different approach, or stop and tell the user what is in the way.]"

// nudged is body with note added to the newest tool result of its
// conversation, where from's API keeps a result's text: after a string's
// text, as a text part at the end of a list of parts, or as the whole of
// a result with none. Only that result is written again; the rest of
// body is as it came. False when no result there takes text (a computer
// call's screenshot, a body not as parse read it).
func nudged(from provider.Protocol, body []byte, note string) ([]byte, bool) {
	list := getIn(body, conversationKey[from])
	if !list.IsArray() {
		return body, false
	}
	var items []gjson.Result
	list.ForEach(func(_, v gjson.Result) bool {
		items = append(items, v)
		return true
	})
	// at, the object the result's text is in, and edit, which adds the
	// note to it
	var at gjson.Result
	var edit func(map[string]json.RawMessage) bool
	textPart := map[provider.Protocol]string{provider.Responses: "input_text", provider.Chat: "text", provider.Anthropic: "text"}[from]
	addTo := func(key string) func(map[string]json.RawMessage) bool {
		return func(o map[string]json.RawMessage) bool {
			v, ok := withNote(o[key], note, textPart)
			if ok {
				o[key] = v
			}
			return ok
		}
	}
	switch from {
	case provider.Responses:
		for i := len(items) - 1; i >= 0 && !at.Exists(); i-- {
			switch items[i].Get("type").String() {
			case "function_call_output", "custom_tool_call_output":
				at, edit = items[i], addTo("output")
			}
		}
	case provider.Chat:
		for i := len(items) - 1; i >= 0 && !at.Exists(); i-- {
			if items[i].Get("role").String() == "tool" {
				at, edit = items[i], addTo("content")
			}
		}
	case provider.Anthropic:
		for i := len(items) - 1; i >= 0; i-- {
			if role := items[i].Get("role").String(); role == "system" || role == "developer" {
				continue // the scan already counted these notes with the result
			}
			items[i].Get("content").ForEach(func(_, b gjson.Result) bool {
				if b.Get("type").String() == "tool_result" {
					at, edit = b, addTo("content")
				}
				return true
			})
			break
		}
	case provider.Gemini:
		if len(items) > 0 {
			items[len(items)-1].Get("parts").ForEach(func(_, p gjson.Result) bool {
				for _, k := range []string{"functionResponse", "function_response"} {
					if r := p.Get(k); r.IsObject() {
						at = r
						edit = func(o map[string]json.RawMessage) bool {
							var res map[string]json.RawMessage
							if json.Unmarshal(o["response"], &res) != nil || res == nil {
								return false
							}
							key := "output"
							if _, ok := res[key]; !ok {
								key = "note"
							}
							v, ok := withNote(res[key], note, "")
							if !ok {
								return false
							}
							res[key] = v
							o["response"] = rawJSON(res)
							return o["response"] != nil
						}
					}
				}
				return true
			})
		}
	}
	if !at.IsObject() || at.Index <= 0 || at.Index+len(at.Raw) > len(body) || string(body[at.Index:at.Index+len(at.Raw)]) != at.Raw {
		return body, false
	}
	var o map[string]json.RawMessage
	if json.Unmarshal([]byte(at.Raw), &o) != nil || !edit(o) {
		return body, false
	}
	raw := rawJSON(o)
	if raw == nil {
		return body, false
	}
	out := make([]byte, 0, len(body)+len(raw)-len(at.Raw))
	out = append(out, body[:at.Index]...)
	out = append(out, raw...)
	return append(out, body[at.Index+len(at.Raw):]...), true
}

// withNote is a result's text v with note after it: a string's two lines
// on, a list's new part of type part (none: no list is taken), or the
// note alone for no text.
func withNote(v json.RawMessage, note, part string) (json.RawMessage, bool) {
	t := bytes.TrimSpace(v)
	switch {
	case len(t) == 0 || string(t) == "null":
		return rawJSON(note), true
	case t[0] == '"':
		var s string
		if json.Unmarshal(t, &s) != nil {
			return nil, false
		}
		if s != "" {
			s += "\n\n"
		}
		return rawJSON(s + note), true
	case t[0] == '[' && part != "":
		var parts []json.RawMessage
		if json.Unmarshal(t, &parts) != nil {
			return nil, false
		}
		return rawJSON(append(parts, rawJSON(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{part, note}))), true
	}
	return nil, false
}

// writeLocalText answers req with text in from's API, as a whole reply or
// a stream as it asked: a finished assistant turn with no call in it.
func writeLocalText(w http.ResponseWriter, from provider.Protocol, req *Request, text string) {
	events := make(chan Event, 4)
	events <- Event{Kind: KStart, MsgID: fmt.Sprintf("msg_magpie_%d", time.Now().UnixNano()), Model: req.Model}
	events <- Event{Kind: KText, Text: text}
	events <- Event{Kind: KStop, Stop: "stop"}
	close(events)
	relayStatus(w, from, "magpie", req, events, &Usage{}, func() {})
}
