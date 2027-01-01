package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

// The signature is the one Volcengine's own SDK makes: these were made by
// volc-sdk-golang (06f9ef66) base.GetSignRequest for a POST to
// open.volcengineapi.com/ with Action and Version in the query, body {},
// Content-Type application/json, service ark, at 2026-10-09T08:30:15Z.
func TestVolcSignMatchesSDK(t *testing.T) {
	now := time.Date(2026, 10, 9, 8, 30, 15, 0, time.UTC)
	for _, c := range []struct{ region, action, sig string }{
		{"cn-beijing", "GetCodingPlanUsage", "deb80c0cd8bd77768ca40f6d47c7204621c0994428f6ab77e23b76e15dc4c047"},
		{"cn-shanghai", "GetAFPUsage", "8a241be0996c93de4dfcd9e8b1db37494bf63170804fcaebe8380ff7dca2bb23"},
	} {
		auth, xDate, sha := volcSign("AKLTexample", "c2VjcmV0LWV4YW1wbGU=", c.region,
			url.Values{"Action": {c.action}, "Version": {"2024-01-01"}}, []byte("{}"), now)
		want := "HMAC-SHA256 Credential=AKLTexample/20261009/" + c.region + "/ark/request, SignedHeaders=content-type;host;x-content-sha256;x-date, Signature=" + c.sig
		if auth != want {
			t.Errorf("%s:\n got %s\nwant %s", c.action, auth, want)
		}
		if xDate != "20261009T083015Z" || sha != "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a" {
			t.Errorf("%s: X-Date %s, X-Content-Sha256 %s", c.action, xDate, sha)
		}
	}
	// a time in another zone signs as the same instant in UTC
	cst := time.Date(2026, 10, 9, 16, 30, 15, 0, time.FixedZone("CST", 8*3600))
	if _, xDate, _ := volcSign("a", "b", "cn-beijing", url.Values{}, nil, cst); xDate != "20261009T083015Z" {
		t.Errorf("X-Date in CST: %s", xDate)
	}
}

// The plan is the endpoint's: /api/coding the Coding Plan's, /api/plan the
// Agent Plan's, in the host's region; pay-as-you-go, another vendor and an
// account have none.
func TestVolcPlanOf(t *testing.T) {
	for _, c := range []struct {
		p                    Provider
		action, plan, region string
	}{
		{Provider{Chat: "https://ark.cn-beijing.volces.com/api/coding/v3"}, "GetCodingPlanUsage", "Coding Plan", "cn-beijing"},
		{Provider{Anthropic: "https://ark.cn-beijing.volces.com/api/coding"}, "GetCodingPlanUsage", "Coding Plan", "cn-beijing"},
		{Provider{Chat: "https://ark.cn-shanghai.volces.com/api/plan/v3"}, "GetAFPUsage", "Agent Plan", "cn-shanghai"},
		{Provider{Chat: "https://ark.ap-southeast.volces.com/api/plan"}, "GetAFPUsage", "Agent Plan", "ap-southeast"},
		{Provider{Chat: "https://ark.cn-beijing.volces.com/api/v3"}, "", "", ""},
		{Provider{Chat: "https://relay.example.com/api/coding/v3"}, "", "", ""},
		{Provider{Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Account: &Account{}}, "", "", ""},
	} {
		action, plan, region, ok := volcPlanOf(&c.p)
		if action != c.action || plan != c.plan || region != c.region || ok != (c.action != "") {
			t.Errorf("%+v: %s %s %s %v", c.p, action, plan, region, ok)
		}
	}
	if !TakesVolcAccessKey(Provider{Chat: "https://ark.cn-beijing.volces.com/api/v3"}) || TakesVolcAccessKey(Provider{Chat: "https://api.deepseek.com/v1"}) {
		t.Error("TakesVolcAccessKey")
	}
}

