package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// A gateway key held to some models (keyHolds, #882) is asked about the
// request's model. A vendor's API takes more of them in one request, and
// passthrough sends on what the client wrote: OpenRouter's models and
// fallbacks, the model of its advisor, subagent, fusion and image tools,
// a preset, Vercel's providerOptions.gateway.models, LiteLLM's fallbacks,
// Anthropic's fallbacks. The vendor ran those on the user's account
// without the key being asked about them. heldBody takes out of a held
// key's request every model it names that the key may not use.
//
// It is told by a field's name and not by a list of each vendor's, so a
// field no one here has heard of is held as well: a member called model,
// models, model_id, analysis_models, fallbacks, judgeModel… names models.
// What the user and the agent wrote (messages, a function's schema, a
// reply's format) is never read for one.
//
// A model the user turned off (disabled.go) is taken out the same way,
// whoever asks: the request's own model was asked about and the ones
// beside it were not, so the vendor ran a disabled model that a request
// named as its fallback or its advisor's. A request that names none goes
// as it came.

// keyHeldAt is keyAllows, nil too for a key that may use every model of p:
// there is nothing to take out of its requests.
func keyHeldAt(r *http.Request, p provider.Provider) func(model string) bool {
	who, held := keyHolds(r)
	if !held {
		return nil
	}
	if len(who.Spent) == 0 && (len(who.Models) == 0 || slices.ContainsFunc(who.Models, func(m string) bool {
		return m == "*" || strings.EqualFold(m, p.ID+"/*")
	})) {
		return nil
	}
	on := p // p's copy for the answer to keep, made only here
	return func(model string) bool { return modelAllowed(who, on, model) }
}

// offAt says whether one of p's models, by any id it is known by, is one
// the user turned off; nil when none is.
func offAt(p provider.Provider) func(model string) bool {
	if !provider.DisabledUnknown() && len(provider.DisabledModels()) == 0 {
		return nil
	}
	on := p // p's copy for the answer to keep, made only here
	return func(model string) bool {
		_, off := modelOff(on, model, model)
		return off
	}
}

// judgedNames judges the models a request for p names beside its own: those
// its key may not use and those the user turned off go. nil when there is
// nothing to take out.
func judgedNames(r *http.Request, p provider.Provider) *heldNames {
	allowed, off := keyHeldAt(r, p), offAt(p)
	switch {
	case off == nil && allowed == nil:
		return nil
	case off == nil:
		return &heldNames{allowed: allowed}
	}
	return &heldNames{offOnly: allowed == nil, allowed: func(model string) bool {
		return (allowed == nil || allowed(model)) && !off(model)
	}}
}

// heldBody is a request's body for p as a held key may send it, and
// without the models the user turned off (judgedNames), upstream the name its
// model goes to p by. A body that names no other model is returned as it
// is.
func heldBody(r *http.Request, p provider.Provider, proto provider.Protocol, upstream string, body []byte) []byte {
	h := judgedNames(r, p)
	if h == nil {
		return body
	}
	raw, spans, ok := topMembers(body)
	if !ok {
		return body
	}
	ms := make([]bodyMember, len(spans))
	for i, m := range spans {
		ms[i] = bodyMember{raw[m.k0:m.k1], raw[m.v0:m.v1:m.v1]}
	}
	h.upstream, h.advisor = upstream, proto == provider.Anthropic
	if ms, changed := h.request(ms, true); changed {
		return objectOf(ms)
	}
	return body
}

// heldFrame is a client's Realtime event as a held key may send it:
// without the models that its session or its response names and the key
// may not use, and without a transcription asked of one. What was said
// (an item) is never read for one. ok is false for what isn't a JSON
// object, which a vendor may read some way of its own.
func heldFrame(h *heldNames, b []byte) (out []byte, ok bool) {
	raw := trimJSON(b)
	if len(raw) == 0 || raw[0] != '{' || !jsonCheck(raw) {
		return nil, false
	}
	ms, changed := bodyMembers(raw), false
	kept := make([]bodyMember, 0, len(ms))
	for _, m := range ms {
		if name := plainName(m.key); name == "item" || heldContent[name] {
			kept = append(kept, m)
			continue
		}
		if m.val[0] == '{' {
			if in, c := h.request(bodyMembers(m.val), false); c {
				m.val, changed = objectOf(in), true
			}
			kept = append(kept, m)
			continue
		}
		m, c, left := h.member(m)
		changed = changed || c
		if left {
			kept = append(kept, m)
		}
	}
	if !changed || h.offOnly && h.found == 0 {
		return b, true
	}
	return objectOf(kept), true
}

