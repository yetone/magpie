package gateway

import (
	"slices"
	"strings"
)

// A run has the client's tools under its MCP helper's names (bridgeName),
// and Claude Code's own are off. The client's prompt, skills and reminders
// say the bare ones ("use the Read tool"), and a model that goes by them
// calls Read. Claude Code answers that call itself: "No such tool
// available: Read. Read is disabled for this session, in subagents as well
// as here." The model takes it for a fact and ends its turn, and the client
// gets a 200 whose words give up, with no call to make (#958, #10713).
//
// Handed to the client as its call, the bare one had no waiter in the MCP
// helper: the run went on by itself past the error, and the call's result
// found no run to go on with (#3373). So the run is told the names instead:
// once the turn is over (bareCallsAsk), or beside the next result it is
// handed when it called a tool of the client's properly since
// (withBareNote).

// bareCalls holds back a reply's words after a message that called the
// client's tools by their bare names and none properly: they are the
// model's on tools it takes for gone.
type bareCalls struct {
	holding bool
	held    string
	mark    int     // of held, what the messages before this one wrote
	joined  growing // where held is joined
}

// push takes the next of the reply's words and says which go to the client
// now.
func (c *bareCalls) push(s string) string {
	if !c.holding {
		return s
	}
	c.held = c.joined.add(c.held, "", s)
	return ""
}

// begin starts a message of the reply. One begun again after an attempt cut
// short takes that attempt's words back.
func (c *bareCalls) begin(cut bool) {
	if cut {
		c.held = c.held[:c.mark]
	}
	c.mark = len(c.held)
}

// release ends the hold: the words held go to the client after all.
func (c *bareCalls) release() string {
	held := c.held
	*c = bareCalls{}
	return held
}

// noteBare keeps the client's tools a message called by their bare names,
// until the run is told what it has them as.
func (r *subscriptionRun) noteBare(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range names {
		if !slices.Contains(r.bareNames, n) {
			r.bareNames = append(r.bareNames, n)
		}
	}
}

// takeBare is the tools noteBare kept, and forgets them.
func (r *subscriptionRun) takeBare() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := r.bareNames
	r.bareNames = nil
	return names
}

// bareCallsAsk is what a run is told, once a reply, when its turn ended
// after calls of the client's tools by their bare names (readOutput). The
// words it ended on were held back, so a model with nothing left to call
// writes them again.
func bareCallsAsk(names []string) string {
	them := "that tool"
	if len(names) > 1 {
		them = "those tools"
	}
	return "No tool ran for your call of " + strings.Join(names, ", ") + ": this session has " + them +
		" under another name. " + bareNamesSaid(names) +
		" Make the call now by that name. If it is no longer needed, write your last message again: the user hasn't seen it."
}

// bareNamesSaid says the name the run has each tool under.
func bareNamesSaid(names []string) string {
	said := make([]string, len(names))
	for i, n := range names {
		said[i] = n + " is " + bridgeName(n) + " here."
	}
	return strings.Join(said, " ")
}

// withBareNote hands the run, at the end of the results it waits on, the
// names of the client's tools it called by their bare ones since. Told
// nothing, a run whose Bash was "disabled" went on with the tools it had
// called properly and reported Bash as blocked (evrenverse on #958).
func withBareNote(results []Part, names []string) []Part {
	if len(results) == 0 || len(names) == 0 {
		return results
	}
	out := slices.Clone(results)
	last := &out[len(out)-1]
	last.Text = strings.TrimRight(last.Text, "\n") + "\n\n[" + bareNamesSaid(names) + "]"
	return out
}

// loadedAs is a tool result's text for a run: a tool the client's
// ToolSearch loaded is said to be there under the name the run calls it by.
// Told "Tool ExitWorktree is loaded and can be called now.", the model
// called ExitWorktree (#958). The text is gone through once, however many
// tools it loads: a result can load as many as it has lines.
func loadedAs(p Part, offered map[string]bool) string {
	loads := map[string]bool{}
	for _, n := range p.Loads {
		if offered[n] {
			loads[n] = true
		}
	}
	if len(loads) == 0 {
		return p.Text
	}
	before, after, _ := strings.Cut(toolLoadedText("\x00"), "\x00")
	var out strings.Builder
	rest := p.Text
	for {
		said, more, ok := strings.Cut(rest, after)
		if !ok {
			break
		}
		if i := strings.LastIndex(said, before); i >= 0 && loads[said[i+len(before):]] {
			out.WriteString(said[:i])
			out.WriteString(toolLoadedText(bridgeName(said[i+len(before):])))
		} else {
			out.WriteString(said)
			out.WriteString(after)
		}
		rest = more
	}
	out.WriteString(rest)
	return out.String()
}

// withLoadedNames is results with the tools they load named as the run has
// them (loadedAs).
func withLoadedNames(results []Part, tools []Tool) []Part {
	if !slices.ContainsFunc(results, func(p Part) bool { return len(p.Loads) > 0 }) {
		return results
	}
	out, offered := slices.Clone(results), offeredTools(tools)
	for i := range out {
		out[i].Text = loadedAs(out[i], offered)
	}
	return out
}
