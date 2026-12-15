package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const copilotReasoningText = "The model is checking the request."

func copilotReasoningTextAPI(t *testing.T, whole bool, sent *[]string) {
	t.Helper()
	var mu sync.Mutex
	copilotAPIFake(t, map[string]string{"gemini-4-hydrogen": `["/chat/completions"]`}, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/models" {
			io.WriteString(w, `{"data":[]}`)
			return
		}
		if r.URL.Path != "/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		*sent = append(*sent, string(b))
		mu.Unlock()
		if whole {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"gemini-4-hydrogen","choices":[{"index":0,"message":{"role":"assistant","content":"answer","reasoning_text":"`+copilotReasoningText+`","reasoning_opaque":"opaque-fixture"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":8,"reasoning_tokens":4}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"c1","model":"gemini-4-hydrogen","choices":[{"index":0,"delta":{"role":"assistant","reasoning_text":"`+copilotReasoningText+`","reasoning_opaque":"opaque-fixture"}}]}`,
			`data: {"id":"c1","model":"gemini-4-hydrogen","choices":[{"index":0,"delta":{"content":"answer"}}]}`,
			`data: {"id":"c1","model":"gemini-4-hydrogen","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":8,"reasoning_tokens":4}}`,
			`data: [DONE]`))
	})
}

// GitHub Copilot's Gemini 4 writes visible thoughts as reasoning_text. Both
// translated client protocols should receive them, while direct Chat keeps
// Copilot's fields intact; a whole upstream reply has the same behavior.
func TestCopilotGeminiReasoningTextThroughHTTP(t *testing.T) {
	for _, c := range []struct {
		name, path, streamBody, wholeBody, streamEvent string
	}{
		{
			name:        "Responses",
			path:        "/v1/responses",
			streamBody:  `{"model":"copilot/gemini-4-hydrogen","stream":true,"input":"check it"}`,
			wholeBody:   `{"model":"copilot/gemini-4-hydrogen","stream":false,"input":"check it"}`,
			streamEvent: `response.reasoning_summary_text.delta`,
		},
		{
			name:        "Messages",
			path:        "/v1/messages",
			streamBody:  `{"model":"copilot/gemini-4-hydrogen","stream":true,"max_tokens":1000,"messages":[{"role":"user","content":"check it"}]}`,
			wholeBody:   `{"model":"copilot/gemini-4-hydrogen","stream":false,"max_tokens":1000,"messages":[{"role":"user","content":"check it"}]}`,
			streamEvent: `"thinking_delta"`,
		},
	} {
		t.Run(c.name+" stream", func(t *testing.T) {
			var sent []string
			copilotReasoningTextAPI(t, false, &sent)
			code, body := post(t, c.path, c.streamBody)
			if code != http.StatusOK || !strings.Contains(body, "answer") || !strings.Contains(body, copilotReasoningText) || !strings.Contains(body, c.streamEvent) {
				t.Fatalf("status %d, translated stream lost reasoning or answer: %s", code, body)
			}
			if countReasoningDelta(c.path, body) != 1 {
				t.Errorf("reasoning was duplicated in the client stream: %s", body)
			}
			if len(sent) != 1 || !strings.Contains(sent[0], `"model":"gemini-4-hydrogen"`) {
				t.Fatalf("Copilot requests: %v", sent)
			}
		})
		t.Run(c.name+" whole client", func(t *testing.T) {
			var sent []string
			copilotReasoningTextAPI(t, false, &sent)
			code, body := post(t, c.path, c.wholeBody)
			if code != http.StatusOK || !strings.Contains(body, "answer") || !strings.Contains(body, copilotReasoningText) {
				t.Fatalf("status %d, translated whole reply lost reasoning or answer: %s", code, body)
			}
		})
	}

	for _, stream := range []bool{true, false} {
		name := "Chat whole"
		streamValue := "false"
		if stream {
			name, streamValue = "Chat stream", "true"
		}
		t.Run(name, func(t *testing.T) {
			var sent []string
			copilotReasoningTextAPI(t, !stream, &sent)
			body := `{"model":"copilot/gemini-4-hydrogen","stream":` + streamValue + `,"messages":[{"role":"user","content":"check it"}]}`
			code, got := post(t, "/v1/chat/completions", body)
			if code != http.StatusOK || !strings.Contains(got, "answer") || !strings.Contains(got, copilotReasoningText) {
				t.Fatalf("status %d, Copilot's chat fields did not reach the caller: %s", code, got)
			}
			if stream && (!strings.Contains(got, `"reasoning_text"`) || !strings.Contains(got, `"reasoning_opaque":"opaque-fixture"`)) {
				t.Errorf("Copilot's Chat fields were changed: %s", got)
			}
			if !stream && !strings.Contains(got, `"reasoning_opaque":"opaque-fixture"`) {
				t.Errorf("whole Copilot Chat fields were changed: %s", got)
			}
		})
	}
}