// heldExtra is the fields of an images or videos request a held key may
// have sent on beside those magpie reads: a model they name must be one
// the key may use, and one the user didn't turn off, at each of the
// providers it may be made at.
func heldExtra(r *http.Request, tries []provider.Member, extra map[string]any) map[string]any {
	if len(extra) == 0 {
		return extra
	}
	var all []*heldNames
	offOnly := true
	for _, t := range tries {
		if h := judgedNames(r, t.Provider); h != nil {
			all, offOnly = append(all, h), offOnly && h.offOnly
		}
	}
	if len(all) == 0 {
		return extra
	}
	h := &heldNames{offOnly: offOnly, allowed: func(model string) bool {
		return !slices.ContainsFunc(all, func(at *heldNames) bool { return !at.allowed(model) })
	}}
	out := make(map[string]any, len(extra))
	for k, v := range extra {
		if v, ok := h.field(k, v); ok {
			out[k] = v
		}
	}
	return out
}

// field is one field of a request, sent on beside those magpie reads; ok
// is false when nothing is left of it. A form's is text, which a vendor
// is sent, or reads, as the JSON it is.
func (h *heldNames) field(k string, v any) (kept any, ok bool) {
	text, isText := v.(string)
	isText = isText && strings.ContainsAny(text, "{[\"") && json.Valid([]byte(text))
	raw := []byte(text)
	if !isText {
		var err error
		if raw, err = json.Marshal(v); err != nil {
			return nil, false
		}
	}
	key, _ := json.Marshal(k)
	ms, changed := h.request([]bodyMember{{key, trimJSON(raw)}}, false)
	switch {
	case !changed:
		return v, true
	case len(ms) == 0:
		return nil, false
	case isText:
		return string(ms[0].val), true
	}
	if err := json.Unmarshal(ms[0].val, &kept); err != nil {
		return nil, false
	}
	return kept, true
}

// heldNames takes the models a key may not use, and those the user turned
// off, out of a request.
type heldNames struct {
	allowed  func(model string) bool
	upstream string // the request's own model, as the vendor knows it
	advisor  bool   // Claude Code's advisor is advisorTools' to judge
	// offOnly: the key may use any model, so only one the user turned off
	// goes, by its name. What may run a model it doesn't name (a preset, a
	// tool with none fixed) stays, and a request that names none that is
	// off isn't written again.
	offOnly bool
	denied  int // the names taken out so far, but for those of a tool that went with them
	found   int // every name that was not allowed
	depth   int // how many values the one being read is in (inside)
}

// heldDeep is how deep a request's own fields are read. Each level finds
// its members' ends anew, so that a megabyte 9,000 levels deep took 6 to
// 14 seconds; no field a vendor has is near as deep as this.
const heldDeep = 32

// inside goes one value further in; ok is false when that is deeper than
// is read. back comes back out, either way.
func (h *heldNames) inside() (ok bool) {
	h.depth++
	return h.depth <= heldDeep
}

func (h *heldNames) back() { h.depth-- }

// tooDeep takes out a value that is not read and may name a model.
func (h *heldNames) tooDeep() {
	h.denied++
	h.found++
}

// mayName says a member somewhere in raw, valid JSON, has a name that
// models, or tools that run one, are given under. It reads raw once.
func mayName(raw []byte) bool {
	for i := 0; i < len(raw); {
		j := bytes.IndexByte(raw[i:], '"')
		if j < 0 {
			return false
		}
		from := i + j
		i = skipJSONString(raw, from)
		end := i
		for i < len(raw) && isJSONSpace(raw[i]) {
			i++
		}
		if i == len(raw) || raw[i] != ':' {
			continue // a value
		}
		name := plainName(raw[from:end])
		if names, _ := namesModels(name); names || name == "tools" || name == "plugins" {
			return true
		}
	}
	return false
}

