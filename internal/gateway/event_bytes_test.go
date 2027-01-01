package gateway

import (
	"bytes"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// eventReaderEvents are events of each protocol's streams that every
// event reader is given: deltas, stops, tiers, providers, searches.
var eventReaderEvents = []string{
	`{"id":"c1","object":"chat.completion.chunk","model":"glm-5","choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":null}]}`,
	`{"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":5}}`,
	`{"id":"c1","choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"Read","arguments":"{\"p\":"}}]}}]}`,
	`{"id":"c1","provider":"Fireworks","service_tier":"flex","choices":[{"delta":{"reasoning_content":"why"}}]}`,
	`{"choices":[{"delta":{"provider_metadata":{"gateway":{"routing":{"finalProvider":"groq"}}}}}]}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello \"there\"\n"}}`,
	`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":9,"magpie_searches":2}}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"server_tool_use","id":"s1","name":"web_search","input":{}}}`,
	`{"type":"message_start","message":{"id":"m","model":"claude-x","usage":{"service_tier":"priority"},"provider":"anthropic"}}`,
	`{"type":"response.completed","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"service_tier":"default"}}`,
	`{"type":"response.output_text.delta","delta":"words"}`,
	`[DONE]`, ``, `{"model":`, `not json`,
}

// TestEventReadersWriteNothing: what every event reader is given is the
// event's own bytes, so none may change them. Each is run over every
// event in each protocol, and the bytes after are as before.
func TestEventReadersWriteNothing(t *testing.T) {
	stops := 0
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Responses, provider.Gemini} {
		var tail chatTail
		var found searchTally
		for _, ev := range eventReaderEvents {
			b := []byte(ev)
			was := bytes.Clone(b)
			tail.see(b)
			found.see(proto, b)
			if upstreamStop(b) != "" {
				stops++
			}
			upstreamOf(b)
			upstreamTier(b)
			if !bytes.Equal(b, was) {
				t.Fatalf("%s: an event reader wrote into %q: %q", proto, was, b)
			}
		}
	}
	if stops < 4*3 {
		t.Fatalf("only %d stops read: the events test little", stops)
	}
}

// TestUpstreamStopAsRead: a stop read with the facts made only for an
// event that may name one is the stop read into facts made each time.
func TestUpstreamStopAsRead(t *testing.T) {
	for _, ev := range eventReaderEvents {
		var v stopFacts
		if got, want := upstreamStop([]byte(ev)), upstreamStopIn([]byte(ev), &v); got != want {
			t.Errorf("%s: %q, want %q", ev, got, want)
		}
	}
}

// TestEventReadersAllocateNothing: a text delta, read as bytes by every
// event reader, allocates nothing: no copy of the event for each, and no
// facts for a stop it doesn't name.
func TestEventReadersAllocateNothing(t *testing.T) {
	for _, ev := range []string{eventReaderEvents[0], eventReaderEvents[5], eventReaderEvents[10]} {
		var tail chatTail
		var found searchTally
		n := testenv.AllocsPerRun(50, func() {
			b := eventBytes(ev)
			tail.see(b)
			found.see(provider.Chat, b)
			upstreamStop(b)
			upstreamOf(b)
			upstreamTier(b)
		})
		if n != 0 && !raceOn {
			t.Errorf("%s: %.0f allocations, want 0", ev, n)
		}
	}
}
