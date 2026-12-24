package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// An element added to a list in an object file and taken out again leaves
// the file byte for byte as it was, however the user wrote the list.
func TestJSONItemInAnObject(t *testing.T) {
	mine := map[string]any{"hooks": []any{map[string]any{"type": "http", "url": "http://127.0.0.1:3425/x"}}}
	is := func(r gjson.Result) bool { return r.Get("hooks.0.url").String() == "http://127.0.0.1:3425/x" }
	for name, in := range map[string]string{
		"on lines":       "{\n  \"hooks\": {\n    \"Ask\": [\n      {\n        \"hooks\": [ { \"type\": \"command\", \"command\": \"a, b\" } ]\n      }\n    ],\n    \"Stop\": []\n  }\n}\n",
		"on one line":    "{\n  \"hooks\": { \"Ask\": [{ \"matcher\": \"Bash\" }, {\"matcher\":\"Edit\"}] },\n  \"model\": \"x\"\n}",
		"compact":        `{"model":"x","hooks":{"Ask":[{"matcher":"Bash"}]}}`,
		"tabs":           "{\n\t\"hooks\": {\n\t\t\"Ask\": [\n\t\t\t{ \"matcher\": \"Bash\" }\n\t\t]\n\t}\n}\n",
		"] on the line":  "{\n  \"hooks\": {\"Ask\": [\n    {\"matcher\": \"Bash\"},\n    {\"matcher\": \"Edit\"}]}\n}\n",
		"trailing comma": "{\n  \"hooks\": {\n    \"Ask\": [\n      { \"matcher\": \"Bash\" }, // mine\n    ],\n  },\n}\n",
		"a comment":      "{\n  \"hooks\": {\n    \"Ask\": [\n      { \"matcher\": \"Bash\" } // mine\n      // the end\n    ]\n  }\n}\n",
		"CRLF":           "{\r\n  \"hooks\": {\r\n    \"Ask\": [\r\n      { \"matcher\": \"Bash\" }\r\n    ]\r\n  }\r\n}\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := tmpFile(t, "settings.json", in)
			had := gjson.Parse(in).Get("hooks.Ask.#").Int()
			if err := AddJSONItem(p, "hooks.Ask", mine); err != nil {
				t.Fatal(err)
			}
			got, _ := GetJSONRaw(p, "hooks.Ask")
			items := gjson.Parse(got).Array()
			if strings.Contains(in, "//") {
				had = 1
			}
			if int64(len(items)) != had+1 || !is(items[len(items)-1]) {
				t.Fatalf("not the last of %d:\n%s", had+1, read(t, p))
			}
			if name == "CRLF" && strings.Count(read(t, p), "\n") != strings.Count(read(t, p), "\r\n") {
				t.Fatalf("line ends mixed: %q", read(t, p))
			}
			if ok, err := DropJSONItems(p, "hooks.Ask", is); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if out := read(t, p); out != in {
				t.Fatalf("not as it was:\n%q\nwas:\n%q", out, in)
			}
			if ok, err := DropJSONItems(p, "hooks.Ask", is); err != nil || ok {
				t.Fatal("dropped one that isn't there", ok, err)
			}
		})
	}
}

// The list and the object it is in are made when they aren't there, and
// what is there and isn't a list stays.
func TestAddJSONItemMakesTheList(t *testing.T) {
	for _, in := range []string{"", "{}\n", "{\n  \"model\": \"x\"\n}\n", "{\n  \"hooks\": {}\n}\n", "{\n  \"hooks\": {\n    \"Ask\": []\n  }\n}\n"} {
		p := tmpFile(t, "settings.json", in)
		if err := AddJSONItem(p, "hooks.Ask", "mine"); err != nil {
			t.Fatal(err)
		}
		if v, _ := GetJSONRaw(p, "hooks.Ask"); strings.Join(strings.Fields(v), "") != `["mine"]` {
			t.Fatalf("%q: %s", in, read(t, p))
		}
		if ok, err := DropJSONItems(p, "hooks.Ask", func(r gjson.Result) bool { return r.String() == "mine" }); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if v, _ := GetJSONRaw(p, "hooks.Ask"); v != "[]" {
			t.Fatalf("%q: left %q", in, v)
		}
	}
	for _, in := range []string{`{"hooks":"no"}`, `{"hooks":{"Ask":"no"}}`, `{"hooks":[]}`, `{"hooks":null}`, `{"hooks":{"Ask":{}}}`, `[1]`, `{"hooks":`} {
		p := tmpFile(t, "settings.json", in)
		if err := AddJSONItem(p, "hooks.Ask", "mine"); err == nil || read(t, p) != in {
			t.Fatalf("%s: %v, left %s", in, err, read(t, p))
		}
	}
}

// Another's element is taken from between others and the rest stays.
func TestDropJSONItemsAmongOthers(t *testing.T) {
	p := tmpFile(t, "settings.json", "{\n  \"a\": [\n    1, // one\n    2,\n    3,\n    2\n  ]\n}\n")
	if ok, err := DropJSONItems(p, "a", func(r gjson.Result) bool { return r.Int() == 2 }); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if out, want := read(t, p), "{\n  \"a\": [\n    1, // one\n    3\n  ]\n}\n"; out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

func TestPutJSONTextOnlyWhereItSaysTheSame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	const was = `{ "a": 1, // mine
    "b": [ 1,2 ] }`
	put := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string { b, _ := os.ReadFile(path); return string(b) }
	put("{\n  \"x\": 0,\n  \"hooks\": " + was + "\n}\n")
	whole := read()
	if got, ok := JSONText(path, "hooks"); !ok || got != was {
		t.Fatalf("read %q, %v", got, ok)
	}
	if _, ok := JSONText(path, "none"); ok {
		t.Fatal("read a value that isn't there")
	}
	put("{\n  \"x\": 0,\n  \"hooks\": {\"a\": 1, \"b\": [1, 2]}\n}\n")
	if ok, err := PutJSONText(path, "hooks", was); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if read() != whole {
		t.Errorf("put back:\n%s\nwant:\n%s", read(), whole)
	}
	changed := "{\n  \"x\": 0,\n  \"hooks\": {\"a\": 1, \"b\": [1, 3]}\n}\n"
	put(changed)
	if ok, err := PutJSONText(path, "hooks", was); err != nil || ok || read() != changed {
		t.Errorf("a value changed since was written over: %v %v\n%s", ok, err, read())
	}
}
