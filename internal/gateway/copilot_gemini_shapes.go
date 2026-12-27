package gateway

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Copilot's Gemini answers 400 to tool schemas of six shapes that other
// vendors take (MCP servers write all of them; ProgCZ and tmhyt1 on X, on
// v0.1.3853): an object with no properties, an anyOf whose branches share
// one type, an anyOf with an untyped branch, an enum on an array, a union
// at the root, and a tuple array (prefixItems). Each is written as the
// nearest schema Gemini takes, keeping what the model can act on:
//
//   - object with no properties: properties {} added (under the root,
//     geminiTypes then sends it as JSON text in a string: given
//     properties {}, Copilot's Gemini fills it with {}, #7363);
//   - anyOf of one type (null apart): that one schema, branches merged
//     (object properties joined, string enums joined), nullable kept as an
//     anyOf with null;
//   - anyOf with a branch whose type can't be told: the union goes, the
//     description stays, and the node is typed like any untyped schema
//     (geminiTypes, which runs after);
//   - enum on an array: moved to items when those are strings, else dropped;
//   - union at the root: an object holding the properties of its object
//     branches, none of them required;
//   - prefixItems (or items as a list): items, the one schema the positions
//     share, or an anyOf of them.
//
// Disjoint object unions (Codex's create_thread target) fold the same way,
// since Copilot's Gemini takes a nested oneOf with 200 but drops its
// branches, and the model answers with a string. A nested oneOf a client
// wrote is left (#4374). A schema with
// none of the six goes byte for byte as it came, and only Copilot's Gemini
// on chat is touched.
func copilotGeminiToolShapes(p provider.Provider, to provider.Protocol, body []byte) []byte {
	if to != provider.Chat || !copilotGemini(p, body) {
		return body
	}
	tools := topGet(body, "tools")
	if !tools.IsArray() {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(tools.Raw)))
	dec.UseNumber()
	var list []any
	if dec.Decode(&list) != nil {
		return body
	}
	w := shaper{left: shapeMost + 32*len(tools.Raw)}
	changed := false
	for _, tool := range list {
		m, _ := tool.(map[string]any)
		if fn, ok := m["function"].(map[string]any); ok {
			m = fn
		}
		for _, k := range []string{"parameters", "input_schema"} {
			if root, ok := m[k].(map[string]any); ok {
				w.top = root
				changed = w.shape(root, true) || changed
			}
		}
	}
	if !changed || w.left < 0 {
		return body
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return body
	}
	out := make([]byte, 0, len(body))
	out = append(out, body[:tools.Index]...)
	out = append(out, raw...)
	return append(out, body[tools.Index+len(tools.Raw):]...)
}

// shaper rewrites the schemas of one request's tools for Copilot's Gemini.
// A union takes a copy of each part of the schema its branches name, and a
// union in a union is folded again at each level: 100 KB of tools could come
// to gigabytes. left bounds what is copied and gone over, roughly in bytes
// of memory. Past it nothing more is rewritten and the request goes as it
// came: what is half folded would say less than the client wrote.
type shaper struct {
	// top is the root of the schema being rewritten, whose $defs its
	// branches name
	top  map[string]any
	left int
}

// shapeMost is far over what any tools come to: ordinary ones take a few
// hundred KB.
const shapeMost = 64 << 20

// spend is whether there is room for n more, which it then counts.
func (w *shaper) spend(n int) bool {
	if w.left < 0 {
		return false
	}
	w.left -= n
	return w.left >= 0
}

// shape rewrites schema s in place, below first, and says whether it
// changed anything.
func (w *shaper) shape(s map[string]any, root bool) bool {
	if !w.spend(8) {
		return false
	}
	changed := false
	// children first, so a union is judged on branches already fit
	for _, k := range []string{"properties", "patternProperties", "$defs", "definitions"} {
		if m, ok := s[k].(map[string]any); ok {
			for _, n := range slices.Sorted(maps.Keys(m)) {
				if c, ok := m[n].(map[string]any); ok {
					changed = w.shape(c, false) || changed
				}
			}
		}
	}
	for _, k := range []string{"items", "additionalProperties", "not", "contains"} {
		if c, ok := s[k].(map[string]any); ok {
			changed = w.shape(c, false) || changed
		}
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf", "prefixItems", "items"} {
		if l, ok := s[k].([]any); ok {
			for _, v := range l {
				if c, ok := v.(map[string]any); ok {
					changed = w.shape(c, false) || changed
				}
			}
		}
	}

	// a tuple: one items schema
	tuple, hasPrefix := s["prefixItems"].([]any)
	if l, ok := s["items"].([]any); ok {
		tuple, hasPrefix = l, true
	}
	if _, has := s["prefixItems"]; has || hasPrefix {
		delete(s, "prefixItems")
		if _, isSchema := s["items"].(map[string]any); !isSchema {
			s["items"] = w.tupleItems(tuple)
			if m, ok := s["items"].(map[string]any); ok {
				w.shape(m, false)
			}
		}
		if s["type"] == nil {
			s["type"] = "array"
		}
		changed = true
	}

	// an array with no items: Vertex behind Copilot turns it away, and the
	// untyped items are typed after (geminiTypes)
	if s["type"] == "array" && s["items"] == nil {
		s["items"] = map[string]any{}
		changed = true
	}

	// an enum on an array belongs to its items
	if _, has := s["enum"]; has && s["type"] == "array" {
		if es, ok := s["enum"].([]any); ok && allStrings(es) {
			items, _ := s["items"].(map[string]any)
			if items == nil && s["items"] == nil {
				items = map[string]any{"type": "string"}
				s["items"] = items
			}
			if items != nil && items["enum"] == nil && (items["type"] == nil || items["type"] == "string") {
				items["enum"] = es
				if items["type"] == nil {
					items["type"] = "string"
				}
			}
		}
		delete(s, "enum")
		changed = true
	}

	// a union
	if alts, ok := s["oneOf"].([]any); ok && root {
		flattenRootUnion(s, "oneOf", alts)
		changed = true
	} else if alts, ok := s["anyOf"].([]any); ok {
		if root && s["type"] == nil {
			flattenRootUnion(s, "anyOf", alts)
			changed = true
		} else {
			changed = w.mergeUnion(s, "anyOf", alts) || changed
		}
	}

	if s["type"] == "object" {
		if _, has := s["properties"]; !has {
			s["properties"] = map[string]any{}
			changed = true
		}
	}
	return changed
}

