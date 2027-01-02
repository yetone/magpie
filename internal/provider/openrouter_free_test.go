package provider

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	orFreeModel = "deepseek/deepseek-v4:free"
	orPaidModel = "openai/gpt-5.5"
)

// openRouterFreeServer is openrouter.ai with an account of 50 free requests
// a day, used of them made: its keys' /key and /credits, each ask counted.
// down has /key fail, bare has it leave the field out.
type openRouterFreeServer struct {
	used          atomic.Int32
	down, bare    atomic.Bool
	keys, credits atomic.Int32
}

func newOpenRouterFreeServer(t *testing.T, used int32) *openRouterFreeServer {
	t.Helper()
	s := &openRouterFreeServer{}
	s.used.Store(used)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host != "openrouter.ai" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sk-or-v1-"):
			http.NotFound(w, r)
		case r.URL.Path == "/api/v1/credits":
			s.credits.Add(1)
			w.Write([]byte(`{"data":{"total_credits":20,"total_usage":8}}`))
		case r.URL.Path == "/api/v1/key":
			s.keys.Add(1)
			switch {
			case s.down.Load():
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte(`{"error":{"code":500,"message":"Internal Server Error"}}`))
			case s.bare.Load():
				w.Write([]byte(`{"data":{"label":"sk-or-v1-a...","limit":null,"usage":8}}`))
			default:
				n := s.used.Load()
				fmt.Fprintf(w, `{"data":{"label":"sk-or-v1-a...","limit":null,"usage":8,"free_model_daily_requests":{"used":%d,"limit":50,"remaining":%d}}}`, n, 50-n)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	addr, old := srv.Listener.Addr().String(), http.DefaultClient.Transport
	http.DefaultClient.Transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return s
}

