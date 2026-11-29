package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// stepfunAccounts is StepFun's two API hosts, api.stepfun.com and
// api.stepfun.ai, for a few accounts, each with a key of its own: the Step
// Plan usage query (step_plan/v1/usage) tells each key its own account's
// plan, and /v1/accounts its own balance. Any other host goes where it
// was sent (a test's fake platform).
type stepfunAccounts struct {
	srv   *httptest.Server
	mu    sync.Mutex
	usage map[string]string // key: the usage query's reply
	money map[string]string // key: /v1/accounts' reply
	code  int               // the usage query's status, 0 for 200
	asked map[string]int    // "path key"
}

func newStepfunAccounts(t *testing.T) *stepfunAccounts {
	t.Helper()
	f := &stepfunAccounts{usage: map[string]string{}, money: map[string]string{}, asked: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked[r.URL.Path+" "+key]++
		w.Header().Set("Content-Type", "application/json")
		var body string
		var ok bool
		switch r.URL.Path {
		case "/step_plan/v1/usage":
			body, ok = f.usage[key]
			if ok && f.code != 0 {
				w.WriteHeader(f.code)
				io.WriteString(w, `{"error":{"message":"not found"}}`)
				return
			}
		case "/v1/accounts":
			body, ok = f.money[key]
		default:
			http.NotFound(w, r)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, stepPlanUsageRefused)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = stepfunHosts{f.srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	return f
}

type stepfunHosts struct{ srv *httptest.Server }

func (s stepfunHosts) RoundTrip(req *http.Request) (*http.Response, error) {
	if h := req.URL.Host; h != "api.stepfun.com" && h != "api.stepfun.ai" {
		return http.DefaultTransport.RoundTrip(req)
	}
	return rewrite(s).RoundTrip(req)
}

func (f *stepfunAccounts) times(path, key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[path+" "+key]
}

// stepPlanOf is the doc's reply for a plan named name with left of its
// 1,600,000,000 credits.
func stepPlanOf(name string, left int) string {
	b := strings.Replace(stepPlanUsageDoc, "Token-Plus-月付-官方原价", name, 1)
	return strings.Replace(b, `"remaining": "983000000"`, `"remaining": "`+strconv.Itoa(left)+`"`, 1)
}

func stepfunBalance(n string) string {
	return `{"object":"account","type":"prepaid","balance":` + n + `,"total_cash_balance":0.00,"total_voucher_balance":` + n + `}`
}

// laxtiz on X: with several StepFun accounts in magpie, each a key of one
// provider, only the first ("main") key's Step Plan was read: one card,
// the provider's. Each key is asked with itself now: a card for each
// plan key, named as its balance card is, its own plan and credits; a
// pay-as-you-go key (its plan "api", or an account with no plan) has its
// balance card alone. Routing weighs each key by its own plan, a plan key
// beside a pay-as-you-go provider's too, and the provider's sign-in, one
// account's, stands in for no key but the one it can be.
func TestStepPlanEachKey(t *testing.T) {
	keyLimitsHome(t)
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)
	f := newStepfunAccounts(t)
	const main, second, payg = "sf-key-main-1111", "sf-key-second-2222", "sf-key-payg-3333"
	f.usage[main] = stepPlanOf("Plan-A", 1440000000)  // 10% used
	f.usage[second] = stepPlanOf("Plan-B", 400000000) // 75% used
	f.usage[payg] = stepPlanUsageNoPlan
	f.money[main], f.money[second], f.money[payg] = stepfunBalance("1.00"), stepfunBalance("2.00"), stepfunBalance("26.00")
	p := Provider{ID: "stepfun-cn", Preset: "stepfun-cn", Name: "StepFun (China)", Icon: "stepfun",
		Chat: "https://api.stepfun.com/step_plan/v1", Anthropic: "https://api.stepfun.com/step_plan",
		Key: main, KeyName: "main", Keys: []KeyAccount{{Name: "second", Key: second}, {Name: "payg", Key: payg, Plan: "api"}}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cards := func(qs []SubscriptionQuota) []string {
		var out []string
		for _, q := range qs {
			if q.Provider != p.ID {
				continue
			}
			s := q.User + "|" + q.Plan + "|" + q.Error + q.Balance
			for _, w := range q.Windows {
				s += "|" + w.Name + " " + strconv.FormatFloat(w.Used, 'f', 0, 64)
			}
			out = append(out, s)
		}
		slices.Sort(out)
		return out
	}

	// the Usage page: each plan key's own plan, each key's own balance
	want := []string{"main|Plan-A||Credits 10", "second|Plan-B||Credits 75"}
	if got := cards(PlanQuotas(ctx)); !slices.Equal(got, want) {
		t.Fatalf("plan cards %q, want %q", got, want)
	}
	if n := f.times("/step_plan/v1/usage", payg); n != 0 {
		t.Errorf("the pay-as-you-go key was asked a Step Plan %d times", n)
	}
	if got, want := cards(KeyBalances(ctx)), []string{"main||¥1.00", "payg||¥26.00", "second||¥2.00"}; !slices.Equal(got, want) {
		t.Fatalf("balance cards %q, want %q", got, want)
	}
	// magpie quota and /v1/magpie/quotas tell the same
	var told []string
	for _, q := range QuotaReport(ctx, time.Now()) {
		if q.Provider == p.ID && q.Kind == "plan" {
			told = append(told, q.User+"|"+q.Plan)
		}
	}
	slices.Sort(told)
	if want := []string{"main|Plan-A", "second|Plan-B"}; !slices.Equal(told, want) {
		t.Fatalf("quota report %q, want %q", told, want)
	}

	// routing weighs each key by its own plan, as its card read it
	for _, c := range []struct {
		k    KeyAccount
		used float64
	}{{KeyAccount{Name: "main", Key: main}, 10}, {KeyAccount{Name: "second", Key: second}, 75}} {
		a := waitAllowance(t, p.WithKey(c.k), func(Allowance) bool { return true })
		if used, _ := a.For("step-3.5-flash", time.Now()); used < c.used-0.5 || used > c.used+0.5 {
			t.Errorf("%s: used %v, want %v", c.k.Name, used, c.used)
		}
	}
	if a, ok := KeyAllowance(p.WithKey(KeyAccount{Name: "payg", Key: payg, Plan: "api"})); ok {
		t.Errorf("the pay-as-you-go key has windows: %+v", a)
	}
	waitRead(t)

	// one card read again is that key's alone
	f.mu.Lock()
	f.usage[second] = stepPlanOf("Plan-B", 0)
	f.mu.Unlock()
	before := f.times("/step_plan/v1/usage", main)
	RefreshUsage(ctx, p.ID, "second")
	if got, want := cards(PlanQuotas(ctx)), []string{"main|Plan-A||Credits 10", "second|Plan-B||Credits 100"}; !slices.Equal(got, want) {
		t.Fatalf("after second's refresh %q, want %q", got, want)
	}
	if n := f.times("/step_plan/v1/usage", main); n != before {
		t.Errorf("main was asked again with second's card")
	}

	// a provider at pay as you go with a Step Plan key beside: that key's
	// plan is read where the plan is told, on its card and for routing
	intl := Provider{ID: "stepfun", Preset: "stepfun", Name: "StepFun", Icon: "stepfun",
		Chat: "https://api.stepfun.ai/v1", Anthropic: "https://api.stepfun.ai",
		Key: payg, KeyName: "payg", Keys: []KeyAccount{{Name: "plan", Key: second, Plan: "plan"}}}
	if err := Save(intl); err != nil {
		t.Fatal(err)
	}
	forgetPlanQuotas()
	var got []string
	for _, q := range PlanQuotas(ctx) {
		if q.Provider == intl.ID {
			got = append(got, q.User+"|"+q.Plan)
		}
	}
	if want := []string{"plan|Plan-B"}; !slices.Equal(got, want) {
		t.Fatalf("pay as you go with a plan key: cards %q, want %q", got, want)
	}
	// read again by routing, not taken from the card
	f.mu.Lock()
	f.usage[second] = stepPlanOf("Plan-B", 800000000)
	f.mu.Unlock()
	forgetKeyAllowances()
	near := func(want float64) func(Allowance) bool {
		return func(a Allowance) bool {
			used, _ := a.For("step-3.5-flash", time.Now())
			return used > want-0.5 && used < want+0.5
		}
	}
	waitAllowance(t, intl.WithKey(KeyAccount{Name: "plan", Key: second, Plan: "plan"}), near(50))
	waitRead(t)

	// the provider's sign-in is one account's: with two plan keys, a key
	// whose plan isn't told shows why, never the sign-in's plan
	fs := newFakeStepFun(t, "com")
	acc, ref := stepfunTokens("4161", time.Now().Add(time.Hour), true)
	fs.access.Store(acc)
	if err := SaveStepFunSession(ctx, p.ID, "com", acc, ref, "web-1"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.code = http.StatusNotFound
	f.mu.Unlock()
	forgetPlanQuotas()
	for _, q := range PlanQuotas(ctx) {
		if q.Provider == p.ID && (q.Plan == "Plus" || q.Error == "" && q.AsOf == nil) {
			t.Errorf("%s's card has the sign-in's plan: %+v", q.User, q)
		}
	}
	// nor does routing weigh the key by the sign-in's windows (40% of the
	// five hours used): it goes by what was read last
	sk := p.WithKey(KeyAccount{Name: "second", Key: second})
	forgetKeyAllowances()
	KeyAllowance(sk)
	waitRead(t)
	if a, _ := KeyAllowance(sk); !near(100)(a) {
		used, _ := a.For("step-3.5-flash", time.Now())
		t.Errorf("second weighed by the sign-in: used %v of %+v", used, a)
	}
}
