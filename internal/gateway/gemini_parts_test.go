package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const awkward = "a<b>&\u2028\"q\"\n\t\\ 中文😀\u0001"

// TestGeminiPartsWriteAsMaps: a part writes what json.Marshal writes of the
// map of it, and says beforehand how long that is.
func TestGeminiPartsWriteAsMaps(t *testing.T) {
	type o = map[string]any
	args := json.RawMessage(`{"a":"<x>","b":[1,2]}`)
	// json.Marshal leaves the keys of raw JSON where they are
	asGiven := json.RawMessage(`{ "z": "<\u003e>", "a": [ 1.0, {"y":1,"b":2} ], "z": 2 }`)
	for name, c := range map[string]struct {
		part geminiPart
		want o
	}{
		"text":                   {geminiPart{text: awkward}, o{"text": awkward}},
		"text and signature":     {geminiPart{text: "", signature: "s<"}, o{"text": "", "thoughtSignature": "s<"}},
		"media":                  {geminiPart{kind: gemMedia, name: "image/<p>", text: "AA+/=="}, o{"inlineData": o{"mimeType": "image/<p>", "data": "AA+/=="}}},
		"media of a tool":        {geminiPart{kind: gemMedia, name: "image/png", text: "AA", ofTool: true}, o{"inlineData": o{"mimeType": "image/png", "data": "AA"}}},
		"file":                   {geminiPart{kind: gemFile, name: "video/mp4", text: "https://x.test/?a=1&b=2"}, o{"fileData": o{"mimeType": "video/mp4", "fileUri": "https://x.test/?a=1&b=2"}}},
		"call":                   {geminiPart{kind: gemCall, name: "ls<", args: args}, o{"functionCall": o{"name": "ls<", "args": args}}},
		"call, id and signature": {geminiPart{kind: gemCall, name: "ls", id: "c&1", args: args, signature: "s"}, o{"functionCall": o{"name": "ls", "id": "c&1", "args": args}, "thoughtSignature": "s"}},
		"call as given":          {geminiPart{kind: gemCall, name: "ls", args: asGiven, asGiven: true}, o{"functionCall": o{"name": "ls", "args": asGiven}}},
		"response":               {geminiPart{kind: gemResponse, name: "ls<", key: "output", text: awkward}, o{"functionResponse": o{"name": "ls<", "response": o{"output": awkward}}}},
		"response with an id":    {geminiPart{kind: gemResponse, name: "ls", id: "c&1", key: "error", text: "x"}, o{"functionResponse": o{"name": "ls", "id": "c&1", "response": o{"error": "x"}}}},
	} {
		want, err := json.Marshal(c.want)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.part.append(nil); string(got) != string(want) {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
		if n, ok := c.part.size(); !ok || n != len(want) {
			t.Errorf("%s: size %d %v, want %d", name, n, ok, len(want))
		}
		// as a turn of one part and of three, alone and in a list
		for _, n := range []int{1, 3} {
			turn := geminiTurn{role: "us<er"}
			var parts []o
			for range n {
				turn.parts = append(turn.parts, c.part)
				parts = append(parts, c.want)
			}
			want, _ := json.Marshal(o{"role": "us<er", "parts": parts})
			got, err := json.Marshal(turn)
			if err != nil || string(got) != string(want) {
				t.Errorf("%s, %d parts:\n got %s %v\nwant %s", name, n, got, err, want)
			}
			if n, ok := turn.size(); !ok || n != len(want) {
				t.Errorf("%s: a turn's size %d %v, want %d", name, n, ok, len(want))
			}
			list, err := marshalBody(map[string]any{"contents": []geminiTurn{turn, turn}}, "contents")
			if want := `{"contents":[` + string(want) + `,` + string(want) + `]}`; err != nil || string(list) != want {
				t.Errorf("%s, in a list:\n got %s %v\nwant %s", name, list, err, want)
			}
		}
	}
	if turn := (geminiTurn{role: "user", parts: []geminiPart{{text: "x"}}}); true {
		if turn.spend(); turn.parts != nil {
			t.Error("a turn that was written keeps its parts")
		}
	}
}

// TestGeminiToolsWriteAsMaps: so do the declared functions.
func TestGeminiToolsWriteAsMaps(t *testing.T) {
	type o = map[string]any
	schema := json.RawMessage(`{"type":"object", "properties":{"b":{"type":"string"},"a":{}}}`)
	sorted := json.RawMessage(`{"properties":{"a":{},"b":{"type":"string"}},"type":"object"}`)
	for _, key := range []string{"parametersJsonSchema", "parameters"} {
		tools := &geminiTools{key: key, decls: []geminiDecl{{name: "ls", description: awkward, schema: schema}, {name: "pwd<", schema: schema}}}
		for n := range 3 {
			some := &geminiTools{key: key, decls: tools.decls[:n]}
			decls := make([]o, n)
			for i := range decls {
				decls[i] = o{"name": some.decls[i].name, key: sorted}
				if d := some.decls[i].description; d != "" {
					decls[i]["description"] = d
				}
			}
			want, _ := json.Marshal([]o{{"functionDeclarations": decls}})
			got, err := marshalBody(map[string]any{"tools": some}, "")
			if err != nil || string(got) != `{"tools":`+string(want)+`}` {
				t.Errorf("%d functions:\n got %s %v\nwant %s", n, got, err, want)
			}
			if alone, err := json.Marshal(some); err != nil || string(alone) != string(want) {
				t.Errorf("%d functions, by json.Marshal: %s %v", n, alone, err)
			}
			if size, ok := some.size(); !ok || size != len(want) {
				t.Errorf("%d functions: size %d %v, want %d", n, size, ok, len(want))
			}
		}
	}
}

// decodedAndEncoded is what a request's raw JSON was put through before.
func decodedAndEncoded(t *testing.T, raw string) string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%q: %v", raw, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestSortedJSON: raw JSON goes into a request to Gemini as decoding and
// encoding it writes it, without being decoded.
func TestSortedJSON(t *testing.T) {
	deep := strings.Repeat(`{"b":[`, 40) + `{"z":1,"a":2}` + strings.Repeat(`],"a":"\/"}`, 40)
	for _, raw := range []string{
		`{}`, ` { } `, `[]`, `[ ]`, `null`, `true`, `"x"`, `-0.0`, `1.50e+3`, `12345678901234567890`,
		`{"b":1,"a":2}`, `{"a":1,"b":2}`, ` { "b" : [ 1 , { "d" : 1 , "c" : [ ] } ] , "a" : { } } `,
		`{"a":1,"a":2}`, `{"a":1,"b":3,"a":2}`, `{"b":1,"b":2,"b":3}`, `{"a":{"x":1},"a":{"y":2}}`,
		`{"\u0062":1,"a":2}`, `{"\u0061":1,"a":2}`, `{"a":1,"\u0061":2}`, `{"a\/":1,"a.":2}`,
		`{"bb":1,"b":2,"":3,"b<":4}`, `{"é":1,"z":2,"中":3,"\ud83d\ude00":4,"\uffff":5}`,
		`"\/"`, `"\u0041"`, `"\u003c<\u003e>\u0026&"`, `"\u003C"`, `"\u2028 ` + "\u2028" + `"`, `"\b\f\n\r\t\"\\"`, `"\u000a\u0001\u001f"`,
		`"\ud83d\ude00 \ud800 \udc00x"`, `"\\u0041 \\/"`, `"a\\"`, "\"\x7f é 中文\"", "\"bad \xff\"", "\"\\n bad \xff\"", "{\"\xff\":1,\"a\":\"\xc3\"}",
		`{"q":1,"w":2,"e":3,"r":4,"t":5,"y":6,"u":7,"i":8,"o":9,"p":10,"a":11,"s":12,"d":13,"f":14,"g":15,"h":16,"j":17,"k":18}`,
		deep,
	} {
		want := decodedAndEncoded(t, raw)
		in := []byte(raw)
		if got := sortedJSON(in); string(got) != want {
			t.Errorf("%q:\n got %q\nwant %q", raw, got, want)
		}
		if string(in) != raw {
			t.Errorf("%q was written over: %q", raw, in)
		}
		if got := appendSortedJSON([]byte("x:"), in); string(got) != "x:"+want {
			t.Errorf("%q, after what is there: %q", raw, got)
		}
	}
	for _, raw := range []string{``, `{`, `{"a":}`, `[1,]`, `nul`, `{"a":1} x`, "\"\n\""} {
		if got := sortedJSON(json.RawMessage(raw)); string(got) != raw {
			t.Errorf("%q, which isn't JSON, became %q", raw, got)
		}
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	strs := []string{`"a"`, `"b"`, `"\u0061"`, `"a\/b"`, `"<"`, `"\u003c"`, `"中"`, `"\n"`, `""`, `"b\\"`}
	var gen func(depth int) string
	gen = func(depth int) string {
		sp := func() string { return []string{"", "", " ", "\n\t"}[rnd.IntN(4)] }
		k := rnd.IntN(6)
		if depth > 4 {
			k = rnd.IntN(3)
		}
		switch k {
		case 0:
			return strs[rnd.IntN(len(strs))]
		case 1:
			return []string{"1", "-2.50", "1E5", "0.1e-7"}[rnd.IntN(4)]
		case 2:
			return []string{"true", "false", "null"}[rnd.IntN(3)]
		case 3:
			var l []string
			for range rnd.IntN(4) {
				l = append(l, sp()+gen(depth+1)+sp())
			}
			return "[" + sp() + strings.Join(l, ",") + "]"
		}
		var l []string
		for range rnd.IntN(6) {
			l = append(l, sp()+strs[rnd.IntN(len(strs))]+sp()+":"+sp()+gen(depth+1)+sp())
		}
		return "{" + sp() + strings.Join(l, ",") + "}"
	}
	for range 20000 {
		raw := gen(0)
		if got, want := string(sortedJSON(json.RawMessage(raw))), decodedAndEncoded(t, raw); got != want {
			t.Fatalf("%q:\n got %q\nwant %q", raw, got, want)
		}
	}
}

// TestSortedJSONDeep: JSON nested deeper than it goes by itself is read and
// written whole, and takes no longer for each level around it.
func TestSortedJSONDeep(t *testing.T) {
	for _, n := range []int{sortedDeepest - 1, sortedDeepest, sortedDeepest + 1, jsonMaxDepth - 10} {
		raw := strings.Repeat(`{"b":`, n) + `{"z":1,"a":"\/"}` + strings.Repeat(`,"a":1}`, n)
		if got, want := string(appendSortedJSON([]byte("x:"), []byte(raw))), "x:"+decodedAndEncoded(t, raw); got != want {
			t.Errorf("%d deep: %.200q", n, got)
		}
	}
}

func contentsBuilt(t *testing.T, body []byte) []struct {
	Role  string
	Parts []struct {
		Text             *string
		FunctionCall     *struct{ ID, Name string }
		FunctionResponse *struct {
			ID, Name string
			Response map[string]string
		}
	}
} {
	t.Helper()
	var d struct {
		Contents []struct {
			Role  string
			Parts []struct {
				Text             *string
				FunctionCall     *struct{ ID, Name string }
				FunctionResponse *struct {
					ID, Name string
					Response map[string]string
				}
			}
		}
	}
	if err := json.Unmarshal(body, &d); err != nil {
		t.Fatalf("%v: %.300s", err, body)
	}
	return d.Contents
}

// TestGeminiManyCallsKeepTheirNames: each of more calls than are looked
// through one by one is answered once and under its own name, whatever the
// order of the results, and one that has no result is told so.
func TestGeminiManyCallsKeepTheirNames(t *testing.T) {
	const n = 3 * slabMost
	for _, order := range []string{"as called", "last first"} {
		call, res := Message{Role: "assistant"}, Message{Role: "user"}
		for i := range n {
			id := fmt.Sprint("c", i)
			call.Parts = append(call.Parts, Part{Kind: ToolCall, ID: id, Name: fmt.Sprint("fn", i), Args: json.RawMessage(`{}`)})
			if i != 5 {
				res.Parts = append(res.Parts, Part{Kind: ToolResult, CallID: id, Text: "said " + id})
			}
		}
		// asked again under the same id: the last name is the one
		call.Parts = append(call.Parts, Part{Kind: ToolCall, ID: "c7", Name: "fn7b", Args: json.RawMessage(`{}`)})
		if order == "last first" {
			slices.Reverse(res.Parts)
		}
		// a second answer, far from its call
		res.Parts = append(res.Parts, Part{Kind: ToolResult, CallID: "c9", Text: "again"})
		body, err := buildGemini(&Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "go"}}}, call, res}}, "gemini-3-pro")
		if err != nil {
			t.Fatal(err)
		}
		cs := contentsBuilt(t, body)
		if len(cs) != 3 || len(cs[2].Parts) != n {
			t.Fatalf("%s: %d turns, %d results in the last", order, len(cs), len(cs[len(cs)-1].Parts))
		}
		for _, p := range cs[2].Parts {
			r := p.FunctionResponse
			i := strings.TrimPrefix(r.ID, "c")
			name, said := "fn"+i, "said "+r.ID
			switch r.ID {
			case "c5":
				said = interruptedToolNote
			case "c7":
				name = "fn7b"
			}
			if r.Name != name || r.Response["output"] != said {
				t.Fatalf("%s: %s is answered as %s with %q", order, r.ID, r.Name, r.Response["output"])
			}
		}
	}
}

