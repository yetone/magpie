package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// openRouterNullStream is a Messages stream as OpenRouter writes it for a
// model whose cache it hasn't counted: message_start's usage is cxzlw's,
// byte for byte, from the reply dsh ended at its first event; message_delta
// names the same counts, as OpenRouter's schema has it.
const openRouterNullStream = `event: message_start
data: {"type":"message_start","message":{"id":"gen-1","type":"message","role":"assistant","container":null,"content":[],"model":"m1","stop_reason":null,"stop_sequence":null,"usage":{"input_tokens": 0, "output_tokens": 0, "cache_creation_input_tokens": null, "cache_read_input_tokens": null,"cache_creation":null,"server_tool_use":null,"service_tier":null}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"{\"cache_read_input_tokens\": null} <ok>"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"container":null,"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":1200,"output_tokens":7,"cache_creation_input_tokens":null,"cache_read_input_tokens":null,"cache_creation":null,"server_tool_use":null}}

event: message_stop
data: {"type":"message_stop"}

`

const openRouterNullWhole = `{"id":"gen-1","type":"message","role":"assistant","container":null,"content":[{"type":"text","text":"{\"cache_read_input_tokens\": null} <ok>"}],"model":"m1","stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1200,"output_tokens":7,"cache_creation_input_tokens":null,"cache_read_input_tokens":null,"cache_creation":null,"server_tool_use":null,"service_tier":null}}`

// dshUsage reads the usage of a Messages reply, streamed or whole, as dsh
// does (llm-deepseek's updateUsage): a count left out is passed over, one
// that isn't a whole number from 0 ends the reply.
func dshUsage(body string) (map[string]float64, error) {
	got := map[string]float64{}
	update := func(raw any) error {
		u, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("no usage: %v", raw)
		}
		for _, k := range usageCounts {
			v, there := u[k]
			if !there {
				continue
			}
			n, ok := v.(float64)
			if !ok || n < 0 {
				return fmt.Errorf("DeepSeek Messages stream: invalid %s", k)
			}
			got[k] = n
		}
		return nil
	}
	if strings.HasPrefix(body, "{") {
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			return nil, err
		}
		return got, update(m["usage"])
	}
	for _, l := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(l, "data: ")
		if !ok {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil, err
		}
		var err error
		switch ev["type"] {
		case "message_start":
			err = update(ev["message"].(map[string]any)["usage"])
		case "message_delta":
			err = update(ev["usage"])
		}
		if err != nil {
			return nil, err
		}
	}
	return got, nil
}

// TestNullCountsAreNumbers: OpenRouter's Messages endpoint writes the
// cache's counts as null, and dsh ended every such reply at its first event
// (cxzlw on Discord). The agent is given numbers, however the reply comes
// and however it was asked for, and nothing else of the reply changes.
func TestNullCountsAreNumbers(t *testing.T) {
	for _, tt := range []struct {
		name, reply, ctype, stream string
	}{
		{"stream", openRouterNullStream, "", "true"},
		{"whole", openRouterNullWhole, "application/json", "false"},
		{"whole asked streamed", openRouterNullWhole, "application/json", "true"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{reply: tt.reply, ctype: tt.ctype})
			code, body := post(t, "/v1/messages", `{"model":"fake/m1","max_tokens":64,"stream":`+tt.stream+`,"messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			u, err := dshUsage(body)
			if err != nil {
				t.Fatalf("dsh ends the reply: %v\n%s", err, body)
			}
			if u["input_tokens"] != 1200 || u["output_tokens"] != 7 || u["cache_read_input_tokens"] != 0 || u["cache_creation_input_tokens"] != 0 {
				t.Errorf("usage read = %v\n%s", u, body)
			}
			// the nulls that are Anthropic's own way to say none stay
			for _, keep := range []string{`"stop_sequence":null`, `"container":null`, `"cache_creation":null`, `"server_tool_use":null`} {
				if !strings.Contains(body, keep) {
					t.Errorf("%s is gone:\n%s", keep, body)
				}
			}
			// and the model's own words are not usage
			if !strings.Contains(body, `{\"cache_read_input_tokens\": null}`) {
				t.Errorf("the text changed:\n%s", body)
			}
		})
	}
}

