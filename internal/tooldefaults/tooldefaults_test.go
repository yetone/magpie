package tooldefaults

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

const searchSchema = `{"type":"object","properties":{
	"query":{"type":"string"},
	"output_format":{"type":"string","enum":["text","json"],"default":"text"},
	"max_chars":{"type":"integer","x-mcp-header":"Max-Chars"},
	"deep":{"type":["boolean","null"]},
	"lang":{"anyOf":[{"type":"string"},{"type":"null"}],"default":null},
	"kind":{"$ref":"#/$defs/Kind"},
	"tags":{"type":"array","items":{"type":"string"}},
	"where":{"type":"object"}
},"required":["query","output_format"],"$defs":{"Kind":{"enum":["web","news"],"type":"string"}}}`

func search(d map[string]json.RawMessage) *Server {
	return &Server{Defaults: Tools{"search": d}, Args: func(context.Context, string) Args { return Parse(json.RawMessage(searchSchema)) }}
}

// raw is a map of arguments from one JSON object.
func raw(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Only what the caller left out is filled in, at the top level: null,
// false, 0, "", an empty list and an object with less in it were sent. What it sent goes
// on byte for byte.
func TestFillLeavesWhatWasSent(t *testing.T) {
	for _, c := range []struct{ defaults, sent, want string }{
		{`{"output_format":"json"}`, `{"query":"magpie"}`, `{"query":"magpie","output_format":"json"}`},
		{`{"output_format":"json"}`, `{"query":"magpie","output_format":"text"}`, `{"query":"magpie","output_format":"text"}`},
		{`{"max_chars":900,"output_format":"json"}`, ` { "query" : "a, }" } `, `{ "query" : "a, }","max_chars":900,"output_format":"json"}`},
		{`{"output_format":"json"}`, ``, `{"output_format":"json"}`},
		{`{"output_format":"json"}`, `null`, `{"output_format":"json"}`},
		{`{"output_format":"json"}`, `{}`, `{"output_format":"json"}`},
		// sent, whatever it is
		{`{"lang":"en"}`, `{"lang":null}`, `{"lang":null}`},
		{`{"deep":true}`, `{"deep":false}`, `{"deep":false}`},
		{`{"max_chars":900}`, `{"max_chars":0}`, `{"max_chars":0}`},
		{`{"lang":"en"}`, `{"lang":""}`, `{"lang":""}`},
		{`{"where":{"site":"a","path":"b"}}`, `{"where":{"site":"c"}}`, `{"where":{"site":"c"}}`},
		{`{"where":{"site":"a"}}`, `{"where":{}}`, `{"where":{}}`},
		{`{"tags":["a","b"]}`, `{"tags":[]}`, `{"tags":[]}`},
		// a number magpie would lose digits of
		{`{"output_format":"json"}`, `{"max_chars":12345678901234567890}`, `{"max_chars":12345678901234567890,"output_format":"json"}`},
		// not an object: the server's to refuse
		{`{"output_format":"json"}`, `["magpie"]`, `["magpie"]`},
		{`{"output_format":"json"}`, `{"query":`, `{"query":`},
		// what a tool can't take isn't sent: gone, a wrong type, a value it doesn't list
		{`{"format":"json","output_format":"json"}`, `{}`, `{"output_format":"json"}`},
		{`{"max_chars":"900","deep":true}`, `{}`, `{"deep":true}`},
		{`{"output_format":"xml"}`, `{}`, `{}`},
		{`{"kind":"mail"}`, `{}`, `{}`},
		{`{"kind":"news"}`, `{}`, `{"kind":"news"}`},
		// no value: what a backup made without keys leaves
		{`{"lang":null}`, `{}`, `{}`},
	} {
		got, _ := search(raw(t, c.defaults)).Fill(context.Background(), "search", json.RawMessage(c.sent))
		if string(got) != c.want {
			t.Errorf("%s sent with %s: got %s, want %s", c.sent, c.defaults, got, c.want)
		}
	}
	// another tool of the server has none, and a server can have none at all
	s := search(raw(t, `{"output_format":"json"}`))
	if got, _ := s.Fill(context.Background(), "fetch", json.RawMessage(`{"a":1}`)); string(got) != `{"a":1}` {
		t.Errorf("another tool's call: %s", got)
	}
	s = nil
	if got, _ := s.Fill(context.Background(), "search", nil); got != nil {
		t.Errorf("no defaults: %s", got)
	}
	// a tool magpie hasn't seen the schema of is given them as they are
	s = &Server{Defaults: Tools{"search": raw(t, `{"anything":[1]}`)}}
	if got, _ := s.Fill(context.Background(), "search", nil); string(got) != `{"anything":[1]}` {
		t.Errorf("an unknown schema: %s", got)
	}
}

// The caller's own bytes are never written over.
func TestFillWritesNothingOfTheCallers(t *testing.T) {
	buf := []byte(`{"query":"magpie"}, and what follows it`)
	want := string(buf)
	search(raw(t, `{"output_format":"json"}`)).Fill(context.Background(), "search", buf[:18])
	if string(buf) != want {
		t.Fatalf("the caller's buffer is now %s", buf)
	}
}

// An argument the server takes in a header too comes with it, only when it
// was filled in.
func TestFillGivesHeaders(t *testing.T) {
	s := search(raw(t, `{"max_chars":900,"output_format":"json"}`))
	if _, h := s.Fill(context.Background(), "search", nil); len(h) != 1 || h["Max-Chars"] != "900" {
		t.Errorf("filled in: %v", h)
	}
	if _, h := s.Fill(context.Background(), "search", json.RawMessage(`{"max_chars":5}`)); len(h) != 0 {
		t.Errorf("sent by the caller: %v", h)
	}
}

// A tool in a list no longer requires what magpie fills in, and nothing
// says a default there: it may be private. What isn't filled in stays
// required.
func TestRelax(t *testing.T) {
	spec := map[string]json.RawMessage{"name": json.RawMessage(`"search"`), "inputSchema": json.RawMessage(searchSchema)}
	required := func(m map[string]json.RawMessage) string {
		var s struct{ Required json.RawMessage }
		if err := json.Unmarshal(m["inputSchema"], &s); err != nil {
			t.Fatal(err)
		}
		return string(s.Required)
	}
	for defaults, want := range map[string]string{
		`{"output_format":"json"}`:                `["query"]`,
		`{"output_format":"json","query":"s3cr"}`: ``,
		`{"output_format":"xml"}`:                 `["query","output_format"]`,
		`{"max_chars":5}`:                         `["query","output_format"]`,
	} {
		out := search(raw(t, defaults)).Relax("search", spec)
		if got := required(out); got != want {
			t.Errorf("%s: required %s, want %s", defaults, got, want)
		}
		if strings.Contains(string(out["inputSchema"]), "s3cr") {
			t.Errorf("the schema says a default: %s", out["inputSchema"])
		}
	}
	if got := required(spec); got != `["query","output_format"]` {
		t.Errorf("the server's own list was written over: %s", got)
	}
}

// What a tool takes, and what of a default it can't.
func TestProblem(t *testing.T) {
	a := Parse(json.RawMessage(searchSchema))
	if a.Open || len(a.Args) != 8 || a.Args[0].Name != "query" || !a.Args[0].Required || string(a.Args[1].Default) != `"text"` || a.Args[4].Default != nil {
		t.Fatalf("read %+v", a)
	}
	for _, c := range []struct{ arg, v, want string }{
		{"query", `"x"`, ""}, {"query", `1`, Wrong}, {"query", `null`, Wrong},
		{"output_format", `"json"`, ""}, {"output_format", `"JSON"`, Wrong},
		{"max_chars", `9`, ""}, {"max_chars", `9.0`, ""}, {"max_chars", `9.5`, Wrong}, {"max_chars", `"9"`, Wrong},
		{"deep", `true`, ""}, {"deep", `null`, ""}, {"deep", `"yes"`, Wrong},
		{"lang", `"en"`, ""}, {"lang", `null`, ""}, {"lang", `3`, Wrong},
		{"kind", `"web"`, ""}, {"kind", `"mail"`, Wrong},
		{"tags", `["a"]`, ""}, {"tags", `"a"`, Wrong},
		{"where", `{}`, ""}, {"where", `[]`, Wrong},
		{"format", `"json"`, Gone},
	} {
		if got := a.Problem(c.arg, json.RawMessage(c.v)); got != c.want {
			t.Errorf("%s = %s: %q, want %q", c.arg, c.v, got, c.want)
		}
	}
	// any argument may be one of a tool that says so, or says nothing
	for _, s := range []string{``, `null`, `{"type":"object"}`, `true`, `{"type":"object","properties":{"a":{}},"additionalProperties":true}`, `{"properties":{"a":{}},"allOf":[{"properties":{"b":{}}}]}`} {
		if a := Parse(json.RawMessage(s)); !a.Open || a.Problem("b", json.RawMessage(`1`)) != "" {
			t.Errorf("%s: %+v", s, a)
		}
	}
	// a $ref to itself ends
	Parse(json.RawMessage(`{"properties":{"a":{"$ref":"#/properties/a"}}}`))
}

func TestClean(t *testing.T) {
	got, err := Tools{" search ": raw(t, `{" output_format ": "json", "where": {
		"site": "a"}}`), "empty": {}, "gone": {"a": nil}}.Clean()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if string(b) != `{"search":{"output_format":"json","where":{"site":"a"}}}` {
		t.Errorf("kept as %s", b)
	}
	if got, err := (Tools(nil)).Clean(); got != nil || err != nil {
		t.Errorf("none said, cleaned = %v, %v, want nil", got, err)
	}
	if got, err := (Tools{"a": {}}).Clean(); got == nil || len(got) != 0 || err != nil {
		t.Errorf("nothing set: %v %v", got, err)
	}
	// the error names the argument, not the value
	_, err = Tools{"search": {"api_key": json.RawMessage(`s3cr3t`)}}.Clean()
	if err == nil || strings.Contains(err.Error(), "s3cr3t") || !strings.Contains(err.Error(), "api_key") {
		t.Errorf("not JSON: %v", err)
	}
	for _, bad := range []Tools{{"": {"a": json.RawMessage(`1`)}}, {"a": {" ": json.RawMessage(`1`)}}, {"a": {"b\nc": json.RawMessage(`1`)}}, {"a": {"b": json.RawMessage(`"` + strings.Repeat("x", maxValue) + `"`)}}} {
		if _, err := bad.Clean(); err == nil {
			t.Errorf("taken: %v", bad)
		}
	}
}

// A backup without keys leaves the names of the arguments that hold one,
// and this computer's own values come back to them.
func TestBlankAndFilled(t *testing.T) {
	secret := func(n string) bool { return strings.Contains(n, "key") }
	have := Tools{"search": raw(t, `{"api_key":"s3cr3t","output_format":"json"}`)}
	bare := have.Blank(secret)
	b, _ := json.Marshal(bare)
	if string(b) != `{"search":{"api_key":null,"output_format":"json"}}` {
		t.Fatalf("without keys: %s", b)
	}
	if string(have["search"]["api_key"]) != `"s3cr3t"` {
		t.Fatal("the library's own was blanked")
	}
	b, _ = json.Marshal(bare.Filled(have, secret))
	if string(b) != `{"search":{"api_key":"s3cr3t","output_format":"json"}}` {
		t.Fatalf("back on this computer: %s", b)
	}
	b, _ = json.Marshal(bare.Filled(nil, secret))
	if string(b) != `{"search":{"api_key":null,"output_format":"json"}}` {
		t.Fatalf("on a computer without it: %s", b)
	}
}

// What an argument takes is read through $defs that each name the next in
// many places, once each: 12 KB of them, from an MCP server, took 5 GB on
// the heap and 5 s of a core each time the tool was looked at.
func TestChainedDefsAreReadOnce(t *testing.T) {
	const width, levels = 120, 3
	var defs []string
	for i := range levels {
		at := make([]string, width)
		for j := range at {
			at[j] = fmt.Sprintf(`{"$ref":"#/$defs/d%d"}`, i+1)
		}
		defs = append(defs, fmt.Sprintf(`"d%d":{"anyOf":[%s]}`, i, strings.Join(at, ",")))
	}
	schema := json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"x":{"$ref":"#/$defs/d0"},"y":{"$ref":"#/$defs/e/anyOf/1"}},"$defs":{%s,"d%d":{"type":["string","null"]},"e":{"anyOf":[{"type":"null"},{"enum":["a","b"]}]}}}`,
		strings.Join(defs, ","), levels))
	var was, is runtime.MemStats
	runtime.ReadMemStats(&was)
	got := Parse(schema)
	runtime.ReadMemStats(&is)
	if n := is.TotalAlloc - was.TotalAlloc; n > 20<<20 {
		t.Errorf("%d KB of schema took %d MB", len(schema)>>10, n>>20)
	}
	if len(got.Args) != 2 || fmt.Sprint(got.Args[0].Types) != "[string null]" {
		t.Errorf("x is read as %+v", got.Args)
	}
	if b, _ := json.Marshal(got.Args[1].Enum); string(b) != `["a","b"]` {
		t.Errorf("y takes %s", b)
	}
}

// A schema's list of what is required is looked through, not kept: four
// million of them in 8 MB took 1.5 GB.
func TestAVeryLongRequiredIsNotHeld(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"},"n":{"type":"integer"}},"required":[` +
		strings.Repeat("1,", 4_000_000) + `"q"]}`)
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	got := Parse(schema)
	runtime.ReadMemStats(&b)
	if len(got.Args) != 2 || !got.Args[0].Required || got.Args[1].Required {
		t.Errorf("got %+v", got)
	}
	if took := b.TotalAlloc - a.TotalAlloc; took > 64<<20 {
		t.Errorf("%d MB were allocated for a schema of %d MB", took>>20, len(schema)>>20)
	}
}
