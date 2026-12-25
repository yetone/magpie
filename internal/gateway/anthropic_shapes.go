package gateway

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// Claude Code (2.1.288) asks Anthropic's API for what its newest models
// take and a relay may not know yet (Keenc on Discord: CHCP and a Vertex
// relay answered 400 for each):
//
//   - thinking.display "updates" (and "highlights"), where a relay that
//     checks the field takes only "summarized" and "omitted": "thinking.
//     adaptive.display: Input should be 'summarized', 'omitted'";
//   - the effort of each turn, as output_config on a {role: "system"}
//     message inside messages: "messages.1.output_config: Extra inputs are
//     not permitted". OpenRouter's Anthropic endpoint takes it as a
//     configuration_update and refuses that on DeepSeek and GLM:
//     "Mid-conversation reasoning effort (configuration_update) is not
//     supported on z-ai/glm-5.3-flash-20260826" (#3696). That is the
//     model's refusal, not OpenRouter's: its Claudes are sent it still
//     (shapeFor).
//
// Claude Code mends either after the 400, once per conversation, sending
// the request again without it; every new conversation asks again, and a
// relay's refusal is an error in magpie's log each time. magpie mends it
// itself instead: the provider that refused is asked again at once without
// it, and is not sent it again while magpie runs. A provider that takes
// them (Anthropic's own API, a relay passing them on) is sent them as the
// agent wrote them.
//
// Command Code's Provider API turns away a {role: "system"} message inside
// messages at all, the empty one that only carries a turn's effort too:
// "Invalid input at messages.1.role" (#1407). Another relay takes a system
// message with text but not that empty one: "messages.1: system content must
// contain at least one block" (esc4u_official on X). A refusal that names a
// message by its index, in any words, where that message as sent
// (sentShapes) is a system one and no shape below explains it, marks system
// messages refused; one naming a user or assistant message marks nothing. A
// provider that refuses one is sent the text of those before the first
// reply (Claude Code's environment) at the end of the top-level system,
// those after it where they stood, and an empty one left out.
//
// Command Code's Anthropic endpoint refuses the top-level thinking field
// with "Invalid input at thinking", naming no part of it: a display other
// than summarized or omitted (Claude Code's "updates") goes first, and the
// whole field only when that was not it. A provider that refuses one is
// asked again without it, and sent it so from then on (shapeDisplayNew,
// shapeThinking).
//
// Copilot's Messages API turns away auto mode's `safeguards` (automode.go)
// on its Claude models: 400 "safeguards: Extra inputs are not permitted"
// (#1756, claude-opus-5.5). A provider that refuses it is sent none, and
// Claude Code, finding no safeguard_results, reviews its actions locally
// or, where Anthropic has turned its local classifier off, asks for
// approval (automode.go).
//
// Claude Code's deferred tools (ToolSearch, MCP tools that come and go)
// put blocks of their own in a message: {"type":"tool_addition","tool":
// {"type":"tool_reference","name":…}} (or a tool_definition) when a tool
// is loaded, a tool_removal when one goes, and a tool_reference. DeepSeek's
// Anthropic endpoint took a tool_addition naming a tool once (10-14), but
// takes one at no position now: "`tool_addition` blocks can only be in
// `system` messages", and a system message's with "unknown variant
// `tool_addition`, expected `text`" (#5404, checked against
// api.deepseek.com on 2026-11-05), so its blocks come out before the
// first ask (isDeepSeekAnthropic). A provider that refuses one is sent
// none of them from then on (withoutDeferredTools); Kimi, whose 400
// names nothing, is never sent them (forwardOnce, #2042). OpenCode's
// DeepSeek route also names nothing: 422 "Endpoint is unavailable.".
//
// ToolSearch's answer is a tool_result whose content is tool_reference
// blocks alone — or, in newer builds, the loaded tool's definition itself,
// which an endpoint that refuses the blocks refuses there too: DeepSeek's
// 422 "unknown variant `tool_definition`, expected `tool_reference`"
// (#5404). It goes as the reference, its definition on the request's tools
// list (withoutDeferredTools). OpenDesign's Anthropic endpoint can't read
// a references-only one: 422 "Failed
// to deserialize the JSON body into the target type: messages[4]: missing
// field `content`" (#2124), while it takes the same result with a text block
// beside the references. A provider that refuses one is sent each such
// result with a text block first, saying which tools are loaded, in the
// words a translated route tells a model (stringOrText); the references and
// the tool_use/tool_result pairing stay.
//
// An endpoint that reads only text and images in a tool_result refuses the
// references themselves: "DeepSeek V4.1 supports text and image content
// only; got 'tool_reference'" (emilochen on X, Claude Code to a DeepSeek
// V4.1 behind an Anthropic-compatible URL). A provider whose 400 names
// tool_reference, other than as what it expected, while the request holds
// one in a tool_result is sent each reference as the text a translated
// route tells a model (toolLoadedText), and the tools they named without
// defer_loading, so the model still sees what ToolSearch loaded
// (withRefsAsText). A translated route (Chat, Responses, Gemini) already
// carries them as that text (stringOrText).
//
// Command Code's Anthropic endpoint names no block at all: a tool_reference
// in a tool_result is 400 "Invalid input at messages.72.content" (#7833,
// kongk0ng, whose analysis this follows), with or without text beside it.
// A refusal of messages.N.content is read against message N of the body as
// sent (system messages moved to the top, deferred blocks left out): a
// tool_result there holding a reference marks the references refused, and
// a deferred block there (or a tool_definition in a tool_result, the newer
// ToolSearch answer) marks the deferred blocks refused. A message N with
// neither is over something else, and the 400 goes back as it came.
//
// An Anthropic endpoint that bridges to Gemini maps every system block,
// a {role: "system"} message's too, onto Gemini's systemInstruction, which
// holds text alone, and refuses any other block there in words that name
// no message: "GenAI systemInstruction can only represent text system
// blocks" (angin_Lv on X, two relays, Claude Code's advisor: a system
// message of its instructions and a tool_addition naming advisor). A
// refusal saying system blocks are text only, while a system message as
// sent holds a deferred block, marks the deferred blocks refused
// (withoutDeferredTools: a definition carried inline joins the tools, the
// system text stays where it was); one holding another block marks system
// messages refused, which go on top as their text alone (withSystemOnTop).
// Such a bridge may answer with a 500 as well as a 400, so a 500 in those
// words is read too (forward).

