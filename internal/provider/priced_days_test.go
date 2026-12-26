package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The ledger the tests below count: every day of ledgerDays has one call
// each of
//   - pi through magpie to Open Design's -eco snapshot, which a magpie
//     before datedPriceIn had no price for;
//   - pi through magpie to another one, whose price the user set;
//   - Claude Code on its own, in a session file of its own: a DeepSeek
//     snapshot (no price before) on two days of three, V4 Pro (a price
//     before and after) on the third.
//
// Enough session files that the Requests page's rows are written to disk
// too (usage's requestDiskLeast).
const (
	ledgerDays = 75
	ecoModel   = "deepseek-v4.1-flash-eco-1214"
	ownModel   = "deepseek-v4.1-flash-eco-1220"
	snapModel  = "deepseek-v4.1-flash-1214"
	proModel   = "deepseek-v4-pro"

	flashCost, proCost, ownCost = 0.15 + 0.6, 0.66 + 1.98, 3 + 7 // of a million in and a million out
)

var ledgerNow = time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC)

// callsAt is when day d's calls were made, days ago: outside DeepSeek's
// peak hours, when its models cost twice as much.
func callsAt(d int) time.Time { return ledgerNow.AddDate(0, 0, -d).Add(-3 * time.Hour) }

// sessionModel is what the session of day d asked for.
func (m *machine) sessionModel(d int) string {
	if d < m.quiet || d%3 == 2 {
		return proModel
	}
	return snapModel
}

func sessionFile(home string, d int) string {
	return filepath.Join(home, ".claude", "projects", "-work-app", fmt.Sprintf("3c9e1f2a-5b6d-4e7f-8a9b-0c1d2e3f%04d.jsonl", d))
}

// counted is what each place that shows the calls says of them.
type counted struct {
	Calls, Tokens, Unpriced int
	Cost                    float64
}

type answers struct {
	Requests, Series, Agents, Heatmap, Recap counted
	Models                                   map[string]counted // the Requests page's, by model
	// Capped is what a money limit of the key pi's calls went to counts
	Capped float64
}

// said is what one start of a magpie says: First at its first look, as the
// window does, and Then once the prices asked behind it are (usage's
// prices_aside.go).
type said struct{ First, Then answers }

