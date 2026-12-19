package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A model billed double in its peak hours says whether now is in them and
// when that next changes, the holidays counted here (yapechan on Discord:
// 希望针对DeepSeek模型增加闲时和忙时的标记). The clock is held, and the
// times are instants, so the machine's zone changes nothing: run under
// TZ=UTC and TZ=Asia/Shanghai.
func TestModelSaysItsPeakHours(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "deepseek":{"id":"deepseek","models":{"deepseek-v4-flash":{"id":"deepseek-v4-flash","cost":{"input":0.14,"output":0.28}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	// DeepSeek's own API bills by the hour; a relay serving the same
	// model keeps one price all day
	for _, p := range []provider.Provider{
		{ID: "ds", Name: "DeepSeek", Key: "k", Chat: "https://api.deepseek.com/v1", Models: []string{"deepseek-v4-flash"}},
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-v4-flash"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	p, err := provider.Find("ds")
	if err != nil {
		t.Fatal(err)
	}
	relay, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	held := peakClock
	t.Cleanup(func() { peakClock = held })
	ms := func(s string) int64 {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	for _, c := range []struct {
		at    string // UTC
		now   bool
		first []string
	}{
		// 10:30 in Beijing on a Thursday: peak till 12:00 (04:00 UTC)
		{"2026-10-29 02:30", true, []string{"2026-10-29 04:00", "2026-10-29 06:00"}},
		// 12:30 in Beijing: the lunch break, peak again at 14:00
		{"2026-10-29 04:30", false, []string{"2026-10-29 06:00", "2026-10-29 10:00"}},
		// Friday evening: off-peak till Monday 09:00 in Beijing
		{"2026-10-30 11:00", false, []string{"2026-11-02 01:00"}},
		// a National Day Monday: no peak till the 8th
		{"2026-10-05 02:00", false, []string{"2026-10-08 01:00"}},
	} {
		at := time.UnixMilli(ms(c.at))
		peakClock = func() time.Time { return at }
		seen := false
		for _, m := range providerInfo(*p, nil).Models {
			switch m.ID {
			case "deepseek-v4-flash":
				seen = true
				h := m.PeakHours
				if h == nil {
					t.Fatalf("%s: no peak hours (list %+v)", c.at, m.List)
				}
				if h.Now != c.now || len(h.Changes) != peakChanges || len(h.Hours) != 2 || h.Hours[0] != [2]int{1, 4} {
					t.Errorf("%s: peak hours %+v, want now %v", c.at, *h, c.now)
				}
				for i, w := range c.first {
					if h.Changes[i] != ms(w) {
						t.Errorf("%s: change %d at %s, want %s", c.at, i, time.UnixMilli(h.Changes[i]).UTC(), w)
					}
				}
			}
		}
		for _, m := range providerInfo(*relay, nil).Models {
			if m.PeakHours != nil {
				t.Errorf("a relay's %s, one price all day, has peak hours: %+v", m.ID, *m.PeakHours)
			}
		}
		if !seen {
			t.Fatal("no deepseek-v4-flash in the list")
		}
	}
}