// The refusals, remembered in unfit under the provider's id as betas are.
const (
	shapeDisplayNew = "shape:thinking.display=new" // a display other than summarized or omitted
	shapeDisplay    = "shape:thinking.display"     // display at all
	shapeThinking   = "shape:thinking"             // the top-level field itself
	shapeTurnEffort = "shape:messages[].output_config"
	shapeTurnSystem = "shape:messages[].role=system"
	shapeSafeguards = "shape:safeguards"
	shapeDeferred   = "shape:messages[].content[].tool_addition"
	shapeRefsOnly   = "shape:tool_result.content=tool_reference"
	shapeRefs       = "shape:tool_result.content[].tool_reference"
)

var (
	displayValueRefused = lazyre.New(`thinking\.(?:adaptive|enabled)\.display:? Input should be`)
	displayRefused      = lazyre.New(`thinking\.(?:adaptive|enabled)\.display:? Extra inputs are not permitted`)
	// a refusal of the whole top-level field, naming none of it: Command
	// Code's "Invalid input at thinking", over an adaptive display it
	// doesn't know ("updates") or a field it takes in no shape
	thinkingRefused    = lazyre.New(`\bInvalid input at thinking(?:$|[^.\[\w])`)
	turnEffortRefused  = lazyre.New(`messages\.\d+\.output_config:? Extra inputs are not permitted|Mid-conversation reasoning effort \(configuration_update\) is not supported`)
	turnRoleRefused    = lazyre.New(`messages\.(\d+)\.role\b`)
	turnContentRefused = lazyre.New(`messages\.(\d+)\.content(?:$|[^.\[\w])`)
	safeguardsRefused  = lazyre.New(`\bsafeguards:? Extra inputs are not permitted`)
	deferredRefused    = lazyre.New("messages\\[\\d+\\]\\.content: unknown variant `(?:tool_addition|tool_removal|tool_definition|tool_reference)`")
	// the same two refused for one model, by a gateway that serves others
	// with them: OpenRouter's "Mid-conversation tool changes
	// (tool_addition/tool_removal system blocks) are not supported on
	// deepseek/deepseek-v4.1-flash-20261214. They are supported on Claude
	// Opus 4.8 and newer" (cxzlw on Discord)
	turnEffortModelRefused = lazyre.New(`Mid-conversation reasoning effort \(configuration_update\) is not supported on \S`)
	deferredModelRefused   = lazyre.New(`Mid-conversation tool changes \(tool_addition[^)]*\) are not supported on \S`)
	// Bailian's whole answer to a deferred-tool block, which names nothing
	// (#7776); Bailian itself is sent none (deferredOutUpFront), a relay
	// that passes on to it is asked again without them
	deferredBailianRefused = lazyre.New(`(?i)\bRequest body format invalid\b`)
	refsOnlyRefused        = lazyre.New("missing field `content`")
	// a refusal of tool_reference in words, not in a request echoed back
	// (no brace between); refsRefused leaves out one that names it as what
	// was expected (DeepSeek's "expected `tool_reference`" is about a
	// tool_definition)
	refsNamed    = lazyre.New(`(?i)\b(?:got|unknown|unsupported|not supported|invalid|unexpected|not allowed|not permitted|does ?n[o']t support|cannot|can't)\b[^\n{}]{0,40}\btool_reference\b|\btool_reference\b[^\n{}]{0,40}\b(?:not supported|unsupported|not allowed|not permitted|invalid)`)
	refsExpected = lazyre.New("(?i)expected [`'\"\\\\]*tool_reference\\b")
	// any refusal naming a message by its index: "messages.1: system content
	// must contain at least one block", "messages[1].content…"
	turnRefused = lazyre.New(`\bmessages(?:\.(\d+)|\[(\d+)\])`)
	// system blocks refused as other than text, naming no block: "GenAI
	// systemInstruction can only represent text system blocks"
	systemTextOnly = lazyre.New(`(?i)\b(?:can only|must|only)\b[^\n{}]{0,40}\btext\b[^\n{}]{0,20}\bsystem\b|\bsystem\b[^\n{}]{0,60}\b(?:can only|must|only)\b[^\n{}]{0,40}\btext\b`)
	// a bridge to Gemini cannot enforce Anthropic's tool_choice.disable_parallel_tool_use
	// ("GenAI functionCallingConfig cannot enforce Anthropic disable_parallel_tool_use",
	// #10879), or a relay rejects the field in schema validation
	disableParallelRefused = lazyre.New(`(?i)\b(?:cannot enforce|unsupported|not supported|unknown|invalid|unexpected|not allowed|not permitted|does ?n[o']t support|cannot|can't)\b[^\n{}]{0,60}\bdisable_parallel_tool_use\b|\bdisable_parallel_tool_use\b:?[^\n{}]{0,60}\b(?:extra inputs are not permitted|not supported|unsupported|not allowed|not permitted|invalid|cannot)`)
)

// shapeDisableParallel is the unfit key for a model whose Anthropic endpoint
// refuses tool_choice.disable_parallel_tool_use (#10879), scoped to the model
// so a mixed relay keeps the field for genuine Claude models.
func shapeDisableParallel(model string) string {
	if model == "" {
		return "shape:tool_choice.disable_parallel_tool_use"
	}
	return "shape:tool_choice.disable_parallel_tool_use\x00" + strings.ToLower(model)
}

// shapeFor is the unfit key of a shape one model of a provider refuses,
// the provider's others (OpenRouter's Claudes) being sent it as before.
func shapeFor(shape, model string) string {
	return shape + "\x00" + strings.ToLower(model)
}

// takesShape is whether p takes shape in a request for body's model: not
// refused for the whole provider, nor for that model. The body is read
// only once some model of p's refused it (shapeFor of none, marked too).
func (s *Server) takesShape(p provider.Provider, shape string, body []byte) bool {
	return s.fits(p.ID, shape, provider.Anthropic) && (s.fits(p.ID, shapeFor(shape, ""), provider.Anthropic) ||
		s.fits(p.ID, shapeFor(shape, modelOf(body)), provider.Anthropic))
}

