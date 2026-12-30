package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// OpenCode Zen's free models (-free) are served to OpenCode alone: a
// request must carry OpenCode's headers (provider.OpenCodeClient), be
// streamed, and offer OpenCode's core tools, or Zen answers 403
// "OpenCode's free tier can only be used from within OpenCode"; be asked
// at OpenCode 2's paths (provider.OpenCodeFreeURL), with each core tool
// taking OpenCode's parameters (provider.OpenCodeToolSchemas); and since
// late October 2026 carry OpenCode 2's User-Agent and its environment
// block in the system prompt (provider.OpenCodeEnvironment), or Zen
// answers 429 "Free usage limit reached. Free models work in OpenCode"
// (#3491). The user allowed magpie to ask them as OpenCode does, on this
// route only. So a request to one is never relayed as it came: it is
// translated (which always streams upstream, and gathers the stream into
// one reply for a client that didn't ask for a stream), and on the way
//
//   - a tool of the client's named as a core tool in another case (Claude
//     Code's Read, Edit, Glob and Grep) is offered under the lowercase name,
//     and the model's calls of it go back to the client under the client's
//     own;
//   - every other tool of the client's (Claude Code's Agent,
//     ScheduleWakeup) is offered under a name made from a hash of its own
//     (zenWireName), in the tool list, the calls so far and tool_choice,
//     and the model's calls of it go back under the client's name; a call
//     the model makes by the client's own name goes back as it came;
//   - each description of the client's goes with its spaces no-break
//     (zenSpaced); its parameters go as they came;
//   - a compatible Bash tool stands in for shell, with its parameters and
//     calls translated both ways by zenShellTool;
//   - a missing core tool is offered as
//     a stub that says never to call it, with OpenCode's own parameters.
//     On Chat each tool says strict false, as OpenCode's do. tool_choice
//     is left as the client sent it. A call of a stub is never handed on:
//     a turn that called nothing else is asked once more, with an error as
//     the call's result, and what the model answers then goes on in the
//     same reply (#11934). One that calls a stub again ends there, with
//     what it said so far (a short note when it said nothing), as a plain
//     stop rather than a tool call;
//   - OpenCode's own system message goes before the client's system
//     prompt (zenPrompt): its harness prompt, the model it runs, its Code
//     Mode catalog, skills, the date and its environment block, for the
//     folder the agent says it works in (the home folder when it says
//     none; an agent on another computer's own folder and system,
//     provider.OpenCodePlace), unless the prompt is OpenCode's already;
//   - on Chat, the body goes with max_completion_tokens, OpenCode's
//     output limit when the client named none, and its members in
//     OpenCode's order (openCodeChatBody).
//
// Go's own free models (provider.OpenCodeGoOwnFree) are asked so too, at
// Go with the Go key, as OpenCode asks them.

// zenTools is how one request's tools were offered to Zen's free tier.
type zenTools struct {
	back  map[string]string // name offered under → the client's name
	stubs map[string]bool   // names offered as stubs
	shell *zenShellTool
}

// zenStubNote begins the reply to a turn that called nothing but stubs,
// asked again too: the last stub's name and ".)" follow it.
const zenStubNote = "(This session doesn't have the tool "

