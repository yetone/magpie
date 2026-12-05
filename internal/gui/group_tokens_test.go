package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A group's card draws its tokens a day over two weeks: the input and
// output of the calls that asked for it, on the day each was made; a try
// handed on, a call of no tokens and a model asked for by name are in no
// group's, and a call before the two weeks is in none of the days.
func TestGroupTokens(t *testing.T) {
	savingsFixture(t)
	groupTokensRead.Lock()
	groupTokensRead.out = nil
	groupTokensRead.Unlock()
	t.Cleanup(func() { groupTokensRead.Lock(); groupTokensRead.out = nil; groupTokensRead.Unlock() })
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/groups", nil))
	var got groupTokens
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	now := time.Now()
	if len(got.Days) != groupTokenDays || got.Days[groupTokenDays-1] != now.Format(time.DateOnly) {
		t.Fatalf("days: %v", got.Days)
	}
	// the fixture's calls are an hour ago, and one eight days before that
	recent := slices.Index(got.Days, now.Add(-time.Hour).Format(time.DateOnly))
	older := slices.Index(got.Days, now.AddDate(0, 0, -8).Format(time.DateOnly))
	if recent < 0 || older < 0 {
		t.Fatalf("days %v miss the fixture's", got.Days)
	}
	want := map[string]map[int]int64{
		// 1M+100k on cheap, 100k+10k on dear, 1M on odd; 9M eight days ago
		"mix":  {recent: 2_210_000, older: 9_000_000},
		"solo": {recent: 1_000_000},
	}
	if len(got.Groups) != len(want) {
		t.Fatalf("groups: %v", got.Groups)
	}
	for id, days := range want {
		g := got.Groups[id]
		if len(g) != groupTokenDays {
			t.Fatalf("%s: %v", id, g)
		}
		for i, n := range g {
			if n != days[i] {
				t.Fatalf("%s day %d (%s): %d, want %d (%v)", id, i, got.Days[i], n, days[i], g)
			}
		}
	}
}

