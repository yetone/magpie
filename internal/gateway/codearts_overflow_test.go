package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

// codeArtsTooLong is the codearts plugin's answer to a prompt past the
// model's input (鸭神0.0 on Discord, DeepSeek Harness on
// codearts/deepseek-v4.1-flash-1017): Huawei's words as the reporter's
// agent showed them, after the provider's name, with its InferHub code.
const codeArtsTooLong = `{"error":{"message":"Bad request,Prompt length exceeds: the prompt length 1614992 must less than the maximum input length 1044480 (InferHub.ModelArts.81001.400)","type":"upstream_error","code":"InferHub.ModelArts.81001.400"}}`

// CodeArts' two ways of saying the prompt is past the model's input are an
// overflow, which the agent compacts on, and no account's fault; a length
// that isn't the prompt's is neither.
func TestCodeArtsPromptLengthIsAnOverflow(t *testing.T) {
	for _, msg := range []string{
		"CodeArts: Bad request,Prompt length exceeds: the prompt length 1614992 must less than the maximum input length 1044480 (InferHub.ModelArts.81001.400)",
		codeArtsTooLong,
		// #7495, the same 400 to Codex
		"CodeArts: input token limit is 1048576 (InferHub.ModelArts.81001.400)",
		`{"error":{"message":"input token limit is 1048576 (InferHub.ModelArts.81001.400)","type":"upstream_error","code":"InferHub.ModelArts.81001.400"}}`,
	} {
		if !tooLong(400, msg) || !overflowed(400, []byte(msg)) {
			t.Errorf("%q isn't taken for a conversation too long", msg)
		}
		if retryable(400, []byte(msg)) {
			t.Errorf("%q is asked of another account", msg)
		}
		if f := failure(400, []byte(msg)); f != failOther {
			t.Errorf("%q is a %s failure", msg, f)
		}
	}
	for _, msg := range []string{
		"Bad request,the output length 70000 must less than the maximum output length 65536 (InferHub.ModelArts.81001.400)",
		"Bad request,tool name length 80 must less than the maximum length 64",
		"the prompt length 1614992 must less than the maximum input length 1044480, please wait",
		"title length 300 exceeds the maximum input length 256",
		"max_tokens: the prompt length 2000 must less than the maximum input length 1000 minus max_tokens",
		"your daily input token limit is 1000000, reached for today",
	} {
		if tooLong(400, msg) {
			t.Errorf("%q taken for a conversation too long", msg)
		}
	}
}

// Through the plugin host, as CodeArts is served, the refusal reaches the
// agent on each protocol in the words its client compacts on: DeepSeek
// Harness (pi-ai) reads context_length_exceeded in a Chat error's body,
// Claude Code "prompt is too long", Codex the Responses code.
func TestCodeArtsPromptLengthThroughThePlugin(t *testing.T) {
	var asked atomic.Int32
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, codeArtsTooLong)
	}))
	s := New()
	for _, tc := range []struct{ path, body, want string }{
		{"/v1/chat/completions", `{"model":"` + pid + `/fake-1","messages":[{"role":"user","content":"hi"}]}`, "error.code"},
		{"/v1/chat/completions", `{"model":"` + pid + `/fake-1","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "error.code"},
		{"/v1/messages", `{"model":"` + pid + `/fake-1","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, "error.message"},
		{"/v1/responses", `{"model":"` + pid + `/fake-1","input":"hi"}`, "error.code"},
	} {
		asked.Store(0)
		status, got := sendTo(s, tc.path, tc.body)
		said := gjson.Get(got, tc.want).String()
		ok := said == "context_length_exceeded"
		if tc.path == "/v1/messages" {
			ok = strings.HasPrefix(said, "prompt is too long: ")
		}
		if status != http.StatusBadRequest || !ok || !strings.Contains(got, "1044480") {
			t.Errorf("%s %s: %d %s", tc.path, tc.body, status, got)
		}
		if asked.Load() != 1 {
			t.Errorf("%s: the vendor was asked %d times for a prompt it can't take", tc.path, asked.Load())
		}
	}
}

// Once a quiet vendor's stream has its headers out, a Chat client reads
// only the error event's message (the openai SDK throws a stream's error
// with no status or body), so the message itself names
// context_length_exceeded: pi-ai's overflow.ts and DeepSeek Harness's
// isContextWindowExceededError both match it, and neither knows CodeArts'
// own words. Anthropic's message says "prompt is too long", as before the
// headers go; Responses keeps its code.
func TestCodeArtsPromptLengthInAStreamBegun(t *testing.T) {
	for _, tc := range []struct{ path, body, want string }{
		{"/v1/chat/completions", `{"model":"MODEL","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "context_length_exceeded"},
		{"/v1/messages", `{"model":"MODEL","stream":true,"max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, "prompt is too long: "},
		{"/v1/responses", `{"model":"MODEL","stream":true,"input":"hi"}`, "context_length_exceeded"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			hang := make(chan struct{})
			pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				<-hang
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, codeArtsTooLong)
			}))
			quietFast(t)
			heard := make(chan struct{})
			go func() {
				select {
				case <-heard:
				case <-time.After(10 * time.Second):
				}
				close(hang)
			}()
			gw := httptest.NewServer(New().Handler())
			t.Cleanup(gw.Close)
			resp, err := http.Post(gw.URL+tc.path, "application/json", strings.NewReader(strings.Replace(tc.body, "MODEL", pid+"/fake-1", 1)))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body := readQuiet(resp.Body, heard, "")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("the refusal went before the stream's headers (%d), not the case here: %s", resp.StatusCode, body)
			}
			var msg, code string
			for _, line := range strings.Split(body, "\n") {
				d, ok := strings.CutPrefix(line, "data: ")
				if !ok {
					continue
				}
				for _, at := range []string{"error", "response.error"} {
					if e := gjson.Get(d, at); e.IsObject() {
						msg, code = e.Get("message").String(), e.Get("code").String()
					}
				}
			}
			if !strings.Contains(msg, tc.want) || !strings.Contains(msg, "1044480") {
				t.Fatalf("the stream's error says %q: %s", msg, body)
			}
			if code != "context_length_exceeded" {
				t.Fatalf("the stream's error is coded %q: %s", code, body)
			}
		})
	}
}
