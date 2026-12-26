package gateway

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const kimiConcurrent403 = `{"error":{"type":"access_terminated_error","message":"You've reached your concurrent request limit. Please wait for your ongoing requests to finish and try again."}}`

// Kimi Code's 403 access_terminated_error for too many requests in flight
// says "You've reached your concurrent request limit…". It is a transient
// concurrency cap (failRate), not a spent usage window (failQuota), so it
// rests on rateRest instead of quotaRest (15 minutes), retries in place
// when it is the last candidate, and fails over cleanly in a group.
func TestConcurrentLimitIsRateNotQuota(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantFail string
		wantPass bool
		wantBusy bool
	}{
		{
			name:     "kimi 403 json",
			status:   http.StatusForbidden,
			body:     kimiConcurrent403,
			wantFail: failRate,
			wantPass: true,
			wantBusy: true,
		},
		{
			name:     "kimi 403 wrapped label",
			status:   http.StatusForbidden,
			body:     "Kimi Code: You've reached your concurrent request limit. Please wait for your ongoing requests to finish and try again.",
			wantFail: failRate,
			wantPass: true,
			wantBusy: true,
		},
		{
			name:     "429 concurrency limit",
			status:   http.StatusTooManyRequests,
			body:     `{"error":{"message":"You've reached your concurrency limit. Please try again later."}}`,
			wantFail: failRate,
			wantPass: true,
			wantBusy: true,
		},
		{
			name:     "429 chinese concurrency limit",
			status:   http.StatusTooManyRequests,
			body:     `{"error":{"message":"并发数过高，请稍后重试"}}`,
			wantFail: failRate,
			wantPass: true,
			wantBusy: true,
		},
		{
			name:     "403 plan rate limit stays quota",
			status:   http.StatusForbidden,
			body:     `{"error":{"message":"rate limit exceeded for plan"}}`,
			wantFail: failQuota,
			wantPass: false,
			wantBusy: false,
		},
		{
			name:     "403 5-hour usage limit stays quota",
			status:   http.StatusForbidden,
			body:     `{"error":{"message":"You've reached your 5-hour usage limit."}}`,
			wantFail: failQuota,
			wantPass: false,
			wantBusy: false,
		},
		{
			name:     "403 credit message beside concurrency stays credit",
			status:   http.StatusForbidden,
			body:     `{"error":{"message":"You've reached your concurrent request limit due to insufficient balance."}}`,
			wantFail: failCredit,
			wantPass: false,
			wantBusy: false,
		},
		{
			// Kimi Code's own allowance spent is no concurrency cap: it
			// stays as it was read before (its "billing" reads as credit)
			name:     "kimi billing cycle 403 stays credit",
			status:   http.StatusForbidden,
			body:     `{"error":{"code":null,"message":"You've reached your usage limit for this billing cycle.","param":null,"type":"rate_limit_error"}}`,
			wantFail: failCredit,
			wantPass: false,
			wantBusy: false,
		},
		{
			name:     "concurrency cap beside a daily window stays quota",
			status:   http.StatusForbidden,
			body:     `{"error":{"message":"You've reached your concurrent request limit and your daily limit. It resets tomorrow."}}`,
			wantFail: failQuota,
			wantPass: false,
			wantBusy: false,
		},
		{
			name:     "plain 403 stays other",
			status:   http.StatusForbidden,
			body:     `{"error":{"message":"Forbidden"}}`,
			wantFail: failOther,
			wantPass: false,
			wantBusy: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := []byte(tc.body)
			if got := failure(tc.status, b); got != tc.wantFail {
				t.Errorf("failure(%d) = %q, want %q", tc.status, got, tc.wantFail)
			}
			if _, ok := passing(tc.status, http.Header{}, b, 0); ok != tc.wantPass {
				t.Errorf("passing(%d) = %v, want %v", tc.status, ok, tc.wantPass)
			}
			if got := busy(tc.status, b); got != tc.wantBusy {
				t.Errorf("busy(%d) = %v, want %v", tc.status, got, tc.wantBusy)
			}
		})
	}
}

func TestConcurrentLimit403RestsAsRateNotQuota(t *testing.T) {
	forgetRouting()
	s := &Server{}
	c := candidate{
		p:     provider.Provider{ID: "kimi-a", Name: "Kimi Code", Preset: "kimi-code-cn"},
		model: "kimi-k3.1-pro",
		rest:  "kimi-a",
	}
	r := s.restAfter(&c, http.StatusForbidden, http.Header{}, []byte(kimiConcurrent403))
	if r.Why != failRate {
		t.Fatalf("rest Why = %q, want %q (by=%s until=%v)", r.Why, failRate, r.By, time.Until(r.Until))
	}
	if r.By != "cooldown" {
		t.Fatalf("rest By = %q, want cooldown", r.By)
	}
	if left := time.Until(r.Until); left > fallbackCooldown+5*time.Second || left <= 0 {
		t.Fatalf("rest duration = %v, want ~%v (not quotaRest %v)", left, fallbackCooldown, quotaRest)
	}
}

func TestConcurrentLimit403RetriesAndFailsOver(t *testing.T) {
	t.Run("single provider retries in place", func(t *testing.T) {
		fresh(t)
		a := &scripted{replies: []reply{
			{http.StatusForbidden, "application/json", kimiConcurrent403},
			{http.StatusForbidden, "application/json", kimiConcurrent403},
			{http.StatusOK, "", chatOK},
		}}
		scriptedOn(t, "kimi-a", provider.Chat, a)
		s := New()
		code, body := postAs(t, s, "", `{"model":"kimi-a/m","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || !strings.Contains(body, "ok") || a.n != 3 {
			t.Fatalf("single provider: code=%d tries=%d body=%s", code, a.n, body)
		}
		restingUntil.Lock()
		rests := len(restingUntil.m)
		restingUntil.Unlock()
		if rests != 0 {
			t.Fatalf("expected 0 rests after recovery, got %d", rests)
		}
	})

	t.Run("group fails over and rests first account as rate limit", func(t *testing.T) {
		fresh(t)
		a := &scripted{replies: []reply{
			{http.StatusForbidden, "application/json", kimiConcurrent403},
		}}
		b := &scripted{replies: []reply{
			{http.StatusOK, "", chatOK},
		}}
		scriptedOn(t, "kimi-a", provider.Chat, a)
		scriptedOn(t, "kimi-b", provider.Chat, b)
		if err := provider.SaveGroup(provider.Group{
			Name:    "KimiPool",
			Members: []string{"kimi-a/m", "kimi-b/m"},
			Routing: provider.Ordered,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postAs(t, s, "", `{"model":"group/kimipool","messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || !strings.Contains(body, "ok") || a.n != 1 || b.n != 1 {
			t.Fatalf("group failover: code=%d a=%d b=%d body=%s", code, a.n, b.n, body)
		}
		r := lastRoute(s)
		if len(r.Tries) < 2 || r.Tries[0].Fail != failRate || r.Tries[0].Rest == nil || r.Tries[0].Rest.Why != failRate {
			t.Fatalf("unexpected first try: %+v", r.Tries)
		}
	})
}