// TestPricedDaysMagpie is no test: a magpie of its own, started by
// machine.start, that reads the ledger in its home and writes what it says
// to a file.
func TestPricedDaysMagpie(t *testing.T) {
	out := os.Getenv("MAGPIE_PRICED_DAYS_OUT")
	if out == "" {
		t.Skip("started by the tests below")
	}
	catalog.Build = os.Getenv("MAGPIE_PRICED_DAYS_BUILD")
	if os.Getenv("MAGPIE_PRICED_DAYS_RULES") == "before" {
		provider.PriceSnapshotsAsBefore()
	}
	if os.Getenv("MAGPIE_PRICED_DAYS_RULES") == "before Kimi" {
		provider.PriceKimiFlashAsBefore()
	}
	usage.Clock = func() time.Time { return ledgerNow }
	plugin.UseCached([]plugin.Provider{{
		ID: "opendesign", Spec: "@magpie-community/opencode-opendesign-auth", Name: "Open Design",
		Methods:  []plugin.Method{{Type: "api", Label: "API key"}},
		Accounts: []plugin.Account{{Key: "opendesign", Type: "api"}},
		Models:   []plugin.Model{{ID: ecoModel, Name: "Flash Eco"}, {ID: ownModel, Name: "Flash Eco 1220"}},
	}})

	usage.PricesAside(true)
	if os.Getenv("MAGPIE_PRICED_DAYS_QUIT") != "" {
		quitHalfway(t)
	}
	var a said
	a.First = askAll(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := usage.PricesAsked(ctx); err != nil {
		t.Fatal(err)
	}
	a.Then = askAll(t)
	waitForRows(t)
	usage.PricesAside(false)
	sessions.Saved()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// askAll is what each page says of the ledger now.
func askAll(t *testing.T) (a answers) {
	t.Helper()
	for _, d := range usage.HeatmapOf(usage.Filter{}).Days {
		a.Heatmap.add(d.Calls, d.Tokens, d.Unpriced, d.Cost)
	}
	p := usage.QueryPage(usage.All, usage.Filter{}, 0, 50)
	a.Requests.sum(p.Sum)
	for _, s := range p.Series {
		a.Series.sum(s.Totals)
	}
	for _, s := range p.By["agent"] {
		a.Agents.sum(s.Totals)
	}
	a.Models = map[string]counted{}
	for _, s := range p.By["model"] {
		c := a.Models[s.ID]
		c.sum(s.Totals)
		a.Models[s.ID] = c
	}
	r, err := usageapi.RecapOf(context.Background(), ledgerNow.Year(), nil)
	if err != nil {
		t.Fatal(err)
	}
	a.Recap.sum(r.Totals)
	if a.Capped, err = usage.KeySpent("kid", ledgerNow.AddDate(0, 0, -30), time.Time{}); err != nil {
		t.Fatal(err)
	}
	return a
}

// quitHalfway ends this magpie, as a kill does, once the first of the days
// counted again are on disk.
func quitHalfway(t *testing.T) {
	t.Helper()
	page := filepath.Join(filepath.Dir(sessions.CachePath()), "page-v1.json")
	was, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	usage.QueryPage(usage.All, usage.Filter{}, 0, 50)
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if b, err := os.ReadFile(page); err == nil && !bytes.Equal(b, was) {
			os.Exit(0)
		}
	}
	t.Fatal("the days were never counted again")
}

func (c *counted) add(calls, tokens, unpriced int, cost float64) {
	c.Calls, c.Tokens, c.Unpriced = c.Calls+calls, c.Tokens+tokens, c.Unpriced+unpriced
	c.Cost = math.Round((c.Cost+cost)*1e6) / 1e6
}

func (c *counted) sum(t usage.Totals) {
	c.add(t.Calls, t.Input+t.Output+t.CacheRead+t.CacheWrite, t.Unpriced, t.Cost)
}

// waitForRows waits for the file of the Requests page's rows, written
// behind the page, to be one of the catalog the asks name.
func waitForRows(t *testing.T) {
	t.Helper()
	dir := filepath.Dir(sessions.CachePath())
	want := []byte("asked:" + askedBase(t, dir))
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(dir, "requests-v1.bin"))
		if bytes.Contains(b[:min(len(b), 1<<20)], want) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no requests-v1.bin of %s", want)
		}
	}
}

// askedBase is the catalog the sums in dir were counted under.
func askedBase(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "catalog-asks-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st struct{ Base string }
	if err := json.Unmarshal(b, &st); err != nil || st.Base == "" {
		t.Fatalf("catalog-asks-v1.json: %v: %.200s", err, b)
	}
	return st.Base
}

// a machine is a home whose magpie is started, quit and updated.
type machine struct {
	t    *testing.T
	home string
	// quiet is how many days, today the first, have no call of a model the
	// two magpies price otherwise; more than none, and magpie's own log has
	// none at all. The last three days are priced as they are shown, and so
	// is the end of the log, all of it here: one such call there says by
	// itself that a price changed. In a session file of a day before those,
	// only the build does.
	quiet int
	runs  int
	// flash is what a call of the two models' costs under "now"
	flash float64
}