// knownDisplay is a thinking.display every Anthropic endpoint has taken.
func knownDisplay(d string) bool { return d == "summarized" || d == "omitted" }

// refuseShapes notes what of body the provider turned away in errBody, a
// 400's; true when body has something to leave out on the next try.
func (s *Server) refuseShapes(p provider.Provider, errBody, body []byte) bool {
	fresh := false
	named := false // a refusal one of the shapes below explains
	mark := func(key string) {
		named = true
		if s.fits(p.ID, key, provider.Anthropic) {
			s.markUnfit(p.ID, key, provider.Anthropic)
			fresh = true
		}
	}
	// the display as forwardOnce sends it: a budget turned adaptive asks one
	if d := gjson.GetBytes(s.thinkingAsTaken(p, body), "thinking.display"); d.Exists() {
		if displayRefused.Match(errBody) {
			mark(shapeDisplay)
		} else if displayValueRefused.Match(errBody) && !knownDisplay(d.String()) {
			mark(shapeDisplayNew)
		}
	}
	// the top-level field itself, named in no more words (Command Code's
	// "Invalid input at thinking"): a display it doesn't know goes first,
	// the rest of the field only when that was not it. A provider with a
	// shape that explains the refusal (a display's own words, a turn's
	// effort) keeps it.
	if !named && thinkingRefused.Match(errBody) {
		sent := s.withoutRefusedShapes(p, s.thinkingAsTaken(p, body))
		if th := topGet(sent, "thinking"); th.Exists() {
			if d := th.Get("display"); d.Exists() && !knownDisplay(d.String()) && s.fits(p.ID, shapeDisplayNew, provider.Anthropic) {
				mark(shapeDisplayNew)
			} else {
				mark(shapeThinking)
			}
		}
	}
	if turnEffortModelRefused.Match(errBody) && hasTurnEffort(body) {
		mark(shapeFor(shapeTurnEffort, ""))
		mark(shapeFor(shapeTurnEffort, modelOf(body)))
	} else if turnEffortRefused.Match(errBody) && hasTurnEffort(body) {
		mark(shapeTurnEffort)
	}
	if safeguardsRefused.Match(errBody) && topGet(body, "safeguards").Exists() {
		mark(shapeSafeguards)
	}
	if disableParallelRefused.Match(errBody) && hasDisableParallel(body) {
		mark(shapeDisableParallel(modelOf(body)))
	}
	if (deferredModelRefused.Match(errBody) || deferredBailianRefused.Match(errBody)) && hasDeferredTools(body) {
		mark(shapeFor(shapeDeferred, ""))
		mark(shapeFor(shapeDeferred, modelOf(body)))
	} else if deferredRefused.Match(errBody) && hasDeferredTools(body) {
		mark(shapeDeferred)
	}
	if refsOnlyRefused.Match(errBody) && hasRefsOnlyResult(body) {
		mark(shapeRefsOnly)
	}
	if refsRefused(errBody) {
		// the references in a tool_result themselves; one a deferred
		// block's refusal names, while such blocks are still sent, is
		// that refusal's
		sent := s.sentShapes(p, body)
		if hasResultRefs(sent) && !(deferredRefused.Match(errBody) && hasDeferredTools(sent)) {
			mark(shapeRefs)
		}
	}
	// a role refused at a message that is a system one, counted in the
	// messages as they were sent; a refusal naming a user or assistant
	// message is over something else
	if m := turnRoleRefused.FindSubmatch(errBody); m != nil {
		if gjson.GetBytes(s.sentShapes(p, body), "messages."+string(m[1])+".role").String() == "system" {
			mark(shapeTurnSystem)
		}
	}
	// a message's content refused as a whole, naming no block (Command
	// Code, #7833): what of Claude Code's own blocks that message holds
	// as sent. One naming a block in it ("messages.2.content.0: unexpected
	// `tool_use_id`") is about that block.
	if m := turnContentRefused.FindSubmatch(errBody); m != nil {
		msg := gjson.GetBytes(s.sentShapes(p, body), "messages."+string(m[1]))
		if msgRefs(msg) {
			mark(shapeRefs)
		}
		if msgDeferred(msg) {
			mark(shapeDeferred)
		}
	}
	// a system block refused as other than text, in words naming no
	// message (a Gemini bridge's "GenAI systemInstruction can only
	// represent text system blocks"): what a system message as sent holds
	if systemTextOnly.Match(errBody) {
		deferred, other := systemBlocks(s.sentShapes(p, body))
		if deferred {
			mark(shapeDeferred)
		} else if other {
			mark(shapeTurnSystem)
		}
	}
	// any other refusal naming a message that is a system one as sent, in
	// whatever words ("messages.1: system content must contain at least one
	// block", esc4u_official on X, over the empty one that carries a turn's
	// effort): system messages go on top. One the shapes above explain
	// (messages.1.output_config refused, a deferred block in it) is theirs,
	// and one naming a user or assistant message is over something else.
	if !named {
		if m := turnRefused.FindSubmatch(errBody); m != nil {
			i := string(m[1]) + string(m[2])
			if gjson.GetBytes(s.sentShapes(p, body), "messages."+i+".role").String() == "system" {
				mark(shapeTurnSystem)
			}
		}
	}
	return fresh
}

// sentShapes is body as forwardOnce sends p it, as far as the shapes go:
// what p refused before left out, and the deferred blocks out up front
// where they always are, so a refusal's message index counts the
// messages p was sent.
func (s *Server) sentShapes(p provider.Provider, body []byte) []byte {
	sent := s.withoutRefusedShapes(p, body)
	if deferredOutUpFront(p, provider.Anthropic, sent) {
		sent = withoutDeferredTools(sent)
	}
	if declaresDeferred(p, provider.Anthropic) {
		sent = withToolsDeclared(sent)
	}
	return sent
}

// systemBlocks says what of other than text body's system messages hold:
// a deferred-tool block (deferred), or any other (other).
func systemBlocks(body []byte) (deferred, other bool) {
	if !bodyHas(body, `"system"`) {
		return false, false
	}
	getIn(body, "messages").ForEach(func(_, m gjson.Result) bool {
		if m.Get("role").String() != "system" {
			return true
		}
		m.Get("content").ForEach(func(_, b gjson.Result) bool {
			switch typ := b.Get("type").String(); {
			case deferredBlock(typ):
				deferred = true
			case typ != "text":
				other = true
			}
			return true
		})
		return true
	})
	return deferred, other
}

