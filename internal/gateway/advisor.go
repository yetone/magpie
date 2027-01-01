package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// advisorTools fits Claude Code's advisor (/advisor, --advisor) to the
// upstream a Messages request goes to as it is (passthrough). Claude Code
// declares it as Anthropic's server tool, {"type": "advisor_20260301",
// "name": "advisor", "model": …}, and names the advisor's model as it
// names its own: on magpie, by magpie's id ("anthropic/claude-opus-5-5",
// or the tier an alias like opus is on), which no vendor knows, so the
// whole request was turned away (JackChou on Discord).
//
// The advisor runs at the vendor, on the same account: its model goes as
// that upstream's own name for it when it is p's, as the request's own
// model does (wires). An advisor magpie can't give that upstream (another
// provider's model, or not a Claude model) is left out, and so is every
// advisor when the request's model is not Claude's (a vendor's Messages
// API knows no such tool): the turn is answered without one, as a model
// that isn't on magpie would be. What Claude Code put in the conversation
// for an advisor left out goes with it (withoutAdvisor). allowed says
// whether one of p's models may be run (advisorAllowed): the advisor's
// model is the client's to name, and the vendor runs it on the user's
// account, so a key held to some models is held here too, and one the user
// turned off is off here too.
func advisorTools(r *http.Request, body []byte, p provider.Provider, upstream string, wires map[string]string, allowed func(model string) bool) []byte {
	if !bodyHas(body, `"advisor_`) {
		return body
	}
	tools := topGet(body, "tools")
	if !tools.IsArray() {
		return body
	}
	var top map[string]json.RawMessage
	var list []map[string]json.RawMessage
	if decodeJSONView(body, &top) != nil || decodePart([]byte(tools.Raw), &list, shareRaw) != nil {
		return body
	}
	claude := anthropicModel.MatchString(upstream)
	changed := false
	gone := map[string]bool{}
	kept := list[:0]
	for _, t := range list {
		var typ, model string
		decodePart(t["type"], &typ, shareRaw)
		if !strings.HasPrefix(typ, "advisor_") {
			kept = append(kept, t)
			continue
		}
		decodePart(t["model"], &model, shareRaw)
		id := advisorNamed(r, model)
		name, ok := advisorModel(r, p, id, wires)
		if ok && allowed != nil && !allowed(advisorKeyModel(id)) {
			ok = false
		}
		if !claude || !ok {
			var n string
			decodePart(t["name"], &n, shareRaw)
			gone[n] = true
			changed = true
			continue
		}
		if name != model {
			t["model"], _ = json.Marshal(name)
			changed = true
		}
		kept = append(kept, t)
	}
	if !changed {
		return body
	}
	if len(kept) == 0 {
		delete(top, "tools")
		delete(top, "tool_choice")
	} else {
		top["tools"], _ = json.Marshal(kept)
	}
	if m, ok := withoutAdvisor(top["messages"], gone); ok {
		top["messages"] = m
	}
	out, err := json.Marshal(top)
	if err != nil {
		return body
	}
	return out
}

// advisorAllowed says whether an advisor may be one of p's models: the
// calling key may use it (keyAllows) and the user didn't turn it off. nil
// when any may be.
func advisorAllowed(r *http.Request, p provider.Provider) func(model string) bool {
	allowed, off := keyAllows(r, p), offAt(p)
	if off == nil {
		return allowed
	}
	return func(model string) bool { return (allowed == nil || allowed(model)) && !off(model) }
}

// advisorOff says a Messages request for p asks for an advisor model the
// user turned off.
func advisorOff(r *http.Request, p provider.Provider, body []byte) bool {
	off := offAt(p)
	if off == nil || !bodyHas(body, `"advisor_`) {
		return false
	}
	return slices.ContainsFunc(topGet(body, "tools").Array(), func(t gjson.Result) bool {
		return strings.HasPrefix(t.Get("type").String(), "advisor_") && off(advisorKeyModel(advisorNamed(r, t.Get("model").String())))
	})
}

// advisorID is the advisor model Claude Code names, taken to the id magpie
// serves as a request's own model is (validateModel): Claude Code is given
// a dotted Claude id with dashes (provider.ClaudeSpelled) and writes
// settings.json's advisorModel so, and it sends that id as written, its
// [1m] or [2m] mark dropped. Taken as it was, relay/claude-fable-5-2 was no
// model of a provider that lists claude-fable-5.2, so it went upstream as
// claude-fable-5-2 beside the request's claude-opus-5.5, a name the relay
// doesn't know (Refeccd on Discord).
func advisorID(model string) string {
	model = strings.TrimSpace(model)
	model = strings.TrimSuffix(strings.TrimSuffix(model, "[1m]"), "[2m]")
	if model == "" {
		return ""
	}
	if real, ok := provider.ClaudeUndashed(model); ok {
		return real
	}
	return provider.CanonicalRef(unflat(model))
}

