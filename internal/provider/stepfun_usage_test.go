package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// stepPlanUsageDoc is the reply to GET step_plan/v1/usage byte for byte as
// StepFun's doc gives it (platform.stepfun.com/docs/zh/step-plan/usage,
// 响应示例), and stepPlanUsageRefused its 401 (认证失败).
const stepPlanUsageDoc = `{
  "schema_version": 1,
  "observed_at_ms": 1767196800000,
  "scope": "personal_account",
  "account": {
    "id": "123456789012345678"
  },
  "plan": {
    "state": "known",
    "family": "token",
    "name": "Token-Plus-月付-官方原价",
    "subscription": {
      "id": "123456",
      "expires_at_ms": 1769875200000
    }
  },
  "quota": {
    "state": "known",
    "allowed": true,
    "reason": null,
    "windows": [],
    "credit_buckets": [
      {
        "type": "subscription",
        "total": "1600000000",
        "remaining": "983000000",
        "used_percent": 38.5625,
        "resets_at_ms": null,
        "expires_at_ms": 1769875200000
      }
    ]
  }
}`

const stepPlanUsageRefused = `{
  "error": {
    "message": "Incorrect API key provided",
    "type": "invalid_api_key"
  }
}`

// stepPlanUsageNoPlan is api.stepfun.ai's real reply to a key whose
// account has no plan running (the owner's, 2026-11-29), its account id
// put back to the doc's.
const stepPlanUsageNoPlan = `{"account":{"id":"123456789012345678"},"observed_at_ms":1795946718044,"plan":{"family":"none","name":null,"state":"known","subscription":null},"quota":{"allowed":false,"credit_buckets":[],"reason":"no_active_subscription","state":"known","windows":[]},"schema_version":1,"scope":"personal_account"}`

// fakeStepPlanAPI is a site's API host answering the usage query to the
// key "sf-k" alone, as the doc says, with body and status; it counts asks.
type fakeStepPlanAPI struct {
	srv    *httptest.Server
	asked  atomic.Int32
	body   atomic.Value
	status atomic.Int32
}

func newFakeStepPlanAPI(t *testing.T, site string) *fakeStepPlanAPI {
	t.Helper()
	f := &fakeStepPlanAPI{}
	f.body.Store(stepPlanUsageDoc)
	f.status.Store(http.StatusOK)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.asked.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/step_plan/v1/usage" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer sf-k" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, stepPlanUsageRefused)
			return
		}
		w.WriteHeader(int(f.status.Load()))
		io.WriteString(w, f.body.Load().(string))
	}))
	t.Cleanup(f.srv.Close)
	old := stepfunAPIs
	stepfunAPIs = map[string]string{site: f.srv.URL}
	t.Cleanup(func() { stepfunAPIs = old })
	return f
}

// The doc's example: the plan's name and end, and its one credit bucket
// as the Credits window, 38.5625% used, which never resets and runs out
// with the plan.
func TestReadStepPlanUsage(t *testing.T) {
	plan, until, ws, partial, err := readStepPlanUsage([]byte(stepPlanUsageDoc))
	if err != nil || partial || plan != "Token-Plus-月付-官方原价" || until == nil || until.UnixMilli() != 1769875200000 || len(ws) != 1 {
		t.Fatalf("%q %v %+v %v %v", plan, until, ws, partial, err)
	}
	w := ws[0]
	if w.Name != "Credits" || w.Used < 38.5624 || w.Used > 38.5626 || w.Amount != 617000000 || w.Limit != 1600000000 || w.Unit != "credits" || w.ResetsAt != nil {
		t.Errorf("credits: %+v", w)
	}
	if w.RunsOutAt == nil || w.RunsOutAt.UnixMilli() != 1769875200000 || w.RunsOut != 983000000 {
		t.Errorf("runs out: %v %v", w.RunsOutAt, w.RunsOut)
	}

	// a refill pack beside the plan is spent with it: one window of both,
	// reset at the plan's, the pack's soonest end its RunsOutAt
	body := strings.Replace(stepPlanUsageDoc, `"resets_at_ms": null,`, `"resets_at_ms": 1769875200000,`, 1)
	body = strings.Replace(body, `
    ]`, `,
      {"type": "booster", "total": "400000000", "remaining": "400000000", "used_percent": 0, "resets_at_ms": null, "expires_at_ms": 1768000000000}
    ]`, 1)
	_, _, ws, _, err = readStepPlanUsage([]byte(body))
	if err != nil || len(ws) != 1 {
		t.Fatalf("%+v %v", ws, err)
	}
	if w := ws[0]; w.Limit != 2000000000 || w.Amount != 617000000 || w.ResetsAt == nil || w.ResetsAt.UnixMilli() != 1769875200000 ||
		w.RunsOutAt == nil || w.RunsOutAt.UnixMilli() != 1768000000000 || w.RunsOut != 400000000 {
		t.Errorf("with a pack: %+v", w)
	}

	// calls not allowed: spent, whatever is left
	_, _, ws, _, err = readStepPlanUsage([]byte(strings.Replace(stepPlanUsageDoc, `"allowed": true`, `"allowed": false`, 1)))
	if err != nil || len(ws) != 1 || ws[0].Used != 100 {
		t.Errorf("not allowed: %+v %v", ws, err)
	}

	// no plan running: no windows, and no refusal
	plan, until, ws, partial, err = readStepPlanUsage([]byte(stepPlanUsageNoPlan))
	if err != nil || partial || plan != "" || until != nil || len(ws) != 0 {
		t.Errorf("no plan: %q %v %+v %v %v", plan, until, ws, partial, err)
	}

	// windows: one told as the buckets are is read, one magpie can't
	// read leaves the reading partial
	body = strings.Replace(stepPlanUsageDoc, `"windows": []`, `"windows": [{"type": "five_hour", "used_percent": 40, "resets_at_ms": 1767200000000}]`, 1)
	_, _, ws, partial, _ = readStepPlanUsage([]byte(body))
	if partial || len(ws) != 2 || ws[0].Name != "5 hours" || ws[0].Span != 5*time.Hour || ws[0].Used != 40 || ws[0].ResetsAt == nil || ws[0].ResetsAt.UnixMilli() != 1767200000000 {
		t.Errorf("a five-hour window: %v %+v", partial, ws)
	}
	body = strings.Replace(stepPlanUsageDoc, `"windows": []`, `"windows": [{"kind": "rpm", "limit": 30}]`, 1)
	if _, _, ws, partial, _ = readStepPlanUsage([]byte(body)); !partial || len(ws) != 1 {
		t.Errorf("a window not read: %v %+v", partial, ws)
	}
}