// msgRefs is a message with a tool_result holding a tool_reference.
func msgRefs(m gjson.Result) bool {
	found := false
	m.Get("content").ForEach(func(_, b gjson.Result) bool {
		found = b.Get("type").String() == "tool_result" && holdsRef(b.Get("content"))
		return !found
	})
	return found
}

// msgDeferred is a message with a deferred-tool block, or a tool_result
// holding a tool_definition (hasDeferredTools, for one message).
func msgDeferred(m gjson.Result) bool {
	found := false
	m.Get("content").ForEach(func(_, b gjson.Result) bool {
		found = deferredBlock(b.Get("type").String()) ||
			b.Get("type").String() == "tool_result" && strings.Contains(b.Get("content").Raw, `"tool_definition"`)
		return !found
	})
	return found
}

// withoutRefusedShapes is body as the provider takes it, leaving out what
// it has refused before.
func (s *Server) withoutRefusedShapes(p provider.Provider, body []byte) []byte {
	if !s.takesShape(p, shapeDeferred, body) {
		body = withoutDeferredTools(body)
	}
	if !s.fits(p.ID, shapeRefs, provider.Anthropic) {
		body = withRefsAsText(body)
	}
	if !s.fits(p.ID, shapeRefsOnly, provider.Anthropic) {
		body = withRefsSaid(body)
	}
	if !s.fits(p.ID, shapeTurnSystem, provider.Anthropic) {
		body = withSystemOnTop(body)
	}
	if !s.fits(p.ID, shapeSafeguards, provider.Anthropic) && topGet(body, "safeguards").Exists() {
		body = withoutFields(body, "safeguards")
	}
	if hasDisableParallel(body) && !s.fits(p.ID, shapeDisableParallel(modelOf(body)), provider.Anthropic) {
		body = withoutDisableParallel(body)
	}
	if !s.fits(p.ID, shapeThinking, provider.Anthropic) {
		body = withoutFields(body, "thinking")
	}
	if !bodyHas(body, `"display"`) && !bodyHas(body, `"output_config"`) {
		return body
	}
	if d := topGet(body, "thinking").Get("display"); d.Exists() {
		all := !s.fits(p.ID, shapeDisplay, provider.Anthropic)
		if all || !knownDisplay(d.String()) && !s.fits(p.ID, shapeDisplayNew, provider.Anthropic) {
			body = withDisplay(body, all)
		}
	}
	if !s.takesShape(p, shapeTurnEffort, body) {
		body = withoutTurnEffort(body)
	}
	return body
}

// withoutForeignDisplay is body without thinking.display when its model
// isn't a Claude. display says how Claude shows its thinking (summarized,
// omitted), and only Anthropic's models read it; pi-ai, DeepSeek Harness's
// client, asks display "summarized" with the budget of every model it
// takes to reason, and Alibaba Cloud's Anthropic endpoint (Bailian, its
// Coding Plan) turned the request away with a 400 for a Qwen model
// (StudyingPython on X). A model named as a Claude however a relay spells
// it (claudeVersionOf), or with "claude" anywhere in its name, keeps the
// display it was asked, and so does a body that names no model. The
// user's own fields for the provider go on after this, so a display they
// put there themselves is sent.
func withoutForeignDisplay(body []byte) []byte {
	if !bodyHas(body, `"display"`) || !topGet(body, "thinking").Get("display").Exists() {
		return body
	}
	if !foreignDisplay(modelOf(body)) {
		return body
	}
	return withDisplay(body, true)
}

// foreignDisplay says a body naming model m has its thinking.display
// taken out (withoutForeignDisplay): m names no Claude, however a relay
// spells it.
func foreignDisplay(m string) bool {
	_, _, claude := claudeVersionOf(m)
	return !claude && m != "" && !strings.Contains(strings.ToLower(m), "claude")
}

// withDisplay is body with thinking.display left out, or (not all) only a
// value beyond summarized and omitted: "highlights" as "summarized", the
// thinking still shown; "updates", or any other, left out, as Claude Code
// itself sends it again.
func withDisplay(body []byte, all bool) []byte {
	return rewriteTopMember(body, "thinking", func(raw []byte) ([]byte, bool) {
		return thinkingDisplayCut(raw, all)
	})
}

// thinkingDisplayCut is withDisplay's thinking for raw, the thinking
// object as it came; false when it stays as it is.
func thinkingDisplayCut(raw []byte, all bool) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var t map[string]any
	if dec.Decode(&t) != nil || t == nil {
		return nil, false
	}
	d, _ := t["display"].(string)
	switch {
	case all:
		delete(t, "display")
	case knownDisplay(d):
		return nil, false
	case d == "highlights":
		t["display"] = "summarized"
	default:
		delete(t, "display")
	}
	out, err := marshalPlain(t)
	return out, err == nil
}

// hasTurnEffort is a request with an output_config on one of its messages.
func hasTurnEffort(body []byte) bool {
	if !bodyHas(body, `"output_config"`) {
		return false
	}
	found := false
	getIn(body, "messages").ForEach(func(_, m gjson.Result) bool {
		found = m.Get("output_config").Exists()
		return !found
	})
	return found
}

// withoutTurnEffort is body without the per-turn effort on its messages, as
// Claude Code sends it once refused: a system message that carried nothing
// else goes with it. The request's own output_config, the effort of the
// turn now asked, stays.
func withoutTurnEffort(body []byte) []byte {
	if !hasTurnEffort(body) {
		return body
	}
	var v struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if decodeJSONView(body, &v) != nil {
		return body
	}
	out := make([]json.RawMessage, 0, len(v.Messages))
	for _, raw := range v.Messages {
		var m map[string]json.RawMessage
		if decodePart(raw, &m, shareRaw) != nil {
			out = append(out, raw)
			continue
		}
		if _, ok := m["output_config"]; !ok {
			out = append(out, raw)
			continue
		}
		delete(m, "output_config")
		if r := topGet(raw, "role").String(); r == "system" && emptyContent(topGet(raw, "content")) {
			continue
		}
		b, err := marshalPlain(m)
		if err != nil {
			return body
		}
		out = append(out, b)
	}
	return withFields(body, map[string]any{"messages": out})
}

