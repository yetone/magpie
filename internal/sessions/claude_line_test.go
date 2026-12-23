package sessions

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

// ccLineWas is what claudeContentOf made of a line before ccSaidLineOf
// (#2278): what it says of itself, and its parts, as a user's and as an
// assistant's.
type ccLineWas struct {
	Type, By, ID, Model string
	IsMeta              bool
	User, Assistant     []Part
}

func ccWas(b []byte) (ccLineWas, bool) {
	var l struct {
		Type         string          `json:"type"`
		IsMeta       bool            `json:"isMeta"`
		Entrypoint   string          `json:"entrypoint"`
		TurnOrigin   string          `json:"turnOrigin"`
		PromptSource string          `json:"promptSource"`
		Origin       json.RawMessage `json:"origin"`
		Message      struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil {
		return ccLineWas{}, false
	}
	parts := func(raw json.RawMessage, role string) []Part {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return []Part{textPart(role, text)}
		}
		var blocks []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
			Content  json.RawMessage `json:"content"`
		}
		if json.Unmarshal(raw, &blocks) != nil {
			return nil
		}
		var parts []Part
		for _, b := range blocks {
			switch b.Type {
			case "text":
				parts = append(parts, textPart(role, b.Text))
			case "thinking":
				parts = append(parts, Part{Role: role, Kind: "thinking", Text: b.Thinking})
			case "tool_use":
				parts = append(parts, Part{Role: role, Kind: "tool_use", Name: b.Name, Text: pretty(b.Input)})
			case "tool_result":
				parts = append(parts, Part{Role: "tool", Kind: "tool_result", Text: resultText(b.Content)})
			case "image":
				parts = append(parts, Part{Role: role, Kind: "image", Text: "[image]"})
			}
		}
		return parts
	}
	return ccLineWas{
		Type: l.Type, IsMeta: l.IsMeta, ID: l.Message.ID, Model: l.Message.Model,
		By:   ccBy(l.Entrypoint, l.TurnOrigin, l.PromptSource, ccOriginKind(l.Origin)),
		User: parts(l.Message.Content, "user"), Assistant: parts(l.Message.Content, "assistant"),
	}, true
}

func (l ccSaidLine) was() ccLineWas {
	parts := func(role string) (out []Part) {
		for _, s := range l.Said {
			out = append(out, s.part(role))
		}
		return out
	}
	return ccLineWas{
		Type: l.Type, IsMeta: l.IsMeta, ID: l.ID, Model: l.Model,
		By:   ccBy(l.Entrypoint, l.TurnOrigin, l.PromptSource, l.Origin),
		User: parts("user"), Assistant: parts("assistant"),
	}
}

// ccLineSame holds ccSaidLineOf to what was read of a line, and says whether
// it was read in one pass.
func ccLineSame(t *testing.T, line string) (once bool) {
	t.Helper()
	b := []byte(line)
	want, valid := ccWas(b)
	if got, ok := ccSaidLineDecoded(b); ok != valid || !reflect.DeepEqual(got.was(), want) {
		t.Fatalf("%.600s: by encoding/json\n got %+v (%v)\nwant %+v (%v)", line, got.was(), ok, want, valid)
	}
	// only a user's or an assistant's line was read at all
	said := valid && (want.Type == "user" || want.Type == "assistant") && (bytes.Contains(b, ccUserLine) || bytes.Contains(b, ccAssistant))
	if got, ok := ccSaidLineOf(b); ok != said || said && !reflect.DeepEqual(got.was(), want) {
		t.Fatalf("%.600s\n got %+v (%v)\nwant %+v (%v)", line, got.was(), ok, want, said)
	}
	if string(b) != line {
		t.Fatalf("%.600s: the line was changed", line)
	}
	l, once := ccSaidLineOnce(b)
	clear(b) // the next line is read into the same room
	if once && !l.said() {
		// another line's message is passed over
		if l.Type != want.Type {
			t.Fatalf("%.600s: in one pass its type is %q, want %q", line, l.Type, want.Type)
		}
	} else if once && !reflect.DeepEqual(l.was(), want) {
		t.Fatalf("%.600s: in one pass\n got %+v\nwant %+v", line, l.was(), want)
	}
	return once
}

