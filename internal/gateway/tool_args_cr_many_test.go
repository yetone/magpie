package gateway

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Whether a call waits for the rest of a cut escape was looked for among
// all the calls so far at each line of the reply.
func TestManyCallsWithCRDontSlowEachLine(t *testing.T) {
	const calls, lines = 40_000, 80_000
	inOneGo(t, "40,000 calls and 80,000 lines", func() {
		tidy, said := &crTidy{proto: provider.Chat, sse: true}, 0
		say := func(ev, want string) {
			said += bytes.Count(tidy.write([]byte(ev+"\n\n")), []byte(want))
		}
		for i := range calls {
			say(fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":"c%d","type":"function","function":{"name":"put","arguments":"{\"a\":\"x\\ry\"}"}}]}}]}`, i, i), `{\"a\":\"xy\"}`)
		}
		if said != calls {
			t.Fatalf("%d calls came without their return", said)
		}
		for i := range lines {
			say(fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"content":"w%d "}}]}`, i), `"w`)
		}
		if said != calls+lines {
			t.Fatalf("%d of %d lines came", said-calls, lines)
		}
	})
}

// A call that ends with a cut escape held stops being waited for, and one
// cut later on is still put together, whatever other calls did.
func TestCutEscapesAreCountedByCall(t *testing.T) {
	tidy := &crTidy{proto: provider.Anthropic, sse: true}
	say := func(line, want string) {
		t.Helper()
		if got := string(tidy.write([]byte(line + "\n"))); got != want+"\n" {
			t.Errorf("%s\nwent on as\n%s", line, got)
		}
	}
	piece := func(i int, s string) string {
		return fmt.Sprintf(`data: {"delta":{"partial_json":"%s","type":"input_json_delta"},"index":%d,"type":"content_block_delta"}`, s, i)
	}
	stop := func(i int) string { return fmt.Sprintf(`data: {"type":"content_block_stop","index":%d}`, i) }
	say(piece(0, `a\\r`), piece(0, `a`))
	say(piece(1, `b\\r`), piece(1, `b`))
	if !tidy.cut() {
		t.Error("two cut escapes, and none is waited for")
	}
	say(stop(0), stop(0))
	if !tidy.cut() {
		t.Error("the second call's cut escape is no longer waited for")
	}
	say(piece(1, `\\n c`), piece(1, `\\r\\n c`))
	if tidy.cut() {
		t.Error("every escape is whole, and one is still waited for")
	}
	say(piece(1, `d\\r`), piece(1, `d`))
	say(stop(1), stop(1))
	say(stop(1), stop(1))
	if tidy.cut() {
		t.Error("every call ended, and an escape is still waited for")
	}
}