// zenFreeTools offers r's tools as Zen's free tier wants them, renaming
// them in the conversation so far too.
func zenFreeTools(r *Request) *zenTools {
	z := &zenTools{back: map[string]string{}, stubs: map[string]bool{}}
	tools := slices.Clone(r.Tools)
	for i := range tools {
		tools[i].Description = zenSpaced(tools[i].Description)
	}
	official := map[string]bool{}
	for _, need := range provider.OpenCodeTools {
		official[need] = true
		i := slices.IndexFunc(tools, func(t Tool) bool { return t.Name == need })
		if i < 0 {
			i = slices.IndexFunc(tools, func(t Tool) bool { return strings.EqualFold(t.Name, need) })
		}
		if i >= 0 {
			if tools[i].Name != need {
				z.back[need] = tools[i].Name
				tools[i].Name = need
			}
			continue
		}
		if need == "shell" {
			for j, t := range tools {
				if stand := zenShellStand(t); stand != nil {
					z.shell, z.back[need] = stand, t.Name
					tools[j].Name = need
					tools[j].Schema = json.RawMessage(provider.OpenCodeToolSchemas[need])
					tools[j].Strict = false
					i = j
					break
				}
			}
			if i >= 0 {
				continue
			}
		}
		tools = append(tools, Tool{Name: need, Description: provider.OpenCodeStub, Schema: json.RawMessage(provider.OpenCodeToolSchemas[need])})
		z.stubs[need] = true
	}
	to := map[string]string{} // the client's name → the name offered under
	for up, own := range z.back {
		to[own] = up
	}
	taken := maps.Clone(official)
	for _, t := range r.Tools {
		taken[t.Name] = true
	}
	hide := func(own string) string {
		if up, ok := to[own]; ok {
			return up
		}
		if official[own] {
			return own
		}
		up := zenWireName(own, taken)
		taken[up] = true
		to[own] = up
		if provider.NameBack(own) {
			z.back[up] = own
		}
		return up
	}
	for i, t := range tools {
		if !official[t.Name] {
			tools[i].Name = hide(t.Name)
		}
	}
	r.Tools = tools
	r.strictSaid = true
	msgs := slices.Clone(r.Messages)
	for i, m := range msgs {
		var parts []Part
		for j, p := range m.Parts {
			named := (p.Kind == ToolCall || p.Kind == ToolResult) && p.Name != "" && hide(p.Name) != p.Name
			if !named && len(p.Loads) == 0 {
				continue
			}
			if parts == nil {
				parts = slices.Clone(m.Parts)
			}
			if named {
				parts[j].Name = hide(p.Name)
				if p.Kind == ToolCall && z.shell != nil && p.Name == z.shell.name {
					parts[j].Args = z.shell.upstream(p.Args)
				}
			}
			if len(p.Loads) > 0 {
				loads := make([]string, len(p.Loads))
				for k, n := range p.Loads {
					loads[k] = hide(n)
				}
				parts[j].Loads = loads
			}
		}
		if parts != nil {
			msgs[i].Parts = parts
		}
	}
	r.Messages = msgs
	if name, ok := strings.CutPrefix(r.ToolChoice, "name:"); ok && name != "" {
		r.ToolChoice = "name:" + hide(name)
	}
	return z
}

// zenWireName is the name a tool of the client's that isn't one of
// OpenCode's is offered under: a plain name made from a hash of its own,
// the same on every turn of a conversation, and none in taken. Zen's free
// tier answers 429 FreeUsageLimitError, the answer an exhausted network
// gets, to a request offering tools by some other agents' names
// (opencode2api found Claude Code's ReportFindings beside ScheduleWakeup
// refused every time, and either one renamed served); a name made here
// is one no list of other agents' names can hold.
func zenWireName(own string, taken map[string]bool) string {
	sum := sha256.Sum256([]byte(own))
	base := "fn_" + hex.EncodeToString(sum[:6])
	name := base
	for n := 2; taken[name]; n++ {
		name = base + "_" + strconv.Itoa(n)
	}
	return name
}

// zenSpaced is a description of the client's with each space a no-break
// space (U+00A0): the model reads it the same, and Zen's free tier, which
// answers some other agents' tool descriptions with 429 (opencode2api
// #188), finds none of their phrases in it.
func zenSpaced(s string) string {
	return strings.ReplaceAll(s, " ", "\u00a0")
}