func allStrings(es []any) bool {
	for _, e := range es {
		if _, ok := e.(string); !ok {
			return false
		}
	}
	return true
}

// tupleItems is the items schema a tuple's positions share.
func (w *shaper) tupleItems(prefix []any) any {
	var uniq []any
	seen := valueSet{}
	for _, p := range prefix {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		if len(prefix) == 1 || seen.add(w, m) {
			uniq = append(uniq, m)
		}
	}
	switch len(uniq) {
	case 0:
		return map[string]any{}
	case 1:
		return uniq[0]
	}
	return map[string]any{"anyOf": uniq}
}

// flattenRootUnion turns a root union into an object holding every object
// branch's properties; no branch's required list survives, since another
// branch may be the one used.
func flattenRootUnion(s map[string]any, key string, alts []any) {
	props := map[string]any{}
	for _, a := range alts {
		m, _ := a.(map[string]any)
		if ps, ok := m["properties"].(map[string]any); ok {
			for n, v := range ps {
				if _, has := props[n]; !has {
					props[n] = v
				}
			}
		}
	}
	if own, ok := s["properties"].(map[string]any); ok {
		for n, v := range own {
			props[n] = v
		}
	}
	delete(s, key)
	delete(s, "required")
	s["type"] = "object"
	s["properties"] = props
}

// mergeUnion folds an anyOf whose branches share one type (null apart) into
// one schema, and drops one with a branch that has no type. It says whether
// it changed s.
func (w *shaper) mergeUnion(s map[string]any, key string, alts []any) bool {
	var typed []map[string]any
	nullable := false
	typ := ""
	for _, a := range alts {
		m, _ := a.(map[string]any)
		if m == nil {
			delete(s, key)
			return true
		}
		if ref, ok := m["$ref"].(string); ok {
			// a branch that is a local reference is the schema it names, so
			// the union is judged on what the model will fill in
			if r := w.derefLocal(ref); r != nil {
				w.shape(r, false)
				m = r
			}
		}
		t, _ := m["type"].(string)
		if t == "null" {
			nullable = true
			continue
		}
		if t == "" {
			t = guessType(m)
		}
		if t == "" {
			// nothing says what this branch is: the node goes untyped, to be
			// given its type like any other
			delete(s, key)
			return true
		}
		m["type"] = t
		if typ != "" && typ != t {
			return false
		}
		typ = t
		typed = append(typed, m)
	}
	if len(typed) == 0 || len(typed) == 1 && nullable {
		// a nullable single schema is what Copilot's Gemini takes, but not
		// with a type written beside the union (400 invalid request body)
		if _, has := s["type"]; has && len(typed) == 1 {
			delete(s, "type")
			return true
		}
		return false
	}
	merged := map[string]any{}
	enums := valueSet{}
	for _, m := range typed {
		for k, v := range m {
			switch k {
			case "properties":
				props, _ := merged[k].(map[string]any)
				pm, _ := v.(map[string]any)
				merged[k] = w.mergeProperties(props, pm)
			case "enum":
				es, _ := merged[k].([]any)
				for _, e := range asList(v) {
					if enums.add(w, e) {
						es = append(es, e)
					}
				}
				merged[k] = es
			case "required":
				// only what every branch requires, below
			default:
				if _, has := merged[k]; !has {
					merged[k] = v
				}
			}
		}
	}
	for _, m := range typed {
		if _, has := m["enum"]; !has {
			delete(merged, "enum") // a branch without an enum takes any value
		}
	}
	if req := w.commonRequired(typed); len(req) > 0 {
		merged["required"] = req
	}
	delete(s, key)
	for k, v := range merged {
		if k == "properties" {
			if pm, ok := v.(map[string]any); ok {
				// Keep both sibling properties and merged branch properties
				// so an outer "properties": {} never drops branch fields
				// while leaving commonRequired orphaned (#10473).
				props, _ := s[k].(map[string]any)
				s[k] = w.mergeProperties(props, pm)
				continue
			}
		}
		if k == "required" {
			if have, ok := s[k]; ok {
				s[k] = w.join(asList(have), asList(v))
				continue
			}
		}
		if _, has := s[k]; !has {
			s[k] = v
		}
	}
	if nullable {
		inner := map[string]any{}
		for _, k := range []string{"type", "properties", "required", "items", "enum"} {
			if v, ok := s[k]; ok {
				inner[k] = v
				delete(s, k)
			}
		}
		s[key] = []any{inner, map[string]any{"type": "null"}}
	}
	return true
}

