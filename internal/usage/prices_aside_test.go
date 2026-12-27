package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// asideSteps are the steps of the asks behind the page, each held until
// the test lets it go.
type asideSteps struct {
	t    *testing.T
	mu   sync.Mutex
	n    map[string]int
	hold map[string]chan struct{}
	at   chan string
}

// asideOn is a magpie that serves pages: a new catalog's prices are asked
// behind them, in milliseconds rather than seconds.
func asideOn(t *testing.T) *asideSteps {
	t.Helper()
	s := &asideSteps{t: t, n: map[string]int{}, hold: map[string]chan struct{}{}, at: make(chan string, 1000)}
	after, again, most := asideAfter, asideAgain, asideMost
	asideAfter, asideAgain, asideMost = time.Millisecond, 5*time.Millisecond, 20*time.Millisecond
	asideStep = func(step string) {
		s.mu.Lock()
		s.n[step]++
		hold := s.hold[step]
		s.mu.Unlock()
		s.at <- step
		if hold != nil {
			<-hold
		}
	}
	PricesAside(true)
	t.Cleanup(func() {
		s.free()
		s.quit()
		asideStep = nil
		asideAfter, asideAgain, asideMost = after, again, most
	})
	return s
}

// stopAt has the ask wait at step until it is let go.
func (s *asideSteps) stopAt(step string) (let func()) {
	hold := make(chan struct{})
	s.mu.Lock()
	s.hold[step] = hold
	s.mu.Unlock()
	return sync.OnceFunc(func() {
		s.mu.Lock()
		if s.hold[step] == hold {
			delete(s.hold, step)
		}
		s.mu.Unlock()
		close(hold)
	})
}

func (s *asideSteps) free() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for step, hold := range s.hold {
		delete(s.hold, step)
		close(hold)
	}
}

func (s *asideSteps) count(step string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n[step]
}

// reach waits for the ask to be at step.
func (s *asideSteps) reach(step string) {
	s.t.Helper()
	for end := time.After(2 * time.Minute); ; {
		select {
		case got := <-s.at:
			if got == step {
				return
			}
		case <-end:
			s.t.Fatalf("the ask never came to %q", step)
		}
	}
}

func (s *asideSteps) wait() {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := PricesAsked(ctx); err != nil {
		s.t.Fatal(err)
	}
}

// quit ends the ask, wherever it is, and what is kept in memory.
func (s *asideSteps) quit() {
	PricesAside(false)
	s.wait()
	requestDiskSaves.Wait()
	saveAsks()
	asks.Lock()
	asks.path, keyed = "", ""
	asks.Unlock()
	requestCache.Lock()
	requestCache.root, requestCache.meta = "", ""
	requestCache.Unlock()
}

// quitHeld quits while the ask is held at a step, and only then lets it
// go: let go first, it could be through before the quit.
func (s *asideSteps) quitHeld(let func()) {
	PricesAside(false)
	let()
	s.quit()
}

// asideDays is how many days the ledger below has a call of each model.
const asideDays = 40

