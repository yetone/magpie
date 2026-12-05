package gateway

import (
	"bufio"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// toAnthropic runs a stream's chunks through a decoder and the Anthropic
// encoder: what Claude Code is answered.
func toAnthropic(t *testing.T, decode func(string, func(Event)) error, chunks ...string) []map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	enc := &anthropicEncoder{w: newSSEWriter(rec), model: "m"}
	for _, c := range chunks {
		if err := decode(c, enc.event); err != nil {
			t.Fatal(err)
		}
	}
	enc.finish()
	var out []map[string]any
	sc := bufio.NewScanner(strings.NewReader(rec.Body.String()))
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var m map[string]any
			if json.Unmarshal([]byte(data), &m) == nil {
				out = append(out, m)
			}
		}
	}
	return out
}

// usageOfType is the usage the stream's first event of that type told.
func usageOfType(t *testing.T, out []map[string]any, typ string) map[string]any {
	t.Helper()
	for _, ev := range out {
		if ev["type"] != typ {
			continue
		}
		if typ == "message_start" {
			return ev["message"].(map[string]any)["usage"].(map[string]any)
		}
		return ev["usage"].(map[string]any)
	}
	t.Fatalf("no %s in %v", typ, out)
	return nil
}

// A stream that counts the prompt on its first chunk tells it on
// message_start, which Claude Code's context meter reads while the turn
// is still being written (#1887); message_delta still tells the whole
// turn, the prompt counted once.
func TestPromptUsageOnMessageStart(t *testing.T) {
	for _, c := range []struct {
		name   string
		decode func(string, func(Event)) error
		chunks []string
		start  map[string]float64
		end    map[string]float64
	}{
		{
			name:   "gemini",
			decode: (&codeAssistDecoder{}).decode,
			chunks: []string{
				`{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"Read"}]}}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":1,"cachedContentTokenCount":40}}}`,
				`{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"ing."}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":10,"cachedContentTokenCount":40}}}`,
			},
			start: map[string]float64{"input_tokens": 60, "cache_read_input_tokens": 40, "output_tokens": 0},
			end:   map[string]float64{"input_tokens": 60, "cache_read_input_tokens": 40, "output_tokens": 10},
		},
		{
			name:   "chat counting on every chunk",
			decode: (&chatDecoder{}).decode,
			chunks: []string{
				`{"id":"x","choices":[{"index":0,"delta":{"content":"Read"}}],"usage":{"prompt_tokens":100,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":40}}}`,
				`{"id":"x","choices":[{"index":0,"delta":{"content":"ing."},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":40}}}`,
			},
			start: map[string]float64{"input_tokens": 60, "cache_read_input_tokens": 40, "output_tokens": 0},
			end:   map[string]float64{"input_tokens": 60, "cache_read_input_tokens": 40, "output_tokens": 10},
		},
		{
			// most chat streams count only at their end: nothing to tell
			// at the start
			name:   "chat counting at the end",
			decode: (&chatDecoder{}).decode,
			chunks: []string{
				`{"id":"x","choices":[{"index":0,"delta":{"content":"Reading."}}]}`,
				`{"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
				`{"id":"x","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":40}}}`,
			},
			start: map[string]float64{"input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 0},
			end:   map[string]float64{"input_tokens": 60, "cache_read_input_tokens": 40, "output_tokens": 10},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := toAnthropic(t, c.decode, c.chunks...)
			for typ, want := range map[string]map[string]float64{"message_start": c.start, "message_delta": c.end} {
				u := usageOfType(t, out, typ)
				for k, v := range want {
					if u[k] != v {
						t.Errorf("%s usage = %v, want %v", typ, u, want)
						break
					}
				}
			}
		})
	}
}

// uk.jent's numbers (Discord, Grok Build 2.0.14 on magpie's /v1/messages):
// a 42,037-token prompt, 37 of it new, 40,000 read from the cache and
// 2,000 written to it, and 7 tokens out. Grok Build reads the prompt from
// message_start alone, so a message_start that says nothing of it shows
// "44 / 512k" where the context is 42k.
const (
	grokIn, grokRead, grokWrite, grokOut = 37, 40000, 2000, 7
	grokPrompt                           = grokIn + grokRead + grokWrite
)

// grokRequest is a streamed Messages request about grokPrompt tokens long
// by magpie's estimate, and that estimate.
func grokRequest(t *testing.T) (string, int) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{
		"model": "fake/m1", "max_tokens": 64, "stream": true,
		"messages": []any{map[string]any{"role": "user", "content": strings.Repeat("abcd", grokPrompt)}},
	})
	req, err := parseIn(provider.Anthropic, b, false)
	if err != nil {
		t.Fatal(err)
	}
	est, _ := estimateWithImages(req)
	if est < grokRead {
		t.Fatalf("the request is estimated at %d tokens, not about %d", est, grokPrompt)
	}
	return string(b), est
}

// startAndEnd is the usage a Messages stream's message_start and
// message_delta told.
func startAndEnd(t *testing.T, body string) (start, end map[string]any) {
	t.Helper()
	out := events(body)
	return usageOfType(t, out, "message_start"), usageOfType(t, out, "message_delta")
}

func wantCounts(t *testing.T, what string, u map[string]any, in, read, write, out int) {
	t.Helper()
	got := [4]any{u["input_tokens"], u["cache_read_input_tokens"], u["cache_creation_input_tokens"], u["output_tokens"]}
	want := [4]any{float64(in), float64(read), float64(write), float64(out)}
	if got != want {
		t.Errorf("%s usage = %v, want input %d, cache read %d, cache write %d, output %d", what, u, in, read, write, out)
	}
}

func wantBooked(t *testing.T, in, read, write, out int) {
	t.Helper()
	r := lastUsage(t)
	if r.Input != in || r.CacheRead != read || r.CacheWrite != write || r.Output != out {
		t.Errorf("booked input %d, read %d, write %d, output %d; want %d, %d, %d, %d (the estimate is never booked)",
			r.Input, r.CacheRead, r.CacheWrite, r.Output, in, read, write, out)
	}
}

// An upstream that counts the prompt only at its reply's end: the
// Messages client's message_start tells magpie's estimate of the request
// as the prompt, message_delta the upstream's own count, and the ledger
// books the upstream's count alone.
func TestMessageStartTellsEstimateWhenUncounted(t *testing.T) {
	request, est := grokRequest(t)
	for _, c := range []struct {
		name  string
		proto provider.Protocol
		reply string
		// what message_delta tells and the ledger books
		in, read, write int
	}{
		{
			// Devin's plugin answers its GPT models in Chat chunks, the
			// usage on the last (uk.jent's devin/gpt-6-2-sol)
			name:  "chat",
			proto: provider.Chat,
			reply: `data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}` + "\n\n" +
				`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
				`data: {"id":"c1","model":"m1","choices":[],"usage":{"prompt_tokens":42037,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":40000,"cache_write_tokens":2000}}}` + "\n\n" +
				"data: [DONE]\n\n",
			in: grokIn, read: grokRead, write: grokWrite,
		},
		{
			// Responses counts on response.completed only, and has no
			// cache write
			name:  "responses",
			proto: provider.Responses,
			reply: "event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress","model":"m1","output":[]}}` + "\n\n" +
				"event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","item_id":"m","output_index":0,"content_index":0,"delta":"ok"}` + "\n\n" +
				"event: response.completed\n" + `data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","model":"m1","output":[{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":42037,"input_tokens_details":{"cached_tokens":40000},"output_tokens":7}}}` + "\n\n",
			in: grokIn + grokWrite, read: grokRead,
		},
		{
			// a relay or plugin on Messages whose message_start counts
			// nothing, relayed as it came (passthrough), as Devin's plugin
			// answers its Claude models
			name:  "messages relayed",
			proto: provider.Anthropic,
			reply: "event: message_start\n" + `data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":0}}}` + "\n\n" +
				"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
				"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n" +
				"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
				"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":37,"cache_creation_input_tokens":2000,"cache_read_input_tokens":40000,"output_tokens":7}}` + "\n\n" +
				"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n",
			in: grokIn, read: grokRead, write: grokWrite,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, c.proto, &fake{reply: c.reply})
			code, body := post(t, "/v1/messages", request)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			start, end := startAndEnd(t, body)
			wantCounts(t, "message_start", start, est, 0, 0, 0)
			wantCounts(t, "message_delta", end, c.in, c.read, c.write, grokOut)
			wantBooked(t, c.in, c.read, c.write, grokOut)
			if !strings.Contains(body, `"text":"ok"`) && !strings.Contains(body, `"text_delta","text":"ok"`) {
				t.Errorf("the reply's text is gone: %s", body)
			}
		})
	}
}

// An upstream's message_start that counts the prompt is told as it
// counted, never the estimate: all three of Anthropic's, and one that
// names its input alone (the cache said later or not at all).
func TestMessageStartKeepsUpstreamCount(t *testing.T) {
	request, _ := grokRequest(t)
	stream := func(start string) string {
		return "event: message_start\n" + `data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"stop_reason":null,"stop_sequence":null,"usage":` + start + `}}` + "\n\n" +
			"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
			"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n" +
			"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
			"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":37,"cache_creation_input_tokens":2000,"cache_read_input_tokens":40000,"output_tokens":7}}` + "\n\n" +
			"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
	}
	for _, c := range []struct {
		name, start     string
		in, read, write int
	}{
		{"all three", `{"input_tokens":37,"cache_creation_input_tokens":2000,"cache_read_input_tokens":40000,"output_tokens":1}`, grokIn, grokRead, grokWrite},
		{"input alone", `{"input_tokens":37,"output_tokens":1}`, grokIn, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, provider.Anthropic, &fake{reply: stream(c.start)})
			code, body := post(t, "/v1/messages", request)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			start, end := startAndEnd(t, body)
			if start["input_tokens"] != float64(c.in) || start["cache_read_input_tokens"] != nilOr(c.read) || start["cache_creation_input_tokens"] != nilOr(c.write) {
				t.Errorf("message_start usage = %v, want the upstream's %d / %d / %d", start, c.in, c.read, c.write)
			}
			wantCounts(t, "message_delta", end, grokIn, grokRead, grokWrite, grokOut)
			wantBooked(t, grokIn, grokRead, grokWrite, grokOut)
		})
	}
}