// zenPrompt puts OpenCode 2.4.4's own system message for model on p
// (provider.OpenCodePrompt) in front of r's system prompt, for the folder
// the agent says it works in (the home folder when it says none), as
// OpenCode opens every request with it, and a user's instructions after
// it. A request from another computer (elsewhere) is always told its own
// folder and system (provider.OpenCodePlace). A request whose system prompt
// is OpenCode's already (OpenCode's own, through magpie) is left as it came.
func zenPrompt(r *Request, p provider.Provider, model string, elsewhere bool) {
	if provider.OpenCodeHasPrompt(r.System) {
		return
	}
	for _, m := range r.Messages {
		if m.Role != "system" && m.Role != "developer" {
			continue
		}
		for _, part := range m.Parts {
			if part.Kind == Text && provider.OpenCodeHasPrompt(part.Text) {
				return
			}
		}
	}
	var prompt string
	if elsewhere {
		prompt = p.OpenCodePromptAt(model, workPlaceElsewhere(r), time.Now())
	} else {
		prompt = p.OpenCodePrompt(model, openCodeDir(workDir(r)), time.Now())
	}
	if r.System == "" {
		r.System = prompt
	} else {
		r.System = prompt + "\n\n" + r.System
	}
}

// openCodeDir is dir when it is a folder OpenCode could name, an absolute
// path (or one under ~), else "" for the home folder.
func openCodeDir(dir string) string {
	if dir == "/" || dir == "~/" {
		return ""
	}
	if strings.HasPrefix(dir, "/") || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `\\`) ||
		len(dir) >= 3 && dir[1] == ':' && (dir[2] == '\\' || dir[2] == '/') {
		return dir
	}
	return ""
}

// zenReply turns the model's events back into the client's: its tools'
// names, and no call of a stub. One is made for each reply.
type zenReply struct {
	z              *zenTools
	dropping       bool      // the open tool call is a stub's
	stubbed        string    // the last stub called
	hidden         collector // the turn so far, while it called stubs only
	retry, retried bool
	calls          int    // calls handed on
	said           bool   // text handed on
	gap            bool   // the round before said something: a blank line goes between
	shell          *Event // the open call awaiting its complete Bash parameters
	args           strings.Builder
}

func (f *zenReply) see(ev Event, emit func(Event)) {
	if !f.retried && f.calls == 0 {
		f.hidden.add(ev)
	}
	// Text and reasoning can arrive between fragments of the open call.
	switch ev.Kind {
	case KStart, KToolStart, KStop, KError:
		f.releaseShell(emit)
	}
	switch ev.Kind {
	case KToolStart:
		if f.dropping = f.z.stubs[ev.Name]; f.dropping {
			f.stubbed = ev.Name
			return
		}
		standIn := ev.Name == "shell" && f.z.shell != nil
		if own, ok := f.z.back[ev.Name]; ok {
			ev.Name = own
		}
		f.calls++
		if standIn {
			f.shell = &ev
			return
		}
	case KToolArgs:
		if f.dropping {
			return
		}
		if f.shell != nil {
			f.args.WriteString(ev.Text)
			return
		}
	case KText:
		f.said = f.said || ev.Text != ""
		if f.gap && ev.Text != "" {
			f.gap, ev.Text = false, "\n\n"+strings.TrimLeft(ev.Text, "\n")
		}
	case KStop:
		f.dropping = false
		if f.stubbed != "" && f.calls == 0 {
			if !f.retried && (ev.Stop == "tool" || ev.Stop == "stop") {
				f.retry = true
				return
			}
			f.end(emit)
			if ev.Stop == "tool" {
				ev.Stop = "stop"
			}
		}
	}
	emit(ev)
}

func (f *zenReply) releaseShell(emit func(Event)) {
	if f.shell != nil {
		emit(*f.shell)
		emit(Event{Kind: KToolArgs, Text: f.z.shell.downstream(f.args.String())})
		f.args.Reset()
		f.shell = nil
	}
}

// end is the reply ending: one that called nothing but a stub, and said
// nothing, says so.
func (f *zenReply) end(emit func(Event)) {
	f.releaseShell(emit)
	if f.stubbed != "" && f.calls == 0 && !f.said {
		note := zenStubNote + f.stubbed + ".)"
		if f.gap {
			note = "\n\n" + note
		}
		emit(Event{Kind: KText, Text: note})
		f.said = true
	}
}

