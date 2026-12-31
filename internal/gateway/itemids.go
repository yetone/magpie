package gateway

import (
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// idTidy keeps each output item of a relayed Responses stream under the
// one id its output_item.added gave it. GitHub Copilot's /responses gives
// an item a new id in every event: the added, each delta, the done and
// response.completed's output each carry another (2026-10-19, a real
// account, gpt-5.5 with web_search). Codex starts an item by the added's
// id and finishes one by the done's, so with two ids a message was shown
// twice, once as it streamed and once finished, and a web search stayed
// started (echo_ts on Discord, once ec7f47432 relayed Codex on Copilot
// instead of translating it). An upstream whose ids already agree goes
// through as it came.
type idTidy struct {
	buf    stageBuf
	ids    map[int64]idOf // output_index → the item's id and type, as added
	places *relayPlaces
}

type idOf struct{ id, typ string }

func (t *idTidy) write(b []byte) []byte {
	t.buf.add(b)
	return tidyEvents(&t.buf, t.event)
}

func (t *idTidy) flush() []byte {
	b := t.buf.take()
	return b
}

func (t *idTidy) event(ev []byte) []byte {
	data := eventData(ev)
	var h eventHead
	if h.read(data) && !h.more {
		// a delta, most of a reply's events, names its item in item_id
		if typ := h.typed(); strings.HasSuffix(typ, ".delta") {
			was, ok := t.ids[h.get(h.out).Int()]
			if !ok || !h.out.there() || h.get(h.id).String() == was.id {
				return ev
			}
		}
	}
	if len(data) == 0 || !jsonread.ValidBytes(data) {
		return ev
	}
	// read in place: what is kept past the event is cloned (an id named
	// in each event was a copy of every event, the whole reply again)
	e := gjson.Parse(bytesStr(data))
	at := e.Get("output_index")
	switch typ := e.Get("type").String(); {
	case typ == "response.output_item.added":
		if id := e.Get("item.id").String(); id != "" && at.Exists() {
			if t.ids == nil {
				t.ids = map[int64]idOf{}
			}
			t.ids[at.Int()] = idOf{strings.Clone(id), strings.Clone(e.Get("item.type").String())}
			t.places.saw(len(t.ids))
		}
		return ev
	case typ == "response.completed" || typ == "response.incomplete" || typ == "response.failed":
		return t.ended(ev, data, e)
	case !at.Exists():
		return ev
	}
	was, ok := t.ids[at.Int()]
	if !ok {
		return ev
	}
	itemID, itemIn := e.Get("item_id"), e.Get("item.id")
	if (!itemID.Exists() || itemID.String() == was.id) && (!itemIn.Exists() || itemIn.String() == was.id) {
		return ev
	}
	var m map[string]any
	if decodeNumbers(data, &m) != nil {
		return ev
	}
	if itemID.Exists() {
		m["item_id"] = was.id
	}
	if it, _ := m["item"].(map[string]any); it != nil && itemIn.Exists() && (was.typ == "" || it["type"] == was.typ) {
		it["id"] = was.id
	}
	nb, err := marshalPlain(m)
	if err != nil {
		return ev
	}
	return withData(ev, nb)
}

// ended is the reply's last event, each item of its output under the id
// it was added with.
func (t *idTidy) ended(ev, data []byte, e gjson.Result) []byte {
	differs, i := false, int64(-1)
	// one by one: Array makes a hundred bytes of each {}
	e.Get("response.output").ForEach(func(_, it gjson.Result) bool {
		i++
		if was, ok := t.ids[i]; ok && it.Get("id").Exists() && it.Get("id").String() != was.id && (was.typ == "" || it.Get("type").String() == was.typ) {
			differs = true
		}
		return !differs
	})
	if !differs {
		return ev
	}
	var m map[string]any
	if decodeNumbers(data, &m) != nil {
		return ev
	}
	res, _ := m["response"].(map[string]any)
	out, _ := res["output"].([]any)
	for i, v := range out {
		it, _ := v.(map[string]any)
		was, ok := t.ids[int64(i)]
		if it == nil || !ok {
			continue
		}
		if _, has := it["id"]; has && (was.typ == "" || it["type"] == was.typ) {
			it["id"] = was.id
		}
	}
	nb, err := marshalPlain(m)
	if err != nil {
		return ev
	}
	return withData(ev, nb)
}
