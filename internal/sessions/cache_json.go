package sessions

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The kept index holds three of a state's parts as JSON (appendJSON):
// Claude Code's revision window, a Codex identity and moreBlob. A long
// history has about one of them a file (24,707 for 24,704), so they are
// written and read here without reflection. The bytes are json.Marshal's
// own, so an older magpie reads what this one wrote, and what isn't
// written exactly so, json.Unmarshal reads (readJSON).

// appendJSONString is s as json.Marshal has it.
func appendJSONString(b []byte, s string) ([]byte, error) {
	ascii := true
	for i := range len(s) {
		switch c := s[i]; {
		case c < ' ', c == '"', c == '\\', c == '<', c == '>', c == '&':
			return appendMarshal(b, s)
		case c >= utf8.RuneSelf:
			ascii = false
		}
	}
	if !ascii && (!utf8.ValidString(s) || strings.Contains(s, "\u2028") || strings.Contains(s, "\u2029")) {
		return appendMarshal(b, s)
	}
	b = append(b, '"')
	b = append(b, s...)
	return append(b, '"'), nil
}

func appendMarshal(b []byte, v any) ([]byte, error) {
	j, err := json.Marshal(v)
	return append(b, j...), err
}

// jsonOut writes an object's fields; err is the first one's that failed.
type jsonOut struct {
	b   []byte
	err error
}

// key starts a field: a comma when one was written before it.
func (w *jsonOut) key(k string) {
	if w.b[len(w.b)-1] != '{' {
		w.b = append(w.b, ',')
	}
	w.b = append(append(append(w.b, '"'), k...), '"', ':')
}

func (w *jsonOut) value(s string) {
	b, err := appendJSONString(w.b, s)
	w.b = b
	if w.err == nil {
		w.err = err
	}
}

func (w *jsonOut) str(k, s string) {
	w.key(k)
	w.value(s)
}

func (w *jsonOut) time(k string, t time.Time) {
	w.key(k)
	b, err := t.AppendText(append(w.b, '"'))
	if err != nil {
		w.err = err
		return
	}
	w.b = append(b, '"')
}

func (w *jsonOut) int(k string, n int) {
	w.key(k)
	w.b = strconv.AppendInt(w.b, int64(n), 10)
}

func (w *jsonOut) usage(v *claudeUsageVersion) {
	w.b = append(w.b, '{')
	w.time("at", v.At)
	w.str("model", v.Model)
	w.int("input", v.Input)
	w.int("output", v.Output)
	w.int("cache_read", v.CacheRead)
	w.int("cache_write", v.CacheWrite)
	if v.CacheWrite1h != 0 {
		w.int("cache_write_1h", v.CacheWrite1h)
	}
	w.b = append(w.b, '}')
}

// list writes the n items of a field's list.
func (w *jsonOut) list(k string, n int, item func(i int)) {
	w.key(k)
	w.b = append(w.b, '[')
	for i := range n {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		item(i)
	}
	w.b = append(w.b, ']')
}

func (w *jsonOut) contribution(m *claudeContribution) {
	w.b = append(w.b, '{')
	if m.Request != "" {
		w.str("request", m.Request)
	}
	if m.Usage != nil {
		w.key("usage")
		w.usage(m.Usage)
	}
	w.time("updated", m.Updated)
	if len(m.Previous) > 0 {
		w.list("previous", len(m.Previous), func(i int) { w.usage(&m.Previous[i]) })
	}
	if m.ReplyDay != "" {
		w.str("reply_day", m.ReplyDay)
	}
	if m.Replied {
		w.key("replied")
		w.b = append(w.b, "true"...)
	}
	if len(m.Tools) > 0 {
		w.key("tools")
		w.tools(m.Tools)
	}
	w.int("call", m.Call)
	w.time("began", m.Began)
	if len(m.Blocks) > 0 {
		w.key("blocks")
		w.blocks(m.Blocks)
	}
	w.b = append(w.b, '}')
}