// may says the key may use the model name, an empty one naming none.
func (h *heldNames) may(name string) bool {
	if name = strings.TrimSpace(name); name == "" || name == h.upstream || h.allowed(name) {
		return true
	}
	h.denied++
	h.found++
	return false
}

// heldContent are a request's fields that carry what the user and the
// agent wrote, or a schema of theirs: "model" in one is a word.
var heldContent = map[string]bool{
	"messages": true, "contents": true, "system": true, "systeminstruction": true, "instructions": true,
	"prompt": true, "prediction": true, "metadata": true, "clientmetadata": true, "responseformat": true,
	"text": true, "texts": true, "images": true, "image": true, "content": true, "documents": true, "query": true, "functions": true,
	"functioncall": true, "user": true, "stop": true, "generationconfig": true, "outputconfig": true, "outputformat": true,
}

// heldSchema are the fields anywhere in a request whose members the user
// or the agent named: a JSON schema's, an MCP server's headers.
var heldSchema = map[string]bool{
	"properties": true, "schema": true, "inputschema": true, "outputschema": true, "jsonschema": true,
	"headers": true, "metadata": true,
}

// plainName is a field's name whatever way it is spelled: analysis_models,
// analysisModels and analysis-models are one, and so is a ſ, which
// encoding/json reads as an s.
func plainName(quoted []byte) string {
	name, _ := unquoteJSON(quoted)
	name = strings.ToLower(name)
	if !strings.ContainsAny(name, "_-ſ") {
		return name
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '_', '-':
			return -1
		case 'ſ':
			return 's'
		}
		return r
	}, name)
}

// namesModels says a field of that name (plainName) has a model for its
// value, or a list of them; many, that it is a list. The models a router
// is kept to, or from, name none it runs by themselves.
func namesModels(name string) (names, many bool) {
	switch name {
	case "allowedmodels", "excludedmodels", "ignoredmodels":
		return false, false
	}
	for _, s := range []string{"models", "fallbacks", "fallback", "modelids", "modelnames", "modellist"} {
		if strings.HasSuffix(name, s) {
			return true, true
		}
	}
	for _, s := range []string{"model", "modelid", "modelname", "modelslug"} {
		if strings.HasSuffix(name, s) {
			return true, false
		}
	}
	return false, false
}

// request is a request's top-level fields. rewritten says its "model" is
// magpie's to write, and was asked about.
func (h *heldNames) request(ms []bodyMember, rewritten bool) ([]bodyMember, bool) {
	was := h.found
	out, changed := h.fields(ms, rewritten)
	if h.offOnly && h.found == was {
		return ms, false
	}
	return out, changed
}

func (h *heldNames) fields(ms []bodyMember, rewritten bool) ([]bodyMember, bool) {
	changed := false
	// what is judged here is what the vendor reads, however it reads a
	// name given twice
	for _, own := range []string{"tools", "tool_choice", "plugins", "input"} {
		one, c := lastNamed(ms, strings.ToUpper(own), own)
		ms, changed = one, changed || c
	}
	gone := map[string]bool{}
	var out []bodyMember
	tools, noTools := false, false
	for _, m := range ms {
		name := plainName(m.key)
		switch {
		case rewritten && keyIs(m.key, "model"), heldContent[name]:
			out = append(out, m)
		case keyIs(m.key, "input"):
			val := h.input(m.val)
			changed = changed || !sameSlice(val, m.val)
			out = append(out, bodyMember{m.key, val})
		case name == "preset" && m.val[0] == '"' && !h.offOnly: // OpenRouter's: models of the account's own choosing
			h.denied++
			changed = true
		case name == "extrabody" && m.val[0] == '{':
			if !h.inside() {
				h.back()
				h.tooDeep()
				changed = true
				continue
			}
			in, c := h.request(bodyMembers(m.val), false)
			h.back()
			if c {
				m.val, changed = objectOf(in), true
			}
			out = append(out, m)
		case keyIs(m.key, "tools") && m.val[0] == '[':
			tools = true
			val, left := h.tools(m.val, "type", gone)
			if noTools = left == 0 && !sameSlice(val, m.val); noTools {
				changed = true
				continue
			}
			changed = changed || !sameSlice(val, m.val)
			out = append(out, bodyMember{m.key, val})
		default:
			kept, c, ok := h.member(m)
			changed = changed || c
			if ok {
				out = append(out, kept)
			}
		}
	}
	if !tools || len(gone) == 0 {
		return out, changed
	}
	// a choice of a tool that went goes with it
	return slices.DeleteFunc(out, func(m bodyMember) bool {
		if keyIs(m.key, "parallel_tool_calls") {
			return noTools
		}
		return keyIs(m.key, "tool_choice") && (noTools || choosesGone(m.val, gone, heldDeep))
	}), true
}

