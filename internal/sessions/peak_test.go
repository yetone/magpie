package sessions

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// peakCatalog is models.dev's DeepSeek entry, deepseek-v4.1-flash at its
// off-peak list price, as the session's catalog.
func peakCatalog(t *testing.T) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"deepseek": map[string]any{"id": "deepseek", "models": map[string]any{
		"deepseek-v4.1-flash": map[string]any{"id": "deepseek-v4.1-flash", "cost": map[string]any{"input": 0.15, "output": 0.6, "cache_read": 0.003}}}}})
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// dsMsg is a line of a Claude Code reply from deepseek-v4.1-flash.
func dsMsg(id, at string, in int) string {
	return `{"type":"assistant","isSidechain":false,"message":{"model":"deepseek-v4.1-flash","id":"` + id + `","role":"assistant","content":[],"usage":{"input_tokens":` + itoa(in) + `,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":0}},"timestamp":"` + at + `","cwd":"/work/peak","sessionId":"66666666-2222-3333-4444-555555555555"}` + "\n"
}

// peakSession writes a Claude Code session of three DeepSeek calls of a
// million input tokens each: Thursday 2026-11-26 03:00 UTC, in DeepSeek's
// peak hours (its first line a revision the second replaces), 12:00 UTC
// the same day, off-peak, and Sunday 2026-11-29 03:00 UTC, off-peak.
func peakSession(t *testing.T, claude string) string {
	t.Helper()
	dir := filepath.Join(claude, "projects", "-work-peak")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := dsMsg("m1", "2026-11-26T03:00:00Z", 500_000) + dsMsg("m1", "2026-11-26T03:00:01Z", 1_000_000) +
		dsMsg("m2", "2026-11-26T12:00:00Z", 1_000_000) + dsMsg("m3", "2026-11-29T03:00:00Z", 1_000_000)
	p := filepath.Join(dir, "66666666-2222-3333-4444-555555555555.jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// peakCosts is the peak session's cost in the list, its summary's in the
// stats, and the stats' days' together.
func peakCosts(t *testing.T) (listed, summary, days float64) {
	t.Helper()
	found := false
	for _, s := range List(0) {
		if s.Cwd == "/work/peak" {
			found = true
			listed = s.Cost
			if m := model(s, "deepseek-v4.1-flash"); m.Input != 3_000_000 || !m.Priced {
				t.Fatalf("the session's model: %+v", m)
			}
		}
	}
	if !found {
		t.Fatal("the peak session isn't listed")
	}
	st := statsAt(0, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	for _, s := range st.Sessions {
		if s.Cwd == "/work/peak" {
			summary = s.Cost
		}
	}
	for _, d := range st.Days {
		for _, u := range d.Usage {
			if u.Cwd == "/work/peak" {
				days += u.Cost
			}
		}
	}
	return listed, summary, days
}

// A DeepSeek session priced at DeepSeek's list price on the Sessions page
// costs what Usage prices its calls at (#8256): a call made in DeepSeek's
// peak hours double, the others at the list price. It came to the
// off-peak price at every hour, as the page priced a session's sum of
// tokens with no call's time. The call's own time decides, whatever the
// local zone, and so does a parse kept and read back.
func TestSessionsDeepSeekCallAtPeak(t *testing.T) {
	for _, zone := range []int{0, 14, -11} {
		t.Run(itoa(zone), func(t *testing.T) {
			inZone(t, zone)
			claude, _ := setup(t)
			PriceOf = priceOf // the real prices, of the catalog below
			peakCatalog(t)
			peakSession(t, claude)
			want := (2*0.15 + 0.15 + 0.15) * 1 // a million at peak, two off-peak
			for _, read := range []string{"parsed", "kept"} {
				listed, summary, days := peakCosts(t)
				if !near(listed, want) || !near(summary, want) || !near(days, want) {
					t.Errorf("%s: listed %v, summary %v, days %v; want %v", read, listed, summary, days, want)
				}
				Saved()
				Reset()
			}
		})
	}
}

// Each Peak's hours are told apart, and only the ones its price carries
// count: Ollama Cloud's afternoon, the weekdays a Chinese holiday is in for
// Command Code and OpenCode Go but not for DeepSeek. A model no vendor
// bills by the hour keeps no share, whatever its price says.
func TestSessionCostByItsPricesPeak(t *testing.T) {
	m := Tokens{Input: 1_000_000}
	for _, c := range []struct {
		name  string
		model string
		peak  catalog.Peak
		at    time.Time
		want  float64
	}{
		{"ollama at its peak", "ollama-cloud/deepseek-v4-pro", catalog.PeakOllama, time.Date(2026, 11, 26, 13, 0, 0, 0, time.UTC), 2},
		{"ollama at deepseek's peak", "ollama-cloud/deepseek-v4-pro", catalog.PeakOllama, time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC), 1},
		{"deepseek at ollama's peak", "deepseek-v4-pro", catalog.PeakDeepSeek, time.Date(2026, 11, 26, 13, 0, 0, 0, time.UTC), 1},
		{"weekdays on a holiday", "opencode-go/deepseek-v4-pro", catalog.PeakWeekdays, time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC), 2},
		{"deepseek on a holiday", "deepseek-v4-pro", catalog.PeakDeepSeek, time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC), 1},
		{"no peak", "deepseek-v4-pro", "", time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC), 1},
		{"not billed by the hour", "gpt-6-astra", catalog.PeakDeepSeek, time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC), 1},
	} {
		for _, z := range []*time.Location{time.UTC, time.FixedZone("+14", 14*3600)} {
			var s state
			s.useAt(c.at.In(z), c.model, m)
			f := file{agent: "claude", key: "claude:p", path: "/p.jsonl", main: true, mod: modOf(c.at)}
			cache = map[string]*state{f.path: &s}
			price := func(string) *catalog.Price { return &catalog.Price{Input: 1, Peak: c.peak} }
			got, _ := assembleListed([]file{f}, price, func(string) string { return "" }, orcaTitle)
			if !near(got.Cost, c.want) {
				t.Errorf("%s in %v: %v, want %v", c.name, z, got.Cost, c.want)
			}
			// and taken back whole
			s.unuseAt(c.at.In(z), c.model, m)
			for date, d := range s.Days.all() {
				if d.Peaks != nil {
					t.Errorf("%s: %s keeps %v after its call was taken back", c.name, date, d.Peaks)
				}
			}
		}
	}
	cache = nil
}

