package gateway

import (
	"bytes"
	"sort"
	"strconv"

	"github.com/tidwall/gjson"
)

// geminiTypeLists is body with every tool schema's type list ("type":
// ["number", "null"]) written as the one type it holds, a null beside it
// as nullable, for a Gemini model (geminiTypes keys it on the model).
// Google's Schema takes one type a node, and a relay that turns a Chat,
// Responses or Messages body into Google's passes the list on, which its
// Proto API refuses: 400 "Proto field is not repeating, cannot start list"
// (iridite, #9460: Databricks AI Gateway's system.ai.gemini-4-neon;
// codermaybe: DoneHub's gemini-4-neon). Of two types or more the one the
// schema's keywords say is kept (items: array), else the first: Google
// turns away items on a string too. A list of null alone is left.
func geminiTypeLists(body []byte) []byte {
	if !bytes.Contains(body, []byte(`"type"`)) {
		return body
	}
	tools := topGet(body, "tools")
	if !tools.IsArray() || tools.Index <= 0 {
		return body
	}
	var edits []typeListEdit
	w := newSchemaWork(body)
	for _, tool := range tools.Array() {
		for _, at := range []string{"function.parameters", "parameters", "input_schema"} {
			if root := tool.Get(at); root.IsObject() {
				collectTypeLists(w, body, root, &edits)
			}
		}
	}
	if len(edits) == 0 {
		return body
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out bytes.Buffer
	last := 0
	for _, e := range edits {
		if e.start < last {
			continue
		}
		out.Write(body[last:e.start])
		out.WriteString(e.text)
		last = e.end
	}
	out.Write(body[last:])
	return out.Bytes()
}

type typeListEdit struct {
	start, end int
	text       string
}

// collectTypeLists adds where each type list under node starts and ends in
// body, and the single type it is written as instead.
func collectTypeLists(w *schemaWork, body []byte, node gjson.Result, edits *[]typeListEdit) {
	if !w.take(node.Raw) {
		return
	}
	switch {
	case node.IsArray():
		node.ForEach(func(_, v gjson.Result) bool {
			collectTypeLists(w, body, v, edits)
			return true
		})
	case node.IsObject():
		if v := node.Get("type"); v.IsArray() {
			if start := keyBefore(body, v.Index, `"type"`); start >= 0 {
				says := saysOf(node)
				if text, ok := geminiTypeText(v, says.keyword, says.nullable.Exists()); ok {
					*edits = append(*edits, typeListEdit{start, v.Index + len(v.Raw), text})
				}
			}
		}
		node.ForEach(func(key, v gjson.Result) bool {
			switch key.String() {
			case "properties", "$defs", "definitions", "dependentSchemas", "patternProperties":
				v.ForEach(func(_, s gjson.Result) bool {
					collectTypeLists(w, body, s, edits)
					return true
				})
			case "items", "additionalProperties", "contains", "propertyNames", "not", "if", "then", "else", "allOf", "anyOf", "oneOf", "prefixItems", "unevaluatedProperties", "unevaluatedItems", "contentSchema":
				collectTypeLists(w, body, v, edits)
			}
			return true
		})
	}
}

// geminiTypeText is the one non-null type a list holds, the one said
// isn't "" or not in it, with nullable true when null was one of them and
// the schema says nothing of nullable itself; false when the list names
// no type but null.
func geminiTypeText(types gjson.Result, said string, hasNullable bool) (string, bool) {
	nullable, one := false, ""
	for _, t := range types.Array() {
		switch s := t.String(); {
		case s == "null":
			nullable = true
		case one == "" || s == said:
			one = s
		}
	}
	if one == "" {
		return "", false
	}
	text := `"type":` + strconv.Quote(one)
	if nullable && !hasNullable {
		text += `,"nullable":true`
	}
	return text, true
}