// ccSaidLines are lines as Claude Code writes them, one of each kind.
var ccSaidLines = []string{
	`{"parentUuid":null,"isSidechain":false,"promptId":"p1","type":"user","message":{"role":"user","content":"fix \"it\"\nnow 世界 \ud83d\ude00"},"uuid":"u1","timestamp":"2026-12-23T01:02:03.004Z","permissionMode":"default","origin":{"kind":"human"},"promptSource":"typed","userType":"external","entrypoint":"cli","cwd":"/w","sessionId":"s1","version":"2.2.0","gitBranch":"main"}`,
	`{"parentUuid":"u1","isSidechain":false,"type":"user","isMeta":true,"message":{"role":"user","content":[{"type":"text","text":"<system-reminder>x</system-reminder>"}]},"entrypoint":"sdk-cli"}`,
	`{"type":"user","message":{"role":"user","content":"go"},"turnOrigin":"scheduled","promptSource":"system","origin":{"kind":"task-notification","server":"x"}}`,
	`{"parentUuid":"u1","isSidechain":false,"type":"user","message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}},{"type":"text","text":"look\tat it"}]},"imagePasteIds":[1]}`,
	`{"parentUuid":"a1","isSidechain":false,"type":"user","message":{"role":"user","content":[{"tool_use_id":"t1","type":"tool_result","content":"one\ntwo \u001b[1m","is_error":false}]},"toolUseResult":{"stdout":"one\ntwo","stderr":"","interrupted":false,"isImage":false},"sourceToolAssistantUUID":"a1"}`,
	`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t1","type":"tool_result","content":[{"type":"text","text":"Read"},{"type":"image","source":{"data":"iVBORw0KGgo=","media_type":"image/png","type":"base64"}},{"type":"tool_reference","tool_name":"Edit"},{"type":"text","text":""},{"type":"text","text":"last"},{"type":"text","text":"more"}]}]},"toolUseResult":[{"type":"text","text":"Read"}]}`,
	`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t1","type":"tool_result"},{"tool_use_id":"t2","type":"tool_result","content":[]},{"tool_use_id":"t3","type":"tool_result","content":null}]}}`,
	`{"parentUuid":"u1","isSidechain":false,"message":{"model":"claude-opus-5-6","id":"msg_1","type":"message","role":"assistant","content":[{"type":"thinking","thinking":"hm\nso","signature":"EqQBCg=="},{"type":"text","text":"done","citations":null}],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":3,"cache_creation":{"ephemeral_1h_input_tokens":0},"iterations":[]},"container":null},"requestId":"req_1","type":"assistant","uuid":"a1","timestamp":"2026-12-23T01:02:04.004Z"}`,
	`{"message":{"model":"claude-opus-5-6","id":"msg_1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls -la","n":[1,2.5e3,true,null],"o":{}},"caller":{"type":"direct"}},{"type":"tool_use","id":"t2","name":"Now","input":{}},{"type":"server_tool_use","name":"x","input":{"a":1}}]},"type":"assistant"}`,
	`{"message":{"model":"<synthetic>","id":"m","content":[{"type":"text","text":"API Error"}]},"type":"assistant","isApiErrorMessage":true}` + "\n",
}

