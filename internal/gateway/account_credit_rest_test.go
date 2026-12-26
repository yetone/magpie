package gateway

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/testenv"
)

// wbPackageSpent is the WorkBuddy China build's refusal of an account
// whose credit package is used up, as the WorkBuddy plugin hands it on
// (its EXHAUSTED_TEXT rewrite of 14018), from FarSignalX's request detail
// on X: status 429, 错误类型 insufficient_quota, on deepseek-v4.1-flash, a
// model the build charges 0 credits for.
const wbPackageSpent = `{"error":{"message":"额度已用尽，请访问以下链接，购买加量包以获取更多额度： https://www.codebuddy.cn/profile/usage — WorkBuddy requires an active credit package even for 0-rate free models; check your account package balance","type":"insufficient_quota","code":14018}}`

// FarSignalX on X: a group on Speed first of a WorkBuddy and a MiniMax
// Code plugin account. The WorkBuddy account, out of its credit package,
// was asked again and again, and the calls failed. Its rest was a flat 30
// minutes, and while the group's other member rested too it was asked on
// every request, as an account is never held from its rest (quotaHeld).
// An account out of its credit now rests on creditLadder as a key does,
// is passed over while it rests, and is asked again before its rest ends
// only when a reading of its windows finds it renewed or roomier.
func TestPluginAccountOutOfCreditWaitsForAReading(t *testing.T) {
	bun := testenv.Bun(t)
	// the test reads each request's status, and a stream held for
	// keepHeldAfter is sent its 200 before its failure: on a busy machine
	// the failed ones took 5 to 35 seconds and read as answered
	held := keepHeldAfter
	keepHeldAfter = time.Hour
	t.Cleanup(func() { keepHeldAfter = held })
	for _, routing := range []string{provider.Fastest, provider.Ordered, ""} {
		t.Run(cmp.Or(routing, "smart"), func(t *testing.T) {
			fresh(t)
			t.Setenv("MAGPIE_BUN", bun)
			t.Setenv("FAKE_DEEPSEEK", "1")
			t.Cleanup(plugin.Settle)
			forgetSpeeds()
			t.Cleanup(forgetSpeeds)
			routes.Forget(provider.GroupPrefix + "g")
			var spent, down atomic.Bool
			var wbAsked, otherAsked atomic.Int32
			up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				wbAsked.Add(1)
				if spent.Load() {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusTooManyRequests)
					io.WriteString(w, wbPackageSpent)
					return
				}
				streamed(w, r)
			}))
			defer up.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
			if _, err := plugin.Add(ctx, abs); err != nil {
				t.Fatal(err)
			}
			if _, err := plugin.Providers(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := plugin.APIKey(ctx, "fakeco", 0, nil, "k1", plugin.NewAccount); err != nil {
				t.Fatal(err)
			}
			// the group's other member: slower, so the WorkBuddy account
			// is the one Speed first measures fastest; then down too
			serveOn(t, "other", "sk-other", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				otherAsked.Add(1)
				if down.Load() {
					http.Error(w, `{"error":{"message":"upstream unavailable"}}`, http.StatusBadGateway)
					return
				}
				time.Sleep(20 * time.Millisecond)
				streamed(w, r)
			}))
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"fakeco/fake-1", "other/m"}, Routing: routing}); err != nil {
				t.Fatal(err)
			}
			s := New()
			n := 0
			ask := func() int {
				n++
				code, _ := postAs(t, s, "", fmt.Sprintf(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q %d"}]}`, n))
				return code
			}
			for range 3 {
				if code := ask(); code != http.StatusOK {
					t.Fatalf("warm-up: %d", code)
				}
			}
			spent.Store(true)
			before := wbAsked.Load()
			if code := ask(); code != http.StatusOK {
				t.Fatalf("the other member left: %d", code)
			}
			if got := wbAsked.Load() - before; got > 1 {
				t.Fatalf("spent account asked %d times on one request", got)
			}
			rested := func() (string, Rest) {
				t.Helper()
				restingUntil.Lock()
				defer restingUntil.Unlock()
				for k, r := range restingUntil.note {
					if strings.HasPrefix(k, "fakeco") && restingUntil.m[k].After(time.Now()) {
						r.Until = restingUntil.m[k]
						return k, r
					}
				}
				t.Fatal("the spent account doesn't rest")
				return "", Rest{}
			}
			k, r := rested()
			if r.Why != failCredit || r.Failures != 1 || !restNear(time.Until(r.Until), creditRest, time.Minute) {
				t.Fatalf("first rest: %s by %s, rung %d, %v", r.Why, r.By, r.Failures, time.Until(r.Until).Round(time.Second))
			}
			// the other member down as well: the spent account is not
			// asked again while it rests, whatever the other rests for
			down.Store(true)
			before = wbAsked.Load()
			for range 5 {
				if code := ask(); code == http.StatusOK {
					t.Fatal("answered with no member left")
				}
			}
			if got := wbAsked.Load() - before; got != 0 {
				t.Fatalf("spent account asked %d times in 5 requests while it rests", got)
			}
			// its rest over, refused again: it rests longer
			expire(k)
			before = wbAsked.Load()
			ask()
			if got := wbAsked.Load() - before; got != 1 {
				t.Fatalf("rest over: asked %d times, want 1", got)
			}
			_, r = rested()
			if r.Failures != 2 || !restNear(time.Until(r.Until), creditLadder[1], time.Minute) {
				t.Fatalf("second rest: rung %d, %v, want %v", r.Failures, time.Until(r.Until).Round(time.Second), creditLadder[1])
			}
			// a reading finds a window of the plan renewed, the package
			// still spent: asked once, refused, its rung kept
			renewed(r.agent, r.user)
			before = wbAsked.Load()
			for range 3 {
				ask()
			}
			if got := wbAsked.Load() - before; got != 1 {
				t.Fatalf("after a renewal: asked %d times in 3 requests, want 1", got)
			}
			if _, r = rested(); r.Failures != 2 {
				t.Fatalf("a renewal's try moved the rung to %d", r.Failures)
			}
			// a package bought: the reading finds the account roomier, it
			// is asked and answers
			spent.Store(false)
			eased(r.agent, r.user, func(string) bool { return true })
			if code := ask(); code != http.StatusOK {
				t.Fatalf("credit back after a reading: %d", code)
			}
		})
	}
}

