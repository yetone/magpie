package gateway

import (
	"fmt"
	"strings"
	"testing"
)

// chatToBuild is a coding agent's chat of about 1.3 MB as a builder makes
// it: a turn of text, a tool call and what the tool wrote.
func chatToBuild() map[string]any {
	code := strings.Repeat("\tif err := run(ctx, \"name\", x < 3 && y > 4); err != nil {\n\t\treturn fmt.Errorf(\"run %s: %w\", name, err)\n\t}\n", 25)
	text := strings.Repeat("The parser reads one line at a time and keeps the last good value. ", 6)
	var items []map[string]any
	for i := range 360 {
		id := fmt.Sprintf("call_%d", i)
		items = append(items,
			map[string]any{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": text}}},
			map[string]any{"type": "function_call", "call_id": id, "name": "Read", "arguments": `{"file_path":"/src/app/main.go","limit":200}`},
			map[string]any{"type": "function_call_output", "call_id": id, "output": code})
	}
	return map[string]any{"model": "m", "stream": true, "input": items, "instructions": text}
}

// The body sent upstream, written from the chat a builder made of it.
func BenchmarkBuildBody(b *testing.B) {
	out := chatToBuild()
	body, err := marshalBody(out, "")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		marshalBody(out, "")
	}
}
