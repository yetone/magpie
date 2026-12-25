package testenv

import (
	"encoding/json"
	"fmt"
	"testing"
)

// EachString calls f with every string in body, a JSON value, and where it
// stands in it: the names in its objects as well as the values, however
// deep. A test that an answer says none of some words asks each of them,
// so a field added to the answer later is asked too.
func EachString(t testing.TB, body []byte, f func(at, s string)) {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("not JSON: %v: %s", err, body)
	}
	n := 0
	var walk func(at string, v any)
	walk = func(at string, v any) {
		switch v := v.(type) {
		case string:
			n++
			f(at, v)
		case []any:
			for i, x := range v {
				walk(fmt.Sprintf("%s[%d]", at, i), x)
			}
		case map[string]any:
			for k, x := range v {
				f(at+" (a name)", k)
				walk(at+"."+k, x)
			}
		}
	}
	walk("", v)
	if n == 0 {
		t.Fatalf("no string in it: %s", body)
	}
}
