package gateway

import (
	"bytes"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A Chat request read for its sizes alone (promptOf) comes to the same
// prompt as one read with every text kept (promptPieces), whatever shape
// its messages' content takes: the sizes are counted off the JSON, and a
// shape only decoding reads goes the long way.
func TestChatPromptSizesAsDecoded(t *testing.T) {
	const call = `{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"Read","arguments":"{\"file_path\":\"/a/b.go\"}"}}]}`
	for name, msgs := range map[string]string{
		"string":           `{"role":"tool","tool_call_id":"c1","content":"line one\nline \"two\" é 漢字 é 😀 \/ \t"}`,
		"lone surrogate":   `{"role":"tool","tool_call_id":"c1","content":"bad \ud83d tail \udc00"}`,
		"empty":            `{"role":"tool","tool_call_id":"c1","content":""}`,
		"null":             `{"role":"tool","tool_call_id":"c1","content":null}`,
		"missing":          `{"role":"tool","tool_call_id":"c1"}`,
		"parts":            `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"a\nb"},{"type":"text","text":"漢字"},{"type":"text"}]}`,
		"empty list":       `{"role":"tool","tool_call_id":"c1","content":[]}`,
		"null text":        `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":null},{"type":"text","text":"x"}]}`,
		"twice":            `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"first one","text":"2nd"}]}`,
		"image":            `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"shot"},{"type":"image_url","image_url":{"url":"https://x/y.png"}}]}`,
		"folded key":       `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","Text":"folded text here"}]}`,
		"escaped key":      `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"escaped key text"}]}`,
		"null type":        `{"role":"tool","tool_call_id":"c1","content":[{"type":null,"text":"typed null"}]}`,
		"number text":      `{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":12}]}`,
		"string element":   `{"role":"tool","tool_call_id":"c1","content":["bare string"]}`,
		"object content":   `{"role":"tool","tool_call_id":"c1","content":{"text":"an object"}}`,
		"function role":    `{"role":"function","tool_call_id":"c1","content":"from a function"}`,
		"said":             `{"role":"assistant","content":"I'll read it.\nNow.","reasoning_content":"think \"hard\" 想"}`,
		"said parts":       `{"role":"assistant","content":[{"type":"text","text":"one"},{"type":"image_url","image_url":{"url":"u"},"text":"alt"},{"type":"refusal","refusal":"no"}]}`,
		"said null":        `{"role":"assistant","content":null,"reasoning_content":null}`,
		"reasoning empty":  `{"role":"assistant","content":"x","reasoning_content":""}`,
		"reasoning number": `{"role":"assistant","content":"x","reasoning_content":5}`,
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"model":"m","messages":[{"role":"system","content":"be brief"},{"role":"user","content":"read b.go"},` + call + `,` + msgs + `,{"role":"user","content":"go on"}]}`)
			got := promptOf(provider.Chat, body)
			b, ok := promptPieces(provider.Chat, body)
			var want *Prompt
			if ok {
				want = b.prompt()
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("sizes alone:\n%+v\nkept:\n%+v", got, want)
			}
		})
	}
	// a long conversation, every kind of message in it
	body := largeConversation(provider.Chat, "m", 20_000)
	b, ok := promptPieces(provider.Chat, body)
	if !ok {
		t.Fatal("the conversation was not read")
	}
	if got, want := promptOf(provider.Chat, body), b.prompt(); !reflect.DeepEqual(got, want) {
		t.Fatalf("sizes alone:\n%+v\nkept:\n%+v", got, want)
	}
}

// Reading a long Chat conversation for its sizes copies none of its tool
// results or answers: each was decoded into a string of its own only to
// be counted, about the conversation's size again on every request.
func TestChatPromptSizesCopyNoTexts(t *testing.T) {
	if raceOn {
		t.Skip("-race allocates for itself what this counts (2 MB, not 0.3, on CI)")
	}
	body := largeConversation(provider.Chat, "m", 75_000)
	promptOf(provider.Chat, body) // warm: the lazy regexps, the pools
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if promptOf(provider.Chat, body) == nil {
		t.Fatal("the conversation was not read")
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > uint64(len(body))*3/4 {
		t.Fatalf("%d KB allocated to read the sizes of a %d KB conversation", got>>10, len(body)>>10)
	}
}

func BenchmarkChatPromptSizes(b *testing.B) {
	body := largeConversation(provider.Chat, "m", 75_000)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		promptOf(provider.Chat, body)
	}
}

// The same for a Responses request: what the assistant said, a piece a
// part, the tools' outputs and the sealed reasoning, counted off the JSON,
// come to the prompt read with every text kept.
func TestResponsesPromptSizesAsDecoded(t *testing.T) {
	const call = `{"type":"function_call","call_id":"c1","name":"Read","arguments":"{\"file_path\":\"/a/b.go\"}"}`
	for name, items := range map[string]string{
		"output string":     `{"type":"function_call_output","call_id":"c1","output":"line one\nline \"two\" é 漢字 😀 \/"}`,
		"output surrogate":  `{"type":"function_call_output","call_id":"c1","output":"bad \ud83d tail"}`,
		"output null":       `{"type":"function_call_output","call_id":"c1","output":null}`,
		"output missing":    `{"type":"function_call_output","call_id":"c1"}`,
		"output parts":      `{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"a\nb"},{"type":"input_text","text":"漢字"}]}`,
		"output image":      `{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"shot"},{"type":"input_image","image_url":"data:image/png;base64,iVBORw0KGgo="}]}`,
		"output folded":     `{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","TEXT":"folded"}]}`,
		"output number":     `{"type":"function_call_output","call_id":"c1","output":7}`,
		"output object":     `{"type":"function_call_output","call_id":"c1","output":{"text":"x"}}`,
		"custom output":     `{"type":"custom_tool_call_output","call_id":"c1","output":"patched"}`,
		"tool search":       `{"type":"tool_search_output","call_id":"c1","output":"found","tools":[{"type":"function","name":"Grep","parameters":{"type":"object"}}]}`,
		"said parts":        `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"one"},{"type":"output_text","text":"two \"2\""},{"type":"refusal","refusal":"no"}]}`,
		"said string":       `{"role":"assistant","content":"plain é"}`,
		"said null":         `{"type":"message","role":"assistant","content":null}`,
		"said missing":      `{"type":"message","role":"assistant"}`,
		"said number text":  `{"type":"message","role":"assistant","content":[{"type":"output_text","text":3}]}`,
		"said folded":       `{"type":"message","role":"assistant","content":[{"Type":"output_text","text":"x"}]}`,
		"said other role":   `{"type":"message","role":"tool","content":"odd"}`,
		"reasoning sealed":  `{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"` + strings.Repeat("QUJD", 2000) + `"}`,
		"reasoning escaped": `{"type":"reasoning","summary":[],"encrypted_content":"` + strings.Repeat(`ab\/cd`, 1000) + `"}`,
		"reasoning null":    `{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":null}`,
		"reasoning number":  `{"type":"reasoning","summary":[],"encrypted_content":12}`,
		"sealed on message": `{"type":"message","role":"assistant","content":"x","encrypted_content":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"model":"m","instructions":"be brief","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"read b.go"}]},` + call + `,` + items + `,{"role":"user","content":"go on"}]}`)
			got := promptOf(provider.Responses, body)
			b, ok := promptPieces(provider.Responses, body)
			var want *Prompt
			if ok {
				want = b.prompt()
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("sizes alone:\n%+v\nkept:\n%+v", got, want)
			}
		})
	}
	body := largeConversation(provider.Responses, "m", 20_000)
	b, ok := promptPieces(provider.Responses, body)
	if !ok {
		t.Fatal("the conversation was not read")
	}
	if got, want := promptOf(provider.Responses, body), b.prompt(); !reflect.DeepEqual(got, want) {
		t.Fatalf("sizes alone:\n%+v\nkept:\n%+v", got, want)
	}
}

