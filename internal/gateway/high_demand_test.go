package gateway

import (
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The AutoClaw plugin's 403 for a refusal whose sign-in holds on the
// wallets route, word for word as 煮酒's Routing page showed it (Discord,
// 12-07: ZCode through magpie to AutoClaw (Zhipu), GLM-5.3-Flash at high
// effort, three accounts with 4,618 credits between them): AutoClaw's own
// words in quotes, then the plugin's of how it checked the sign-in, then
// the request's shape.
const (
	autoclawHighDemandSaid = `AutoClaw: the chat gateway answered 403 "We're experiencing high demand right now. Please try again shortly, or upgrade to a monthly subscription for priority access.", while the credits route takes the same sign-in, so the account is not signed out. Sent: system 5996 chars, 396 messages, 61 tools, 3 images, 1300043 bytes, sha256 61bd29c36e90.`
	autoclawHighDemand     = `{"error":{"message":"AutoClaw: the chat gateway answered 403 \"We're experiencing high demand right now. Please try again shortly, or upgrade to a monthly subscription for priority access.\", while the credits route takes the same sign-in, so the account is not signed out. Sent: system 5996 chars, 396 messages, 61 tools, 3 images, 1300043 bytes, sha256 61bd29c36e90.","type":"permission_error","code":null}}`
	// the same 403 with no words of AutoClaw's own: only the plugin's
	// "credits route" says anything of money
	autoclawKeptBare = `{"error":{"message":"AutoClaw: the chat gateway answered 403 with no message, while the credits route takes the same sign-in, so the account is not signed out.","type":"permission_error","code":null}}`
	// the same 403 kept, with AutoClaw saying the balance is spent
	autoclawKeptBroke = `{"error":{"message":"AutoClaw: the chat gateway answered 403 \"余额不足，请充值\", while the credits route takes the same sign-in, so the account is not signed out.","type":"permission_error","code":null}}`
)

// A vendor too busy for the request, saying so in any words, is its
// moment, not the account out of credit: 煮酒's three AutoClaw accounts
// each answered "We're experiencing high demand right now. Please try
// again shortly, or upgrade to a monthly subscription for priority
// access.", and each was read as 403 · 余额不足 and set aside half an hour
// "until someone tops it up", so the model call broke off with 4,618
// credits left. The plugin's "while the credits route takes the same
// sign-in" (how it checked the sign-in, not what AutoClaw said) was read
// as money.
func TestHighDemandIsNotOutOfCredit(t *testing.T) {
	for _, x := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"autoclaw 403", 403, autoclawHighDemand, failOther},
		{"autoclaw 403, as the trace has it", 403, "AutoClaw (Zhipu): " + autoclawHighDemandSaid, failOther},
		// the same words from any vendor, under any status a refusal comes
		// with: a 429 read its "monthly subscription" as a month's plan
		// used up
		{"429 high demand", 429, `{"error":{"message":"We're experiencing high demand right now. Please try again shortly, or upgrade to a monthly subscription for priority access."}}`, failRate},
		{"503 high demand", 503, `{"error":{"message":"We are experiencing high demand. Please try again shortly."}}`, failOther},
		{"403 at capacity, credits named", 403, `{"error":{"message":"The model is at capacity right now. Buy credits for priority access, or try again shortly."}}`, failOther},
		{"429 server busy, recharge named", 429, `{"error":{"message":"服务器繁忙，请稍后重试；充值会员可优先使用"}}`, failRate},
		// a kept 403 that says nothing of AutoClaw's own is a plain 403,
		// not the plugin's "credits route"
		{"autoclaw kept, no words", 403, autoclawKeptBare, failOther},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got := failure(x.status, []byte(x.body)); got != x.want {
				t.Fatalf("read as %s, want %s", got, x.want)
			}
		})
	}
}

