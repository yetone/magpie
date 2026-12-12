package gateway

import (
	"encoding/json"

	"github.com/tidwall/gjson"
)

// A Messages request magpie rebuilds for a Messages upstream, rather than
// relaying it (Claude Code's advisor run by magpie, advisedHere), went
// through the IR, which has no words for Claude Code's deferred tools nor
// for its system's blocks: a tool ToolSearch loaded was offered from the
// start (defer_loading gone), ToolSearch's tool_reference became a
// sentence, the DeferredToolPlaceholder and the tool_addition blocks were
// left out, and the system went as one block, Claude Code's billing line
// joined to its identity line. Every load changed the tools at the
// prompt's start, so the upstream's cache read none of the turn before and
// wrote the whole prompt again (#9906, kars on Discord). Read asSent
// (Request.asSent), the rebuild keeps them as the relayed request does;
// any other API is built as before.

// deferredNamed takes out of r, read asSent, the deferred-tool markup
// that names a tool r doesn't offer, a server tool the parse left out
// (Claude Code's advisor, when magpie doesn't run it): Messages turns a
// reference to a tool it hasn't been given away. A message's block goes;
// a tool_result's content goes as the words other APIs are told.
func deferredNamed(r *Request) {
	offered := make(map[string]bool, len(r.Tools)+2)
	for _, t := range r.Tools {
		offered[t.Name] = true
	}
	if r.Advisor != "" {
		offered[advisorTool] = true
	}
	if r.placeholder != nil {
		offered[placeholderTool] = true
	}
	for i := range r.Messages {
		parts := r.Messages[i].Parts
		var kept []Part // nil while every part stays
		for j, p := range parts {
			if p.SealedBy != sealDeferred {
				if kept != nil {
					kept = append(kept, p)
				}
				continue
			}
			drop := false
			switch p.Kind {
			case ServerBlock:
				n := deferredTool(p.Sealed)
				drop = n != "" && !offered[n]
			case ToolResult:
				for _, n := range resultRefNames(p.Sealed) {
					if !offered[n] {
						p.Sealed, p.SealedBy = nil, ""
						if kept == nil {
							kept = append(make([]Part, 0, len(parts)), parts[:j]...)
						}
						break
					}
				}
			}
			if drop && kept == nil {
				kept = append(make([]Part, 0, len(parts)), parts[:j]...)
			}
			if kept != nil && !drop {
				kept = append(kept, p)
			}
		}
		if kept != nil {
			r.Messages[i].Parts = kept
		}
	}
}

// deferredTool is the tool a tool_addition, tool_removal or tool_reference
// block names; "" for one that carries its own definition.
func deferredTool(raw json.RawMessage) string {
	b := gjson.ParseBytes(raw)
	if t := b.Get("tool"); t.Exists() {
		if t.Get("type").String() == "tool_definition" {
			return ""
		}
		return t.Get("name").String()
	}
	if n := b.Get("name").String(); n != "" {
		return n
	}
	return b.Get("tool_name").String()
}

// resultRefNames are the tools a tool_result's content names in its
// tool_reference blocks.
func resultRefNames(content json.RawMessage) []string {
	var names []string
	gjson.ParseBytes(content).ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").String() == "tool_reference" {
			names = append(names, b.Get("tool_name").String())
		}
		return true
	})
	return names
}

// resultAsSent is the content of a tool_result, read asSent, as the client
// sent it: ToolSearch's tool_reference blocks, while nothing magpie did
// changed what it says; nil otherwise.
func resultAsSent(r *Request, p Part) json.RawMessage {
	if !r.asSent || p.SealedBy != sealDeferred || len(p.Sealed) == 0 {
		return nil
	}
	if out, images, _ := toolOutput(p.Sealed); out != p.Text || len(images) != len(p.Images) {
		return nil
	}
	return p.Sealed
}

// systemAsSent is the system of r, read asSent, in the client's blocks,
// each mark where it put it: as it came, or without Claude Code's billing
// line where that was cut (dropsBillingLine). mark, magpie's own for a
// request that marks nothing, goes on its last block. nil when magpie
// wrote into the system (an answer's format, the advisor's cut), which
// goes as one block, as before.
func systemAsSent(r *Request, mark map[string]string) json.RawMessage {
	if !r.asSent || len(r.systemAsSent) == 0 || r.System == "" {
		return nil
	}
	sys := r.systemAsSent
	if r.System != r.systemSaid {
		if r.System != withoutBillingHeader(r.systemSaid) {
			return nil
		}
		out, changed := systemWithoutBilling(gjson.ParseBytes(sys))
		if !changed || out == nil {
			return nil
		}
		sys = out
	}
	if mark == nil {
		return sys
	}
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(sys, &blocks) != nil || len(blocks) == 0 {
		return nil
	}
	m, err := json.Marshal(mark)
	if err != nil {
		return nil
	}
	blocks[len(blocks)-1]["cache_control"] = m
	out, err := marshalPlain(blocks)
	if err != nil {
		return nil
	}
	return out
}

// ownSystemMark is the mark magpie puts on a system that goes in the
// client's blocks: its own for a request that marks nothing, none for one
// whose marks stand where the client put them.
func ownSystemMark(r *Request, systemMark map[string]string) map[string]string {
	if c := r.clientCache; c != nil && c.count > 0 {
		return nil
	}
	return systemMark
}

// toolAsSent is a tool the client sent whole (the placeholder), as a
// tools entry anthropicBody writes; nil when it can't be read.
func toolAsSent(raw json.RawMessage) map[string]any {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// deferredEntry says whether a tools entry anthropicBody writes is loaded
// later (defer_loading): it is no part of the prompt's start, and takes no
// cache mark.
func deferredEntry(t map[string]any) bool {
	switch v := t["defer_loading"].(type) {
	case bool:
		return v
	case json.RawMessage:
		return string(v) == "true"
	}
	return false
}

// withAdvisorTool gives q magpie's advisor tool: for a request read asSent,
// where Claude Code put its own and deferred as it was, so the tools at
// the prompt's start are what they are on a relayed turn; after the rest
// otherwise.
func withAdvisorTool(q *Request) {
	def := advisorToolDef()
	if !q.asSent || q.advisorAt < 0 || q.advisorAt > len(q.Tools) {
		q.Tools = append(q.Tools, def)
		return
	}
	def.Deferred = q.advisorDeferred
	q.Tools = append(q.Tools, Tool{})
	copy(q.Tools[q.advisorAt+1:], q.Tools[q.advisorAt:])
	q.Tools[q.advisorAt] = def
}
