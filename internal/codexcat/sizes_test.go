package codexcat

import (
	"encoding/json"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// The two points as Codex counts them: the background one a share of the
// whole window, the normal one the limit at 90% of the window at most.
// zhDoveLie's on X: 65% of a 1M window is 650K, past the 272K the normal
// one starts at.
func TestCodexCompactionPoints(t *testing.T) {
	for _, c := range []struct {
		window, limit, percent, async, normal int
	}{
		{1000000, 272000, 65, 650000, 272000},
		{1000000, 0, 65, 650000, 900000},
		{272000, 0, 65, 176800, 244800},
		{272000, 260000, 65, 176800, 244800}, // no limit moves it past 90%
		{0, 272000, 65, 0, 272000},           // the window isn't known
		{0, 0, 65, 0, 0},
	} {
		if a, n := AsyncAt(c.window, c.percent), NormalAt(c.window, c.limit); a != c.async || n != c.normal {
			t.Errorf("window %d, limit %d, %d%%: background %d, normal %d; want %d, %d", c.window, c.limit, c.percent, a, n, c.async, c.normal)
		}
	}
}

// AsyncShare leaves the background compaction the room Codex's own shares
// leave it, 65% of the window under a normal one at 90%: a bit over a
// quarter of the normal point, whatever the window and the limit.
func TestCodexAsyncShare(t *testing.T) {
	for _, c := range []struct {
		window, limit, percent int
		ok                     bool
	}{
		{1000000, 272000, 19, true}, // 190K, 82K before the normal one
		{1000000, 0, 65, true},      // Codex's own two shares
		{272000, 0, 65, true},
		{128001, 0, 65, true}, // 90% of it rounded down is still 65%'s
		{1000000, 150000, 10, true},
		{1000000, 10000, 1, false}, // even 1% of the window is no sooner
		{0, 272000, 0, false},
	} {
		p, ok := AsyncShare(c.window, c.limit)
		if p != c.percent || ok != c.ok {
			t.Errorf("window %d, limit %d: %d%% %v; want %d%% %v", c.window, c.limit, p, ok, c.percent, c.ok)
		}
	}
	for window := 32000; window <= 2000000; window += 7001 {
		for limit := 20000; limit <= window; limit += 13003 {
			p, ok := AsyncShare(window, limit)
			if !ok {
				continue
			}
			if a, n := AsyncAt(window, p), NormalAt(window, limit); a >= n || p > 1 && a*10 > n*73 {
				t.Fatalf("window %d, limit %d: %d%% is %d, too close to the normal %d", window, limit, p, a, n)
			}
		}
	}
}

// Sizes says of a model what the entry magpie hands Codex for it says,
// whichever of the three places the entry comes from and however the limit
// is set: the Agents page counts Codex's two compaction points from it.
func TestSizesAreTheEntrysOwn(t *testing.T) {
	v1Home(t, `{"etag":"W/\"a\"","models":[
		{"slug":"gpt-6","display_name":"GPT-6","visibility":"list","context_window":272000,"max_context_window":872000},
		{"slug":"gpt-6-lim","display_name":"GPT-6 L","visibility":"list","context_window":400000,"auto_compact_token_limit":300000}]}`)
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	ms := []catalog.Model{
		// Codex's own, this account's and another magpie's
		{ID: "codex/gpt-6", Name: "GPT-6", Context: 272000},
		{ID: "codex/gpt-6-lim", Name: "GPT-6 L"},
		{ID: "codex/gpt-6", Name: "GPT-6", Context: 872000, Compact: 400000},
		{ID: "remote/codex/gpt-6", Name: "GPT-6", Context: 872000, Codex: raw(`{"slug":"codex/gpt-6","context_window":872000,"auto_compact_token_limit":272000}`)},
		// a relay's own entry
		{ID: "relay/a", Name: "A", Context: 1000000, Codex: raw(`{"slug":"a","display_name":"A","context_window":1000000}`)},
		{ID: "relay/b", Name: "B", Context: 1000000, Compact: 200000, Codex: raw(`{"slug":"b","display_name":"B","context_window":500000,"auto_compact_token_limit":450000}`)},
		{ID: "relay/c", Name: "C", Codex: raw(`{"slug":"c","display_name":"C","context_window":600000,"auto_compact_token_limit":580000}`)},
		{ID: "relay/d", Name: "D", Codex: raw(`{"slug":"d","display_name":"D","max_context_window":600000}`)},
		{ID: "relay/e", Name: "E", Codex: raw(`{"slug":"e","display_name":"E"}`)},
		// one of the entries magpie makes
		{ID: "x/big", Name: "big", Context: 1000000},
		{ID: "x/mid", Name: "mid", Context: 1000000, Compact: 500000},
		{ID: "x/small", Name: "small", Context: 128000},
		{ID: "x/unknown", Name: "unknown"},
	}
	limits := map[int]bool{}
	for _, c := range []struct {
		name string
		s    settings.Settings
	}{
		{"default", settings.Settings{}},
		{"compact at 400K", settings.Settings{CompactAt: 400000}},
		{"full window", settings.Settings{FullContext: true}},
		{"default window", settings.Settings{FullContext: true, DefaultWindow: true}},
		{"Codex's own 150K", settings.Settings{CompactAt: 400000, AgentCompacts: map[string]settings.AgentCompact{"codex": {At: 150000}}}},
		{"Codex's own full window", settings.Settings{CompactAt: 400000, AgentCompacts: map[string]settings.AgentCompact{"codex": {Full: true}}}},
		{"at 60% of it", settings.Settings{FullContext: true, AgentCompactPcts: map[string]int{"codex": 60}}},
	} {
		if err := settings.Save(c.s); err != nil {
			t.Fatal(err)
		}
		work := settings.Load().ForAgent("codex")
		for i, m := range ms {
			// one at a time: two of them are one slug
			b, err := json.Marshal(entriesAt([]catalog.Model{m}, 0, "", false))
			if err != nil {
				t.Fatal(err)
			}
			var got []map[string]any
			if err := json.Unmarshal(b, &got); err != nil || len(got) != 1 {
				t.Fatalf("%s, %s: entries %s (%v)", c.name, m.ID, b, err)
			}
			w, most, l := SizesOf(got[0])
			if w2, most2, l2 := Sizes(m, work); w2 != w || most2 != most || l2 != l {
				t.Errorf("%s, %s (%d): Sizes %d, %d, %d; Codex's entry says %d, %d, %d", c.name, m.ID, i, w2, most2, l2, w, most, l)
			}
			limits[l] = true
		}
	}
	// the settings above did reach the entries, so the two can disagree
	for _, l := range []int{0, 150000, 200000, 272000, 400000, 500000, 600000} {
		if !limits[l] {
			t.Errorf("no entry said %d; got %v", l, limits)
		}
	}
}
