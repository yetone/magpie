package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// wholeLogHolds is WithWindowHolds with every call of the log read and
// handed over, as it was before a block told whose calls it holds.
func wholeLogHolds(qs []provider.SubscriptionQuota, now time.Time) []provider.SubscriptionQuota {
	hist := func(prov string) []provider.QuotaHistory {
		return provider.QuotaHistories(now.Add(-spendKept), prov, "")
	}
	s := readLogSnapshot()
	priceOf, renamed, same := apiPricer(), provider.UsageRenames(), provider.SamePlanAccounts()
	since, ok := holdsSince(qs, now)
	if !ok {
		spends := planSpends(qs, now, time.Time{}, hist)
		out := carryHolds(windowHolds(qs, now, time.Time{}, nil, provider.Renames{}, nil, nil, func(func(Record)) {}), now)
		if _, wait := spends.since(); !wait {
			return spends.apply(out, time.Time{})
		}
		s.visit(time.Time{}, func(r Record) { spends.see(qs, r, priceOf, renamed, same) })
		return spends.apply(out, s.firstOwn)
	}
	h := provider.QuotaHistories(since, "", "")
	started := withRecordedWindowStarts(qs, h, now)
	dry := dryRuns(started, h, now)
	spends := planSpends(started, now, s.firstOwn, hist)
	out := windowHolds(started, now, s.firstOwn, priceOf, renamed, same, dry, func(fn func(Record)) {
		s.visit(time.Time{}, func(r Record) {
			spends.see(started, r, priceOf, renamed, same)
			if !r.Time.Before(since) {
				fn(r)
			}
		})
	})
	return spends.apply(carryHolds(withSpansOf(out, qs), now), s.firstOwn)
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// logCalls adds calls to the usage log, in one write.
func logCalls(t *testing.T, calls ...Record) {
	t.Helper()
	var b []byte
	for _, r := range calls {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b = append(append(b, line...), '\n')
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
}

// wholeLogPast is HistoricalWindowHolds with every call before to handed
// over.
func wholeLogPast(cards []provider.SubscriptionQuota, hist []provider.QuotaHistory, from, to time.Time) []provider.SubscriptionQuota {
	snapshots, past := pastWindows(cards, hist, from, to)
	s := readLogSnapshot()
	return windowHolds(snapshots, to, s.firstOwn, apiPricer(), provider.UsageRenames(), provider.SamePlanAccounts(), dryRuns(snapshots, past, to), func(fn func(Record)) {
		s.visit(time.Time{}, func(r Record) {
			if r.Time.Before(to) {
				fn(r)
			}
		})
	})
}

// The windows of a card are reckoned from the blocks that hold a call of
// its account and no others, and come out as they do from the whole log,
// to the last bit: for accounts, plan keys, a renamed provider's, an id
// that went from one provider to another, one ChatGPT account signed in
// twice, the only key of a provider, dry runs and a pool's spend, over
// logs of random calls, refused, told by an app and without a token among
// them; on the pass that learns what a block holds and on those after it.
func TestWindowHoldsFromItsCallersBlocksAreTheWholeLogs(t *testing.T) {
	var holds, spent, dried, skipped, pasts int
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			holdsHome(t)
			rnd := rand.New(rand.NewPCG(seed, 7))
			now := holdClock(t, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
			ago := func(h float64) time.Time { return now.Add(-time.Duration(h * float64(time.Hour))) }
			at := func(h float64) *time.Time { t := ago(h); return &t }
			// "moved" was "before"; "taken" was "hub"'s id until 40 hours ago
			writeJSON(t, provider.Path(), map[string]any{"providers": []map[string]any{
				{"id": "moved", "name": "Moved", "chat": "https://moved.example/v1", "was": []string{"before"}},
				{"id": "hub", "name": "Hub", "chat": "https://hub.example/v1", "gave": []map[string]any{{"id": "taken", "until": ago(40)}}},
				{"id": "taken", "name": "Taken", "chat": "https://taken.example/v1"},
			}})
			samePlanLogins(t, [4]string{"codex", "a@example.com", "acc-1", "u-1"}, [4]string{provider.ChatGPTAPIID, "a@example.com", "acc-1", "u-1"})
			reset, monthly := now.Add(30*time.Hour), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
			var month, pool []provider.QuotaPoint
			for i, l := range []float64{100, 90, 80, 78, 68, 58, 50} {
				month = append(month, provider.QuotaPoint{At: ago(float64(8 - i)), Left: l, ResetsAt: &monthly})
			}
			for i, l := range []float64{3700, 3500, 3300, 3100, 2900} {
				pool = append(pool, provider.QuotaPoint{At: ago(float64(9 - i)), Left: 100 * l / 3900, Limit: 3900})
			}
			b, _ := json.Marshal(map[string]map[string][]provider.QuotaPoint{
				"codex|a@example.com": {
					"5 hours": {{At: ago(30), Left: 20, ResetsAt: at(26)}, {At: ago(29), Left: 0, ResetsAt: at(26)}, {At: ago(25), Left: 100, ResetsAt: at(21)}},
					"7 days":  {{At: ago(30), Left: 80, ResetsAt: &reset}, {At: ago(1), Left: 40, ResetsAt: &reset}},
				},
				"moved|main": {"5 hours": {{At: ago(60), Left: 0, ResetsAt: at(57)}, {At: ago(56), Left: 90, ResetsAt: at(52)}}},
				// the week ran dry after the five hours' last reading, and a
				// call answered after both says its calls may be credits'
				"claude|d@example.com": {
					"5 hours": {{At: ago(49), Left: 60, ResetsAt: at(47)}, {At: ago(48), Left: 50, ResetsAt: at(47)}},
					"7 days":  {{At: ago(50), Left: 5, ResetsAt: at(20)}, {At: ago(47.5), Left: 0, ResetsAt: at(20)}, {At: ago(19), Left: 100, ResetsAt: &reset}},
				},
				"claude|e@example.com": {"7 days": {{At: ago(3.5), Left: 5, ResetsAt: &reset}, {At: ago(1.5), Left: 0, ResetsAt: &reset}}},
				"opencode|":            {"Monthly": month},
				"raccoon|r@x.test":     {"Daily pool": pool},
			})
			if err := provider.MergeQuotaHistory(b, now); err != nil {
				t.Fatal(err)
			}
			five := now.Add(2 * time.Hour)
			windows := func(used float64) []provider.QuotaWindow {
				return []provider.QuotaWindow{
					{Name: "5 hours", Used: used, ResetsAt: &five, Span: 5 * time.Hour},
					{Name: "7 days", Used: used / 2, ResetsAt: &reset, Span: 7 * 24 * time.Hour},
				}
			}
			var cards []provider.SubscriptionQuota
			for _, c := range []provider.SubscriptionQuota{
				{Provider: "codex", User: "A@example.com", Windows: windows(60)},
				{Provider: "claude", User: "b@example.com", Windows: windows(20)},
				{Provider: "moved", User: "main", Windows: windows(30)},
				// read before it gave "taken" away, whose own window is later
				{Provider: "hub", User: "main", ReadAt: at(45), Windows: windows(40)[1:]},
				{Provider: "taken", User: "main", Windows: windows(50)[:1]},
				{Provider: "opencode", ReadAt: at(2), Windows: []provider.QuotaWindow{{Name: "Monthly", Used: 50, ResetsAt: &monthly, Span: 30 * 24 * time.Hour}}},
				{Provider: "raccoon", User: "r@x.test", ReadAt: at(5), Windows: []provider.QuotaWindow{{Name: "Daily pool", Used: 100 * 1000.0 / 3900, Amount: 1000, Limit: 3900, Unit: "credits"}}},
				{Provider: "idle", User: "nobody", Windows: windows(10)},
				{Provider: "claude", User: "d@example.com", Windows: windows(20)[:1]},
				{Provider: "claude", User: "e@example.com", ReadAt: at(2), Windows: windows(60)[:1]},
			} {
				if c.ReadAt == nil {
					c.ReadAt = &now
				}
				if rnd.IntN(4) > 0 || seed == 0 {
					cards = append(cards, c)
				}
			}
			if seed == 11 { // a spend alone, no window with a clock
				cards = []provider.SubscriptionQuota{{Provider: "raccoon", User: "r@x.test", ReadAt: at(5), Windows: []provider.QuotaWindow{{Name: "Daily pool", Used: 100 * 1000.0 / 3900, Amount: 1000, Limit: 3900, Unit: "credits"}}}}
			}
			callers := []Record{
				{Provider: "codex", ProviderAccount: "a@example.com"}, {Provider: "codex", ProviderAccount: "other@example.com"},
				{Provider: provider.ChatGPTAPIID, ProviderAccount: "a@example.com"}, {Provider: "claude", ProviderAccount: "B@example.com"},
				{Provider: "claude", ProviderAccount: "c@example.com"}, {Provider: "moved", ProviderKeyName: "main"},
				{Provider: "before", ProviderKeyName: "main"}, {Provider: "hub", ProviderKeyName: "main"},
				{Provider: "taken", ProviderKeyName: "main"}, {Provider: "taken", ProviderKeyName: "second"},
			}
			spends := []Record{{Provider: "opencode", ProviderKeyName: "k1"}, {Provider: "raccoon", ProviderAccount: "r@x.test"}}
			if seed%3 == 2 { // calls that don't fit what the readings say was spent
				callers = append(callers, spends...)
			}
			busy := []Record{{Provider: "relay", ProviderKeyName: "main"}, {Provider: "gemini", ProviderAccount: "a@example.com"}, {}}
			recs := []Record{{Time: ago(24 * 12), Provider: "relay", Model: "m", Input: 1, Status: 200}}
			const calls = 9 * logBlockRows
			for i := range calls {
				// a stretch of the log in three is of none of the cards'
				from := callers
				if i/600%3 == 2 {
					from = busy
				}
				r := from[rnd.IntN(len(from))]
				r.Time = ago(24*10*(1-float64(i)/calls) - 0.001)
				r.Model = []string{"claude-opus-4-7", "gpt-5.5", "claude-sonnet-4-6", "unpriced"}[rnd.IntN(4)]
				r.Input, r.Output, r.CacheRead, r.Status = rnd.IntN(90000), rnd.IntN(9000), rnd.IntN(5000), 200
				switch rnd.IntN(12) {
				case 0:
					r.Status = 429
				case 1:
					r.Input, r.Output = 0, 0
				case 2:
					r.Source = SourceReported
				case 3:
					r.Rejected = true
				}
				recs = append(recs, r)
			}
			for i, c := range []float64{2, 2, 0, 2, 2, 1.6, -2, -2, -2, -2} { // dollars before each reading, at 25 a million out
				r, h := spends[0], 7.5-float64(i)
				if c < 0 {
					r, h, c = spends[1], 14.5-float64(i), -c
				}
				if c > 0 {
					r.Time, r.Model, r.Output, r.Status = ago(h), "claude-opus-4-7", int(math.Round(c/25*1e6)), 200
					recs = append(recs, r)
				}
			}
			for _, c := range []struct {
				who string
				ago float64
			}{{"d", 49}, {"d", 46}, {"d", 1}, {"e", 2.75}, {"e", 1}} {
				recs = append(recs, Record{Time: ago(c.ago), Provider: "claude", ProviderAccount: c.who + "@example.com", Model: "claude-opus-4-7", Input: 5000, Status: 200})
			}
			slices.SortFunc(recs, func(a, b Record) int { return a.Time.Compare(b.Time) })
			logCalls(t, recs...)
			want, _ := json.Marshal(wholeLogHolds(cards, now))
			decoded := 0
			callersDecoding = func(*rowChunk) { decoded++ }
			t.Cleanup(func() { callersDecoding = nil })
			for pass := range 3 {
				decoded = 0
				got, _ := json.Marshal(WithWindowHolds(cards, now))
				if string(got) != string(want) {
					t.Fatalf("pass %d:\n%s\nwant, from the whole log:\n%s", pass, got, want)
				}
			}
			skipped += len(readLogSnapshot().blocks) - decoded
			for _, q := range WithWindowHolds(cards, now) {
				for _, w := range q.Windows {
					if w.Holds != nil {
						holds++
					}
					if w.Spend != nil {
						spent++
					}
					if w.HoldsWhy == provider.HoldsCredits {
						dried++
					}
				}
			}
			// the last block, packed anew with each call: a call of a card's
			// that only it holds is counted on the next pass
			logCalls(t, Record{Time: ago(0.0005), Provider: "claude", ProviderAccount: "b@example.com", Model: "claude-opus-4-7", Input: 123456, Status: 200},
				Record{Time: ago(0.0004), Provider: "raccoon", ProviderAccount: "r@x.test", Model: "claude-opus-4-7", Input: 1234, Status: 200})
			want2, _ := json.Marshal(wholeLogHolds(cards, now))
			got, _ := json.Marshal(WithWindowHolds(cards, now))
			if string(got) != string(want2) {
				t.Fatalf("after two calls more:\n%s\nwant\n%s", got, want2)
			}
			// each past window at its own last reading
			hist := provider.QuotaHistories(ago(24*9), "", "")
			for i := range hist {
				for j := range hist[i].Lines {
					for k := range hist[i].Lines[j].Points {
						p := &hist[i].Lines[j].Points[k]
						if p.ResetsAt != nil && p.Start == nil {
							p.Start = at(24 * 5)
						}
					}
				}
			}
			for _, to := range []time.Time{now, ago(20), ago(47)} {
				past := HistoricalWindowHolds(cards, hist, ago(24*8), to)
				for _, q := range past {
					if q.Windows[0].Holds != nil {
						pasts++
					}
				}
				got, _ = json.Marshal(past)
				want, _ := json.Marshal(wholeLogPast(cards, hist, ago(24*8), to))
				if string(got) != string(want) {
					t.Fatalf("past windows before %v:\n%s\nwant\n%s", to, got, want)
				}
			}
		})
	}
	if t.Failed() {
		return
	}
	t.Logf("%d holds, %d spends, %d dry, %d past, %d blocks passed over", holds, spent, dried, pasts, skipped)
	if holds < 20 || spent < 8 || dried == 0 || pasts < 4 || skipped < 12 {
		t.Errorf("too little to compare: %d holds, %d spends, %d dry, %d past, %d blocks passed over", holds, spent, dried, pasts, skipped)
	}
}