// What is spent still reads as spent, with or without busy words beside
// it, and with the plugin's gloss after AutoClaw's own.
func TestOutOfCreditStillOutOfCredit(t *testing.T) {
	for _, x := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"autoclaw kept, balance spent", 403, autoclawKeptBroke, failCredit},
		{"zhipu 1113", 429, `{"error":{"code":"1113","message":"余额不足或无可用资源包,请充值。"}}`, failCredit},
		{"openai insufficient_quota", 429, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}}`, failCredit},
		{"workbuddy credits exhausted", 429, wbExhausted, failCredit},
		{"402", 402, `{"error":{"message":"Insufficient credits. We're experiencing high demand; add credits to continue."}}`, failCredit},
		{"busy and broke", 403, `{"error":{"message":"Insufficient balance. We're experiencing high demand right now."}}`, failCredit},
		// AutoClaw's spent free quota, as the plugin passes it on
		{"autoclaw quota", 429, `{"error":{"message":"AutoClaw: GLM-5.3 免费额度已用完,请明日再试","type":"rate_limit_error","code":810000}}`, failQuota},
		// Antigravity's "capacity" is its quota
		{"antigravity capacity", 429, `{"error":{"message":"You have exhausted your capacity on this model. Your quota will reset after 3h19m30s."}}`, failQuota},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got := failure(x.status, []byte(x.body)); got != x.want {
				t.Fatalf("read as %s, want %s", got, x.want)
			}
		})
	}
}

// Each place that reads the refusal says the same: an error in a stream
// stands for the vendor overloaded, not a 402; the Routing page words a
// told failure as overloaded; it is no plain 403 to be taken for the
// request's; and the account rests its model a moment, counting nothing,
// not half an hour as out of credit.
func TestHighDemandRestsAMoment(t *testing.T) {
	if got := streamStatus(autoclawHighDemandSaid); got == http.StatusPaymentRequired || got != 529 {
		t.Fatalf("in a stream it stands for %d, want 529", got)
	}
	if got := carriedStatus(200, []byte(autoclawHighDemand)); got != 529 {
		t.Fatalf("carried under a 200 it is %d, want 529", got)
	}
	if got := toldFail(&Try{Status: 403, Error: "AutoClaw (Zhipu): " + autoclawHighDemandSaid}); got != failOverloaded {
		t.Fatalf("told as %s, want %s", got, failOverloaded)
	}
	if !vendorOverloaded(403, []byte(autoclawHighDemand)) {
		t.Fatal("not read as the vendor busy")
	}
	if !busy(403, []byte(autoclawHighDemand)) {
		t.Fatal("not asked again in a patience's rounds")
	}
	if busy(403, []byte(autoclawKeptBare)) || vendorOverloaded(403, []byte(autoclawKeptBare)) {
		t.Fatal("a plain 403 read as the vendor busy")
	}

	fresh(t)
	s := New()
	c := candidate{p: provider.Provider{ID: "autoclaw", Account: &provider.Account{Agent: "plugin:autoclaw", User: "a@example.com"}}, model: "GLM-5.3-Flash", rest: "autoclaw@a@example.com"}
	if plainForbidden(&c, 403, []byte(autoclawHighDemand)) {
		t.Fatal("read as a plain 403, the request's when two accounts say it")
	}
	for i := range 4 {
		restingUntil.Lock()
		for k := range restingUntil.m {
			restingUntil.m[k] = time.Now().Add(-time.Second)
		}
		restingUntil.Unlock()
		r := s.restAfter(&c, 403, http.Header{}, []byte(autoclawHighDemand))
		if r.Why == failCredit || r.Why != failOther || r.By != "overloaded" || r.Failures != i+1 || r.Key != c.restID() || time.Until(r.Until) > time.Duration(float64(overloadRest()<<i)*1.2) {
			t.Fatalf("refusal %d: rests %s as %s by %s for %v, %d failures", i+1, r.Key, r.Why, r.By, time.Until(r.Until).Round(time.Second), r.Failures)
		}
		if got := restFail(r, 403, []byte(autoclawHighDemand)); got != failOverloaded {
			t.Fatalf("its row says %s, want %s", got, failOverloaded)
		}
	}
}
