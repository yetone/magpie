package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Copilot's Chat Completions stream can omit the top-level object. A strict
// Chat client refuses the first such chunk even though its choices are a
// valid stream delta (#7115, reported again as #8298).
func TestCopilotChatChunkObject(t *testing.T) {
	copilotFake(t, "gho_chunk_object", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			io.WriteString(w, copilotStudentModels)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"choices":[{"index":0,"delta":{"content":"Hi","role":"assistant"}}],"created":1795011925,"id":"msg_fixture","model":"gpt-4.1"}`,
			`: keepalive`,
			`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"created":1795011925,"id":"msg_fixture","model":"gpt-4.1"}`,
			`data: [DONE]`,
		))
	})
	code, body := postAs(t, New(), "", `{"model":"copilot/gpt-4.1","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusOK || !strings.Contains(body, `"content":"Hi"`) {
		t.Fatalf("%d %s", code, body)
	}
	if got := strings.Count(body, `"object":"chat.completion.chunk"`); got != 2 {
		t.Fatalf("chunks with object = %d, want 2: %s", got, body)
	}
	if !strings.Contains(body, ": keepalive") || !strings.HasSuffix(strings.TrimSpace(body), "data: [DONE]") {
		t.Fatalf("comment or [DONE] changed: %s", body)
	}
}

func TestChatTidyChunkObjectScope(t *testing.T) {
	copilotLine := func(line []byte) []byte { return (&chatTidy{object: true}).line(line) }
	unchanged := []struct {
		name string
		line string
	}{
		{"existing object", `data: {"object":"chat.completion.chunk","choices":[]}`},
		{"existing custom object", `data: {"object":"custom","choices":[]}`},
		{"existing null object", `data: {"object":null,"choices":[]}`},
		{"error", `data: {"error":{"message":"no"}}`},
		{"malformed JSON", `data: {"choices":[}`},
		{"comment", `: keepalive`},
		{"done", `data: [DONE]`},
		{"error event", `event: error`},
		{"non-array choices", `data: {"choices":null}`},
	}
	for _, tc := range unchanged {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(copilotLine([]byte(tc.line))); got != tc.line {
				t.Fatalf("changed %q to %q", tc.line, got)
			}
		})
	}

	line := `data: {"choices":[],  "id":"c","nested":{"object":"keep"}}` + "\r\n"
	if got := string(tidyLine([]byte(line))); got != line {
		t.Fatalf("another vendor's line changed from %q to %q", line, got)
	}
	got := string(copilotLine([]byte(line)))
	if want := `data: {"object":"chat.completion.chunk","choices":[],  "id":"c","nested":{"object":"keep"}}` + "\r\n"; got != want {
		t.Fatalf("mended line = %q, want the object put first and the rest as it came, %q", got, want)
	}
	got = strings.TrimSpace(got)
	var chunk map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "data: ")), &chunk); err != nil {
		t.Fatalf("unreadable chunk %q: %v", got, err)
	}
	if string(chunk["object"]) != `"chat.completion.chunk"` ||
		string(chunk["id"]) != `"c"` ||
		string(chunk["nested"]) != `{"object":"keep"}` {
		t.Fatalf("mended chunk = %s", got)
	}

	usage := `data: {"choices":[],"usage":{"prompt_tokens":1,"completion_tokens":2}}`
	got = string(copilotLine([]byte(usage)))
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "data: ")), &chunk); err != nil {
		t.Fatalf("unreadable usage chunk %q: %v", got, err)
	}
	if string(chunk["object"]) != `"chat.completion.chunk"` ||
		string(chunk["usage"]) != `{"prompt_tokens":1,"completion_tokens":2}` {
		t.Fatalf("mended usage chunk = %s", got)
	}
}

func TestChatTidyChunkObjectIncremental(t *testing.T) {
	present := `data: {"object":"custom","choices":[]}`
	missing := `data: {"choices":[],"id":"later"}`
	tidy := chatTidy{object: true}
	if got := string(tidy.write([]byte(present + "\n" + missing))); got != present+"\n" {
		t.Fatalf("first read = %q, want only the complete line", got)
	}
	got := string(tidy.write([]byte("\n")))
	got += string(tidy.flush())
	if !strings.Contains(got, `"object":"chat.completion.chunk"`) || !strings.Contains(got, `"id":"later"`) {
		t.Fatalf("second read = %q", got)
	}
}

func TestChatTidyChunkObjectMixedReads(t *testing.T) {
	missing := `data: {"choices":[{"delta":{"content":"Hi","object":"nested"}}],"id":"c"}`
	present := `data: {"object":"chat.completion.chunk","choices":[]}`
	for _, input := range []string{
		present + "\n" + missing + "\n",
		missing + "\n" + present + "\n",
	} {
		for _, step := range []int{1, len(input)} {
			tidy := chatTidy{object: true}
			var out []byte
			for i := 0; i < len(input); i += step {
				out = append(out, tidy.write([]byte(input[i:min(i+step, len(input))]))...)
			}
			out = append(out, tidy.flush()...)
			if got := strings.Count(string(out), `"object":"chat.completion.chunk"`); got != 2 {
				t.Fatalf("object chunks = %d for %q: %s", got, input, out)
			}
		}
	}
}