// withTurnEffortAs is body with every effort its messages' output_config
// names (Claude Code's {role: "system"} message) set to level: a level
// magpie asks in place of the agent's, which a turn's own effort would
// otherwise win over, read after the request's (turnEffort) and by
// Anthropic for that turn (#7389). The rest of each message goes as sent.
func withTurnEffortAs(body []byte, level string) []byte {
	if level == "" || !hasTurnEffort(body) {
		return body
	}
	var v struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if decodeJSONView(body, &v) != nil {
		return body
	}
	want, _ := json.Marshal(level)
	changed := false
	for i, raw := range v.Messages {
		if e := topGet(raw, "output_config").Get("effort"); !e.Exists() || e.String() == level {
			continue
		}
		var m, oc map[string]json.RawMessage
		if decodePart(raw, &m, shareRaw) != nil || decodePart(m["output_config"], &oc, shareRaw) != nil || oc == nil {
			continue
		}
		oc["effort"] = want
		b, err := marshalPlain(oc)
		if err != nil {
			return body
		}
		m["output_config"] = b
		if b, err = marshalPlain(m); err != nil {
			return body
		}
		v.Messages[i], changed = b, true
	}
	if !changed {
		return body
	}
	return withFields(body, map[string]any{"messages": v.Messages})
}

// withSystemOnTop is body with no system message inside messages. The
// text of each before the conversation's first reply (Claude Code's
// environment) goes, in order, at the end of the top-level system; each
// after it stays where it stood, as text of the user turn it follows in
// <system-reminder> tags (a user message of its own when it follows none),
// as responseInstructions says it on a translated route. One with no text
// (a turn's effort alone) is left out. The other messages stay as they
// were sent.
//
// Claude Code adds a notice after every result and prompt ("<total_tokens>N
// tokens left</total_tokens>", its total-tokens countdown) and keeps it in
// later turns. Moved to the top, each turn's new one changed the system, so
// every turn wrote the whole conversation to the cache again (diufantu on
// Discord: 0.9% cached, 222,282 of 222,285 with the notices taken out).
func withSystemOnTop(body []byte) []byte {
	if !bodyHas(body, `"system"`) {
		return body
	}
	var v struct {
		System   json.RawMessage   `json:"system"`
		Messages []json.RawMessage `json:"messages"`
	}
	if decodeJSONView(body, &v) != nil {
		return body
	}
	var moved []any // text blocks for the top-level system
	out := make([]json.RawMessage, 0, len(v.Messages))
	replied, found := false, false
	plan := planMode{entry: -1} // each moved block is the block plan saw as such
	for _, raw := range v.Messages {
		role := topGet(raw, "role").String()
		if role == "assistant" {
			replied = true
		}
		if role != "system" {
			out = append(out, raw)
			continue
		}
		found = true
		var texts []json.RawMessage // the message's text blocks, as sent
		c := topGet(raw, "content")
		switch {
		case c.Type == gjson.String && c.String() != "":
			b, _ := marshalPlain(map[string]any{"type": "text", "text": c.String()})
			texts = append(texts, b)
		case c.IsArray():
			for _, b := range c.Array() {
				if b.Get("type").String() == "text" && b.Get("text").String() != "" {
					texts = append(texts, json.RawMessage(b.Raw))
				}
			}
		}
		for _, b := range texts {
			plan.see(gjson.GetBytes(b, "text").String(), replied)
		}
		if !replied {
			for _, b := range texts {
				moved = append(moved, b)
			}
			continue
		}
		if len(texts) > 0 {
			out = withReminders(out, texts)
		}
	}
	if !found {
		return body
	}
	if plan.left() {
		// the exit notice's words where the entry notice's were (planMode,
		// #10332); the block keeps its other fields
		var block map[string]json.RawMessage
		b := moved[plan.entry].(json.RawMessage)
		if decodePart(b, &block, shareRaw) == nil {
			t, err := marshalPlain(plan.said(plan.entry, gjson.GetBytes(b, "text").String()))
			if err == nil {
				block["text"] = t
				if said, err := marshalPlain(block); err == nil {
					moved[plan.entry] = json.RawMessage(said)
				}
			}
		}
	}
	fields := map[string]any{"messages": out}
	if len(moved) > 0 {
		var top []any
		var s string
		var blocks []json.RawMessage
		switch {
		case decodePart(v.System, &s, shareRaw) == nil:
			if s != "" {
				top = append(top, map[string]any{"type": "text", "text": s})
			}
		case decodePart(v.System, &blocks, shareRaw) == nil:
			for _, b := range blocks {
				top = append(top, b)
			}
		}
		fields["system"] = append(top, moved...)
	}
	return withFields(body, fields)
}

// withReminders is msgs with a system message's text blocks said at its
// end, each in <system-reminder> tags with its own cache mark: added to
// the user message msgs ends with, else as a user message of their own.
// Only that last message changes, and the next turn finds it the same,
// since what follows it then is the model's reply.
func withReminders(msgs []json.RawMessage, texts []json.RawMessage) []json.RawMessage {
	add := make([]any, 0, len(texts))
	for _, b := range texts {
		block := map[string]any{"type": "text", "text": "<system-reminder>\n" + gjson.GetBytes(b, "text").String() + "\n</system-reminder>"}
		if cc := gjson.GetBytes(b, "cache_control"); cc.Exists() {
			block["cache_control"] = json.RawMessage(cc.Raw)
		}
		add = append(add, block)
	}
	n := len(msgs)
	if n > 0 && topGet(msgs[n-1], "role").String() == "user" {
		var m map[string]json.RawMessage
		if json.Unmarshal(msgs[n-1], &m) == nil {
			var content []any
			c := gjson.ParseBytes(m["content"])
			switch {
			case c.Type == gjson.String:
				if c.String() != "" {
					content = append(content, map[string]any{"type": "text", "text": c.String()})
				}
			case c.IsArray():
				for _, b := range c.Array() {
					content = append(content, json.RawMessage(b.Raw))
				}
			}
			if b, err := marshalPlain(append(content, add...)); err == nil {
				m["content"] = b
				if joined, err := marshalPlain(m); err == nil {
					out := slices.Clone(msgs)
					out[n-1] = joined
					return out
				}
			}
		}
	}
	b, _ := marshalPlain(map[string]any{"role": "user", "content": add})
	return append(msgs, b)
}