// chen on Discord: two groups whose members share the same WorkBuddy and
// WorkBuddy AI accounts, one of MiniMax-M4 (~500 credits a million
// tokens) and one of DeepSeek V4.1 Flash (~120), were told the same
// tokens left, since a window's whole was its accounts' routed tokens
// over the share used, whatever model the group sends. Each group now
// gets what a token of its own models costs on each provider, from what
// the calls said they cost in credits: the dear group's tokens dear, the
// cheap one's cheap; a group of both weighs them by its own tokens, and
// one that sent nothing yet weighs them alike. A model fewer than three
// calls priced, and a call that said no credits, tell no price.
func TestGroupTokenRates(t *testing.T) {
	sandboxHome(t)
	groupTokensRead.Lock()
	groupTokensRead.out = nil
	groupTokensRead.Unlock()
	t.Cleanup(func() { groupTokensRead.Lock(); groupTokensRead.out = nil; groupTokensRead.Unlock() })
	const m4, flash, rare = "minimax-m4", "deepseek-v4.1-flash", "glm-5"
	noCards(t)
	for _, id := range []string{"wb", "wbai", "thin", "plain"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{m4, flash, rare}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for _, body := range []string{
		`{"id":"dear","name":"Dear","members":["wb/minimax-m4","wbai/minimax-m4"]}`,
		`{"id":"cheap","name":"Cheap","members":["wb/deepseek-v4.1-flash","wbai/deepseek-v4.1-flash"]}`,
		`{"id":"both","name":"Both","members":["wb/minimax-m4","wb/deepseek-v4.1-flash","wb/glm-5"]}`,
		`{"id":"new","name":"New","members":["wb/minimax-m4","wb/deepseek-v4.1-flash"]}`,
		// none of its models priced: wb's average, thin's too few, plain's none
		`{"id":"rare","name":"Rare","members":["wb/glm-5","thin/glm-5","plain/glm-5"]}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	credits := func(c float64) *float64 { return &c }
	now := time.Now()
	for _, r := range []usage.Record{
		// M4 on WorkBuddy: 520 credits over 1M tokens, in four calls
		{Requested: "group/dear", Provider: "wb", Model: m4, Input: 200_000, Output: 50_000, Credits: credits(130)},
		{Requested: "group/dear", Provider: "wb", Model: m4, Input: 200_000, Output: 50_000, Credits: credits(130)},
		{Requested: "group/dear", Provider: "wb", Model: m4, Input: 200_000, Output: 50_000, Credits: credits(130)},
		{Requested: "group/both", Provider: "wb", Model: m4, Input: 200_000, Output: 50_000, Credits: credits(130)},
		// Flash on WorkBuddy: 120 credits over 1M, three calls, one asked by name
		{Requested: "group/cheap", Provider: "wb", Model: flash, Input: 400_000, Output: 100_000, Credits: credits(60)},
		{Requested: "group/both", Provider: "wb", Model: flash, Input: 200_000, Output: 50_000, Credits: credits(30)},
		{Requested: "wb/" + flash, Provider: "wb", Model: flash, Input: 200_000, Output: 50_000, Credits: credits(30)},
		// said nothing of credits, failed, or handed on: no price
		{Requested: "group/cheap", Provider: "wb", Model: flash, Input: 1_000_000, Output: 1_000_000},
		{Requested: "group/cheap", Provider: "wb", Model: flash, Input: 1_000_000, Credits: credits(9999), Status: 500},
		{Requested: "group/cheap", Provider: "wb", Model: flash, Input: 1_000_000, Credits: credits(9999), HandedOn: true},
		// M4 on WorkBuddy AI, 480 a million; Flash there 160
		{Requested: "group/dear", Provider: "wbai", Model: m4, Input: 400_000, Output: 100_000, Credits: credits(240)},
		{Requested: "group/dear", Provider: "wbai", Model: m4, Input: 400_000, Output: 100_000, Credits: credits(240)},
		{Requested: "group/dear", Provider: "wbai", Model: m4, Input: 400_000, Output: 100_000, Credits: credits(240)},
		{Requested: "group/cheap", Provider: "wbai", Model: flash, Input: 400_000, Output: 100_000, Credits: credits(80)},
		{Requested: "group/cheap", Provider: "wbai", Model: flash, Input: 400_000, Output: 100_000, Credits: credits(80)},
		{Requested: "group/cheap", Provider: "wbai", Model: flash, Input: 400_000, Output: 100_000, Credits: credits(80)},
		// GLM-5 priced twice only: too few to tell
		{Requested: "group/both", Provider: "wb", Model: rare, Input: 5_000_000, Credits: credits(50)},
		{Requested: "group/both", Provider: "wb", Model: rare, Input: 5_000_000, Credits: credits(50)},
		// thin: two calls said a price, of another model
		{Requested: "thin/" + m4, Provider: "thin", Model: m4, Input: 1_000_000, Credits: credits(500)},
		{Requested: "thin/" + m4, Provider: "thin", Model: m4, Input: 1_000_000, Credits: credits(500)},
		// plain: its calls say no price at all
		{Requested: "plain/" + m4, Provider: "plain", Model: m4, Input: 1_000_000},
		{Requested: "plain/" + m4, Provider: "plain", Model: m4, Input: 1_000_000},
		{Requested: "plain/" + m4, Provider: "plain", Model: m4, Input: 1_000_000},
	} {
		r.Time = now.Add(-time.Hour)
		if r.Status == 0 {
			r.Status = 200
		}
		usage.Append(r)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/groups", nil))
	var got groupTokens
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
	for _, c := range []struct {
		group, prov string
		perM        float64
		models      []string
		byUse       bool
		calls       int
	}{
		{"dear", "wb", 520, []string{m4}, true, 4},
		{"dear", "wbai", 480, []string{m4}, true, 3},
		{"cheap", "wb", 120, []string{flash}, true, 3},
		{"cheap", "wbai", 160, []string{flash}, true, 3},
		// 250k of M4 and 250k of Flash (GLM-5 has no price): half each
		{"both", "wb", (520 + 120) / 2.0, []string{m4, flash}, true, 7},
		// nothing sent yet: each alike
		{"new", "wb", (520 + 120) / 2.0, []string{m4, flash}, false, 7},
	} {
		r, ok := got.Rates[c.group][c.prov]
		if !ok || !near(r.PerM, c.perM) || !slices.Equal(r.Models, c.models) || r.ByUse != c.byUse || r.Calls != c.calls {
			t.Errorf("%s on %s: %+v (%v), want %v a million of %v by use %v from %d calls", c.group, c.prov, r, ok, c.perM, c.models, c.byUse, c.calls)
		}
	}
	// chen in #help: a group whose models no call priced is told at the
	// provider's average, never from what magpie routed: wb's every
	// priced call, 740 credits over 12M tokens in 9 calls
	if r, ok := got.Rates["rare"]["wb"]; !ok || !r.Average || !near(r.PerM, 740/12.0) || r.Calls != 9 || !slices.Equal(r.Models, []string{rare}) {
		t.Errorf("rare on wb: %+v (%v), want the average 61.67 of 9 calls", r, ok)
	}
	// two calls said a price on thin: too few, said, no price
	if r, ok := got.Rates["rare"]["thin"]; !ok || !r.Average || r.PerM != 0 || r.Calls != 2 {
		t.Errorf("rare on thin: %+v (%v), want no price from 2 calls", r, ok)
	}
	// plain's calls price nothing: not a provider of credits, no rate
	if r, ok := got.Rates["rare"]["plain"]; ok {
		t.Errorf("rare on plain: %+v, want none", r)
	}
	// a group with a priced model is never the average
	if got.Rates["both"]["wb"].Average {
		t.Errorf("both on wb: %+v", got.Rates["both"]["wb"])
	}
	if _, ok := got.Rates["new"]["wbai"]; ok {
		t.Errorf("new has no member on wbai: %+v", got.Rates["new"])
	}
	// the dear group's tokens cost over four times the cheap one's: on
	// 2,900 credits left, ~5.6M tokens against ~24M
	if d, c := got.Rates["dear"]["wb"].PerM, got.Rates["cheap"]["wb"].PerM; !(d > 4*c) {
		t.Errorf("dear %v, cheap %v a million", d, c)
	}
}

// chen on Discord: a plan whose vendor tells only a share used has its
// whole in money at API prices (usage.WindowSpend), and the card turns
// it into a group's tokens by what a million of the group's tokens cost
// on it at those prices, from the calls' own mix of input and output.
func TestGroupTokenCosts(t *testing.T) {
	sandboxHome(t)
	noCards(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"anthropic":{"id":"anthropic","models":{
	  "claude-opus-4-7":{"id":"claude-opus-4-7","cost":{"input":5,"output":25}},
	  "claude-sonnet-4-6":{"id":"claude-sonnet-4-6","cost":{"input":3,"output":15}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	groupTokensRead.Lock()
	groupTokensRead.out = nil
	groupTokensRead.Unlock()
	t.Cleanup(func() { groupTokensRead.Lock(); groupTokensRead.out = nil; groupTokensRead.Unlock() })
	const opus, sonnet, nameless = "claude-opus-4-7", "claude-sonnet-4-6", "house-model-1"
	if err := provider.Save(provider.Provider{ID: "oc", Name: "oc", Key: "koc", Chat: "http://127.0.0.1:1/v1", Models: []string{opus, sonnet, nameless}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for _, body := range []string{
		`{"id":"dear","name":"Dear","members":["oc/claude-opus-4-7"]}`,
		`{"id":"mixed","name":"Mixed","members":["oc/claude-opus-4-7","oc/claude-sonnet-4-6","oc/house-model-1"]}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	now := time.Now()
	for _, r := range []usage.Record{
		// Opus: 100k in and 20k out is 0.5 + 0.5, three times: 1 over 120k
		{Requested: "group/dear", Model: opus, Input: 100_000, Output: 20_000},
		{Requested: "group/dear", Model: opus, Input: 100_000, Output: 20_000},
		{Requested: "group/mixed", Model: opus, Input: 100_000, Output: 20_000},
		// Sonnet: 100k in and 100k out is 0.3 + 1.5 = 1.8 over 200k, three times
		{Requested: "group/mixed", Model: sonnet, Input: 100_000, Output: 100_000},
		{Requested: "group/mixed", Model: sonnet, Input: 100_000, Output: 100_000},
		{Requested: "group/mixed", Model: sonnet, Input: 100_000, Output: 100_000},
		// no price known: in no one's cost
		{Requested: "group/mixed", Model: nameless, Input: 100_000, Output: 100_000},
		{Requested: "group/mixed", Model: nameless, Input: 100_000, Output: 100_000},
		{Requested: "group/mixed", Model: nameless, Input: 100_000, Output: 100_000},
		// failed: in no one's cost
		{Requested: "group/dear", Model: opus, Input: 5_000_000, Status: 500},
	} {
		r.Time, r.Provider = now.Add(-time.Hour), "oc"
		if r.Status == 0 {
			r.Status = 200
		}
		usage.Append(r)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/groups", nil))
	var got groupTokens
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
	opusM, sonnetM := 3.0/360_000*1e6, 5.4/600_000*1e6
	if c := got.Costs["dear"]["oc"]; !near(c.PerM, opusM) || !slices.Equal(c.Models, []string{opus}) || c.Calls != 3 {
		t.Errorf("dear: %+v, want %v a million", c, opusM)
	}
	// 120k of Opus, 600k of Sonnet by the group's own use
	want := (opusM*120_000 + sonnetM*600_000) / 720_000
	if c := got.Costs["mixed"]["oc"]; !near(c.PerM, want) || !slices.Equal(c.Models, []string{sonnet, opus}) || c.Calls != 6 {
		t.Errorf("mixed: %+v, want %v a million", c, want)
	}
	if len(got.Rates) != 0 {
		t.Errorf("no call said its credits: %+v", got.Rates)
	}
}

// noCards keeps creditStarts off this computer's cards: no cycle start is
// known, so every price is the groupTokenDays days'.
func noCards(t *testing.T) {
	was := creditCards
	creditCards = func(time.Time) []provider.SubscriptionQuota { return nil }
	t.Cleanup(func() { creditCards = was })
}

// chen in #help: a price is read from the calls since the account's
// credit window began this cycle, as the vendor charges now, and from
// the 14 days only when that start isn't known or too few calls since
// it said a price.
func TestGroupTokenRatesFromCycle(t *testing.T) {
	sandboxHome(t)
	groupTokensRead.Lock()
	groupTokensRead.out = nil
	groupTokensRead.Unlock()
	t.Cleanup(func() { groupTokensRead.Lock(); groupTokensRead.out = nil; groupTokensRead.Unlock() })
	const m4 = "minimax-m4"
	for _, id := range []string{"wb", "wbai", "wbm"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{m4}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(`{"id":"m","name":"M","members":["wb/minimax-m4","wbai/minimax-m4","wbm/minimax-m4"]}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	now := time.Now()
	day := 24 * time.Hour
	at := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	card := func(prov, user string, w provider.QuotaWindow) provider.SubscriptionQuota {
		return provider.SubscriptionQuota{Provider: prov, User: user, Windows: []provider.QuotaWindow{w}}
	}
	cards := []provider.SubscriptionQuota{
		// wb's a@ began 5 days ago, by its start; b@ has no card
		card("wb", "a@example.com", provider.QuotaWindow{Name: "Total credits", Unit: "credits", Limit: 6000, StartsAt: at(5 * day)}),
		// an aside window and one not in credits say nothing
		card("wb", "z@example.com", provider.QuotaWindow{Name: "Extra credits", Unit: "credits", Limit: 6000, StartsAt: at(1 * day), Aside: true}),
		// wbai's began 5 days ago, by its reset and span
		card("wbai", "a@example.com", provider.QuotaWindow{Name: "Credits", Unit: "credits", Limit: 3000, ResetsAt: func() *time.Time { t := now.Add(25 * day); return &t }(), Span: 30 * day}),
		// wbm's month began 20 days ago, before the 14 days
		card("wbm", "a@example.com", provider.QuotaWindow{Name: "Credits", Unit: "credits", Limit: 3000, StartsAt: at(20 * day)}),
	}
	was := creditCards
	creditCards = func(time.Time) []provider.SubscriptionQuota { return cards }
	t.Cleanup(func() { creditCards = was })
	credits := func(c float64) *float64 { return &c }
	call := func(prov, user string, ago time.Duration, c float64) usage.Record {
		return usage.Record{Requested: "group/m", Provider: prov, ProviderAccount: user, Model: m4, Input: 1_000_000, Credits: credits(c), Time: now.Add(-ago), Status: 200}
	}
	for _, r := range []usage.Record{
		// wb: 1,000 a million 10 days ago, 500 since its cycle began; b@'s
		// calls go by the provider's start
		call("wb", "a@example.com", 10*day, 1000), call("wb", "a@example.com", 10*day, 1000), call("wb", "a@example.com", 10*day, 1000),
		call("wb", "b@example.com", 10*day, 1000),
		call("wb", "A@example.com", 2*day, 500), call("wb", "a@example.com", 2*day, 500), call("wb", "a@example.com", 2*day, 500),
		call("wb", "b@example.com", 2*day, 500),
		// wbai: only two since its start, too few: the 14 days', 4,000 over 5M
		call("wbai", "a@example.com", 10*day, 1000), call("wbai", "a@example.com", 10*day, 1000), call("wbai", "a@example.com", 10*day, 1000),
		call("wbai", "a@example.com", 2*day, 500), call("wbai", "a@example.com", 2*day, 500),
		// wbm: all before the 14 days, in its month
		call("wbm", "a@example.com", 18*day, 600), call("wbm", "a@example.com", 18*day, 600), call("wbm", "a@example.com", 18*day, 600),
		// before wbm's month began: not read
		call("wbm", "a@example.com", 25*day, 9000),
	} {
		usage.Append(r)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/groups", nil))
	var got groupTokens
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
	for _, c := range []struct {
		prov  string
		perM  float64
		calls int
	}{
		{"wb", 500, 4},
		{"wbai", 800, 5},
		{"wbm", 600, 3},
	} {
		if r, ok := got.Rates["m"][c.prov]; !ok || !near(r.PerM, c.perM) || r.Calls != c.calls {
			t.Errorf("m on %s: %+v (%v), want %v a million from %d calls", c.prov, r, ok, c.perM, c.calls)
		}
	}
}

func TestCreditStarts(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	got := creditStarts([]provider.SubscriptionQuota{
		{Provider: "wb", User: "A@example.com", Windows: []provider.QuotaWindow{
			{Name: "Credits", Unit: "credits", Limit: 1000, StartsAt: at(9 * time.Hour), Aside: true},
			{Name: "Total credits", Unit: "credits", Limit: 6000, StartsAt: at(48 * time.Hour)},
			{Name: "Weekly", Unit: "tokens", Limit: 6000, StartsAt: at(time.Hour)},
		}},
		{Provider: "wb", User: "b@example.com", Windows: []provider.QuotaWindow{{Name: "Credits", Unit: "积分", Limit: 10, StartsAt: at(72 * time.Hour)}}},
		{Provider: "wb", User: "c@example.com", Error: "sign-in expired", Windows: []provider.QuotaWindow{{Name: "Credits", Unit: "credits", Limit: 10, StartsAt: at(500 * time.Hour)}}},
		{Provider: "wb", User: "d@example.com", Windows: []provider.QuotaWindow{{Name: "Credits", Unit: "credits", Limit: 10, StartsAt: func() *time.Time { t := now.Add(time.Hour); return &t }()}}},
	}, now)
	if a, ok := got.since("wb", "a@EXAMPLE.com"); !ok || !a.Equal(*at(48 * time.Hour)) {
		t.Errorf("a@: %v %v, want its Total credits' start", a, ok)
	}
	if b, ok := got.since("wb", "b@example.com"); !ok || !b.Equal(*at(72 * time.Hour)) {
		t.Errorf("b@: %v %v", b, ok)
	}
	// unknown accounts go by the provider's earliest; an errored card and
	// a start ahead of now count for nothing
	if x, ok := got.since("wb", "x@example.com"); !ok || !x.Equal(*at(72 * time.Hour)) {
		t.Errorf("x@: %v %v, want the provider's earliest", x, ok)
	}
	if _, ok := got.since("other", "a@example.com"); ok {
		t.Error("a provider with no card has no start")
	}
}

// chen's least-squares prices from #help, credits a million: input,
// output and cache reads.
var (
	chenM4   = [3]float64{172.85, 691.39, 10.37}
	chenKimi = [3]float64{344, 1800, 34.6}
	chenGLM  = [3]float64{182.6, 626.2, 45.4}
)

// creditsAt is what a call of m costs at prices a, as a vendor that
// bills each kind of token at its own price charges it.
func creditsAt(a [3]float64, m tokenMix) float64 {
	x, c := m.columns(), 0.0
	for i := range x {
		c += a[i] * x[i]
	}
	return c
}

// chen in #help: a call's cache reads cost too, a few percent of an
// input token each, so a group whose input and output come with many of
// them pays more a token of them than one of the same model without,
// and a group of two models weighs each at its own mix.
func TestGroupTokenRatesFitTheMix(t *testing.T) {
	sandboxHome(t)
	noCards(t)
	groupTokensRead.Lock()
	groupTokensRead.out = nil
	groupTokensRead.Unlock()
	t.Cleanup(func() { groupTokensRead.Lock(); groupTokensRead.out = nil; groupTokensRead.Unlock() })
	const m4, kimi, glm = "minimax-m4", "kimi-k3.1-pro", "glm-5.3"
	for _, id := range []string{"wb", "wbai"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{m4, kimi, glm}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for _, g := range []string{
		`{"id":"cachey","name":"Cachey","members":["wb/minimax-m4","wbai/minimax-m4"]}`,
		`{"id":"light","name":"Light","members":["wb/minimax-m4","wbai/minimax-m4"]}`,
		`{"id":"two","name":"Two","members":["wb/kimi-k3.1-pro","wb/glm-5.3"]}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(g)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	now := time.Now()
	wbai := [3]float64{}
	for i := range chenM4 {
		wbai[i] = chenM4[i] * 0.476
	}
	// each group's calls in a mix of its own, a little apart call to call
	mixes := map[string]func(i int) tokenMix{
		"cachey": func(i int) tokenMix {
			return tokenMix{in: int64(80_000 + 9_000*i), out: int64(15_000 + 2_500*(i%3)), read: int64(700_000 + 60_000*i)}
		},
		"light": func(i int) tokenMix {
			return tokenMix{in: int64(90_000 + 7_000*i), out: int64(20_000 + 3_000*(i%4)), read: int64(4_000 * (i % 2))}
		},
	}
	sum := map[string]tokenMix{}
	call := func(group, prov, model string, a [3]float64, m tokenMix) usage.Record {
		c := creditsAt(a, m)
		return usage.Record{Requested: "group/" + group, Provider: prov, Model: model, Input: int(m.in), Output: int(m.out), CacheRead: int(m.read), Credits: &c, Time: now, Status: 200}
	}
	for i := range 9 {
		for _, g := range []string{"cachey", "light"} {
			m := mixes[g](i)
			usage.Append(call(g, "wb", m4, chenM4, m))
			usage.Append(call(g, "wbai", m4, wbai, m))
			s := sum[g]
			s.plus(m)
			sum[g] = s
		}
		k := tokenMix{in: int64(50_000 + 5_000*i), out: int64(8_000 + 1_000*(i%3)), read: int64(300_000 + 20_000*i)}
		usage.Append(call("two", "wb", kimi, chenKimi, k))
		g := tokenMix{in: int64(30_000 + 4_000*i), out: int64(6_000 + 1_500*(i%2)), read: int64(100_000 + 50_000*i)}
		usage.Append(call("two", "wb", glm, chenGLM, g))
		s := sum["kimi"]
		s.plus(k)
		sum["kimi"] = s
		s = sum["glm"]
		s.plus(g)
		sum["glm"] = s
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/groups", nil))
	var got groupTokens
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	at := func(a [3]float64, m tokenMix) float64 { return creditsAt(a, m) / float64(m.tokens()) * 1e6 }
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6*b }
	for _, c := range []struct {
		group, prov string
		perM        float64
	}{
		{"cachey", "wb", at(chenM4, sum["cachey"])},
		{"light", "wb", at(chenM4, sum["light"])},
		{"cachey", "wbai", at(wbai, sum["cachey"])},
		{"light", "wbai", at(wbai, sum["light"])},
	} {
		r := got.Rates[c.group][c.prov]
		if !near(r.PerM, c.perM) || !r.Fit || r.Calls != 18 {
			t.Errorf("%s on %s: %+v, want %.4f a million at its own mix, fitted, from 18 calls", c.group, c.prov, r, c.perM)
		}
	}
	// the old ratio told both groups one price; their cache reads are
	// what a token of the first one costs more by
	if c, l := got.Rates["cachey"]["wb"].PerM, got.Rates["light"]["wb"].PerM; !(c > l*1.1) {
		t.Errorf("cachey %.2f, light %.2f: the group of cache reads pays more for its input and output", c, l)
	}
	// two models, each at its own mix, weighed by the group's tokens on it
	kt, gt := float64(sum["kimi"].tokens()), float64(sum["glm"].tokens())
	want := (at(chenKimi, sum["kimi"])*kt + at(chenGLM, sum["glm"])*gt) / (kt + gt)
	if r := got.Rates["two"]["wb"]; !near(r.PerM, want) || !r.Fit || !r.ByUse {
		t.Errorf("two on wb: %+v, want %.4f", r, want)
	}
}

// spent.fit finds chen's prices from calls of them, and gives way to the
// ratio when it can't be trusted.
func TestSpentFit(t *testing.T) {
	calls := func(n int, a [3]float64, noise func(i int) float64) *spent {
		s := &spent{}
		for i := range n {
			m := tokenMix{in: int64(60_000 + 11_000*i), write: int64(2_000 * (i % 3)), out: int64(9_000 + 4_000*(i%5)), read: int64(250_000 + 70_000*(i%7))}
			s.add(creditsAt(a, m)+noise(i), m)
		}
		return s
	}
	none := func(int) float64 { return 0 }
	for name, a := range map[string][3]float64{"m4": chenM4, "kimi": chenKimi, "glm": chenGLM} {
		got, ok := calls(10, a, none).fit()
		if !ok {
			t.Errorf("%s: no fit", name)
			continue
		}
		for i := range a {
			if math.Abs(got[i]-a[i]) > 1e-6*a[i] {
				t.Errorf("%s: fitted %v, want %v", name, got, a)
				break
			}
		}
	}
	// a price that comes out under nothing, closely fitted: cache reads
	// that take credits off
	if a, ok := calls(10, [3]float64{200, 700, -50}, none).fit(); ok {
		t.Errorf("a negative price was kept: %v", a)
	}
	// too few calls
	if a, ok := calls(fitCalls-1, chenM4, none).fit(); ok {
		t.Errorf("%d calls were fitted: %v", fitCalls-1, a)
	}
	// credits that follow the tokens loosely
	// credits that follow the tokens loosely, every price above nothing
	// (R² 0.46)
	loose := calls(12, chenM4, func(i int) float64 { return []float64{8, -8}[i%2] })
	if a, ok := loose.fit(); ok {
		t.Errorf("a loose fit was kept: %v", a)
	}
	if p, fitted := loose.perM(tokenMix{in: 1e6}); fitted || !(math.Abs(p-loose.credits/float64(loose.tokens)*1e6) < 1e-9) {
		t.Errorf("loose: %v %v, want the ratio", p, fitted)
	}
	// kinds of token always in one proportion can't be told apart, and
	// nor can two all but always (cache reads three times the input, a
	// token apart): a vendor's rounding would make anything of them
	for name, jitter := range map[string]int64{"one": 0, "all but one": 1} {
		s := &spent{}
		for i := range 10 {
			in := int64(60_000 + 11_000*i)
			m := tokenMix{in: in, out: int64(9_000 + 4_000*(i%5)), read: 3*in + jitter*int64(i%2)}
			s.add(creditsAt(chenM4, m), m)
		}
		if a, ok := s.fit(); ok {
			t.Errorf("%s proportion was fitted: %v", name, a)
		}
	}
}
