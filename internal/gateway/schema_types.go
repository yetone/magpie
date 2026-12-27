package gateway

import (
	"math/bits"
	"net/url"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// schemaWork bounds how much of a request's tool schemas one step reads, in
// bytes, for all of its tools together. A schema may name itself, or name
// one part of it from many places, so what a step reads isn't bounded by
// the request's size: 1.4 KB of $defs, each naming the next six times, held
// a core for 37 s, and one level more takes six times that. A schema nested
// n deep is read n times over too. A step that has read this much leaves
// the rest as the client sent it. The bound is far above what the tools
// agents send come to, and grows with the request.
type schemaWork struct{ left int }

func newSchemaWork(body []byte) *schemaWork {
	return &schemaWork{left: 64<<20 + 32*len(body)}
}

// take is whether raw may still be read, which it then counts as.
func (w *schemaWork) take(raw string) bool {
	if w.left < 0 {
		return false
	}
	w.left -= 64 + len(raw)
	return w.left >= 0
}

// out is whether the step has read all it may: what it worked out last may
// be from half a schema.
func (w *schemaWork) out() bool { return w.left < 0 }

// schemaReader reads the types one tool's schema says, through its local
// $refs. What a $ref names is worked out once.
type schemaReader struct {
	root   gjson.Result
	work   *schemaWork
	refs   map[string]gjson.Result         // what a $ref names
	ends   map[string]gjson.Result         // where a chain of them ends
	within map[int]map[string]gjson.Result // the members of what a $ref goes through, by where it opens
	types  map[typesAt]typeSet             // the types of what a $ref names
}

// typesAt is a schema, by where it opens, and how deep it was come to:
// typesOf stops at a depth.
type typesAt struct{ at, depth int }

func newSchemaReader(root gjson.Result, w *schemaWork) *schemaReader {
	return &schemaReader{
		root:   root,
		work:   w,
		refs:   map[string]gjson.Result{},
		ends:   map[string]gjson.Result{},
		within: map[int]map[string]gjson.Result{},
		types:  map[typesAt]typeSet{},
	}
}

// target is the schema a local $ref ("#", "#/$defs/x") names in the root.
func (r *schemaReader) target(ref string) (gjson.Result, bool) {
	t, ok := r.refs[ref]
	if !ok {
		t = r.find(ref)
		r.refs[ref] = t
	}
	return t, t.Exists()
}

func (r *schemaReader) find(ref string) gjson.Result {
	if ref != "#" && !strings.HasPrefix(ref, "#/") {
		return gjson.Result{}
	}
	cur := r.root
	for rest := ref[1:]; rest != "" && cur.Exists(); {
		tok := rest[1:]
		if i := strings.IndexByte(tok, '/'); i >= 0 {
			tok, rest = tok[:i], tok[i:]
		} else {
			rest = ""
		}
		tok = strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
		if u, err := url.PathUnescape(tok); err == nil {
			tok = u
		}
		cur = r.member(cur, tok)
	}
	return cur
}

// member is what s, an object or an array, holds under name.
func (r *schemaReader) member(s gjson.Result, name string) gjson.Result {
	list := s.IsArray()
	if !list && !s.IsObject() {
		return gjson.Result{}
	}
	in, ok := r.within[s.Index]
	if !ok {
		in = map[string]gjson.Result{}
		if r.work.take(s.Raw) {
			n := 0
			s.ForEach(func(key, v gjson.Result) bool {
				k := key.String()
				if list {
					k = strconv.Itoa(n)
					n++
				}
				if _, has := in[k]; !has {
					in[k] = v
				}
				return true
			})
		}
		r.within[s.Index] = in
	}
	if list && len(name) > 1 {
		if name = strings.TrimLeft(name, "0"); name == "" {
			name = "0"
		}
	}
	return in[name]
}

// end is the schema the chain of $refs from ref ends at; false for a chain
// that ends at a ref to nowhere, or never ends.
func (r *schemaReader) end(ref string) (gjson.Result, bool) {
	t, ok := r.ends[ref]
	if !ok {
		t = r.follow(ref)
		r.ends[ref] = t
	}
	return t, t.Exists()
}

func (r *schemaReader) follow(ref string) gjson.Result {
	t, ok := r.target(ref)
	for i := 0; ok; i++ {
		if !r.work.take(t.Raw) {
			return gjson.Result{}
		}
		next := t.Get(`\$ref`)
		if next.Type != gjson.String {
			return t
		}
		if i > 16 {
			return gjson.Result{}
		}
		t, ok = r.target(next.String())
	}
	return gjson.Result{}
}

// typesOf is the set of types s can have, as its type, its keywords, its
// values or its branches (through their $refs) say; none when they don't
// say. A caller asks work.out after it: a set read from half a schema is
// no answer.
func (r *schemaReader) typesOf(s gjson.Result, depth int) (ts typeSet) {
	if depth > 16 || !s.IsObject() || !r.work.take(s.Raw) {
		return ts
	}
	says := saysOf(s)
	if says.typ.Exists() {
		for _, v := range says.typ.Array() {
			ts.add(v.String())
		}
		return ts
	}
	if says.ref.Type == gjson.String {
		t, ok := r.target(says.ref.String())
		if !ok {
			return ts
		}
		at := typesAt{t.Index, depth + 1}
		if ts, ok := r.types[at]; ok {
			return ts
		}
		ts = r.typesOf(t, depth+1)
		r.types[at] = ts
		return ts
	}
	if says.enum.IsArray() || says.constant.Exists() {
		vals := says.enum.Array()
		if says.constant.Exists() {
			vals = []gjson.Result{says.constant}
		}
		for _, v := range vals {
			switch v.Type {
			case gjson.String:
				ts.add("string")
			case gjson.True, gjson.False:
				ts.add("boolean")
			case gjson.Null:
				ts.add("null")
			case gjson.Number:
				if strings.ContainsAny(v.Raw, ".eE") {
					ts.add("number")
				} else {
					ts.add("integer")
				}
			default:
				if v.IsArray() {
					ts.add("array")
				} else {
					ts.add("object")
				}
			}
		}
		return ts
	}
	// a branch that says nothing makes oneOf and anyOf anything; allOf
	// is what its branches that do say
	for i, bs := range []gjson.Result{says.oneOf, says.anyOf, says.allOf} {
		if !bs.IsArray() {
			continue
		}
		for _, b := range bs.Array() {
			bt := r.typesOf(b, depth+1)
			if bt.len() == 0 && i < 2 {
				return typeSet{}
			}
			ts.merge(bt)
		}
		if ts.len() > 0 {
			return ts
		}
	}
	if says.keyword != "" {
		ts.add(says.keyword)
	}
	return ts
}

// typeNames are JSON Schema's types.
var typeNames = [...]string{"string", "number", "integer", "boolean", "object", "array", "null"}

// typeSet is a set of types. Of names that are none of typeNames it keeps
// the first, and that there are more: a list of them a schema gives can be
// as long as the request, and is read from every branch that names it.
type typeSet struct {
	known  uint8 // a bit for each of typeNames
	others uint8 // how many names more: none, one, or two for more than one
	other  string
}

func (t *typeSet) add(name string) {
	for i, n := range typeNames {
		if n == name {
			t.known |= 1 << i
			return
		}
	}
	switch {
	case t.others == 0:
		t.others, t.other = 1, name
	case t.others == 1 && t.other != name:
		t.others = 2
	}
}

func (t *typeSet) merge(o typeSet) {
	t.known |= o.known
	if o.others > 0 {
		t.add(o.other)
	}
	t.others = max(t.others, o.others)
}

func (t *typeSet) has(name string) bool {
	for i, n := range typeNames {
		if n == name {
			return t.known&(1<<i) != 0
		}
	}
	return false
}

func (t *typeSet) drop(name string) {
	for i, n := range typeNames {
		if n == name {
			t.known &^= 1 << i
		}
	}
}

func (t *typeSet) len() int { return bits.OnesCount8(t.known) + int(t.others) }

// one is a name in t, the only one when len is 1.
func (t *typeSet) one() string {
	if t.known != 0 {
		return typeNames[bits.TrailingZeros8(t.known)]
	}
	return t.other
}

// schemaSays is what a schema's own members say of its type, read in one
// pass over it; a key given twice counts as its first.
type schemaSays struct {
	typ, ref, enum, constant, oneOf, anyOf, allOf, nullable, def gjson.Result

	// keyword is the type its keywords say (properties: object, items:
	// array, pattern: string, minimum: number), "" when they say none. An
	// object's or an array's come first: they hold schemas of their own,
	// which a validator reads only under that type.
	keyword string
}

func saysOf(s gjson.Result) (says schemaSays) {
	rank := 0
	s.ForEach(func(key, v gjson.Result) bool {
		var to *gjson.Result
		of := 0
		switch key.String() {
		case "type":
			to = &says.typ
		case "$ref":
			to = &says.ref
		case "enum":
			to = &says.enum
		case "const":
			to = &says.constant
		case "oneOf":
			to = &says.oneOf
		case "anyOf":
			to = &says.anyOf
		case "allOf":
			to = &says.allOf
		case "nullable":
			to = &says.nullable
		case "default":
			to = &says.def
		case "properties", "required", "additionalProperties", "patternProperties", "minProperties", "maxProperties", "propertyNames", "dependentRequired", "dependentSchemas", "unevaluatedProperties":
			of = 4
		case "items", "prefixItems", "minItems", "maxItems", "uniqueItems", "contains", "unevaluatedItems":
			of = 3
		case "minLength", "maxLength", "pattern", "format", "contentEncoding", "contentMediaType":
			of = 2
		case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf":
			of = 1
		}
		if to != nil && !to.Exists() {
			*to = v
		}
		rank = max(rank, of)
		return true
	})
	says.keyword = [...]string{"", "number", "string", "array", "object"}[rank]
	return says
}
