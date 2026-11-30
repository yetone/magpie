package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A Codex conversation on two ChatGPT accounts in turn (Rotate, which
// gives each new turn to the next): it comes back to the first carrying
// what the first sealed beside what the second did. The first refuses the
// second's, and is asked again with only those left out, its own seals
// kept, for its cache to read on past its own earlier turns (@WestLinkin
// on X: three accounts in turn, every return refused and asked again
// with everything sealed left out, the account's own too, so its cache
// read from the opening alone).
func TestOwnSealsGoBackToTheirAccount(t *testing.T) {
	for _, on := range codexAccountRoutes {
		for _, refusal := range sealRefusals {
			t.Run(on.name+", refused "+refusal.name, func(t *testing.T) {
				codexSignedIn(t, "spare@example.com")
				if err := provider.SetRouting("codex", provider.Rotate); err != nil {
					t.Fatal(err)
				}
				up := &accountSealer{stream: refusal.stream}
				up.on(t)
				if on.model == "group/g" {
					if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"codex/gpt-5.5"}, Routing: provider.Rotate}); err != nil {
						t.Fatal(err)
					}
				}
				s := New()
				ask := func(want string, items ...string) {
					t.Helper()
					if code, body := askThread(s, on.path, on.model, "acct-1", items...); code != 200 || !strings.Contains(body, "from "+want) {
						t.Fatalf("%d %s", code, body)
					}
				}

				turn := []string{codexUser("上海天气怎么样")}
				ask("acct-1", turn...)
				up.took()

				// the next turn goes to acct-2, which refuses acct-1's seals
				turn = append(turn, replayedTurn("acct-1", "1"), codexUser("明天呢"))
				ask("acct-2", turn...)
				if got := up.took(); len(got) != 2 || got[1] != (sealedAsk{"acct-2", "message user, " + replayedHeld("acct-1", "1", false) + ", message user"}) {
					t.Fatalf("acct-2 was asked %q", got)
				}

				// back on acct-1: acct-2's seals go, acct-1's own stay
				turn = append(turn, replayedTurn("acct-2", "2"), codexUser("后天呢"))
				ask("acct-1", turn...)
				want := "message user, " + replayedHeld("acct-1", "1", true) + ", message user, " + replayedHeld("acct-2", "2", false) + ", message user"
				if got := up.took(); len(got) != 2 || got[0].acct != "acct-1" || got[1] != (sealedAsk{"acct-1", want}) {
					t.Fatalf("back on acct-1, asked %q\nwant the second %q", got, want)
				}
				if r := lastRoute(s); len(r.Tries) != 2 || r.Tries[0].Fail != failForeign || r.Tries[1].Status != 200 {
					t.Fatalf("tries: %+v", r.Tries)
				}

				// and on acct-2 again: what it refused before is left out up
				// front, acct-1's newer seals are refused and left out, and
				// its own go along
				turn = append(turn, replayedTurn("acct-1", "3"), codexUser("谢谢"))
				ask("acct-2", turn...)
				want = "message user, " + replayedHeld("acct-1", "1", false) + ", message user, " + replayedHeld("acct-2", "2", true) +
					", message user, " + replayedHeld("acct-1", "3", false) + ", message user"
				if got := up.took(); len(got) != 2 || got[1] != (sealedAsk{"acct-2", want}) {
					t.Fatalf("back on acct-2, asked %q\nwant the second %q", got, want)
				}
			})
		}
	}
}

// chatSealer is the ChatGPT backend behind Codex's accounts as a client
// of another API reaches it: each reply's reasoning is sealed as
// "gAAAA-<account>-<n>", ahead of a call when the request didn't end in a
// call's output, ahead of text when it did. Reasoning another account
// sealed is refused as OpenAI refuses it.
type chatSealer struct {
	mu    sync.Mutex
	n     int
	asked []sealedAsk // the account, and the sealed reasoning it was sent
}

func (c *chatSealer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	acct := r.Header.Get("chatgpt-account-id")
	var q struct {
		Input []sealedItem `json:"input"`
	}
	json.Unmarshal(b, &q)
	var encs []string
	foreign := false
	for _, it := range q.Input {
		if it.Type == "reasoning" {
			encs = append(encs, it.Enc)
			foreign = foreign || !strings.HasPrefix(it.Enc, "gAAAA-"+acct+"-")
		}
	}
	c.mu.Lock()
	c.asked = append(c.asked, sealedAsk{acct, strings.Join(encs, ",")})
	c.n++
	n := c.n
	c.mu.Unlock()
	if foreign {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"The encrypted content for item rs_1 could not be verified. Reason: Encrypted content organization_id did not match the target organization.","type":"invalid_request_error","param":null,"code":"invalid_encrypted_content"}}`)
		return
	}
	ev := []string{
		fmt.Sprintf(`data: {"type":"response.created","response":{"id":"r%d","model":"gpt-5.5"}}`, n),
		fmt.Sprintf(`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_%d","summary":[]}}`, n),
		fmt.Sprintf(`data: {"type":"response.reasoning_summary_text.delta","output_index":0,"item_id":"rs_%d","summary_index":0,"delta":"thinking"}`, n),
		fmt.Sprintf(`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_%d","summary":[{"type":"summary_text","text":"thinking"}],"encrypted_content":"gAAAA-%s-%d"}}`, n, acct, n),
	}
	if last := len(q.Input) - 1; last >= 0 && q.Input[last].Type == "function_call_output" {
		ev = append(ev,
			fmt.Sprintf(`data: {"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"msg_%d","role":"assistant","content":[]}}`, n),
			fmt.Sprintf(`data: {"type":"response.output_text.delta","output_index":1,"item_id":"msg_%d","content_index":0,"delta":"from %s"}`, n, acct),
			fmt.Sprintf(`data: {"type":"response.output_item.done","output_index":1,"item":{"type":"message","id":"msg_%d","role":"assistant","content":[{"type":"output_text","text":"from %s"}]}}`, n, acct))
	} else {
		ev = append(ev,
			fmt.Sprintf(`data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_%d","call_id":"call_%d","name":"terminal","arguments":""}}`, n, n),
			fmt.Sprintf(`data: {"type":"response.function_call_arguments.delta","output_index":1,"item_id":"fc_%d","delta":"{\"command\":\"ls\"}"}`, n),
			fmt.Sprintf(`data: {"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","id":"fc_%d","call_id":"call_%d","name":"terminal","arguments":"{\"command\":\"ls\"}","status":"completed"}}`, n, n))
	}
	ev = append(ev, fmt.Sprintf(`data: {"type":"response.completed","response":{"id":"r%d","usage":{"input_tokens":24000,"input_tokens_details":{"cached_tokens":20000},"output_tokens":5}}}`, n))
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(ev...))
}