// tools writes t as the map by id it was kept as, in its ids' order.
func (w *jsonOut) tools(t claudeTools) {
	byID := func(a, b claudeToolCall) int { return strings.Compare(a.ID, b.ID) }
	if !slices.IsSortedFunc(t, byID) {
		t = slices.SortedFunc(slices.Values(t), byID)
	}
	w.b = append(w.b, '{')
	for i := range t {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		w.value(t[i].ID)
		u := &t[i].Use
		w.b = append(w.b, ':', '{')
		w.time("at", u.At)
		w.time("updated", u.Updated)
		w.str("Name", u.Name)
		w.str("Skill", u.Skill)
		if len(u.Previous) > 0 {
			w.list("previous", len(u.Previous), func(i int) {
				w.b = append(w.b, '{')
				w.str("Name", u.Previous[i].Name)
				w.str("Skill", u.Previous[i].Skill)
				w.b = append(w.b, '}')
			})
		}
		w.b = append(w.b, '}')
	}
	w.b = append(w.b, '}')
}

// blocks writes l as the set by id it was kept as, in its ids' order.
func (w *jsonOut) blocks(l claudeBlockIDs) {
	if !slices.IsSorted(l) {
		l = slices.Sorted(slices.Values(l))
	}
	w.b = append(w.b, '{')
	for i, id := range l {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		w.value(id)
		w.b = append(w.b, ":true"...)
	}
	w.b = append(w.b, '}')
}

// appendJSON is r's window as MarshalJSON had it: a list of its entries,
// null when it has none.
func (r *claudeUsageState) appendJSON(b []byte) ([]byte, error) {
	if r.oldest == nil {
		return append(b, "null"...), nil
	}
	w := jsonOut{b: append(b, '[')}
	for m := r.oldest; m != nil; m = m.newer {
		if m != r.oldest {
			w.b = append(w.b, ',')
		}
		w.b = append(w.b, '{')
		w.str("key", m.key)
		w.key("m")
		w.contribution(m)
		w.b = append(w.b, '}')
	}
	w.b = append(w.b, ']')
	return w.b, w.err
}

func (id *CodexIdentity) appendJSON(b []byte) ([]byte, error) {
	w := jsonOut{b: append(b, '{')}
	w.str("id", id.ID)
	w.str("role", id.Role)
	if id.ParentSession != "" {
		w.str("parent_session", id.ParentSession)
	}
	if id.RootSession != "" {
		w.str("root_session", id.RootSession)
	}
	w.b = append(w.b, '}')
	return w.b, w.err
}

// appendJSON is m's own fields when it has no StateMore, which few files'
// have and json.Marshal writes.
func (m moreBlob) appendJSON(b []byte) ([]byte, error) {
	if m.StateMore != nil {
		return appendMarshal(b, m)
	}
	w := jsonOut{b: append(b, '{')}
	if m.Task != "" {
		w.str("task", m.Task)
	}
	if m.TaskRead {
		w.key("task_read")
		w.b = append(w.b, "true"...)
	}
	if s := m.SubMeta; s != nil {
		w.key("sub_meta")
		w.b = append(w.b, '{')
		w.str("agentType", s.AgentType)
		w.str("description", s.Description)
		w.str("parentAgentId", s.ParentAgentID)
		w.b = append(w.b, '}')
	}
	w.b = append(w.b, '}')
	return w.b, w.err
}

// jsonIn reads what the above write, its fields in the order they are
// written. Anything else (another field or order, null, a space) leaves it
// bad, and json.Unmarshal reads the value instead.
type jsonIn struct {
	r   *reader // for the strings many states repeat
	b   []byte
	bad bool
}

// lit reads s when it is what comes next.
func (j *jsonIn) lit(s string) bool {
	if len(j.b) < len(s) || string(j.b[:len(s)]) != s {
		return false
	}
	j.b = j.b[len(s):]
	return true
}

func (j *jsonIn) must(s string) {
	if !j.lit(s) {
		j.bad = true
	}
}

// field reads `"k":`, and the comma before it unless it is its object's
// first, when that is what comes next.
func (j *jsonIn) field(first *bool, k string) bool {
	b := j.b
	if !*first {
		if len(b) == 0 || b[0] != ',' {
			return false
		}
		b = b[1:]
	}
	if len(b) < len(k)+3 || b[0] != '"' || string(b[1:len(k)+1]) != k || b[len(k)+1] != '"' || b[len(k)+2] != ':' {
		return false
	}
	j.b, *first = b[len(k)+3:], false
	return true
}

// need is field for one always written.
func (j *jsonIn) need(first *bool, k string) {
	if !j.field(first, k) {
		j.bad = true
	}
}

