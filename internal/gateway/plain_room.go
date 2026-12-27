package gateway

import (
	"math"
	"slices"
	"strings"
)

// plainRoom is what plainSchema may still write out of $refs for the tools
// of one request together, over what their schemas come to themselves, as
// weighJSON counts. A schema that names its parts from many places, each of
// which names more, comes to more than any model reads, or this computer
// holds: ten $defs did, three $refs in each.
type plainRoom struct{ left int }

const (
	// plainRoomMost is a request's, about 3 MB of JSON: past what the
	// largest window reads.
	plainRoomMost = 16 << 20
	// plainSchemaMost is one schema's share of it, about 700 KB of JSON.
	plainSchemaMost = 4 << 20
)

func newPlainRoom() *plainRoom { return &plainRoom{left: plainRoomMost} }

// plain is root as plainSchema writes it, with as many of its $refs written
// out, one inside the next, as there is room for: all of them; else those
// two deep, or one; else none, each said by its type alone. It is a depth
// that is cut and not where the room ran out, as that would be somewhere
// else each time, and a vendor's prompt cache starts over at a changed tool.
func (r *plainRoom) plain(root map[string]any) any {
	own := weighJSON(root)
	if hasRef(root) {
		for _, nest := range []int{math.MaxInt, 2, 1} {
			out, took, ok := plainWalk(root, nest, 4*own+min(plainSchemaMost, r.left))
			r.left = max(0, r.left-max(0, took-own))
			if ok {
				return out
			}
		}
	}
	out, _, _ := plainWalk(root, 0, math.MaxInt)
	return out
}

// hasRef is whether v, decoded JSON, holds a $ref anywhere.
func hasRef(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == "$ref" || hasRef(e) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, hasRef)
	}
	return false
}

// weighJSON is about what v, decoded JSON, takes to walk, keep and write:
// a fixed cost for each value and the bytes of its strings.
func weighJSON(v any) int {
	n := 16
	switch x := v.(type) {
	case string:
		n += len(x)
	case []any:
		for _, e := range x {
			n += weighJSON(e)
		}
	case map[string]any:
		n += 64
		for k, e := range x {
			n += len(k) + weighJSON(e)
		}
	}
	return n
}

// weighPlain is what plainWalk reads of the schema x itself: what it keeps
// as it came. The schemas under it weigh when they are walked.
func weighPlain(x map[string]any) int {
	n := 64 + 16*len(x)
	for k, v := range x {
		switch k {
		case "properties":
			m, _ := v.(map[string]any)
			for name := range m {
				n += 16 + len(name)
			}
		case "$ref", "description", "nullable", "required", "pattern", "minimum", "maximum", "minLength", "maxLength",
			"minItems", "maxItems", "minProperties", "maxProperties", "propertyOrdering", "type", "enum", "const":
			n += weighJSON(v)
		}
	}
	return n
}

// plainSite is where in its root a schema sits, as the JSON pointer its
// texts spell from the first: a string of its own for each schema would
// hold every name above it again.
type plainSite struct {
	up   *plainSite
	text string
}

func (s *plainSite) sub(text string) *plainSite { return &plainSite{up: s, text: text} }

// within is whether s is the site ptr names, or inside it, by whole
// segments: "/properties/a" doesn't hold /properties/ab.
func (s *plainSite) within(ptr string) bool {
	if ptr == "" {
		return true
	}
	var texts []string
	for ; s != nil; s = s.up {
		texts = append(texts, s.text)
	}
	for _, t := range slices.Backward(texts) {
		if len(t) >= len(ptr) {
			return strings.HasPrefix(t, ptr) && (len(t) == len(ptr) || t[len(ptr)] == '/')
		}
		if !strings.HasPrefix(ptr, t) {
			return false
		}
		ptr = ptr[len(t):]
	}
	return false
}