// emptyContent is a message's content with nothing in it: missing, "", or
// [] (or text blocks with no text).
func emptyContent(c gjson.Result) bool {
	switch {
	case !c.Exists() || c.Type == gjson.Null:
		return true
	case c.Type == gjson.String:
		return c.String() == ""
	case c.IsArray():
		empty := true
		c.ForEach(func(_, b gjson.Result) bool {
			empty = b.Get("type").String() == "text" && b.Get("text").String() == ""
			return empty
		})
		return empty
	}
	return false
}

// deferredBlock is a message block of Claude Code's deferred tools.
func deferredBlock(typ string) bool {
	return typ == "tool_addition" || typ == "tool_removal" || typ == "tool_reference"
}

// hasDeferredTools is a request with a deferred-tool block in a message's
// content, or with a tool_definition in a tool_result's — the ToolSearch
// answer of newer Claude Code builds, which an endpoint that refuses the
// blocks refuses there too (#5404). A tool_reference inside a tool_result
// (ToolSearch's older answer) is not one.
func hasDeferredTools(body []byte) bool {
	if !bodyHas(body, `"tool_addition"`) && !bodyHas(body, `"tool_removal"`) && !bodyHas(body, `"tool_reference"`) && !bodyHas(body, `"tool_definition"`) {
		return false
	}
	found := false
	getIn(body, "messages").ForEach(func(_, m gjson.Result) bool {
		found = msgDeferred(m)
		return !found
	})
	return found
}

// withoutDeferredTools is body without the deferred-tool blocks in its
// messages, and without a message they leave empty. Definitions carried
// only inline join the request's own tools list; a definition already on
// that list wins. A tool_result's tool_reference stays: it is
// the tool's answer, and Kimi and DeepSeek take it. A tool_definition in
// a tool_result's content (a ToolSearch answer carrying the definition
// itself, #5404) joins the tools as its block goes as the reference a
// tool_result takes. A body with none is sent as it was.
func withoutDeferredTools(body []byte) []byte {
	if !hasDeferredTools(body) {
		return body
	}
	var v struct {
		Messages []json.RawMessage `json:"messages"`
		Tools    []json.RawMessage `json:"tools"`
	}
	if decodeJSONView(body, &v) != nil {
		return body
	}
	have := make(map[string]bool, len(v.Tools))
	for _, tool := range v.Tools {
		have[topGet(tool, "name").String()] = true
	}
	tools := v.Tools
	out := make([]json.RawMessage, 0, len(v.Messages))
	for _, raw := range v.Messages {
		c := topGet(raw, "content")
		if !c.IsArray() {
			out = append(out, raw)
			continue
		}
		var kept []json.RawMessage
		changed := false
		for _, b := range c.Array() {
			if b.Get("type").String() == "tool_addition" && b.Get("tool.type").String() == "tool_definition" {
				def := b.Get("tool.definition")
				if name := def.Get("name"); def.IsObject() && name.Type == gjson.String && name.String() != "" && !have[name.String()] {
					tools = append(tools, json.RawMessage(def.Raw))
					have[name.String()] = true
				}
			}
			if b.Get("type").String() == "tool_result" && strings.Contains(b.Get("content").Raw, `"tool_definition"`) {
				// a ToolSearch answer carrying the definition itself: the
				// definition joins the tools and the block goes as the
				// reference the result takes (#5404)
				if fixed, added := resultDefinitionRef(b, have); fixed != nil {
					tools = append(tools, added...)
					kept = append(kept, fixed)
					changed = true
					continue
				}
			}
			if !deferredBlock(b.Get("type").String()) {
				kept = append(kept, json.RawMessage(b.Raw))
			}
		}
		if !changed && len(kept) == len(c.Array()) {
			out = append(out, raw)
			continue
		}
		if len(kept) == 0 {
			continue // it said only that tools came or went
		}
		var m map[string]json.RawMessage
		if decodePart(raw, &m, shareRaw) != nil {
			return body
		}
		content, err := marshalPlain(kept)
		if err != nil {
			return body
		}
		m["content"] = content
		b, err := marshalPlain(m)
		if err != nil {
			return body
		}
		out = append(out, b)
	}
	fields := map[string]any{"messages": out}
	if len(tools) != len(v.Tools) {
		fields["tools"] = tools
	}
	return withFields(body, fields)
}

// resultDefinitionRef is a tool_result whose content carries a
// tool_definition, the ToolSearch answer of newer Claude Code builds: each
// definition joins the request's tools (have dedupes by name) and the
// block goes back as the tool_reference a tool_result's content takes.
// DeepSeek's Anthropic endpoint refuses the definition there with
// "unknown variant `tool_definition`, expected `tool_reference`", and a
// reference only once the tool is on the tools list (#5404, a 2026-11-05
// check against api.deepseek.com). nil when the result can't be read, or
// a definition in it has no name: it goes as it came.
func resultDefinitionRef(b gjson.Result, have map[string]bool) (json.RawMessage, []json.RawMessage) {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(b.Raw), &m) != nil {
		return nil, nil
	}
	content := b.Get("content")
	if !content.IsArray() {
		return nil, nil
	}
	var added []json.RawMessage
	items := make([]json.RawMessage, 0, len(content.Array()))
	for _, item := range content.Array() {
		if item.Get("type").String() != "tool_definition" {
			items = append(items, json.RawMessage(item.Raw))
			continue
		}
		def := item.Get("definition")
		name := def.Get("name").String()
		if name == "" {
			return nil, nil // a definition without a name: the result goes as it came
		}
		if def.IsObject() && !have[name] {
			added = append(added, json.RawMessage(def.Raw))
			have[name] = true
		}
		ref, err := marshalPlain(map[string]string{"type": "tool_reference", "tool_name": name})
		if err != nil {
			return nil, nil
		}
		items = append(items, ref)
	}
	cb, err := marshalPlain(items)
	if err != nil {
		return nil, nil
	}
	m["content"] = cb
	out, err := marshalPlain(m)
	if err != nil {
		return nil, nil
	}
	return out, added
}