// asideLedger is a home with a call a day of openai/m, which the catalog
// prices, and one of openai/n, priced when n is given. It returns what
// writes the catalog again.
func asideLedger(t *testing.T) (write func(m, n float64)) {
	t.Helper()
	pageHome(t)
	// no plugin host is started to list a test's plugins
	listed := plugin.ListInBackground(false)
	t.Cleanup(func() { plugin.ListInBackground(listed) })
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	build := catalog.Build
	t.Cleanup(func() { catalog.Build = build })
	catalog.Build = "v0.1.1"
	at := time.Now().Add(-3 * time.Hour)
	write = func(m, n float64) {
		t.Helper()
		b := fmt.Sprintf(`"m":{"id":"m","cost":{"input":%v,"output":8}}`, m)
		if n > 0 {
			b += fmt.Sprintf(`,"n":{"id":"n","cost":{"input":%v,"output":8}}`, n)
		}
		b = `{"openai":{"id":"openai","models":{` + b + `}}}`
		if err := os.WriteFile(catalog.CachePath(), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Remove(lastgood.Bak(catalog.CachePath()))
		at = at.Add(time.Minute)
		os.Chtimes(catalog.CachePath(), at, at)
		catalog.Reset()
	}
	write(2, 0)
	for d := range asideDays {
		for i, m := range []string{"m", "n"} {
			Append(Record{RouteID: int64(100*(i+1) + d), Time: now.AddDate(0, 0, -d).Add(-time.Hour), Agent: "pi", Provider: "openai", Model: m, Requested: "openai/" + m, Input: 1e6, Status: 200})
		}
	}
	return write
}

// asideShows is what the Requests page and the heatmap show of the ledger.
func asideShows(t *testing.T, what string, cost float64, unpriced int) {
	t.Helper()
	p := QueryPage(All, Filter{}, 0, 50)
	h := HeatmapOf(Filter{})
	hCost, hUnpriced, hCalls := 0.0, 0, 0
	for _, d := range h.Days {
		hCost, hUnpriced, hCalls = hCost+d.Cost, hUnpriced+d.Unpriced, hCalls+d.Calls
	}
	if math.Abs(p.Sum.Cost-cost) > 1e-6 || p.Sum.Unpriced != unpriced || p.Sum.Calls != 2*asideDays {
		t.Errorf("%s: the page says $%v, %d without a price of %d calls, want $%v and %d of %d", what, p.Sum.Cost, p.Sum.Unpriced, p.Sum.Calls, cost, unpriced, 2*asideDays)
	}
	if math.Abs(hCost-cost) > 1e-6 || hUnpriced != unpriced || hCalls != 2*asideDays {
		t.Errorf("%s: the heatmap says $%v, %d without a price of %d calls, want $%v and %d of %d", what, hCost, hUnpriced, hCalls, cost, unpriced, 2*asideDays)
	}
}

func asideState() catalogAsks {
	asks.Lock()
	defer asks.Unlock()
	loadAsks()
	return asks.state
}

// A page never waits for a new catalog's prices to be asked, nor for the
// days to be counted again: it shows the figures from before until they
// are, and then the new ones. "No price" is an answer as a price is: n's
// calls, which had none, are counted again when it has one.
func TestPricesAskedBehindThePage(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	base, key := asideState().Base, usagePriceCacheKey(Clock())

	ask, count, counted := s.stopAt("ask"), s.stopAt("count"), s.stopAt("counted")
	write(2, 3)
	asideShows(t, "while the prices are asked", 2*asideDays, asideDays)
	s.reach("ask")
	asideShows(t, "while the prices are asked", 2*asideDays, asideDays)
	ask()
	s.reach("count")
	asideShows(t, "while the days are counted", 2*asideDays, asideDays)
	count()
	s.reach("counted")
	asideShows(t, "once they are, not yet shown", 2*asideDays, asideDays)
	if got := asideState().Base; got != base {
		t.Errorf("the rows are named %s before they are shown", got)
	}
	open := usagePriceCacheKey(Clock())
	counted()
	s.wait()
	asideShows(t, "asked and counted", 5*asideDays, 0)
	if s.count("count") != 1 {
		t.Errorf("the days were counted %d times", s.count("count"))
	}
	if now := usagePriceCacheKey(Clock()); now == key || now == open {
		t.Error("a page left open isn't told of the new figures")
	}
	// and it is over: asked once, no question kept for the next start
	st := asideState()
	if _, ok := st.Asks[heldAsk]; ok || st.Checked != catalog.DiskKey() || st.Base != st.Checked {
		t.Errorf("not taken as asked: %+v", st)
	}
	n := s.count("ask")
	asideShows(t, "again", 5*asideDays, 0)
	s.quit()
	PricesAside(true)
	asideShows(t, "started again", 5*asideDays, 0)
	s.wait()
	if s.count("ask") != n {
		t.Error("asked again with nothing changed")
	}
	// the price gone again is a change too
	ask = s.stopAt("ask")
	write(2, 0)
	asideShows(t, "while asked again", 5*asideDays, 0)
	ask()
	s.wait()
	asideShows(t, "without a price again", 2*asideDays, asideDays)
}

// An update asks each price once, and counts nothing when all are answered
// as before.
func TestAnUpdateThatPricesTheSameCountsNothing(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	before := asideState()
	for i, change := range []func(){
		func() { catalog.Build = "v0.1.2" },
		func() { catalog.Build = "v0.1.3" },
		func() { write(2, 0); catalog.Build = "v0.1.4" },
	} {
		change()
		asideShows(t, "updated", 2*asideDays, asideDays)
		s.wait()
		if s.count("ask") != i+1 || s.count("count") != 0 {
			t.Fatalf("update %d: asked %d times, counted %d", i, s.count("ask"), s.count("count"))
		}
		if st := asideState(); st.Base != before.Base || st.Checked != catalog.DiskKey() || !reflect.DeepEqual(st.Asks, before.Asks) {
			t.Fatalf("update %d: %+v, want the answers of %+v", i, st, before)
		}
	}
	// a build whose rules answer otherwise is one that changed the catalog,
	// as far as the rows go: TestFinishedDaysPricedByTheNewRules
}

// An ask is waited for until what it learned is written, not only until its
// answers stand: a test that took it as over then had its home removed
// under the last write.
func TestAskIsOverOnceItIsWritten(t *testing.T) {
	for name, change := range map[string]func(write func(plain, dated float64)){
		"the same":      func(func(plain, dated float64)) { catalog.Build = "v0.1.2" },
		"counted again": func(write func(plain, dated float64)) { write(2, 3) },
	} {
		t.Run(name, func(t *testing.T) {
			write := asideLedger(t)
			s := asideOn(t)
			asideShows(t, "at first", 2*asideDays, asideDays)
			ask, save := s.stopAt("ask"), s.stopAt("save")
			change(write)
			asideShows(t, "updated", 2*asideDays, asideDays)
			ask()
			s.reach("save")
			gone, cancel := context.WithCancel(context.Background())
			cancel()
			if err := PricesAsked(gone); err == nil {
				t.Fatal("said to be over with its answers not written")
			}
			save()
			s.wait()
			var st catalogAsks
			b, err := os.ReadFile(catalogAsksPath())
			if err != nil || json.Unmarshal(b, &st) != nil || st.Checked != catalog.DiskKey() {
				t.Fatalf("over, with these asks written: %s (%v), want them checked under %q", b, err, catalog.DiskKey())
			}
		})
	}
}

// What can't be read is no answer: nothing is counted again, the build
// isn't taken as asked, and it is once it can be.
func TestPricesThatCannotBeReadAreAskedLater(t *testing.T) {
	spoil := func(p, b string) func(t *testing.T) func() {
		return func(t *testing.T) func() {
			was, err := os.ReadFile(p)
			at := time.Now().Add(-time.Hour)
			if err == nil {
				if st, err := os.Stat(p); err == nil {
					at = st.ModTime()
				}
			}
			os.MkdirAll(filepath.Dir(p), 0o700)
			if werr := os.WriteFile(p, []byte(b), 0o600); werr != nil {
				t.Fatal(werr)
			}
			return func() {
				if err != nil {
					os.Remove(p)
					return
				}
				os.WriteFile(p, was, 0o600)
				os.Chtimes(p, at, at)
			}
		}
	}
	for what, how := range map[string]func() func(t *testing.T) func(){
		"the catalog cut short": func() func(t *testing.T) func() { return spoil(catalog.CachePath(), `{"openai":{"id":"ope`) },
		"the catalog gone": func() func(t *testing.T) func() {
			return func(t *testing.T) func() {
				back := spoil(catalog.CachePath(), "")(t)
				os.Remove(catalog.CachePath())
				return back
			}
		},
		"the plugins' list never given": func() func(t *testing.T) func() {
			return spoil(filepath.Join(settings.Dir(), "plugins.json"), `{"plugins":[{"spec":"@magpie-community/opencode-opendesign-auth"}]}`)
		},
		"plugins.json cut short": func() func(t *testing.T) func() {
			return spoil(filepath.Join(settings.Dir(), "plugins.json"), `{"plugins":[{"sp`)
		},
		"a provider's model list": func() func(t *testing.T) func() {
			return spoil(catalog.LivePath("mine"), `{"models":[{"i`)
		},
	} {
		t.Run(what, func(t *testing.T) {
			asideLedger(t)
			if err := provider.Save(provider.Provider{ID: "mine", Name: "Mine", Chat: "https://mine.example/v1", Key: "k"}); err != nil {
				t.Fatal(err)
			}
			s := asideOn(t)
			asideShows(t, "at first", 2*asideDays, asideDays)
			base := asideState().Base

			catalog.Build = "v0.1.2"
			back := how()(t)
			catalog.Reset()
			provider.Changed()
			QueryPage(All, Filter{}, 0, 50)
			for range 3 {
				s.reach("ask")
			}
			if s.count("count") != 0 {
				t.Error("the days were counted again")
			}
			st := asideState()
			if _, holding := st.Asks[heldAsk]; !holding || st.Base != base || st.Checked == catalog.DiskKey() {
				t.Errorf("taken as asked: base %s (was %s), checked %s", st.Base, base, st.Checked)
			}

			back()
			catalog.Reset()
			provider.Changed()
			s.wait()
			asideShows(t, "once it can be read", 2*asideDays, asideDays)
			s.wait()
			if st := asideState(); st.Base != base || st.Checked != catalog.DiskKey() || s.count("count") != 0 {
				t.Errorf("base %s (was %s), checked %s, counted %d times", st.Base, base, st.Checked, s.count("count"))
			}
		})
	}
}

// A plugin whose host isn't up and another computer's magpie that is away
// answer from the lists they gave last: a price of theirs is as it was, and
// nothing waits for them.
func TestLastListsAnswerForWhatIsAway(t *testing.T) {
	asideLedger(t)
	put := func(name, b string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const spec = "@magpie-community/opencode-opendesign-auth"
	put("plugins.json", `{"plugins":[{"spec":"`+spec+`"}]}`)
	put("plugin-auth.json", `{"opendesign":{"type":"api","key":"k-1234"}}`)
	put("plugin-providers.json", `[{"id":"opendesign","spec":"`+spec+`","name":"Open Design","methods":[{"type":"api","label":"API key"}],"models":[{"id":"eco","name":"Eco","cost":{"input":4,"output":9}}]}]`)
	// port 1: nothing answers there
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: "http://127.0.0.1:1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("office", "http://127.0.0.1:1", []catalog.Model{{ID: "codex/far", Price: &catalog.Price{Input: 6, Output: 9}}}); err != nil {
		t.Fatal(err)
	}
	provider.Changed()
	for d := range 3 {
		for i, m := range []string{"opendesign/eco", "office/codex/far"} {
			prov, model, _ := strings.Cut(m, "/")
			Append(Record{RouteID: int64(1000*(i+1) + d), Time: Clock().AddDate(0, 0, -d).Add(-time.Hour), Agent: "pi", Provider: prov, Model: model, Requested: m, Input: 1e6, Status: 200})
		}
	}
	shows := func(what string) {
		t.Helper()
		if p := QueryPage(All, Filter{}, 0, 50); p.Sum.Cost != 2*asideDays+3*(4+6) || p.Sum.Unpriced != asideDays {
			t.Errorf("%s: $%v, %d without a price", what, p.Sum.Cost, p.Sum.Unpriced)
		}
	}

	s := asideOn(t)
	shows("at first")
	base := asideState().Base
	catalog.Build = "v0.1.2"
	shows("updated")
	s.wait()
	shows("asked")
	if st := asideState(); s.count("ask") != 1 || s.count("count") != 0 || st.Base != base || st.Checked != catalog.DiskKey() {
		t.Errorf("asked %d times, counted %d, base %s (was %s), checked %s", s.count("ask"), s.count("count"), st.Base, base, st.Checked)
	}
}

// A command that prints and ends asks nothing behind itself, and takes
// what it can't read for no answer either.
func TestPricesUnreadByACommand(t *testing.T) {
	write := asideLedger(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	base := asideState().Base
	catalog.Build = "v0.1.2"
	os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"ope`), 0o600)
	catalog.Reset()
	QueryPage(All, Filter{}, 0, 50)
	if st := asideState(); st.Base != base || st.Checked == catalog.DiskKey() || held != nil {
		t.Fatalf("taken as asked: base %s (was %s), checked %s", st.Base, base, st.Checked)
	}
	write(2, 0)
	asideShows(t, "once it can be read", 2*asideDays, asideDays)
	if st := asideState(); st.Base != base || st.Checked != catalog.DiskKey() || st.Asks[heldAsk] != "" {
		t.Fatalf("not taken as asked: %+v", st)
	}
	write(2, 3)
	asideShows(t, "a price more", 5*asideDays, 0)
}

// Quit at any step, the next start shows one set of figures or the other,
// whole, and ends at the new ones.
func TestQuitWhilePricesAreAsked(t *testing.T) {
	for _, step := range []string{"ask", "count", "counted"} {
		t.Run(step, func(t *testing.T) {
			write := asideLedger(t)
			s := asideOn(t)
			asideShows(t, "at first", 2*asideDays, asideDays)
			let := s.stopAt(step)
			write(2, 3)
			asideShows(t, "before", 2*asideDays, asideDays)
			s.reach(step)
			s.quitHeld(let)
			if _, holding := asideState().Asks[heldAsk]; !holding {
				t.Fatal("the asks don't say the rows are of other answers")
			}

			PricesAside(true)
			let = s.stopAt("ask")
			asideShows(t, "started again", 2*asideDays, asideDays)
			let()
			s.wait()
			asideShows(t, "asked and counted", 5*asideDays, 0)
		})
	}
}

// The catalog changed again while the days are counted: what was counted
// isn't shown, and the last one's prices are.
func TestCatalogChangedWhileDaysAreCounted(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	counted := s.stopAt("counted")
	write(2, 3)
	asideShows(t, "before", 2*asideDays, asideDays)
	s.reach("counted")
	write(2, 4)
	ask := s.stopAt("ask") // the next one: it would be counted and shown too
	counted()
	s.reach("ask")
	asideShows(t, "overtaken", 2*asideDays, asideDays)
	ask()
	s.wait()
	asideShows(t, "the last one's", 6*asideDays, 0)
}

// The magpie before, started again while the prices were being asked,
// knows no such question: it counts again once, and then no more. Going
// back and forth ends each time.
func TestTheMagpieBeforeCountsOnce(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	let := s.stopAt("ask")
	write(2, 3)
	asideShows(t, "before", 2*asideDays, asideDays)
	s.reach("ask")
	s.quitHeld(let)

	t.Cleanup(func() { catalog.KeyedBy(priceKey) })
	catalog.KeyedBy(func(key string) string { return key })
	was := asideState().Base
	asideShows(t, "the magpie before", 5*asideDays, 0)
	first := asideState()
	if _, ok := first.Asks[heldAsk]; ok || first.Base == was {
		t.Fatalf("not counted again: %+v", first)
	}
	asideShows(t, "again", 5*asideDays, 0)
	s.quit()
	asideShows(t, "started again", 5*asideDays, 0)
	if st := asideState(); st.Base != first.Base {
		t.Fatal("counted again at its next start")
	}

	s.quit()
	catalog.KeyedBy(priceKey)
	PricesAside(true)
	counts := s.count("count")
	asideShows(t, "this one again", 5*asideDays, 0)
	s.wait()
	if s.count("count") != counts || asideState().Base != first.Base {
		t.Fatal("what the magpie before counted was counted again")
	}
}

// One call billed at a service tier had every day counted again with each
// catalog: its question was one no one could answer.
func TestTierPricesAreAsked(t *testing.T) {
	pageHome(t)
	if err := os.WriteFile(catalog.CachePath(), []byte(tierCatalog), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	std := func(maker, model string) *catalog.Price {
		pr, ok := catalog.PriceOf(maker, model)
		if !ok {
			t.Fatalf("no price for %s", model)
		}
		return &pr
	}
	sol, before, opus := std("openai", "gpt-6.2-sol"), std("openai", "gpt-6.1-sol"), std("anthropic", "claude-opus-5-5")
	march := time.Date(2027, 3, 2, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		std         *catalog.Price
		model, tier string
		at          time.Time
	}{
		{sol, "gpt-6.2-sol", "ultrafast", march.AddDate(0, -1, 0)},
		{sol, "gpt-6.2-sol", "ultrafast", march},
		{sol, "gpt-6.2-sol", "priority", march},
		{before, "gpt-6.1-sol", "flex", march},
		{opus, "claude-opus-5-5", "fast", march},
		{opus, "no-such-model", "priority", march}, // no such tier
	} {
		tierPriced(c.std, c.tier, c.at, c.model)
	}
	st := asideState()
	n, some := 0, 0
	for q, was := range st.Asks {
		if !strings.HasPrefix(q, "t"+askSep) {
			continue
		}
		n++
		if was != "" {
			some++
		}
		if now, ok := askNow(settings.Load(), nil, q); !ok || now != was {
			t.Errorf("%q: answered %q (%v), was %q", q, now, ok, was)
		}
	}
	if n != 6 || some != 5 {
		t.Fatalf("%d questions of a tier, %d with a price", n, some)
	}
	for _, q := range []string{
		strings.Join([]string{"t", "gpt-6.2-sol", "ultrafast", priceAnswer(sol, nil), "7"}, askSep),
		strings.Join([]string{"t", "gpt-6.2-sol", "ultrafast", priceAnswer(sol, nil)}, askSep),
		strings.Join([]string{"t", "gpt-6.2-sol", "priority", "{}"}, askSep),
		strings.Join([]string{"t", "gpt-6.2-sol"}, askSep),
	} {
		if a, ok := askNow(settings.Load(), nil, q); ok {
			t.Errorf("%q is answered %q", q, a)
		}
	}
	saveAsks()
	sessions.Saved()
}

// A tier's question holds the standard price as written: read back, it is
// that price, every part of it.
func TestAPriceReadsBackAsWritten(t *testing.T) {
	var p catalog.Price
	fillFields(t, reflect.ValueOf(&p).Elem())
	var back struct {
		P *catalog.Price `json:"p"`
	}
	if err := json.Unmarshal([]byte(priceAnswer(&p, nil)), &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*back.P, p) {
		t.Fatalf("read back %+v, was %+v", *back.P, p)
	}
}

// fillFields sets every field of v to something of its own.
func fillFields(t *testing.T, v reflect.Value) {
	t.Helper()
	for i := range v.NumField() {
		switch f := v.Field(i); f.Kind() {
		case reflect.Float64:
			f.SetFloat(float64(i) + 1.25)
		case reflect.Int:
			f.SetInt(int64(i) + 1000)
		case reflect.String:
			f.SetString("deepseek")
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 2, 2))
			for j := range f.Len() {
				fillFields(t, f.Index(j))
			}
		default:
			t.Fatalf("a %s in %s: fill it here", f.Kind(), v.Type())
		}
	}
}
