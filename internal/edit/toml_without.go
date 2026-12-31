package edit

import (
	"bytes"
	"unicode/utf8"
	"unsafe"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// TOMLWithout is raw without the tables under the top-level key name
// ([name], [name.…] and [[name.…]]), for a reader that wants nothing
// under it. Codex's config.toml holds a [projects."…"] table for each
// project it was trusted in, the owner's 10,933 in 1.5 MB, and
// toml.Unmarshal checks each table against its siblings one by one: a
// third of a second of CPU a decode, which every reader of the file paid
// each time Codex wrote it. The parser here is a single pass. raw itself
// is given back when there is no such table or it doesn't parse, so a
// broken file stays broken for the decode that follows.
func TOMLWithout(raw []byte, name string) []byte {
	rest, _, _ := tomlUnder(TrimBOM(raw), name, false)
	return rest
}

// TOMLUnder is raw's tables under the top-level key name, as
// TOMLWithout cuts them: each [name."k"] table's text, with its
// [name."k".…] tables, by k, and raw without them. ok is false when raw
// has none, has a [name] table itself, or doesn't parse; the caller then
// decodes raw whole. A reader that wants Codex's projects decodes them a
// batch at a time, each batch's few siblings cheap to check, where the
// whole file at once took a sixth of a second (see TOMLWithout).
func TOMLUnder(raw []byte, name string) (rest []byte, tables map[string][]byte, ok bool) {
	rest, tables, bare := tomlUnder(TrimBOM(raw), name, true)
	return rest, tables, len(tables) > 0 && !bare
}

// UnmarshalTOML is toml.Unmarshal of an agent's or a tool's TOML file as
// that tool reads it: through a UTF-8 byte order mark at its start, which
// a Windows editor ("UTF-8 with BOM") or PowerShell 5.1's Set-Content
// puts there and the agents' own parsers skip. toml.Unmarshal takes the
// mark for the first key's text ("invalid character at start of key: ï",
// #8795), so every TOML read outside this package goes through here
// (TestTOMLReadsGoThroughUnmarshalTOML). A file nested too deeply is an
// error (TOMLParser).
func UnmarshalTOML(data []byte, v any) error {
	if tomlTooDeep(data) {
		return errTOMLDeep
	}
	return toml.Unmarshal(TrimBOM(data), v)
}

// tomlUnder is raw without name's tables (rest) and, when group is set,
// each of those tables' text by the key under name it is for ([name.k]
// and [name.k.…] under "k"). bare is true when a table is name itself
// ([name] or [[name]]), which no group holds. rest is raw when there is
// no such table or raw doesn't parse.
func tomlUnder(raw []byte, name string, group bool) (rest []byte, groups map[string][]byte, bare bool) {
	if !bytes.Contains(raw, []byte(name)) {
		return raw, nil, false
	}
	p, err := TOMLParser(raw)
	if err != nil {
		return raw, nil, false
	}
	var out []byte
	cut := false // a table under name was found
	kept := 0    // where the text kept since the last cut starts; -1 while cutting
	from := -1   // where the table being cut starts
	key := ""
	end := func(at int) {
		if from >= 0 && group {
			if groups == nil {
				groups = map[string][]byte{}
			}
			g := append(groups[key], raw[from:at]...)
			groups[key] = append(g, '\n')
		}
		from = -1
	}
	for p.NextExpression() {
		e := p.Expression()
		if e.Kind != unstable.Table && e.Kind != unstable.ArrayTable {
			continue
		}
		keys := e.Key()
		if !keys.Next() {
			continue
		}
		first := keys.Node()
		// a header starts its own line, after any indent
		at := bytes.LastIndexByte(raw[:first.Raw.Offset], '\n') + 1
		end(at)
		if string(first.Data) != name {
			if kept < 0 {
				kept = at
			}
			continue
		}
		cut = true
		if kept >= 0 {
			// out grows to what is kept, not raw's size: Codex's
			// config is 1.5 MB of projects around a few KB of the rest
			out = append(out, raw[kept:at]...)
			kept = -1
		}
		from, key = at, ""
		if keys.Next() {
			key = string(keys.Node().Data)
		} else {
			bare = true
		}
	}
	if p.Error() != nil || !cut {
		return raw, nil, false
	}
	end(len(raw))
	if kept >= 0 {
		out = append(out, raw[kept:]...)
	}
	if out == nil {
		out = []byte{}
	}
	return out, groups, bare
}

// validateTOMLProjectsFast checks a file with many flat [projects."..."]
// tables containing only single-segment string or boolean keys in a single
// unstable.Parser pass, avoiding batch toml.Unmarshal allocations. Any table
// nesting, array table, dotted key, non-string/bool value, duplicate key or
// table, or parse/UTF-8 error returns false so the caller falls back to the
// full toml.Unmarshal check and preserves its exact error.
func validateTOMLProjectsFast(data []byte) bool {
	if len(data) < 2048 || !bytes.Contains(data, []byte("projects")) || !utf8.Valid(data) {
		return false
	}
	p, err := TOMLParser(data)
	if err != nil {
		return false
	}
	var rest []byte
	kept := 0
	inProject := false
	seenProj := make(map[string]struct{}, min(max(len(data)/96, 64), 32768))
	var smallKeys [8]string
	nSmall := 0
	var curKeys map[string]struct{}

	zeroCopyKey := func(node *unstable.Node) string {
		off, n := int(node.Raw.Offset), int(node.Raw.Length)
		if off >= 0 && n >= 0 && off <= len(data)-n {
			raw := data[off : off+n]
			if len(raw) == len(node.Data) && bytes.Equal(raw, node.Data) {
				return unsafe.String(unsafe.SliceData(raw), len(raw))
			}
			if len(raw) == len(node.Data)+2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] && bytes.Equal(raw[1:len(raw)-1], node.Data) {
				return unsafe.String(unsafe.SliceData(raw[1:len(raw)-1]), len(node.Data))
			}
		}
		return string(node.Data)
	}

	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table:
			keys := e.Key()
			if !keys.Next() {
				return false
			}
			first := keys.Node()
			at := bytes.LastIndexByte(data[:first.Raw.Offset], '\n') + 1
			if string(first.Data) != "projects" {
				inProject = false
				if kept < 0 {
					kept = at
				}
				continue
			}
			if !keys.Next() {
				return false // bare [projects]
			}
			second := keys.Node()
			if keys.Next() {
				return false // nested [projects.k.sub]
			}
			if kept >= 0 {
				rest = append(rest, data[kept:at]...)
				kept = -1
			}
			if _, dup := seenProj[string(second.Data)]; dup {
				return false
			}
			seenProj[zeroCopyKey(second)] = struct{}{}
			inProject = true
			nSmall = 0
			if len(curKeys) > 0 {
				clear(curKeys)
			}
		case unstable.ArrayTable:
			keys := e.Key()
			if !keys.Next() {
				return false
			}
			first := keys.Node()
			if string(first.Data) == "projects" {
				return false
			}
			inProject = false
			if kept < 0 {
				kept = bytes.LastIndexByte(data[:first.Raw.Offset], '\n') + 1
			}
		case unstable.KeyValue:
			if !inProject {
				continue
			}
			val := e.Value()
			if val.Kind != unstable.String && val.Kind != unstable.Bool {
				return false
			}
			keys := e.Key()
			if !keys.Next() {
				return false
			}
			kNode := keys.Node()
			if keys.Next() {
				return false // dotted key inside project table
			}
			zk := zeroCopyKey(kNode)
			if curKeys != nil {
				if _, dup := curKeys[zk]; dup {
					return false
				}
				curKeys[zk] = struct{}{}
			} else {
				for i := 0; i < nSmall; i++ {
					if smallKeys[i] == zk {
						return false
					}
				}
				if nSmall < len(smallKeys) {
					smallKeys[nSmall] = zk
					nSmall++
				} else {
					curKeys = make(map[string]struct{}, 16)
					for i := 0; i < nSmall; i++ {
						curKeys[smallKeys[i]] = struct{}{}
					}
					curKeys[zk] = struct{}{}
				}
			}
		default:
			if inProject {
				return false
			}
		}
	}
	if p.Error() != nil || len(seenProj) <= 64 {
		return false
	}
	if kept >= 0 {
		rest = append(rest, data[kept:]...)
	}
	var top map[string]any
	if toml.Unmarshal(rest, &top) != nil {
		return false
	}
	_, set := top["projects"]
	return !set
}

