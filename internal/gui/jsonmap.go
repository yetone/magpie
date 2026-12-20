package gui

import (
	"bytes"
	"encoding/json"
	"slices"
)

// byKey is a map json encodes as encoding/json encodes a map[string]V:
// its keys sorted, null when nil, each string as encoding/json writes
// it. encoding/json copies each key and value out of a map through
// reflect, two allocations an entry: the Providers page's groups (a
// model's routing groups, by model id) were ~240 of a poll's ~3,800.
// Whatever escaping the encoder adds (HTML's <, > and &, U+2028 and
// U+2029) it adds to what MarshalJSON gives as it does to its own.
type byKey[V string | []string] map[string]V

func (m byKey[V]) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	keys := make([]string, 0, len(m))
	n := 2
	for k, v := range m {
		keys = append(keys, k)
		n += len(k) + 4
		switch v := any(v).(type) {
		case string:
			n += len(v) + 2
		case []string:
			n += 2
			for _, s := range v {
				n += len(s) + 3
			}
		}
	}
	slices.Sort(keys)
	b := make([]byte, 0, n)
	b = append(b, '{')
	for i, k := range keys {
		if i > 0 {
			b = append(b, ',')
		}
		var ok bool
		if b, ok = appendPlain(b, k); !ok {
			return marshalRaw(map[string]V(m))
		}
		b = append(b, ':')
		switch v := any(m[k]).(type) {
		case string:
			b, ok = appendPlain(b, v)
		case []string:
			b, ok = appendPlains(b, v)
		}
		if !ok {
			return marshalRaw(map[string]V(m))
		}
	}
	return append(b, '}'), nil
}

// marshalRaw is v as encoding/json gives it with no HTML escaping: the
// encoder MarshalJSON's answer goes to adds its own, or none, as it does
// to the rest.
func marshalRaw(v any) ([]byte, error) {
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// appendPlains is a list of strings as json gives it, or false for one
// that isn't plain.
func appendPlains(b []byte, v []string) ([]byte, bool) {
	if v == nil {
		return append(b, "null"...), true
	}
	b = append(b, '[')
	for i, s := range v {
		if i > 0 {
			b = append(b, ',')
		}
		var ok bool
		if b, ok = appendPlain(b, s); !ok {
			return b, false
		}
	}
	return append(b, ']'), true
}

// appendPlain is s quoted, as json gives it, for a string json writes as
// it is: printable ASCII without a quote or a backslash. Any other is
// false, left to encoding/json (control characters, invalid UTF-8 and
// U+2028 are its to escape).
func appendPlain(b []byte, s string) ([]byte, bool) {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f || c == '"' || c == '\\' {
			return b, false
		}
	}
	b = append(b, '"')
	b = append(b, s...)
	return append(b, '"'), true
}