func openRouterFreeProvider(t *testing.T) *Provider {
	t.Helper()
	if err := Save(Provider{ID: "openrouter", Name: "OpenRouter", Preset: "openrouter", Chat: "https://openrouter.ai/api/v1",
		Key: "sk-or-v1-a", KeyName: "main"}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// coeo91 on Discord (#12243): an OpenRouter key's cap holds its free
// models at a share of their requests a day, and nothing else: its paid
// models go on, the key itself isn't held, and the count starts again at
// 00:00 UTC. Routing asks /key alone for it, never /credits.
func TestOpenRouterKeyCapHoldsItsFreeModels(t *testing.T) {
	keyLimitsHome(t)
	srv := newOpenRouterFreeServer(t, 49) // 98%
	p := openRouterFreeProvider(t)
	if !p.TakesUsageCap() {
		t.Fatal("an OpenRouter key takes no usage cap")
	}
	if err := SetAccountCap("openrouter", KeyID("sk-or-v1-a"), 98); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("openrouter")
	k, ok := p.KeyAccountOf(KeyID("sk-or-v1-a"))
	if !ok {
		t.Fatal("no key")
	}
	waitAllowance(t, *p, func(Allowance) bool { return true })
	now := time.Now()
	h := p.KeyCapHeld(k, orFreeModel, now, KeyAllowance)
	if h == nil || h.Used != 98 || h.Cap != 98 || h.Window != "Free models" {
		t.Fatalf("%s at 49 of 50 with a cap of 98%%: %+v", orFreeModel, h)
	}
	if h.Back.Before(now) || h.Back.Sub(now) > 24*time.Hour || !h.Back.Equal(h.Back.UTC().Truncate(24*time.Hour)) {
		t.Fatalf("held until %v, not the next 00:00 UTC", h.Back)
	}
	for _, m := range []string{orPaidModel, ""} {
		if h := p.KeyCapHeld(k, m, now, KeyAllowance); h != nil {
			t.Errorf("%q held by the free models' requests: %+v", m, h)
		}
	}
	if f := p.KeyCapFree(k, now, KeyAllowance); f == nil || f.Window != "Free models" || f.Cap != 98 {
		t.Errorf("the key's row isn't told its free models are held: %+v", f)
	}
	// counted from nothing after 00:00 UTC
	later := h.Back.Add(time.Second)
	if h := p.KeyCapHeld(k, orFreeModel, later, KeyAllowance); h != nil {
		t.Errorf("still held after 00:00 UTC: %+v", h)
	}
	if f := p.KeyCapFree(k, later, KeyAllowance); f != nil {
		t.Errorf("the key's row still says held after 00:00 UTC: %+v", f)
	}
	if n := srv.credits.Load(); n != 0 {
		t.Errorf("routing asked /credits %d times", n)
	}
	// the window's own cap, over the key's
	if err := SetWindowCap("openrouter", KeyID("sk-or-v1-a"), "Free models", 99); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("openrouter")
	if h := p.KeyCapHeld(k, orFreeModel, now, KeyAllowance); h != nil {
		t.Errorf("held at 98%% with the window's own cap at 99%%: %+v", h)
	}
}

// A used-up day holds the free models without a cap, and the paid ones
// never: the key goes on.
func TestOpenRouterFreeRequestsUsedUp(t *testing.T) {
	keyLimitsHome(t)
	newOpenRouterFreeServer(t, 50)
	p := openRouterFreeProvider(t)
	a := waitAllowance(t, *p, func(Allowance) bool { return true })
	now := time.Now()
	if used, _ := a.For(orFreeModel, now); used != 100 {
		t.Errorf("%s with 50 of 50 used: %v", orFreeModel, used)
	}
	for _, m := range []string{orPaidModel, ""} {
		if used, _ := a.For(m, now); used != 0 {
			t.Errorf("%q counted against the free models' requests: %v", m, used)
		}
	}
}

// A read of /key that fails is not known, never "no windows": one never
// read holds nothing, and one known stays known, when routing's own read
// fails and when the Usage page's does.
func TestOpenRouterFreeRequestsFailedRead(t *testing.T) {
	keyLimitsHome(t)
	srv := newOpenRouterFreeServer(t, 49)
	srv.down.Store(true)
	p := openRouterFreeProvider(t)
	if err := SetAccountCap("openrouter", KeyID("sk-or-v1-a"), 90); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("openrouter")
	k, _ := p.KeyAccountOf(KeyID("sk-or-v1-a"))
	held := func() *CapHold { return p.KeyCapHeld(k, orFreeModel, time.Now(), KeyAllowance) }
	if h := held(); h != nil {
		t.Fatalf("held before a read: %+v", h)
	}
	waitRead(t)
	if h := held(); h != nil || srv.keys.Load() == 0 {
		t.Fatalf("held by a failed read (%d asks): %+v", srv.keys.Load(), h)
	}

	srv.down.Store(false)
	StaleKeyAllowance(*p)
	waitAllowance(t, *p, func(Allowance) bool { return true })
	if held() == nil {
		t.Fatal("not held at 98% with a cap of 90%")
	}
	srv.down.Store(true)
	asked := srv.keys.Load()
	StaleKeyAllowance(*p)
	held()
	waitRead(t)
	if srv.keys.Load() == asked || held() == nil {
		t.Fatal("routing's failed read forgot what was known")
	}
	asked = srv.keys.Load()
	qs := KeyBalances(context.Background())
	if len(qs) != 1 || qs[0].Balance != "$12.00" || srv.keys.Load() == asked {
		t.Fatalf("cards: %+v", qs)
	}
	if held() == nil {
		t.Fatal("the card's failed read forgot what was known")
	}
}

// Keys of other kinds are as they were: one read at a Balance URL of the
// user's own, and an account OpenRouter tells no such count.
func TestOpenRouterFreeRequestsNotTold(t *testing.T) {
	keyLimitsHome(t)
	srv := newOpenRouterFreeServer(t, 49)
	srv.bare.Store(true)
	p := openRouterFreeProvider(t)
	KeyAllowance(*p)
	waitRead(t)
	if a, ok := KeyAllowance(*p); ok || srv.keys.Load() != 1 {
		t.Errorf("known with no count told (%d asks): %+v", srv.keys.Load(), a)
	}
	own := *p
	own.BalanceURL = "https://example.invalid/balance"
	if own.TakesUsageCap() {
		t.Error("a key with its own Balance URL takes a cap magpie can't read")
	}
}

// The card's window is set aside there, since using it up doesn't stop the
// key, and still marked as one the key's cap holds, for its models alone.
// A window of the same name that isn't OpenRouter's is as it was.
func TestOpenRouterFreeWindowMarked(t *testing.T) {
	w, ok := readOpenRouterFreeDaily([]byte(`{"data":{"free_model_daily_requests":{"used":49,"limit":50,"remaining":1}}}`), time.Now())
	if !ok {
		t.Fatal("not read")
	}
	out := WithCappedList([]SubscriptionQuota{{Provider: "openrouter", Windows: []QuotaWindow{w}},
		{Provider: "devin", Windows: []QuotaWindow{{Name: "Free models", Used: 98, Span: 24 * time.Hour, Aside: true}}}})
	if g := out[0].Windows[0]; !g.Aside || !g.Capped || !g.CapsSome || g.OwnCap || g.CapID != WindowCapID("Free models") {
		t.Errorf("OpenRouter's: %+v", g)
	}
	if g := out[1].Windows[0]; !g.Capped || g.CapsSome || !g.OwnCap {
		t.Errorf("another vendor's: %+v", g)
	}
}