// GetCodingPlanUsage as pi-ark-usage's fixture has it: Percent used,
// ResetTimestamp in seconds; an unknown level is left out.
func TestVolcReadCodingPlan(t *testing.T) {
	ws := volcReadCodingPlan(json.RawMessage(`{"Status":"ok","UpdateTimestamp":1758000000,"QuotaUsage":[
		{"Level":"session","Percent":10.5,"ResetTimestamp":1758100000},
		{"Level":"weekly","Percent":20.25,"ResetTimestamp":1758200000},
		{"Level":"monthly","Percent":"30.75","ResetTimestamp":1758300000},
		{"Level":"daily","Percent":1}]}`))
	if len(ws) != 3 || ws[0].Name != "5 hours" || ws[0].Used != 10.5 || ws[0].Span != 5*time.Hour || ws[0].ResetsAt == nil || ws[0].ResetsAt.Unix() != 1758100000 ||
		ws[1].Name != "Weekly" || ws[1].Used != 20.25 || ws[2].Name != "Month" || ws[2].Used != 30.75 || ws[2].ResetsAt.Unix() != 1758300000 {
		t.Fatalf("%+v", ws)
	}
	if ws := volcReadCodingPlan(json.RawMessage(`{"QuotaUsage":[]}`)); len(ws) != 0 {
		t.Fatalf("none: %+v", ws)
	}
}

// GetAFPUsage in both forms the tools built on it read: Used of Quota with
// a reset in ms (dsh-ark-quota), and Percent or Used of Total with
// ResetTimestamp (arkcli); a bucket with no quota is not on the plan.
func TestVolcReadAFP(t *testing.T) {
	ws, tier := volcReadAFP(json.RawMessage(`{"AFPFiveHour":{"Quota":100,"Used":42,"ResetTime":1790000000000},
		"AFPDaily":{"Quota":500,"Used":400},"AFPWeekly":{"Quota":0,"Used":5},"AFPMonthly":{"Quota":200,"Used":50}}`))
	if tier != "" || len(ws) != 2 || ws[0].Name != "5 hours" || ws[0].Used != 42 || ws[0].Amount != 42 || ws[0].Limit != 100 ||
		ws[0].ResetsAt == nil || ws[0].ResetsAt.Unix() != 1790000000 || ws[1].Name != "Month" || ws[1].Used != 25 || ws[1].ResetsAt != nil {
		t.Fatalf("Quota form: %+v", ws)
	}
	ws, tier = volcReadAFP(json.RawMessage(`{"Tier":"Pro","AFPFiveHour":{"Percent":12.5,"ResetTimestamp":1790000000},
		"AFPWeekly":{"Used":"30","Total":"120","ResetTime":"2026-10-12T00:00:00Z"}}`))
	if tier != "Pro" || len(ws) != 2 || ws[0].Used != 12.5 || ws[0].ResetsAt.Unix() != 1790000000 ||
		ws[1].Name != "Weekly" || ws[1].Used != 25 || ws[1].ResetsAt.Format(time.RFC3339) != "2026-10-12T00:00:00Z" {
		t.Fatalf("Total form: %+v %q", ws, tier)
	}
}

// GetAgentPlanSeatAFPUsage's reply: the seat's buckets and PlanType as
// the tier; the daily bucket is left out like GetAFPUsage's.
func TestVolcReadSeatAFP(t *testing.T) {
	ws, tier := volcReadSeatAFP(json.RawMessage(`{"SeatAFPUsages":[{"SeatID":"seat-1","PlanType":"large",
		"AFPFiveHour":{"Quota":50000,"Used":269.16,"ResetTime":1797838114000},
		"AFPDaily":{"Quota":250000,"Used":0},
		"AFPWeekly":{"Quota":175000,"Used":278.26,"ResetTime":1798387200000},
		"AFPMonthly":{"Quota":500000,"Used":175841.59,"ResetTime":1799683199000}}]}`))
	if tier != "large" || len(ws) != 3 || ws[0].Name != "5 hours" || ws[0].Amount != 269.16 || ws[0].Limit != 50000 ||
		ws[0].ResetsAt == nil || ws[1].Name != "Weekly" || ws[2].Name != "Month" || ws[2].Used != 35.168318 {
		t.Fatalf("seat form: %+v %q", ws, tier)
	}
	if ws, tier := volcReadSeatAFP(json.RawMessage(`{"SeatAFPUsages":[]}`)); len(ws) != 0 || tier != "" {
		t.Fatalf("no seat: %+v %q", ws, tier)
	}
}

