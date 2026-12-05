package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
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