// TestClaudeLineReadOnce: a line Claude Code writes is read in one pass, and
// says what encoding/json made of it.
func TestClaudeLineReadOnce(t *testing.T) {
	long := `{"message":{"content":[{"type":"tool_use","name":"Write","input":{"content":"` + strings.Repeat("a line\\n", 600) + `"}}]},"type":"assistant"}`
	nulls := ` {"type":"user","entrypoint":null,"message":{"model":null,"content":[null,{"type":"text","text":"a"}]}}`
	for _, line := range append([]string{long, nulls, `{"type":"user","message":null}`}, ccSaidLines...) {
		if !ccLineSame(t, line) {
			t.Errorf("left to encoding/json: %s", line)
		}
	}
}

// TestClaudeLineAsBefore: what no Claude Code writes is read as it was too:
// names in other letters or escaped, members twice, values of other kinds,
// and lines cut short or broken.
func TestClaudeLineAsBefore(t *testing.T) {
	values := []string{
		`null`, `true`, `false`, `1.5`, `"s"`, `""`, `"a\nb\ud83d"`, "\"\xff\"", `[]`, `[null]`, `[[]]`, `["a"]`, `{}`, `"user"`, `"human"`,
		`{"kind":"peer"}`, `{"Kind":"peer"}`, `{"kind":1}`, `{"kind":"a","kind":null}`,
		`[{"type":"text","text":"a"},{"type":"text","text":"<b>"}]`, `[{"text":"a","type":"text"}]`, `[{"type":"text"}]`, `[{"type":"text","text":null}]`,
		`[{"type":"text","text":1}]`, `[{"Type":"text","text":"a"}]`, `[{"type":"text","TEXT":"a"}]`, `[{"ty\u0070e":"text","text":"a"}]`, "[{\"type\":\"text\",\"te\u017ft\":\"a\"}]",
		`[{"type":"text","text":"a","text":"b"}]`, `[{"type":"text","text":"a","text":null}]`, `[{"type":"text","text":"a"},null]`, `[{"type":"text","text":"a"},3]`,
		`[{"type":"thinking","thinking":"a","text":"b"}]`, `[{"type":"image","text":"b"}]`, `[{"type":"other","text":"b"}]`,
		`[{"type":"tool_use","name":"n","input": { "a" : [ 1 , 2 ] } }]`, `[{"type":"tool_use","name":"n"}]`, `[{"type":"tool_use","name":null,"input":null}]`, `[{"input":"x","name":"n","type":"tool_use"}]`,
		`[{"type":"tool_result","content":"a"}]`, `[{"content":"a","type":"tool_result"}]`, `[{"type":"tool_result","content":{"a": 1}}]`, `[{"type":"tool_result","content": 5 }]`,
		`[{"type":"tool_result","content":[{"type":"text","text":"a"}, {"type":"image"}, null]}]`, `[{"type":"tool_result","content":["a"]}]`, `[{"type":"tool_result","content":[{"type":"text","text":2}]}]`,
		`[{"type":"tool_result","content":[{"type":"text","Text":"a"}]}]`, `[{"type":"tool_result","content":[{"type":"text","text":"a","text":"b"}]}]`, `[{"type":"tool_result","content":[{"type":"image","type":"text","text":"a"}]}]`,
		`[{"type":"tool_result","content":"a","content":"b"}]`, `[{"type":"tool_result","Content":"a"}]`,
		` [ { "type" : "text" , "text" : "a" } ] `,
	}
	names := []string{"type", "isMeta", "entrypoint", "turnOrigin", "promptSource", "origin", "message", "id", "model", "content", "other",
		"Type", "ISMETA", "ismeta", `t\u0079pe`, "Content", "me\u017f\u017fage", "é", ""}
	once := 0
	for _, n := range names {
		for _, v := range values {
			for _, line := range []string{
				`{"` + n + `":` + v + `,"message":{"content":"x"}}`,
				`{"type":"user","message":{"content":"x","id":"i"},"` + n + `":` + v + `}`,
				`{"type":"user","message":{"` + n + `":` + v + `}}`,
				`{"type":"assistant","message":{"content":[{"type":"text","text":"x"}],"` + n + `":` + v + `},"isMeta":true}`,
			} {
				if ccLineSame(t, line) {
					once++
				}
			}
		}
	}
	if once == 0 {
		t.Fatal("no line read in one pass")
	}
	for _, line := range []string{``, `{}`, `[]`, `null`, ` { } `, `{"type":"user"} {}`, `{"message":{"id":"a"},"message":{"model":"b"}}`, `{"message":{"id":"a"},"message":null}`,
		`{"message":{"id":"a"},"MESSAGE":{"id":"b"}}`, `{"message":{"content":` + strings.Repeat("[", 1500) + strings.Repeat("]", 1500) + `}}`,
		`{"type": "user","message":{"content":"x"}}`, `{"type" :"user","message":{"content":"x"}}`, `{"type": "user","message":{"content":"x"},"a":{"type":"user"}}`,
		`{"type":"attachment","attachment":{"type":"user"},"message":{"content":"x"}}`, `{"type":"system","message":{"content":[{"type":"text","text":"x"}]}}`,
		`{"message":{"content":[{"type":"text","text":"x"}]},"type":"system"}`, `{"type":"user","message":{"content":"x"}`,
		`{"type":"api-request-blob","message":{"type":"user","content":[{"type":"text","text":"x"}]}}`,
		`{"type":"assistant" ,"message":{"content":"x"}}`, `{"type":"","message":{"type":"user","content":"x"}}`} {
		ccLineSame(t, line)
	}
	r := rand.New(rand.NewPCG(2278, 3))
	for _, line := range ccSaidLines {
		for i := range len(line) {
			ccLineSame(t, line[:i])
		}
		for range 2000 { // a few bytes of it changed, dropped or said twice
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
			ccLineSame(t, string(b))
		}
	}
}