// input is a Responses request's input, whose additional_tools items
// declare tools as the request's own tools do; the rest is the
// conversation.
func (h *heldNames) input(raw []byte) []byte {
	if raw[0] != '[' || !mayHoldWord(raw, "additional_tools") {
		return raw
	}
	var out [][]byte
	changed := false
	eachElement(raw, func(el []byte) bool {
		if el[0] == '{' {
			ms := bodyMembers(el)
			if slices.ContainsFunc(ms, func(m bodyMember) bool {
				if !jsonFieldIs(m.key, "TYPE") {
					return false
				}
				t, _ := unquoteJSON(m.val)
				return t == "additional_tools"
			}) {
				ms, c := lastNamed(ms, "TOOLS", "tools")
				for i, m := range ms {
					if keyIs(m.key, "tools") && m.val[0] == '[' {
						if val, _ := h.tools(m.val, "type", map[string]bool{}); !sameSlice(val, m.val) {
							ms = slices.Clone(ms)
							ms[i].val, c = val, true
						}
					}
				}
				if c {
					el, changed = objectOf(ms), true
				}
			}
		}
		out = append(out, el)
		return true
	})
	if !changed {
		return raw
	}
	return arrayOf(out)
}

// tools is a list of tools (kind "type") or of OpenRouter's plugins (kind
// "id") without those that run a model the key may not use, and how many
// are left; the types and names of those that went are put in gone.
func (h *heldNames) tools(raw []byte, kind string, gone map[string]bool) ([]byte, int) {
	defer h.back()
	if !h.inside() {
		if len(elementsOf(raw)) == 0 {
			return raw, 0
		}
		h.tooDeep()
		return []byte("[]"), 0
	}
	var out [][]byte
	changed := false
	stay := map[string]bool{}
	eachElement(raw, func(el []byte) bool {
		if el[0] != '{' {
			out = append(out, el)
			return true
		}
		was := h.denied
		ms, c, keep := h.tool(bodyMembers(el), kind)
		h.denied = was
		ids := stay
		if !keep {
			ids, changed = gone, true
		} else if c {
			el, changed = objectOf(ms), true
		}
		for _, own := range []string{kind, "name"} {
			if s, ok := unquoteJSON(memberNamed(ms, own)); ok {
				ids[s] = true
			}
		}
		if keep {
			out = append(out, el)
		}
		return true
	})
	for id := range stay {
		delete(gone, id)
	}
	if !changed {
		return raw, len(out)
	}
	return arrayOf(out), len(out)
}

