package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestXiaomiBalance(t *testing.T) {
	isolate(t)
	const key = "xiaomi" + "-test"
	const reply = `{
	  "object": "balance",
	  "is_available": true,
	  "balance_infos": [{
	    "currency": "CNY",
	    "cash_balance": "100.50",
	    "gift_balance": "20.00",
	    "frozen_balance": "0.00",
	    "credit_limit": "500.00",
	    "credit_available": "380.00",
	    "total_available": "500.50"
	  }]
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("X-Host") != "api.xiaomimimo.com" || r.URL.Path != "/v1/platform/balance" {
			t.Errorf("asked %s %s%s", r.Method, r.Header.Get("X-Host"), r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("Authorization: %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(reply))
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	p := Provider{ID: "xiaomi", Name: "Xiaomi MiMo", Chat: "https://api.xiaomimimo.com/v1", Key: key}
	amount, ok, err := Balance(context.Background(), p)
	if err != nil || !ok || amount != "¥500.50" {
		t.Fatalf("balance: %q ok=%v err=%v", amount, ok, err)
	}
}

func TestXiaomiTokenPlan(t *testing.T) {
	isolate(t)
	const key = "xiaomi" + "-test"
	const reply = `{
	  "object": "token_plan",
	  "plan_code": "pro",
	  "period": {
	    "start_at": "2026-09-21 23:59:59",
	    "end_at": "2027-09-21 23:59:59"
	  },
	  "quota": {
	    "total_credits": 10000000,
	    "used_credits": 1500000,
	    "remaining_credits": 8500000
	  },
	  "auto_renew": false,
	  "claw_enabled": false
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/platform/token_plan" {
			t.Errorf("asked %s %s%s", r.Method, r.Header.Get("X-Host"), r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("Authorization: %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(reply))
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	start := time.Date(2026, 9, 21, 23, 59, 59, 0, time.UTC)
	end := time.Date(2027, 9, 21, 23, 59, 59, 0, time.UTC)
	for _, host := range []string{"token-plan-cn.xiaomimimo.com", "token-plan-sgp.xiaomimimo.com", "token-plan-ams.xiaomimimo.com"} {
		p := Provider{ID: "xiaomi", Name: "Xiaomi MiMo", Chat: "https://" + host + "/v1", Key: key}
		src, ok := planQuotaSourceOf(p)
		wantURL := "https://" + host + "/v1/platform/token_plan"
		if !ok || src.url != wantURL || !src.bearer || !src.sure {
			t.Fatalf("%s plan source: %+v", host, src)
		}
		plan, windows, err := planWindows(context.Background(), src, p.Key)
		if err != nil || plan != "pro" || len(windows) != 1 {
			t.Fatalf("%s plan: %q %+v %v", host, plan, windows, err)
		}
		w := windows[0]
		if w.Name != "Credits" || w.Used != 15 || w.Amount != 1500000 || w.Limit != 10000000 ||
			w.Unit != "credits" || w.ResetsAt == nil || !w.ResetsAt.Equal(end) || w.Span != end.Sub(start) {
			t.Errorf("%s window: %+v", host, w)
		}
	}

	if src, ok := planQuotaSourceOf(Provider{Chat: "https://api.xiaomimimo.com/v1"}); ok {
		t.Errorf("pay as you go asked for a token plan: %+v", src)
	}
}

// A reply either reader can't read is unknown, never a balance of zero or
// a plan with nothing used: an error, so the card says so.
func TestXiaomiUnreadReplyIsUnknown(t *testing.T) {
	for _, b := range []string{``, `{`, `{}`, `{"balance_infos":[]}`, `{"balance_infos":[{"currency":"CNY","total_available":null}]}`, `{"balance_infos":[{"currency":"CNY","total_available":"n/a"}]}`} {
		if got, err := readXiaomiBalance([]byte(b)); err == nil {
			t.Errorf("balance of %q read as %q", b, got)
		}
	}
	for _, b := range []string{``, `{`, `{}`, `{"quota":{"used_credits":5}}`, `{"quota":{"total_credits":0,"used_credits":0}}`, `{"quota":{"total_credits":"10","used_credits":null}}`} {
		if _, ws, err := readXiaomiTokenPlan([]byte(b)); err == nil {
			t.Errorf("token plan of %q read as %+v", b, ws)
		}
	}
}
