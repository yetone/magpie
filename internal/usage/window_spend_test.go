package usage

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// spendSeries is readings an hour apart from start, left as given, and
// for each stretch between two of them a call of magpie's costing that
// much (none for 0), 100k tokens each, in the stretch's middle.
func spendSeries(start time.Time, left []float64, spent []float64) ([]provider.QuotaPoint, []spendCall) {
	reset := start.Add(30 * 24 * time.Hour)
	var pts []provider.QuotaPoint
	for i, l := range left {
		pts = append(pts, provider.QuotaPoint{At: start.Add(time.Duration(i) * time.Hour), Left: l, ResetsAt: &reset})
	}
	var calls []spendCall
	for i, c := range spent {
		if c > 0 {
			calls = append(calls, spendCall{at: start.Add(time.Duration(i)*time.Hour + 30*time.Minute), cost: c, tokens: 100000, priced: true})
		}
	}
	return pts, calls
}

// chen on Discord, Doc 2's worked examples: OpenCode's plan, whose share
// fell 2 points once with no call of magpie's (use outside magpie, left
// out), holds 20; Command Code's, run to its end by magpie alone, 16.
func TestReckonSpendChensExamples(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	first := start.Add(-time.Hour)

	pts, calls := spendSeries(start, []float64{100, 90, 80, 78, 68, 58, 50}, []float64{2, 2, 0, 2, 2, 1.6})
	got, why := reckonSpend(pts, calls, first)
	if why != "" || got == nil {
		t.Fatalf("OpenCode A: none, %q", why)
	}
	if !near(got.Cost, 20) || !near(got.Used, 48) || !near(got.Outside, 2) || got.Readings != 7 || got.Calls != 5 || got.Sure != "high" || got.R2 != 1 {
		t.Errorf("OpenCode A: %+v, want 20 from 48 points, 2 outside, high", got)
	}
	// 9.6 over 500k tokens
	if !near(got.PerM, 19.2) {
		t.Errorf("OpenCode A: %v a million tokens, want 19.2", got.PerM)
	}
	if !got.Since.Equal(start) {
		t.Errorf("OpenCode A since %v", got.Since)
	}

	pts, calls = spendSeries(start, []float64{100, 80, 60, 40, 20, 0}, []float64{3.2, 3.2, 3.2, 3.2, 3.2})
	got, why = reckonSpend(pts, calls, first)
	if why != "" || got == nil || !near(got.Cost, 16) || got.Sure != "measured" || got.Outside != 0 {
		t.Errorf("Command Code B-1: %+v %q, want 16 measured", got, why)
	}
}

// A reading late to follow the spend: what was spent while the share
// stood still goes with the next fall, not as use outside magpie.
func TestReckonSpendCarriesALateReading(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pts, calls := spendSeries(start, []float64{100, 100, 90, 80, 70, 60}, []float64{2, 0, 2, 2, 2})
	got, why := reckonSpend(pts, calls, start.Add(-time.Hour))
	if why != "" || got == nil || !near(got.Cost, 20) || got.Outside != 0 || got.Calls != 4 {
		t.Fatalf("%+v %q, want 20 with nothing outside", got, why)
	}
}

