package gateway

import (
	"cmp"
	"strings"
)

// A Chat client may offer a custom (free-form) tool too. Cursor's agent,
// on a model set up with an OpenAI API key and base URL of the user's
// own, edits files through ApplyPatch, a grammar tool it sends on the
// Chat route in Responses' flat shape, {"type":"custom","name":
// "ApplyPatch","format":{"type":"grammar",…}}; OpenAI's own Chat API
// names one {"type":"custom","custom":{name, description, format}}. No
// Chat API takes the flat one (OpenAI answers "Missing required
// parameter: 'tools[7].custom'") and only OpenAI the nested one, and
// readChat read neither: the tool never reached the model, so it could
// read files but never write one (Anotiaww on X).
//
// As a Responses client's (custom_tool.go), such a tool is offered as a
// function taking its input (customSchema), and a call to it goes back
// with that input as the call's arguments, the patch as written: what
// Cursor runs, as the bridges in front of Responses-only models give it
// (a custom_tool_call's input in function.arguments). The input Cursor
// sends back with the turn is read as {"input": …} (parseArgs). A
// request with one is translated, never relayed: a relay sent the tool
// as it came, to an API that takes none.

// chatCustomTool is a custom tool in a Chat request's tools, in either
// shape.
type chatCustomTool struct {
	Name        string      `json:"name,omitempty"`
	Description string      `json:"description,omitempty"`
	Format      *chatFormat `json:"format,omitempty"`
}

// chatFormat is a custom tool's format, its grammar flat as Responses
// gives it or in the grammar object of OpenAI's Chat API.
type chatFormat struct {
	Type       string `json:"type"`
	Syntax     string `json:"syntax,omitempty"`
	Definition string `json:"definition,omitempty"`
	Grammar    *struct {
		Syntax     string `json:"syntax,omitempty"`
		Definition string `json:"definition,omitempty"`
	} `json:"grammar,omitempty"`
}

// format is f as Responses names it.
func (f *chatFormat) format() *rFormat {
	if f == nil {
		return nil
	}
	r := &rFormat{Type: f.Type, Syntax: f.Syntax, Definition: f.Definition}
	if g := f.Grammar; g != nil {
		r.Syntax, r.Definition = cmp.Or(g.Syntax, r.Syntax), cmp.Or(g.Definition, r.Definition)
	}
	return r
}

// chatCustom is the custom tool t is, from its flat fields or its custom
// object, the custom object's fields first; ok is false for a tool with
// no name.
func chatCustom(flat chatCustomTool, nested *chatCustomTool) (rTool, bool) {
	t := rTool{Type: "custom", Name: flat.Name, Description: flat.Description, Format: flat.Format.format()}
	if nested != nil {
		if nested.Name != "" {
			t.Name = nested.Name
		}
		if nested.Description != "" {
			t.Description = nested.Description
		}
		if nested.Format != nil {
			t.Format = nested.Format.format()
		}
	}
	return t, strings.TrimSpace(t.Name) != ""
}

// chatHasCustomTool reports whether a Chat body offers a custom tool.
func chatHasCustomTool(body []byte) bool {
	if !bodyHas(body, `"custom"`) {
		return false
	}
	tools, found, ok := topMember(body, "tools")
	if !found || !ok || len(tools) == 0 || tools[0] != '[' {
		return false
	}
	has := false
	eachElement(tools, func(t []byte) bool {
		typ, _ := stringBytes(memberOrNil(t, "type"))
		has = string(typ) == "custom"
		return !has
	})
	return has
}

// chatCustomCall is the arguments a Chat client is given for a call with
// args to a custom tool: its free-form input, as the model wrote it.
func chatCustomCall(args string) string {
	if strings.TrimSpace(args) == "" {
		return ""
	}
	return customInput(args)
}

// chatCustomArgs streams a custom tool's call to a Chat client: the input
// read out of the arguments as they come (customStream), and, when the
// call ends, whatever of the whole input that did not give (arguments of
// another shape, which give their input only once read whole).
type chatCustomArgs struct {
	on   bool
	all  strings.Builder // the arguments as the model wrote them
	sent strings.Builder // the input given so far
	in   customStream
}

// feed reads the next piece of the arguments, giving what it adds to the
// input.
func (c *chatCustomArgs) feed(piece string) string {
	c.all.WriteString(piece)
	out := c.in.feed(piece)
	c.sent.WriteString(out)
	return out
}

// end gives the rest of the input once the arguments are whole: nothing
// when the stream gave it all.
func (c *chatCustomArgs) end() string {
	whole, sent := chatCustomCall(c.all.String()), c.sent.String()
	*c = chatCustomArgs{}
	// what the stream gave is the start of the whole, as it is read the
	// same way
	rest, _ := strings.CutPrefix(whole, sent)
	return rest
}