// took is what was asked since the last call.
func (c *chatSealer) took() []sealedAsk {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.asked
	c.asked = nil
	return out
}

var chatCallID = regexp.MustCompile(`"id":"(call_[^"]+)"`)

// The same for a client of Chat Completions (Hermes Agent's), whose
// reasoning before a call rides in the call's id (reasoning_carry.go): a
// conversation back on the account that sealed it carries that reasoning
// still, only the other account's is left out. Before, the refusal left
// out all of it, the account's own too, for the rest of the conversation.
func TestOwnCarriedReasoningGoesBackToItsAccount(t *testing.T) {
	for _, model := range []string{"codex/gpt-5.5", "group/sol"} {
		t.Run(model, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			if err := provider.SetRouting("codex", provider.Rotate); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{Name: "sol", Members: []string{"codex/gpt-5.5#me@example.com", "codex/gpt-5.5#spare@example.com"}, Routing: provider.Rotate}); err != nil {
				t.Fatal(err)
			}
			up := &chatSealer{}
			upSrv := httptest.NewServer(up)
			t.Cleanup(upSrv.Close)
			was := provider.CodexBase
			provider.CodexBase = upSrv.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })
			s := New()

			msgs := []map[string]any{{"role": "system", "content": "You are Hermes Agent."}}
			ask := func() string {
				t.Helper()
				body, _ := json.Marshal(map[string]any{"model": model, "stream": true, "messages": msgs,
					"tools": json.RawMessage(`[{"type":"function","function":{"name":"terminal","parameters":{"type":"object","properties":{"command":{"type":"string"}}}}}]`)})
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(body)))
				req.Header.Set("Authorization", "Bearer "+TokenFor("hermes"))
				s.Handler().ServeHTTP(rec, req)
				if rec.Code != 200 {
					t.Fatalf("%d %s", rec.Code, rec.Body)
				}
				return rec.Body.String()
			}
			// a turn: the user's words, a call of terminal and its output,
			// and the answer, as Hermes sends them back
			turn := func(words string) {
				t.Helper()
				msgs = append(msgs, map[string]any{"role": "user", "content": words})
				m := chatCallID.FindStringSubmatch(ask())
				if m == nil {
					t.Fatal("no call")
				}
				msgs = append(msgs,
					map[string]any{"role": "assistant", "content": nil, "tool_calls": []map[string]any{{"id": m[1], "type": "function", "function": map[string]any{"name": "terminal", "arguments": `{"command":"ls"}`}}}},
					map[string]any{"role": "tool", "tool_call_id": m[1], "content": "a.go"})
				reply := ask()
				i := strings.Index(reply, "from acct-")
				if i < 0 {
					t.Fatalf("no answer: %s", reply)
				}
				msgs = append(msgs, map[string]any{"role": "assistant", "content": reply[i : i+len("from acct-1")]})
			}

			turn("fix the build")
			if got := up.took(); fmt.Sprint(got) != "[{acct-1 } {acct-1 gAAAA-acct-1-1}]" {
				t.Fatalf("first turn asked %v", got)
			}
			// the next turn goes to acct-2, which refuses acct-1's reasoning
			turn("now the tests")
			if got := up.took(); fmt.Sprint(got) != "[{acct-2 gAAAA-acct-1-1} {acct-2 } {acct-2 gAAAA-acct-2-4}]" {
				t.Fatalf("second turn asked %v", got)
			}
			// back on acct-1: acct-2's goes, acct-1's own stays
			turn("and the docs")
			if got := up.took(); fmt.Sprint(got) != "[{acct-1 gAAAA-acct-1-1,gAAAA-acct-2-4} {acct-1 gAAAA-acct-1-1} {acct-1 gAAAA-acct-1-1,gAAAA-acct-1-7}]" {
				t.Fatalf("back on acct-1, asked %v", got)
			}
			// and on acct-2 again: acct-1's left out up front once refused,
			// the newer one refused and left out, acct-2's own kept
			turn("ship it")
			if got := up.took(); fmt.Sprint(got) != "[{acct-2 gAAAA-acct-2-4,gAAAA-acct-1-7} {acct-2 gAAAA-acct-2-4} {acct-2 gAAAA-acct-2-4,gAAAA-acct-2-10}]" {
				t.Fatalf("back on acct-2, asked %v", got)
			}
		})
	}
}