// callersBlocks is the blocks a pass for cards decodes.
func callersBlocks(t *testing.T, cards []provider.SubscriptionQuota, now time.Time) (blocks []int) {
	t.Helper()
	s := readLogSnapshot()
	callersDecoding = func(c *rowChunk) {
		for i, b := range s.blocks {
			if b == c {
				blocks = append(blocks, i)
			}
		}
	}
	defer func() { callersDecoding = nil }()
	WithWindowHolds(cards, now)
	return blocks
}

// A pass for the cards' windows, asked for once a minute while Routing or
// Providers is in sight, unpacks the blocks that hold a call one of them
// may count: not the ones with other accounts' calls, or the account's own
// from before its window began, or only refused and token-less ones. It
// unpacked them all, and made each call in them a Record.
func TestWindowHoldsUnpacksOnlyItsCallersBlocks(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	const blocks = 7
	var recs []Record
	for i := range blocks * logBlockRows {
		r := Record{Time: now.Add(-time.Duration(blocks*logBlockRows-i) * 3 * time.Minute), Provider: "relay", ProviderKeyName: "k", Model: "gpt-5.5", Input: 100, Status: 200}
		if i%logBlockRows == 9 { // one call in a block
			switch i / logBlockRows {
			case 0, 2, 5: // the first is before the week began
				r.Provider, r.ProviderKeyName, r.ProviderAccount = "claude", "", "b@example.com"
			case 3:
				r.Provider, r.ProviderKeyName, r.ProviderAccount, r.Input = "claude", "", "b@example.com", 0
			case 4:
				r.Provider, r.ProviderKeyName, r.ProviderAccount, r.Source = "claude", "", "b@example.com", SourceReported
			}
		}
		if i == 3*logBlockRows+20 { // another card's, from before its five hours
			r.Provider, r.ProviderKeyName, r.ProviderAccount = "claude", "", "c@example.com"
		}
		recs = append(recs, r)
	}
	logCalls(t, recs...)
	five, reset := now.Add(time.Hour), recs[2*logBlockRows].Time.Add(7*24*time.Hour)
	cards := []provider.SubscriptionQuota{
		{Provider: "claude", User: "b@example.com", ReadAt: &now, Windows: []provider.QuotaWindow{{Name: "7 days", Used: 50, ResetsAt: &reset, Span: 7 * 24 * time.Hour}}},
		{Provider: "claude", User: "c@example.com", ReadAt: &now, Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 50, ResetsAt: &five, Span: 5 * time.Hour}}},
	}
	if got := callersBlocks(t, cards, now); len(got) < blocks-2 {
		t.Fatalf("the first pass unpacked blocks %v, and can't know what is in the rest", got)
	}
	if got := callersBlocks(t, cards, now); fmt.Sprint(got) != "[2 5]" {
		t.Fatalf("unpacked blocks %v, want the two with a call the window counts, [2 5]", got)
	}
	if h := WithWindowHolds(cards, now)[0].Windows[0].Holds; h == nil || h.Routed.Calls != 2 || h.Routed.Tokens != 200 {
		t.Fatalf("holds %+v, want 2 calls of 100 tokens", h)
	}
	// a call logged since is in a block packed anew, which is read
	logCalls(t, Record{Time: now.Add(-time.Second), Provider: "claude", ProviderAccount: "b@example.com", Model: "gpt-5.5", Input: 50, Status: 200})
	last := len(readLogSnapshot().blocks) - 1
	for range 2 {
		if got := callersBlocks(t, cards, now); fmt.Sprint(got) != fmt.Sprint([]int{2, 5, last}) {
			t.Fatalf("unpacked blocks %v, want 2, 5 and the last, %d", got, last)
		}
	}
	if h := WithWindowHolds(cards, now)[0].Windows[0].Holds; h == nil || h.Routed.Calls != 3 || h.Routed.Tokens != 250 {
		t.Fatalf("holds %+v, want 3 calls, 250 tokens", h)
	}
}

