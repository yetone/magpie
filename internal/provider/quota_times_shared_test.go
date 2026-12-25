package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/testenv"
)

// The points of a cycle tell its start and reset with one time each, not
// two of their own a point, and the history says what it said.
func TestQuotaHistorySharesTimes(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := quotaHist{}
	const cycles, points = 6, 40
	for a := range 5 {
		ws := map[string][]QuotaPoint{}
		for w := range 3 {
			var pts []QuotaPoint
			for c := range cycles {
				start := base.Add(time.Duration(c*(5+w)) * time.Hour)
				reset := start.Add(time.Duration(5+w) * time.Hour)
				if c%2 == 1 { // the same time told in another zone is told so
					start = start.In(time.FixedZone("", 8*3600))
				}
				for i := range points {
					p := QuotaPoint{At: start.Add(time.Duration(i) * time.Minute), Left: 100 - float64(i)}
					if s, r := start, reset; i%9 != 4 {
						p.Start, p.ResetsAt = &s, &r
					}
					pts = append(pts, p)
				}
			}
			ws[fmt.Sprintf("window %d", w)] = pts
		}
		h[fmt.Sprintf("codex|user%d@example.com", a)] = ws
	}
	month := base.AddDate(0, 1, 0)
	from := month.Add(-30 * 24 * time.Hour) // a month kept as 30 days (monthStarts)
	there := time.FixedZone("", 5*3600+30*60)
	fromThere, monthThere := from.In(there), month.In(there)
	h["kiro|user@example.com"] = map[string][]QuotaPoint{"Credits": {{At: base, Left: 5, Start: &from, ResetsAt: &month}}, "None": {}, "Null": nil,
		// one instant told in two zones: each point keeps its own telling
		"Zones": {{At: base, Left: 9, Start: &from, ResetsAt: &month}, {At: base.Add(time.Minute), Left: 8, Start: &fromThere, ResetsAt: &monthThere}}}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	want := quotaHist{}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	want.monthStarts()
	want.withoutBlips()

	got, _ := parseQuotaHist(b)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("the history read differs from the one before its times were shared")
	}
	wb, _ := json.Marshal(want)
	if gb, err := marshalQuotaHist(got); err != nil || string(gb) != string(wb) {
		t.Fatalf("written back otherwise: %v", err)
	}
	times := map[*time.Time]bool{}
	n := 0
	for _, ws := range got {
		for _, pts := range ws {
			for _, p := range pts {
				for _, x := range []*time.Time{p.Start, p.ResetsAt} {
					if x != nil {
						times[x], n = true, n+1
					}
				}
			}
		}
	}
	// one start and one reset a cycle, told again after a point with
	// neither at most
	if most := 5 * 3 * cycles * 2 * 6; len(times) > most || n < 4*len(times) {
		t.Fatalf("%d told with %d times, want at most %d", n, len(times), most)
	}
}

// The few things a vendor says of a failed read are kept once each, and
// each stretch still says its own and when its reading was made.
func TestQuotaMissesShareWords(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	want := map[string][]QuotaMiss{}
	for a := range 6 {
		var ms []QuotaMiss
		for i := range 100 {
			m := QuotaMiss{From: base.Add(time.Duration(i) * time.Hour), To: base.Add(time.Duration(i)*time.Hour + time.Minute), Why: fmt.Sprintf("usage read: %d", 500+i%4)}
			if i%10 == 0 {
				m.Why = ""
				held := m.From.Add(-time.Duration(a) * time.Minute)
				m.Held = &held
			}
			ms = append(ms, m)
		}
		want[fmt.Sprintf("codex|user%d@example.com", a)] = ms
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	quotaHistMu.Lock()
	defer quotaHistMu.Unlock()
	quotaMisses.path, quotaMisses.m = "", nil
	defer func() { quotaMisses.path, quotaMisses.m = "", nil }()
	if err := os.MkdirAll(filepath.Dir(quotaMissesPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(quotaMissesPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	got := heldQuotaMisses()
	if !reflect.DeepEqual(got, want) {
		t.Fatal("the stretches read differ from those written")
	}
	texts := map[*byte]bool{}
	for key, ms := range got {
		for _, m := range ms {
			if m.Why != "" {
				texts[unsafe.StringData(m.Why)] = true
			}
		}
		if !quotaMisses.saved[key].Equal(ms[len(ms)-1].To) {
			t.Fatalf("%s's last end written is %v", key, quotaMisses.saved[key])
		}
	}
	if len(texts) != 4 {
		t.Fatalf("4 texts kept as %d strings", len(texts))
	}
}