// The Usage page shows a card for each access key and plan, asked of
// open.volcengineapi.com only, signed with the access key and never with
// the plan's key; pay-as-you-go, a provider with no Secret and one
// switched off have none, and a refused access key says what to check.
func TestVolcPlanQuotas(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	secrets := map[string]string{"AK1": "SK1", "AKbad": "SKwrong", "AKteam": "SKteam"}
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		action := r.URL.Query().Get("Action")
		wantBody := "{}"
		switch action {
		case "GetSeatInfo":
			wantBody = `{"ProjectName":"default","Scene":"agent_plan_enterprise"}`
		case "GetAgentPlanSeatAFPUsage":
			wantBody = `{"SeatIDs":["seat-1"]}`
		}
		if r.Header.Get("X-Host") != "open.volcengineapi.com" || r.Method != http.MethodPost || r.URL.Path != "/" || string(body) != wantBody {
			t.Errorf("asked %s %s%s with %q", r.Method, r.Header.Get("X-Host"), r.URL, body)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		auth := r.Header.Get("Authorization")
		if strings.Contains(auth, "ark-k") {
			t.Errorf("the plan's key was sent: %s", auth)
		}
		// Credential=<ak>/<date>/<region>/ark/request
		cred, _, _ := strings.Cut(strings.TrimPrefix(auth, "HMAC-SHA256 Credential="), ",")
		parts := strings.Split(cred, "/")
		if len(parts) != 5 {
			t.Errorf("Authorization %q", auth)
			return
		}
		ak, region := parts[0], parts[2]
		xDate, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Date"))
		want, _, _ := volcSign(ak, secrets[ak], region, r.URL.Query(), body, xDate)
		if ak == "AKbad" || auth != want || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"ResponseMetadata":{"Action":"`+action+`","Error":{"Code":"SignatureDoesNotMatch","Message":"The request signature we calculated does not match"}}}`)
			return
		}
		mu.Lock()
		asked[ak+" "+region+" "+action]++
		mu.Unlock()
		switch action {
		case "GetCodingPlanUsage":
			io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r1"},"Result":{"Status":"ok","QuotaUsage":[{"Level":"session","Percent":10.5,"ResetTimestamp":1758100000},{"Level":"weekly","Percent":20.25,"ResetTimestamp":1758200000},{"Level":"monthly","Percent":30.75,"ResetTimestamp":1758300000}]}}`)
		case "GetSeatInfo":
			if ak == "AKteam" {
				io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r3"},"Result":{"SeatID":"seat-1","BizInfo":"large","ApiKey":"ark-team","Scene":"agent_plan_enterprise"}}`)
			} else {
				io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r3"},"Result":{}}`)
			}
		case "GetAgentPlanSeatAFPUsage":
			io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r4"},"Result":{"SeatAFPUsages":[{"SeatID":"seat-1","PlanType":"large","AFPFiveHour":{"Quota":50000,"Used":269.1618,"ResetTime":1797838114000},"AFPDaily":{"Quota":250000,"Used":0},"AFPWeekly":{"Quota":175000,"Used":278.2643,"ResetTime":1798387200000},"AFPMonthly":{"Quota":500000,"Used":175841.5867,"ResetTime":1799683199000}}]}}`)
		case "GetAFPUsage":
			io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r2"},"Result":{"Tier":"Lite","AFPFiveHour":{"Quota":100,"Used":42},"AFPWeekly":{"Quota":400,"Used":100},"AFPMonthly":{"Quota":0,"Used":0}}}`)
		default:
			t.Errorf("action %q", action)
		}
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)

	for _, p := range []Provider{
		{ID: "volcengine", Name: "Volcengine Ark", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Key: "ark-k", AccessKeyID: "AK1", SecretAccessKey: "SK1"},
		// the same access key's Coding Plan again: one card
		{ID: "volc-copy", Name: "Ark copy", Anthropic: "https://ark.cn-beijing.volces.com/api/coding", Key: "ark-k", AccessKeyID: "AK1", SecretAccessKey: "SK1"},
		{ID: "volc-agent", Name: "Ark Agent", Chat: "https://ark.cn-shanghai.volces.com/api/plan/v3", Key: "ark-k", AccessKeyID: "AK1", SecretAccessKey: "SK1"},
		{ID: "volc-payg", Name: "Ark API", Chat: "https://ark.cn-beijing.volces.com/api/v3", Key: "ark-k", AccessKeyID: "AK1", SecretAccessKey: "SK1"},
		{ID: "volc-nosecret", Name: "Ark half", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: "ark-k", AccessKeyID: "AK2"},
		{ID: "volc-off", Name: "Ark off", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: "ark-k", AccessKeyID: "AK3", SecretAccessKey: "SK3", Off: true},
		{ID: "volc-bad", Name: "Ark bad", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Key: "ark-k", AccessKeyID: "AKbad", SecretAccessKey: "SKwrong"},
		{ID: "volc-team", Name: "Ark Team", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: "ark-team", AccessKeyID: "AKteam", SecretAccessKey: "SKteam"},
		// the same access key as volc-team, another key of the account:
		// not the seat's, so it reads the individual plan
		{ID: "volc-mixed", Name: "Ark Mixed", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3", Key: "ark-personal", AccessKeyID: "AKteam", SecretAccessKey: "SKteam"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]SubscriptionQuota{}
	for _, q := range PlanQuotas(context.Background()) {
		if q.Plan != "" && strings.HasPrefix(q.Provider, "volc") {
			got[q.Provider] = q
		}
	}
	if len(got) != 5 {
		t.Fatalf("cards: %+v", got)
	}
	coding, ok := got["volcengine"]
	if !ok {
		coding = got["volc-copy"]
	}
	if coding.Plan != "Coding Plan" || coding.Error != "" || len(coding.Windows) != 3 || coding.Windows[0].Name != "5 hours" || coding.Windows[0].Used != 10.5 ||
		coding.Windows[2].Name != "Month" || coding.Windows[2].ResetsAt.Unix() != 1758300000 {
		t.Errorf("Coding Plan: %+v", coding)
	}
	if q := got["volc-agent"]; q.Plan != "Agent Plan Lite" || q.Error != "" || len(q.Windows) != 2 || q.Windows[0].Used != 42 || q.Windows[1].Name != "Weekly" || q.Windows[1].Used != 25 {
		t.Errorf("Agent Plan: %+v", q)
	}
	if q := got["volc-bad"]; len(q.Windows) != 0 || !strings.Contains(q.Error, "SignatureDoesNotMatch") || !strings.Contains(q.Error, "AccessKey ID and Secret") {
		t.Errorf("refused: %+v", q)
	}
	if q := got["volc-team"]; q.Plan != "Agent Plan large" || q.Error != "" || len(q.Windows) != 3 ||
		q.Windows[0].Name != "5 hours" || q.Windows[0].Limit != 50000 || q.Windows[0].ResetsAt == nil ||
		q.Windows[2].Name != "Month" || q.Windows[2].Amount != 175841.5867 || q.Windows[2].Limit != 500000 {
		t.Errorf("Team Agent Plan: %+v", q)
	}
	if q := got["volc-mixed"]; q.Plan != "Agent Plan Lite" || q.Error != "" || len(q.Windows) != 2 || q.Windows[0].Used != 42 {
		t.Errorf("Mixed account, individual key: %+v", q)
	}
	if asked["AK1 cn-beijing GetCodingPlanUsage"] != 1 || asked["AK1 cn-shanghai GetAFPUsage"] != 1 ||
		asked["AK1 cn-shanghai GetSeatInfo"] != 1 || asked["AKteam cn-beijing GetSeatInfo"] != 1 ||
		asked["AKteam cn-beijing GetAgentPlanSeatAFPUsage"] != 1 || asked["AKteam cn-beijing GetAFPUsage"] != 1 ||
		len(asked) != 6 {
		t.Errorf("asked: %v", asked)
	}
}

// One provider holding two keys of one account: the seat's key and
// another key, both with the account's access key (KeyAccessKeys). The
// seat's key reads the team seat, the other the individual plan: two
// cards, not one account collapsed into one read. Each card's kept
// reading is read back for its own key, and a failed seat read keeps the
// seat's last reading rather than falling back to the individual plan.
func TestVolcPlanQuotasSeatAndPersonalKeys(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	var mu sync.Mutex
	seatInfoFails, seatUsageFails, afpFails := false, false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		action := r.URL.Query().Get("Action")
		mu.Lock()
		si, su, af := seatInfoFails, seatUsageFails, afpFails
		mu.Unlock()
		switch action {
		case "GetSeatInfo":
			if string(body) != `{"ProjectName":"default","Scene":"agent_plan_enterprise"}` {
				t.Errorf("GetSeatInfo body %q", body)
			}
			if si {
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, `{"ResponseMetadata":{"Error":{"Code":"ServiceUnavailable","Message":"try later"}}}`)
				return
			}
			io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r1"},"Result":{"SeatID":"seat-1","BizInfo":"large","ApiKey":"ark-seat"}}`)
		case "GetAgentPlanSeatAFPUsage":
			if su {
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, `{"ResponseMetadata":{"Error":{"Code":"ServiceUnavailable","Message":"try later"}}}`)
				return
			}
			io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r2"},"Result":{"SeatAFPUsages":[{"SeatID":"seat-1","PlanType":"large","AFPFiveHour":{"Quota":50000,"Used":100},"AFPWeekly":{"Quota":175000,"Used":200},"AFPMonthly":{"Quota":500000,"Used":300}}]}}`)
		case "GetAFPUsage":
			if af {
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, `{"ResponseMetadata":{"Error":{"Code":"ServiceUnavailable","Message":"try later"}}}`)
				return
			}
			io.WriteString(w, `{"ResponseMetadata":{"RequestId":"r3"},"Result":{"Tier":"Lite","AFPFiveHour":{"Quota":100,"Used":42},"AFPWeekly":{"Quota":400,"Used":100}}}`)
		default:
			t.Errorf("action %q", action)
		}
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)
	ak := KeyAccessKey{ID: "AK1", Secret: "SK1"}
	if err := Save(Provider{
		ID: "volc-both", Name: "Ark Both", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3",
		Key: "ark-seat", Keys: []KeyAccount{{Name: "Personal", Key: "ark-personal"}},
		KeyAccessKeys: map[string]KeyAccessKey{KeyID("ark-seat"): ak, KeyID("ark-personal"): ak},
	}); err != nil {
		t.Fatal(err)
	}
	cards := func() map[string]SubscriptionQuota {
		out := map[string]SubscriptionQuota{}
		for _, q := range PlanQuotas(context.Background()) {
			if q.Provider == "volc-both" {
				out[q.Plan] = q
			}
		}
		return out
	}
	reload := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	got := cards()
	if len(got) != 2 {
		t.Fatalf("cards: %+v", got)
	}
	if q, ok := got["Agent Plan large"]; !ok || len(q.Windows) != 3 || q.Windows[0].Used != 0.2 {
		t.Errorf("seat card: %+v", q)
	}
	if q, ok := got["Agent Plan Lite"]; !ok || len(q.Windows) != 2 || q.Windows[0].Used != 42 {
		t.Errorf("personal card: %+v", q)
	}

	// read back from disk: each key finds its own card's reading
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	p, _ := Find("volc-both")
	seatKey, personalKey := *p, *p
	seatKey.Key, personalKey.Key = "ark-seat", "ark-personal"
	if a := lastKeyAllowance(seatKey); len(a) != 3 || a[0].Used != 0.2 {
		t.Errorf("seat key's last allowance: %+v", a)
	}
	if a := lastKeyAllowance(personalKey); len(a) != 2 || a[0].Used != 42 {
		t.Errorf("personal key's last allowance: %+v", a)
	}

	// the seat's usage unreadable: its card keeps the seat's last reading,
	// not the individual plan's
	mu.Lock()
	seatUsageFails = true
	mu.Unlock()
	forgetPlanQuotas()
	if q := cards()["Agent Plan large"]; len(q.Windows) != 3 || q.Windows[0].Used != 0.2 {
		t.Errorf("seat card when its usage fails: %+v", q)
	}

	// first refresh, no reading kept yet: a read that cannot tell which
	// plan a key is on leaves that key's windows unknown, never another's
	clear := func() {
		os.Remove(lastQuotasPath())
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
		forgetPlanQuotas()
	}
	all := func() []SubscriptionQuota {
		var out []SubscriptionQuota
		for _, q := range PlanQuotas(context.Background()) {
			if q.Provider == "volc-both" {
				out = append(out, q)
			}
		}
		return out
	}

	// the seat itself unreadable
	mu.Lock()
	seatInfoFails, seatUsageFails, afpFails = true, false, false
	mu.Unlock()
	clear()
	if cs := all(); len(cs) != 2 || len(cs[0].Windows) != 0 || len(cs[1].Windows) != 0 || cs[0].Error == "" || cs[1].Error == "" {
		t.Errorf("GetSeatInfo 503, no history: %+v", cs)
	}
	if a := lastKeyAllowance(seatKey); len(a) != 0 {
		t.Errorf("seat key's last allowance when the seat is unknown: %+v", a)
	}
	if a := lastKeyAllowance(personalKey); len(a) != 0 {
		t.Errorf("personal key's last allowance when the seat is unknown: %+v", a)
	}
	reload()
	if a, b := lastKeyAllowance(seatKey), lastKeyAllowance(personalKey); len(a) != 0 || len(b) != 0 {
		t.Errorf("reloaded from disk when the seat is unknown: %d %d", len(a), len(b))
	}

	// the seat's usage unreadable
	mu.Lock()
	seatInfoFails, seatUsageFails, afpFails = false, true, false
	mu.Unlock()
	clear()
	cs := all()
	if len(cs) != 2 {
		t.Fatalf("GetAgentPlanSeatAFPUsage 503, no history: %+v", cs)
	}
	for _, q := range cs {
		switch q.Plan {
		case "Agent Plan":
			if len(q.Windows) != 0 || q.Error == "" {
				t.Errorf("seat key's card: %+v", q)
			}
		case "Agent Plan Lite":
			if len(q.Windows) != 2 || q.Windows[0].Used != 42 {
				t.Errorf("personal key's card: %+v", q)
			}
		default:
			t.Errorf("unexpected card: %+v", q)
		}
	}
	if a := lastKeyAllowance(seatKey); len(a) != 0 {
		t.Errorf("seat key's last allowance when its usage is unreadable: %+v", a)
	}
	if a := lastKeyAllowance(personalKey); len(a) != 2 || a[0].Used != 42 {
		t.Errorf("personal key's last allowance: %+v", a)
	}
	reload()
	if a, b := lastKeyAllowance(seatKey), lastKeyAllowance(personalKey); len(a) != 0 || len(b) != 2 || b[0].Used != 42 {
		t.Errorf("reloaded from disk when the seat's usage is unreadable: %d %+v", len(a), b)
	}

	// the individual plan unreadable
	mu.Lock()
	seatInfoFails, seatUsageFails, afpFails = false, false, true
	mu.Unlock()
	clear()
	cs = all()
	if len(cs) != 2 {
		t.Fatalf("GetAFPUsage 503, no history: %+v", cs)
	}
	for _, q := range cs {
		switch q.Plan {
		case "Agent Plan large":
			if len(q.Windows) != 3 || q.Windows[0].Used != 0.2 {
				t.Errorf("seat key's card: %+v", q)
			}
		default:
			if len(q.Windows) != 0 || q.Error == "" {
				t.Errorf("personal key's card: %+v", q)
			}
		}
	}
	if a := lastKeyAllowance(seatKey); len(a) != 3 || a[0].Used != 0.2 {
		t.Errorf("seat key's last allowance: %+v", a)
	}
	if a := lastKeyAllowance(personalKey); len(a) != 0 {
		t.Errorf("personal key's last allowance when its plan is unreadable: %+v", a)
	}
	reload()
	if a, b := lastKeyAllowance(seatKey), lastKeyAllowance(personalKey); len(a) != 3 || a[0].Used != 0.2 || len(b) != 0 {
		t.Errorf("reloaded from disk when the individual plan is unreadable: %+v %d", a, len(b))
	}
}

