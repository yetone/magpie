package edit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The line a config file stops being JSON at, as whoever opens it to mend
// it counts them.
func TestJSONFaultNamesTheLine(t *testing.T) {
	for name, c := range map[string]struct {
		in    string
		line  int // not JSONC there
		comma int // a comma after a list's last value
	}{
		"empty":                    {"", 0, 0},
		"blank lines":              {"\n\n", 0, 0},
		"fine":                     {"{\n  \"a\": 1\n}\n", 0, 0},
		"comments":                 {"// one\n{\n  /* two\n  three */ \"a\": 1 // four\n}\n", 0, 0},
		"a missing comma":          {"{\n  \"a\": 1\n  \"b\": 2\n}\n", 3, 0},
		"a missing colon":          {"{\n  \"a\" 1\n}", 2, 0},
		"single quotes":            {"{\n  \"a\": 1,\n  'b': 2\n}", 3, 0},
		"cut short":                {"{\n  \"a\": {\n    \"b\": 1\n", 3, 0},
		"cut short in a string":    {"{\n  \"a\": \"b\n", 2, 0},
		"a comment never closed":   {"{\n  \"a\": 1 /* b\n}\n", 2, 0},
		"text after the end":       {"{\n  \"a\": 1\n}\n}\n", 4, 0},
		"a comma after the last":   {"{\n  \"a\": 1,\n}\n", 0, 2},
		"in a list":                {"{\n  \"a\": [\n    1,\n    2,\n  ],\n  \"b\": 2\n}\n", 0, 4},
		"a comment after it":       {"{\n  \"a\": 1, // b\n  /* c */\n}\n", 0, 2},
		"a comma alone":            {"{\n  ,\n}\n", 2, 0},
		"two commas":               {"{\n  \"a\": 1,,\n  \"b\": 2\n}\n", 2, 0},
		"both, the comma first":    {"{\n  \"a\": [1,],\n  \"b\" 2\n}\n", 3, 2},
		"a comma in a string":      {"{\n  \"a\": \"1,]\"\n}\n", 0, 0},
		"CRLF":                     {"{\r\n  \"a\": 1\r\n  \"b\": 2\r\n}\r\n", 3, 0},
		"a byte order mark":        {"\ufeff{\n  \"a\": 1\n  \"b\": 2\n}\n", 3, 0},
		"a mark and a last comma":  {"\ufeff{\n  \"a\": 1,\n}\n", 0, 2},
		"a value that is no value": {"{\n  \"a\": yes\n}\n", 2, 0},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(p, []byte(c.in), 0o644); err != nil {
				t.Fatal(err)
			}
			at := func(plain bool) (line int, comma bool) {
				err := JSONFault(p, plain)
				var bad *BadJSON
				if err != nil && !errors.As(err, &bad) {
					t.Fatal(err)
				}
				if bad == nil {
					return 0, false
				}
				return bad.Line, bad.Comma
			}
			if line, comma := at(false); line != c.line || comma {
				t.Errorf("line %d (comma %v), want %d", line, comma, c.line)
			}
			want, comma := c.line, false
			if c.comma > 0 {
				want, comma = c.comma, true
			}
			if line, got := at(true); line != want || got != comma {
				t.Errorf("for an app that takes no last comma: line %d (comma %v), want %d (%v)", line, got, want, comma)
			}
			if ok := ValidJSONC([]byte(strings.TrimPrefix(c.in, "\ufeff"))); strings.TrimSpace(c.in) != "" && ok != (c.line == 0) {
				t.Errorf("ValidJSONC says %v", ok)
			}
			// what setting a key in it says
			err := SetJSON(p, KV{Path: "z", Value: 1})
			if c.line == 0 {
				if err != nil {
					t.Error(err)
				}
				return
			}
			var bad *BadJSON
			if name == "a comma alone" {
				return // written over: dropLoneCommas mends it
			}
			if !errors.As(err, &bad) || bad.Line != c.line {
				t.Errorf("setting a key: %v, want line %d", err, c.line)
			}
			if b, _ := os.ReadFile(p); string(b) != c.in {
				t.Errorf("written over:\n%s", b)
			}
		})
	}
}

func TestJSONFaultOfAFileItCantRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := JSONFault(p, true); err != nil {
		t.Errorf("a file that isn't there: %v", err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no unreadable file by mode here")
	}
	if err := os.WriteFile(p, []byte("{}"), 0); err != nil {
		t.Fatal(err)
	}
	if err := JSONFault(p, false); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("one it may not read: %v", err)
	}
}

func TestDropTrailingCommas(t *testing.T) {
	for in, want := range map[string]string{
		"{\n  \"a\": 1\n}\n": "{\n  \"a\": 1\n}\n",
		"{\r\n  // one, ]\r\n  \"a\": [1, 2,], // two\r\n  \"b\": \",}\", /* three */\r\n}\r\n": "{\r\n  // one, ]\r\n  \"a\": [1, 2], // two\r\n  \"b\": \",}\" /* three */\r\n}\r\n",
		"\ufeff{\"a\": {\"b\": 1,},}": "\ufeff{\"a\": {\"b\": 1}}",
		"{ /* never closed":           "{ /* never closed",
		"":                            "",
	} {
		if got := string(DropTrailingCommas([]byte(in))); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

// A key twice at the top level leaves its last, the one JSON.parse reads,
// with everything around it as it was.
func TestDropRepeated(t *testing.T) {
	for in, want := range map[string]string{
		"{\n  // mine\n  \"a\": [\n    1, // one, \"a\"\n    2\n  ],\n  \"b\": {\"a\": 1, \"a\": 2},\n  \"a\": [3], // last\n  \"c\": 1\n}\n": "{\n  // mine\n  \"b\": {\"a\": 1, \"a\": 2},\n  \"a\": [3], // last\n  \"c\": 1\n}\n",
		"{\r\n  \"a\": 1,\r\n  \"a\": 2 /* , */ ,\r\n  \"b\": 0,\r\n  \"a\": 3,\r\n}\r\n":                                                     "{\r\n  \"b\": 0,\r\n  \"a\": 3,\r\n}\r\n",
		`{"a":"}","b":1,"\u0061":2,"d":3,"d":4}`: `{"b":1,"\u0061":2,"d":3,"d":4}`,
		`{"x":0,"a":1,"a":2}`:                    `{"x":0,"a":2}`,
		`{"a":1,"b":2}`:                          `{"a":1,"b":2}`,
		`{"a":1,"a":2`:                           `{"a":1,"a":2`,
		`[{"a":1,"a":2}]`:                        `[{"a":1,"a":2}]`,
		``:                                       ``,
	} {
		if got := string(DropRepeated([]byte(in), "a", "c")); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}
