package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// limitedModels is a custom provider's upstream, and another provider's
// beside it: the models limited are refused as refuse does, any other is
// answered. It keeps the models asked, in order.
type limitedModels struct {
	mu      sync.Mutex
	limited map[string]bool
	refuse  func(w http.ResponseWriter)
	log     []string
}

func (u *limitedModels) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string `json:"model"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.log = append(u.log, req.Model)
	w.Header().Set("Content-Type", "application/json")
	if u.limited[req.Model] {
		u.refuse(w)
		return
	}
	fmt.Fprintf(w, `{"id":"c1","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`, req.Model)
}

func (u *limitedModels) limit(models ...string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.limited = map[string]bool{}
	for _, m := range models {
		u.limited[m] = true
	}
}

func (u *limitedModels) asked() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.log
	u.log = nil
	return out
}

// endRests ends every rest, as its time coming does.
func endRests() {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	for k := range restingUntil.m {
		restingUntil.m[k] = time.Now().Add(-time.Second)
	}
}

func limitReply(status int, header, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		if k, v, ok := strings.Cut(header, ": "); ok {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

const limitUnsaid = `{"error":{"message":"Too many requests, please slow down","type":"rate_limit_error"}}`

// rgb_cn on X: one model of a custom provider met its limit and "整个上游都
// 无法使用了", its models that had none left too. The model refused rests
// alone and the key's others are asked and answered; a second model refused
// so too says the limit is the key's, which rests whole and is asked
// nothing more; and when the rests end, both are back.
func TestOneModelsLimitLeavesTheKeysOthers(t *testing.T) {
	for _, x := range []struct {
		name   string
		refuse func(http.ResponseWriter)
		timed  bool // the vendor names when: the key's other models aren't asked in the same request
	}{
		{"bare 429", limitReply(429, "", limitUnsaid), false},
		{"429 with Retry-After", limitReply(429, "Retry-After: 300", limitUnsaid), true},
		{"quota words", limitReply(429, "", `{"error":{"message":"今日额度已用完"}}`), false},
		{"insufficient_quota, no word of money", limitReply(429, "", `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota"}}`), false},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			up := &limitedModels{refuse: x.refuse}
			srv := httptest.NewServer(up)
			t.Cleanup(srv.Close)
			for _, p := range []provider.Provider{
				{ID: "mine", Name: "Mine", Chat: srv.URL + "/v1", Models: []string{"a", "b", "c"}, Key: "k-one"},
				{ID: "other", Name: "Other", Chat: srv.URL + "/v1", Models: []string{"spare"}, Key: "k-two"},
			} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			if err := provider.SaveGroup(provider.Group{Name: "Chain", Routing: provider.Ordered,
				Members: []string{"mine/a", "mine/b", "mine/c", "other/spare"}}); err != nil {
				t.Fatal(err)
			}
			saved, err := provider.Find("mine")
			if err != nil {
				t.Fatal(err)
			}
			key := saved.RestKey(saved.KeyList()[0])
			h := New().Handler()
			ask := func(when string, want ...string) {
				t.Helper()
				rec := askGroup(h, "", "/v1/chat/completions", `{"model":"group/chain","messages":[{"role":"user","content":"hi"}]}`)
				if got := up.asked(); rec.Code != 200 || !slices.Equal(got, want) {
					t.Fatalf("%s: %d, asked %v; want 200, %v (rests %v)\n%s", when, rec.Code, got, want, rests(), rec.Body)
				}
			}

			up.limit("a")
			ask("a limited", "a", "b")
			if r, ok := RestOf(key); ok {
				t.Fatalf("the key rests for one model's limit: %+v", r)
			}
			if r, ok := RestOf(key + "/a"); !ok || r.Model != "a" {
				t.Fatalf("a doesn't rest: %+v", r)
			}
			// what the Providers page's row and the CLI name the model by
			if l := RestsUnder(key + "/"); len(l) != 1 || l[0].Model != "a" {
				t.Fatalf("the key's row has %+v, want a's rest", l)
			}
			ask("a resting", "b")

			up.limit("a", "b", "c")
			if x.timed {
				ask("b limited too", "b", "spare")
			} else {
				// c is asked in the same request, as any member of a key
				// rested for no time its vendor named is
				ask("b limited too", "b", "c", "spare")
			}
			if r, ok := RestOf(key); !ok || r.Model != "" {
				t.Fatalf("two models refused and the key doesn't rest: %+v, %v", r, ok)
			}
			ask("the key resting", "spare")

			up.limit()
			endRests()
			ask("renewed", "a")
			up.limit("a")
			ask("a limited again", "a", "b")
			if r, ok := RestOf(key); ok {
				t.Fatalf("a limit of before rests the key: %+v", r)
			}
		})
	}
}

