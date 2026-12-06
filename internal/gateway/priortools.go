package gateway

// What the agent's latest tool calls did, for the classifier: a follow-up
// after a failed build (fix it, 还是不行) is judged with the failure it
// follows, and one after a clean run with that, where the user's words
// alone say neither. Switchyard (NVIDIA, Apache-2.0, at 435d3b9:
// crates/libsy/src/algorithms/llm_class.rs, window_start) shows its judge
// the conversation's latest messages and moves the window's start back
// so no tool result is shown without the call it answers; magpie tells
// its classifier the latest pairs alone, each call beside its result, a
// call with no result yet or a result whose call isn't in the request
// left out, and each pair cut short: the classifier answers with one
// number, and every rune it is sent is waited on (GroupDeciding).

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// priorToolsKept is how many of the latest call-and-result pairs the
	// classifier is told of: as many as the stuck signals look at
	// (stepWindow), the work the user's message follows
	priorToolsKept = stepWindow
	// priorCallCap and priorResultCap are how much of a call's command
	// (or its file, or its arguments) and of its result's text one pair
	// carries, in runes: three pairs at most 3×(80+240), under the
	// turn before's two texts (priorCap each)
	priorCallCap   = 80
	priorResultCap = 240
)

// priorTools is the latest priorToolsKept tool calls since the user's
// message before the one classified, each with what it gave back, one
// line each, oldest first, and how many: "" and 0 for none. From the same
// parsed, masked request the message is read from. A call whose result
// is the file or listing it read (retrievalCall) is said to have read it,
// not what it read: that is the file, not how the work went; one that
// failed says why (priorResult).
func priorTools(req *Request) (string, int) {
	if req == nil {
		return "", 0
	}
	at, _ := lastSaid(req, len(req.Messages))
	from := -1
	if at >= 0 {
		from, _ = lastSaid(req, at)
	}
	type pair struct{ call, result *Part }
	var pairs []pair
	calls := map[string]*Part{}
	for n := from + 1; n < len(req.Messages); n++ {
		m := req.Messages[n]
		for i := range m.Parts {
			p := &m.Parts[i]
			switch {
			case p.Kind == ToolCall && m.Role == "assistant" && p.ID != "":
				calls[p.ID] = p
			case p.Kind == ToolResult && p.CallID != "":
				// the call it answers, the latest of that id before it:
				// ids repeat over a long conversation
				if c := calls[p.CallID]; c != nil {
					pairs = append(pairs, pair{c, p})
					delete(calls, p.CallID)
				}
			}
		}
	}
	pairs = pairs[max(0, len(pairs)-priorToolsKept):]
	if len(pairs) == 0 {
		return "", 0
	}
	var b strings.Builder
	for i, x := range pairs {
		fmt.Fprintf(&b, "%d. %s → %s\n", i+1, priorCall(x.call), priorResult(x.call, x.result))
	}
	return strings.TrimSuffix(b.String(), "\n"), len(pairs)
}

// priorCall is a call as one short line: its tool's name and its command,
// the file it names, or its arguments.
func priorCall(c *Part) string {
	name := c.Name
	if name == "" {
		name = "tool"
	}
	args := stepArgs(c.Args)
	what, _ := commandOf(args).(string) // as written, not lowercased
	if what == "" {
		what = commandText(commandOf(args)) // argv words
	}
	if what == "" {
		for _, k := range []string{"file_path", "path", "filePath", "file", "pattern", "query", "url"} {
			if s, ok := args[k].(string); ok && s != "" {
				what = s
				break
			}
		}
	}
	if what == "" && len(args) > 0 {
		b, _ := json.Marshal(args)
		what = string(b)
	}
	what = oneLine(what)
	if what == "" {
		return name
	}
	return name + " " + oneLine(cutMiddle(what, priorCallCap*3/4, priorCallCap/4))
}

// priorResult is how a call went: failed, with its text's head and end,
// where magpie can tell it failed; else its text so cut, "no output", or
// "read" for a call that only read, whose text is the file it read. A
// failure it can't tell (a test run's FAIL lines in a chat API's result,
// which has no error flag) is the text, never said to be fine.
func priorResult(c *Part, r *Part) string {
	text := stepText(r.Text)
	sev, _ := classifyToolText(text)
	failed := r.IsError || sev > 0
	if name, cmd, ok := callNamed(c); ok && retrievalCall(name, cmd) {
		if !r.IsError && !shellFailed(text) {
			return "read"
		}
		failed = true
	}
	said := oneLine(text)
	if said != "" {
		said = oneLine(cutMiddle(said, priorResultCap*2/3, priorResultCap/3))
	}
	switch {
	case failed && said != "":
		return "failed: " + said
	case failed:
		return "failed"
	case said == "":
		return "no output"
	}
	return said
}
