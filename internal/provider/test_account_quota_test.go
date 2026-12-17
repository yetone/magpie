package provider

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// #10470: an unpinned provider or model test tries the next eligible account in
// routing order when the first answers with a quota/balance/rate-limit error
// (429, 402, or 400/403 carrying QuotaWords). Pinned tests (TestOn) and
// non-quota failures (401) stay on the tried account.
func TestPoolTestFailsOverOnAccountQuota(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_GROK", "1")
	t.Cleanup(plugin.Settle)

	var (
		mu      sync.Mutex
		aStatus = http.StatusTooManyRequests
		aBody   = `{"error":{"message":"quota exhausted"}}`
		bStatus = http.StatusOK
		bBody   = `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`
		asked   []string
	)
	reset := func(as int, ab string, bs int, bb string) {
		mu.Lock()
		defer mu.Unlock()
		aStatus, aBody, bStatus, bBody = as, ab, bs, bb
		asked = nil
	}
	seen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}

	testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		auth := r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			mu.Lock()
			asked = append(asked, auth)
			as, ab, bs, bb := aStatus, aBody, bStatus, bBody
			mu.Unlock()
			if strings.Contains(auth, "a@fake") {
				w.WriteHeader(as)
				fmt.Fprint(w, ab)
				return
			}
			w.WriteHeader(bs)
			fmt.Fprint(w, bb)
			return
		}
		fmt.Fprint(w, bBody)
	}))
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	var ls []savedLogin
	for _, user := range []string{"a@fake", "b@fake"} {
		k, err := plugin.Import(ctx, "fakeco", map[string]any{"type": "oauth", "refresh": "r-" + user, "access": user, "expires": 9e15, "accountId": user})
		if err != nil {
			t.Fatal(err)
		}
		ls = append(ls, savedLogin{Agent: "plugin:fakeco", User: user, Home: k, On: true})
	}
	saveLogins(t, ls...)
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := Find(PluginID("fakeco"))
	if err != nil {
		t.Fatal(err)
	}
	okBody := bBody

	// 1. Unpinned TestModels fails over on 429 quota.
	reset(http.StatusTooManyRequests, `{"error":{"message":"Your token-plan quota has been exhausted"}}`, http.StatusOK, okBody)
	rs := p.TestModels(ctx, []string{"fake-1"})
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("429 failover TestModels: %+v (asked %v)", rs, seen())
	}
	if got := seen(); len(got) != 2 || got[0] != "Bearer a@fake" || got[1] != "Bearer b@fake" {
		t.Fatalf("429 failover asked %v, want [a@fake b@fake]", got)
	}

	// 2. Unpinned TestModels fails over on 402 insufficient balance.
	reset(http.StatusPaymentRequired, `{"error":{"message":"insufficient balance"}}`, http.StatusOK, okBody)
	rs = p.TestModels(ctx, []string{"fake-1"})
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("402 failover TestModels: %+v (asked %v)", rs, seen())
	}

	// 3. Unpinned Test (provider-level) fails over on 429 quota.
	reset(http.StatusTooManyRequests, `{"error":{"message":"quota exhausted"}}`, http.StatusOK, okBody)
	rs = p.Test(ctx)
	if len(rs) == 0 || !rs[0].OK {
		t.Fatalf("429 failover Test: %+v (asked %v)", rs, seen())
	}

	// 4. Pinned TestOn stays on the pinned account.
	reset(http.StatusTooManyRequests, `{"error":{"message":"quota exhausted"}}`, http.StatusOK, okBody)
	rs = p.TestModels(TestOn(ctx, "a@fake"), []string{"fake-1"})
	if len(rs) != 1 || rs[0].OK || rs[0].Status != http.StatusTooManyRequests {
		t.Fatalf("pinned TestOn: %+v (asked %v)", rs, seen())
	}
	if got := seen(); len(got) != 1 || got[0] != "Bearer a@fake" {
		t.Fatalf("pinned TestOn asked %v, want [a@fake]", got)
	}

	// 5a. 403 with QuotaWords fails over; bare 403 does not.
	reset(http.StatusForbidden, `{"error":{"message":"monthly quota exceeded"}}`, http.StatusOK, okBody)
	if rs = p.TestModels(ctx, []string{"fake-1"}); len(rs) != 1 || !rs[0].OK {
		t.Fatalf("403 quota failover: %+v (asked %v)", rs, seen())
	}
	reset(http.StatusForbidden, `{"error":{"message":"account suspended"}}`, http.StatusOK, okBody)
	if rs = p.TestModels(ctx, []string{"fake-1"}); len(rs) != 1 || rs[0].OK || rs[0].Status != http.StatusForbidden || len(seen()) != 1 {
		t.Fatalf("403 non-quota: %+v (asked %v)", rs, seen())
	}

	// 5b. Non-quota 401 does not fail over.
	reset(http.StatusUnauthorized, `{"error":{"message":"invalid token"}}`, http.StatusOK, okBody)
	rs = p.TestModels(ctx, []string{"fake-1"})
	if len(rs) != 1 || rs[0].OK || rs[0].Status != http.StatusUnauthorized {
		t.Fatalf("401 no failover: %+v (asked %v)", rs, seen())
	}
	if got := seen(); len(got) != 1 || got[0] != "Bearer a@fake" {
		t.Fatalf("401 asked %v, want [a@fake]", got)
	}

	// 6. All accounts exhausted returns the first account's error.
	reset(http.StatusTooManyRequests, `{"error":{"message":"first quota exhausted"}}`, http.StatusPaymentRequired, `{"error":{"message":"second empty"}}`)
	rs = p.TestModels(ctx, []string{"fake-1"})
	if len(rs) != 1 || rs[0].OK || rs[0].Status != http.StatusTooManyRequests {
		t.Fatalf("all exhausted: %+v (asked %v)", rs, seen())
	}
	if got := seen(); len(got) != 2 {
		t.Fatalf("all exhausted asked %v, want 2", got)
	}
}
