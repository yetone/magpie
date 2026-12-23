package sessions

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
)

// cxItemWas is how codexContentOf read a line before cxItemOf (#2278).
func cxItemWas(b []byte) (l cxItemLine, ok bool) {
	var was struct {
		Payload struct {
			Type      string          `json:"type"`
			Role      string          `json:"role"`
			Name      string          `json:"name"`
			Arguments string          `json:"arguments"`
			Input     string          `json:"input"`
			Output    json.RawMessage `json:"output"`
			Content   []struct {
				Text string `json:"text"`
			} `json:"content"`
			Summary []struct {
				Text string `json:"text"`
			} `json:"summary"`
			Action struct {
				Command []string `json:"command"`
			} `json:"action"`
		} `json:"payload"`
	}
	if json.Unmarshal(b, &was) != nil {
		return l, false
	}
	p := &was.Payload
	l = cxItemLine{Type: p.Type, Role: p.Role, Name: p.Name, Arguments: p.Arguments, Input: p.Input,
		Command: strings.Join(p.Action.Command, " ")}
	var s []string
	for _, x := range p.Content {
		s = append(s, x.Text)
	}
	l.Content = strings.Join(s, "\n")
	s = nil
	for _, x := range p.Summary {
		s = append(s, x.Text)
	}
	l.Summary = strings.Join(s, "\n\n")
	// codexOutput as it was
	var o struct {
		Content string `json:"content"`
		Output  string `json:"output"`
	}
	switch raw := p.Output; {
	case json.Unmarshal(raw, &l.Output) == nil:
	case json.Unmarshal(raw, &o) == nil && o.Content != "":
		l.Output = o.Content
	case o.Output != "" && json.Unmarshal(raw, &o) == nil:
		l.Output = o.Output
	default:
		l.Output = string(raw)
	}
	return l, true
}

// cxItemSame holds cxItemOf to what it was on a line, and says whether it
// was read in one pass.
func cxItemSame(t *testing.T, line string) (once bool) {
	t.Helper()
	b := []byte(line)
	want, valid := cxItemWas(b)
	got, ok := cxItemOf(b)
	if ok != valid || got != want {
		t.Fatalf("%.400s\n got %+v (%v)\nwant %+v (%v)", line, got, ok, want, valid)
	}
	if string(b) != line {
		t.Fatalf("%.400s: the line was changed", line)
	}
	l, once := cxItemOnce(b)
	if once && l != want {
		t.Fatalf("%.400s: in one pass\n got %+v\nwant %+v", line, l, want)
	}
	return once
}

// cxItemLines are lines as Codex writes them, one of each kind.
var cxItemLines = []string{
	`{"timestamp":"2026-12-23T01:02:03.004Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"fix \"it\"\nnow"},{"type":"input_image","image_url":"data:image/png;base64,AAAA","detail":"auto"},{"type":"input_text","text":"世界 \ud83d\ude00"}]}}`,
	`{"timestamp":"2026-12-23T01:02:03.004Z","ordinal":12,"type":"response_item","payload":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","annotations":[],"logprobs":[],"text":"done"}],"phase":"final_answer"}}`,
	`{"type":"response_item","payload":{"type":"message","role":"developer","content":[]}}`,
	`{"type":"response_item","payload":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"**One**"},{"type":"summary_text","text":"two"}],"content":null,"encrypted_content":"gAAAA"}}`,
	`{"type":"response_item","payload":{"type":"function_call","id":"fc_1","name":"shell","namespace":null,"arguments":"{\"cmd\":\"ls -la\",\"n\":[1,2]}","call_id":"call_1"}}`,
	`{"type":"response_item","payload":{"type":"custom_tool_call","status":"completed","call_id":"call_2","name":"apply_patch","input":"*** Begin Patch\n*** End Patch"}}`,
	`{"type":"response_item","payload":{"type":"local_shell_call","action":{"type":"exec","command":["bash","-lc","ls"],"timeout_ms":1000,"env":null}}}`,
	`{"type":"response_item","payload":{"type":"web_search_call","status":"completed","action":{"type":"search","query":"q","queries":["q"]}}}`,
	`{"type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":"Chunk ID: 1\nOutput:\ta\\b"}}`,
	`{"type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":{"content":"in content","success":true}}}`,
	`{"type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":{"output":"in output","metadata":{"exit_code":0}}}}`,
	`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_2","output":[{"type":"input_text","text":"seen"}, {"type":"input_image","image_url":"data:image/png;base64,AAAA"}]}}`,
	`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_2","output":null}}` + "\n",
}

// TestCodexItemReadOnce: a line Codex writes is read in one pass, and says
// what encoding/json made of it.
func TestCodexItemReadOnce(t *testing.T) {
	for _, line := range cxItemLines {
		if !cxItemSame(t, line) {
			t.Errorf("left to encoding/json: %s", line)
		}
	}
}