// TestCountedReplyRelayedAsItCame: a reply whose counts are all numbers
// goes on byte for byte, its other nulls too.
func TestCountedReplyRelayedAsItCame(t *testing.T) {
	counted := strings.NewReplacer(`_tokens": null`, `_tokens": 0`, `_tokens":null`, `_tokens":0`)
	for _, tt := range []struct{ name, reply, ctype, stream string }{
		{"stream", counted.Replace(openRouterNullStream), "", "true"},
		{"whole", counted.Replace(openRouterNullWhole), "application/json", "false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{reply: tt.reply, ctype: tt.ctype})
			_, body := post(t, "/v1/messages", `{"model":"fake/m1","max_tokens":64,"stream":`+tt.stream+`,"messages":[{"role":"user","content":"hi"}]}`)
			if body != namedAs(tt.reply, "fake/m1") {
				t.Errorf("changed on its way:\n got %s\nwant %s", body, tt.reply)
			}
		})
	}
}

// TestNullDeltaKeepsTheCount: a null on message_delta says nothing over the
// count message_start gave: the agent keeps it, and a stream gathered into
// one body has it.
func TestNullDeltaKeepsTheCount(t *testing.T) {
	stream := strings.Replace(openRouterNullStream, `"input_tokens": 0, "output_tokens": 0, "cache_creation_input_tokens": null, "cache_read_input_tokens": null`,
		`"input_tokens":40,"output_tokens":0,"cache_creation_input_tokens":300,"cache_read_input_tokens":900`, 1)
	setup(t, provider.Anthropic, &fake{reply: stream})
	_, body := post(t, "/v1/messages", `{"model":"fake/m1","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if u, err := dshUsage(body); err != nil || u["cache_read_input_tokens"] != 900 || u["cache_creation_input_tokens"] != 300 {
		t.Errorf("streamed: usage read = %v, %v\n%s", u, err, body)
	}
	whole, status, err := gatherMessages(strings.NewReader(stream))
	if err != nil || status != 200 {
		t.Fatal(status, err)
	}
	if u, err := dshUsage(string(whole)); err != nil || u["cache_read_input_tokens"] != 900 || u["cache_creation_input_tokens"] != 300 || u["output_tokens"] != 7 {
		t.Errorf("gathered: usage read = %v, %v\n%s", u, err, whole)
	}
}

// TestNullCountsCutAnywhere: a stream cut at any byte gives the same lines
// as one read whole, and a null output_tokens is 0, for every message_delta
// has one.
func TestNullCountsCutAnywhere(t *testing.T) {
	stream := strings.Replace(openRouterNullStream, `"output_tokens":7`, `"output_tokens" : null`, 1)
	whole := (&sigFieldTidy{sse: true}).write([]byte(stream))
	for cut := 1; cut < len(stream); cut++ {
		tidy := &sigFieldTidy{sse: true}
		got := append([]byte(nil), tidy.write([]byte(stream[:cut]))...)
		got = append(got, tidy.write([]byte(stream[cut:]))...)
		got = append(got, tidy.flush()...)
		if string(got) != string(whole) {
			t.Fatalf("cut at %d:\n got %s\nwant %s", cut, got, whole)
		}
	}
	if !strings.Contains(string(whole), `"usage":{"cache_creation":null,"input_tokens":1200,"output_tokens":0,"server_tool_use":null}`) {
		t.Errorf("message_delta:\n%s", whole)
	}
	if n := strings.Count(string(whole), "\n\n"); n != 6 {
		t.Errorf("%d events, want 6:\n%s", n, whole)
	}
}

func BenchmarkHasNullCountLargeReply(b *testing.B) {
	body := []byte(`{"content":[{"type":"text","text":"` + strings.Repeat(`the prompt_tokens of a word `, 24<<20/28) + `"}],"usage":{"input_tokens":1,"output_tokens":2}}`)
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		if hasNullCount(body) {
			b.Fatal("found one")
		}
	}
}
