package gateway

import (
	"encoding/json"
	"slices"
	"strings"
)

// What a Responses reply gives only as an item ends, or only in its last
// event (#11235, jinpwng). The API streams an item as it is made, and says
// it again, whole, in its output_item.done and in response.completed's
// output. An upstream that isn't OpenAI may say it only there, and a reply
// translated from its stream had nothing in it: a turn that ended
// tool_calls with no call, or an empty one. What no event gave before is
// given from there, once.

// deltasGiven notes which items of a kind, messages or reasoning, had their
// text given as deltas: by output_index, or by id where an event names no
// index. since is for events that name nothing, and for ids that change per
// event (#2974): a delta came after the last item of the kind was added.
type deltasGiven struct {
	any, since bool
	at         map[int]bool
	ids        map[string]bool
}

// note notes an item whose text was given.
func (g *deltasGiven) note(id string, index *int) {
	g.any = true
	switch {
	case index != nil:
		if !g.at[*index] {
			if g.at == nil {
				g.at = map[int]bool{}
			}
			g.at[*index] = true
		}
	case id != "" && !g.ids[id]:
		if g.ids == nil {
			g.ids = map[string]bool{}
		}
		g.ids[strings.Clone(id)] = true // an event's own bytes (pieceOf)
	}
}

func (g *deltasGiven) delta(id string, index *int) {
	g.since = true
	g.note(id, index)
}

func (g *deltasGiven) had(id string, index *int) bool {
	return g.since || index != nil && g.at[*index] || id != "" && g.ids[id]
}

// saidParts is the text of an item's parts of the kinds named.
func saidParts(raw json.RawMessage, kinds ...string) string {
	if len(raw) == 0 || raw[0] != '[' {
		return ""
	}
	var parts []rText
	if decodeJSON(raw, &parts) != nil {
		return ""
	}
	return joinedParts(parts, "", kinds...)
}

func joinedParts(parts []rText, sep string, kinds ...string) string {
	var some []string
	for _, p := range parts {
		if p.Text != "" && slices.Contains(kinds, p.Type) {
			some = append(some, p.Text)
		}
	}
	return strings.Join(some, sep)
}

// giveDone gives a message's or a reasoning item's text from the item
// itself, as it is done, when no delta gave it. It waits for an open call's
// end, as every event does that isn't the call's own.
func (d *responsesDecoder) giveDone(it rItem, index *int, emit func(Event)) {
	switch it.Type {
	case "message":
		if d.texts.had(it.ID, index) {
			return
		}
		if text := saidParts(it.Content, "output_text", "text"); text != "" {
			d.texts.note(it.ID, index)
			d.gave = true
			d.emitAfterCall(Event{Kind: KText, Text: text}, emit)
		}
	case "reasoning":
		began := d.thinkBegan
		d.thinkBegan = false
		if d.thoughts.had(it.ID, index) {
			return
		}
		text := joinedParts(it.Summary, "\n\n", "summary_text")
		if text == "" {
			text = saidParts(it.Content, "reasoning_text")
		}
		if text == "" {
			return
		}
		d.thoughts.note(it.ID, index)
		if !began {
			d.emitAfterCall(Event{Kind: KThinkStart, ID: it.ID}, emit)
		}
		d.emitAfterCall(Event{Kind: KThink, Text: text}, emit)
	}
}

// giveListed gives what the reply's last event lists in its output and no
// event gave: every item, when none came before it; the calls, when none
// was called, and what a call still waiting for its arguments is listed
// with; the text, when none was given and nothing was called. A call is
// given only from a reply that completed, from an item that isn't cut
// short: one that broke off is no call to run.
func (d *responsesDecoder) giveListed(data string, output []rItem, completed bool, emit func(Event)) error {
	none, called := !d.items, d.called || d.waiting.n > 0
	said := d.texts.any
	give := map[int]*rCall{}
	var waiting unlistedCalls
	if completed {
		waiting = d.unlisted()
	}
	for i, it := range output {
		switch it.Type {
		case "function_call", "custom_tool_call", "tool_search_call":
			if !completed || it.Status == "incomplete" {
				continue
			}
			if c := waiting.as(it); c != nil {
				c.listed = true
				give[i] = c
			} else if !called {
				give[i] = nil
			}
		case "message":
			if none || !said && !called {
				give[i] = nil
			}
		default:
			if none {
				give[i] = nil
			}
		}
	}
	if len(give) == 0 {
		return nil
	}
	var last struct {
		Response struct {
			Output []json.RawMessage `json:"output"`
		} `json:"response"`
	}
	if err := decodeJSON([]byte(data), &last); err != nil {
		return nil
	}
	for i, raw := range last.Response.Output {
		c, ok := give[i]
		if !ok {
			continue
		}
		line, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "output_index": i, "item": raw})
		if c == nil {
			if err := d.decode(string(line), emit); err != nil {
				return err
			}
			continue
		}
		lines, ok := d.asFunctionCall(string(line))
		if !ok {
			lines = []string{string(line)}
		}
		c.lines = append(c.lines, lines...)
		if c.name == "" {
			c.name = output[i].Name
		}
	}
	return nil
}

// unlistedCalls is the calls waiting whose items never ended, in order,
// under each one's item id and call id.
type unlistedCalls struct{ byItem, byCall map[string][]*rCall }

func (d *responsesDecoder) unlisted() (u unlistedCalls) {
	for _, c := range d.waiting.all() {
		if c.ended {
			continue
		}
		if u.byItem == nil {
			u.byItem, u.byCall = map[string][]*rCall{}, map[string][]*rCall{}
		}
		if c.itemID != "" {
			u.byItem[c.itemID] = append(u.byItem[c.itemID], c)
		}
		if c.callID != "" {
			u.byCall[c.callID] = append(u.byCall[c.callID], c)
		}
	}
	return u
}

// as is the call waiting that a listed item is, by its item id or its call
// id; nil when it is none of them. Two may share an id, so one an item was
// found for already is no other's.
func (u unlistedCalls) as(it rItem) *rCall {
	first := func(m map[string][]*rCall, id string) *rCall {
		q := m[id]
		for len(q) > 0 && q[0].listed {
			q = q[1:]
			m[id] = q
		}
		if len(q) == 0 {
			return nil
		}
		return q[0]
	}
	a, b := first(u.byItem, it.ID), first(u.byCall, it.CallID)
	if a == nil || b != nil && b.nth < a.nth {
		return b
	}
	return a
}
