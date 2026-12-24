package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// plugins#2699: Pi on a local magpie whose group routes to a second
// magpie that serves agy-cli. A tool the agy-cli plugin drains from a
// generation that already ran answers with message_start's usage 0 and
// message_delta's input 0, the window as read and marked magpie_estimated
// (the plugin's literal shape, index.mjs). The second magpie fills the
// zero message_start with its estimate of the request (startFill), all
// of it as input. The reporter's call #75: magpie's estimate 189,513, the
// window 198,996, and Pi was told a prompt of 388,509 (189,513 of it
// input), near twice the context, so it compacted at half its window.
const (
	chainEstimate = 189513
	chainWindow   = 198996
)

func agyDrainedStream(delta string) string {
	return "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_5d0f2a6c1e8b4f7a9c3d2e1b","type":"message","role":"assistant","model":"gemini-4-hydrogen","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n" +
		"event: content_block_start\n" +
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_01","name":"read","input":{}}}` + "\n\n" +
		"event: content_block_delta\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"README.md\"}"}}` + "\n\n" +
		"event: content_block_stop\n" +
		`data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\n" +
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":` + delta + `}` + "\n\n" +
		"event: message_stop\n" +
		`data: {"type":"message_stop"}` + "\n\n"
}

// agyDrainedDelta is the plugin's usage for a drained tool, context the
// window it tells as read
const agyDrainedDelta = `{"input_tokens":0,"cache_read_input_tokens":198996,"cache_creation_input_tokens":0,"output_tokens":0,"magpie_estimated":{"input_tokens":0,"cache_read_input_tokens":198996,"cache_creation_input_tokens":0,"output_tokens":0}}`

// relayedByMagpie is the stream as a second magpie relayed it to the first
// until it stopped telling a magpie its estimate (usage_marks.go), as an
// older one still does: message_start given the estimate when it counted no
// prompt.
func relayedByMagpie(t *testing.T, stream string, estimate int) string {
	t.Helper()
	f := &startFill{estimate: func() int { return estimate }}
	out := string(f.write([]byte(stream))) + string(f.flush())
	start, _ := startAndEnd(t, out)
	if start["input_tokens"] != float64(estimate) {
		t.Fatalf("the second magpie's message_start %v, want its estimate %d", start, estimate)
	}
	return out
}

// chatTold is the usage a Chat stream's client was told last.
func chatTold(t *testing.T, body string) (prompt, cached int) {
	t.Helper()
	var last map[string]any
	for line := range strings.SplitSeq(body, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var ch map[string]any
		if json.Unmarshal([]byte(data), &ch) == nil {
			if u, ok := ch["usage"].(map[string]any); ok {
				last = u
			}
		}
	}
	if last == nil {
		t.Fatalf("no usage told: %s", body)
	}
	p, _ := last["prompt_tokens"].(float64)
	d, _ := last["prompt_tokens_details"].(map[string]any)
	c, _ := d["cached_tokens"].(float64)
	return int(p), int(c)
}