// Reading a long Responses conversation for its sizes copies none of its
// tools' outputs, answers or sealed reasoning.
func TestResponsesPromptSizesCopyNoTexts(t *testing.T) {
	if raceOn {
		t.Skip("-race allocates for itself what this counts (2 MB, not 0.3, on CI)")
	}
	body := sealedConversation()
	promptOf(provider.Responses, body)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if promptOf(provider.Responses, body) == nil {
		t.Fatal("the conversation was not read")
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > uint64(len(body))*3/4 {
		t.Fatalf("%d KB allocated to read the sizes of a %d KB conversation", got>>10, len(body)>>10)
	}
}

// sealedConversation is a long Codex conversation: before each call, a
// reasoning item sealed in ~6 KB of encrypted_content, as Codex sends one
// a step.
func sealedConversation() []byte {
	body := largeConversation(provider.Responses, "m", 75_000)
	sealed := []byte(`{"type":"reasoning","summary":[],"encrypted_content":"gAAAAAB` + strings.Repeat("aGVsbG8gd29ybGQ", 400) + `"},{"arguments":`)
	return bytes.ReplaceAll(body, []byte(`{"arguments":`), sealed)
}

func BenchmarkResponsesPromptSizes(b *testing.B) {
	body := sealedConversation()
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		promptOf(provider.Responses, body)
	}
}