// toolLoadedText is what a model is told of a tool ToolSearch loaded, where
// the tool_reference that names it can't go as it is.
func toolLoadedText(name string) string {
	return "Tool " + name + " is loaded and can be called now."
}

// toolRefs are the tools a tool_result's content names in tool_reference
// blocks, as Claude Code's ToolSearch answers, in their order.
func toolRefs(content json.RawMessage) []string {
	if !bodyHas(content, `"tool_reference"`) {
		return nil
	}
	var names []string
	gjson.ParseBytes(content).ForEach(func(_, b gjson.Result) bool {
		if n := b.Get("tool_name").String(); b.Get("type").String() == "tool_reference" && n != "" {
			names = append(names, n)
		}
		return true
	})
	return names
}

// refsOnly is a tool_result's content that is tool_reference blocks and
// nothing else, as ToolSearch answers.
func refsOnly(c gjson.Result) bool {
	if !c.IsArray() || len(c.Array()) == 0 {
		return false
	}
	only := true
	c.ForEach(func(_, b gjson.Result) bool {
		only = b.Get("type").String() == "tool_reference"
		return only
	})
	return only
}

// hasRefsOnlyResult is a request with a tool_result holding only
// tool_reference blocks.
func hasRefsOnlyResult(body []byte) bool {
	if !bodyHas(body, `"tool_reference"`) {
		return false
	}
	found := false
	getIn(body, "messages").ForEach(func(_, m gjson.Result) bool {
		m.Get("content").ForEach(func(_, b gjson.Result) bool {
			found = b.Get("type").String() == "tool_result" && refsOnly(b.Get("content"))
			return !found
		})
		return !found
	})
	return found
}

// withRefsSaid is body with a text block first in each tool_result that
// holds only tool_reference blocks, naming the tools they load; the
// references stay after it. A body with none is sent as it was.
func withRefsSaid(body []byte) []byte {
	if !hasRefsOnlyResult(body) {
		return body
	}
	var v struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if decodeJSONView(body, &v) != nil {
		return body
	}
	out := make([]json.RawMessage, 0, len(v.Messages))
	for _, raw := range v.Messages {
		c := topGet(raw, "content")
		if !c.IsArray() {
			out = append(out, raw)
			continue
		}
		changed := false
		blocks := make([]json.RawMessage, 0, len(c.Array()))
		for _, b := range c.Array() {
			rc := b.Get("content")
			if b.Get("type").String() != "tool_result" || !refsOnly(rc) {
				blocks = append(blocks, json.RawMessage(b.Raw))
				continue
			}
			var said []string
			for _, r := range rc.Array() {
				said = append(said, toolLoadedText(r.Get("tool_name").String()))
			}
			content := []any{map[string]any{"type": "text", "text": strings.Join(said, "\n")}}
			for _, r := range rc.Array() {
				content = append(content, json.RawMessage(r.Raw))
			}
			var m map[string]json.RawMessage
			if decodePart([]byte(b.Raw), &m, shareRaw) != nil {
				return body
			}
			cb, err := marshalPlain(content)
			if err != nil {
				return body
			}
			m["content"] = cb
			nb, err := marshalPlain(m)
			if err != nil {
				return body
			}
			blocks = append(blocks, nb)
			changed = true
		}
		if !changed {
			out = append(out, raw)
			continue
		}
		var m map[string]json.RawMessage
		if decodePart(raw, &m, shareRaw) != nil {
			return body
		}
		cb, err := marshalPlain(blocks)
		if err != nil {
			return body
		}
		m["content"] = cb
		nb, err := marshalPlain(m)
		if err != nil {
			return body
		}
		out = append(out, nb)
	}
	return withFields(body, map[string]any{"messages": out})
}

// refsRefused is a refusal that names tool_reference other than as what
// the endpoint expected.
func refsRefused(errBody []byte) bool {
	if !bodyHas(errBody, "tool_reference") {
		return false
	}
	return refsNamed.Match(refsExpected.ReplaceAll(errBody, nil))
}

// hasResultRefs is a request with a tool_reference block in a
// tool_result's content.
func hasResultRefs(body []byte) bool {
	if !bodyHas(body, `"tool_reference"`) {
		return false
	}
	found := false
	getIn(body, "messages").ForEach(func(_, m gjson.Result) bool {
		found = msgRefs(m)
		return !found
	})
	return found
}

// holdsRef is a tool_result's content with a tool_reference block in it.
func holdsRef(c gjson.Result) bool {
	if !c.IsArray() || !strings.Contains(c.Raw, `"tool_reference"`) {
		return false
	}
	found := false
	c.ForEach(func(_, b gjson.Result) bool {
		found = b.Get("type").String() == "tool_reference"
		return !found
	})
	return found
}

