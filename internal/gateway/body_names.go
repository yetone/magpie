package gateway

import "bytes"

// onceNamed is a JSON object's body with no top-level name twice: a
// request that names a field again is one magpie and the vendor could read
// two ways. magpie decides by what encoding/json reads, the last, in any
// letter case ("Model" is "model"), and sends the body on with every byte
// it came with; a vendor that takes the first, or only the exact name,
// ran another model than the one the calling key, the budget and the usage
// were asked about. So the last of a name is kept and the others go, and
// of "model" in any spelling the last alone, under its own name.
//
// A body with no name twice (every client's), and one that isn't a JSON
// object, is returned as it is, nothing copied.
func onceNamed(body []byte) []byte {
	once, _ := onceNamedModel(body)
	return once
}

// onceNamedModel is onceNamed, and the JSON value of the body's model, nil
// when it names none.
func onceNamedModel(body []byte) (once, named []byte) {
	raw, members, ok := topMembers(body)
	if !ok {
		return body, nil
	}
	model, drop := -1, map[int]bool(nil)
	cut := func(i int) {
		if drop == nil {
			drop = map[int]bool{}
		}
		drop[i] = true
	}
	for i, m := range members {
		if jsonFieldIs(raw[m.k0:m.k1], "MODEL") {
			if model >= 0 {
				cut(model)
			}
			model = i
		}
	}
	if len(members) <= 32 {
		var names [32][]byte
		for i, m := range members {
			names[i], _ = stringBytes(raw[m.k0:m.k1])
			for j := range i {
				if bytes.Equal(names[i], names[j]) {
					cut(j)
				}
			}
		}
	} else {
		last := make(map[string]int, len(members))
		for i, m := range members {
			name, _ := stringBytes(raw[m.k0:m.k1])
			if j, again := last[string(name)]; again {
				cut(j)
			}
			last[string(name)] = i
		}
	}
	if model >= 0 {
		named = raw[members[model].v0:members[model].v1]
	}
	const own = `"model"`
	renamed := model >= 0 && string(raw[members[model].k0:members[model].k1]) != own
	if drop == nil && !renamed {
		return body, named
	}
	kept := make([]bodyMember, 0, len(members))
	for i, m := range members {
		if drop[i] {
			continue
		}
		key := raw[m.k0:m.k1]
		if i == model {
			key = []byte(own)
		}
		kept = append(kept, bodyMember{key, raw[m.v0:m.v1:m.v1]})
	}
	return objectOf(kept), named
}

// jsonNameFits is nameFits of a model as a JSON body says it; one that
// isn't a string is the route's to refuse.
func jsonNameFits(named []byte) error {
	name, ok := stringBytes(named)
	if !ok {
		return nil
	}
	return nameFits(string(name))
}

// topMembers is body, a JSON object, without the spaces around it, and
// where its members are in it; false when body is no valid JSON object.
func topMembers(body []byte) ([]byte, []memberSpan, bool) {
	if i := skipJSONSpace(body, 0); i >= len(body) || body[i] != '{' {
		return nil, nil, false
	}
	var members []memberSpan
	if len(body) >= validMemoMin {
		var valid bool
		if valid, members = longBody(body); !valid {
			return nil, nil, false
		}
	} else if !jsonCheck(body) {
		return nil, nil, false
	}
	raw := trimJSON(body)
	if members == nil {
		eachMemberAt(raw, func(k0, k1, v0, v1 int) bool {
			members = append(members, memberSpan{k0, k1, v0, v1})
			return true
		})
	}
	return raw, members, true
}

// bodyMember is a member of a JSON object that is being written again: its
// key, quoted, and its value, both as they came.
type bodyMember struct{ key, val []byte }

// bodyMembers are the members of obj, a valid JSON object.
func bodyMembers(obj []byte) []bodyMember {
	var ms []bodyMember
	eachMember(obj, func(key, val []byte) bool {
		ms = append(ms, bodyMember{key, val})
		return true
	})
	return ms
}

// objectOf is the object of ms, in their order.
func objectOf(ms []bodyMember) []byte {
	n := 2
	for _, m := range ms {
		n += len(m.key) + len(m.val) + 2
	}
	out := append(make([]byte, 0, n), '{')
	for i, m := range ms {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(append(append(out, m.key...), ':'), m.val...)
	}
	return append(out, '}')
}

// arrayOf is the array of els, in their order.
func arrayOf(els [][]byte) []byte {
	return append(append([]byte{'['}, bytes.Join(els, []byte{','})...), ']')
}

// lastNamed is ms with one member of the name that folds to upper, the
// last as encoding/json reads them, under the name own; and whether that
// changed it.
func lastNamed(ms []bodyMember, upper, own string) ([]bodyMember, bool) {
	last, n := -1, 0
	for i, m := range ms {
		if jsonFieldIs(m.key, upper) {
			last = i
			n++
		}
	}
	quoted := `"` + own + `"`
	if n == 0 || n == 1 && string(ms[last].key) == quoted {
		return ms, false
	}
	out := make([]bodyMember, 0, len(ms))
	for i, m := range ms {
		switch {
		case i == last:
			out = append(out, bodyMember{[]byte(quoted), m.val})
		case !jsonFieldIs(m.key, upper):
			out = append(out, m)
		}
	}
	return out, true
}

// memberNamed is the value of ms's member own, nil when it has none.
func memberNamed(ms []bodyMember, own string) []byte {
	for i := len(ms) - 1; i >= 0; i-- {
		if keyIs(ms[i].key, own) {
			return ms[i].val
		}
	}
	return nil
}