// nilOr is a JSON count as a map holds it, nil for 0: a field the
// upstream left out stays out.
func nilOr(n int) any {
	if n == 0 {
		return nil
	}
	return float64(n)
}

// A message_start that counted the prompt in the first chunk of a Chat
// stream (#1887) is told as counted: the estimate is only for none.
func TestMessageStartChatFirstChunkCountStands(t *testing.T) {
	request, _ := grokRequest(t)
	setup(t, provider.Chat, &fake{reply: `data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":42037,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":40000,"cache_write_tokens":2000}}}` + "\n\n" +
		`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":42037,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":40000,"cache_write_tokens":2000}}}` + "\n\n" +
		"data: [DONE]\n\n"})
	code, body := post(t, "/v1/messages", request)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	start, end := startAndEnd(t, body)
	wantCounts(t, "message_start", start, grokIn, grokRead, grokWrite, 0)
	wantCounts(t, "message_delta", end, grokIn, grokRead, grokWrite, grokOut)
	wantBooked(t, grokIn, grokRead, grokWrite, grokOut)
}

// startFill, as a relay that writes whatever it reads (relayAsSent) uses
// it: the stream cut anywhere, a message_start that counts nothing comes
// out with the estimate and every other byte as it came; a stream that
// opens with anything else is not changed.
func TestStartFillSplitAnywhere(t *testing.T) {
	const rest = "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	zero := "event: message_start\r\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":0,\"output_tokens\":0}}}\r\n\r\n" + rest
	counted := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":37,\"output_tokens\":0}}}\n\n" + rest
	ping := ": hello\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n" + zero
	for i := 0; i <= len(zero); i++ {
		f := &startFill{estimate: func() int { return grokPrompt }}
		got := string(f.write([]byte(zero[:i]))) + string(f.write([]byte(zero[i:]))) + string(f.flush())
		if !strings.Contains(got, `"input_tokens":42037`) || !strings.Contains(got, `"cache_read_input_tokens":0`) ||
			!strings.HasPrefix(got, "event: message_start\r\ndata: {") || !strings.HasSuffix(got, "}\r\n\r\n"+rest) {
			t.Fatalf("cut at %d: %q", i, got)
		}
	}
	for _, s := range []string{counted, ping} {
		f := &startFill{estimate: func() int { return grokPrompt }}
		if got := string(f.write([]byte(s))) + string(f.flush()); got != s {
			t.Errorf("changed %q to %q", s, got)
		}
	}
}