// validateTOMLDefinitions is toml.Unmarshal's check of data's definitions
// (no key or table defined twice). With many [projects."…"] tables, as a
// config of Codex's has, the rest of the file and each project's tables
// are decoded apart: they can't clash with one another, and the
// whole file at once took a third of a second (see TOMLWithout). A file
// where they could clash, or any error, is decoded whole, so the error
// is the one the whole file gives.
func validateTOMLDefinitions(data []byte) error {
	if validateTOMLProjectsFast(data) {
		return nil
	}
	if rest, groups, bare := tomlUnder(data, "projects", true); len(groups) > 64 && !bare {
		var top map[string]any
		ok := toml.Unmarshal(rest, &top) == nil
		if _, set := top["projects"]; set {
			ok = false // a dotted projects.… key outside the tables
		}
		// projects decoded 128 at a time: few enough siblings for the
		// decoder's scan, and few decodes
		var batch []byte
		n, left := 0, len(groups)
		for _, g := range groups {
			batch, n, left = append(batch, g...), n+1, left-1
			if n == 128 || left == 0 {
				var m map[string]any // into a struct, a key defined twice passes
				if ok = ok && toml.Unmarshal(batch, &m) == nil; !ok {
					break
				}
				batch, n = batch[:0], 0
			}
		}
		if ok {
			return nil
		}
	}
	var decoded map[string]any
	return toml.Unmarshal(data, &decoded)
}