// The same asked by name, with no group: the model resting is answered
// here, the key's others upstream; the key once two were refused; and
// "Try now" on the key asks it again.
func TestOneModelsLimitByName(t *testing.T) {
	fresh(t)
	up := &limitedModels{refuse: limitReply(429, "Retry-After: 300", limitUnsaid)}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "mine", Name: "Mine", Chat: srv.URL + "/v1", Models: []string{"a", "b", "c"}, Key: "k-one"}); err != nil {
		t.Fatal(err)
	}
	saved, err := provider.Find("mine")
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	h := s.Handler()
	ask := func(model string, code int, want ...string) {
		t.Helper()
		rec := askGroup(h, "", "/v1/chat/completions", `{"model":"mine/`+model+`","messages":[{"role":"user","content":"hi"}]}`)
		if got := up.asked(); rec.Code != code || !slices.Equal(got, want) {
			t.Fatalf("%s: %d, asked %v; want %d, %v (rests %v)", model, rec.Code, got, code, want, rests())
		}
	}
	up.limit("a", "b")
	ask("a", 429, "a")
	ask("a", 429)
	ask("c", 200, "c")
	ask("b", 429, "b")
	ask("c", 429)
	if !s.Unrest(saved.RestKey(saved.KeyList()[0])) {
		t.Fatal("the key had no rest to lift")
	}
	ask("c", 200, "c")
}

