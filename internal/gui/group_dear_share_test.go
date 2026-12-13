package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// dearFixture: providers of many models each, priced, and groups whose
// members share those providers, as a real routing setup's do.
func dearFixture(t *testing.T, providers, models, groups int) {
	sandboxHome(t)
	resetSavings := func() {
		savings.Lock()
		savings.out = nil
		savings.Unlock()
		routingSaved.Lock()
		routingSaved.out = nil
		routingSaved.Unlock()
		routeDear.Lock()
		routeDear.m = nil
		routeDear.Unlock()
	}
	resetSavings()
	t.Cleanup(resetSavings)
	prices := map[string]settings.ModelPrice{}
	for i := range providers {
		for j := range models {
			in, out := float64(i+j+1), float64(5*(i+j+1))
			read, write := in/10, in*1.25
			prices[fmt.Sprintf("p%d/m%d", i, j)] = settings.ModelPrice{Input: &in, Output: &out, CacheRead: &read, CacheWrite: &write}
		}
	}
	if err := settings.Save(settings.Settings{ModelPrices: prices}); err != nil {
		t.Fatal(err)
	}
	for i := range providers {
		id := fmt.Sprintf("p%d", i)
		var ms []string
		for j := range models {
			ms = append(ms, fmt.Sprintf("m%d", j))
		}
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Catalog: "openrouter,anthropic,openai", Models: ms}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for g := range groups {
		var members []string
		for i := range providers {
			for j := g % models; j < models; j += max(models/3, 1) {
				members = append(members, fmt.Sprintf(`"p%d/m%d"`, i, j))
			}
		}
		body := fmt.Sprintf(`{"id":"g%d","name":"G%d","members":[%s]}`, g, g, strings.Join(members, ","))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	now := time.Now()
	usage.Append(usage.Record{Requested: "group/g0", Provider: "p0", Model: "m0", Input: 1000, Output: 100, Time: now.Add(-time.Hour), Status: 200})
}

// savingsMinute is what a minute of the Routing page's polls reads: each
// period's savings, the groups' and the trace's priciest members.
func savingsMinute(now time.Time) {
	for _, p := range []usage.Period{usage.Week, usage.Month, usage.All} {
		routingSavings(now, p)
	}
	groupSavings(now)
	dearNow(now)
}

// The periods' savings, the groups' and the trace price every group's
// members once a minute between them, not once each: a pass reads every
// member's provider's whole list (Provider.PriceAt).
func TestSavingsPriceMembersOnceAMinute(t *testing.T) {
	dearFixture(t, 3, 6, 3)
	now := time.Now()
	before := dearPasses.Load()
	savingsMinute(now)
	if n := dearPasses.Load() - before; n != 1 {
		t.Fatalf("%d passes over the members in a minute's reads, want 1", n)
	}
	// and the figures are the ones each priced on its own gives
	if got, want := routingSavings(now, usage.Week).Groups, sumSavings(usage.Week.Since(now), usage.Week.Until(now), dearMembers(now), nil); len(got) != 1 || got[0].ID != "g0" || got[0].groupSaving != want["g0"] {
		t.Fatalf("week: %+v, want %+v", got, want)
	}
	// a minute later they are priced again
	before = dearPasses.Load()
	savingsMinute(now.Add(time.Minute))
	if n := dearPasses.Load() - before; n != 1 {
		t.Fatalf("%d passes a minute later, want 1", n)
	}
}

// MAGPIE_BENCH=1: a minute of the Routing page's savings reads.
func TestSavingsMinuteBench(t *testing.T) {
	if testing.Short() || os.Getenv("MAGPIE_BENCH") == "" {
		t.Skip("MAGPIE_BENCH=1")
	}
	dearFixture(t, 8, 24, 10)
	savingsMinute(time.Now()) // warm
	var a, b runtime.MemStats
	const runs = 5
	var took time.Duration
	runtime.GC()
	runtime.ReadMemStats(&a)
	for i := range runs {
		start := time.Now()
		savingsMinute(time.Now().Add(time.Duration(i+1) * time.Minute))
		took += time.Since(start)
	}
	runtime.ReadMemStats(&b)
	t.Logf("a minute's savings reads: %.2f ms, %.2f MB, %d allocs, %d passes",
		float64(took.Microseconds())/1000/runs, float64(b.TotalAlloc-a.TotalAlloc)/runs/1e6, (b.Mallocs-a.Mallocs)/runs, dearPasses.Load())
}

// A pass over the groups' members prices each as PriceAt does on its own,
// each provider's list built once for all its members.
func TestDearMembersAsPricedAlone(t *testing.T) {
	dearFixture(t, 3, 6, 3)
	now := time.Now()
	set := settings.Shared()
	got := dearMembers(now)
	want := map[string]dear{}
	for _, g := range provider.Groups() {
		_, ms, _ := provider.FindGroup(g.Ref())
		priced, best := 0, dear{}
		for _, m := range ms {
			pr, ok := m.Provider.PriceAt(set, m.Model, now)
			if !ok || pr.Input == 0 && pr.Output == 0 {
				continue
			}
			if priced++; priced == 1 || pricier(pr, best.price) {
				best = dear{member: m.ID, price: pr, name: g.Name}
				if len(m.Path) > 0 {
					best.member = m.Path[len(m.Path)-1]
				}
			}
		}
		if priced >= 2 {
			want[g.ID] = best
		}
	}
	if len(got) < 3 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("dearMembers: %v\nalone: %v", got, want)
	}
}

// MAGPIE_BENCH=1: one pass over the members, 8 providers of 24 models in
// 10 groups.
func TestDearMembersBench(t *testing.T) {
	if testing.Short() || os.Getenv("MAGPIE_BENCH") == "" {
		t.Skip("MAGPIE_BENCH=1")
	}
	dearFixture(t, 8, 24, 10)
	dearMembers(time.Now())
	var a, b runtime.MemStats
	const runs = 10
	runtime.GC()
	runtime.ReadMemStats(&a)
	start := time.Now()
	for range runs {
		dearMembers(time.Now())
	}
	took := time.Since(start)
	runtime.ReadMemStats(&b)
	t.Logf("a pass: %.2f ms, %.2f MB, %d allocs", float64(took.Microseconds())/1000/runs, float64(b.TotalAlloc-a.TotalAlloc)/runs/1e6, (b.Mallocs-a.Mallocs)/runs)
}
