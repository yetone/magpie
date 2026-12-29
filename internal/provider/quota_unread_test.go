package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
)

// The Usage page with its Refresh every at Off (LeftUnread, VIDDsys39 on X)
// shows what was read last and has no vendor asked, though the allowances
// are read by themselves everywhere else: nothing read yet, a reading gone
// stale, magpie started again, and an account the vendor turned away. The
// user's refresh reads as ever.
func TestLeftUnreadReadsNothing(t *testing.T) {
	signIn(t) // Codex on me@example.com, and a Copilot account
	rememberLogins(true)
	var asked atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/wham/usage" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		asked.Add(1)
		w.Write([]byte(`{"plan_type":"pro","rate_limit":{"allowed":true,"limit_reached":false,
			"primary_window":{"used_percent":37,"limit_window_seconds":18000,"reset_after_seconds":3600}}}`))
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	usageRestarted()
	t.Cleanup(usageRestarted)
	bg := context.Background()
	left := LeftUnread(bg)
	// what the page is shown, and that no read was made for it nor left
	// running behind it
	out := dialsOut(t)
	shown := func(when string, want int32) *SubscriptionQuota {
		t.Helper()
		before := len(out())
		c := cardOf(Quotas(left), "codex", "me@example.com")
		subscriptionUsageCache.Lock()
		begun := subscriptionUsageCache.pending != nil
		subscriptionUsageCache.Unlock()
		if begun {
			t.Errorf("%s: showing the cards started a read of them", when)
		}
		if n := asked.Load(); n != want {
			t.Errorf("%s: ChatGPT was asked %d times, want %d", when, n, want)
		}
		if d := out()[before:]; len(d) > 0 {
			t.Errorf("%s: magpie dialed %v", when, d)
		}
		return c
	}
	kept := func(when string, c *SubscriptionQuota) {
		t.Helper()
		if c == nil || len(c.Windows) == 0 || c.Windows[0].Used != 37 {
			t.Errorf("%s: the card is %+v, want the 37%% read last", when, c)
		}
	}

	if c := shown("nothing read yet", 0); c != nil && len(c.Windows) > 0 {
		t.Errorf("nothing read yet, and the card shows %+v", c)
	}

	if c := cardOf(Quotas(Asked(bg)), "codex", "me@example.com"); c == nil || len(c.Windows) == 0 || asked.Load() != 1 {
		t.Fatalf("the user's refresh gave %+v, ChatGPT asked %d times", c, asked.Load())
	}
	kept("just read", shown("just read", 1))

	staleCaches()
	kept("read a while ago", shown("read a while ago", 1))

	usageRestarted()
	c := shown("started again", 1)
	kept("started again", c)
	if c != nil && c.AsOf == nil {
		t.Error("started again: the card doesn't say when it was read")
	}

	// routing reads an account turned away; the page showing it doesn't
	StaleAllowance("codex", "me@example.com")
	kept("turned away", shown("turned away", 1))

	usageRestarted()
	if c := cardOf(Quotas(Asked(bg)), "codex", "me@example.com"); c == nil || len(c.Windows) == 0 || asked.Load() != 2 {
		t.Fatalf("the user's next refresh gave %+v, ChatGPT asked %d times, want 2", c, asked.Load())
	}
}

// Nothing kept yet of a plan's key and a balance's: through magpie's own
// transport, the page opened dials no vendor of either, and the user's
// refresh does.
func TestLeftUnreadDialsNoKeysVendor(t *testing.T) {
	oneOpenCodeGo(t) // a home of its own, with a plan's key
	if err := Save(Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com", Key: "sk-one"}); err != nil {
		t.Fatal(err)
	}
	usageRestarted()
	t.Cleanup(usageRestarted)
	dialed := dialsOut(t)
	bg := context.Background()
	Quotas(LeftUnread(bg))
	if out := dialed(); len(out) != 0 {
		t.Fatalf("magpie dialed %v", out)
	}
	Quotas(Asked(bg))
	out := strings.Join(dialed(), " ")
	for _, host := range []string{"opencode.ai:443", "api.deepseek.com:443"} {
		if !strings.Contains(out, host) {
			t.Errorf("the user's refresh dialed no %s: %s", host, out)
		}
	}
}

// holdsFirst is a fake's transport that holds what magpie's own does
// (netproxy.Dispatch): a request made to send nothing never reaches next.
type holdsFirst struct{ next http.RoundTripper }

func (h holdsFirst) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := netproxy.Held(r.Context()); err != nil {
		return nil, err
	}
	return h.next.RoundTrip(r)
}

