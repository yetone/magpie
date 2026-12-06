package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// messagesIDChecker plays a Messages relay that checks a call's id at 64
// characters, in the words smithereens' WasAI used: each tool_use's id
// and each tool_result's tool_use_id. It keeps every request's ids as
// pairs of use and result, and answers with a text.
type messagesIDChecker struct {
	mu    sync.Mutex
	uses  [][]string
	using [][]string
}

func (u *messagesIDChecker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var q struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	json.Unmarshal(body, &q)
	var uses, results []string
	for _, m := range q.Messages {
		var blocks []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			ToolUseID string `json:"tool_use_id"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				uses = append(uses, b.ID)
			case "tool_result":
				results = append(results, b.ToolUseID)
			}
		}
	}
	u.mu.Lock()
	u.uses = append(u.uses, uses)
	u.using = append(u.using, results)
	u.mu.Unlock()
	for i, id := range append(uses, results...) {
		if len(id) > 64 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid 'input[`+mustString(int64(i))+`].call_id': string too long. Expected a string with maximum length 64, but got a string with length `+mustString(int64(len(id)))+` instead."}}`)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"DONE"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":1}}`)
}

// smithereens' case on Discord: Claude Code on a group, one turn
// translated to a Responses member that seals its reasoning, so the call
// it is given carries the key (69 characters there), and the session's
// next turn relayed on Messages to a member whose relay checks ids at 64.
// The relayed turn goes with the call's own id on the call and on its
// result alike; a Chat client's next turn relayed on Chat the same.
func TestCallIDMarksOffOnARelayedTurn(t *testing.T) {
	reply, err := os.ReadFile(grokReasonedCallFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Chat} {
		t.Run(string(from), func(t *testing.T) {
			fresh(t)
			sealer := httptest.NewServer(&grokCallUp{reply: reply})
			defer sealer.Close()
			msgs := &messagesIDChecker{}
			chat := &callIDChecker{}
			relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/chat/completions") {
					chat.ServeHTTP(w, r)
					return
				}
				msgs.ServeHTTP(w, r)
			}))
			defer relay.Close()
			if err := provider.Save(provider.Provider{ID: "sealer", Name: "Sealer", Key: "k", Models: []string{"fake-resp"}, Responses: sealer.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			relayed := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"m"}}
			path := "/v1/chat/completions"
			if from == provider.Anthropic {
				relayed.Anthropic = relay.URL
				path = "/v1/messages"
			} else {
				relayed.Chat = relay.URL + "/v1"
			}
			if err := provider.Save(relayed); err != nil {
				t.Fatal(err)
			}
			h := New().Handler()
			ask := func(body string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
				return rec
			}
			rec := ask(grokAsk(from, "sealer/fake-resp", "", true))
			if rec.Code != 200 {
				t.Fatalf("the translated turn: %d %s", rec.Code, rec.Body)
			}
			id := askedCallID(t, from, rec.Body.Bytes(), true)
			if !strings.Contains(id, reasonTail) || len(id) <= 64 {
				t.Fatalf("the translated turn's call is %q: no key on it to take off", id)
			}
			own := reasonlessID(id)
			if own != grokReasonedCallID {
				t.Fatalf("the call's own id is %q, want %q", own, grokReasonedCallID)
			}
			rec = ask(grokAsk(from, "relay/m", id, false))
			if rec.Code != 200 {
				t.Fatalf("the relayed turn: %d %s", rec.Code, rec.Body)
			}
			var sent [][]string
			if from == provider.Anthropic {
				msgs.mu.Lock()
				if len(msgs.uses) != 1 {
					t.Fatalf("the relay was asked %d times", len(msgs.uses))
				}
				sent = [][]string{msgs.uses[0], msgs.using[0]}
				msgs.mu.Unlock()
			} else {
				asked := chat.sent()
				if len(asked) != 1 || len(asked[0]) != 2 {
					t.Fatalf("the relay was asked %v", asked)
				}
				sent = [][]string{asked[0][:1], asked[0][1:]}
			}
			for _, ids := range sent {
				if len(ids) != 1 || ids[0] != own {
					t.Fatalf("the relay was sent the call and its result as %v, want %q on both", sent, own)
				}
			}
		})
	}
}

