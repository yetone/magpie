package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The agy-cli plugin's replies on the Anthropic wire (plugins#1917,
// yetone/magpie#8773). One native generation measured a 153,330-token
// prompt (4,210 new, 149,120 read from the cache). A second tool drained
// from the same generation comes as a reply of its own: no model call ran
// for it, but Claude Code reads its input and cache buckets as how full
// its context is, so it is told the generation's window as read, marked
// magpie_estimated, and booked as nothing. A reply that spans two native
// calls is told the latest call's prompt and books the earlier one's too,
// as magpie_deferred.
const (
	agyCallJSON     = `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"path":"/a"}}],"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":4210,"cache_read_input_tokens":149120,"cache_creation_input_tokens":0,"output_tokens":812}}`
	agySameGenUsage = `{"input_tokens":0,"cache_read_input_tokens":153330,"cache_creation_input_tokens":0,"output_tokens":0,"magpie_estimated":{"input_tokens":0,"cache_read_input_tokens":153330,"cache_creation_input_tokens":0,"output_tokens":0}}`
	// gen 2 (2,582 + 83,270) and gen 3 (2,355 + 83,803) in one reply
	agyTwoCallsUsage = `{"input_tokens":2355,"cache_read_input_tokens":83803,"cache_creation_input_tokens":0,"output_tokens":553,"magpie_deferred":{"input_tokens":2582,"cache_read_input_tokens":83270,"cache_creation_input_tokens":0,"output_tokens":0}}`
)

func agyWhole(usage string) string {
	return `{"id":"msg_2","type":"message","role":"assistant","model":"m1","content":[{"type":"tool_use","id":"t2","name":"Read","input":{"path":"/b"}}],"stop_reason":"tool_use","stop_sequence":null,"usage":` + usage + `}`
}

func agyStream(usage string) string {
	return "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_2","type":"message","role":"assistant","model":"m1","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n" +
		"event: content_block_start\n" +
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t2","name":"Read","input":{}}}` + "\n\n" +
		"event: content_block_delta\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"/b\"}"}}` + "\n\n" +
		"event: content_block_stop\n" +
		`data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\n" +
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":` + usage + `}` + "\n\n" +
		"event: message_stop\n" +
		`data: {"type":"message_stop"}` + "\n\n"
}

func TestPluginToldUsageBooksEachCallOnce(t *testing.T) {
	believeMarks(t)
	const (
		tools    = `"tools":[{"name":"Read","input_schema":{"type":"object"}}]`
		messages = `{"model":"fake/m1","max_tokens":20,` + tools + `,"messages":[{"role":"user","content":"read"}]}`
		streamed = `{"model":"fake/m1","max_tokens":20,"stream":true,` + tools + `,"messages":[{"role":"user","content":"read"}]}`
		chat     = `{"model":"fake/m1","tools":[{"type":"function","function":{"name":"Read","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"read"}]}`
	)
	type counts struct{ in, read, write, out int }
	for _, c := range []struct {
		name, ctype, path, request string
		reply                      func(string) string
		told                       string
	}{
		{"Claude Code, whole", "application/json", "/v1/messages", messages, agyWhole, `"cache_read_input_tokens":153330`},
		{"Claude Code, streamed", "", "/v1/messages", streamed, agyStream, `"cache_read_input_tokens":153330`},
		// a translated request is always streamed from the vendor
		{"translated for a Chat client", "", "/v1/chat/completions", chat, agyStream, `"prompt_tokens":153330`},
		{"translated, streamed", "", "/v1/chat/completions", strings.Replace(chat, `"messages"`, `"stream":true,"messages"`, 1), agyStream, `"prompt_tokens":153330`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{ctype: "application/json", reply: agyCallJSON}
			setup(t, provider.Anthropic, f)
			// the generation's own call, booked as measured
			if code, body := post(t, "/v1/messages", messages); code != 200 {
				t.Fatalf("call: %d %s", code, body)
			}
			if r := lastUsage(t); (counts{r.Input, r.CacheRead, r.CacheWrite, r.Output}) != (counts{4210, 149120, 0, 812}) {
				t.Fatalf("the call booked %+v", r)
			}
			// the same generation's next tool: told the window, booked nothing
			f.ctype, f.reply = c.ctype, c.reply(agySameGenUsage)
			code, body := post(t, c.path, c.request)
			if code != 200 {
				t.Fatalf("same generation: %d %s", code, body)
			}
			if !strings.Contains(body, c.told) {
				t.Errorf("the client wasn't told the window (%s): %s", c.told, body)
			}
			if c.path == "/v1/chat/completions" && strings.Contains(body, "magpie_") {
				t.Errorf("a translated client was told magpie's own fields: %s", body)
			}
			if r := lastUsage(t); (counts{r.Input, r.CacheRead, r.CacheWrite, r.Output}) != (counts{}) {
				t.Errorf("the same generation booked again: %+v", r)
			}
			// two calls in one reply: told the latest, booked both
			f.reply = c.reply(agyTwoCallsUsage)
			if code, body := post(t, c.path, c.request); code != 200 {
				t.Fatalf("two calls: %d %s", code, body)
			}
			if r := lastUsage(t); (counts{r.Input, r.CacheRead, r.CacheWrite, r.Output}) != (counts{2582 + 2355, 83270 + 83803, 0, 553}) {
				t.Errorf("two calls booked %+v", r)
			}
		})
	}
}

// A plugin that says nothing of its own, as every one did before, is
// booked as it is told.
func TestPluginToldUsageWithoutMarksBooksAsTold(t *testing.T) {
	u := aUsage{CacheReadInputTokens: 153330}.usage()
	if b := u.billed(); b.CacheRead != 153330 || b.Estimated != nil || b.Deferred != nil {
		t.Fatalf("billed %+v", b)
	}
}

// What a plugin marks as estimated of its cache comes off what is booked,
// never below zero, and the rest stays.
func TestEstimatedCacheComesOff(t *testing.T) {
	u := Usage{Input: 10, Output: 3, CacheRead: 1000, CacheWrite: 50, CacheWrite1h: 50,
		Estimated: &Usage{CacheRead: 900, CacheWrite: 50}}
	if r := u.real(); r != (Usage{Input: 10, Output: 3, CacheRead: 100}) {
		t.Fatalf("real %+v", r)
	}
	if r := (Usage{CacheRead: 5, Estimated: &Usage{CacheRead: 9, CacheWrite: 4}}).real(); r != (Usage{}) {
		t.Fatalf("real %+v", r)
	}
	// Estimated is told to another magpie alone (usage_marks.go), which
	// this isn't; Deferred is told apart as magpie_deferred
	// without altering the context-size fields (#9584).
	a := aUsage{CacheReadInputTokens: 7, Estimated: &aCounts{CacheReadInputTokens: 7}, Deferred: &aCounts{InputTokens: 3}}.usage().anthropic()
	if a.Estimated != nil || a.Deferred == nil || *a.Deferred != (aCounts{InputTokens: 3}) || a.CacheReadInputTokens != 7 {
		t.Fatalf("told %+v", a)
	}
}