// advisorNamed resolves the advisor's agent alias, effort and context mark
// before checking whether the upstream or magpie can serve it. Claude
// Desktop can send its own tier id before restarting into its pick.
func advisorNamed(r *http.Request, raw string) string {
	m, _ := askedAt(advisorID(raw))
	id := m
	if id == "" {
		return ""
	}
	id = unprefixed(id)
	agent := ""
	if r != nil {
		agent = agentOf(r)
		ua := r.Header.Get("User-Agent")
		_, keyed := keyNamed(r)
		if agent != "claude-desktop" && pathAgent(r) == "" && !keyed &&
			desktopCodeTab.MatchString(ua) {
			agent = "claude-desktop"
		}
	}
	if agent == "claude-desktop" && claudeOwnID(id) {
		if pick := DesktopTiers()[claudeTier(id)]; pick != "" {
			id = advisorID(pick)
		}
	}
	if inner, e := askedAt(id); e != "" {
		id = inner
	}
	id = unprefixed(id)
	if sid, ok := provider.AutoStandInFor(agent, provider.CanonicalRef(id)); ok {
		id = sid
	}
	return provider.CanonicalRef(id)
}

// desktopCodeTab is the User-Agent of the Claude Code that Claude
// Desktop's Code tab runs: its entrypoint was claude-desktop and is
// claude-desktop-3p now ("claude-cli/2.1.295 (external,
// claude-desktop-3p, agent-sdk/0.3.295)").
var desktopCodeTab = lazyre.New(`^claude-cli/\S+ \(external, claude-desktop(?:-3p)?[,)]`)

// advisorKeyModel is the model id a key's models are checked against for
// an advisor named model: magpie's model id when it names one, else the
// bare id as it was sent.
func advisorKeyModel(model string) string {
	model = advisorNamed(nil, model)
	if _, m, ok := provider.Resolve(model); ok && !provider.IsGroupRef(model) {
		return m
	}
	return model
}

// advisorModel is the name p's upstream knows the advisor model by, and
// whether p can run it: one of p's models, by magpie's id, or a Claude
// model's own id that names no provider, or a routing group with a Claude
// model of p's among its members that r's gateway key may be served by
// (advisorInGroup).
func advisorModel(r *http.Request, p provider.Provider, model string, wires map[string]string) (string, bool) {
	model = advisorNamed(nil, model)
	if model == "" {
		return "", false
	}
	if provider.IsGroupRef(model) {
		return advisorInGroup(r, p, model, wires)
	}
	if q, m, ok := provider.Resolve(model); ok {
		if q.ID != p.ID {
			return "", false
		}
		name := provider.UpstreamNameIn(wires, p.ID, m)
		return name, anthropicModel.MatchString(name)
	}
	if strings.Contains(model, "/") {
		return "", false
	}
	return model, anthropicModel.MatchString(model)
}

// advisorInGroup is the name p's upstream knows a routing group's advisor
// by: the first of the group's members, in its own order, that is a
// Claude model of p's. A group was no model of any provider here, so an
// advisor named by one (auto/claude-opus-5-5, as Claude Code names its
// own model on a found group) was never given to Anthropic, even on the
// group's own Claude member: magpie ran it itself, the request went out
// rebuilt rather than as Claude Code sent it, and its prompt cache missed
// (kars on Discord). With no such member on p, magpie runs it as before.
func advisorInGroup(r *http.Request, p provider.Provider, group string, wires map[string]string) (string, bool) {
	g, ms, ok := provider.FindGroup(group)
	if !ok {
		return "", false
	}
	if r != nil && withGatewayKey(r) {
		who := access.Caller(r.Context())
		if groupShut(who, g, ms) {
			return "", false
		}
		ms = keyMembers(who, ms)
	}
	for _, m := range ms {
		if m.Provider.ID != p.ID {
			continue
		}
		if name := provider.UpstreamNameIn(wires, p.ID, m.Model); anthropicModel.MatchString(name) {
			return name, true
		}
	}
	return "", false
}

