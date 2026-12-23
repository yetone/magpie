package redact

import (
	"fmt"
	"testing"
)

// What a turn pays for one short text of a chat it sent before: a tool's
// name and arguments, a path, a line of an answer.
func BenchmarkRulesShortText(b *testing.B) {
	for _, s := range []string{"user", "call_41", "read the config file", "cd internal/gateway && go test ./... 2>&1 | tail -20",
		"The handler reads the body twice: once to find the model and once more to mask it. I'll keep the parsed form and hand it on, so the second read goes. Then the tests for both paths run again."} {
		b.Run(fmt.Sprint(len(s)), func(b *testing.B) {
			o := Options{Secrets: true, Personal: true}
			o.keys = takeKeys()
			defer giveKeys(o.keys)
			b.ReportAllocs()
			for b.Loop() {
				ruleSpans(s, o)
			}
		})
	}
}
