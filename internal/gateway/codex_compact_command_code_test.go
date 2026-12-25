package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #5181: Command Code gave only the parameter in its message. There
// was no unsupported_input_item code. The same text in a message worked.
const commandCodeInputOnly = `{"error":{"message":"Command Code: The provider rejected this request (type: invalid_request_error, param: input). (HTTP 400)","type":"invalid_request_error"}}`

// The same of an OpenAI model it serves (xgelila on #5181, gpt-6-luna).
const commandCodeInputValue = `{"error":{"message":"Command Code: The provider rejected this request (code: invalid_value, param: input). (HTTP 400)","type":"invalid_request_error","param":"input","code":"invalid_value"}}`

func TestCodexCompactCommandCodeInput(t *testing.T) {
	const user = `{"type":"message","role":"user","content":"Two red apples."},`
	const agent = `{"type":"agent_message","author":"/root","recipient":"/root/research","content":[{"type":"input_text","text":"Keep the count."}]},`
	const ref = `{"type":"item_reference","id":"msg_1"},`
	const patch = `{"type":"custom_tool_call","call_id":"call_1","name":"apply_patch","input":"*** Begin Patch"},{"type":"custom_tool_call_output","call_id":"call_1","output":"Success"},`
	const call = `{"type":"function_call","call_id":"call_2","name":"exec_command","arguments":"{}"},{"type":"function_call_output","call_id":"call_2","output":"two"},`
	for _, tc := range []struct {
		name, items, reply string
		status             int
		retry              bool
	}{
		{"agent", user + agent, commandCodeInputOnly, 400, true},
		{"one hop", user + agent, strings.Replace(commandCodeInputOnly, " (HTTP 400)", "", 1), 400, true},
		{"reference with text", user + ref, commandCodeInputOnly, 400, true},
		{"custom tool call", user + patch, commandCodeInputOnly, 400, true},
		{"function call", user + call, commandCodeInputOnly, 400, true},
		{"value", user + agent, commandCodeInputValue, 400, true},
		{"another magpie's 502", user + agent, commandCodeInputValue, 502, true},
		{"an item of the input", user + agent, strings.Replace(commandCodeInputOnly, "param: input", "param: input[1].type", 1), 400, true},
		{"provider renamed", user + agent, strings.Replace(commandCodeInputOnly, "Command Code: ", "CC (mine): ", 1), 400, true},
		{"no provider named", user + agent, strings.Replace(commandCodeInputOnly, "Command Code: ", "", 1), 400, true},
		{"message alone", user, commandCodeInputOnly, 400, false},
		{"words inside a message", `{"type":"message","role":"user","content":"agent_message item_reference"},`, commandCodeInputOnly, 400, false},
		{"empty history after flattening", ref, commandCodeInputOnly, 400, false},
		{"nonempty code", user + agent, strings.Replace(commandCodeInputOnly, `"type":"invalid_request_error"`, `"type":"invalid_request_error","code":"invalid_image"`, 1), 400, false},
		{"image in a message", user + agent, strings.Replace(commandCodeInputOnly, "param: input", "param: input[0].content[1].image_url", 1), 400, false},
		{"another parameter", user + agent, strings.Replace(commandCodeInputOnly, "param: input", "param: tools", 1), 400, false},
		{"another input failure", user + agent, `{"error":{"message":"Invalid input","type":"invalid_request_error","param":"input"}}`, 400, false},
		{"unauthorized", user + agent, commandCodeInputOnly, 401, false},
		{"forbidden", user + agent, commandCodeInputOnly, 403, false},
		{"limited", user + agent, commandCodeInputOnly, 429, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{t: t, reply: wholeSummary(provider.Responses)}
			f.refuse = func(b []byte) (int, string) {
				if !strings.Contains(string(b), "This is the conversation so far") {
					return tc.status, tc.reply
				}
				return 0, ""
			}
			setup(t, provider.Responses, f)
			body := `{"model":"fake/m1","stream":true,"store":false,"prompt_cache_key":"compact-input","input":[` + tc.items + `{"type":"compaction_trigger"}]}`
			s := New()
			if !tc.retry {
				rec := codexPostTo(s, body)
				// The gateway may itself retry a rate limit. It must never
				// turn any of these into a text summary.
				if rec.Code != tc.status || strings.Contains(string(f.got), "This is the conversation so far") || tc.status == 400 && f.calls != 1 {
					t.Fatalf("HTTP %d, %d calls, want original %d", rec.Code, f.calls, tc.status)
				}
				return
			}
			for i := range compactFailsMost + 1 {
				rec := codexPostTo(s, body)
				// a 502 is asked again as a server's failure first
				if rec.Code != 200 || compactedText(t, rec.Body.String()) != "SUMMARY" || tc.status == 400 && f.calls != 2*(i+1) {
					t.Fatalf("try %d: HTTP %d, %d calls, want the model's summary after one retry", i+1, rec.Code, f.calls)
				}
			}
			if !commandCodeTakes(t, f.got) || !strings.Contains(string(f.got), "Two red apples.") || strings.Contains(tc.items, agent) && !strings.Contains(string(f.got), "Keep the count.") {
				t.Fatalf("lost the task or kept a refused item: %s", f.got)
			}
		})
	}
}

// A Codex subagent's own turn carries its task as an agent_message, and
// Command Code refuses it in the same words: the turn is asked as a
// translated one, and so are the next. A turn without such an item is the
// refusal's to tell.
func TestCommandCodeSubagentTurnTranslated(t *testing.T) {
	const agent = `{"type":"agent_message","author":"/root","recipient":"/root/research","content":[{"type":"input_text","text":"Count the red apples."}]}`
	const user = `{"type":"message","role":"user","content":[{"type":"input_text","text":"Count the red apples."}]}`
	for _, tc := range []struct {
		name, items, reply string
		asked              []int // asks in all after each of two turns
		code               int
	}{
		{"subagent", agent, commandCodeInputOnly, []int{2, 3}, 200},
		{"subagent of an OpenAI model", agent, commandCodeInputValue, []int{2, 3}, 200},
		{"no agent_message", user, commandCodeInputOnly, []int{1, 2}, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			var asked [][]byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				asked = append(asked, b)
				if tc.code == 400 || !commandCodeTakes(t, b) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(400)
					io.WriteString(w, tc.reply)
					return
				}
				answerOK(w, r, true)
			}))
			t.Cleanup(srv.Close)
			if err := provider.Save(provider.Provider{ID: "cc", Name: "Command Code", Key: "k", Models: []string{"m"}, Responses: srv.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			s := New()
			for i, want := range tc.asked {
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"cc/m","stream":true,"store":false,"input":[`+tc.items+`]}`)))
				if rec.Code != tc.code {
					t.Fatalf("turn %d: %d %s", i+1, rec.Code, rec.Body)
				}
				if len(asked) != want {
					t.Fatalf("turn %d: asked %d times in all, want %d", i+1, len(asked), want)
				}
				if last := string(asked[want-1]); !strings.Contains(last, "Count the red apples.") {
					t.Errorf("turn %d went without the task: %s", i+1, last)
				}
			}
		})
	}
}