// raw is the bytes between a string's quotes, and whether they are the
// string itself; false when it has escapes.
func (j *jsonIn) raw() ([]byte, bool) {
	if j.bad || len(j.b) == 0 || j.b[0] != '"' {
		j.bad = true
		return nil, true
	}
	b := j.b[1:]
	end := bytes.IndexByte(b, '"')
	plain, ascii := true, true
	for i := 0; i < end; i++ {
		switch c := b[i]; {
		case c == '\\':
			// the quote after a backslash is not the end
			plain = false
			if i++; i == end {
				next := bytes.IndexByte(b[end+1:], '"')
				if next < 0 {
					end = -1
				} else {
					end += 1 + next
				}
			}
		case c < ' ':
			end = -1
		case c >= utf8.RuneSelf:
			ascii = false
		}
	}
	if end < 0 || !ascii && !utf8.Valid(b[:end]) {
		j.bad = true
		return nil, true
	}
	j.b = b[end+1:]
	return b[:end], plain
}

func (j *jsonIn) str() string {
	from := j.b
	b, plain := j.raw()
	if plain {
		return string(b)
	}
	var s string
	if json.Unmarshal(from[:len(b)+2], &s) != nil {
		j.bad = true
	}
	return s
}

// name is str for a string many states repeat, held once.
func (j *jsonIn) name() string {
	from := j.b
	b, plain := j.raw()
	if plain {
		return j.r.shared(b)
	}
	j.b = from
	return j.r.shared([]byte(j.str()))
}

func (j *jsonIn) time() time.Time {
	from := j.b
	b, plain := j.raw()
	var t time.Time
	if !plain || j.bad || t.UnmarshalJSON(from[:len(b)+2]) != nil {
		j.bad = true
	}
	return t
}

func (j *jsonIn) int() int {
	neg := j.lit("-")
	n, i := 0, 0
	for ; i < len(j.b) && '0' <= j.b[i] && j.b[i] <= '9'; i++ {
		if n > (math.MaxInt-9)/10 {
			j.bad = true
			return 0
		}
		n = n*10 + int(j.b[i]-'0')
	}
	if i == 0 || i > 1 && j.b[0] == '0' {
		j.bad = true
	}
	j.b = j.b[i:]
	if neg {
		return -n
	}
	return n
}

func (j *jsonIn) usage() (v claudeUsageVersion) {
	j.must("{")
	first := true
	j.need(&first, "at")
	v.At = j.time()
	j.need(&first, "model")
	v.Model = j.name()
	j.need(&first, "input")
	v.Input = j.int()
	j.need(&first, "output")
	v.Output = j.int()
	j.need(&first, "cache_read")
	v.CacheRead = j.int()
	j.need(&first, "cache_write")
	v.CacheWrite = j.int()
	if j.field(&first, "cache_write_1h") {
		v.CacheWrite1h = j.int()
	}
	j.must("}")
	return v
}

// list reads a list's items, at least one.
func (j *jsonIn) list(item func()) {
	j.must("[")
	for !j.bad {
		item()
		if !j.lit(",") {
			break
		}
	}
	j.must("]")
}

// ids reads an object's fields, at least one, each an id after the last's:
// a map's keys as json.Marshal writes them.
func (j *jsonIn) ids(item func(id string)) {
	j.must("{")
	last := ""
	for n := 0; !j.bad; n++ {
		id := j.str()
		if n > 0 && id <= last {
			j.bad = true
		}
		last = id
		j.must(":")
		item(id)
		if !j.lit(",") {
			break
		}
	}
	j.must("}")
}

// done is whether all of it was read as written.
func (j *jsonIn) done() bool { return !j.bad && len(j.b) == 0 }

func (j *jsonIn) identity() *CodexIdentity {
	id := &CodexIdentity{}
	j.must("{")
	first := true
	j.need(&first, "id")
	if b, plain := j.raw(); plain && !j.bad {
		id.ID = sameString(j.r.id, b)
	} else {
		j.bad = true
	}
	j.need(&first, "role")
	id.Role = j.name()
	if j.field(&first, "parent_session") {
		id.ParentSession = j.name()
	}
	if j.field(&first, "root_session") {
		id.RootSession = j.name()
	}
	j.must("}")
	return id
}

