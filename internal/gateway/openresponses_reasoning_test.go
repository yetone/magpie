package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// vercelOpenResponsesStream reproduces Vercel AI Gateway's Responses SSE
// shape for deepseek/deepseek-v4.1-flash-1214 (#10779): OpenResponses's
// response.reasoning.delta / response.reasoning.done events, followed by
// response.output_item.done with summary:[] and content reasoning_text.
var vercelOpenResponsesStream = sse(
	`event: response.created`+"\n"+`data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_1","object":"response","status":"in_progress","model":"deepseek/deepseek-v4.1-flash-1214","output":[]}}`,
	`event: response.in_progress`+"\n"+`data: {"type":"response.in_progress","sequence_number":1,"response":{"id":"resp_1","object":"response","status":"in_progress","model":"deepseek/deepseek-v4.1-flash-1214","output":[]}}`,
	`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","sequence_number":2,"output_index":0,"item":{"id":"rs_1","type":"reasoning","status":"in_progress","summary":[],"content":[]}}`,
	`event: response.reasoning.delta`+"\n"+`data: {"type":"response.reasoning.delta","sequence_number":3,"item_id":"rs_1","output_index":0,"content_index":0,"delta":"The "}`,
	`event: response.reasoning.delta`+"\n"+`data: {"type":"response.reasoning.delta","sequence_number":4,"item_id":"rs_1","output_index":0,"content_index":0,"delta":"sum is 2."}`,
	`event: response.reasoning.done`+"\n"+`data: {"type":"response.reasoning.done","sequence_number":5,"item_id":"rs_1","output_index":0,"content_index":0,"text":"The sum is 2."}`,
	`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","sequence_number":6,"output_index":0,"item":{"id":"rs_1","type":"reasoning","status":"completed","summary":[],"content":[{"type":"reasoning_text","text":"The sum is 2."}]}}`,
	`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","sequence_number":7,"output_index":1,"item":{"id":"msg_1","type":"message","role":"assistant","status":"in_progress","content":[]}}`,
	`event: response.content_part.added`+"\n"+`data: {"type":"response.content_part.added","sequence_number":8,"item_id":"msg_1","output_index":1,"content_index":0,"part":{"type":"output_text","text":"","annotations":[]}}`,
	`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","sequence_number":9,"item_id":"msg_1","output_index":1,"content_index":0,"delta":"2"}`,
	`event: response.output_text.done`+"\n"+`data: {"type":"response.output_text.done","sequence_number":10,"item_id":"msg_1","output_index":1,"content_index":0,"text":"2"}`,
	`event: response.content_part.done`+"\n"+`data: {"type":"response.content_part.done","sequence_number":11,"item_id":"msg_1","output_index":1,"content_index":0,"part":{"type":"output_text","text":"2","annotations":[]}}`,
	`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","sequence_number":12,"output_index":1,"item":{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"2","annotations":[]}]}}`,
	`event: response.completed`+"\n"+`data: {"type":"response.completed","sequence_number":13,"response":{"id":"resp_1","object":"response","status":"completed","model":"deepseek/deepseek-v4.1-flash-1214","output":[{"id":"rs_1","type":"reasoning","status":"completed","summary":[],"content":[{"type":"reasoning_text","text":"The sum is 2."}]},{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"2","annotations":[]}]}],"usage":{"input_tokens":10,"output_tokens":8,"total_tokens":18,"output_tokens_details":{"reasoning_tokens":5}}}}`,
)

// Vercel AI Gateway's OpenResponses events (response.reasoning.delta / .done)
// reach both Chat Completions clients (streamed delta.reasoning_content and
// non-stream message.reasoning_content) and Responses clients (normalized to
// OpenAI's response.reasoning_text.delta / .done so typed clients and
// responsesEnumTidy keep them instead of dropping them, #10779).
func TestOpenResponsesReasoningDeltaThroughGateway(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, vercelOpenResponsesStream)
	}))
	t.Cleanup(up.Close)
	saveVendor(t, provider.Provider{
		ID:        "vercel",
		Name:      "Vercel AI Gateway",
		Responses: up.URL + "/v1",
		BaseAPI:   string(provider.Responses),
		Key:       "vk",
		Models:    []string{"deepseek/deepseek-v4.1-flash-1214"},
	})
	h := New().Handler()

	// 1. Streaming /v1/chat/completions receives reasoning_content deltas.
	{
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"vercel/deepseek/deepseek-v4.1-flash-1214","stream":true,"reasoning_effort":"high","messages":[{"role":"user","content":"1+1"}]}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("chat stream: %d %s", rec.Code, rec.Body)
		}
		var think, text strings.Builder
		for _, line := range strings.Split(rec.Body.String(), "\n") {
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok || data == "[DONE]" {
				continue
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content          string `json:"content"`
						ReasoningContent string `json:"reasoning_content"`
					} `json:"delta"`
				} `json:"choices"`
			}
			if json.Unmarshal([]byte(data), &chunk) == nil && len(chunk.Choices) > 0 {
				think.WriteString(chunk.Choices[0].Delta.ReasoningContent)
				text.WriteString(chunk.Choices[0].Delta.Content)
			}
		}
		if think.String() != "The sum is 2." || text.String() != "2" {
			t.Errorf("chat stream: reasoning=%q content=%q, want %q / %q", think.String(), text.String(), "The sum is 2.", "2")
		}
	}

	// 2. Non-streaming /v1/chat/completions receives message.reasoning_content.
	{
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"vercel/deepseek/deepseek-v4.1-flash-1214","stream":false,"reasoning_effort":"high","messages":[{"role":"user","content":"1+1"}]}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("chat whole: %d %s", rec.Code, rec.Body)
		}
		var out struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Choices) == 0 {
			t.Fatalf("chat whole parse: %v %s", err, rec.Body)
		}
		if out.Choices[0].Message.ReasoningContent != "The sum is 2." || out.Choices[0].Message.Content != "2" {
			t.Errorf("chat whole: reasoning=%q content=%q, want %q / %q", out.Choices[0].Message.ReasoningContent, out.Choices[0].Message.Content, "The sum is 2.", "2")
		}
	}

	// 3. Streaming /v1/responses passthrough (both non-Codex and Codex clients)
	// normalizes response.reasoning.delta/.done to response.reasoning_text.delta/.done
	// instead of dropping them in responsesEnumTidy.
	for _, ua := range []string{"sai/1.0", "codex_cli_rs/0.166.0"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"vercel/deepseek/deepseek-v4.1-flash-1214","stream":true,"reasoning":{"effort":"high","summary":"concise"},"input":"1+1"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("responses (%s): %d %s", ua, rec.Code, rec.Body)
		}
		got := rec.Body.String()
		if strings.Contains(got, "response.reasoning.delta") || strings.Contains(got, "response.reasoning.done") {
			t.Errorf("responses (%s): raw OpenResponses event name leaked:\n%s", ua, got)
		}
		if !strings.Contains(got, "event: response.reasoning_text.delta\n") || !strings.Contains(got, "event: response.reasoning_text.done\n") {
			t.Errorf("responses (%s): missing normalized response.reasoning_text event lines:\n%s", ua, got)
		}
		var think strings.Builder
		sawDone := false
		for _, line := range strings.Split(got, "\n") {
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok {
				continue
			}
			var ev struct {
				Type  string `json:"type"`
				Delta string `json:"delta"`
				Text  string `json:"text"`
			}
			if json.Unmarshal([]byte(data), &ev) != nil {
				continue
			}
			if ev.Type == "response.reasoning_text.delta" {
				think.WriteString(ev.Delta)
			}
			if ev.Type == "response.reasoning_text.done" && ev.Text == "The sum is 2." {
				sawDone = true
			}
		}
		if think.String() != "The sum is 2." || !sawDone {
			t.Errorf("responses (%s): think=%q sawDone=%v\n%s", ua, think.String(), sawDone, got)
		}
	}
}

