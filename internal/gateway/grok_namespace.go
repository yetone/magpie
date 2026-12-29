package gateway

// PLUGIN-SERVED (see AGENTS.md): Grok ("grok") is a retired built-in
// subscription, served by its plugin alone,
// @magpie-community/opencode-grok-auth (provider.BuiltinRetired). Its
// sign-in, models, requests and usage are the plugin's; what is left here
// reads the accounts signed in to the built-in for the move onto the plugin
// (migrate_side.go), installs and finds the Grok CLI the plugin signs in
// with, and shapes the plugin's request bodies (grokBody). A fix belongs in
// the plugin (github.com/magpie-community/plugins, packages/grok), with the
// mover's min raised in internal/provider/migrate_side.go.

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Codex groups some tools in a namespace (collaboration's spawn_agent,
// codex_app's set_thread_title), which a Grok subscription's backend turns
// a request away over. Its functions go to Grok flat (provider's grokBody,
// collaboration__spawn_agent) as they go to a backend magpie translates
// for, and a call the model makes to one comes back to Codex under its own
// name and namespace (#404).

// namespacedIn is the namespaced functions a Responses request offers or
// has called, by the flat name Grok is given them under, but for those
// named too long to be given back (provider.NameBack).
func namespacedIn(body []byte) map[string]nsTool {
	if !bodyHas(body, `"namespace"`) {
		return nil
	}
	// read in place: json.Unmarshal copied the whole input to keep it as
	// raw, and checked it twice, on every Codex turn to a relay (its
	// collaboration tools are a namespace)
	var q nsAsk
	if decodeJSONView(body, &q) != nil {
		return nil
	}
	var items []nsItem
	decodePart(q.Input, &items, shareRaw)
	named := map[string]nsTool{}
	add := func(space, name string) {
		if space != "" && space != liteNamespace && name != "" && provider.NameBack(space, name) {
			named[flatName(space, name)] = nsTool{Namespace: space, Name: name}
		}
	}
	for _, t := range q.Tools {
		if t.Type != "namespace" {
			continue
		}
		for _, nt := range t.Tools {
			if nt.Type == "function" {
				add(t.Name, nt.Name)
			}
		}
	}
	for _, it := range items {
		add(it.Namespace, it.Name)
	}
	if len(named) == 0 {
		return nil
	}
	return named
}

// nsAsk is what namespacedIn reads of a request.
type nsAsk struct {
	Tools []rTool         `json:"tools"`
	Input json.RawMessage `json:"input"` // a list, or the text alone
}

// nsItem is what namespacedIn reads of an input item.
type nsItem struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// nsTidy gives, in a relayed Responses reply, the model's calls to a
// namespaced function their name and namespace back. A stream's lines pass
// as they came unless one carries such a call; a reply that isn't one is
// held whole and gone through at the end.
type nsTidy struct {
	named map[string]nsTool
	// back maps a declared tool's name a ChatGPT account was given in its
	// place to the agent's own (codexRenamedIn)
	back map[string]string
	sse  bool
	buf  []byte
	// open is a stream's function calls made custom (callTo), by output
	// index, with what of the input their arguments have given
	// (customStream): their argument events go as the custom tool's input
	// events
	open map[string]*customStream
	// held is an event: line naming a call's arguments, held for the data
	// line after it, which may say another type
	held []byte
	// heldAs is the type the data line after held was given, if another
	heldAs string
	places *relayPlaces
}

func (t *nsTidy) write(b []byte) []byte {
	t.buf = append(t.buf, b...)
	if !t.sse {
		return nil
	}
	i := lineEnded(t.buf, len(b))
	if i < 0 {
		return nil
	}
	out := t.lines(t.buf[:i+1])
	t.buf = append(t.buf[:0], t.buf[i+1:]...)
	return out
}

func (t *nsTidy) flush() []byte {
	b := t.buf
	t.buf = nil
	if !t.sse {
		if out, ok := t.restore(b); ok {
			return out
		}
		return b
	}
	return append(t.lines(b), t.release()...)
}

// release is the held event: line, named for the type its data line was
// given if another, and leaves nothing held.
func (t *nsTidy) release() []byte {
	h, as := t.held, t.heldAs
	t.held, t.heldAs = nil, ""
	if h == nil || as == "" {
		return h
	}
	return []byte("event: " + as + string(h[len(bytes.TrimRight(h, "\r\n")):]))
}

func (t *nsTidy) lines(b []byte) []byte {
	if !t.carries(b) {
		return append([]byte(nil), b...)
	}
	var out []byte
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i+1], b[i+1:]
		} else {
			b = nil
		}
		body := bytes.TrimRight(line, "\r\n")
		if name, ok := bytes.CutPrefix(body, []byte("event:")); ok && t.open != nil && bodyHas(name, "function_call_arguments") {
			out = append(out, t.release()...)
			t.held = append([]byte(nil), line...)
			continue
		}
		data, ok := bytes.CutPrefix(body, []byte("data:"))
		if !ok || !t.carries(data) {
			out = append(append(out, t.release()...), line...)
			continue
		}
		t.heldAs = ""
		nb, ok := t.restore(data)
		out = append(out, t.release()...)
		if !ok {
			out = append(out, line...)
			continue
		}
		out = append(append(append(out, "data: "...), nb...), line[len(body):]...)
	}
	return out
}