func newMachine(t *testing.T, quiet int) *machine {
	t.Helper()
	home := t.TempDir()
	m := &machine{t: t, home: home, quiet: quiet, flash: flashCost}
	for k, v := range m.vars() {
		t.Setenv(k, v)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	b, err := os.ReadFile("testdata/models_dev_opendesign.json")
	if err != nil {
		t.Fatal(err)
	}
	m.write(catalog.CachePath(), b)
	m.write(catalog.CachePath()+".bak", b)
	// read a day ago: none is fetched, and its bytes' key is settled
	at := time.Now().Add(-time.Hour)
	os.Chtimes(catalog.CachePath(), at, at)
	m.write(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[{"spec":"@magpie-community/opencode-opendesign-auth"}]}`))
	m.write(filepath.Join(settings.Dir(), "plugin-auth.json"), []byte(`{"opendesign":{"type":"api","key":"k-1234"}}`))
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{"opendesign/" + ownModel: settings.StatedPrice(catalog.Price{Input: 3, Output: 7})}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for d := range ledgerDays {
		at := callsAt(d)
		for i, model := range []string{ecoModel, ownModel} {
			if model == ecoModel && quiet > 0 {
				continue
			}
			usage.Append(usage.Record{RouteID: int64(1000*(i+1) + d), Time: at.Add(time.Duration(i) * time.Minute), Agent: "pi", Provider: "opendesign", Model: model, Requested: "opendesign/" + model, Input: 1e6, Output: 1e6, Status: 200, ProviderKeyID: "kid"})
		}
		p := sessionFile(home, d)
		id := filepath.Base(p[:len(p)-len(".jsonl")])
		m.write(p, fmt.Appendf(nil, `{"type":"user","sessionId":"%[1]s","cwd":"/work/app","uuid":"u-%[1]s","timestamp":"%[2]s","message":{"role":"user","content":"fix the build"}}
{"type":"assistant","sessionId":"%[1]s","cwd":"/work/app","uuid":"a-%[1]s","parentUuid":"u-%[1]s","timestamp":"%[3]s","requestId":"req_%[1]s","message":{"id":"msg_%[1]s","role":"assistant","model":"%[4]s","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":1000000,"output_tokens":1000000}}}
`, id, at.Add(-20*time.Second).Format(time.RFC3339Nano), at.Format(time.RFC3339Nano), m.sessionModel(d)))
		os.Chtimes(p, at, at)
	}
	return m
}

func (m *machine) vars() map[string]string {
	return map[string]string{
		"HOME": m.home, "USERPROFILE": m.home,
		"XDG_CONFIG_HOME": filepath.Join(m.home, ".config"), "XDG_CACHE_HOME": filepath.Join(m.home, ".cache"),
		"XDG_DATA_HOME": filepath.Join(m.home, ".local", "share"), "XDG_STATE_HOME": filepath.Join(m.home, ".local", "state"),
		"APPDATA": filepath.Join(m.home, "AppData", "Roaming"), "LOCALAPPDATA": filepath.Join(m.home, "AppData", "Local"),
		"CLAUDE_CONFIG_DIR": filepath.Join(m.home, ".claude"), "CODEX_HOME": filepath.Join(m.home, ".codex"),
	}
}

func (m *machine) write(p string, b []byte) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		m.t.Fatal(err)
	}
}

// start runs magpie build once, pricing as the rules say ("before" or
// "now"), to what it says of the calls. With quit it says nothing: it ends
// while it counts them again.
func (m *machine) start(build, rules string, quit bool) said {
	m.t.Helper()
	m.runs++
	out := filepath.Join(m.home, fmt.Sprintf("answers-%d.json", m.runs))
	cmd := proc.Command(os.Args[0], "-test.run=^TestPricedDaysMagpie$", "-test.count=1", "-test.timeout=10m")
	cmd.Env = append(os.Environ(), "MAGPIE_PRICED_DAYS_OUT="+out, "MAGPIE_PRICED_DAYS_BUILD="+build, "MAGPIE_PRICED_DAYS_RULES="+rules)
	if quit {
		// under -race an exit first waits a second, all else still running,
		// which no kill does
		cmd.Env = append(cmd.Env, "MAGPIE_PRICED_DAYS_QUIT=1", "GORACE=atexit_sleep_ms=0")
	}
	if b, err := cmd.CombinedOutput(); err != nil {
		m.t.Fatalf("magpie %s: %v\n%s", build, err, b)
	}
	var a said
	if quit {
		return a
	}
	b, err := os.ReadFile(out)
	if err != nil {
		m.t.Fatal(err)
	}
	if err := json.Unmarshal(b, &a); err != nil {
		m.t.Fatal(err)
	}
	return a
}

// sums are the files the finished days' sums are kept in, with when each
// was written: the same after a start that counted nothing again.
func (m *machine) sums() map[string]time.Time {
	m.t.Helper()
	dir := filepath.Dir(sessions.CachePath())
	at := map[string]time.Time{}
	for _, n := range []string{"requests-v1.bin", "page-v1.json", "heat-v1.json"} {
		st, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			m.t.Fatal(err)
		}
		at[n] = st.ModTime()
	}
	return at
}

func (m *machine) base() string { return askedBase(m.t, filepath.Dir(sessions.CachePath())) }

// want has got say the ledger's sums under the rules, from its first look
// on.
func (m *machine) want(what string, got said, rules string) {
	m.t.Helper()
	m.wantAll(what+", at first", got.First, rules)
	m.wantAll(what+", asked", got.Then, rules)
}

// wantFirst has got say the ledger at its first look after an update, the
// old figures: every call once, one the two magpies price otherwise at
// either's price, as the last days aren't summed yet and are priced as they
// are shown. Then it says the sums under then.
func (m *machine) wantFirst(what string, got said, then string) {
	m.t.Helper()
	at := got.First
	priced := counted{}
	for model, cost := range map[string]float64{ecoModel: flashCost, snapModel: flashCost, ownModel: ownCost, proModel: proCost} {
		c := at.Models[model]
		want := counted{Calls: m.calls(model), Tokens: 2e6 * m.calls(model), Unpriced: c.Unpriced}
		if cost != flashCost {
			want.Unpriced = 0
			priced.add(want.Calls, want.Tokens, 0, float64(want.Calls)*cost)
		} else {
			priced.add(want.Calls, want.Tokens, 0, 0)
		}
		want.Cost = math.Round(float64(want.Calls-want.Unpriced)*cost*1e6) / 1e6
		if c != want {
			m.t.Errorf("%s, at first: %s %+v, want %+v", what, model, c, want)
		}
	}
	turned := m.calls(ecoModel) + m.calls(snapModel)
	for _, s := range at.places() {
		want := priced
		want.add(0, 0, s.got.Unpriced, float64(turned-s.got.Unpriced)*flashCost)
		if s.got != want {
			m.t.Errorf("%s, at first: %s says %+v, want %+v", what, s.at, s.got, want)
		}
	}
	m.wantLimit(what+", at first", at, then)
	m.wantAll(what+", asked", got.Then, then)
}

// calls is how many calls of model the ledger has.
func (m *machine) calls(model string) (n int) {
	switch model {
	case ecoModel:
		if m.quiet > 0 {
			return 0
		}
		return ledgerDays
	case ownModel:
		return ledgerDays
	}
	for d := range ledgerDays {
		if m.sessionModel(d) == model {
			n++
		}
	}
	return n
}

type place struct {
	at  string
	got counted
}

func (a answers) places() []place {
	return []place{{"the Requests page", a.Requests}, {"its chart", a.Series}, {"its agents", a.Agents}, {"the heatmap", a.Heatmap}, {"the recap", a.Recap}}
}

// wantAll has got say the ledger's sums under the rules: every place says
// the same of it, no call or token missing.
func (m *machine) wantAll(what string, got answers, rules string) {
	m.t.Helper()
	models := map[string]counted{}
	var all counted
	for model, cost := range map[string]float64{ecoModel: flashCost, snapModel: flashCost, ownModel: ownCost, proModel: proCost} {
		var c counted
		n := m.calls(model)
		if n == 0 {
			continue
		}
		switch {
		case cost != flashCost:
			c.add(n, 2e6*n, 0, float64(n)*cost)
		case rules == "now":
			c.add(n, 2e6*n, 0, float64(n)*m.flash)
		default:
			c.add(n, 2e6*n, n, 0)
		}
		models[model] = c
		all.add(c.Calls, c.Tokens, c.Unpriced, c.Cost)
	}
	if !maps.Equal(got.Models, models) {
		m.t.Errorf("%s: by model %+v, want %+v", what, got.Models, models)
	}
	for _, s := range got.places() {
		if s.got != all {
			m.t.Errorf("%s: %s says %+v, want %+v", what, s.at, s.got, all)
		}
	}
	m.wantLimit(what, got, rules)
}

// wantLimit: a money limit is counted from the calls themselves, at the
// running magpie's prices whatever the sums hold.
func (m *machine) wantLimit(what string, got answers, rules string) {
	m.t.Helper()
	// the key's last 30 days: today's calls and the 29 days' before it that
	// are no older than the limit's start, at 23:00
	capped := 30.0 * ownCost
	if rules == "now" && m.quiet == 0 {
		capped += 30 * flashCost
	}
	if math.Abs(got.Capped-capped) > 1e-6 {
		m.t.Errorf("%s: a money limit counts $%v, want $%v", what, got.Capped, capped)
	}
}

// The sums of finished days are kept with the prices they were counted at,
// and were counted again only when models.dev's catalog changed: a magpie
// that prices what the one before couldn't went on showing those days'
// calls without a price, beside today's at one (OpenDesign's dated DeepSeek,
// gaubeebangeel on X). Each build now asks once more for the prices its
// sums hold (catalog.Build), and counts again only what is answered
// otherwise. No call of the last days, or in magpie's log, is of a model
// priced otherwise, so nothing but the build says so.
func TestFinishedDaysPricedByTheNewRules(t *testing.T) {
	m := newMachine(t, 7)
	m.want("before the update", m.start("v0.1.1", "before", false), "before")
	old := m.base()

	m.wantFirst("updated", m.start("v0.1.2", "now", false), "now")
	base, sums := m.base(), m.sums()
	if base == old {
		t.Fatal("the sums are still those of the version before")
	}

	// once: neither the next start nor an update that prices as this one
	// does counts anything again
	for _, build := range []string{"v0.1.2", "v0.1.3"} {
		m.want("started again as "+build, m.start(build, "now", false), "now")
		if m.base() != base || !reflect.DeepEqual(m.sums(), sums) {
			t.Fatalf("%s counted the finished days again: %v, were %v", build, m.sums(), sums)
		}
	}

	// back to the version before and forward: each says its own sums
	m.wantFirst("gone back", m.start("v0.1.1", "before", false), "before")
	m.want("gone back, again", m.start("v0.1.1", "before", false), "before")
	m.wantFirst("updated again", m.start("v0.1.3", "now", false), "now")
}

// Killed while it counts them again, magpie shows the figures from before,
// whole, at the next start, and counts again: each file of sums names the
// prices it was counted at.
func TestNewRulesCountedAfterAQuit(t *testing.T) {
	m := newMachine(t, 0)
	m.start("v0.1.1", "before", false)
	old := m.base()
	m.start("v0.1.2", "now", true)
	if m.base() != old {
		t.Fatal("the old sums are named by the new prices")
	}
	m.wantFirst("started again", m.start("v0.1.2", "now", false), "now")
	m.want("and again", m.start("v0.1.2", "now", false), "now")
}

// Agents delete their old session files. The calls of one that went, while
// the magpie before ran or between its last run and the update, are counted
// with the rest, and at their price (sessions' kept_gone.go).
func TestNewRulesPriceTheCallsOfAGoneSession(t *testing.T) {
	m := newMachine(t, 0)
	m.start("v0.1.1", "before", false)
	gone := func(d int) {
		t.Helper()
		if m.sessionModel(d) != snapModel {
			t.Fatalf("day %d has no call without a price", d)
		}
		if err := os.Remove(sessionFile(m.home, d)); err != nil {
			t.Fatal(err)
		}
	}
	gone(30)
	m.want("its session file gone", m.start("v0.1.1", "before", false), "before")
	gone(33)
	m.wantFirst("updated, another gone", m.start("v0.1.2", "now", false), "now")
	m.want("started again", m.start("v0.1.2", "now", false), "now")
}

// A catalog that can't be read is no answer, not another one: with
// models.json cut short, empty or gone when the new version starts, no
// call loses its price and nothing is counted again, and the rules that
// changed still are.
func TestUnreadableCatalogChangesNoSum(t *testing.T) {
	m := newMachine(t, 0)
	m.start("v0.1.1", "before", false)
	p := catalog.CachePath()
	whole, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	broken := map[string]func(){
		"cut short": func() { m.write(p, whole[:len(whole)/2]) },
		"zeroed":    func() { m.write(p, make([]byte, len(whole))) },
		"gone":      func() { os.Remove(p) },
	}
	broken["cut short"]()
	m.wantFirst("updated with its catalog cut short", m.start("v0.1.2", "now", false), "now")
	base, sums := m.base(), m.sums()
	for _, how := range slices.Sorted(maps.Keys(broken)) {
		broken[how]()
		m.want(how, m.start("v0.1.2", "now", false), "now")
		if m.base() != base || !reflect.DeepEqual(m.sums(), sums) {
			t.Fatalf("models.json %s: the finished days counted again: %v, were %v", how, m.sums(), sums)
		}
	}
	m.write(p, whole)
	m.want("whole again", m.start("v0.1.2", "now", false), "now")
	if m.base() != base || !reflect.DeepEqual(m.sums(), sums) {
		t.Fatalf("models.json whole again: the finished days counted again")
	}
}