// Where the readings don't bear it out there is no whole, and why.
func TestReckonSpendSaysWhyNot(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	first := start.Add(-time.Hour)
	for name, c := range map[string]struct {
		left, spent []float64
		first       time.Time
		unpriced    bool
		want        string
	}{
		"four readings":              {left: []float64{100, 90, 80, 70}, spent: []float64{2, 2, 2}, want: provider.SpendFew},
		"four points moved":          {left: []float64{100, 99, 98, 97, 96}, spent: []float64{1, 1, 1, 1}, want: provider.SpendStill},
		"a third outside magpie":     {left: []float64{100, 90, 80, 70, 55}, spent: []float64{2, 2, 2, 0}, want: provider.SpendOutside},
		"spend not followed":         {left: []float64{100, 90, 80, 70, 60}, spent: []float64{1, 1, 1, 10}, want: provider.SpendUnsteady},
		"two stretches met":          {left: []float64{100, 80, 60, 59.5, 59.2, 59}, spent: []float64{4, 4, 0, 0, 0}, want: provider.SpendFew},
		"nothing of magpie's":        {left: []float64{100, 90, 80, 70, 60}, spent: []float64{0, 0, 0, 0}, want: provider.HoldsNoneRouted},
		"a call with no price":       {left: []float64{100, 90, 80, 70, 60}, spent: []float64{2, 2, 2, 2}, unpriced: true, want: provider.SpendUnpriced},
		"readings before the log":    {left: []float64{100, 90, 80, 70, 60}, spent: []float64{2, 2, 2, 2}, first: start.Add(90 * time.Minute), want: provider.SpendFew},
		"the log has no call at all": {left: []float64{100, 90, 80, 70, 60}, spent: []float64{2, 2, 2, 2}, first: time.Time{}, want: provider.HoldsNoneRouted},
	} {
		pts, calls := spendSeries(start, c.left, c.spent)
		if c.unpriced {
			calls[1].priced = false
		}
		f := c.first
		if f.IsZero() && name != "the log has no call at all" {
			f = first
		}
		if got, why := reckonSpend(pts, calls, f); got != nil || why != c.want {
			t.Errorf("%s: %+v %q, want %q", name, got, why, c.want)
		}
	}
}

// A window of a few hours rolls: its share comes back as it goes, and
// isn't reckoned however many readings it has.
func TestSpendSkipsAShortWindow(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	qs := []provider.SubscriptionQuota{{Provider: "opencode", Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 40, ResetsAt: &reset, Span: 5 * time.Hour}}}}
	p := planSpends(qs, now, now.Add(-time.Hour), func(string) []provider.QuotaHistory { return nil })
	out := p.apply(qs, now.Add(-time.Hour))
	if w := out[0].Windows[0]; w.Spend != nil || w.SpendWhy != provider.SpendShort {
		t.Fatalf("%+v", w)
	}
	if qs[0].Windows[0].SpendWhy != "" {
		t.Fatal("the caller's windows were written")
	}
}

// chen on Discord: an OpenCode plan's card, the provider's one key, names
// no account, and its calls, on that key, none either, so its Tokens row
// said "not reckoned yet" for good. Its whole is now the spend through
// it over its share's fall, from the readings kept since it started.
func TestWithWindowHoldsTellsASoleKeysSpend(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	reset := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	start := now.Add(-7 * time.Hour)
	left := []float64{100, 90, 80, 78, 68, 58, 50}
	spent := []float64{2, 2, 0, 2, 2, 1.6}
	var pts []provider.QuotaPoint
	for i, l := range left {
		pts = append(pts, provider.QuotaPoint{At: start.Add(time.Duration(i) * time.Hour), Left: l, ResetsAt: &reset})
	}
	b, _ := json.Marshal(map[string]map[string][]provider.QuotaPoint{"opencode|": {"Monthly": pts}})
	if err := provider.MergeQuotaHistory(b, now); err != nil {
		t.Fatal(err)
	}
	// claude-opus-4-7 at 25 a million out: 80k out is 2
	Append(Record{Time: start.Add(-48 * time.Hour), Provider: "opencode", Model: "claude-opus-4-7", Output: 10, Status: 200})
	for i, c := range spent {
		if c > 0 {
			Append(Record{Time: start.Add(time.Duration(i)*time.Hour + 30*time.Minute), Provider: "opencode", ProviderKeyName: "main", Model: "claude-opus-4-7", Output: int(math.Round(c / 25 * 1e6)), Status: 200})
		}
	}
	readAt := start.Add(6 * time.Hour)
	cards := []provider.SubscriptionQuota{{Provider: "opencode", ReadAt: &readAt, Windows: []provider.QuotaWindow{{Name: "Monthly", Used: 50, ResetsAt: &reset, Span: 30 * 24 * time.Hour}}}}
	got := WithWindowHolds(cards, now)
	w := got[0].Windows[0]
	if w.Spend == nil || w.SpendWhy != "" {
		t.Fatalf("no spend: %q %+v", w.SpendWhy, w)
	}
	if !near(w.Spend.Cost, 20) || w.Spend.Calls != 5 || !near(w.Spend.Outside, 2) || w.Spend.Sure != "high" {
		t.Errorf("%+v, want 20 from 5 calls, 2 points outside magpie", w.Spend)
	}
	// it goes out as the card's "spend" (the Routing page reads it there)
	j, _ := json.Marshal(provider.QuotaSpan{Spend: w.Spend})
	var m map[string]any
	json.Unmarshal(j, &m)
	if s, _ := m["spend"].(map[string]any); s == nil || s["cost"] != 20.0 {
		t.Errorf("as JSON: %s", j)
	}
	if cards[0].Windows[0].Spend != nil {
		t.Error("the caller's card was written")
	}

	// Two cards of the provider, one without a user: whose calls are
	// whose isn't known, so neither tries.
	two := append(cards, provider.SubscriptionQuota{Provider: "opencode", User: "other", ReadAt: &readAt, Windows: []provider.QuotaWindow{{Name: "Monthly", Used: 10, ResetsAt: &reset, Span: 30 * 24 * time.Hour}}})
	if w := WithWindowHolds(two, now)[0].Windows[0]; w.Spend != nil || w.SpendWhy != "" {
		t.Errorf("with a second card: %+v", w)
	}
}

