package tooldefaults

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// reader reads what the arguments of one tool take, through the schema's
// local $refs. A schema may name one part of it from many places, each of
// which names more: 12 KB of that held a core for 5 s and took 5 GB, and
// twice as many at each place sixteen times that. So what a $ref names is
// worked out once for each depth it is come to at, and left bounds what is
// read in all.
type reader struct {
	root gjson.Result
	// left is how many bytes of schema may still be read. An argument that
	// comes to more is one magpie can't tell.
	left int
	// within are the members of what a $ref goes through, by where it opens
	within map[int]map[string]gjson.Result
	known  map[at]taken
}

// at is a schema, by where it opens, and how deep it was come to: takes
// stops at a depth.
type at struct{ index, depth int }

// taken are the types and the values a schema lets through; none for what
// magpie can't tell, which is then anything.
type taken struct {
	types []string
	enum  []json.RawMessage
}

func newReader(root gjson.Result) *reader {
	return &reader{
		root:   root,
		left:   1<<20 + 64*len(root.Raw),
		within: map[int]map[string]gjson.Result{},
		known:  map[at]taken{},
	}
}

// read is whether raw may still be read, which it then counts as.
func (r *reader) read(raw string) bool {
	if r.left < 0 {
		return false
	}
	r.left -= 64 + len(raw)
	return r.left >= 0
}

// takes are the types and the values the schema s of one argument lets
// through.
func (r *reader) takes(s gjson.Result, depth int) ([]string, []json.RawMessage) {
	t := r.look(s, depth)
	if r.left < 0 {
		// it may be from half a schema
		return nil, nil
	}
	return t.types, t.enum
}

func (r *reader) look(s gjson.Result, depth int) (t taken) {
	if !s.IsObject() || depth > 8 || !r.read(s.Raw) {
		return taken{}
	}
	// the parts of it that are read, the first of each name
	var ref, typ, constant, values, any1, one, all gjson.Result
	s.ForEach(func(k, v gjson.Result) bool {
		var to *gjson.Result
		switch k.String() {
		case "$ref":
			to = &ref
		case "type":
			to = &typ
		case "const":
			to = &constant
		case "enum":
			to = &values
		case "anyOf":
			to = &any1
		case "oneOf":
			to = &one
		case "allOf":
			to = &all
		default:
			return true
		}
		if !to.Exists() {
			*to = v
		}
		return true
	})
	if ref.Exists() {
		return r.named(ref.String(), depth+1)
	}
	switch {
	case typ.Type == gjson.String:
		t.types = []string{typ.String()}
	case typ.IsArray():
		var ts set
		typ.ForEach(func(_, x gjson.Result) bool { return ts.add(x.String()) })
		t.types = ts.list()
	}
	if constant.Exists() {
		t.enum = []json.RawMessage{compact([]byte(constant.Raw))}
	} else if values.IsArray() {
		values.ForEach(func(_, x gjson.Result) bool {
			t.enum = append(t.enum, compact([]byte(x.Raw)))
			return len(t.enum) <= maxEnum
		})
	}
	for _, parts := range []gjson.Result{any1, one} {
		if !parts.Exists() || parts.Type == gjson.Null {
			continue
		}
		u, some := r.union(parts, depth+1)
		if !some {
			continue
		}
		if t.types == nil {
			t.types = u.types
		}
		if t.enum == nil {
			t.enum = u.enum
		}
	}
	// a single one is how some generators put a description beside a $ref
	if all.IsArray() && t.types == nil && t.enum == nil {
		var one gjson.Result
		n := 0
		all.ForEach(func(_, v gjson.Result) bool {
			one = v
			n++
			return n < 2
		})
		if n == 1 {
			return r.look(one, depth+1)
		}
	}
	return t
}

// named is what the part of the schema a $ref names lets through.
func (r *reader) named(ref string, depth int) taken {
	s := r.local(ref)
	if !s.IsObject() || depth > 8 {
		return taken{}
	}
	k := at{s.Index, depth}
	t, ok := r.known[k]
	if !ok {
		t = r.look(s, depth)
		r.known[k] = t
	}
	return t
}

// union is what any of parts lets through: types only when each says its
// own, values only when each but null lists its own. It reports whether
// there are any parts. Of the values one more than maxEnum are kept: Parse
// takes none of more than that.
func (r *reader) union(parts gjson.Result, depth int) (t taken, some bool) {
	var ts set
	typed, listed := true, true
	each := func(s gjson.Result) bool {
		some = true
		p := r.look(s, depth)
		if len(p.types) == 0 {
			typed = false
		}
		for _, x := range p.types {
			ts.add(x)
		}
		switch {
		case len(p.enum) > 0:
			t.enum = append(t.enum, p.enum[:min(len(p.enum), max(0, maxEnum+1-len(t.enum)))]...)
		case len(p.types) == 1 && p.types[0] == "null":
			if len(t.enum) <= maxEnum {
				t.enum = append(t.enum, json.RawMessage("null"))
			}
		default:
			listed = false
		}
		return (typed || listed) && r.left >= 0
	}
	if parts.IsArray() {
		parts.ForEach(func(_, s gjson.Result) bool { return each(s) })
	} else {
		each(parts)
	}
	if typed {
		t.types = ts.list()
	}
	if !listed {
		t.enum = nil
	}
	return t, some
}

// local is what a $ref to a part of the same schema (#/$defs/Format) is.
func (r *reader) local(ref string) gjson.Result {
	p, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return gjson.Result{}
	}
	cur := r.root
	for k := range strings.SplitSeq(p, "/") {
		if cur = r.member(cur, strings.ReplaceAll(strings.ReplaceAll(k, "~1", "/"), "~0", "~")); !cur.Exists() {
			break
		}
	}
	return cur
}

// member is what s, an object or a list, holds under name.
func (r *reader) member(s gjson.Result, name string) gjson.Result {
	list := s.IsArray()
	if !list && !s.IsObject() {
		return gjson.Result{}
	}
	in, ok := r.within[s.Index]
	if !ok {
		in = map[string]gjson.Result{}
		if r.read(s.Raw) {
			s.ForEach(func(k, v gjson.Result) bool {
				key := k.String()
				if list {
					key = strconv.Itoa(len(in))
				}
				if _, has := in[key]; !has {
					in[key] = v
				}
				return true
			})
		}
		r.within[s.Index] = in
	}
	if list && len(name) > 1 {
		// gjson, which read these before, takes 01 for 1
		if name = strings.TrimLeft(name, "0"); name == "" {
			name = "0"
		}
	}
	return in[name]
}

// maxTypes is how many types a schema may name: JSON has seven.
const maxTypes = 100

// set is a list of types, each once. One that names more than maxTypes says
// nothing.
type set struct {
	in   map[string]bool
	kept []string
}

func (s *set) add(t string) bool {
	if !s.in[t] {
		if s.in == nil {
			s.in = map[string]bool{}
		}
		s.in[t] = true
		s.kept = append(s.kept, t)
	}
	return len(s.kept) <= maxTypes
}

func (s *set) list() []string {
	if len(s.kept) > maxTypes {
		return nil
	}
	return s.kept
}
