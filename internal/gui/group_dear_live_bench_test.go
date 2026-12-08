package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A pass over groups whose members come from relays that list their models
// themselves, as most real routing setups' do: 6 relays of 400 models,
// 10 groups of 4 members from each.
func TestDearMembersLiveBench(t *testing.T) {
	if testing.Short() || os.Getenv("MAGPIE_BENCH") == "" {
		t.Skip("MAGPIE_BENCH=1")
	}
	sandboxHome(t)
	const relays, models, groups, per = 6, 400, 10, 4
	for i := range relays {
		id := fmt.Sprintf("r%d", i)
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1"}); err != nil {
			t.Fatal(err)
		}
		var ms []string
		for j := range models {
			ms = append(ms, fmt.Sprintf(`{"id":"vendor%d/model-%d","name":"Model %d","context_length":128000,"price":{"input":%d,"output":%d}}`, j%7, j, j, i+j%9+1, 5*(i+j%9+1)))
		}
		os.MkdirAll(filepath.Dir(catalog.LivePath(id)), 0o755)
		if err := os.WriteFile(catalog.LivePath(id), []byte(`{"models":[`+strings.Join(ms, ",")+`]}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	// priced as the user set it: what a relay's list says of its prices
	// varies, and this weighs the list's reads, not where a price is from
	prices := map[string]settings.ModelPrice{}
	for i := range relays {
		for j := range models {
			in, out := float64(i+j%9+1), float64(5*(i+j%9+1))
			read, write := in/10, in*1.25
			prices[fmt.Sprintf("r%d/vendor%d/model-%d", i, j%7, j)] = settings.ModelPrice{Input: &in, Output: &out, CacheRead: &read, CacheWrite: &write}
		}
	}
	if err := settings.Save(settings.Settings{ModelPrices: prices}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for g := range groups {
		var members []string
		for i := range relays {
			for k := range per {
				j := (g*per + k*37) % models
				members = append(members, fmt.Sprintf(`"r%d/vendor%d/model-%d"`, i, j%7, j))
			}
		}
		body := fmt.Sprintf(`{"id":"g%d","name":"G%d","members":[%s]}`, g, g, strings.Join(members, ","))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	got := dearMembers(time.Now())
	if len(got) < groups {
		t.Fatalf("%d groups priced: %v", len(got), got)
	}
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
	t.Logf("a live pass: %.2f ms, %.2f MB, %d allocs, %d groups", float64(took.Microseconds())/1000/runs, float64(b.TotalAlloc-a.TotalAlloc)/runs/1e6, (b.Mallocs-a.Mallocs)/runs, len(got))
}