// chenRow is one stretch of chen's tables (#help, v0.1.5791): the
// reading that ends it, the share left then, and magpie's calls in it,
// how many, what they cost at API prices and their tokens.
type chenRow struct {
	to     string
	left   float64
	calls  int
	cost   float64
	tokens int64
}

// chenSeries is the readings of rows after one at since with left
// sinceLeft, each with reset, and each row's calls spread evenly through
// its stretch, its cost and tokens split among them.
func chenSeries(t *testing.T, since string, sinceLeft float64, reset string, rows []chenRow) ([]provider.QuotaPoint, []spendCall) {
	t.Helper()
	parse := func(s string) time.Time {
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	end := parse(reset)
	pts := []provider.QuotaPoint{{At: parse(since), Left: sinceLeft, ResetsAt: &end}}
	var calls []spendCall
	for _, r := range rows {
		from, to := pts[len(pts)-1].At, parse(r.to)
		for j := range r.calls {
			c := spendCall{at: from.Add(to.Sub(from) * time.Duration(j+1) / time.Duration(r.calls+1)), cost: r.cost / float64(r.calls), tokens: r.tokens / int64(r.calls), priced: true}
			if j == 0 {
				c.tokens += r.tokens % int64(r.calls)
			}
			calls = append(calls, c)
		}
		pts = append(pts, provider.QuotaPoint{At: to, Left: r.left, ResetsAt: &end})
	}
	return pts, calls
}

// chen's OpenCode Go month: deepseek-v4.1-flash on 11-24 and 11-25,
// nine days with no fall, then minimax-m4 from 12-04 at six times its
// price a token. The vendor doesn't follow the API's ratio of the two,
// so the cycle fits whole only at R² 0.75, and was "unsteady"; from where
// the calls changed price and the account lay idle it fits at 0.999.
var chenMonth = []chenRow{
	{"2026-11-24T05:59:28Z", 99, 361, 0.827073, 2036183},
	{"2026-11-24T06:10:45Z", 98, 126, 0.395133, 800449},
	{"2026-11-24T06:53:50Z", 98, 249, 0.697580, 1151632},
	{"2026-11-24T07:01:37Z", 97, 12, 0.028826, 41393},
	{"2026-11-24T07:56:35Z", 97, 213, 0.601063, 948948},
	{"2026-11-24T08:53:50Z", 96, 298, 1.306420, 2305632},
	{"2026-11-24T09:30:06Z", 95, 189, 0.577352, 907841},
	{"2026-11-24T10:44:35Z", 95, 95, 0.334265, 1481852},
	{"2026-11-24T10:53:23Z", 94, 146, 0.263279, 1141011},
	{"2026-11-24T10:59:53Z", 94, 71, 0.181753, 778268},
	{"2026-11-24T11:39:37Z", 93, 259, 0.698521, 3351453},
	{"2026-11-24T14:22:09Z", 93, 332, 0.673445, 2383798},
	{"2026-11-24T15:05:20Z", 92, 63, 0.092827, 409557},
	{"2026-11-24T18:10:03Z", 92, 429, 0.811150, 1805838},
	{"2026-11-25T03:13:56Z", 90, 732, 1.443671, 3684214},
	{"2026-11-25T07:52:08Z", 90, 219, 0.536569, 1567324},
	{"2026-11-25T08:29:29Z", 89, 46, 0.267633, 634694},
	{"2026-11-25T12:00:05Z", 89, 178, 0.605910, 2065779},
	{"2026-11-25T12:20:56Z", 88, 258, 0.357713, 1147584},
	{"2026-11-25T14:14:41Z", 88, 412, 0.927317, 2949377},
	{"2026-11-25T14:16:08Z", 87, 10, 0.048473, 198471},
	{"2026-12-04T06:56:40Z", 87, 76, 0.166168, 605581},
	{"2026-12-04T07:11:49Z", 85, 30, 0.269438, 139174},
	{"2026-12-04T08:54:30Z", 84, 25, 0.210255, 162635},
	{"2026-12-04T10:24:45Z", 68, 157, 2.430030, 1088062},
	{"2026-12-04T10:29:24Z", 67, 5, 0.124676, 39145},
	{"2026-12-04T10:31:53Z", 67, 2, 0.052648, 16162},
	{"2026-12-04T10:36:19Z", 66, 6, 0.126342, 49896},
	{"2026-12-04T10:49:04Z", 64, 9, 0.251867, 109470},
	{"2026-12-05T07:17:10Z", 64, 0, 0, 0},
	{"2026-12-05T07:24:08Z", 63, 0, 0, 0},
	{"2026-12-05T07:27:53Z", 60, 2, 0.387448, 96538},
	{"2026-12-06T02:25:43Z", 60, 0, 0, 0},
	{"2026-12-06T02:25:43Z", 60, 0, 0, 0},
}

func TestReckonSpendFitsAgainFromAnotherModel(t *testing.T) {
	first := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	pts, calls := chenSeries(t, "2026-11-24T03:40:21Z", 99, "2026-12-23T17:42:57Z", chenMonth)
	// the whole cycle, as v0.1.5791 fitted it: chen's 0.749776, drift 0.3961
	if s, why := fitSpend(pts, calls); s != nil || why != provider.SpendUnsteady {
		t.Fatalf("the whole month: %+v %q, want unsteady", s, why)
	}
	check := func(name string, pts []provider.QuotaPoint, calls []spendCall, since time.Time) {
		t.Helper()
		got, why := reckonSpend(pts, calls, first)
		if why != "" || got == nil {
			t.Fatalf("%s: none, %q", name, why)
		}
		// chen: 14.818095 a window, 2.2648553685 a million tokens, R² 0.999154,
		// from 12-04T06:56:40Z (their rows' cost is rounded to 1e-6)
		if math.Abs(got.Cost-14.818095) > 1e-5 || math.Abs(got.PerM-2.2648553685) > 1e-6 || got.R2 != 0.999 ||
			!near(got.Used, 26) || !near(got.Outside, 1) || got.Readings != 13 || got.Calls != 236 || got.Sure != "high" || !got.Since.Equal(since) {
			t.Errorf("%s: %+v, want 14.818095 from 26 points, 1 outside, 13 readings, 236 calls, since %v", name, got, since)
		}
	}
	at := time.Date(2026, 12, 4, 6, 56, 40, 0, time.UTC)
	check("idle nine days and dearer after", pts, calls, at)

	// the price alone: the nine days made 16 hours, the fit still starts
	// where minimax-m4 did
	const early = 8 * 24 * time.Hour
	rows := slices.Clone(chenMonth)
	for i := 21; i < len(rows); i++ {
		to, _ := time.Parse(time.RFC3339, rows[i].to)
		rows[i].to = to.Add(-early).Format(time.RFC3339)
	}
	pts, calls = chenSeries(t, "2026-11-24T03:40:21Z", 99, "2026-12-23T17:42:57Z", rows)
	check("dearer after, not idle", pts, calls, at.Add(-early))
}

// A day or more with no fall, the vendor's price then halved for the
// same calls: the cycle fits from the end of the idle stretch, and its
// spend carried over it is dropped.
func TestReckonSpendFitsAgainAfterAnIdleDay(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pts, calls := spendSeries(start, []float64{100, 98, 96, 94, 92, 90, 90, 80, 70, 60, 50}, []float64{4, 4, 4, 4, 4, 2, 2, 2, 2, 2})
	for i := 6; i < len(pts); i++ {
		pts[i].At = pts[i].At.Add(72 * time.Hour)
	}
	for i := range calls {
		if calls[i].at.After(pts[5].At) {
			calls[i].at = calls[i].at.Add(72 * time.Hour)
		}
	}
	got, why := reckonSpend(pts, calls, start.Add(-time.Hour))
	if why != "" || got == nil || !near(got.Cost, 20) || !near(got.Used, 40) || got.Calls != 4 || got.Readings != 5 || !got.Since.Equal(pts[6].At) {
		t.Fatalf("%+v %q, want 20 from the last 4 calls, since %v", got, why, pts[6].At)
	}
	// short of a day apart, the same readings are one fit, and don't bear it out
	pts, calls = spendSeries(start, []float64{100, 98, 96, 94, 92, 90, 90, 80, 70, 60, 50}, []float64{4, 4, 4, 4, 4, 2, 2, 2, 2, 2})
	if got, why := reckonSpend(pts, calls, start.Add(-time.Hour)); got != nil || why != provider.SpendUnsteady {
		t.Errorf("an hour apart: %+v %q, want unsteady", got, why)
	}
}

// chen's OpenCode Go 7 days, which fitted whole on v0.1.5791 and gave
// the API's spend digit for digit: it gives the same now.
func TestReckonSpendChensSevenDaysAsBefore(t *testing.T) {
	pts, calls := chenSeries(t, "2026-12-04T07:11:49Z", 97, "2026-12-07T00:00:00Z", []chenRow{
		{"2026-12-04T08:54:30Z", 94, 25, 0.210255, 162635},
		{"2026-12-04T10:24:45Z", 62, 157, 2.430030, 1088062},
		{"2026-12-04T10:29:24Z", 61, 5, 0.124676, 39145},
		{"2026-12-04T10:31:53Z", 60, 2, 0.052648, 16162},
		{"2026-12-04T10:36:19Z", 58, 6, 0.126342, 49896},
		{"2026-12-04T10:49:04Z", 55, 9, 0.251867, 109470},
		{"2026-12-05T07:17:10Z", 55, 0, 0, 0},
		{"2026-12-05T07:24:08Z", 52, 0, 0, 0},
		{"2026-12-05T07:27:53Z", 47, 2, 0.387448, 96538},
		{"2026-12-06T02:25:43Z", 47, 0, 0, 0},
		{"2026-12-06T02:25:43Z", 47, 0, 0, 0},
	})
	whole, _ := fitSpend(pts, calls)
	got, why := reckonSpend(pts, calls, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	if why != "" || got == nil || whole == nil || *got != *whole {
		t.Fatalf("%+v %q, want the whole fit %+v", got, why, whole)
	}
	// the API's: cost 7.623970638297872, perM 2.29415957918136, used 47,
	// outside 3, 12 readings, 206 calls, high
	if math.Abs(got.Cost-7.623970638297872) > 1e-5 || math.Abs(got.PerM-2.29415957918136) > 1e-6 || !near(got.Used, 47) || !near(got.Outside, 3) ||
		got.Readings != 12 || got.Calls != 206 || got.Sure != "high" || !got.Since.Equal(pts[0].At) {
		t.Errorf("%+v", got)
	}
}

// chen in #help: Command Code's Credits tells its credits and when they
// come back, but not how long a period runs, so its whole isn't told
// from holds ("span", which the Routing page said as "no reset time").
// Its calls say nothing of credits, so it is reckoned from its readings
// as a share-used window is; a window counted in tokens still isn't.
func TestWithWindowHoldsReckonsCreditsWithNoSpan(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	reset := time.Date(2026, 12, 25, 14, 22, 57, 0, time.UTC)
	start := now.Add(-7 * time.Hour)
	left := []float64{100, 90, 80, 70, 60, 50}
	var pts []provider.QuotaPoint
	for i, l := range left {
		pts = append(pts, provider.QuotaPoint{At: start.Add(time.Duration(i) * time.Hour), Left: l, ResetsAt: &reset})
	}
	const user = "API key …abcd"
	b, _ := json.Marshal(map[string]map[string][]provider.QuotaPoint{"commandcode-plan|" + user: {"Credits": pts, "Tokens": pts}})
	if err := provider.MergeQuotaHistory(b, now); err != nil {
		t.Fatal(err)
	}
	Append(Record{Time: start.Add(-48 * time.Hour), Provider: "commandcode-plan", ProviderAccount: user, Model: "claude-opus-4-7", Output: 10, Status: 200})
	for i := range 5 { // 2 each, at 25 a million out
		Append(Record{Time: start.Add(time.Duration(i)*time.Hour + 30*time.Minute), Provider: "commandcode-plan", ProviderAccount: user, Model: "claude-opus-4-7", Output: 80000, Status: 200})
	}
	readAt := start.Add(5 * time.Hour)
	cards := []provider.SubscriptionQuota{{Provider: "commandcode-plan", User: user, ReadAt: &readAt, Windows: []provider.QuotaWindow{
		{Name: "Credits", Used: 50, Amount: 5, Limit: 10, Unit: "credits", ResetsAt: &reset},
		{Name: "Tokens", Used: 50, Amount: 5e6, Limit: 1e7, Unit: "tokens", ResetsAt: &reset},
	}}}
	got := WithWindowHolds(cards, now)[0]
	c := got.Windows[0]
	if c.HoldsWhy != provider.HoldsNoSpan || c.Holds != nil {
		t.Errorf("Credits holds: %+v why %q, want %q", c.Holds, c.HoldsWhy, provider.HoldsNoSpan)
	}
	if c.Spend == nil || c.SpendWhy != "" || !near(c.Spend.Cost, 20) || c.Spend.Calls != 5 {
		t.Errorf("Credits spend: %+v why %q, want 20 from 5 calls", c.Spend, c.SpendWhy)
	}
	if tk := got.Windows[1]; tk.Spend != nil || tk.SpendWhy != "" {
		t.Errorf("Tokens: %+v why %q, want neither", tk.Spend, tk.SpendWhy)
	}
	// no reset at all is still no clock
	if _, _, why := holdsBounds(provider.SubscriptionQuota{User: user}, provider.QuotaWindow{Name: "Credits", Used: 50}, now); why != provider.HoldsNoClock {
		t.Errorf("no reset: %q", why)
	}
}

// poolHistory writes rows of an account's window with no reset to the
// quota history, an hour apart from start: what was left of whole
// credits, and logs magpie's calls costing cost each in the stretch
// before each row (none for 0), at 25 a million out.
func poolHistory(t *testing.T, prov, user, name string, start time.Time, rows [][3]float64) {
	t.Helper()
	var pts []provider.QuotaPoint
	for i, r := range rows {
		pts = append(pts, provider.QuotaPoint{At: start.Add(time.Duration(i) * time.Hour), Left: 100 * r[0] / r[1], Limit: r[1]})
	}
	b, _ := json.Marshal(map[string]map[string][]provider.QuotaPoint{prov + "|" + user: {name: pts}})
	if err := provider.MergeQuotaHistory(b, start.Add(time.Duration(len(rows))*time.Hour)); err != nil {
		t.Fatal(err)
	}
	Append(Record{Time: start.Add(-48 * time.Hour), Provider: prov, ProviderAccount: user, Model: "claude-opus-4-7", Output: 10, Status: 200})
	for i, r := range rows {
		if i > 0 && r[2] > 0 {
			Append(Record{Time: start.Add(time.Duration(i)*time.Hour - 30*time.Minute), Provider: prov, ProviderAccount: user, Model: "claude-opus-4-7", Output: int(math.Round(r[2] / 25 * 1e6)), Status: 200})
		}
	}
}

// chen on Discord (v0.1.5847): Raccoon's Daily pool, 3,435 of 4,200
// credits, no reset, said "too few readings" on every account. Its 300
// credits a day (7% of the pool) read as the window starting again, so
// only the readings since that morning's grant were reckoned from. A
// grant now carries the readings across, each told in credits: 200 a
// call at 2 dollars, over a grant that kept the whole and one that grew
// it from 3,900, is 4,200 credits for 42 dollars. The calls in the
// stretch of a grant go with it.
func TestWithWindowHoldsReckonsAPoolAcrossItsGrants(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	start := now.Add(-10 * time.Hour)
	const user = "r@example.com"
	poolHistory(t, "raccoon", user, "Daily pool", start, [][3]float64{
		{3700, 3900, 0}, {3500, 3900, 2}, {3300, 3900, 2},
		{3900, 4200, 2}, // a grant of 300 and the whole grown by it: +600 less 200 spent beside
		{3700, 4200, 2}, {3500, 4200, 2},
		{3800, 4200, 0}, // 300 more, a week's grant lapsed spent
		{3600, 4200, 2}, {3400, 4200, 2},
	})
	readAt := start.Add(8 * time.Hour)
	cards := []provider.SubscriptionQuota{{Provider: "raccoon", User: user, ReadAt: &readAt, Windows: []provider.QuotaWindow{
		{Name: "Daily pool", Used: 100 * 800.0 / 4200, Amount: 800, Limit: 4200, Unit: "credits"},
	}}}
	w := WithWindowHolds(cards, now)[0].Windows[0]
	if w.Spend == nil || w.SpendWhy != "" {
		t.Fatalf("no spend: %q %+v", w.SpendWhy, w)
	}
	if math.Abs(w.Spend.Cost-42) > 1e-6 || w.Spend.Calls != 6 || w.Spend.Outside != 0 || w.Spend.Readings != 9 {
		t.Errorf("%+v, want 42 dollars from 6 calls and 9 readings", w.Spend)
	}
	if w.HoldsWhy != provider.HoldsNoClock {
		t.Errorf("holds why %q", w.HoldsWhy)
	}
}

// chen on Discord (v0.1.5847): Meoo's 积分用量, 0 of 22,795 credits on
// each of four accounts, said only "used up". A daily login's 2,000
// credits started it again each day, so a day's readings were too few.
// Carried across the grant, the readings that ran it out tell its whole:
// 8,000 credits for 8 dollars, 22,795 for 22.795, measured to the end.
func TestWithWindowHoldsReckonsAUsedUpPool(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	start := now.Add(-8 * time.Hour)
	const user = "m@example.com"
	poolHistory(t, "meoo", user, "积分用量", start, [][3]float64{
		{6000, 22795, 0}, {4000, 22795, 2}, {2000, 22795, 2}, {0, 22795, 2},
		{2000, 22795, 0}, // the day's login
		{1000, 22795, 1}, {0, 22795, 1},
	})
	readAt := start.Add(6 * time.Hour)
	cards := []provider.SubscriptionQuota{{Provider: "meoo", User: user, ReadAt: &readAt, Windows: []provider.QuotaWindow{
		{Name: "积分用量", Used: 100, Amount: 22795, Limit: 22795, Unit: "积分"},
	}}}
	w := WithWindowHolds(cards, now)[0].Windows[0]
	if w.Spend == nil || w.SpendWhy != "" {
		t.Fatalf("no spend: %q %+v", w.SpendWhy, w)
	}
	if math.Abs(w.Spend.Cost-22.795) > 1e-6 || w.Spend.Sure != "measured" {
		t.Errorf("%+v, want 22.795 dollars, measured", w.Spend)
	}
}

// A window with no reset that tells no whole is started again by a rise,
// as before: its percents of before and after aren't known to be of one
// whole.
func TestCycleReadingsCutsAPoolWithNoWhole(t *testing.T) {
	start := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	pts := []provider.QuotaPoint{{At: start, Left: 80}, {At: start.Add(time.Hour), Left: 60}, {At: start.Add(2 * time.Hour), Left: 90}, {At: start.Add(3 * time.Hour), Left: 85}}
	got := cycleReadings(pts, provider.QuotaWindow{Name: "Credits", Used: 15}, start.Add(3*time.Hour))
	if len(got) != 2 || got[0].Left != 90 {
		t.Errorf("%+v, want the readings since the rise", got)
	}
	// telling their wholes, the rise is a grant and the readings carry,
	// each a percent of the last whole
	for i := range pts {
		pts[i].Limit = 1000
	}
	pts[0].Limit, pts[1].Limit = 500, 500
	got = cycleReadings(pts, provider.QuotaWindow{Name: "Credits", Used: 15, Limit: 1000}, start.Add(3*time.Hour))
	if len(got) != 4 || got[0].Left != 40 || got[1].Left != 30 || got[3].Left != 85 {
		t.Errorf("%+v, want all four, 40 and 30 of the last whole", got)
	}
}