// What comes off a relayed body is magpie's own marks: the key of sealed
// reasoning, a thought signature, kept or written out, whether or not
// magpie still has what they name. A call's id with no mark, a long one
// another provider made included, goes as it came, and so does a body
// with none; another magpie is sent the marks, which it reads itself.
func TestOwnCallIDsOutTakesOffMarksAlone(t *testing.T) {
	fresh(t)
	key := strings.Repeat("A", reasonKeyLen)
	rk := "toolu_01ABCDEFGHIJKLMNOPQRSTUVWX" + reasonTail + key
	kept := "call_7" + sigKeptTail + key
	both := "call_8" + sigKeptTail + key + reasonTail + key
	inline := signedID("call_9", "c2lnbmF0dXJl") // a signature written into the id
	if inline == "call_9" || ownCallID(inline) != "call_9" {
		t.Fatalf("an inline signature's id %q comes off as %q", inline, ownCallID(inline))
	}
	for id, want := range map[string]string{
		rk:                 "toolu_01ABCDEFGHIJKLMNOPQRSTUVWX",
		kept:               "call_7",
		both:               "call_8",
		inline:             "call_9",
		cursorCallID:       cursorCallID,
		"toolu_01short":    "toolu_01short",
		"__tests__helper":  "__tests__helper",
		reasonTail + key:   reasonTail + key, // nothing before the mark
		"x" + reasonTail:   "x" + reasonTail, // a key too short
		"a__rk16__" + "bb": "a__rk16__bb",
	} {
		if got := ownCallID(id); got != want {
			t.Errorf("ownCallID(%q) = %q, want %q", id, got, want)
		}
	}
	relay := provider.Provider{ID: "relay", Name: "Relay"}
	remote := provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset}
	bodies := map[provider.Protocol]string{
		provider.Anthropic: `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"text","text":"` + rk + `"},{"type":"tool_use","id":"` + rk + `","name":"Bash","input":{"c":"` + kept + `"}},{"type":"tool_use","id":"` + cursorCallID + `","name":"Bash","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + rk + `","content":"ok"},{"type":"tool_result","tool_use_id":"` + cursorCallID + `","content":"ok"}]}]}`,
		provider.Chat:      `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":null,"tool_calls":[{"id":"` + rk + `","type":"function","function":{"name":"Bash","arguments":"{}"}},{"id":"` + cursorCallID + `","type":"function","function":{"name":"Bash","arguments":"{}"}}]},{"role":"tool","tool_call_id":"` + rk + `","content":"ok"},{"role":"tool","tool_call_id":"` + cursorCallID + `","content":"ok"}]}`,
		provider.Responses: `{"model":"m","input":[{"role":"user","content":"hi"},{"type":"function_call","call_id":"` + rk + `","name":"Bash","arguments":"{}"},{"type":"function_call_output","call_id":"` + rk + `","output":"ok"},{"type":"function_call","call_id":"` + cursorCallID + `","name":"Bash","arguments":"{}"},{"type":"function_call_output","call_id":"` + cursorCallID + `","output":"ok"}]}`,
		provider.Gemini:    `{"contents":[{"role":"user","parts":[{"text":"hi"}]},{"role":"model","parts":[{"functionCall":{"id":"` + rk + `","name":"Bash","args":{}}},{"functionCall":{"id":"` + cursorCallID + `","name":"Bash","args":{}}}]},{"role":"user","parts":[{"functionResponse":{"id":"` + rk + `","name":"Bash","response":{"ok":true}}},{"functionResponse":{"id":"` + cursorCallID + `","name":"Bash","response":{"ok":true}}}]}]}`,
	}
	for proto, body := range bodies {
		out := string(ownCallIDsOut(relay, proto, []byte(body)))
		// every place the marked id was a call's or a result's id, and
		// only those: a text or a tool's input saying it is the client's
		if want := strings.Count(body, `"`+rk+`"`) - strings.Count(out, `"`+rk+`"`); want != 2 {
			t.Errorf("%s: %d ids taken off, want the call's and its result's:\n%s", proto, want, out)
		}
		if strings.Count(out, `"toolu_01ABCDEFGHIJKLMNOPQRSTUVWX"`) != 2 {
			t.Errorf("%s: the call and its result don't pair:\n%s", proto, out)
		}
		if strings.Count(out, cursorCallID) != 2 {
			t.Errorf("%s: another provider's id changed:\n%s", proto, out)
		}
		if got := string(ownCallIDsOut(remote, proto, []byte(body))); got != body {
			t.Errorf("%s: another magpie was sent\n%s", proto, got)
		}
		if got := string(ownCallIDsOut(relay, proto, []byte(strings.ReplaceAll(body, rk, inline)))); strings.Count(got, `"call_9"`) != 2 {
			t.Errorf("%s: an inline signature stayed on:\n%s", proto, got)
		}
		plain := strings.ReplaceAll(strings.ReplaceAll(body, rk, "toolu_01plain"), `"hi"`, `"see __tests__ and __ts_x"`)
		if got := string(ownCallIDsOut(relay, proto, []byte(plain))); got != plain {
			t.Errorf("%s: a body with no mark changed:\n%s", proto, got)
		}
	}
}
