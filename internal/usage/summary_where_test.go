package usage

import (
	"reflect"
	"testing"
	"time"
)

// summarizeKept repeats summarizeFrom's two passes, out of usage.go so the
// request cache keeps its key (#10921). Keeping every call, it is the
// same summary; keeping some, it is the summary of those, with each
// provider's calls told apart over them all.
func TestSummarizeKeptIsSummarizeFrom(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	recs := []Record{
		{Time: now.Add(-3 * time.Hour), Agent: "codex", Provider: "relay", Model: "m1", Input: 100, CacheRead: 300, Status: 200, CallerKeyID: "k1"},
		{Time: now.Add(-2 * time.Hour), Agent: "pi", Provider: "relay", Model: "m2", Input: 10, Output: 5, Status: 200, ProviderKeyID: "pk"},
		{Time: now.Add(-time.Hour), Agent: "codex", Provider: "other", Model: "m1", Input: 7, Status: 500},
	}
	read := func(fn func(Record)) {
		for _, r := range recs {
			fn(r)
		}
	}
	keys := map[string]bool{"relay": true}
	first := recs[0].Time
	for _, p := range []Period{Today, All} {
		want := summarizeFrom(p, now, first, keys, read)
		if got := summarizeKept(p, now, first, keys, read, func(*Record) bool { return true }); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: kept all\n%+v\nwant\n%+v", p, got, want)
		}
		f := Filter{Agent: "codex"}
		got := summarizeKept(p, now, first, keys, read, func(r *Record) bool { return f.keepsRecord(r, false, "", "") })
		if got.Calls != 2 || got.Input != 107 || len(got.Agents) != 1 {
			t.Errorf("%s: codex's: calls=%d input=%d agents=%d", p, got.Calls, got.Input, len(got.Agents))
		}
	}
}
