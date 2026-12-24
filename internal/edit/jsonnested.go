package edit

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"
)

// An array inside a JSON/JSONC object file (Claude Code's settings.json
// keeps hooks.<event>, a list the user's own entries are in too): one
// element is added after the others and taken out again, and the file is
// then byte for byte what it was.

// AddJSONItem adds value at the end of the array at keyPath. An array that
// isn't there is made, with the objects it is in; anything else there is an
// error and stays.
func AddJSONItem(path, keyPath string, value any) error {
	raw, err := Read(path)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}\n")
	}
	orig := raw
	raw = dropLoneCommas(raw)
	stripped := jsonc.ToJSONInPlace(append([]byte(nil), raw...))
	if !json.Valid(stripped) {
		return fmt.Errorf("%s: %w", path, invalidJSON(raw))
	}
	// setJSONBytes writes over a scalar on the way to the key
	parts := splitPath(keyPath)
	at := gjson.ParseBytes(stripped)
	for _, p := range parts {
		if !at.Exists() {
			break
		}
		if !at.IsObject() {
			return fmt.Errorf("%s: %s is in something that is not an object", path, keyPath)
		}
		at = at.Get(p)
	}
	arr := gjson.GetBytes(stripped, keyPath)
	switch {
	case !arr.Exists():
		raw, err = setJSONBytes(raw, keyPath, []any{value})
	case !arr.IsArray() || arr.Index == 0:
		return fmt.Errorf("%s: %s is not a list", path, keyPath)
	case len(arr.Array()) == 0:
		raw, err = splice(raw, arr.Index, len(arr.Raw), marshalAt(raw, arr.Index, []any{value}))
	default:
		items := arr.Array()
		raw = addAfter(raw, items[len(items)-1], arr.Index+len(arr.Raw)-1, value)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	out, err := checkJSONC(keepCRLF(raw, orig), dropLoneCommas(orig))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return WriteAtomic(path, out)
}

// addAfter puts value after last, the last element of the array whose ]
// is at close: on lines of its own when last starts one, else beside it.
// An array written with a trailing comma keeps one.
func addAfter(raw []byte, last gjson.Result, close int, value any) []byte {
	at := last.Index + len(last.Raw)
	before, after := ",", ""
	if j := nextToken(raw, at); j < close && raw[j] == ',' {
		at, before, after = j+1, "", ","
	}
	ls := bytes.LastIndexByte(raw[:last.Index], '\n') + 1
	v, _ := json.Marshal(value)
	if ls > 0 && len(bytes.TrimSpace(raw[ls:last.Index])) == 0 {
		before += "\n" + lineIndent(raw, last.Index)
		v = marshalAt(raw, last.Index, value)
	}
	out, _ := splice(raw, at, 0, []byte(before+string(v)+after))
	return out
}

// DropJSONItems takes out every element of the array at keyPath that drop
// says yes to, and says whether there was one. The array stays, empty when
// that was all of it.
func DropJSONItems(path, keyPath string, drop func(gjson.Result) bool) (bool, error) {
	raw, err := Read(path)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return false, err
	}
	orig := raw
	raw = dropLoneCommas(raw)
	changed := false
	for {
		stripped := jsonc.ToJSONInPlace(append([]byte(nil), raw...))
		if !json.Valid(stripped) {
			return false, fmt.Errorf("%s: %w", path, invalidJSON(raw))
		}
		arr := gjson.GetBytes(stripped, keyPath)
		if !arr.IsArray() || arr.Index == 0 {
			break
		}
		i := -1
		items := arr.Array()
		for n, it := range items {
			if drop(it) {
				i = n
				break
			}
		}
		if i < 0 {
			break
		}
		changed = true
		if i > 0 && i == len(items)-1 {
			raw = cutLast(raw, stripped, items[i])
			continue
		}
		raw = delItem(raw, stripped, items[i])
		if len(items) > 1 {
			continue
		}
		// nothing left but white space: [] on one line
		stripped = jsonc.ToJSONInPlace(append([]byte(nil), raw...))
		if arr = gjson.GetBytes(stripped, keyPath); arr.IsArray() && arr.Index > 0 &&
			len(bytes.TrimSpace(raw[arr.Index+1:arr.Index+len(arr.Raw)-1])) == 0 {
			raw, _ = splice(raw, arr.Index, len(arr.Raw), []byte("[]"))
		}
	}
	if !changed {
		return false, nil
	}
	out, err := checkJSONC(raw, dropLoneCommas(orig))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, WriteAtomic(path, out)
}

// cutLast takes out r, the last of an array's several elements, as
// addAfter put it in: from the comma before it, which stays only when r had
// a trailing comma of its own. With a comment between the two, delItem's
// way keeps it.
func cutLast(raw, stripped []byte, r gjson.Result) []byte {
	from, to := r.Index, r.Index+len(r.Raw)
	for from > 0 && isSpace(raw[from-1]) {
		from--
	}
	if from == 0 || raw[from-1] != ',' || stripped[from-1] != ',' {
		return delItem(raw, stripped, r)
	}
	if t := nextToken(raw, to); t < len(raw) && raw[t] == ',' && len(bytes.TrimSpace(raw[to:t])) == 0 {
		to = t + 1
	} else if t < len(raw) && raw[t] == ',' {
		return delItem(raw, stripped, r)
	} else {
		from--
	}
	out, _ := splice(raw, from, to-from, nil)
	return out
}

// JSONText is the value at keyPath as the file has it, comments, spaces and
// all, for PutJSONText to put back.
func JSONText(path, keyPath string) (string, bool) {
	raw, err := Read(path)
	if err != nil {
		return "", false
	}
	raw = dropLoneCommas(raw)
	stripped := jsonc.ToJSONInPlace(append([]byte(nil), raw...))
	r := gjson.GetBytes(stripped, keyPath)
	if !json.Valid(stripped) || !r.Exists() || r.Index == 0 {
		return "", false
	}
	return string(raw[r.Index : r.Index+len(r.Raw)]), true
}

// PutJSONText puts text, a value as JSONText gave it, in place of the one at
// keyPath when the two say the same, and tells whether they do. A value that
// says something else by now stays.
func PutJSONText(path, keyPath, text string) (bool, error) {
	raw, err := Read(path)
	if err != nil {
		return false, err
	}
	orig := raw
	raw = dropLoneCommas(raw)
	stripped := jsonc.ToJSONInPlace(append([]byte(nil), raw...))
	r := gjson.GetBytes(stripped, keyPath)
	if !json.Valid(stripped) || !r.Exists() || r.Index == 0 {
		return false, nil
	}
	var now, was bytes.Buffer
	if json.Compact(&now, []byte(r.Raw)) != nil || json.Compact(&was, jsonc.ToJSON([]byte(text))) != nil ||
		!bytes.Equal(now.Bytes(), was.Bytes()) {
		return false, nil
	}
	if string(raw[r.Index:r.Index+len(r.Raw)]) == text {
		return true, nil
	}
	raw, err = splice(raw, r.Index, len(r.Raw), []byte(text))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	out, err := checkJSONC(raw, dropLoneCommas(orig))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, WriteAtomic(path, out)
}