func TestChainedMagpieDeltaReplacesEstimate(t *testing.T) {
	believeMarks(t)
	relayed := relayedByMagpie(t, agyDrainedStream(agyDrainedDelta), chainEstimate)
	const tools = `"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object"}}}]`
	for _, c := range []struct{ name, path, request string }{
		// Pi talks openai-completions to the first magpie
		{"Pi, Chat", "/v1/chat/completions", `{"model":"fake/m1","stream":true,` + tools + `,"messages":[{"role":"user","content":"read the readme"}]}`},
		// a Messages client is relayed the stream as it came; the ledger
		// reads it
		{"Messages", "/v1/messages", `{"model":"fake/m1","max_tokens":100,"stream":true,"tools":[{"name":"read","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"read the readme"}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{reply: relayed})
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.request)))
			if rec.Code != 200 {
				t.Fatalf("gateway: %d %s", rec.Code, rec.Body)
			}
			if c.path == "/v1/chat/completions" {
				// the window as the prompt, all of it read: Pi's input
				// (prompt_tokens - cached_tokens) is 0, never the estimate
				if p, cached := chatTold(t, rec.Body.String()); p != chainWindow || cached != chainWindow {
					t.Errorf("Pi told prompt_tokens %d, cached_tokens %d; want %d, %d (the estimate %d is not the prompt)",
						p, cached, chainWindow, chainWindow, chainEstimate)
				}
			}
			// nothing booked: the window was told, not counted, and the
			// estimate is not a count
			wantBooked(t, 0, 0, 0, 0)
		})
	}
}

// A message_delta that counts no prompt leaves message_start's counts as
// they were, the estimate too: one naming its output alone, one naming
// 0 for all three, and one naming the cache without input_tokens (as
// Grok Build's upstream did, start_usage.go), whose message_start input
// stands beside it.
func TestDeltaWithNoPromptKeepsStart(t *testing.T) {
	for _, c := range []struct {
		name, delta  string
		start        int
		prompt, read int
	}{
		{"output alone", `{"output_tokens":5}`, chainEstimate, chainEstimate, 0},
		{"all zero", `{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":5}`, chainEstimate, chainEstimate, 0},
		{"cache without input", `{"cache_read_input_tokens":40000,"output_tokens":5}`, 37, 40037, 40000},
	} {
		t.Run(c.name, func(t *testing.T) {
			stream := relayedByMagpie(t, agyDrainedStream(c.delta), c.start)
			setup(t, provider.Anthropic, &fake{reply: stream})
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
				strings.NewReader(`{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
			if rec.Code != 200 {
				t.Fatalf("gateway: %d %s", rec.Code, rec.Body)
			}
			if p, cached := chatTold(t, rec.Body.String()); p != c.prompt || cached != c.read {
				t.Errorf("told prompt_tokens %d, cached_tokens %d; want %d, %d", p, cached, c.prompt, c.read)
			}
		})
	}
}

// the rule itself, on the decoder alone
func TestDeltaCountsPrompt(t *testing.T) {
	for delta, want := range map[string]bool{
		agyDrainedDelta: true,
		`{"input_tokens":5056,"cache_read_input_tokens":193940,"cache_creation_input_tokens":0,"output_tokens":265}`: true,
		`{"input_tokens":0,"output_tokens":4}`:                false,
		`{"output_tokens":4}`:                                 false,
		`{"cache_read_input_tokens":40000,"output_tokens":7}`: false,
	} {
		var got Usage
		err := decodeAnthropicDecoded(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":`+delta+`}`, func(e Event) {
			if e.Kind == KUsage {
				got = e.Usage
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.restart != want {
			t.Errorf("%s: counts the prompt %v, want %v", delta, got.restart, want)
		}
	}
}

// Anthropic's own stream: message_start splits the cache write by how
// long it is kept, message_delta says the same counts again, the write
// without its split. The hour's part stands, on the Messages path the
// ledger reads and translated for a Chat client.
func TestDeltaRestatingKeepsTheHour(t *testing.T) {
	stream := "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":10,"cache_creation_input_tokens":3000,"cache_read_input_tokens":500,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":3000},"output_tokens":1}}}` + "\n\n" +
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n" +
		"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":10,"cache_creation_input_tokens":3000,"cache_read_input_tokens":500,"output_tokens":7}}` + "\n\n" +
		"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
	for _, c := range []struct{ path, request string }{
		{"/v1/messages", `{"model":"fake/m1","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
	} {
		t.Run(c.path, func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{reply: stream})
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.request)))
			if rec.Code != 200 {
				t.Fatalf("gateway: %d %s", rec.Code, rec.Body)
			}
			r := lastUsage(t)
			if r.Input != 10 || r.CacheRead != 500 || r.CacheWrite != 3000 || r.CacheWrite1h != 3000 || r.Output != 7 {
				t.Errorf("booked %+v; want input 10, read 500, write 3000 (3000 for the hour), output 7", r)
			}
		})
	}
}
