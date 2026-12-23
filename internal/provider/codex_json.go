package provider

import (
	"encoding/json"

	"github.com/yetone/magpie/internal/jsonread"
)

// decodeObject reads a request body's top-level object into the value
// encoding/json's Decoder gives with UseNumber: map[string]any, []any,
// string, json.Number, bool and nil, the last member of a name winning, and
// anything after the first value left unread. A Codex turn's body is tens of
// megabytes of screenshots and tool output (#8033), and the Decoder scanned
// it twice, buffered it whole and unquoted it a third time; this reads it
// once. It answers ok only where it is sure: a body that isn't an object, or
// isn't valid JSON as the Decoder reads it, or nests deeper than it goes, is
// left to the Decoder, which decides.
func decodeObject(body []byte) (map[string]any, bool) {
	d := jsonReader{jsonread.Reader{B: body}}
	d.Space()
	if d.Peek() != '{' {
		return nil, false
	}
	v, ok := d.value(0)
	if !ok {
		return nil, false
	}
	m, _ := v.(map[string]any)
	return m, m != nil
}

// jsonReader is a jsonread.Reader that keeps all it reads.
type jsonReader struct{ jsonread.Reader }

func (d *jsonReader) value(depth int) (any, bool) {
	switch c := d.Peek(); {
	case c == '{', c == '[':
		if depth >= jsonread.MaxDepth {
			return nil, false
		}
		if c == '{' {
			return d.object(depth + 1)
		}
		return d.array(depth + 1)
	case c == '"':
		return d.String()
	case c == 't':
		return true, d.Word("true")
	case c == 'f':
		return false, d.Word("false")
	case c == 'n':
		return nil, d.Word("null")
	}
	n, ok := d.Number()
	return json.Number(n), ok
}

func (d *jsonReader) object(depth int) (any, bool) {
	m := map[string]any{}
	ok := d.Object(func(name []byte) bool {
		v, ok := d.value(depth)
		if ok {
			m[jsonread.Text(name)] = v
		}
		return ok
	})
	return m, ok
}

func (d *jsonReader) array(depth int) (any, bool) {
	a := make([]any, 0)
	ok := d.Array(func() bool {
		v, ok := d.value(depth)
		a = append(a, v)
		return ok
	})
	return a, ok
}