// TestClaudeLineKeepsLittle: a tool's answer is made once, not decoded out of
// two copies, and neither the copy Claude Code writes for its own use nor a
// picture is made at all.
func TestClaudeLineKeepsLittle(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	const size = 1 << 20
	words, picture := strings.Repeat(`word \"x\"\n`, size/11), strings.Repeat("A", size)
	for _, c := range []struct {
		name, line string
		most       int64
	}{
		{"an answer", `{"type":"user","message":{"content":[{"type":"tool_result","content":"` + words + `"}]},"toolUseResult":{"stdout":"` + words + `"}}`, size * 5 / 4},
		{"an answer in blocks", `{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"` + words + `"}]}]},"toolUseResult":[{"text":"` + words + `"}]}`, size * 5 / 4},
		{"words", `{"type":"user","message":{"content":"` + words + `"}}`, size * 5 / 4},
		{"a file written", `{"message":{"content":[{"type":"tool_use","name":"Write","input":{"content":"` + words + `"}}]},"type":"assistant"}`, size * 5 / 4},
		{"another line's words", `{"type":"api-request-blob","message":{"content":"` + words + `"}}`, 1 << 10},
		{"a picture", `{"type":"user","message":{"content":[{"type":"image","source":{"data":"` + picture + `"}},{"type":"text","text":"look"}]}}`, size / 64},
		{"a picture in an answer", `{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"look"},{"type":"image","source":{"data":"` + picture + `"}}]}]}}`, size / 64},
	} {
		b := []byte(c.line)
		// a Fatal in testing.Benchmark is silent and measures nothing
		if l, ok := ccSaidLineOf(b); ok != (len(l.Said) > 0) || ok != !strings.Contains(c.line, "api-request-blob") {
			t.Errorf("%s: read as %q with %d blocks (%v)", c.name, l.Type, len(l.Said), ok)
		}
		r := testing.Benchmark(func(tb *testing.B) {
			tb.ReportAllocs()
			for range tb.N {
				ccSaidLineOf(b)
			}
		})
		if n := r.AllocedBytesPerOp(); n > c.most {
			t.Errorf("%s: %d bytes made, want at most %d", c.name, n, c.most)
		}
	}
}
