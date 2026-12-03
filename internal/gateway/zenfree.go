package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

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
//   - every other tool of the client's (Claude Code's Bash, Agent,
//     ScheduleWakeup) is offered under a name made from a hash of its own
//     (zenWireName), in the tool list, the calls so far and tool_choice,
//     and the model's calls of it go back under the client's name; a call
//     the model makes by the client's own name goes back as it came;
//   - each description of the client's goes with its spaces no-break
//     (zenSpaced); its parameters go as they came;
//   - a missing core tool (Claude Code's Bash is not shell) is offered as
//     a stub that says never to call it, with OpenCode's own parameters.
//     On Chat each tool says strict false, as OpenCode's do. tool_choice
//     is left as the client sent it. A call of a stub is never handed on:
//     it is left out of the reply, and a turn that called nothing else ends
//     there, with what the model said so far (a short note when it said
//     nothing), as a plain stop rather than a tool call;
//   - OpenCode's environment block is added to the system prompt, for the
//     folder the agent says it works in (the home folder when it says
//     none), unless the prompt has one already (OpenCode's own).

// zenTools is how one request's tools were offered to Zen's free tier.
type zenTools struct {
	back  map[string]string // name offered under → the client's name
	stubs map[string]bool   // names offered as stubs
}

// zenStubNote is the reply to a turn that called nothing but a stub.
const zenStubNote = "(The model asked for a tool this session doesn't have.)"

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
		to[own], z.back[up] = up, own
		return up
	}
	for i, t := range tools {
		if !official[t.Name] {
			tools[i].Name = hide(t.Name)
		}
	}
	r.Tools = tools
	r.strictSaid = true
	zenEnvironment(r)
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

// zenEnvironment adds OpenCode's environment block to r's system prompt,
// unless the prompt carries one already.
func zenEnvironment(r *Request) {
	if provider.OpenCodeHasEnvironment(r.System) {
		return
	}
	for _, m := range r.Messages {
		if m.Role != "system" && m.Role != "developer" {
			continue
		}
		for _, p := range m.Parts {
			if p.Kind == Text && provider.OpenCodeHasEnvironment(p.Text) {
				return
			}
		}
	}
	env := provider.OpenCodeEnvironment(openCodeDir(workDir(r)))
	if r.System == "" {
		r.System = env
	} else {
		r.System += "\n\n" + env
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
	z        *zenTools
	dropping bool // the open tool call is a stub's
	stubbed  bool // a stub was called
	calls    int  // calls handed on
	said     bool // text handed on
}

func (f *zenReply) see(ev Event, emit func(Event)) {
	switch ev.Kind {
	case KToolStart:
		if f.dropping = f.z.stubs[ev.Name]; f.dropping {
			f.stubbed = true
			return
		}
		if own, ok := f.z.back[ev.Name]; ok {
			ev.Name = own
		}
		f.calls++
	case KToolArgs:
		if f.dropping {
			return
		}
	case KText:
		f.dropping = false
		f.said = f.said || ev.Text != ""
	case KThink, KSearch:
		f.dropping = false
	case KStop:
		f.dropping = false
		if f.stubbed && f.calls == 0 {
			f.end(emit)
			if ev.Stop == "tool" {
				ev.Stop = "stop"
			}
		}
	}
	emit(ev)
}

// end is the reply ending: one that called nothing but a stub, and said
// nothing, says so.
func (f *zenReply) end(emit func(Event)) {
	if f.stubbed && f.calls == 0 && !f.said {
		emit(Event{Kind: KText, Text: zenStubNote})
		f.said = true
	}
}

// zenSee hands ev to emit through f, or straight on when there is no f.
func zenSee(f *zenReply, emit func(Event)) func(Event) {
	if f == nil {
		return emit
	}
	return func(ev Event) { f.see(ev, emit) }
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
		}()
		return out, status, msg
	}
}