// What a block holds is kept only when all of it was read: one that can't
// be unpacked reads as empty, and kept as that its calls would be left out
// of every window from then on. Blocks the log has no more are let go.
func TestBlockCallersKeepWhatWasRead(t *testing.T) {
	block := func(calls int) (packed, open *rowChunk) {
		open = &rowChunk{Strings: []string{""}}
		for range calls {
			open.Rows = append(open.Rows, packedRow{})
		}
		return &rowChunk{serial: nextChunkSerial(), Archive: []byte{1}, Count: calls}, open
	}
	var b callersByBlock
	packed, _ := block(3)
	b.learn(packed, &rowChunk{}, nil)
	if in, ok := b.of(packed); ok {
		t.Errorf("a block that couldn't be read is kept as holding %v", in)
	}
	unnamed, open := block(0)
	unnamed.serial = 0
	b.learn(unnamed, open, nil)
	if _, ok := b.of(unnamed); ok || len(b.m) > 0 {
		t.Error("a block with no serial is kept, for the next with none to be read as")
	}
	var live []*rowChunk
	for range 70 {
		packed, open := block(0)
		b.learn(packed, open, nil)
		live = append(live, packed)
	}
	log := live[60:]
	b.prune(live) // the whole log's: nothing to let go
	if len(b.m) != 70 {
		t.Fatalf("%d blocks kept of a log of 70", len(b.m))
	}
	for range 20 {
		packed, open := block(0)
		b.learn(packed, open, nil)
	}
	b.prune(log)
	if len(b.m) != len(log) {
		t.Errorf("%d blocks kept, want the log's %d", len(b.m), len(log))
	}
	for _, c := range log {
		if _, ok := b.of(c); !ok {
			t.Error("a block of the log's was let go")
		}
	}
}