// withRefsAsText is body with each tool_reference block in a tool_result's
// content as a text block saying the tool is loaded (toolLoadedText), and
// the tools they name without defer_loading, offered from the start as the
// endpoint can't load them by reference. The tool_use/tool_result pairing
// stays. A body with none is sent as it was.
func withRefsAsText(body []byte) []byte {
	if !hasResultRefs(body) {
		return body
	}
	var v struct {
		Messages []json.RawMessage `json:"messages"`
		Tools    []json.RawMessage `json:"tools"`
	}
	if decodeJSONView(body, &v) != nil {
		return body
	}
	named := map[string]bool{}
	out := make([]json.RawMessage, 0, len(v.Messages))
	for _, raw := range v.Messages {
		c := topGet(raw, "content")
		if !c.IsArray() {
			out = append(out, raw)
			continue
		}
		changed := false
		blocks := make([]json.RawMessage, 0, len(c.Array()))
		for _, b := range c.Array() {
			rc := b.Get("content")
			if b.Get("type").String() != "tool_result" || !holdsRef(rc) {
				blocks = append(blocks, json.RawMessage(b.Raw))
				continue
			}
			content := make([]json.RawMessage, 0, len(rc.Array()))
			for _, r := range rc.Array() {
				if r.Get("type").String() != "tool_reference" {
					content = append(content, json.RawMessage(r.Raw))
					continue
				}
				name := r.Get("tool_name").String()
				if name == "" {
					continue // names nothing to say
				}
				named[name] = true
				t, err := marshalPlain(map[string]string{"type": "text", "text": toolLoadedText(name)})
				if err != nil {
					return body
				}
				content = append(content, t)
			}
			var m map[string]json.RawMessage
			if decodePart([]byte(b.Raw), &m, shareRaw) != nil {
				return body
			}
			cb, err := marshalPlain(content)
			if err != nil {
				return body
			}
			m["content"] = cb
			nb, err := marshalPlain(m)
			if err != nil {
				return body
			}
			blocks = append(blocks, nb)
			changed = true
		}
		if !changed {
			out = append(out, raw)
			continue
		}
		var m map[string]json.RawMessage
		if decodePart(raw, &m, shareRaw) != nil {
			return body
		}
		cb, err := marshalPlain(blocks)
		if err != nil {
			return body
		}
		m["content"] = cb
		nb, err := marshalPlain(m)
		if err != nil {
			return body
		}
		out = append(out, nb)
	}
	fields := map[string]any{"messages": out}
	toolsChanged := false
	tools := make([]json.RawMessage, 0, len(v.Tools))
	for _, t := range v.Tools {
		if !named[topGet(t, "name").String()] || !topGet(t, "defer_loading").Exists() {
			tools = append(tools, t)
			continue
		}
		var m map[string]json.RawMessage
		if decodePart(t, &m, shareRaw) != nil {
			return body
		}
		delete(m, "defer_loading")
		nt, err := marshalPlain(m)
		if err != nil {
			return body
		}
		tools = append(tools, nt)
		toolsChanged = true
	}
	if toolsChanged {
		fields["tools"] = tools
	}
	return withFields(body, fields)
}

// placeholderTool is the tool Claude Code keeps on the list while tool
// search is on: "Reserved placeholder that keeps deferred tool loading
// active; never call this tool.", marked defer_loading. Only an endpoint
// that loads tools in place reads it so.
const placeholderTool = "DeferredToolPlaceholder"

// declaresDeferred is a provider sent Claude Code's deferred tools
// declared (withToolsDeclared) on its Anthropic API: a plugin's whose
// config hook doesn't say its upstream takes them in place (#7350). A
// plugin speaks Messages to magpie whatever its vendor reads, and one
// that writes the tools into its vendor's prompt (Devin's) is never
// refused for them, so no refusal could teach magpie.
func declaresDeferred(p provider.Provider, to provider.Protocol) bool {
	return to == provider.Anthropic && p.IsPlugin() && !p.PluginTakesDeferred()
}

// withToolsDeclared is body with Claude Code's deferred tools declared, as
// a translated route declares them: every tool on the list without
// defer_loading, the placeholder left out, a definition carried inline (a
// tool_addition's, a ToolSearch answer's) on the list, the deferred-tool
// blocks out, and a tool_result's tool_reference as the text saying the
// tool is loaded (toolLoadedText). Each tool a search loads changes the
// list, as it does on a Chat route. A body with none is sent as it was.
func withToolsDeclared(body []byte) []byte {
	body = withRefsAsText(withoutDeferredTools(body))
	if !bodyHas(body, `"defer_loading"`) && !bodyHas(body, `"`+placeholderTool+`"`) {
		return body
	}
	var v struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if decodeJSONView(body, &v) != nil || len(v.Tools) == 0 {
		return body
	}
	tools := make([]json.RawMessage, 0, len(v.Tools))
	changed := false
	for _, t := range v.Tools {
		if topGet(t, "name").String() == placeholderTool {
			changed = true
			continue
		}
		if !topGet(t, "defer_loading").Exists() {
			tools = append(tools, t)
			continue
		}
		var m map[string]json.RawMessage
		if decodePart(t, &m, shareRaw) != nil {
			return body
		}
		delete(m, "defer_loading")
		nt, err := marshalPlain(m)
		if err != nil {
			return body
		}
		tools = append(tools, nt)
		changed = true
	}
	if !changed {
		return body
	}
	if len(tools) == 0 {
		// only the placeholder was offered: no tools at all, and no
		// tool_choice naming one
		return withoutFields(body, "tools", "tool_choice")
	}
	return withFields(body, map[string]any{"tools": tools})
}

// deferredOutUpFront is a provider sent no deferred-tool block from the
// first ask (withoutDeferredTools), as forwardOnce sends it: Kimi's
// Anthropic endpoint turns the whole request away with a 400 that names
// nothing to learn from (#2042), Alibaba Cloud's DashScope / Bailian
// Anthropic endpoints answer with a generic 400 "Request body format
// invalid" (#7776), DeepSeek's own takes a tool_addition at no position
// (#5404), and OpenCode's DeepSeek route hides the refusal behind a 422
// "Endpoint is unavailable.".
func deferredOutUpFront(p provider.Provider, to provider.Protocol, body []byte) bool {
	return isKimi(p, to) || dashScope(p) && to == provider.Anthropic || isDeepSeekAnthropic(p, to) || p.IsOpenCode() && strings.Contains(strings.ToLower(modelOf(body)), "deepseek")
}

// hasDisableParallel reports whether body's top-level tool_choice carries
// disable_parallel_tool_use.
func hasDisableParallel(body []byte) bool {
	return bodyHas(body, `"disable_parallel_tool_use"`) && topGet(body, "tool_choice").Get("disable_parallel_tool_use").Exists()
}

// withoutDisableParallel is body with tool_choice.disable_parallel_tool_use
// removed, leaving tool_choice's type and name intact (#10879).
func withoutDisableParallel(body []byte) []byte {
	if !bodyHas(body, `"disable_parallel_tool_use"`) {
		return body
	}
	return rewriteTopMember(body, "tool_choice", func(raw []byte) ([]byte, bool) {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var tc map[string]any
		if dec.Decode(&tc) != nil || tc == nil {
			return nil, false
		}
		if _, ok := tc["disable_parallel_tool_use"]; !ok {
			return nil, false
		}
		delete(tc, "disable_parallel_tool_use")
		out, err := marshalPlain(tc)
		if err != nil {
			return nil, false
		}
		return out, true
	})
}