// laxtiz on X: StepFun tells a Step Plan key its usage now. A provider on
// the plan's endpoints with its key gets its card from the key, with no
// sign-in; a refused key says so; a reply magpie can't read all of, or a
// site that doesn't answer the query, goes to the sign-in when there is
// one. A pay-as-you-go key is never asked.
func TestStepPlanByKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)
	api := newFakeStepPlanAPI(t, "com")
	ctx := context.Background()
	p := Provider{ID: "stepfun-cn", Name: "StepFun (China)", Icon: "stepfun", Key: "sf-k", Chat: "https://api.stepfun.com/step_plan/v1", Anthropic: "https://api.stepfun.com/step_plan"}

	if !stepPlanByKey(p) || !stepPlanReadable(p) {
		t.Fatal("a Step Plan key isn't read")
	}
	for _, o := range []Provider{
		{ID: "payg", Key: "sf-k", Chat: "https://api.stepfun.com/v1"},
		{ID: "nokey", Chat: "https://api.stepfun.com/step_plan/v1"},
		{ID: "other", Key: "sf-k", Chat: "https://api.deepseek.com/step_plan/v1"},
	} {
		if stepPlanByKey(o) {
			t.Errorf("%s is read with its key", o.ID)
		}
	}

	q := stepPlanQuota(ctx, p, stepPlanSessionFor(p))
	if q.Error != "" || q.Plan != "Token-Plus-月付-官方原价" || q.Until == nil || q.Until.UnixMilli() != 1769875200000 || len(q.Windows) != 1 || q.Windows[0].Name != "Credits" {
		t.Fatalf("card: %+v", q)
	}
	if n := api.asked.Load(); n != 1 {
		t.Fatalf("asked %d times", n)
	}

	// on the Usage page with nothing signed in
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if qs := stepPlanQuotas(ctx); len(qs) != 1 || qs[0].Error != "" || qs[0].Provider != "stepfun-cn" {
		t.Fatalf("cards: %+v", qs)
	}

	// a key StepFun refuses: its words, and what to do
	k := p
	k.Key = "sf-old"
	if q := stepPlanQuota(ctx, k, stepPlanSessionFor(k)); !strings.Contains(q.Error, "Incorrect API key provided") || !strings.Contains(q.Error, "key") || len(q.Windows) != 0 {
		t.Fatalf("refused: %+v", q)
	}

	// an account with no plan running says so
	api.body.Store(stepPlanUsageNoPlan)
	if q := stepPlanQuota(ctx, p, stepPlanSessionFor(p)); q.Error != "this StepFun account has no Step Plan" || len(q.Windows) != 0 {
		t.Fatalf("no plan: %+v", q)
	}

	// no query here and no sign-in: say how to read it
	api.status.Store(http.StatusNotFound)
	api.body.Store(`{"error":{"message":"not found"}}`)
	if q := stepPlanQuota(ctx, p, stepPlanSessionFor(p)); !strings.Contains(q.Error, "sign in") {
		t.Fatalf("no query: %+v", q)
	}

	// with a sign-in, that and a reply with windows magpie can't read are
	// read the old way
	f := newFakeStepFun(t, "com")
	acc, ref := stepfunTokens("4161", time.Now().Add(time.Hour), true)
	f.access.Store(acc)
	if err := SaveStepFunSession(ctx, p.ID, "com", acc, ref, "web-1"); err != nil {
		t.Fatal(err)
	}
	if q := stepPlanQuota(ctx, p, stepPlanSessionFor(p)); q.Error != "" || q.Plan != "Plus" || len(q.Windows) != 3 {
		t.Fatalf("no query, signed in: %+v", q)
	}
	api.status.Store(http.StatusOK)
	api.body.Store(strings.Replace(stepPlanUsageDoc, `"windows": []`, `"windows": [{"kind": "rpm", "limit": 30}]`, 1))
	if q := stepPlanQuota(ctx, p, stepPlanSessionFor(p)); q.Error != "" || q.Plan != "Plus" || len(q.Windows) != 3 {
		t.Fatalf("partial, signed in: %+v", q)
	}
	// and a reply read whole is the key's, sign-in or not
	api.body.Store(stepPlanUsageDoc)
	if q := stepPlanQuota(ctx, p, stepPlanSessionFor(p)); q.Error != "" || q.Plan != "Token-Plus-月付-官方原价" || len(q.Windows) != 1 {
		t.Fatalf("signed in, read with the key: %+v", q)
	}
}