// TestGeminiCallNames: the name of a call far back is found too, one made
// after the map of them was as well, and of one never made there is none.
func TestGeminiCallNames(t *testing.T) {
	var c callNames
	if got := c.of("x"); got != "" {
		t.Errorf("a call never made is %q", got)
	}
	for round := range 3 {
		for i := range 2 * slabMost {
			c.add(fmt.Sprint(round, "-", i), fmt.Sprint("fn", round, "-", i))
		}
		for r := range round + 1 {
			for _, i := range []int{0, slabMost - 1, slabMost, 2*slabMost - 1} {
				if got, want := c.of(fmt.Sprint(r, "-", i)), fmt.Sprint("fn", r, "-", i); got != want {
					t.Errorf("round %d: %q, want %q", round, got, want)
				}
			}
		}
		if got := c.of("x"); got != "" {
			t.Errorf("a call never made is %q", got)
		}
	}
	// two calls under one id, both far back: the later is the one
	c = callNames{}
	c.add("twice", "first")
	c.add("twice", "second")
	for i := range 2 * slabMost {
		c.add(fmt.Sprint(i), "")
	}
	if got := c.of("twice"); got != "second" {
		t.Errorf("an id called twice is %q", got)
	}
}

// Code Assist (a Gemini CLI or Antigravity sign-in) is sent what a client
// gave as JSON with its keys where they were, and the Gemini API and Vertex
// AI with them in order: what each always was, so a conversation's cached
// start stays one. (plainSchema writes Antigravity's schemas anew.)
func TestCodeAssistKeepsTheClientsKeyOrder(t *testing.T) {
	r := &Request{
		Tools:       []Tool{{Name: "ls", Schema: json.RawMessage(`{ "type":"object", "properties":{"b":{"type":"string"},"a":{"type":"number"}} }`)}},
		ImageConfig: json.RawMessage(`{ "imageSize":"2K", "aspectRatio":"1:1" }`),
		Format:      &Format{Type: "json_schema", Schema: json.RawMessage(`{ "type":"object", "properties":{"d":{},"c":{}} }`)},
		Messages: []Message{
			{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}},
			{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c1", Name: "ls", Args: json.RawMessage(`{ "path":"/<x>", "all":true }`)}}},
			{Role: "tool", Parts: []Part{{Kind: ToolResult, CallID: "c1", Text: "ok"}}},
		},
	}
	given := []string{`{"path":"/\u003cx\u003e","all":true}`, `{"type":"object","properties":{"b":{"type":"string"},"a":{"type":"number"}}}`,
		`{"imageSize":"2K","aspectRatio":"1:1"}`, `{"type":"object","properties":{"d":{},"c":{}}}`}
	sorted := []string{`{"all":true,"path":"/\u003cx\u003e"}`, `{"properties":{"a":{"type":"number"},"b":{"type":"string"}},"type":"object"}`,
		`{"aspectRatio":"1:1","imageSize":"2K"}`, `{"properties":{"c":{},"d":{}},"type":"object"}`}
	gemini, err := buildGemini(r, "gemini-3-pro")
	if err != nil {
		t.Fatal(err)
	}
	vertex, err := buildVertex(r, "gemini-3-pro")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		body []byte
		want []string
	}{
		{"Gemini CLI", buildCodeAssistSent(r, "gemini-3-pro", ""), given},
		{"Antigravity", buildCodeAssistSent(r, "gemini-3-pro", "antigravity"), []string{given[0], sorted[1], given[2], given[3]}},
		{"Gemini", gemini, sorted},
		{"Vertex AI", vertex, sorted},
	} {
		if !json.Valid(c.body) {
			t.Fatalf("%s: not JSON: %s", c.name, c.body)
		}
		for _, w := range c.want {
			if !bytes.Contains(c.body, []byte(w)) {
				t.Errorf("%s: no %s in\n%s", c.name, w, c.body)
			}
		}
	}
}

