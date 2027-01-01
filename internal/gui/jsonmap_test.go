package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// encodedBoth is v encoded by an Encoder escaping HTML or not, as the
// Providers page's encoders do.
func encodedBoth(t *testing.T, v any, escapeHTML bool) string {
	t.Helper()
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(escapeHTML)
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestByKeyAsEncodingJSON: a byKey map is the same bytes encoding/json
// gives for the plain map, in a struct and under omitempty, escaping
// HTML or not, for every kind of string: plain, HTML's, quotes and
// backslashes, control characters, non-ASCII, U+2028 and invalid UTF-8.
func TestByKeyAsEncodingJSON(t *testing.T) {
	strs := []string{"", "gpt-5.5", "group/a", "a<b>&c", `q"uote`, `back\slash`, "tab\there", "\x00nul", "café", "line\u2028sep", "bad\xffutf8", "emoji 🙂", "z", "A", "0"}
	type sw struct {
		M byKey[string] `json:"m,omitempty"`
		N byKey[string] `json:"n"`
	}
	type sp struct {
		M map[string]string `json:"m,omitempty"`
		N map[string]string `json:"n"`
	}
	type lw struct {
		M byKey[[]string] `json:"m,omitempty"`
		N byKey[[]string] `json:"n"`
	}
	type lp struct {
		M map[string][]string `json:"m,omitempty"`
		N map[string][]string `json:"n"`
	}
	var cases []map[string]string
	cases = append(cases, nil, map[string]string{})
	for _, k := range strs {
		for _, v := range strs {
			cases = append(cases, map[string]string{k: v, "gpt-5.5": "codex", "claude-x": v})
		}
	}
	lists := []map[string][]string{nil, {}, {"a": nil}, {"a": {}}, {"b": {"group/x", "group/y"}, "a": {"group/z"}}}
	for _, k := range strs {
		for _, v := range strs {
			lists = append(lists, map[string][]string{k: {v, "group/a"}, "m": {"group/" + v}, "n": nil})
		}
	}
	for _, esc := range []bool{true, false} {
		for _, m := range cases {
			got, want := encodedBoth(t, sw{m, m}, esc), encodedBoth(t, sp{m, m}, esc)
			if got != want {
				t.Fatalf("escapeHTML %v, %q:\n got %s\nwant %s", esc, m, got, want)
			}
		}
		for _, m := range lists {
			got, want := encodedBoth(t, lw{m, m}, esc), encodedBoth(t, lp{m, m}, esc)
			if got != want {
				t.Fatalf("escapeHTML %v, %q:\n got %s\nwant %s", esc, m, got, want)
			}
		}
	}
	// and json.Marshal, which escapes HTML
	m := map[string][]string{"a<b": {"x&y"}, "c": {"line\u2028sep"}}
	a, _ := json.Marshal(lw{N: m})
	b, _ := json.Marshal(lp{N: m})
	if !bytes.Equal(a, b) {
		t.Fatalf("Marshal: %s, want %s", a, b)
	}
}

// TestProviderGroupsEncodedWithoutCopies: a provider's groups, a map
// entry for each of its models in a group, are encoded with a fixed
// number of allocations, not two for each entry as encoding/json's copy
// of each key and value through reflect makes.
func TestProviderGroupsEncodedWithoutCopies(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	groups := map[string][]string{}
	tests := map[string]string{}
	for i := range 60 {
		groups[fmt.Sprintf("model-%d", i)] = []string{"group/a", "group/b"}
		tests[fmt.Sprintf("model-%d", i)] = "codex"
	}
	row := providerJSON{ID: "relay", Groups: groups, TestsAs: tests}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	n := testenv.AllocsPerRun(50, func() {
		buf.Reset()
		if err := enc.Encode(&row); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(buf.String(), `"groups":{"model-0":["group/a","group/b"],"model-1":`) {
		t.Fatalf("encoded %s", buf.String())
	}
	// 120 entries: 240 copies and more through reflect
	if n > 12 {
		t.Errorf("a row with 120 map entries: %v allocations, want at most 12", n)
	}
}