// A pass prices a provider's models with the provider looked up once: each
// lookup stats every file a provider is read from. So one deleted while
// the pass runs still prices its other models, and the next pass, which
// looks again, has no price of it.
func TestHoldsPriceLooksAProviderUpOnce(t *testing.T) {
	holdsHome(t)
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"groq":{"id":"groq","api":"https://api.groq.example/v1","models":{
"vend/alpha":{"id":"vend/alpha","cost":{"input":1,"output":2}},"vend/beta":{"id":"vend/beta","cost":{"input":3,"output":4}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	writeJSON(t, provider.Path(), map[string]any{"providers": []map[string]any{{"id": "groq", "name": "Groq", "chat": "https://api.groq.example/v1", "models": []string{"vend/alpha", "vend/beta"}}}})
	call := func(model string) Record {
		return Record{Time: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), Provider: "groq", Model: model, Input: 1, Status: 200}
	}
	pass := apiPricer()
	if pr := pass(call("vend/alpha")); pr == nil || pr.Input != 1 {
		t.Fatalf("alpha's price %+v, want its provider's, 1 in", pr)
	}
	writeJSON(t, provider.Path(), map[string]any{"providers": []map[string]any{}})
	if pr := pass(call("vend/beta")); pr == nil || pr.Input != 3 {
		t.Errorf("beta's price %+v: its provider was looked up again in one pass", pr)
	}
	if pr := apiPricer()(call("vend/beta")); pr != nil {
		t.Errorf("the next pass prices beta at %+v, of a provider that is gone", pr)
	}
}