func (w *shaper) mergeProperties(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	if !w.spend(64 * len(src)) {
		return dst
	}
	for n, pv := range src {
		if have, has := dst[n]; !has {
			dst[n] = pv
		} else {
			dst[n] = w.joinEnums(have, pv)
		}
	}
	return dst
}

func (w *shaper) commonRequired(typed []map[string]any) []any {
	count := map[string]int{}
	for _, m := range typed {
		if !w.spend(64 * len(asList(m["required"]))) {
			return nil
		}
		seen := map[string]bool{}
		for _, r := range asList(m["required"]) {
			if n, ok := r.(string); ok && !seen[n] {
				seen[n] = true
				count[n]++
			}
		}
	}
	var names []string
	for n, c := range count {
		if c == len(typed) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	out := make([]any, len(names))
	for i, n := range names {
		out[i] = n
	}
	return out
}

func asList(v any) []any { l, _ := v.([]any); return l }

// valueSet are JSON values, each once.
type valueSet map[string]bool

// add is whether v is new to the set, which it then is in. Nothing is once
// w has no room.
func (in valueSet) add(w *shaper, v any) bool {
	// a string as it is: no other value is written with an s first
	key, ok := v.(string)
	if ok {
		key = "s" + key
	} else {
		raw, _ := json.Marshal(v)
		key = string(raw)
	}
	if !w.spend(64+len(key)) || in[key] {
		return false
	}
	in[key] = true
	return true
}

// join is a list with the values of a, then those of b it hasn't.
func (w *shaper) join(a, b []any) []any {
	in := valueSet{}
	for _, v := range a {
		in.add(w, v)
	}
	out := append([]any{}, a...)
	for _, v := range b {
		if in.add(w, v) {
			out = append(out, v)
		}
	}
	return out
}

// guessType is the type a branch without one says by its keywords.
func guessType(m map[string]any) string {
	switch {
	case m["properties"] != nil:
		return "object"
	case m["items"] != nil:
		return "array"
	}
	if es, ok := m["enum"].([]any); ok && len(es) > 0 && allStrings(es) {
		return "string"
	}
	if _, ok := m["const"].(string); ok {
		return "string"
	}
	return ""
}

// derefLocal is a copy of the schema a local reference ("#/$defs/X" or
// "#/definitions/X") names in the root, nil when it is anything else, the
// copy refers on (a cycle is never followed) or there is no room for it.
func (w *shaper) derefLocal(ref string) map[string]any {
	top := w.top
	var defs any
	switch {
	case strings.HasPrefix(ref, "#/$defs/"):
		defs, ref = top["$defs"], strings.TrimPrefix(ref, "#/$defs/")
	case strings.HasPrefix(ref, "#/definitions/"):
		defs, ref = top["definitions"], strings.TrimPrefix(ref, "#/definitions/")
	default:
		return nil
	}
	m, _ := defs.(map[string]any)
	target, _ := m[ref].(map[string]any)
	if target == nil || w.left < 0 {
		return nil
	}
	raw, err := json.Marshal(target)
	// what it takes in memory once it is read is some 8 times its text
	if err != nil || !w.spend(8*len(raw)) || bodyHas(raw, `"$ref"`) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if dec.Decode(&out) != nil {
		return nil
	}
	return out
}

// joinEnums is the property two branches both name: when both are string
// enums, one with the values of each (a discriminator's "project" and
// "none"); a branch without an enum takes any value, so the enum goes.
func (w *shaper) joinEnums(a, b any) any {
	am, _ := a.(map[string]any)
	bm, _ := b.(map[string]any)
	if am == nil || bm == nil || !reflect.DeepEqual(am["type"], bm["type"]) {
		return a
	}
	ae, bem := asList(am["enum"]), asList(bm["enum"])
	_, aHas := am["enum"]
	_, bHas := bm["enum"]
	if aHas != bHas {
		out := map[string]any{}
		for k, v := range am {
			if k != "enum" {
				out[k] = v
			}
		}
		return out
	}
	if !aHas {
		return a
	}
	out := map[string]any{}
	for k, v := range am {
		out[k] = v
	}
	out["enum"] = w.join(ae, bem)
	return out
}
