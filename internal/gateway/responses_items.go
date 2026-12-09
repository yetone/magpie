package gateway

import (
	"encoding/json"
	"strconv"
	"strings"
)

// The output items a Responses upstream can answer with, and what a
// translated reply does with each. A call left out of a translated reply
// was a turn Codex read as done: the upstream's apply_patch, a
// custom_tool_call, never reached it, response.completed did, and Codex
// stopped with the patch unwritten (Axel Burks on Discord, 0.1.6012: a
// vendor's model through a plugin, translated for Codex's web_search).
// Every kind is given, or left out on purpose; a call the client would
// run that magpie can't give it ends the reply with an error, never as a
// reply with nothing more to do.
type itemFate int

const (
	// itemGiven: the client is given it (text, reasoning, a call, a search)
	itemGiven itemFate = iota + 1
	// itemServer: a tool the upstream ran itself; what it found is in
	// what the model says after it
	itemServer
	// itemClientOnly: a call of a tool the client runs that magpie
	// translates for no client (OpenAI's own local shell and computer
	// tools, an MCP approval): left out, the turn would end unrun
	itemClientOnly
)

// responsesItemFate is the fate of every output item kind the decoder
// knows. One not here is an upstream's own, assumed to have run there;
// a reply of nothing else ends with an error rather than as an empty one.
var responsesItemFate = map[string]itemFate{
	"message":               itemGiven,
	"reasoning":             itemGiven,
	"function_call":         itemGiven,
	"custom_tool_call":      itemGiven, // as a function_call taking {"input"} (asFunctionCall)
	"tool_search_call":      itemGiven, // Codex's own search, run by Codex; a server's is itemServer
	"web_search_call":       itemGiven, // as the search it ran (KSearch)
	"tool_search_output":    itemServer,
	"file_search_call":      itemServer,
	"code_interpreter_call": itemServer,
	"image_generation_call": itemServer,
	"mcp_call":              itemServer,
	"mcp_list_tools":        itemServer,
	"x_search_call":         itemServer, // xAI's
	"compaction":            itemServer,
	"local_shell_call":      itemClientOnly,
	"shell_call":            itemClientOnly,
	"apply_patch_call":      itemClientOnly,
	"computer_call":         itemClientOnly,
	"mcp_approval_request":  itemClientOnly,
}

// customCall is a custom_tool_call the upstream is streaming, given on as
// a function_call: its input so far, and whether the head of its
// arguments ({"input":") went out.
type customCall struct {
	itemID string
	index  *int
	input  strings.Builder
	begun  bool
}

// customArgsHead is how a custom call's arguments begin, as the request
// offered the tool (customSchema): its input, as a JSON string, is what
// follows.
const customArgsHead = `{"input":"`

// jsonInner is s as it is inside a JSON string, without the quotes: the
// pieces of a text, each so, make the text so, cut where they are cut.
func jsonInner(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// customArgs is a custom call's whole input as the arguments of the
// function it was offered as.
func customArgs(input string) string {
	return customArgsHead + jsonInner(input) + `"}`
}

// asFunctionCall is data, an event of a Responses stream, as the
// function_call events the decoder reads, when it is of a
// custom_tool_call or of Codex's tool_search_call: an upstream that knows
// those (one that serves Codex's apply_patch as OpenAI does, through a
// plugin) answers with them though the request offered functions. A
// custom call's input becomes its arguments, {"input":"…"}, streamed as
// it streams; the encoder gives a Codex client back the custom_tool_call
// it ran (callTo), and any other client the function it was offered. ok
// is false for every other event, which goes on as it came; ok with no
// lines is an event read and done with.
func (d *responsesDecoder) asFunctionCall(data string) (lines []string, ok bool) {
	if !strings.Contains(data, "custom_tool_call") && !strings.Contains(data, "tool_search_call") {
		return nil, false
	}
	var ev struct {
		Type        string `json:"type"`
		ItemID      string `json:"item_id"`
		OutputIndex *int   `json:"output_index"`
		Delta       string `json:"delta"`
		Input       string `json:"input"`
		Item        struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			CallID    string          `json:"call_id"`
			Name      string          `json:"name"`
			Namespace string          `json:"namespace"`
			Input     string          `json:"input"`
			Arguments json.RawMessage `json:"arguments"`
			Execution string          `json:"execution"`
			Status    string          `json:"status"`
		} `json:"item"`
	}
	if decodeJSON([]byte(data), &ev) != nil {
		return nil, false
	}
	line := func(typ string, fields map[string]any) string {
		fields["type"] = typ
		if ev.OutputIndex != nil {
			fields["output_index"] = *ev.OutputIndex
		}
		b, _ := json.Marshal(fields)
		return string(b)
	}
	item := func(args string) map[string]any {
		it := ev.Item
		name := it.Name
		if it.Namespace != "" {
			name = flatName(it.Namespace, it.Name)
		}
		if it.Type == "tool_search_call" {
			name = toolSearch
		}
		m := map[string]any{"type": "function_call", "call_id": it.CallID, "name": name, "arguments": args}
		if it.ID != "" {
			m["id"] = it.ID
		}
		if it.Status != "" {
			m["status"] = it.Status
		}
		return m
	}
	switch ev.Type {
	case "response.output_item.added", "response.output_item.done":
		switch {
		case ev.Item.Type == "custom_tool_call":
			c := d.customOf(ev.Item.ID, ev.OutputIndex)
			if ev.Type == "response.output_item.added" {
				if c == nil {
					c = &customCall{itemID: ev.Item.ID, index: ev.OutputIndex}
					d.customs = append(d.customs, c)
				}
				lines = append(lines, line(ev.Type, map[string]any{"item": item("")}))
				if ev.Item.Input != "" {
					lines = append(lines, d.customDelta(c, ev.Item.Input))
				}
				return lines, true
			}
			input := ev.Item.Input
			if c != nil {
				if input == "" {
					input = c.input.String()
				}
				d.dropCustom(c)
			}
			return []string{line(ev.Type, map[string]any{"item": item(customArgs(input))})}, true
		case ev.Item.Type == "tool_search_call" && ev.Item.Execution != "server":
			args := ""
			if ev.Type == "response.output_item.done" {
				args = string(rArgsOf(ev.Item.Arguments))
			}
			return []string{line(ev.Type, map[string]any{"item": item(args)})}, true
		}
	case "response.custom_tool_call_input.delta":
		c := d.customOf(ev.ItemID, ev.OutputIndex)
		if c == nil || ev.Delta == "" {
			return nil, true
		}
		return []string{d.customDelta(c, ev.Delta)}, true
	case "response.custom_tool_call_input.done":
		c := d.customOf(ev.ItemID, ev.OutputIndex)
		if c == nil {
			return nil, true
		}
		input := ev.Input
		if input == "" {
			input = c.input.String()
		}
		return []string{line("response.function_call_arguments.done", map[string]any{"item_id": c.itemID, "arguments": customArgs(input)})}, true
	}
	return nil, false
}