// The update reads again only the sessions that hold a DeepSeek model:
// a parse kept by the magpie before (cacheBeforePeaks) has no shares in
// peak hours, and every other one is the same, so a long history isn't
// read whole again (#2278). The DeepSeek session read again costs what a
// first read does.
func TestBeforePeaksCacheReadsDeepSeekSessionsAlone(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	PriceOf = priceOf
	peakCatalog(t)
	ds := peakSession(t, claude)
	var mu sync.Mutex
	read := map[string]int{}
	scanHook = func(p string, off int64) {
		mu.Lock()
		read[p]++
		mu.Unlock()
	}
	t.Cleanup(func() { scanHook = nil })
	reads := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		r := read
		read = map[string]int{}
		return r
	}
	want, _, _ := peakCosts(t)
	Saved()
	if r := reads(); len(r) < 2 || r[ds] == 0 {
		t.Fatalf("the fixture reads %v: it tests nothing", r)
	}

	// as the magpie before left it: version 29, no shares
	c := savedIndex(t)
	c.Version = cacheBeforePeaks
	for _, st := range c.Files {
		for _, d := range st.Days.all() {
			if d != nil {
				d.Peaks = nil
			}
		}
	}
	var b bytes.Buffer
	if err := encodeCache(&b, c); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(CachePath(), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	if got, _, _ := peakCosts(t); !near(got, want) {
		t.Errorf("read again: %v, want %v", got, want)
	}
	Saved()
	if r := reads(); len(r) != 1 || r[ds] == 0 {
		t.Errorf("the update read %v, want %s alone", r, ds)
	}
	// written at the new version: the next start reads nothing
	Reset()
	peakCosts(t)
	if r := reads(); len(r) != 0 {
		t.Errorf("the start after read %v again", r)
	}
	if v := savedIndex(t).Version; v != cacheVersion {
		t.Errorf("kept at version %d, want %d", v, cacheVersion)
	}
}