// tool is one of them: as it is when it is the agent's own function, else
// without the models the key may not use; keep is false for one that is
// nothing without them.
func (h *heldNames) tool(ms []bodyMember, kind string) (out []bodyMember, changed, keep bool) {
	ms, changed = lastNamed(ms, strings.ToUpper(kind), kind)
	at := slices.IndexFunc(ms, func(m bodyMember) bool { return keyIs(m.key, kind) })
	if at < 0 && kind == "type" {
		return ms, changed, true // Anthropic's own shape of a function
	}
	var typ string
	if at >= 0 {
		typ, _ = unquoteJSON(ms[at].val)
		if plain, _ := json.Marshal(typ); typ != "" && string(plain) != string(ms[at].val) {
			ms = slices.Clone(ms)
			ms[at].val, changed = plain, true // as advisorTools looks for it
		}
	}
	if kind == "type" {
		switch {
		case typ == "function" || typ == "custom":
			return ms, changed, true
		case h.advisor && strings.HasPrefix(typ, "advisor_"):
			ms, c := lastNamed(ms, "MODEL", "model")
			if changed || c {
				h.found++ // sent as written here, for advisorTools to read
			}
			return ms, changed || c, true
		}
	}
	ms, c := lastNamed(ms, "PARAMETERS", "parameters")
	changed = changed || c
	was := h.denied
	ms, c = h.members(ms)
	changed = changed || c
	if h.denied > was {
		// Codex sends OpenAI's image tool with every turn: it draws with
		// the tool's own model without the one named
		return ms, true, typ == "image_generation"
	}
	if h.offOnly {
		return ms, changed, true
	}
	params := ms
	if kind == "type" {
		params = nil
		if v := memberNamed(ms, "parameters"); len(v) > 0 && v[0] == '{' {
			params = bodyMembers(v)
		}
	}
	named := func(own string) string {
		for _, in := range [][]bodyMember{params, ms} {
			if s, _ := unquoteJSON(memberNamed(in, own)); strings.TrimSpace(s) != "" {
				return s
			}
		}
		return ""
	}
	switch strings.TrimPrefix(strings.ToLower(typ), "openrouter:") {
	case "fusion":
		// with no models of the request's it asks a panel of OpenRouter's
		list, _ := lastNamed(params, "ANALYSIS_MODELS", "analysis_models")
		return ms, changed, len(elementsOf(memberNamed(list, "analysis_models"))) > 0
	case "image_generation":
		return ms, changed, typ == "image_generation" || named("model") != ""
	case "advisor", "subagent":
		// with none fixed, the model that calls it may name any
		if kind != "type" || h.upstream == "" {
			return ms, changed, h.upstream != ""
		}
		if s, _ := unquoteJSON(memberNamed(params, "model")); strings.TrimSpace(s) != "" {
			return ms, changed, true
		}
		name := named("model")
		if name == "" {
			name = h.upstream
		}
		model, _ := json.Marshal(name)
		params = slices.DeleteFunc(params, func(m bodyMember) bool { return jsonFieldIs(m.key, "MODEL") })
		params = append(params, bodyMember{[]byte(`"model"`), model})
		ms = slices.DeleteFunc(slices.Clone(ms), func(m bodyMember) bool { return keyIs(m.key, "parameters") })
		return append(ms, bodyMember{[]byte(`"parameters"`), objectOf(params)}), true, true
	}
	return ms, changed, true
}

// members is an object's members, each held.
func (h *heldNames) members(ms []bodyMember) ([]bodyMember, bool) {
	out, changed := make([]bodyMember, 0, len(ms)), false
	for _, m := range ms {
		kept, c, ok := h.member(m)
		changed = changed || c
		if ok {
			out = append(out, kept)
		}
	}
	if !changed {
		return ms, false
	}
	return out, true
}

// member is one, wherever in the request it is; ok is false when nothing
// is left of it.
func (h *heldNames) member(m bodyMember) (out bodyMember, changed, ok bool) {
	name := plainName(m.key)
	val := m.val
	names, many := namesModels(name)
	switch {
	case names:
		val, ok = h.models(m.val, many, strings.HasSuffix(name, "fallbacks") || strings.HasSuffix(name, "fallback"))
		if !ok {
			return m, true, false
		}
	case name == "tools" && m.val[0] == '[':
		val, _ = h.tools(m.val, "type", map[string]bool{})
	case name == "plugins" && m.val[0] == '[':
		val, _ = h.tools(m.val, "id", map[string]bool{})
	case !heldSchema[name]:
		was := h.denied
		val = h.value(m.val)
		if h.denied > was && strings.HasSuffix(name, "transcription") {
			// without the model named, the vendor writes down what is said
			// with one of its own choosing
			return m, true, false
		}
	}
	return bodyMember{m.key, val}, !sameSlice(val, m.val), true
}