// Re-streaming a whole Responses response whose reasoning item carries its
// thought in content[{type:"reasoning_text"}] with an empty summary emits
// reasoning deltas instead of skipping the thought (#10779).
func TestResponsesWholeEventsReasoningContentFallback(t *testing.T) {
	whole := []byte(`{"id":"resp_1","object":"response","status":"completed","model":"deepseek/deepseek-v4.1-flash-1214","output":[{"id":"rs_1","type":"reasoning","status":"completed","summary":[],"content":[{"type":"reasoning_text","text":"First step."}]},{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"42","annotations":[]}]}]}`)
	events := wholeEvents(provider.Responses, whole)
	if len(events) == 0 {
		t.Fatal("wholeEvents returned nothing")
	}
	var gotDelta, gotDone string
	for _, e := range events {
		m, _ := e.data.(obj)
		switch e.name {
		case "response.reasoning_summary_text.delta":
			gotDelta += str(m, "delta")
		case "response.reasoning_summary_text.done":
			gotDone += str(m, "text")
		}
	}
	if gotDelta != "First step." || gotDone != "First step." {
		t.Fatalf("wholeEvents reasoning delta=%q done=%q, want %q", gotDelta, gotDone, "First step.")
	}
}

// OpenResponses aliases (response.reasoning.delta/.done and
// response.reasoning_summary.delta/.done) are recognized by ttft, loop_guard,
// fallback event classification, responsesDecoder, and reasoningTidy (#10779).
func TestOpenResponsesReasoningEventHelpers(t *testing.T) {
	for _, c := range []struct {
		ev, wantNormalized string
	}{
		{"response.reasoning.delta", "response.reasoning_text.delta"},
		{"response.reasoning_summary.delta", "response.reasoning_summary_text.delta"},
	} {
		frame := []byte("event: " + c.ev + "\ndata: {\"type\":\"" + c.ev + "\",\"item_id\":\"rs_1\",\"output_index\":0,\"delta\":\"pondering\"}\n\n")
		content, text, reasoning, _, said := timingParts(frame)
		if !content || text || !reasoning || said != len("pondering") {
			t.Errorf("%s timingParts = (%v,%v,%v,%d), want (true,false,true,%d)", c.ev, content, text, reasoning, said, len("pondering"))
		}
		think, _, _, _ := eventSays(frame)
		if think != "pondering" {
			t.Errorf("%s eventSays think = %q, want %q", c.ev, think, "pondering")
		}
		if kind, _, _ := streamEvent(frame); kind != eventThinking {
			t.Errorf("%s streamEvent = %d, want eventThinking (%d)", c.ev, kind, eventThinking)
		}
		var tidy reasoningTidy
		tidy.sse = true
		out := string(tidy.write(frame)) + string(tidy.flush())
		if !strings.Contains(out, "event: "+c.wantNormalized+"\n") || !strings.Contains(out, `"type":"`+c.wantNormalized+`"`) {
			t.Errorf("%s reasoningTidy = %q, want %q", c.ev, out, c.wantNormalized)
		}
	}
	for _, ev := range []string{"response.reasoning.done", "response.reasoning_summary.done"} {
		frame := []byte("event: " + ev + "\ndata: {\"type\":\"" + ev + "\",\"item_id\":\"rs_1\",\"output_index\":0,\"text\":\"pondering\"}\n\n")
		if kind, _, _ := streamEvent(frame); kind != eventThinking {
			t.Errorf("%s streamEvent = %d, want eventThinking (%d)", ev, kind, eventThinking)
		}
	}
}
