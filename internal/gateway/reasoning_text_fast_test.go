package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// withReasoningTextAsWas is withReasoningText as it was: every item
// decoded whole, its texts copied, whether or not its kind was read.
func withReasoningTextAsWas(body []byte, required bool) (_ []byte, placed bool) {
	if !bodyHas(body, `"reasoning"`) && !bodyHas(body, `_call"`) &&
		!bodyHas(body, `_output"`) {
		return body, false
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body, false
	}
	items, isList := inputList(q["input"])
	if !isList {
		return body, false
	}
	changed := false
	kinds := make([]stepKind, len(items))
	for i, raw := range items {
		var it struct {
			Type    string  `json:"type"`
			Role    string  `json:"role"`
			Summary []rText `json:"summary"`
			Content []rText `json:"content"`
			Enc     string  `json:"encrypted_content"`
		}
		if decodeJSONView(raw, &it) != nil {
			continue
		}
		kinds[i] = stepKindOf(it.Type, it.Role)
		if it.Type != "reasoning" ||
			slices.ContainsFunc(it.Content, func(c rText) bool { return c.Type == "reasoning_text" && c.Text != "" }) {
			continue
		}
		// the offer stops at an item that rides a seal: it replays to the
		// upstream that sealed it as it came (#1445), and a summary beside
		// a seal is no text of the conversation's own
		if !required && it.Enc != "" {
			continue
		}
		var b strings.Builder
		for _, s := range it.Summary {
			b.WriteString(s.Text)
		}
		if b.Len() == 0 {
			if !required {
				// an item with no text to give goes as it came: no
				// placeholder is put in for an upstream that reads what
				// it is given without refusing its absence
				continue
			}
			b.WriteString(noReasoning)
		}
		var m map[string]json.RawMessage
		if decodeJSONView(raw, &m) != nil {
			continue
		}
		m["content"], _ = json.Marshal([]map[string]string{{"type": "reasoning_text", "text": b.String()}})
		if nb, err := marshalJSON(m); err == nil {
			items[i], changed = nb, true
		}
	}
	if required {
		// a step that needs one leads with a reasoning item: DeepSeek
		// refuses the request over a step without (#1592, #1822)
		none, _ := json.Marshal(noReasoningItem())
		if led, ok := reasonFirst(items, kinds, json.RawMessage(none)); ok {
			placed = len(led) > len(items)
			items, changed = led, true
		}
	}
	if !changed {
		return body, false
	}
	q["input"], _ = marshalJSON(items)
	nb, err := marshalJSON(q)
	if err != nil {
		return body, false
	}
	return nb, placed
}

// codexReplay is a 2 MB Codex turn as a relay replays it: its whole
// history, with reasoning items that ride a seal before each step.
func codexReplay(words int) []byte {
	body := largeConversation(provider.Responses, "gpt-5.5", words)
	rs := []byte(`{"type":"reasoning","summary":[{"type":"summary_text","text":"Reading the file."}],"encrypted_content":"gAAAAABsealed=="},{"type":"function_call",`)
	return bytes.ReplaceAll(body, []byte(`{"type":"function_call",`), rs)
}

// The reasoning a relay replays as text is what decoding every item whole
// gave, for every item a request can hold — a type escaped, cased, given
// twice or of the wrong kind, texts of every shape, seals or none — when
// the upstream needs it or is only offered it; and a long Codex history
// offered it is read without a copy of its texts.
func TestReasoningTextReadsTypesFirst(t *testing.T) {
	items := []string{
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}`,
		`{"type":"message","role":"user","content":"plain"}`, `{"role":"user","content":"no type"}`,
		`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`,
		`{"type":"reasoning","summary":[{"type":"summary_text","text":"thought"}]}`,
		`{"type":"reasoning","summary":[{"type":"summary_text","text":"a"},{"text":"b"}],"encrypted_content":"seal"}`,
		`{"type":"reasoning","summary":[],"encrypted_content":"seal"}`, `{"type":"reasoning","summary":[]}`,
		`{"type":"reasoning","content":[{"type":"reasoning_text","text":"had"}]}`,
		`{"type":"reasoning","content":"text","summary":[{"text":"x"}]}`, `{"type":"reasoning","summary":"x"}`,
		`{"type":"reasoning","summary":[{"text":5}]}`, `{"type":"reasoning","encrypted_content":7}`,
		`{"Type":"reasoning","summary":[{"text":"cased"}]}`, `{"TYPE":"reasoning","summary":[{"text":"upper"}]}`,
		`{"type":"reasoning","summary":[{"text":"escaped"}]}`, `{"type":"Reasoning","summary":[{"text":"no"}]}`,
		`{"type":"message","type":"reasoning","summary":[{"text":"twice"}]}`,
		`{"type":"reasoning","type":"message","summary":[{"text":"twice"}]}`,
		`{"type":null,"summary":[{"text":"null"}]}`, `{"type":7,"summary":[{"text":"n"}]}`, `{"type":["reasoning"]}`,
		`{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"}`,
		`{"type":"function_call_output","call_id":"c1","output":"out"}`, `{"type":"custom_tool_call","call_id":"c2","input":"x"}`,
		`{"type":"message","role":"developer","content":[{"type":"input_text","text":"dev"}]}`,
		`null`, `"text"`, `7`, `[]`, `{}`, `{"type":"reasoning","summary":[{"text":"é 漢字 \"q\""}]}`,
	}
	r := rand.New(rand.NewPCG(5, 8))
	for i := range 30000 {
		n := r.IntN(6)
		var parts []string
		for range n {
			parts = append(parts, items[r.IntN(len(items))])
		}
		body := []byte(`{"model":"m","reasoning":{"effort":"low"},"input":[` + strings.Join(parts, ",") + `]}`)
		if r.IntN(20) == 0 {
			body = []byte(`{"model":"m","input":"reasoning _call\" _output\""}`)
		}
		for _, required := range []bool{false, true} {
			got, placed := withReasoningText(slices.Clone(body), required)
			want, wasPlaced := withReasoningTextAsWas(slices.Clone(body), required)
			if !bytes.Equal(got, want) || placed != wasPlaced {
				t.Fatalf("%d required %v: %s\ngave %s %v\nwas %s %v", i, required, body, got, placed, want, wasPlaced)
			}
		}
	}

	body := codexReplay(300_000)
	if got, _ := withReasoningText(body, false); !bytes.Equal(got, body) {
		t.Fatal("a sealed history offered its text changed")
	}
	if raceOn {
		return
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	for range 5 {
		withReasoningText(body, false)
	}
	runtime.ReadMemStats(&m1)
	if got := (m1.TotalAlloc - m0.TotalAlloc) / 5; got > uint64(len(body))/8 {
		t.Fatalf("a %d-byte body offered its reasoning allocated %d bytes", len(body), got)
	}
}

func BenchmarkReasoningText(b *testing.B) {
	for _, words := range []int{30_000, 300_000} {
		body := codexReplay(words)
		b.Run(fmt.Sprintf("%dKB", len(body)/1024), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for range b.N {
				withReasoningText(body, false)
			}
		})
	}
}