func TestCopilotGeminiReasoningTextIsThinkingForMetricsAndContinuation(t *testing.T) {
	chunk := []byte(`data: {"choices":[{"delta":{"reasoning_text":"` + copilotReasoningText + `"}}]}`)
	if content, text, reasoning, _ := timingKind(chunk); !content || text || !reasoning {
		t.Errorf("reasoning_text timing = content %v, text %v, reasoning %v", content, text, reasoning)
	}
	var tail chatTail
	tail.see([]byte(`{"choices":[{"delta":{"reasoning_text":"` + copilotReasoningText + `"}}]}`))
	if tail.void() || tail.said() {
		t.Errorf("reasoning-only chunk void=%v said=%v", tail.void(), tail.said())
	}
}

func TestCopilotGeminiReasoningTextWholeChatDecode(t *testing.T) {
	body := []byte(`{"id":"c1","object":"chat.completion","model":"gemini-4-hydrogen","choices":[{"index":0,"message":{"role":"assistant","content":"answer","reasoning_text":"` + copilotReasoningText + `"},"finish_reason":"stop"}]}`)
	whole := wholeEvents(provider.Chat, body)
	if len(whole) == 0 {
		t.Fatal("whole Chat reply was not recognized")
	}
	var got []Event
	d := &chatDecoder{}
	for _, e := range whole {
		b, err := json.Marshal(e.data)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.decode(string(b), func(ev Event) { got = append(got, ev) }); err != nil {
			t.Fatal(err)
		}
	}
	var thought, text string
	for _, ev := range got {
		switch ev.Kind {
		case KThink:
			thought += ev.Text
		case KText:
			text += ev.Text
		}
	}
	if thought != copilotReasoningText || text != "answer" {
		t.Fatalf("whole Chat decoded thinking %q and text %q", thought, text)
	}
}

func countReasoningDelta(path, body string) int {
	n := 0
	for _, ev := range events(body) {
		switch path {
		case "/v1/responses":
			if ev["type"] == "response.reasoning_summary_text.delta" && ev["delta"] == copilotReasoningText {
				n++
			}
		case "/v1/messages":
			if ev["type"] == "content_block_delta" {
				delta, _ := ev["delta"].(map[string]any)
				if delta["type"] == "thinking_delta" && delta["thinking"] == copilotReasoningText {
					n++
				}
			}
		}
	}
	return n
}

// Every other reader of a Chat reply's reasoning takes reasoning_text too:
// a whole reply with only thoughts in it is judged as one with
// reasoning_content is (an empty reply when it stopped, #7446; not when
// cut at its length), a streamed thought is live content, and the loop
// guard reads it as reasoning.
func TestReasoningTextReadEverywhereReasoningIs(t *testing.T) {
	for _, fin := range []string{"stop", "length"} {
		for _, field := range []string{"reasoning_text", "reasoning_content", "reasoning"} {
			whole := []byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"","` + field + `":"` + copilotReasoningText + `"},"finish_reason":"` + fin + `"}]}`)
			if _, _, empty := readWhole(whole); empty != (fin == "stop") {
				t.Errorf("a whole reply with only %s, finish %s: empty %v", field, fin, empty)
			}
		}
	}
	chunk := []byte(`{"choices":[{"delta":{"reasoning_text":"` + copilotReasoningText + `"}}]}`)
	if n := liveContentOf(provider.Chat, chunk); n != len(copilotReasoningText) {
		t.Errorf("live content of a reasoning_text chunk = %d, want %d", n, len(copilotReasoningText))
	}
	if think, text := eventWords(append([]byte("data: "), chunk...)); think != copilotReasoningText || text != "" {
		t.Errorf("loop guard read think %q, text %q", think, text)
	}
}