// What a limit rests, by who refused and in what words.
func TestWhatALimitRests(t *testing.T) {
	said := func(s string) string { return fmt.Sprintf(`{"error":{"message":%q}}`, s) }
	mine := provider.Provider{ID: "mine", Key: "k", Chat: "https://relay.example/v1"}
	acct := func(agent string) provider.Provider {
		return provider.Provider{ID: agent, Account: &provider.Account{Agent: agent, User: "a@example.com"}}
	}
	for _, x := range []struct {
		name   string
		p      provider.Provider
		status int
		body   string
		alone  bool
	}{
		{"custom, nothing said", mine, 429, limitUnsaid, true},
		{"custom, quota words", mine, 429, said("今日额度已用完"), true},
		{"a relay's preset", provider.Provider{ID: "siliconflow", Preset: "siliconflow", Key: "k", Chat: "https://api.siliconflow.cn/v1"}, 429, limitUnsaid, true},
		{"the relay's upstream account", mine, 429, said("上游账号额度已用完"), true},
		{"insufficient_quota, no word of money", mine, 429, `{"error":{"message":"quota exhausted","type":"insufficient_quota"}}`, true},

		{"out of money", mine, 402, said("Payment required"), false},
		{"out of money, as a 429", mine, 429, said("余额不足,请充值"), false},
		{"insufficient_quota, of money", mine, 429, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota"}}`, false},
		{"insufficient_quota, as a 402", mine, 402, `{"error":{"message":"quota exhausted","type":"insufficient_quota"}}`, false},
		{"new-api's user", mine, 403, `{"error":{"message":"用户额度不足, 剩余额度: ＄0.00","code":"insufficient_user_quota"}}`, false},
		{"new-api's token", mine, 429, said("该令牌额度已用尽"), false},
		{"sub2api's key", mine, 429, said("api key 7天限额已用完"), false},
		{"LiteLLM's key", mine, 429, said("Budget has been exceeded! Current cost: 10.1, Max budget: 10.0"), false},
		{"a key refused", mine, 401, said("Invalid API key"), false},
		{"an account suspended", mine, 403, said("Your account has been suspended"), false},
		{"a vendor's own API", provider.Provider{ID: "deepseek", Preset: "deepseek", Key: "k", Chat: "https://api.deepseek.com"}, 429, limitUnsaid, false},
		{"a vendor's own API, given as custom", provider.Provider{ID: "mine", Key: "k", Chat: "https://api.deepseek.com/v1"}, 429, limitUnsaid, false},
		{"ChatGPT", acct("codex"), 429, limitUnsaid, false},
		{"a plugin's account", acct("plugin"), 429, limitUnsaid, false},
	} {
		fresh(t)
		c := candidate{p: x.p, model: "a", rest: x.p.ID}
		r := (&Server{}).restAfter(&c, x.status, http.Header{}, []byte(x.body))
		want, model := c.restKey(), ""
		if x.alone {
			want, model = c.restID(), "a"
		}
		if r.Key != want || r.Model != model || r.unsaid != x.alone {
			t.Errorf("%s: rests %q (model %q, unsaid %v, %s), want %q", x.name, r.Key, r.Model, r.unsaid, r.Why, want)
		}
	}
}

// Which refusals add up to the key's limit: another model's of the same
// key, still resting, that didn't say it was the model's alone.
func TestSecondModelLimitedRestsTheKey(t *testing.T) {
	s := &Server{}
	mine := provider.Provider{ID: "mine", Key: "k", Chat: "https://relay.example/v1"}
	a := candidate{p: mine, model: "a", rest: "mine#1"}
	b := candidate{p: mine, model: "b", rest: "mine#1"}
	b2 := candidate{p: mine, model: "b", rest: "mine#2"}
	refused := func(c candidate, body string) Rest { return s.restAfter(&c, 429, http.Header{}, []byte(body)) }
	quota := `{"error":{"message":"You exceeded your current quota"}}`
	thisOne := `{"error":{"message":"Your account has exceeded the rate limit for this model"}}`

	fresh(t)
	// asked again as its rest ends, a model climbs its own ladder
	for i := 1; i <= 3; i++ {
		if r := refused(a, limitUnsaid); r.Key != "mine#1/a" || r.Failures != i {
			t.Fatalf("429 #%d of a: %+v", i, r)
		}
		endRests()
	}
	if r := refused(b, limitUnsaid); r.Key != "mine#1/b" || r.Failures != 1 {
		t.Fatalf("a's rest over, b's 429 rests %+v, want b alone", r)
	}
	if r := refused(a, quota); r.Key != "mine#1" || r.Model != "" {
		t.Fatalf("a refused while b rests: %+v, want the key", r)
	}
	// the last one left is asked while the key rests: still the key's
	if r := refused(candidate{p: mine, model: "c", rest: "mine#1"}, limitUnsaid); r.Key != "mine#1" {
		t.Fatalf("refused as the key rests: %+v, want the key", r)
	}

	fresh(t)
	refused(a, limitUnsaid)
	if r := refused(b2, limitUnsaid); r.Key != "mine#2/b" {
		t.Fatalf("another key's model refused: %+v, want it alone", r)
	}

	fresh(t)
	if r := refused(a, thisOne); r.Key != "mine#1/a" || r.unsaid {
		t.Fatalf("a refusal of this model: %+v, want the model, said", r)
	}
	if r := refused(b, limitUnsaid); r.Key != "mine#1/b" {
		t.Fatalf("b refused beside a model refused by its own limit: %+v, want b alone", r)
	}

	// a model the vendor named isn't evidence either
	fresh(t)
	refused(a, `{"error":{"message":"Rate limit reached for model a"}}`)
	if r := refused(b, limitUnsaid); r.Key != "mine#1/b" {
		t.Fatalf("b refused beside a model named: %+v, want b alone", r)
	}
}

// A model rested on the credit ladder rests on after magpie starts again
// (rests.json), and still counts: another model refused so too rests the key.
func TestUnsaidLimitOutlivesRestart(t *testing.T) {
	fresh(t)
	p := provider.Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"a", "b"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	quota := []byte(`{"error":{"message":"quota exhausted","type":"insufficient_quota"}}`)
	a, b := candidate{p: p, model: "a", rest: "mine"}, candidate{p: p, model: "b", rest: "mine"}
	(&Server{}).restAfter(&a, 429, http.Header{}, quota)
	restartRests()
	if r, ok := restOf("mine/a"); !ok || r.Failures != 1 {
		t.Fatalf("after a restart a rests %v: %+v", ok, r)
	}
	if r := (&Server{}).restAfter(&b, 429, http.Header{}, quota); r.Key != "mine" {
		t.Fatalf("b refused after a restart: %+v, want the key", r)
	}

	// asked again as its rest ends and refused so again, a climbs the
	// ladder by the id it rests under
	fresh(t)
	for i := 1; i <= 2; i++ {
		if r := (&Server{}).restAfter(&a, 429, http.Header{}, quota); r.Key != "mine/a" || r.Failures != i {
			t.Fatalf("refusal #%d of a: %+v", i, r)
		}
		endRests()
	}
}

// A key whose own window is read full rests whole from the first refusal,
// in whatever words; with room left in it, the model refused alone.
func TestLimitWithAWindowReadFull(t *testing.T) {
	for used, want := range map[float64]string{100: "mine", 50: "mine/a"} {
		fresh(t)
		keyWindows(t, map[string]provider.Allowance{"k": week(used, time.Now().Add(time.Hour))})
		c := candidate{p: provider.Provider{ID: "mine", Key: "k", Chat: "https://relay.example/v1"}, model: "a", rest: "mine"}
		if r := (&Server{}).restAfter(&c, 429, http.Header{}, []byte(limitUnsaid)); r.Key != want {
			t.Errorf("a window %v%% used: rests %q, want %q", used, r.Key, want)
		}
	}
}

// The order that sends the rate limited back sinks the model alone too,
// also with rate limits set to rest nobody.
func TestUnsaidLimitSinksTheModel(t *testing.T) {
	for _, off := range []bool{false, true} {
		fresh(t)
		unsinkAll("mine")
		t.Cleanup(func() { unsinkAll("mine") })
		p := provider.Provider{ID: "mine", Key: "k", Chat: "https://relay.example/v1", RateRestOff: off}
		a, b := candidate{p: p, model: "a", rest: "mine"}, candidate{p: p, model: "b", rest: "mine"}
		(&Server{}).restAfter(&a, 429, http.Header{}, []byte(limitUnsaid))
		if _, ok := sunkAt(&a); !ok {
			t.Errorf("resting only when spent %v: a, limited, keeps its place", off)
		}
		if _, ok := sunkAt(&b); ok {
			t.Errorf("resting only when spent %v: b, never refused, sank with a", off)
		}
	}
}

// Whose limit a refusal's words say it is.
func TestLimitWords(t *testing.T) {
	c := candidate{p: provider.Provider{ID: "mine", Key: "k", Chat: "https://relay.example/v1"}, model: "a", rest: "mine"}
	for want, l := range map[restScope][]string{
		scopeKey: {
			"用户额度不足, 剩余额度: ＄0.00", "该令牌额度已用尽", "令牌剩余额度不足", "预扣费额度失败, 用户剩余额度: ＄0.01",
			"token quota is not enough, token remain quota: 1", "user quota is not enough",
			"您已达到请求数限制：60分钟内最多请求300次", "您已达到总请求数限制：60分钟内最多请求300次",
			"您的套餐额度已用完", "您的账号额度已用完",
			"api key 7天限额已用完", "API key 额度已用完", "API密钥的5小时限额已用完",
			"Concurrency limit exceeded for user, please retry later",
			"Quota exceeded for this API key. Resets in 1h.", "Budget exceeded for this key",
			"Rate limit exceeded for api_key: 88dc28d0. Limit type: requests",
			"rate limited for this API key", "API rate limit exceeded for user ID 1",
			"Your team has reached its usage limit", "Your API key has exceeded its daily quota",
			"This request would exceed your account's rate limit. Please try again later.",
			"This request would exceed the rate limit for your organization (abc) of 30,000 input tokens per minute.",
		},
		scopeModel: {
			"该模型当前请求过多", "当前模型的额度已用完", "Your account has exceeded the flex TPM limit for this model",
			"This model's rate limit has been reached", "Requests per minute per model exceeded",
			"You have exhausted your capacity on this model.",
		},
		scopeUnsaid: {
			"", "Too many requests", "rate limit exceeded", "当前分组上游负载已饱和，请稍后再试", "请求过于频繁",
			"You exceeded your current quota, please check your plan and billing details.",
			"Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1h18m40s.",
			"Need higher limits? Upgrade your plan to raise the limit",
			"Concurrency limit exceeded for account, please retry later",
			"上游账号额度已用完", "上游令牌额度已用尽", "upstream error: your account has reached its usage limit",
			"You've hit your 5-hour limit", "已达到 5 小时使用上限",
		},
	} {
		for _, said := range l {
			fresh(t)
			body, _ := json.Marshal(map[string]any{"error": map[string]any{"message": said}})
			if got := unsaidLimit(&c, failRate, 429, http.Header{}, body, time.Now()); got != want {
				t.Errorf("%q: scope %d, want %d", said, got, want)
			}
		}
	}
}
