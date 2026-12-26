package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// Volcengine Ark's refusals of an account's plan or money, as its error
// code table words them (docs.volcengine.com/docs/82379/1299023), in the
// envelope volcengine-go-sdk's arkruntime/model/error.go reads, with the
// request id Ark ends its messages with.
const (
	arkNoPlan = `{"error":{"code":"InvalidSubscription","message":"Your account (2100123456) does not have a valid coding plan subscription, or your subscription has expired. Request id: 021766112233445566778899aabbccddeeff00112233aabbccdd","param":"","type":"Forbidden"}}`
	arkOwes   = `{"error":{"code":"AccountOverdueError","message":"The request failed because your account has an overdue balance. Request ID: 021766112233445566778899aabbccddeeff00112233aabbccdd","param":"","type":"Forbidden"}}`
	arkOwesOp = `{"error":{"code":"OperationDenied.ServiceOverdue","message":"Operation is denied because your account balance is overdue. Request id: 021766112233445566778899aabbccddeeff00112233aabbccdd","param":"","type":"Forbidden"}}`
)

// Which refusals are read as an Ark account's plan or money: a key at
// any Ark endpoint (Coding Plan, Agent Plan, pay as you go, BytePlus), by
// the code or, retold without it, by the words; not the same body from
// another vendor, a relay in front of Ark, an account, nor a 5xx; and the
// refusals that are about the model or the request stay as they were.
func TestArkAccountOutScoped(t *testing.T) {
	ark := func(chat string) provider.Provider { return provider.Provider{ID: "volcengine", Key: "k", Chat: chat} }
	coding := ark("https://ark.cn-beijing.volces.com/api/coding/v3")
	agentPlan := ark("https://ark.cn-beijing.volces.com/api/plan/v3")
	payg := ark("https://ark.cn-beijing.volces.com/api/v3")
	byteplus := ark("https://ark.ap-southeast.bytepluses.com/api/v3")
	anthropicOnly := provider.Provider{ID: "volcengine", Key: "k", Anthropic: "https://ark.cn-beijing.volces.com/api/coding"}
	preset := provider.Provider{ID: "volc2", Key: "k", Preset: "volcengine", Chat: "http://127.0.0.1:9/api/coding/v3"}
	relay := provider.Provider{ID: "relay", Key: "k", Chat: "https://relay.example.com/v1"}
	openai := provider.Provider{ID: "openai", Key: "k", Chat: "https://api.openai.com/v1"}
	lookalike := provider.Provider{ID: "x", Key: "k", Chat: "https://ark.cn-beijing.volces.com.evil.example/v1"}
	account := provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: "me@example.com"}, Chat: "https://ark.cn-beijing.volces.com/api/v3"}
	retold := `{"type":"error","error":{"type":"invalid_request_error","message":"火山方舟: Your account (2100123456) does not have a valid coding plan subscription, or your subscription has expired."}}`
	notAccount := []string{
		`{"error":{"code":"InvalidParameter","message":"A parameter specified in the request is not valid: messages. Request id: 0217","param":"messages","type":"BadRequest"}}`,
		`{"error":{"code":"ModelNotOpen","message":"Your account 2100123456 has not activated the model doubao-seed-code. Please activate the model service in the Ark Console. Request id: 0217","param":"","type":"NotFound"}}`,
		`{"error":{"code":"SensitiveContentDetected","message":"The request failed because the input text may contain sensitive information. Request id: 0217","param":"","type":"BadRequest"}}`,
	}
	for _, c := range []struct {
		name   string
		p      provider.Provider
		status int
		body   string
		want   bool
	}{
		{"coding plan", coding, 400, arkNoPlan, true},
		{"coding plan 403", coding, 403, arkNoPlan, true},
		{"agent plan", agentPlan, 400, arkNoPlan, true},
		{"pay as you go", payg, 400, arkNoPlan, true},
		{"byteplus", byteplus, 400, arkNoPlan, true},
		{"anthropic endpoint", anthropicOnly, 400, arkNoPlan, true},
		{"preset at another host", preset, 400, arkNoPlan, true},
		{"retold without the code", coding, 400, retold, true},
		{"overdue", payg, 403, arkOwes, true},
		{"service overdue", payg, 403, arkOwesOp, true},
		{"5xx", coding, 502, arkNoPlan, false},
		{"relay", relay, 400, arkNoPlan, false},
		{"openai", openai, 400, arkNoPlan, false},
		{"look-alike host", lookalike, 400, arkNoPlan, false},
		{"account", account, 400, arkNoPlan, false},
		{"bad request", coding, 400, notAccount[0], false},
		{"model not open", coding, 404, notAccount[1], false},
		{"content", coding, 400, notAccount[2], false},
	} {
		if got := arkAccountOut(c.p, c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s: arkAccountOut %v, want %v", c.name, got, c.want)
		}
		if c.want {
			if f := failureOf(&candidate{p: c.p}, c.status, []byte(c.body)); f != failCredit {
				t.Errorf("%s: failureOf %q, want credit", c.name, f)
			}
			if !retryableOn(c.p, c.status, []byte(c.body)) {
				t.Errorf("%s: not asked of the next member", c.name)
			}
		}
	}
	// another vendor's same 400 is as before: the agent's, resting nobody
	for _, p := range []provider.Provider{relay, openai} {
		if retryableOn(p, 400, []byte(arkNoPlan)) || retryable(400, []byte(arkNoPlan)) {
			t.Errorf("%s: its 400 is asked of the next member", p.ID)
		}
		if f := failureOf(&candidate{p: p}, 400, []byte(arkNoPlan)); f != failure(400, []byte(arkNoPlan)) || f == failCredit {
			t.Errorf("%s: failureOf %q, want it unchanged", p.ID, f)
		}
	}
	// a refusal about the model or the request is the same on Ark as anywhere
	for _, b := range notAccount {
		if f, g := failureOf(&candidate{p: coding}, 400, []byte(b)), failureOf(&candidate{p: relay}, 400, []byte(b)); f != g {
			t.Errorf("%.60s: %q on Ark, %q elsewhere", b, f, g)
		}
	}
}