// advisorNote opens the instructions Claude Code puts in the conversation
// when its advisor is on ("# Advisor Tool\n\nYou have access to an
// `advisor` tool … Call advisor BEFORE substantive work"), at the end of a
// {role: "system"} message's text (2.1.300), and advisorGone is what Claude
// Code itself says there once the advisor is turned off.
const (
	advisorNote = "# Advisor Tool\n"
	advisorGone = "The advisor tool is no longer available; disregard the earlier advisor instructions."
)

// advisorGoneIn is text with the advisor's instructions, up to the end of
// the reminder they are in or of the text, said to be void as Claude Code
// says it, and whether it held them.
func advisorGoneIn(text string) (string, bool) {
	i := strings.Index(text, advisorNote)
	if i < 0 {
		return text, false
	}
	end := len(text)
	if j := strings.Index(text[i:], "</system-reminder>"); j >= 0 {
		end = i + j
	}
	note := text[i:end]
	trail := note[len(strings.TrimRight(note, " \t\r\n")):]
	return text[:i] + advisorGone + trail + text[end:], true
}

// advisorCut is text without the advisor's instructions, up to the end of
// the reminder they are in or of the text, and whether it held them: the
// advisor model is asked with the executor's conversation (adviceFor), and
// the executor's instructions to call it, or advisorGone in their place,
// had it answer as the executor that it has no advisor (#6804).
func advisorCut(text string) (string, bool) {
	i := strings.Index(text, advisorNote)
	if i < 0 {
		return text, false
	}
	end := len(text)
	if j := strings.Index(text[i:], "</system-reminder>"); j >= 0 {
		end = i + j
	}
	return strings.TrimRight(text[:i], " \t\r\n") + text[end:], true
}

// withoutAdvisor is a Messages request's messages without what Claude Code
// put there for an advisor tool that is left out, named in gone: the
// tool_addition (or tool_removal, tool_reference) naming it, and a message
// that leaves empty; and its instructions, said to be void (advisorGoneIn).
// Left there, the reference named a tool the request no longer has, and
// the instructions had the model call advisor() as one of the agent's own
// tools, which Claude Code answers "No such tool available: advisor"
// (JackChou on Discord).
func withoutAdvisor(raw json.RawMessage, gone map[string]bool) (json.RawMessage, bool) {
	if len(gone) == 0 || !bodyHas(raw, "dvisor") {
		return raw, false
	}
	var msgs []map[string]json.RawMessage
	if json.Unmarshal(raw, &msgs) != nil {
		return raw, false
	}
	changed := false
	out := msgs[:0]
	for _, m := range msgs {
		var s string
		if json.Unmarshal(m["content"], &s) == nil {
			if t, ok := advisorGoneIn(s); ok {
				m["content"], _ = marshalPlain(t)
				changed = true
			}
			out = append(out, m)
			continue
		}
		var blocks []map[string]json.RawMessage
		if json.Unmarshal(m["content"], &blocks) != nil {
			out = append(out, m)
			continue
		}
		moved := false
		kept := blocks[:0]
		for _, b := range blocks {
			var typ string
			json.Unmarshal(b["type"], &typ)
			if deferredBlock(typ) && gone[advisorRefName(b)] {
				moved = true
				continue
			}
			var text string
			if typ == "text" && json.Unmarshal(b["text"], &text) == nil {
				if t, ok := advisorGoneIn(text); ok {
					b["text"], _ = marshalPlain(t)
					moved = true
				}
			}
			kept = append(kept, b)
		}
		if !moved {
			out = append(out, m)
			continue
		}
		changed = true
		if len(kept) == 0 {
			continue // it said only that the advisor came or went
		}
		m["content"], _ = marshalPlain(kept)
		out = append(out, m)
	}
	if !changed {
		return raw, false
	}
	b, err := marshalPlain(out)
	if err != nil {
		return raw, false
	}
	return b, true
}

// advisorRefName is the tool a deferred-tool block names: a tool_addition's
// or tool_removal's tool, or a tool_reference's own name.
func advisorRefName(b map[string]json.RawMessage) string {
	var n string
	if t, ok := b["tool"]; ok {
		var tool map[string]json.RawMessage
		if json.Unmarshal(t, &tool) == nil {
			json.Unmarshal(tool["name"], &n)
		}
		return n
	}
	if json.Unmarshal(b["name"], &n) == nil && n != "" {
		return n
	}
	json.Unmarshal(b["tool_name"], &n)
	return n
}