// Every 429 is not an account out of its credit: only one that says so
// (insufficient_quota, 额度已用尽) climbs creditLadder and holds the
// account. A rate limit, and WorkBuddy's frequency limit that names its
// reset, rest as before, and are never passed over as credit.
func TestAccountCreditRestIsOnlyForCredit(t *testing.T) {
	fresh(t)
	s := New()
	acct := candidate{p: provider.Provider{ID: "workbuddy", Account: &provider.Account{Agent: "workbuddy", User: "me@example.com"}}, model: "deepseek-v4.1-flash", rest: "workbuddy@me@example.com"}
	for _, tc := range []struct {
		name   string
		body   string
		credit bool
	}{
		{"package spent", wbPackageSpent, true},
		{"raw 14018", wbExhausted, true},
		{"rate limit", `{"error":{"message":"Rate limit reached for requests","type":"rate_limit_error"}}`, false},
		{"frequency", `{"error":{"message":"WorkBuddy: 您的使用量已超出频率限制，将在 2099-11-02 19:17:02 UTC+8 重置，您也可以切换其他模型继续使用。"}}`, false},
		{"bare", `{"error":{"message":"Too Many Requests"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := s.restAfter(&acct, http.StatusTooManyRequests, http.Header{}, []byte(tc.body))
			got := accountCredit(&acct, r)
			if got != tc.credit {
				t.Fatalf("account credit %v (%s by %s, rung %d), want %v", got, r.Why, r.By, r.Failures, tc.credit)
			}
			if tc.credit && (r.first || !r.asksAt(time.Now()).Equal(r.Until)) {
				t.Fatalf("asked again before its rest ends: first %v, asks at %v", r.first, time.Until(r.asksAt(time.Now())).Round(time.Second))
			}
			restingUntil.Lock()
			delete(restingUntil.m, r.Key)
			delete(restingUntil.note, r.Key)
			restingUntil.Unlock()
		})
	}
}