func (j *jsonIn) more() (m moreBlob) {
	j.must("{")
	first := true
	if j.field(&first, "task") {
		m.Task = j.str()
	}
	if j.field(&first, "task_read") {
		j.must("true")
		m.TaskRead = true
	}
	if j.field(&first, "sub_meta") {
		m.SubMeta = &ccSubMeta{}
		j.must("{")
		first := true
		j.need(&first, "agentType")
		m.SubMeta.AgentType = j.name()
		j.need(&first, "description")
		m.SubMeta.Description = j.str()
		j.need(&first, "parentAgentId")
		m.SubMeta.ParentAgentID = j.name()
		j.must("}")
	}
	j.must("}")
	return m
}

// arena gives out copies of short lists cut from longer ones: a window's
// few hundred contributions have a list or two each.
type arena[E any] struct{ room []E }

// add is l copied. The copy has no room past its end, so to append to it
// is to move it, not to write over the next one.
func (a *arena[E]) add(l ...E) []E {
	if len(l) == 0 {
		return nil
	}
	if cap(a.room)-len(a.room) < len(l) {
		a.room = make([]E, 0, max(32, len(l)))
	}
	n := len(a.room)
	a.room = append(a.room, l...)
	return a.room[n:len(a.room):len(a.room)]
}

// claudeArenas are what a window's contributions are cut from.
type claudeArenas struct {
	ms arena[claudeContribution]
	us arena[claudeUsageVersion]
	ts arena[claudeToolCall]
	bs arena[string]
}

func (j *jsonIn) window() *claudeUsageState {
	r := &claudeUsageState{Messages: map[string]*claudeContribution{}}
	var (
		a        claudeArenas
		previous []claudeUsageVersion
		tools    []claudeToolCall
		blocks   []string
	)
	j.list(func() {
		j.must("{")
		first := true
		j.need(&first, "key")
		key := j.str()
		j.need(&first, "m")
		m := &a.ms.add(claudeContribution{})[0]
		first = true
		j.must("{")
		if j.field(&first, "request") {
			m.Request = j.str()
		}
		if j.field(&first, "usage") {
			m.Usage = &a.us.add(j.usage())[0]
		}
		j.need(&first, "updated")
		m.Updated = j.time()
		if j.field(&first, "previous") {
			previous = previous[:0]
			j.list(func() { previous = append(previous, j.usage()) })
			m.Previous = a.us.add(previous...)
		}
		if j.field(&first, "reply_day") {
			m.ReplyDay = j.name()
		}
		if j.field(&first, "replied") {
			j.must("true")
			m.Replied = true
		}
		if j.field(&first, "tools") {
			tools = tools[:0]
			j.ids(func(id string) { tools = append(tools, claudeToolCall{id, j.tool()}) })
			m.Tools = a.ts.add(tools...)
		}
		j.need(&first, "call")
		m.Call = j.int()
		j.need(&first, "began")
		m.Began = j.time()
		if j.field(&first, "blocks") {
			blocks = blocks[:0]
			j.ids(func(id string) {
				j.must("true")
				blocks = append(blocks, id)
			})
			m.Blocks = a.bs.add(blocks...)
		}
		j.must("}")
		j.must("}")
		if !j.bad {
			r.put(key, m)
		}
	})
	return r
}

func (j *jsonIn) tool() (u claudeToolUsage) {
	j.must("{")
	first := true
	j.need(&first, "at")
	u.At = j.time()
	j.need(&first, "updated")
	u.Updated = j.time()
	j.need(&first, "Name")
	u.Name = j.name()
	j.need(&first, "Skill")
	u.Skill = j.name()
	if j.field(&first, "previous") {
		j.list(func() {
			var v claudeToolVersion
			first := true
			j.must("{")
			j.need(&first, "Name")
			v.Name = j.name()
			j.need(&first, "Skill")
			v.Skill = j.name()
			j.must("}")
			u.Previous = append(u.Previous, v)
		})
	}
	j.must("}")
	return u
}

// sameString is b as a string: s when it is the same, or the part of s it
// is, so an id a file's name holds isn't held again.
func sameString(s string, b []byte) string {
	if len(b) == 0 {
		return ""
	}
	for i := len(s) - len(b); i >= 0; i-- {
		if s[i] == b[0] && s[i:i+len(b)] == string(b) {
			return s[i : i+len(b)]
		}
	}
	return string(b)
}