// customDelta is a piece of c's input as its arguments' delta.
func (d *responsesDecoder) customDelta(c *customCall, piece string) string {
	c.input.WriteString(piece)
	delta := jsonInner(piece)
	if !c.begun {
		c.begun = true
		delta = customArgsHead + delta
	}
	fields := map[string]any{"type": "response.function_call_arguments.delta", "item_id": c.itemID, "delta": delta}
	if c.index != nil {
		fields["output_index"] = *c.index
	}
	b, _ := json.Marshal(fields)
	return string(b)
}

// customOf is the custom call an event names, by item_id, else by
// output_index (an upstream whose ids change per event, as Copilot's do,
// #2974), else the one open when the event names neither.
func (d *responsesDecoder) customOf(itemID string, index *int) *customCall {
	for _, c := range d.customs {
		if itemID != "" && c.itemID == itemID {
			return c
		}
	}
	for _, c := range d.customs {
		if index != nil && c.index != nil && *c.index == *index {
			return c
		}
	}
	if itemID == "" && index == nil && len(d.customs) == 1 {
		return d.customs[0]
	}
	return nil
}

func (d *responsesDecoder) dropCustom(c *customCall) {
	for i, o := range d.customs {
		if o == c {
			d.customs = append(d.customs[:i], d.customs[i+1:]...)
			return
		}
	}
}

// rArgsOf is a call's arguments as a function_call's string: a string
// as it is, an object (a tool_search_call's) as its JSON.
func rArgsOf(raw json.RawMessage) rArgs {
	var a rArgs
	if len(raw) > 0 {
		a.UnmarshalJSON(raw)
	}
	return a
}

// noteItem notes an output item the reply had, by its fate: one left out
// that the client had to run, or one of a kind magpie doesn't know.
func (d *responsesDecoder) noteItem(typ string) {
	switch responsesItemFate[typ] {
	case itemGiven, itemServer:
	case itemClientOnly:
		d.dropped = append(d.dropped, typ)
	default:
		if typ != "" {
			d.unknown = append(d.unknown, typ)
		}
	}
}

// unrun is why a reply that is otherwise whole can't end as one: a call
// the client had to run was left out, or the reply was only items magpie
// can't give. "" when it can.
func (d *responsesDecoder) unrun() string {
	if len(d.dropped) > 0 {
		return "the model called " + kindsSaid(d.dropped) + ", which magpie can't hand to this client; the turn would end with the call never run"
	}
	if len(d.unknown) > 0 && !d.gave {
		return "the model answered with " + kindsSaid(d.unknown) + " alone, which magpie can't hand to this client"
	}
	return ""
}

func kindsSaid(kinds []string) string {
	seen := map[string]int{}
	var order []string
	for _, k := range kinds {
		if seen[k] == 0 {
			order = append(order, k)
		}
		seen[k]++
	}
	var parts []string
	for _, k := range order {
		if seen[k] > 1 {
			parts = append(parts, k+" ×"+strconv.Itoa(seen[k]))
		} else {
			parts = append(parts, k)
		}
	}
	return strings.Join(parts, ", ")
}