// value is what a field that names no model itself may have in it.
func (h *heldNames) value(raw []byte) []byte {
	if raw[0] != '{' && raw[0] != '[' {
		return raw
	}
	defer h.back()
	if !h.inside() {
		if !mayName(raw) {
			return raw
		}
		h.tooDeep()
		return []byte("null")
	}
	switch raw[0] {
	case '{':
		if ms, changed := h.members(bodyMembers(raw)); changed {
			return objectOf(ms)
		}
	case '[':
		var out [][]byte
		changed := false
		eachElement(raw, func(el []byte) bool {
			kept := h.value(el)
			changed = changed || !sameSlice(kept, el)
			out = append(out, kept)
			return true
		})
		if changed {
			return arrayOf(out)
		}
	}
	return raw
}

// models is the value of a field that names a model, or many, without the
// ones the key may not use; ok is false when none is left. A fallback
// that names no model is one the vendor picks ("default", {"gpt": …}).
func (h *heldNames) models(raw []byte, many, fallback bool) (out []byte, ok bool) {
	defer h.back()
	if !h.inside() && (raw[0] == '{' || raw[0] == '[') {
		h.tooDeep()
		return raw, false
	}
	switch raw[0] {
	case '"':
		s, _ := unquoteJSON(raw)
		return raw, h.may(s)
	case '[':
		var kept [][]byte
		changed := false
		eachElement(raw, func(el []byte) bool {
			was := h.denied
			val, ok := h.models(el, many, fallback)
			if ok && el[0] == '{' {
				named := slices.ContainsFunc(bodyMembers(val), func(m bodyMember) bool { return jsonFieldIs(m.key, "MODEL") })
				// what is left of one that named another model runs the
				// request's own again, or nothing
				if ok = h.denied == was && (named || !fallback || h.offOnly); !ok && h.denied == was {
					h.denied++
				}
			}
			changed = changed || !ok || !sameSlice(val, el)
			if ok {
				kept = append(kept, val)
			}
			return true
		})
		if !changed {
			return raw, true
		}
		return arrayOf(kept), len(kept) > 0
	case '{':
		var kept []bodyMember
		changed := false
		for _, m := range bodyMembers(raw) {
			name := plainName(m.key)
			val, ok := m.val, true
			if many && m.val[0] != '{' || name == "id" || name == "name" || name == "slug" {
				val, ok = h.models(m.val, many, fallback)
			} else {
				var in bodyMember
				if in, _, ok = h.member(m); ok {
					val = in.val
				}
			}
			changed = changed || !ok || !sameSlice(val, m.val)
			if ok {
				kept = append(kept, bodyMember{m.key, val})
			}
		}
		if !changed {
			return raw, true
		}
		return objectOf(kept), len(kept) > 0
	}
	return raw, true
}

// choosesGone says a tool_choice names a tool that went, by its type or
// its name, itself or among its tools. One more than deep levels in, it
// is taken for one that does.
func choosesGone(raw []byte, gone map[string]bool, deep int) bool {
	if deep < 0 {
		return true
	}
	switch raw[0] {
	case '"':
		s, _ := unquoteJSON(raw)
		return gone[s]
	case '{':
		return slices.ContainsFunc(bodyMembers(raw), func(m bodyMember) bool { return choosesGone(m.val, gone, deep-1) })
	case '[':
		return slices.ContainsFunc(elementsOf(raw), func(el json.RawMessage) bool { return choosesGone(el, gone, deep-1) })
	}
	return false
}

// mayHoldWord says a string in raw, valid JSON, may be word, letters and
// _ alone: raw has it as it is, or has one of those characters escaped.
func mayHoldWord(raw []byte, word string) bool {
	if bodyHas(raw, word) {
		return true
	}
	for rest := raw; ; {
		i := bodyIndex(rest, `\u00`)
		if i < 0 {
			return false
		}
		if rest = rest[i+4:]; len(rest) > 0 && '4' <= rest[0] && rest[0] <= '7' {
			return true
		}
	}
}

// sameSlice says b is a itself, nothing in it written again.
func sameSlice(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}
