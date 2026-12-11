package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// CoreCode's /api/usage/token replies as HuAustin posted them (#9603,
// #9401): an unlimited key, the account's wallet in user_quota's
// total_available and its plan's in subscription_available. The relay's
// dashboard shows the two together as 余额.
const (
	// 11 Dec: $100.00 in the wallet, $41.89 in the plan, $141.89 on the
	// dashboard
	coreCodeDec11 = `{"code":true,"data":{"expires_at":0,"model_limits":{},"model_limits_enabled":false,"name":"Magpie","object":"token_usage","total_available":-2138957,"total_granted":3414798,"total_used":5553755,"unlimited_quota":true,"user_quota":{"subscription_available":20946245,"total_available":50000000,"total_used":5553755}},"message":"ok"}`
	// 7 Dec: the wallet empty, $46.17 in the plan
	coreCodeDec7 = `{"code":true,"data":{"expires_at":0,"model_limits":{},"model_limits_enabled":false,"name":"Magpie","object":"token_usage","total_available":0,"total_granted":3414798,"total_used":3414798,"unlimited_quota":true,"user_quota":{"subscription_available":23085202,"total_available":0,"total_used":3414798}},"message":"ok"}`
)

// coreCodeSnippet is the balance.path CoreCode's own "添加到 Magpie"
// hands out, a "$" before each path inside the sum.
const coreCodeSnippet = "($data.user_quota.total_available + $data.user_quota.subscription_available) / 500000"

// The balance of a key whose relay tells its plan beside the wallet is the
// two together, as the relay's own dashboard says; a relay that tells no
// plan, or one that isn't a number, is read as before.
func TestNewAPISubscriptionCounted(t *testing.T) {
	var reply atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/usage/token" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(reply.Load().(string)))
	}))
	defer srv.Close()
	userQuota := func(fields string) string {
		return `{"code":true,"data":{"object":"token_usage","total_available":-2138957,"unlimited_quota":true,"user_quota":{` + fields + `}},"message":"ok"}`
	}
	for _, c := range []struct{ name, body, want string }{
		{"11 Dec", coreCodeDec11, "$141.89"},
		{"7 Dec, wallet empty", coreCodeDec7, "$46.17"},
		{"no plan told", userQuota(`"total_available":50000000,"total_used":5553755`), "$100.00"},
		{"plan null", userQuota(`"subscription_available":null,"total_available":50000000`), "$100.00"},
		{"plan a string of a number", userQuota(`"subscription_available":"20946245","total_available":50000000`), "$141.89"},
		{"plan a string of no number", userQuota(`"subscription_available":"n/a","total_available":50000000`), "$100.00"},
		{"wallet a string of a number", userQuota(`"subscription_available":20946245,"total_available":"50000000"`), "$141.89"},
		{"plan alone", userQuota(`"subscription_available":20946245`), "$41.89"},
		// a key with a quota of its own is told what is left on it, the
		// account's plan or not
		{"a key's own quota", `{"code":true,"data":{"total_available":1500000,"unlimited_quota":false,"user_quota":{"subscription_available":20946245,"total_available":50000000}}}`, "$3.00"},
	} {
		reply.Store(c.body)
		p := Provider{ID: "relay", Chat: srv.URL + "/v1", Key: "sk-cc", BalanceURL: srv.URL + "/api/usage/token"}
		if got, ok, err := Balance(context.Background(), p); err != nil || !ok || got != c.want {
			t.Errorf("%s: %q %v %v, want %q", c.name, got, ok, err, c.want)
		}
	}
	// a field the user wrote is read as written, the plan left out
	reply.Store(coreCodeDec11)
	p := Provider{ID: "relay", Chat: srv.URL + "/v1", Key: "sk-cc", BalanceURL: srv.URL + "/api/usage/token", BalancePath: "$data.user_quota.total_available / 500000"}
	if got, _, err := Balance(context.Background(), p); err != nil || got != "$100.00" {
		t.Errorf("own field: %q %v, want $100.00", got, err)
	}
	// no account's quota told at all: the key tells no balance, as before
	reply.Store(`{"code":true,"data":{"total_available":-2138957,"unlimited_quota":true}}`)
	p.BalancePath = ""
	if _, _, err := Balance(context.Background(), p); err == nil || !strings.Contains(err.Error(), "Allow querying user quota") {
		t.Errorf("no user_quota: %v", err)
	}
}