// TestSettledHistoryIsNotCopied: with one answer to each call, and it in
// the turn after, the messages and the turns are used as they are.
func TestSettledHistoryIsNotCopied(t *testing.T) {
	r := longResponses(50)
	if got := dropSecondAnswers(r.Messages); &got[0] != &r.Messages[0] {
		t.Error("messages with no second answer were copied")
	}
	if n := testing.AllocsPerRun(10, func() { dropSecondAnswers(r.Messages) }); n > 0 && !raceOn {
		t.Errorf("%v allocations to see that nothing is answered twice", n)
	}
	call := func(id string) geminiPart { return geminiPart{kind: gemCall, id: id, name: "ls"} }
	res := func(id string) geminiPart { return geminiPart{kind: gemResponse, id: id, name: "ls"} }
	turns := []geminiTurn{
		{role: "user", parts: []geminiPart{{text: "go"}}},
		{role: "model", parts: []geminiPart{{text: "looking"}, call("a"), call("b")}},
		{role: "user", parts: []geminiPart{res("b"), res("a")}},
		{role: "model", parts: []geminiPart{call("")}},
		{role: "user", parts: []geminiPart{res("")}},
		{role: "model", parts: []geminiPart{{text: "done"}}},
	}
	if got := pairFunctionTurns(turns, false, false); &got[0] != &turns[0] || len(got) != len(turns) {
		t.Error("turns with nothing to answer were copied")
	}
	// a call with no id is answered by a response of its name alone
	other := []geminiTurn{turns[3], {role: "user", parts: []geminiPart{{kind: gemResponse, name: "cat"}}}}
	if got := pairFunctionTurns(other, false, false); len(got) != 2 || len(got[1].parts) != 2 || got[1].parts[0].name != "ls" {
		t.Errorf("a call another function answered isn't told so: %+v", got)
	}
	if got := newGeminiTurns(nil).done(); got != nil {
		t.Errorf("no messages are %v", got)
	}
	// answered, but two turns on: nothing is made up for it
	late := []geminiTurn{turns[0], {role: "model", parts: []geminiPart{call("a")}}, turns[0], {role: "user", parts: []geminiPart{res("a")}}}
	if got := pairFunctionTurns(late, false, false); len(got) != len(late) {
		t.Errorf("a call answered later is answered twice: %+v", got)
	}
}