// GetSeatInfo refused is not GetSeatInfo failing: an access key that may
// read its usage but not ask for a seat keeps the one card it had before
// seats were read, while a failure that passes says nothing of the plan.
func TestVolcSeatInfoRefused(t *testing.T) {
	const key = "0a1b2c3d-4e5f-6071-8293-a4b5c6d7e8f9"
	for _, c := range []struct {
		name    string
		status  int
		body    string
		refused bool
	}{
		{"access denied", 403, `{"ResponseMetadata":{"Error":{"Code":"AccessDenied","Message":"not authorized to perform ark:GetSeatInfo"}}}`, true},
		{"no such seat", 404, `{"ResponseMetadata":{"Error":{"Code":"NotFound.Seat","Message":"no seat"}}}`, true},
		{"refused in a 200", 200, `{"ResponseMetadata":{"Error":{"Code":"AccessDenied","Message":"no"}}}`, true},
		{"refused without a word", 400, `{}`, true},
		{"too many requests", 429, `{"ResponseMetadata":{"Error":{"Code":"AccountFlowLimitExceeded","Message":"slow down"}}}`, false},
		{"unavailable", 503, `{"ResponseMetadata":{"Error":{"Code":"ServiceUnavailable","Message":"try later"}}}`, false},
		{"unavailable in a 200", 200, `{"ResponseMetadata":{"Error":{"Code":"InternalError","Message":"try later"}}}`, false},
		{"another form", 200, `{"ResponseMetadata":{},"Result":{"SeatID":7,"ApiKey":"` + key + `"}}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// its own, so that no case is shown what another one read
			id := "volc-" + strings.ReplaceAll(c.name, " ", "-")
			// Windows' home is USERPROFILE's
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			var usage atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch action := r.URL.Query().Get("Action"); action {
				case "GetSeatInfo":
					w.WriteHeader(c.status)
					io.WriteString(w, c.body)
				case "GetAFPUsage":
					usage.Add(1)
					io.WriteString(w, `{"ResponseMetadata":{},"Result":{"Tier":"Lite","AFPFiveHour":{"Quota":100,"Used":42}}}`)
				default:
					t.Errorf("action %q", action)
				}
			}))
			defer srv.Close()
			old := http.DefaultClient.Transport
			http.DefaultClient.Transport = rewrite{srv}
			t.Cleanup(func() { http.DefaultClient.Transport = old })
			forgetPlanQuotas()
			t.Cleanup(forgetPlanQuotas)
			// two keys of the one access key: one account, one plan
			ak := KeyAccessKey{ID: "AK1", Secret: "SK1"}
			if err := Save(Provider{
				ID: id, Name: "Ark", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3",
				Key: "ark-one", Keys: []KeyAccount{{Name: "Two", Key: "ark-two"}},
				KeyAccessKeys: map[string]KeyAccessKey{KeyID("ark-one"): ak, KeyID("ark-two"): ak},
			}); err != nil {
				t.Fatal(err)
			}
			var cs []SubscriptionQuota
			for _, q := range PlanQuotas(context.Background()) {
				if q.Provider == id {
					cs = append(cs, q)
				}
			}
			if len(cs) == 0 {
				t.Fatal("no card")
			}
			if c.refused {
				if len(cs) != 1 || usage.Load() != 1 {
					t.Errorf("%d cards of one account, its usage read %d times", len(cs), usage.Load())
				}
				if q := cs[0]; q.Error != "" || q.Plan != "Agent Plan Lite" || len(q.Windows) != 1 || q.Windows[0].Used != 42 {
					t.Errorf("card: %+v", q)
				}
				return
			}
			for _, q := range cs {
				if q.Error == "" || len(q.Windows) != 0 || strings.Contains(q.Error, key) {
					t.Errorf("card: %+v", q)
				}
			}
			if usage.Load() != 0 {
				t.Errorf("the account's own plan read %d times for a key of a plan not known", usage.Load())
			}
		})
	}
}