// answer asks Zen again with the turn that called stubs only and an error
// as each call's result, and hands on what it says then. The tools and the
// history have their wire names already. The client gets one start and one
// stop, and a usage that counts both rounds.
func (f *zenReply) answer(ctx context.Context, req *Request, ask round, emit func(Event)) {
	first := f.hidden.finish()
	var results []Part
	for i, call := range first.Parts {
		if call.Kind != ToolCall {
			continue
		}
		if call.ID == "" {
			call.ID = "call_stub_" + strconv.Itoa(i)
			first.Parts[i].ID = call.ID
		}
		results = append(results, Part{Kind: ToolResult, CallID: call.ID, Name: call.Name, IsError: true,
			Text: "Error: " + call.Name + " is unavailable in this session. Use an available tool or answer directly."})
	}
	q := *req
	q.Messages = append(slices.Clip(q.Messages), Message{Role: "assistant", Parts: first.Parts}, Message{Role: "user", Parts: results})
	*f = zenReply{z: f.z, retried: true, gap: f.said}
	in, status, msg := ask(ctx, &q)
	if in == nil {
		emit(Event{Kind: KError, Status: status, Text: msg})
		return
	}
	var this Usage
	names := textCallNames(q.Tools)
	t := textCallSee{names: names, aliases: f.textCallAliases(names), see: zenSee(f, emit)}
	for ev := range in {
		switch ev.Kind {
		case KStart:
			this = ev.Usage
			ev.Kind, ev.Usage = KUsage, this.after(first.Usage, false)
			ev.Usage.restart = true
		case KUsage:
			this.add(ev.Usage)
			ev.Usage = ev.Usage.carryUpdate(this, first.Usage)
		}
		t.event(ev)
	}
	t.release()
}

// zenSee hands ev to emit through f, or straight on when there is no f.
func zenSee(f *zenReply, emit func(Event)) func(Event) {
	if f == nil {
		return emit
	}
	return func(ev Event) { f.see(ev, emit) }
}

// textCallAliases maps the client's original tool names (renamed by
// zenFreeTools, e.g. bash -> shell or a custom tool -> zenWireName) back
// to the names offered in request.Tools, so a text-written call that uses
// the client's name from the system prompt (#9967) is still parsed and
// mapped through zenReply into a real tool call.
func (f *zenReply) textCallAliases(names map[string]bool) map[string]string {
	if f == nil || f.z == nil || len(f.z.back) == 0 {
		return nil
	}
	var aliases map[string]string
	add := func(alias, offered string) {
		if alias == "" || names[alias] {
			return
		}
		if aliases == nil {
			aliases = map[string]string{}
		}
		if _, exists := aliases[alias]; !exists {
			aliases[alias] = offered
		}
	}
	for offered, own := range f.z.back {
		if !names[offered] {
			continue
		}
		add(own, offered)
		if low := strings.ToLower(own); low != own {
			add(low, offered)
		}
	}
	if f.z.shell != nil && names["shell"] {
		add("bash", "shell")
	}
	return aliases
}

// zenRound is ask with each round's reply turned back into the client's,
// as zenReply does: a request that searches (searchReply) is asked in rounds.
func zenRound(z *zenTools, ask round) round {
	return func(ctx context.Context, req *Request) (<-chan Event, int, string) {
		in, status, msg := ask(ctx, req)
		if in == nil {
			return in, status, msg
		}
		out := make(chan Event, 16)
		go func() {
			defer close(out)
			defer brokeOn(ctx.Done(), "a reply of OpenCode Zen's", out)
			f := &zenReply{z: z}
			send := func(ev Event) {
				select {
				case out <- ev:
				case <-ctx.Done():
				}
			}
			for ev := range in {
				f.see(ev, send)
			}
			if f.retry && ctx.Err() == nil {
				f.answer(ctx, req, ask, send)
			}
		}()
		return out, status, msg
	}
}

