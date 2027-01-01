package gateway

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// An allowed_tools choice holds a request to some of the tools it declares:
// Responses' {"type":"allowed_tools","mode":"auto","tools":[{"type":
// "function","name":"a"}]}, and Chat's with the two in an allowed_tools
// object, each name nested in its function. The tools stay declared so the
// prompt cache isn't lost, and the ones left out must not be called. Only
// OpenAI is known to read it; read as no choice at all, every tool is the
// model's to call, the ones the client held back among them (#12146).

// allowedList is such a choice, whichever shape it came in.
type allowedList struct {
	Mode  string        `json:"mode"`
	Tools []allowedItem `json:"tools"`
}

type allowedItem struct {
	Type      string     `json:"type"`
	Name      string     `json:"name"`
	Function  nestedName `json:"function"`
	Custom    nestedName `json:"custom"`
	Namespace string     `json:"namespace"`
	Server    string     `json:"server_label"`
}

// named is the name of the function or custom tool t is, as magpie lists
// it, or "" for a hosted tool.
func (t allowedItem) named() string {
	if t.Type != "" && t.Type != "function" && t.Type != "custom" {
		return ""
	}
	name := cmp.Or(t.Name, t.Function.Name, t.Custom.Name)
	if name != "" && t.Namespace != "" {
		return flatName(t.Namespace, name)
	}
	return name
}

// allowedToolsOf reads a tool_choice's list of allowed tools; ok is false
// for any other choice. A list that can't be read is an error, never a
// request free to call everything.
func allowedToolsOf(choice json.RawMessage) (a allowedList, ok bool, err error) {
	var o struct {
		Type    string          `json:"type"`
		Allowed json.RawMessage `json:"allowed_tools"`
	}
	if decodeJSON(choice, &o) != nil || o.Type != "allowed_tools" {
		return a, false, nil
	}
	if len(o.Allowed) > 0 && string(o.Allowed) != "null" {
		choice = o.Allowed
	}
	if err := decodeJSON(choice, &a); err != nil {
		return a, true, fmt.Errorf("invalid allowed_tools: %w", err)
	}
	if a.Mode != "auto" && a.Mode != "required" {
		return a, true, fmt.Errorf("invalid allowed_tools mode %q", a.Mode)
	}
	return a, true, nil
}

// lists says what the list holds: the names of its functions and custom
// tools, and its hosted tools' types.
func (a allowedList) lists() (names, hosted map[string]bool) {
	names, hosted = make(map[string]bool, len(a.Tools)), map[string]bool{}
	for _, t := range a.Tools {
		if name := t.named(); name != "" {
			names[name] = true
		} else if t.Type != "" {
			hosted[hostedKey(t.Type, t.Server)] = true
		}
	}
	return names, hosted
}

// hostedKey is a hosted tool as a list and a declaration both name it:
// web search under any of its dated types, and an MCP server by its label.
func hostedKey(typ, server string) string {
	if strings.HasPrefix(typ, "web_search") {
		return "web_search"
	}
	if typ == "mcp" {
		return typ + "\x00" + server
	}
	return typ
}

// narrow holds r to the list: its tools, those it maps back to another
// API's, and the hosted ones. The choice left is the list's mode.
func (a allowedList) narrow(r *Request) {
	names, hosted := a.lists()
	r.ToolChoice, r.Listed = a.Mode, true
	var tools []Tool
	for _, t := range r.Tools {
		if names[t.Name] {
			tools = append(tools, t)
		}
	}
	r.Tools = tools
	for name := range r.Namespaced {
		if !names[name] {
			delete(r.Namespaced, name)
		}
	}
	r.WebSearch = r.WebSearch && hosted["web_search"]
	r.GoogleTools = nil // no list has a name for one
}

// readsAllowedTools is whether p's API is known to hold the model to an
// allowed_tools list itself: OpenAI's, Azure's and the ChatGPT backend's.
// They get it as it came, which keeps the prompt's cache.
func readsAllowedTools(p provider.Provider) bool {
	if p.IsPlugin() {
		return false
	}
	if p.Account != nil {
		return p.Account.Agent == "codex"
	}
	h := p.VendorHost()
	return p.IsAzure() || h == "api.openai.com" || strings.HasSuffix(h, ".api.openai.com")
}

