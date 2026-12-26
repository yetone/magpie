package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// poolSpentSaid is a relay's 503, word for word as CyberCaius quoted it on
// Discord (the user's name XXX as they wrote it), once every account it
// has for the user is out of its allowance.
const poolSpentSaid = `auth_unavailable: key-router: no primary or access account of user "XXX" is available for model gpt-6.2-sol (quota exhausted, cooling down or disabled) (providers=codex, model=gpt-6.2-sol)`

func poolSpentBody() string {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": poolSpentSaid, "type": "server_error", "code": "internal_server_error"}})
	return string(b)
}

// The relay's words are an allowance used up, whatever status they come
// with, and the model's alone, as its cooled-down credentials are.
func TestPoolSpentIsTheModelsQuota(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	fresh(t)
	forgetSinks(t)
	allowances = func(string) map[string]provider.Allowance { return map[string]provider.Allowance{} }
	key := func(model string) candidate {
		return candidate{p: provider.Provider{ID: "relay", Key: "sk-relay"}, model: model, rest: "relay"}
	}
	s := &Server{}
	for _, status := range []int{503, 500, 429} {
		if got := failure(status, []byte(poolSpentBody())); got != failQuota {
			t.Errorf("%d reads as %q, want %q", status, got, failQuota)
		}
	}
	r := s.restAfter(ptrTo(key("gpt-6.2-sol")), 503, http.Header{}, []byte(poolSpentBody()))
	if r.Why != failQuota || r.Key != ptrTo(key("gpt-6.2-sol")).restID() {
		t.Fatalf("rested %+v, want the model alone, out of quota", r)
	}
	t.Logf("rests %v", time.Until(r.Until).Round(time.Second))
	if _, ok := restOf(ptrTo(key("gpt-6.1-terra")).restKey()); ok {
		t.Fatal("the whole key rests")
	}
	// an outage in like words is still an outage
	for _, msg := range []string{
		"no account is available for model gpt-6.2-sol right now, the upstream is down",
		`当前模型 gpt-6.2-sol 负载已经达到上限，请稍后重试`,
	} {
		if got := failure(503, []byte(`{"error":{"message":"`+msg+`"}}`)); got != failOther {
			t.Errorf("%q reads as %q", msg, got)
		}
	}
}

// What an agent is told of it once its stream has begun: Codex by a code
// it stops on, the others by a text that doesn't have them ask again. A
// key's own 429 for a plan used up is told the same; a rate limit and an
// outage still say they pass.
func TestSpentIsntToldAsPassing(t *testing.T) {
	for _, c := range []struct {
		status int
		msg    string
		code   string
		passes bool
	}{
		{503, "ChatGPT Team: " + poolSpentSaid, "insufficient_quota", false},
		{429, "ChatGPT Team: " + poolSpentSaid, "insufficient_quota", false},
		{429, "Relay: You exceeded your current quota, please check your plan and billing details.", "insufficient_quota", false},
		{429, "Relay: Too many requests", "rate_limit_exceeded", true},
		{503, "Relay: no account is available for model gpt-6.2-sol right now", "server_error", true},
		{503, "Relay: 当前模型 gpt-6.2-sol 负载已经达到上限，请稍后重试", "server_error", true},
	} {
		if got := responsesCodeFor(c.status, c.msg); got != c.code {
			t.Errorf("%d %q: code %q, want %q", c.status, c.msg, got, c.code)
		}
		if got := saysPassing(c.status, c.msg); piRetries(got) != c.passes {
			t.Errorf("%d told as %q, want asked again %v", c.status, got, c.passes)
		}
	}
}

// An agent on a lone provider whose relay is out of its allowance: the
// relay isn't asked again on every try, and the agent isn't told to ask
// again, whether the refusal comes before its stream has begun or after.
func TestPoolSpentEndsTheTurn(t *testing.T) {
	quietFast(t)
	p := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = p })
	for _, c := range []struct{ name, path, body, agent string }{
		{"Codex", "/v1/responses", `{"model":"team/gpt-6.2-sol","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`, "codex_cli_rs/0.150.0 (Mac OS 26.2.0; arm64)"},
		{"Chat", "/v1/chat/completions", `{"model":"team/gpt-6.2-sol","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "pi/0.90.0"},
		{"Claude Code", "/v1/messages", `{"model":"team/gpt-6.2-sol","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, "claude-cli/2.1.90 (external, cli)"},
	} {
		for _, slow := range []time.Duration{0, 150 * time.Millisecond} {
			t.Run(c.name+" "+slow.String(), func(t *testing.T) {
				fresh(t)
				var asked atomic.Int32
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					io.Copy(io.Discard, r.Body)
					asked.Add(1)
					time.Sleep(slow)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusServiceUnavailable)
					io.WriteString(w, poolSpentBody())
				}))
				defer up.Close()
				if err := provider.Save(provider.Provider{ID: "team", Name: "ChatGPT Team", Responses: up.URL + "/v1", Key: "k", Models: []string{"gpt-6.2-sol"}}); err != nil {
					t.Fatal(err)
				}
				s := New()
				for i := range 4 {
					rec := httptest.NewRecorder()
					req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
					req.Header.Set("User-Agent", c.agent)
					s.Handler().ServeHTTP(rec, req)
					said := ""
					for _, l := range strings.Split(rec.Body.String(), "\n") {
						if strings.Contains(l, "key-router") {
							said = l
						}
					}
					t.Logf("%d: %d, relay asked %d times: %s", i, rec.Code, asked.Load(), said)
					if said == "" || strings.Contains(said, "you can retry") {
						t.Errorf("told %q", said)
					}
					if rec.Code == http.StatusServiceUnavailable {
						t.Error("told as a 503, which is asked again")
					}
					if d, ok := strings.CutPrefix(said, "data: "); ok && c.name == "Codex" {
						if got := gjson.Get(d, "response.error.code").String(); got != "insufficient_quota" {
							t.Errorf("code %q, which Codex asks again on", got)
						}
					}
				}
				// the first refusal's rest is a guess, so the next request
				// asks once more; after that none does
				if n := asked.Load(); n > 2 {
					t.Errorf("the relay was asked %d times for 4 requests", n)
				}
			})
		}
	}
}