// restore is an event, or a whole reply, with its namespaced calls named
// as Codex knows them, and whether there was one.
func (t *nsTidy) restore(data []byte) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var ev map[string]any
	if dec.Decode(&ev) != nil || ev == nil {
		return nil, false
	}
	changed := false
	typ, _ := ev["type"].(string)
	if typ == "response.function_call_arguments.delta" || typ == "response.function_call_arguments.done" {
		return t.argsEvent(ev, typ)
	}
	if it, _ := ev["item"].(map[string]any); t.call(it) {
		changed = true
		if t.sse && typ == "response.output_item.added" && it["type"] == "custom_tool_call" {
			if t.open == nil {
				t.open = map[string]*customStream{}
			}
			t.open[openKey(ev, it, "id")] = &customStream{}
			t.places.saw(len(t.open))
		}
	}
	if typ == "response.output_item.done" && t.open != nil {
		it, _ := ev["item"].(map[string]any)
		delete(t.open, openKey(ev, it, "id"))
	}
	res, _ := ev["response"].(map[string]any)
	if res == nil && ev["object"] == "response" {
		res = ev
	}
	if res != nil {
		out, _ := res["output"].([]any)
		for _, it := range out {
			if im, _ := it.(map[string]any); t.call(im) {
				changed = true
			}
		}
	}
	if !changed {
		return nil, false
	}
	nb, err := marshalPlain(ev)
	if err != nil {
		return nil, false
	}
	return nb, true
}

// argsEvent is a function call's arguments event, for a call made custom,
// as the custom tool's input event: a piece of the arguments as the
// piece of the input it gives, the whole as the input.
func (t *nsTidy) argsEvent(ev map[string]any, typ string) ([]byte, bool) {
	c := t.open[openKey(ev, nil, "item_id")]
	if c == nil {
		return nil, false
	}
	if typ == "response.function_call_arguments.delta" {
		d, _ := ev["delta"].(string)
		typ, ev["delta"] = "response.custom_tool_call_input.delta", c.feed(d)
	} else {
		a, _ := ev["arguments"].(string)
		delete(ev, "arguments")
		typ, ev["input"] = "response.custom_tool_call_input.done", customInput(a)
	}
	ev["type"] = typ
	nb, err := marshalPlain(ev)
	if err != nil {
		return nil, false
	}
	t.heldAs = typ
	return nb, true
}

// openKey is the key open has a stream's call under: its output index,
// else its id (it[id], or ev[id] when it is nil).
func openKey(ev, it map[string]any, id string) string {
	if n, ok := ev["output_index"].(json.Number); ok {
		return "#" + n.String()
	}
	src := ev
	if it != nil {
		src = it
	}
	s, _ := src[id].(string)
	return s
}

// carries reports whether b may hold a call restore names again: a
// function call, or a custom tool's to one renamed, or the arguments of
// a call made custom.
func (t *nsTidy) carries(b []byte) bool {
	return bodyHas(b, `"function_call"`) || t.back != nil && bodyHas(b, `"custom_tool_call"`) ||
		t.open != nil && bodyHas(b, "function_call_arguments") || t.held != nil
}

// call names a function_call to a namespaced function by its name and
// namespace, or a call to a tool renamed for a ChatGPT account by the
// agent's name, and reports whether it was one. A call whose namespace
// the upstream said itself (a vendor asked as Codex sends it, #3183)
// needs no naming, only the word which of its arguments are sealed
// (sealedArgs): Codex reads a namespaced call without the list as sealed,
// and the plain-text task would reach its subagent as ciphertext.
func (t *nsTidy) call(it map[string]any) bool {
	if it == nil || it["type"] != "function_call" && it["type"] != "custom_tool_call" {
		return false
	}
	name, _ := it["name"].(string)
	if ns, _ := it["namespace"].(string); ns != "" {
		for _, q := range t.named {
			if q.Namespace == ns && q.Name == name {
				if _, ok := it["encrypted_function_args"]; !ok {
					args, _ := it["arguments"].(string)
					if sealed, ok := sealedArgs(args); ok {
						it["encrypted_function_args"] = sealed
						return true
					}
				}
				break
			}
		}
		return false
	}
	if n, ok := t.back[name]; ok {
		it["name"] = n
		return true
	}
	if it["type"] != "function_call" {
		return false
	}
	if _, ok := t.named[name]; !ok {
		return false
	}
	callTo(it, name, t.named)
	return true
}

// sealedArgs is the encrypted_function_args a relayed call's arguments
// say: the names of those the ChatGPT backend sealed (a "gAAAAA…" token,
// nativeSealedAgentPayload), [] when none is. A relay of that backend
// (CPA, Sub2API) seals spawn_agent's, send_message's and followup_task's
// message as the backend does, but leaves the list out; given [] Codex
// handed the token to the other agent as plain text, and a subagent's
// task, or its result to its lead, arrived as ciphertext neither could
// read (brethhbbm on X, oevery and WilliamK7 on #3183). Given the names,
// Codex delivers it sealed, which the relay opens again. ok is false when
// the arguments say nothing yet (a stream's output_item.added, before
// they come) or aren't a JSON object: the call goes on as it came.
func sealedArgs(args string) ([]any, bool) {
	var a map[string]any
	if strings.TrimSpace(args) == "" || json.Unmarshal([]byte(args), &a) != nil || a == nil {
		return nil, false
	}
	sealed := []any{}
	keys := make([]string, 0, len(a))
	for k := range a {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v, _ := a[k].(string); nativeSealedAgentPayload.MatchString(v) {
			sealed = append(sealed, k)
		}
	}
	return sealed, true
}

// sealsItsOwn says p is OpenAI's own Responses API (openai.com, Azure) or a
// ChatGPT account: it answers a namespaced call's seal itself, and its
// replies go back as they came, never given the empty
// encrypted_function_args a relay's are (#3183).
func sealsItsOwn(p provider.Provider) bool {
	return accountAgent(p) == "codex" || strings.HasSuffix(p.VendorHost(), "openai.com") || p.IsAzure()
}