// A plan bought with a key is the same: its card stands as it was read.
func TestLeftUnreadAsksNoPlan(t *testing.T) {
	asked := oneOpenCodeGo(t)
	http.DefaultClient.Transport = holdsFirst{http.DefaultClient.Transport} // put back by oneOpenCodeGo
	bg := context.Background()
	Quotas(LeftUnread(bg))
	if n := asked.Load(); n != 0 {
		t.Fatalf("nothing read yet: OpenCode was asked %d times", n)
	}
	goCard(t, Quotas(Asked(bg)))
	if n := asked.Load(); n != 1 {
		t.Fatalf("the user's refresh asked OpenCode %d times, want 1", n)
	}
	staleCaches()
	quotasReadAt.Store(0)
	goCard(t, Quotas(LeftUnread(bg)))
	if n := asked.Load(); n != 1 {
		t.Fatalf("shown as it was read, and OpenCode was asked %d more times", n-1)
	}
	// and it isn't taken for a read: the timers still read on theirs
	if at := quotasReadAt.Load(); at != 0 {
		t.Fatalf("it set the clock to %v", time.Unix(0, at))
	}
	goCard(t, Quotas(bg))
	if n := asked.Load(); n != 2 {
		t.Fatalf("a read of its own right after asked OpenCode %d times in all, want 2", n)
	}
}

// So is a key's balance.
func TestLeftUnreadAsksNoBalance(t *testing.T) {
	oneOpenCodeGo(t) // a home of its own
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host")+r.URL.Path != "api.deepseek.com/user/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		asked.Add(1)
		w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.00","granted_balance":"0.00","topped_up_balance":"42.00"}]}`))
	}))
	t.Cleanup(srv.Close)
	http.DefaultClient.Transport = holdsFirst{rewrite{srv}} // put back by oneOpenCodeGo
	if err := Save(Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com", Key: "sk-one"}); err != nil {
		t.Fatal(err)
	}
	usageRestarted()
	t.Cleanup(usageRestarted)
	bg := context.Background()
	balance := func(qs []SubscriptionQuota) string {
		for _, q := range qs {
			if q.Name == "DeepSeek" {
				return q.Balance
			}
		}
		return ""
	}
	if b := balance(Quotas(LeftUnread(bg))); b != "" || asked.Load() != 0 {
		t.Fatalf("nothing read yet: a balance of %q, DeepSeek asked %d times", b, asked.Load())
	}
	if b := balance(Quotas(Asked(bg))); b != "¥42.00" || asked.Load() != 1 {
		t.Fatalf("the user's refresh: %q, DeepSeek asked %d times", b, asked.Load())
	}
	staleCaches()
	if b := balance(Quotas(LeftUnread(bg))); b != "¥42.00" || asked.Load() != 1 {
		t.Fatalf("shown as it was read: %q, DeepSeek asked %d times", b, asked.Load())
	}
	if balance(Quotas(bg)); asked.Load() != 2 {
		t.Fatalf("a read of its own right after: DeepSeek asked %d times in all, want 2", asked.Load())
	}
}

// Nor is another magpie asked for its cards or for what a key of it has left.
func TestLeftUnreadAsksNoRemote(t *testing.T) {
	peer := &fakePeer{
		cards:  []SubscriptionQuota{{Provider: "codex", Name: "Codex", User: "a@x.com", Windows: []QuotaWindow{{Name: "5h", Used: 70}}}},
		limits: map[string]string{"sk-magpie-office": `{"limited":false,"key":"laptop"}`},
	}
	remoteQuotaHome(t, peer)
	ForgetRemoteCardsForTest()
	bg := context.Background()
	asked := func() int {
		peer.Lock()
		defer peer.Unlock()
		return peer.gets + peer.limitAsks
	}
	RemoteCards(LeftUnread(bg))
	if n := asked(); n != 0 {
		t.Fatalf("nothing read yet: the remote was asked %d times", n)
	}
	if cs := peerCards(RemoteCards(bg)); len(cs) != 1 || cs[0].Windows[0].Used != 70 {
		t.Fatalf("read: %+v", cs)
	}
	n := asked()
	if n == 0 {
		t.Fatal("the read didn't ask the remote")
	}
	if cs := peerCards(RemoteCards(LeftUnread(bg))); len(cs) != 1 || cs[0].Windows[0].Used != 70 || asked() != n {
		t.Fatalf("shown as it was read: %+v, asked %d times, want %d", cs, asked(), n)
	}
}
