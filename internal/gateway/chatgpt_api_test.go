package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// siwcSignedIn signs a ChatGPT API account in, under a temp HOME, asked
// at f.
func siwcSignedIn(t *testing.T, f *fake) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))

	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	t.Cleanup(provider.SIWCForTest(up.URL, up.URL+"/v1"))

	auth, _ := json.Marshal(map[string]any{
		"clientId": "oaiapp_1", "hostId": "urn:uuid:00000000-0000-4000-8000-000000000000", "sub": "user-1",
		"email": "me@example.com", "access": "at-live", "refresh": "rt-live",
		"expires": time.Now().Add(time.Hour), "scopes": []string{"chatgpt.tokens.use.direct"},
	})
	dir := filepath.Dir(provider.Path())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal([]map[string]any{{
		"agent": provider.ChatGPTAPIID, "user": "me@example.com", "plan": "plus", "on": true, "auth": json.RawMessage(auth),
	}})
	if err := os.WriteFile(filepath.Join(dir, "logins.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// #933: a ChatGPT plan signed in with OpenAI's Sign in with ChatGPT is
// asked on api.openai.com's Responses with its token, whichever API the
// agent speaks, with the agent's own instructions — none of Codex's — and
// without the fields that API refuses for a ChatGPT token.
func TestChatGPTAPIRequests(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
		`data: {"type":"response.output_text.delta","delta":"pong"}`,
		`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":7,"output_tokens":1}}}`)}
	siwcSignedIn(t, f)

	for _, tt := range []struct{ name, path, body string }{
		{"chat", "/v1/chat/completions", `{"model":"chatgpt-api/gpt-5.5","max_tokens":64,"temperature":0.3,"messages":[{"role":"system","content":"You are my agent."},{"role":"user","content":"ping"}]}`},
		{"messages", "/v1/messages", `{"model":"chatgpt-api/gpt-5.5","max_tokens":64,"temperature":0.3,"system":"You are my agent.","messages":[{"role":"user","content":"ping"}]}`},
		{"responses", "/v1/responses", `{"model":"chatgpt-api/gpt-5.5","max_output_tokens":64,"temperature":0.3,"store":true,"instructions":"You are my agent.","input":"ping"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f.got, f.path, f.head = nil, "", nil
			code, out := post(t, tt.path, tt.body)
			if code != 200 || !strings.Contains(out, "pong") {
				t.Fatalf("%d %s", code, out)
			}
			if f.path != "/v1/responses" {
				t.Fatalf("went to %s", f.path)
			}
			if got := f.head.Get("Authorization"); got != "Bearer at-live" {
				t.Errorf("Authorization %q", got)
			}
			if f.head.Get("chatgpt-account-id") != "" || f.head.Get("originator") != "" {
				t.Errorf("Codex's headers sent: %v", f.head)
			}
			var m map[string]any
			if err := json.Unmarshal(f.got, &m); err != nil {
				t.Fatalf("upstream %s", f.got)
			}
			if m["model"] != "gpt-5.5" || m["store"] != false || m["stream"] != true {
				t.Errorf("body %s", f.got)
			}
			for _, k := range []string{"max_output_tokens", "temperature", "prompt_cache_retention"} {
				if _, ok := m[k]; ok {
					t.Errorf("%s sent: %s", k, f.got)
				}
			}
			body := string(f.got)
			if !strings.Contains(body, "You are my agent.") || strings.Contains(body, "Codex") {
				t.Errorf("instructions not the agent's own: %s", body)
			}
		})
	}
}

// A ChatGPT API account only streams, as a Codex account does, and a
// Responses request asked for one body was translated: a tool the
// translation has no case for (accomplish's video_read) and the
// input_video_reference beside it were dropped, tool_choice required with
// them, and the reply was a 200 that said tools [] and tool_choice auto,
// while the same request streamed was OpenAI's 400. Both are relayed now,
// so both get what OpenAI answers.
func TestChatGPTAPIOneBodyAsSent(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5","status":"in_progress"}}`,
		`data: {"type":"response.output_text.delta","delta":"pong"}`,
		`data: {"type":"response.completed","response":{"id":"r1","object":"response","status":"completed","tools":[{"type":"function","name":"look"}],"tool_choice":"required","usage":{"input_tokens":7,"output_tokens":1}}}`),
		refuse: func(body []byte) (int, string) {
			if strings.Contains(string(body), `"video_read"`) {
				return 400, `{"error":{"message":"Unsupported tool type: video_read","type":"invalid_request_error","param":"tools[0].type","code":null}}`
			}
			return 0, ""
		}}
	siwcSignedIn(t, f)
	asked := `"tool_choice":"required","tools":[{"type":"video_read","execution":"client"}],"input":[{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip-01"},{"type":"input_text","text":"Inspect clip-01 using video_read. Request metadata first."}]}]}`
	for _, stream := range []string{"true", "false"} {
		f.got, f.path = nil, ""
		code, out := post(t, "/v1/responses", `{"model":"chatgpt-api/gpt-5.5","stream":`+stream+`,`+asked)
		for _, want := range []string{`"type":"video_read"`, `"video_id":"clip-01"`, `"tool_choice":"required"`} {
			if !strings.Contains(string(f.got), want) {
				t.Errorf("stream %s: %s not sent: %s", stream, want, f.got)
			}
		}
		if code != 400 || !strings.Contains(out, "Unsupported tool type: video_read") {
			t.Errorf("stream %s: %d %s, want OpenAI's 400", stream, code, out)
		}
	}
	// a tool it takes is answered whole with the response OpenAI's stream
	// ended with, its tools and tool_choice as it said them, not magpie's
	// rendering of a translation
	f.got = nil
	code, out := post(t, "/v1/responses", `{"model":"chatgpt-api/gpt-5.5","tool_choice":"required","tools":[{"type":"function","name":"look","parameters":{"type":"object","properties":{}}}],"input":"ping"}`)
	var reply struct {
		Object     string `json:"object"`
		Status     string `json:"status"`
		ToolChoice string `json:"tool_choice"`
		Tools      []struct {
			Type string `json:"type"`
		} `json:"tools"`
		Output []any `json:"output"`
	}
	json.Unmarshal([]byte(out), &reply)
	if code != 200 || reply.Object != "response" || reply.Status != "completed" || reply.ToolChoice != "required" ||
		len(reply.Tools) != 1 || reply.Tools[0].Type != "function" || len(reply.Output) != 1 || !strings.Contains(out, "pong") {
		t.Errorf("function: %d %s\nsent %s", code, out, f.got)
	}
}