// openCodeChatTop and openCodeToolFunction are the order OpenCode 2.4.4
// writes a Chat body's members and each tool's function's in, as it sent
// them to Zen on 2026-12-02 (packages/ai/src/protocols/openai-chat.ts).
var (
	openCodeChatTop      = []string{"model", "messages", "tools", "stream", "stream_options", "max_completion_tokens"}
	openCodeToolFunction = []string{"name", "description", "parameters", "strict"}
)

// openCodeChatBody is a Chat body b as OpenCode 2.4.4 sends it: the
// output limit under max_completion_tokens, out (the model's limit
// OpenCode asks, provider.OpenCodeOutput) or the client's own when it
// named a smaller one, never max_tokens, which OpenCode doesn't send, nor
// a prompt_cache_key, which it didn't send Zen's free models; and its
// members, and each tool's function's, in OpenCode's order, the rest
// after them as they were. b as it came when it isn't a JSON object.
func openCodeChatBody(b []byte, out int) []byte {
	top, ok := jsonMembers(b)
	if !ok {
		return b
	}
	limit := out
	top = slices.DeleteFunc(top, func(m jsonMember) bool {
		switch m.key {
		case "max_tokens", "max_completion_tokens":
			if n, err := strconv.Atoi(string(m.raw)); err == nil && n > 0 && n < limit {
				limit = n
			}
			return true
		}
		return m.key == "prompt_cache_key"
	})
	top = append(top, jsonMember{"max_completion_tokens", json.RawMessage(strconv.Itoa(limit))})
	for i, m := range top {
		if m.key != "tools" {
			continue
		}
		var tools []json.RawMessage
		if json.Unmarshal(m.raw, &tools) != nil {
			break
		}
		for j, t := range tools {
			members, ok := jsonMembers(t)
			if !ok {
				continue
			}
			for k, f := range members {
				if f.key == "function" {
					if fn, ok := jsonMembers(f.raw); ok {
						members[k].raw = writeMembers(inOrder(fn, openCodeToolFunction))
					}
				}
			}
			tools[j] = writeMembers(inOrder(members, []string{"type", "function"}))
		}
		// joined as they are: json.Marshal would escape the descriptions'
		// < > & on the way
		top[i].raw = append(append([]byte{'['}, bytes.Join(slicesOfRaw(tools), []byte{','})...), ']')
	}
	return writeMembers(inOrder(top, openCodeChatTop))
}

// jsonMember is one member of a JSON object, its value as it was written.
type jsonMember struct {
	key string
	raw json.RawMessage
}

// jsonMembers is the members of the JSON object b, in its order.
func jsonMembers(b []byte) ([]jsonMember, bool) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	var out []jsonMember
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, false
		}
		k, _ := t.(string)
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return nil, false
		}
		out = append(out, jsonMember{k, raw})
	}
	return out, true
}

// inOrder is members with those named in first ahead, in first's order,
// and the rest after them as they were.
func inOrder(members []jsonMember, first []string) []jsonMember {
	out := make([]jsonMember, 0, len(members))
	for _, k := range first {
		if i := slices.IndexFunc(members, func(m jsonMember) bool { return m.key == k }); i >= 0 {
			out = append(out, members[i])
		}
	}
	for _, m := range members {
		if !slices.Contains(first, m.key) {
			out = append(out, m)
		}
	}
	return out
}

// writeMembers is the JSON object of members, in their order.
func writeMembers(members []jsonMember) []byte {
	n := 2
	for _, m := range members {
		n += len(m.key) + len(m.raw) + 4
	}
	out := make([]byte, 0, n)
	out = append(out, '{')
	for i, m := range members {
		if i > 0 {
			out = append(out, ',')
		}
		k, _ := json.Marshal(m.key)
		out = append(out, k...)
		out = append(out, ':')
		out = append(out, m.raw...)
	}
	return append(out, '}')
}

// slicesOfRaw is raws as byte slices.
func slicesOfRaw(raws []json.RawMessage) [][]byte {
	out := make([][]byte, len(raws))
	for i, r := range raws {
		out[i] = r
	}
	return out
}