// TestCodexItemAsBefore: what no Codex writes is read as it was too: names in
// other letters or escaped, members twice, values of other kinds, and lines
// cut short or broken.
func TestCodexItemAsBefore(t *testing.T) {
	values := []string{
		`null`, `true`, `1.5`, `"s"`, `""`, `"a\nb\ud83d"`, "\"\xff\"", `[]`, `[null]`, `[[]]`, `["a","b"]`, `["a",null]`, `["a",1]`, `{}`,
		`[{"text":"a"},{"text":"b"}]`, `[{"text":"a"},{}]`, `[{"text":null}]`, `[{"text":1}]`, `[{"Text":"a"}]`, `[{"te\u0078t":"a"}]`,
		`[{"text":"a","text":"b"}]`, `[{"text":"a","text":null}]`, `[{"text":"a"},null]`, "[{\"te\u017ft\":\"a\"}]",
		`{"command":["a","b"]}`, `{"command":[]}`, `{"command":null}`, `{"command":"a"}`, `{"command":["a",null,1]}`, `{"command":["a"],"command":["b","c"]}`,
		`{"Command":["a"]}`, `{"content":"a","output":"b"}`, `{"output":"b"}`, `{"content":"","output":""}`, `{"content":1,"output":"b"}`, `{"output":"b","content":[1]}`,
		` { "content" : "a" } `, `[ 1 , 2 ]  `,
	}
	names := []string{"type", "role", "name", "arguments", "input", "output", "content", "summary", "action", "id",
		"Type", "ROLE", `n\u0061me`, "arguMents", "\u017fummary", "encrypted_content", "é", ""}
	once := 0
	for _, n := range names {
		for _, v := range values {
			for _, line := range []string{
				`{"type":"response_item","payload":{"` + n + `":` + v + `}}`,
				`{"type":"response_item","payload":{"type":"function_call_output","` + n + `":` + v + `,"name":"n","output":"o"}}`,
				`{"` + n + `":` + v + `,"payload":{"role":"user"}}`,
				`{"payload":` + v + `}`,
			} {
				if cxItemSame(t, line) {
					once++
				}
			}
		}
	}
	if once == 0 {
		t.Fatal("no line read in one pass")
	}
	for _, line := range []string{``, `{}`, `[]`, `null`, `{"payload":{}} {}`, `{"Payload":{"role":"user"}}`, `{"payload":{"role":"a"},"payload":{"name":"b"}}`,
		`{"payload":{"role":"a"},"payload":null}`, `{"payload":{"role":"a"},"PAYLOAD":{"role":"b"}}`,
		`{"payload":{"content":[{"text":"a"}],"content":null}}`, `{"payload":{"summary":[{"text":"a"},{"text":"b"}]},"payload":{"summary":[{}]}}`} {
		cxItemSame(t, line)
	}
	r := rand.New(rand.NewPCG(2278, 1))
	for _, line := range cxItemLines {
		for i := range len(line) {
			cxItemSame(t, line[:i])
		}
		for range 3000 { // a few bytes of it changed, dropped or said twice
			b := []byte(line)
			for range 1 + r.IntN(3) {
				i := r.IntN(len(b))
				switch r.IntN(4) {
				case 0:
					b[i] = "\"\\{}[]:,0nN \x01\xff"[r.IntN(14)]
				case 1:
					b[i] ^= 0x20
				case 2:
					b = append(b[:i:i], b[i+1:]...)
				case 3:
					j := min(len(b), i+r.IntN(40))
					b = append(b[:j:j], b[i:]...)
				}
			}
			cxItemSame(t, string(b))
		}
	}
}

// TestCodexItemKeepsLittle: a tool's answer is made once, not decoded out of
// a copy, and a picture passed over isn't made at all.
func TestCodexItemKeepsLittle(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	const size = 1 << 20
	answer := []byte(`{"type":"response_item","payload":{"type":"function_call_output","output":"` + strings.Repeat(`word \"x\"\n`, size/11) + `"}}`)
	picture := []byte(`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"` + strings.Repeat("A", size) + `"},{"type":"input_text","text":"look"}]}}`)
	made := func(b []byte) int64 {
		r := testing.Benchmark(func(tb *testing.B) {
			tb.ReportAllocs()
			for range tb.N {
				if l, ok := cxItemOf(b); !ok || l.Output == "" && l.Content != "\nlook" {
					tb.Fatal(l.Type, ok)
				}
			}
		})
		return r.AllocedBytesPerOp()
	}
	if n := made(answer); n > size*5/4 {
		t.Errorf("%d bytes made for an answer of %d", n, size)
	}
	if n := made(picture); n > size/64 {
		t.Errorf("%d bytes made passing over a picture of %d", n, size)
	}
	if !bytes.Contains(answer, cxItem) {
		t.Fatal("not a response_item line")
	}
}