// The sum CoreCode's "添加到 Magpie" hands out, a "$" before each path
// inside it, reads as the sum with the dollar sign, as "$data.a / 500000"
// does; it said nothing was at "$data.user_quota.total_available" before.
func TestBalancePathDollarInsideSum(t *testing.T) {
	b := []byte(coreCodeDec11)
	for _, c := range []struct{ path, want string }{
		{"($data.user_quota.total_available + $data.user_quota.subscription_available) / 500000", "$141.89"},
		{newAPIUserSumPath, "$141.89"},
		// what Use put in before the name was the relay's (v0.1.6130 to
		// v0.1.6186), kept in a user's providers.json
		{"$(data.user_quota.total_available + data.user_quota.subscription_available) / 500000", "$141.89"},
		{"$data.user_quota.total_available / 500000", "$100.00"},
		{"Wallet: $data.user_quota.total_available / 500000; Plan: ($data.user_quota.subscription_available) / 500000", "Wallet $100.00 · Plan $41.89"},
		{"data.user_quota.total_available / 500000", "100.00"},
		{"¥($data.user_quota.total_available) / 500000", "¥100.00"},
	} {
		if got, err := readBalancePath(b, c.path); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.path, got, err, c.want)
		}
	}
	if n, sign, _, err := readBalanceNumber(b, "($data.user_quota.total_available + $data.user_quota.subscription_available) / 500000"); err != nil || sign != "$" || n < 141.89 || n > 141.90 {
		t.Errorf("number: %v %q %v", n, sign, err)
	}
}

// A partner relay's key query found by magpie (CoreCode, a partner preset)
// is read as the wallet and the plan together, and the field the editor
// and `magpie provider` name is the one read, so the editor's Use puts in
// what the card shows, not the key's own total_available (-$4.28).
func TestFoundNewAPIQueryNamesTheFieldRead(t *testing.T) {
	probeSandbox(t)
	restore := PartnersForTest([]Partner{{PresetDef: PresetDef{ID: "corecode-test", Kind: KindPartner}}})
	t.Cleanup(restore)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/usage/token" && r.Header.Get("Authorization") == "Bearer sk-cc" {
			w.Write([]byte(coreCodeDec11))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	p := Provider{ID: "corecode", Name: "CoreCode", Preset: "corecode-test", Chat: srv.URL + "/v1", Key: "sk-cc"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if amount, ok, err := Balance(context.Background(), p); err != nil || !ok || amount != "$141.89" {
		t.Fatalf("balance = %q %v %v, want $141.89", amount, ok, err)
	}
	// named as the relay's own snippet writes it, not magpie's
	// "$(data.… + data.…) / 500000", so one copied from the editor or
	// `magpie provider` to another relay reads as its snippet does
	u, found, looked := BalanceFound(p)
	if !looked || u != srv.URL+"/api/usage/token" || found != coreCodeSnippet {
		t.Errorf("found = %q %q %v, want the relay's snippet %q", u, found, looked, coreCodeSnippet)
	}
	if u, field := BalanceQuery(p); u != srv.URL+"/api/usage/token" || field != coreCodeSnippet {
		t.Errorf("query = %q %q, want the relay's snippet %q", u, field, coreCodeSnippet)
	}
	// that field, put in by Use, reads the same
	q := p
	q.BalanceURL, q.BalancePath = u, found
	if amount, _, err := Balance(context.Background(), q); err != nil || amount != "$141.89" {
		t.Errorf("used: %q %v", amount, err)
	}
	cards := KeyBalances(context.Background())
	if len(cards) != 1 || cards[0].Balance != "$141.89" {
		t.Errorf("cards = %+v", cards)
	}
}