// TestGeminiRefusesBrokenArguments: arguments that aren't JSON are an error,
// not a broken body.
func TestGeminiRefusesBrokenArguments(t *testing.T) {
	r := &Request{Messages: []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "go"}}},
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "a", Name: "ls", Args: json.RawMessage(`{"a":`)}}},
	}}
	if b, err := buildGemini(r, "gemini-3-pro"); err == nil {
		t.Errorf("Gemini is sent %s", b)
	}
	if b, err := buildVertex(r, "gemini-3-pro"); err == nil {
		t.Errorf("Vertex AI is sent %s", b)
	}
	for _, agent := range []string{"", "antigravity"} {
		if b := buildCodeAssistSent(r, "gemini-3-pro", agent); b != nil {
			t.Errorf("Code Assist (%q) is sent %s", agent, b)
		}
	}
	r.Messages = r.Messages[:1]
	r.Tools = []Tool{{Name: "ls", Schema: json.RawMessage(`{"a":`)}}
	if b, err := buildGemini(r, "gemini-3-pro"); err == nil {
		t.Errorf("Gemini is sent the tools of %s", b)
	}
}

// TestBuildGeminiAllocatesLittlePerTurn: a turn sent before costs no
// allocation of its own, nor does a picture in it a copy beside the body's.
func TestBuildGeminiAllocatesLittlePerTurn(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	for name, build := range map[string]func(*Request, string) ([]byte, error){"Gemini": buildGemini, "Vertex AI": buildVertex} {
		allocs := func(n int) float64 {
			req := longResponses(n)
			return testing.AllocsPerRun(5, func() { build(req, "gemini-3-pro") })
		}
		small, big := allocs(100), allocs(1100)
		if per := (big - small) / 1000; per > 0.5 {
			t.Errorf("%s: %.2f allocations a turn (%v for 100 turns, %v for 1100)", name, per, small, big)
		}
		pic := strings.Repeat("iVBORw0KGgo", 200_000) // 2.2 MB
		req := &Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Image, MediaType: "image/png", Data: pic}}}, {Role: "assistant", Parts: []Part{{Kind: Text, Text: "a picture"}}}}}
		var built []byte
		res := testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				built, _ = build(req, "gemini-3-pro")
			}
		})
		if !bytes.Contains(built, []byte(`"data":"iVBORw0KGgo`)) {
			t.Fatalf("%s: the picture isn't in the body: %.200s", name, built)
		}
		if got, most := res.AllocedBytesPerOp(), int64(len(built))*3/2; got > most {
			t.Errorf("%s: %d bytes allocated for a body of %d", name, got, len(built))
		}
	}
}

func BenchmarkBuildGemini(b *testing.B) {
	req := longResponses(700)
	b.ReportAllocs()
	for b.Loop() {
		buildGemini(req, "gemini-3-pro")
	}
}
