package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The keyed preset's balance is read through Balance, the same path as the
// editor and CLI, with credits that omit the plan as the vendor's do.
func TestCommandCodeKeyBalanceKeepsUnits(t *testing.T) {
	for _, tc := range []struct {
		name, plan, inline, credits, want string
		subs                              int32
		down, custom, refused, wantErr    bool
	}{
		{name: "GOAT", plan: "individual-goat-monthly", want: "$5.00", subs: 1},
		{name: "Go", plan: "individual-go-monthly", want: "$5.00", subs: 1},
		{name: "Pro", plan: "individual-pro-v1", want: "$5.00", subs: 1},
		{name: "Max", plan: "individual-max-monthly", want: "$46.20", subs: 1},
		{name: "Ultra", plan: "individual-ultra-monthly", want: "$46.20", subs: 1},
		// a plan never read leaves the month's unit unknown: no balance, so
		// the card keeps its last good one rather than the dollars alone
		{name: "unread", down: true, subs: 1, wantErr: true},
		{name: "unlisted plan", plan: "individual-future-monthly", want: "$5.00", subs: 1},
		{name: "no plan", want: "$5.00", subs: 1},
		{name: "embedded plan", inline: "individual-goat-monthly", want: "$5.00"},
		{name: "dollars only", credits: `"purchasedCredits":5,"freeCredits":2`, want: "$7.00"},
		{name: "zero credits", credits: `"monthlyCredits":0,"purchasedCredits":0,"freeCredits":0`, want: "$0.00"},
		{name: "zero month only dollar plan", inline: "individual-max-monthly", credits: `"monthlyCredits":0`, want: "$0.00"},
		{name: "zero month only unknown plan", credits: `"monthlyCredits":0`, want: "$0.00"},
		{name: "units month only", plan: "individual-goat-monthly", credits: `"monthlyCredits":41.2`, subs: 1, wantErr: true},
		{name: "dollar month only", plan: "individual-max-monthly", credits: `"monthlyCredits":41.2`, want: "$41.20", subs: 1},
		{name: "missing credits", credits: `"other":1`, wantErr: true},
		{name: "custom balance", custom: true, want: "$13.00"},
		{name: "refused credits", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := "cmd-balance-4774-" + tc.name
			cmdKeyPlans.Lock()
			delete(cmdKeyPlans.m, key)
			cmdKeyPlans.Unlock()
			t.Cleanup(func() {
				cmdKeyPlans.Lock()
				delete(cmdKeyPlans.m, key)
				cmdKeyPlans.Unlock()
			})
			var subscriptions atomic.Int32
			old := http.DefaultClient.Transport
			http.DefaultClient.Transport = cmdBalanceTransport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer "+key {
					t.Errorf("unexpected key: %q", r.Header.Get("Authorization"))
				}
				status, body := http.StatusOK, ""
				switch r.URL.Host + r.URL.Path {
				case "api.commandcode.ai/alpha/billing/credits":
					credits := tc.credits
					if credits == "" {
						credits = `"monthlyCredits":41.2,"purchasedCredits":5,"freeCredits":0`
					}
					if tc.inline != "" {
						credits += `,"planId":"` + tc.inline + `"`
					}
					body = `{"credits":{` + credits + `}}`
					if tc.refused {
						status, body = http.StatusForbidden, `{"error":"fixture refused this key"}`
					}
				case "api.commandcode.ai/alpha/billing/subscriptions":
					subscriptions.Add(1)
					body = `{"success":true,"data":null}`
					if tc.plan != "" {
						body = fmt.Sprintf(`{"success":true,"data":{"planId":%q,"status":"active"}}`, tc.plan)
					}
					if tc.down {
						status, body = http.StatusServiceUnavailable, `{"error":"fixture unavailable"}`
					}
				case "balance-unit.invalid/amount":
					body = `{"balance":13}`
				default:
					t.Errorf("unexpected balance request: %s", r.URL)
					status = http.StatusNotFound
				}
				return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})
			t.Cleanup(func() { http.DefaultClient.Transport = old })
			p := Provider{ID: "commandcode", Key: key, Chat: "https://api.commandcode.ai/provider/v1"}
			if tc.custom {
				p.BalanceURL, p.BalancePath = "https://balance-unit.invalid/amount", "$balance"
			}
			amount, ok, err := Balance(context.Background(), p)
			if tc.refused || tc.wantErr {
				if !ok || err == nil || amount != "" {
					t.Errorf("refused credits became a balance: %q %v %v", amount, ok, err)
				}
			} else if !ok || err != nil || amount != tc.want {
				t.Errorf("balance combined different units: %q %v %v, want %q", amount, ok, err, tc.want)
			}
			if got := subscriptions.Load(); got != tc.subs {
				t.Errorf("subscription reads %d, want %d", got, tc.subs)
			}
		})
	}
}

func TestCommandCodeKeyBalanceSharesPlanCache(t *testing.T) {
	const key = "cmd-balance-cache-4774"
	cmdKeyPlans.Lock()
	cmdKeyPlans.m[key] = cmdSeen{plan: "individual-goat-monthly", at: time.Now()}
	cmdKeyPlans.Unlock()
	defer func() {
		cmdKeyPlans.Lock()
		delete(cmdKeyPlans.m, key)
		cmdKeyPlans.Unlock()
	}()
	var subscriptions atomic.Int32
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = cmdBalanceTransport(func(r *http.Request) (*http.Response, error) {
		status, body := http.StatusOK, `{"credits":{"monthlyCredits":41.2,"purchasedCredits":5,"freeCredits":0}}`
		if r.URL.Host != "api.commandcode.ai" {
			t.Errorf("unexpected host: %s", r.URL)
		}
		switch r.URL.Path {
		case "/alpha/billing/subscriptions":
			subscriptions.Add(1)
			status, body = http.StatusServiceUnavailable, `{"error":"fixture unavailable"}`
		case "/alpha/billing/credits":
		default:
			t.Errorf("unexpected path: %s", r.URL)
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	p := Provider{ID: "commandcode", Key: key, Chat: "https://api.commandcode.ai/provider/v1"}
	for _, stale := range []bool{false, true} {
		if stale {
			cmdKeyPlans.Lock()
			seen := cmdKeyPlans.m[key]
			seen.at = time.Now().Add(-11 * time.Minute)
			cmdKeyPlans.m[key] = seen
			cmdKeyPlans.Unlock()
		}
		if amount, ok, err := Balance(context.Background(), p); !ok || err != nil || amount != "$5.00" {
			t.Errorf("cached units lost, stale=%v: %q %v %v", stale, amount, ok, err)
		}
	}
	if got := subscriptions.Load(); got != 1 {
		t.Errorf("subscription reads %d, want one refresh after the cached period", got)
	}
}

type cmdBalanceTransport func(*http.Request) (*http.Response, error)

func (f cmdBalanceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