// A plugin that wants the agent's request as sent (relayAsSent) and
// answers in Messages with a message_start that counts nothing: the
// agent's message_start tells the estimate, message_delta and the ledger
// the plugin's count.
func TestMessageStartTellsEstimateAsSent(t *testing.T) {
	request, _ := grokRequest(t)
	stream := sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":0,"output_tokens":0}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":37,"cache_creation_input_tokens":2000,"cache_read_input_tokens":40000,"output_tokens":7}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`,
	)
	pid, seen := asSentFake(t, true, "text/event-stream", stream)
	body := strings.Replace(request, `"fake/m1"`, `"`+pid+`/fake-claude"`, 1)
	req, err := parseIn(provider.Anthropic, []byte(strings.Replace(request, `"fake/m1"`, `"fake-claude"`, 1)), false)
	if err != nil {
		t.Fatal(err)
	}
	est, _ := estimateWithImages(req)
	rec, s := askAsClaudeCodeOn(t, New(), body)
	if rec.Code != 200 || len(seen()) != 1 {
		t.Fatalf("%d, vendor asked %d times: %s", rec.Code, len(seen()), rec.Body)
	}
	start, end := startAndEnd(t, rec.Body.String())
	wantCounts(t, "message_start", start, est, 0, 0, 0)
	wantCounts(t, "message_delta", end, grokIn, grokRead, grokWrite, grokOut)
	if !strings.Contains(rec.Body.String(), `"text_delta","text":"ok"`) {
		t.Errorf("the reply's text is gone: %s", rec.Body)
	}
	calls := s.Recent()
	if len(calls) == 0 {
		t.Fatal("no call recorded")
	}
	if u := calls[0].Usage; u.Input != grokIn || u.CacheRead != grokRead || u.CacheWrite != grokWrite || u.Output != grokOut {
		t.Errorf("booked %+v, want the plugin's 37 / 40000 / 2000 / 7", u)
	}
}