// allowedAsTools is a relayed request for p that holds the model to a list
// of its tools, offering only those: many vendors pass over a choice they
// don't know, and a plugin reads the words and a named function alone. A
// list that can't be read goes as it came, for the vendor to turn away.
func allowedAsTools(p provider.Provider, body []byte) []byte {
	if !bodyHas(body, `"allowed_tools"`) || readsAllowedTools(p) {
		return body
	}
	a, ok, err := allowedToolsOf(json.RawMessage(topGet(body, "tool_choice").Raw))
	if !ok || err != nil {
		return body
	}
	names, hosted := a.lists()
	kept := []json.RawMessage{}
	for _, t := range topGet(body, "tools").Array() {
		if raw := allowedDeclared(t, "", names, hosted); raw != nil {
			kept = append(kept, raw)
		}
	}
	if len(kept) == 0 {
		return withoutFields(body, "tools", "tool_choice", "parallel_tool_calls")
	}
	if a.Mode == "auto" && addsOwnTools(p) {
		// the list stays the choice, for the plugin to see there is one
		return withFields(body, map[string]any{"tools": kept})
	}
	return withFields(body, map[string]any{"tools": kept, "tool_choice": a.Mode})
}

// addsOwnTools is whether p is a plugin that offers the model a tool of its
// own beside the client's: Grok's, whose x_search goes on a request with no
// choice or "auto" and never on one with an allowed_tools list, which the
// plugin reads and then leaves out before Grok (#3153).
func addsOwnTools(p provider.Provider) bool { return p.PluginProvider() == "grok" }

// listedChoice is a request built for p's Responses API from r, saying that
// the client held the model to the tools in it when p adds its own.
func listedChoice(p provider.Provider, r *Request, body []byte) []byte {
	if !r.Listed || r.ToolChoice != "auto" || len(r.Tools) == 0 || !addsOwnTools(p) {
		return body
	}
	tools := make([]any, len(r.Tools))
	for i, t := range r.Tools {
		tools[i] = map[string]string{"type": "function", "name": t.Name}
	}
	return withFields(body, map[string]any{"tool_choice": map[string]any{"type": "allowed_tools", "mode": "auto", "tools": tools}})
}

// allowedDeclared is the declared tool t as far as the list has it: itself,
// a namespace with the tools of it that are listed, or nil.
func allowedDeclared(t gjson.Result, namespace string, names, hosted map[string]bool) json.RawMessage {
	typ := t.Get("type").String()
	switch typ {
	case "", "function", "custom":
		name := cmp.Or(t.Get("function.name").String(), t.Get("custom.name").String(), t.Get("name").String())
		if name != "" && namespace != "" {
			name = flatName(namespace, name)
		}
		if name == "" || !names[name] {
			return nil
		}
		return json.RawMessage(t.Raw)
	case "namespace":
		kept := []json.RawMessage{}
		for _, in := range t.Get("tools").Array() {
			if raw := allowedDeclared(in, t.Get("name").String(), names, hosted); raw != nil {
				kept = append(kept, raw)
			}
		}
		if len(kept) == 0 {
			return nil
		}
		return withFields([]byte(t.Raw), map[string]any{"tools": kept})
	}
	if !hosted[hostedKey(typ, t.Get("server_label").String())] {
		return nil
	}
	return json.RawMessage(t.Raw)
}

// chatAllowedTools is an allowed_tools choice in Chat's shape, the list in
// an object of its own and each name nested as its declaration's is; raw as
// it came when it is so already, or can't be read.
func chatAllowedTools(raw json.RawMessage) json.RawMessage {
	a, ok, err := allowedToolsOf(raw)
	if !ok || err != nil || gjson.GetBytes(raw, "allowed_tools").IsObject() {
		return raw
	}
	tools := []any{}
	for _, t := range a.Tools {
		name := t.named()
		switch {
		case name == "" && t.Type != "":
			hosted := map[string]string{"type": t.Type}
			if t.Server != "" {
				hosted["server_label"] = t.Server
			}
			tools = append(tools, hosted)
		case name != "" && t.Type == "custom":
			tools = append(tools, map[string]any{"type": "custom", "custom": map[string]string{"name": name}})
		case name != "":
			tools = append(tools, map[string]any{"type": "function", "function": map[string]string{"name": name}})
		}
	}
	return rcJSON(map[string]any{"type": "allowed_tools", "allowed_tools": map[string]any{"mode": a.Mode, "tools": tools}})
}
