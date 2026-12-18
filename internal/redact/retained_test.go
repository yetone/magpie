package redact

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// What masking keeps across requests is what it masked, not the requests
// it masked them in. A tool's output comes escaped (its new lines are \n),
// so the walk decodes it into a string of its own (unquoteJSONString), and
// each value found in it is cut from that string: kept as cut, a value of
// a few dozen bytes held the whole output for as long as magpie remembered
// the value. A serve daemon masking for two days held 1.4 GB of decoded
// strings no request still had (#9996). Here each request carries a large
// tool output with new values of every kind kept for a later turn (a key,
// an email, a public address, a home folder's user name), and the heap
// left once the requests are gone stays far below the outputs' size.
func TestMaskedValuesHoldNoRequestBody(t *testing.T) {
	const requests, size = 48, 512 << 10
	line := "ok  internal/build/compile.go:212\tbuilt in 3.2s, nothing to report\n"
	filler := strings.Repeat(line, size/len(line))
	body := func(i int) []byte {
		out := fmt.Sprintf("deploying as ghp_%036d\nmail jane.doe%d@gmail.com when done\nssh root@45.%d.%d.17\nlogs in /Users/kzhou%c%c/deploy/out.log\n%s",
			i, i, 60+i/200, i%200+1, 'a'+i%26, 'a'+i/26%26, filler)
		b, err := json.Marshal(map[string]any{
			"model": "claude-sonnet-5-5",
			"messages": []any{
				map[string]any{"role": "user", "content": "deploy it"},
				map[string]any{"role": "user", "content": []any{
					map[string]any{"type": "tool_result", "tool_use_id": fmt.Sprintf("toolu_%04d", i), "content": out},
				}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	for _, shape := range []bool{false, true} {
		Forget()
		kinds := map[string]int{}
		o := Options{Secrets: true, Personal: true, Kinds: map[string]bool{"home": true, "ip": true}, Shape: shape, Seen: func(h Hit) { kinds[h.Kind]++ }}
		MaskJSON(body(0), o) // what runs once (patterns, pools) is made before the count starts
		before := heap()
		for i := 1; i <= requests; i++ {
			if _, n := MaskJSON(body(i), o); n == 0 {
				t.Fatalf("shape %v: request %d masked nothing", shape, i)
			}
		}
		after := heap()
		for _, k := range []string{"API_KEY", "EMAIL", "IP", "USERNAME"} {
			if kinds[k] == 0 {
				t.Errorf("shape %v: no %s masked (%v): the test no longer keeps that kind of value", shape, k, kinds)
			}
		}
		var grown uint64
		if after > before {
			grown = after - before
		}
		t.Logf("shape %v: %d requests of %d KB each left the heap %d KB larger (%v)", shape, requests, size>>10, grown>>10, kinds)
		if limit := uint64(requests * size / 8); grown > limit {
			t.Errorf("shape %v: %d requests of a %d KB tool output each left the heap %d KB larger (at most %d KB): what was masked holds the outputs it was cut from",
				shape, requests, size>>10, grown>>10, limit>>10)
		}
	}
	Forget()
}