// An Ark key whose plan has expired rests as out of credit, longer each
// time it is refused so, and "Try now" lifts it.
func TestArkExpiredPlanRestsAsOutOfCredit(t *testing.T) {
	fresh(t)
	s := New()
	key := candidate{p: provider.Provider{ID: "volcengine", Key: "k", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3"}, model: "deepseek-v3.2", rest: "volcengine#k"}
	id := key.restKey()
	for i, want := range creditLadder[:3] {
		r := s.restAfter(&key, http.StatusBadRequest, http.Header{}, []byte(arkNoPlan))
		if r.Why != failCredit || r.Failures != i+1 || !restNear(time.Until(r.Until), want, time.Minute) {
			t.Fatalf("refusal %d: rests %v (%s, failures %d), want %v", i+1, time.Until(r.Until).Round(time.Second), r.Why, r.Failures, want)
		}
		expire(id)
	}
	s.restAfter(&key, http.StatusBadRequest, http.Header{}, []byte(arkNoPlan))
	if !s.Unrest(id) {
		t.Fatal("Try now lifted nothing")
	}
}

// cheez_ai on X: a DeepSeek group whose member on a Volcengine Coding Plan
// had expired failed now and then. Ark answered 400 InvalidSubscription,
// and that went to the agent; the group's next member was never asked.
// Now the next member answers, on every route, streamed and not, and the
// Ark member rests as out of credit, so the next request goes past it.
// The same 400 from a member that isn't Ark is the agent's, as before.
func TestArkExpiredPlanGroupMovesOn(t *testing.T) {
	asks := []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"ping"}]}`},
		{"/v1/chat/completions", `{"model":"group/g","messages":[{"role":"user","content":"ping"}]}`},
		{"/v1/messages", `{"model":"group/g","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"ping"}]}`},
		{"/v1/messages", `{"model":"group/g","max_tokens":50,"messages":[{"role":"user","content":"ping"}]}`},
		{"/v1/responses", `{"model":"group/g","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`},
		{"/v1/responses", `{"model":"group/g","input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`},
	}
	for _, isArk := range []bool{true, false} {
		for _, ask := range asks {
			name := map[bool]string{true: "ark", false: "relay"}[isArk] + ask.path + map[bool]string{true: "/stream", false: "/whole"}[strings.Contains(ask.body, `"stream":true`)]
			t.Run(name, func(t *testing.T) {
				fresh(t)
				var asked []string
				up := func(id string) string {
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						b, _ := io.ReadAll(r.Body)
						asked = append(asked, id)
						if id == "a" {
							w.Header().Set("Content-Type", "application/json")
							w.WriteHeader(400)
							io.WriteString(w, arkNoPlan)
							return
						}
						if gjson.GetBytes(b, "stream").Bool() {
							w.Header().Set("Content-Type", "text/event-stream")
							io.WriteString(w, sse(`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"from b"},"finish_reason":null}]}`,
								`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`,
								`data: [DONE]`))
							return
						}
						w.Header().Set("Content-Type", "application/json")
						io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"from b"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
					}))
					t.Cleanup(srv.Close)
					return srv.URL
				}
				a := provider.Provider{ID: "a", Name: "火山方舟", Key: "k-a", Models: []string{"m"}, Chat: up("a") + "/api/coding/v3"}
				if isArk {
					a.Preset = "volcengine"
				}
				b := provider.Provider{ID: "b", Name: "DeepSeek", Key: "k-b", Models: []string{"m"}, Chat: up("b") + "/v1"}
				for _, p := range []provider.Provider{a, b} {
					if err := provider.Save(p); err != nil {
						t.Fatal(err)
					}
				}
				if err := provider.SaveGroup(provider.Group{Name: "g", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
					t.Fatal(err)
				}
				s := New()
				code, body := sendTo(s, ask.path, ask.body)
				if !isArk {
					if code != 400 || strings.Join(asked, ",") != "a" {
						t.Fatalf("not Ark: status %d: %.300s (asked %v)", code, body, asked)
					}
					return
				}
				if code != 200 || !strings.Contains(body, "from b") || strings.Join(asked, ",") != "a,b" {
					t.Fatalf("status %d: %.400s (asked %v)", code, body, asked)
				}
				if r := lastRoute(s); len(r.Tries) != 2 || r.Tries[0].Fail != failCredit || r.Tries[0].Rest == nil {
					t.Fatalf("the expired Ark member: %+v", r.Tries)
				}
				asked = nil
				if code, body := sendTo(s, ask.path, ask.body); code != 200 || strings.Join(asked, ",") != "b" {
					t.Fatalf("next: %d %.300s (asked %v)", code, body, asked)
				}
			})
		}
	}
}
