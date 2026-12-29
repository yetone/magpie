package library

import (
	"encoding/json"
	"errors"
	"log"
	"strings"

	"github.com/tidwall/gjson"
)

// What of a server's own list of tools is kept, every page of it together:
// a tool may be two bytes, {}, and takes a map, and there is always a next
// page to name. The spec names nine members of a tool.
const (
	toolsMost       = 10_000
	toolMembersMost = 32
	toolsMostHeld   = 2 * messageMost
)

// toolsPageOf are the tools of one page of tools/list as they are written
// in it, toolsMost of them at most, and the cursor of the page after it.
func toolsPageOf(result json.RawMessage) (tools []json.RawMessage, next string, err error) {
	var page struct {
		Tools      json.RawMessage `json:"tools"`
		NextCursor string          `json:"nextCursor"`
	}
	if err := json.Unmarshal(result, &page); err != nil {
		return nil, "", err
	}
	list := gjson.ParseBytes(page.Tools)
	if list.Type == gjson.Null {
		// none said, or null
		return nil, page.NextCursor, nil
	}
	if !list.IsArray() {
		return nil, "", errors.New("its tools aren't a list")
	}
	list.ForEach(func(_, t gjson.Result) bool {
		tools = append(tools, json.RawMessage(t.Raw))
		return len(tools) < toolsMost
	})
	return tools, page.NextCursor, nil
}

// membersOf are the members of the JSON object raw, each its own copy:
// none when it isn't an object, or has more than most.
func membersOf(raw json.RawMessage, most int) map[string]json.RawMessage {
	o := gjson.ParseBytes(raw)
	if !o.IsObject() {
		return nil
	}
	m, more := map[string]json.RawMessage{}, false
	o.ForEach(func(name, v gjson.Result) bool {
		if more = len(m) == most; !more {
			m[strings.Clone(name.String())] = json.RawMessage(v.Raw)
		}
		return !more
	})
	if more {
		return nil
	}
	return m
}

// toolsHeld is a server's list of tools as its pages come in.
type toolsHeld struct {
	tools []map[string]json.RawMessage
	size  int
	left  toolsLeft
}

// add is the tools of one more page, and false once the list is as long as
// one may be: it ends there.
func (h *toolsHeld) add(page []json.RawMessage) bool {
	for _, raw := range page {
		if len(h.tools) == toolsMost || h.size+len(raw) > toolsMostHeld {
			log.Printf("library: %s lists more tools than are read: the first %d are taken", h.left.server, len(h.tools))
			return false
		}
		t := membersOf(raw, toolMembersMost)
		if t == nil {
			h.left.out("", errors.New("it isn't an object of a tool's members"))
			continue
		}
		h.size += len(raw)
		h.tools = append(h.tools, t)
	}
	return true
}

// toolsLeft logs the tools of a server that are left out, the first few.
type toolsLeft struct {
	server string
	n      int
}

func (l *toolsLeft) out(tool string, why error) {
	if l.n++; l.n > 10 {
		return
	}
	log.Printf("library: %s's tool %s is left out: %s", l.server, clip(tool, maxToolName), clip(strings.ToValidUTF8(why.Error(), ""), maxToolDesc))
}
