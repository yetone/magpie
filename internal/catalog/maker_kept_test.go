package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

// Two days of models.dev, before a lab moved on and after. DeepSeek points
// deepseek-flash at its next release, at a price of its own here; OpenAI
// drops gpt-5 and its dated id; Zhipu lists glm-4.5-flash at $0; Mistral,
// Azure and a relay go on selling them at theirs. Cohere, whose entries but
// one name no maker, drops two of those, one of them the tagged id of a
// model it still sells, and a hoster of other labs' models is gone with one
// that names none.
const (
	soldBefore = `{
"deepseek":{"id":"deepseek","models":{
"deepseek-flash":{"id":"deepseek-flash","cost":{"input":0.15,"output":0.6,"cache_read":0.003},"canonical_model_id":"deepseek/deepseek-v4.1-flash-1017"},
"deepseek-v4-pro":{"id":"deepseek-v4-pro","cost":{"input":0.66,"output":1.98},"canonical_model_id":"deepseek/deepseek-v4-pro-0813"}}},
"openai":{"id":"openai","models":{
"gpt-5":{"id":"gpt-5","cost":{"input":1.25,"output":10,"cache_read":0.125},"canonical_model_id":"openai/gpt-5-2025-08-07"},
"gpt-6-sol":{"id":"gpt-6-sol","cost":{"input":2,"output":10},"canonical_model_id":"openai/gpt-6-sol"}}},
"zhipuai":{"id":"zhipuai","models":{
"glm-4.5-flash":{"id":"glm-4.5-flash","cost":{"input":0.1,"output":0.4},"canonical_model_id":"zhipuai/glm-4.5-flash"}}},
"cohere":{"id":"cohere","models":{
"command-a":{"id":"command-a","cost":{"input":2.5,"output":10},"canonical_model_id":"cohere/command-a"},
"command-a:tuned":{"id":"command-a:tuned","cost":{"input":1,"output":4}},
"command-r":{"id":"command-r","cost":{"input":0.15,"output":0.6}}}},
"deepseek-coding-plan":{"id":"deepseek-coding-plan","models":{
"deepseek-v4.1-flash-0910":{"id":"deepseek-v4.1-flash-0910","cost":{"input":9,"output":9},"canonical_model_id":"deepseek/deepseek-v4.1-flash-0910"}}},
"hoster":{"id":"hoster","models":{
"kimi-k2.5":{"id":"kimi-k2.5","cost":{"input":8,"output":8},"canonical_model_id":"moonshotai/kimi-k2.5"},
"grok-3-mini":{"id":"grok-3-mini","cost":{"input":8,"output":8}}}},
` + resold + `}`
	soldAfter = `{
"deepseek":{"id":"deepseek","models":{
"deepseek-flash":{"id":"deepseek-flash","cost":{"input":0.2,"output":0.9,"cache_read":0.004},"canonical_model_id":"deepseek/deepseek-v4.1-flash-1214"},
"deepseek-v4-pro":{"id":"deepseek-v4-pro","cost":{"input":0.66,"output":1.98},"canonical_model_id":"deepseek/deepseek-v4-pro-0813"}}},
"openai":{"id":"openai","models":{
"gpt-6-sol":{"id":"gpt-6-sol","cost":{"input":2,"output":10},"canonical_model_id":"openai/gpt-6-sol"}}},
"zhipuai":{"id":"zhipuai","models":{
"glm-4.5-flash":{"id":"glm-4.5-flash","cost":{"input":0,"output":0},"canonical_model_id":"zhipuai/glm-4.5-flash"}}},
"cohere":{"id":"cohere","models":{
"command-a":{"id":"command-a","cost":{"input":2.5,"output":10},"canonical_model_id":"cohere/command-a"}}},
` + resold + `}`
	resold = `
"mistral":{"id":"mistral","models":{
"deepseek-v4-1-flash-1017":{"id":"deepseek-v4-1-flash-1017","cost":{"input":0.3,"output":1.2},"canonical_model_id":"deepseek/deepseek-v4.1-flash-1017"},
"kimi-k2.5":{"id":"kimi-k2.5","cost":{"input":0.5,"output":2},"canonical_model_id":"moonshotai/kimi-k2.5"}}},
"azure":{"id":"azure","models":{
"gpt-5":{"id":"gpt-5","cost":{"input":1.4,"output":11},"canonical_model_id":"openai/gpt-5-2025-08-07"},
"command-r":{"id":"command-r","cost":{"input":0.2,"output":0.8}},
"glm-4.5-flash":{"id":"glm-4.5-flash","cost":{"input":0.3,"output":0.7},"canonical_model_id":"zhipuai/glm-4.5-flash"}}},
"relay":{"id":"relay","models":{
"gpt-5:free":{"id":"gpt-5:free","cost":{"input":0.01,"output":0.02}}}}`
)

// modelsDev is a models.dev serving what it is given, that Sync fetches.
func modelsDev(t *testing.T) (serve func(body string)) {
	t.Helper()
	var body atomic.Pointer[string]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api.json" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, *body.Load())
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { labsTried.Store(false); v2Tried.Store(false) })
	pointAt(t, srv.URL+"/api.json")
	return func(b string) {
		t.Helper()
		body.Store(&b)
		if err := Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func shippedPrices(t *testing.T, on bool) {
	t.Helper()
	was := shippedKeptOn
	shippedKeptOn = on
	Reset()
	t.Cleanup(func() { shippedKeptOn = was; Reset() })
}

func wantPrice(t *testing.T, what string, pr Price, ok bool, input, output float64) {
	t.Helper()
	if input == 0 && output == 0 {
		if ok {
			t.Errorf("%s: %+v; want no price", what, pr)
		}
		return
	}
	if !ok || pr.Input != input || pr.Output != output {
		t.Errorf("%s: %+v, %v; want $%v/$%v", what, pr, ok, input, output)
	}
}

// A model its maker lists no more is priced at what the maker last charged
// for it, not at a reseller's price nor at its next release's.
func TestMakerPriceOfAModelItsMakerDropped(t *testing.T) {
	freshCache(t)
	serve := modelsDev(t)
	makers := []string{"mistral", "deepseek", "openai", "azure", "zhipuai", "cohere"}
	type want struct {
		id            string
		input, output float64
	}
	check := func(when string, ws []want) {
		t.Helper()
		for _, w := range ws {
			pr, ok := MakerPriced(makers, w.id)
			wantPrice(t, when+", "+w.id, pr, ok, w.input, w.output)
		}
	}
	serve(soldBefore)
	check("while it is sold", []want{
		{"deepseek-v4.1-flash-1017", 0.15, 0.6}, {"deepseek-flash", 0.15, 0.6},
		{"gpt-5", 1.25, 10}, {"gpt-5-2025-08-07", 1.25, 10}, {"glm-4.5-flash", 0.1, 0.4},
	})
	serve(soldAfter)
	after := []want{
		{"deepseek-v4.1-flash-1017", 0.15, 0.6},
		{"deepseek-v4-1-flash-1017", 0.15, 0.6}, // Mistral's spelling
		{"deepseek/DeepSeek-V4.1-Flash-1017", 0.15, 0.6},
		{"deepseek-v4.1-flash-1017[1m]", 0.15, 0.6},
		{"deepseek-v4.1-flash-1017:online", 0.15, 0.6},
		{"claude-deepseek-v4.1-flash-1017", 0.15, 0.6}, // a relay's rename
		// the release after it, and the name that is whichever is newest
		{"deepseek-v4.1-flash-1214", 0.2, 0.9},
		{"deepseek-flash", 0.2, 0.9},
		// another lab's, by its id and by its date
		{"gpt-5", 1.25, 10},
		{"gpt-5-2025-08-07", 1.25, 10},
		{"gpt-5-2026-01-01", 0, 0}, // a date it never had
		{"gpt-5:free", 0, 0},       // a relay's own model, listed so
		// its maker's by its catalog alone
		{"command-r", 0.15, 0.6},
		// a tag that was a model of its own, not the one without it
		{"command-a:tuned", 1, 4}, {"command-a", 2.5, 10},
		// sold still
		{"deepseek-v4-pro-0813", 0.66, 1.98}, {"gpt-6-sol", 2, 10},
		// listed at $0 now: what it was isn't what it is
		{"glm-4.5-flash", 0, 0},
		// a plan's price is no maker's, nor is that of one who sold other
		// labs' models too
		{"deepseek-v4.1-flash-0910", 0, 0}, {"kimi-k2.5", 0, 0}, {"grok-3-mini", 0, 0},
	}
	check("after", after)
	if pr, ok := PricedBy([]string{"mistral"}, "deepseek-v4-1-flash-1017"); !ok || pr.Input != 0.3 {
		t.Errorf("at Mistral: %+v, %v; want its own $0.30", pr, ok)
	}

	if pr, ok := PricedBy([]string{"deepseek"}, "deepseek-v4.1-flash"); !ok || pr.Input != 0.2 {
		t.Errorf("the name without a date: %+v, %v; want what DeepSeek sells now", pr, ok)
	}

	// what a maker asks now is told from what it last did, for a caller
	// that has the seller's own price to ask between the two
	for id, sold := range map[string]bool{
		"deepseek-v4.1-flash-1017": false, "claude-deepseek-v4.1-flash-1017": false, "gpt-5": false,
		"deepseek-flash": true, "deepseek-v4.1-flash-1214": true,
	} {
		_, now := MakerPricedNow(makers, id)
		_, last := MakerLastPriced(makers, id)
		if now != sold || last == sold {
			t.Errorf("%s: sold now %v, last sold %v; want %v, %v", id, now, last, sold, !sold)
		}
	}

	// it is the record that says it, at the next start too
	Reset()
	check("after a restart", after)

	// and once it is listed again, at what it is listed at
	serve(strings.Replace(soldAfter, `"openai":{"id":"openai","models":{`, `"openai":{"id":"openai","models":{"gpt-5":{"id":"gpt-5","cost":{"input":1,"output":8},"canonical_model_id":"openai/gpt-5-2025-08-07"},`, 1))
	check("sold again", []want{{"gpt-5", 1, 8}, {"gpt-5-2025-08-07", 1, 8}, {"deepseek-v4.1-flash-1017", 0.15, 0.6}})
	serve(soldAfter)
	check("dropped again", []want{{"gpt-5", 1, 8}, {"deepseek-v4.1-flash-1017", 0.15, 0.6}})
}

// The record names each dropped model once, with the day it was last seen,
// and is written only when there is something to add.
func TestDroppedModelsAreRecorded(t *testing.T) {
	freshCache(t)
	serve := modelsDev(t)
	read := func() (string, keptFile) {
		t.Helper()
		b, err := os.ReadFile(KeptPath())
		if err != nil {
			t.Fatal(err)
		}
		var f keptFile
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return string(b), f
	}
	serve(soldBefore)
	if _, f := read(); len(f.Models) != 0 || f.Through == "" {
		t.Fatalf("a first fetch recorded %+v", f)
	}
	day := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	if err := os.Chtimes(CachePath(), day, day); err != nil {
		t.Fatal(err)
	}
	serve(soldAfter)
	b, f := read()
	for id, pid := range map[string]string{"deepseek-v4.1-flash-1017": "deepseek", "gpt-5": "openai", "gpt-5-2025-08-07": "openai", "glm-4.5-flash": "zhipuai", "command-r": "cohere", "command-a:tuned": "cohere"} {
		if k := f.Models[id][pid]; k.Seen != "2026-12-13" || k.Cost == nil {
			t.Errorf("%s at %s: %+v", id, pid, k)
		}
	}
	if len(f.Models) != 6 {
		t.Errorf("recorded %s", b)
	}
	key := DiskKey()
	st, _ := os.Stat(KeptPath())
	serve(soldAfter)
	if now, _ := os.Stat(KeptPath()); !now.ModTime().Equal(st.ModTime()) || DiskKey() != key {
		t.Error("the same catalog again wrote the record")
	}
	serve(strings.Replace(soldAfter, "0.66", "0.67", 1))
	if now, _ := read(); now != b {
		t.Errorf("a price that changed was recorded as dropped: %s", now)
	}
	if pr, seen, ok := LastCharged("deepseek", "deepseek-v4-1-flash-1017"); !ok || seen != "2026-12-13" || pr.CacheRead != 0.003 {
		t.Errorf("LastCharged = %+v, %q, %v", pr, seen, ok)
	}
	for _, id := range []string{"deepseek-v4.1-flash-1214", "gpt-5", "deepseek-v4-flash"} {
		if pr, _, ok := LastCharged("deepseek", id); ok {
			t.Errorf("%s was dropped by DeepSeek at %+v", id, pr)
		}
	}
}

// A catalog that is gone or damaged when the next one comes was sold as its
// copy says, on the day of the copy. The same catalog again is not read for
// what it sold.
func TestDroppedModelsFoundInTheCopy(t *testing.T) {
	for name, harm := range map[string]func() error{
		"gone":    func() error { return os.Remove(CachePath()) },
		"damaged": func() error { return os.WriteFile(CachePath(), []byte(soldBefore[:40]), 0o644) },
	} {
		t.Run(name, func(t *testing.T) {
			freshCache(t)
			serve := modelsDev(t)
			serve(soldBefore)
			day := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
			if err := os.Chtimes(lastgood.Bak(CachePath()), day, day); err != nil {
				t.Fatal(err)
			}
			if err := harm(); err != nil {
				t.Fatal(err)
			}
			serve(soldAfter)
			b, err := os.ReadFile(KeptPath())
			if err != nil {
				t.Fatal(err)
			}
			var f keptFile
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatalf("%v: %s", err, b)
			}
			if k := f.Models["gpt-5"]["openai"]; len(f.Models) != 6 || k.Seen != "2026-12-13" || k.Cost == nil {
				t.Errorf("recorded %s", b)
			}
		})
	}
	freshCache(t)
	serve := modelsDev(t)
	reads := func(body string) int64 {
		was := piecesRead.Load() + wholeRead.Load()
		serve(body)
		return piecesRead.Load() + wholeRead.Load() - was
	}
	serve(soldBefore)
	serve(soldAfter)
	same := reads(soldAfter)
	if changed := reads(soldBefore); changed != same+1 {
		t.Errorf("the same catalog again was read %d times, a changed one %d", same, changed)
	}
}

// A record that can't be read answers from its copy, and one gone with its
// copy is begun again, so what waits for it (Unread) ends. A folder it
// can't be written in keeps no catalog from being fetched.
func TestRecordOfDroppedModelsBroken(t *testing.T) {
	freshCache(t)
	serve := modelsDev(t)
	serve(soldBefore)
	serve(soldAfter)
	good, err := os.ReadFile(KeptPath())
	if err != nil {
		t.Fatal(err)
	}
	had := DiskKey()
	flash := func() float64 {
		pr, _ := MakerPriced([]string{"deepseek", "mistral"}, "deepseek-v4.1-flash-1017")
		return pr.Input
	}
	for what, b := range map[string]string{"cut short": string(good[:40]), "empty": "", "another file": `{"a":1}`} {
		if err := os.WriteFile(KeptPath(), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
		Reset()
		if in := flash(); in != 0.15 || Unread(had) {
			t.Errorf("%s: $%v, unread %v", what, in, Unread(had))
		}
	}
	os.Remove(KeptPath())
	os.Remove(lastgood.Bak(KeptPath()))
	if !Unread(had) {
		t.Error("gone with its copy, and read")
	}
	serve(soldAfter)
	if Unread(had) || parseKept(mustRead(t, KeptPath())) == nil {
		t.Error("not begun again")
	}

	// a file where its folder is to be
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "f"))
	if err := os.WriteFile(os.Getenv("XDG_CONFIG_HOME"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	serve(soldBefore)
	if pr, ok := PriceOf("openai", "gpt-5"); !ok || pr.Input != 1.25 {
		t.Errorf("the catalog wasn't fetched: %+v, %v", pr, ok)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The table magpie ships with, against the catalog it ships with and one
// fetched since: DeepSeek's V4.1 Flash of October 17 at the price DeepSeek
// sold it at until 2026-12-13, though Mistral sells it at twice that.
func TestShippedMakerPrices(t *testing.T) {
	freshCache(t)
	makers := []string{"mistral", "deepseek", "openai", "azure"}
	flash := func() (Price, bool) { return MakerPriced(makers, "deepseek-v4.1-flash-1017") }
	if err := writeWhole(CachePath(), []byte(soldAfter), time.Time{}); err != nil {
		t.Fatal(err)
	}
	shippedPrices(t, true)
	pr, ok := flash()
	wantPrice(t, "deepseek-v4.1-flash-1017", pr, ok, 0.15, 0.6)
	if pr.CacheRead != 0.003 {
		t.Errorf("its cached input: $%v; want $0.003", pr.CacheRead)
	}
	for id, w := range map[string][2]float64{
		"deepseek-v4-flash-0731":     {0.14, 0.28},
		"claude-opus-4-1":            {15, 75},
		"claude-opus-4.1":            {15, 75},
		"claude-3-5-haiku-20241022":  {0.8, 4},
		"mistral-large-2411":         {2, 6},
		"deepseek-v4-flash-0423":     {}, // DeepSeek never listed it
		"deepseek-v4.1-flash-0000":   {},
		"claude-opus-4-1-20990101":   {},
		"deepseek-v4.1-flash-turbo":  {},
		"openrouter/auto":            {},
		"gpt-5-2025-08-07-something": {},
	} {
		pr, ok := MakerPriced(makers, id)
		wantPrice(t, id, pr, ok, w[0], w[1])
	}
	if pr, _ := MakerPriced(makers, "claude-opus-4-1"); pr.CacheWrite1h != 30 {
		t.Errorf("claude-opus-4-1's hour of cache: $%v; want $30", pr.CacheWrite1h)
	}
	// what this computer saw after the table was made goes before it, what
	// it saw before doesn't
	for seen, in := range map[string]float64{"2026-12-12": 0.15, "2026-12-14": 0.17} {
		rec := keptModels{}
		rec.keep("deepseek-v4.1-flash-1017", "deepseek", keptPrice{Seen: seen, Cost: &Price{Input: 0.17, Output: 0.7}})
		if err := writeWhole(KeptPath(), keptJSON("2026-12-20", rec), time.Time{}); err != nil {
			t.Fatal(err)
		}
		Reset()
		if pr, ok := flash(); !ok || pr.Input != in {
			t.Errorf("recorded as of %s: %+v, %v; want $%v", seen, pr, ok, in)
		}
	}
}

// Every model a maker lists as its own in the shipped catalog is in the
// shipped table, so none is lost when models.dev drops it before this
// computer has fetched a catalog that has it. With MAGPIE_KEPT_UPDATE=1 the
// table is written with what it lacks (maker_kept.go's go:generate).
func TestShippedMakerPricesCoverTheCatalog(t *testing.T) {
	table := parseKept(shippedKept)
	if table == nil {
		t.Fatal("bundled/maker_prices.json doesn't read")
	}
	var f keptFile
	if err := json.Unmarshal(shippedKept, &f); err != nil {
		t.Fatal(err)
	}
	day := bundledAt.UTC().Format(time.DateOnly)
	own := ownPrices(providersIn(newCatalogReader(newShared()), bundled()), table)
	if len(own) < 200 {
		t.Fatalf("%d models of makers' own in the shipped catalog", len(own))
	}
	var lacks []string
	for id, by := range own {
		for pid, k := range by {
			if table[id][pid].Cost == nil || table[id][pid].Seen < day {
				lacks = append(lacks, fmt.Sprintf("%s at %s", id, pid))
				table.keep(id, pid, keptPrice{Seen: day, Cost: k.Cost})
			}
		}
	}
	if len(lacks) == 0 {
		return
	}
	if os.Getenv("MAGPIE_KEPT_UPDATE") != "1" {
		t.Fatalf("not in bundled/maker_prices.json, or seen later than it says (go generate adds them): %s", lacks)
	}
	if err := os.WriteFile(filepath.Join("bundled", "maker_prices.json"), keptJSON(max(f.Through, day), table), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("added %s", lacks)
}

// Every model of the shipped table that no maker sells any more is at the
// price kept for it, whatever else the shipped catalog lists.
func TestShippedMakerPricesAnswer(t *testing.T) {
	freshCache(t)
	shipped(t, true)
	shippedPrices(t, true)
	c := load()
	table := parseKept(shippedKept)
	sold := map[string]bool{}
	for id := range ownPrices(c.mdev, table) {
		sold[dashed(id)] = true
	}
	n := 0
	for id, by := range table {
		if sold[dashed(id)] {
			continue
		}
		for pid, k := range by {
			if _, ok := c.sells(pid, id); ok {
				continue // at $0
			}
			n++
			if pr, ok := MakerPriced([]string{pid}, id); !ok || !pr.Same(*k.Cost) {
				t.Errorf("%s at %s: %+v, %v; want %+v", id, pid, pr, ok, *k.Cost)
			}
		}
	}
	if n < 150 {
		t.Errorf("only %d models no maker sells", n)
	}
}

// Each entry of the shipped table is a price of a model by its bare id, on
// a day.
func TestShippedMakerPricesRead(t *testing.T) {
	var f keptFile
	if err := json.Unmarshal(shippedKept, &f); err != nil {
		t.Fatal(err)
	}
	for id, by := range f.Models {
		if id != bareID(strings.TrimSpace(id)) || len(by) == 0 {
			t.Errorf("%q: %v", id, by)
		}
		for pid, k := range by {
			if k.Seen == "" {
				k.Seen = f.Through
			}
			if _, err := time.Parse(time.DateOnly, k.Seen); err != nil || k.Seen > f.Through {
				t.Errorf("%s at %s: seen %q, through %s", id, pid, k.Seen, f.Through)
			}
			if k.Cost == nil || k.Cost.Same(Price{}) || strings.Contains(pid, "-plan") {
				t.Errorf("%s at %s: %+v", id, pid, k.Cost)
			}
		}
	}
	// a copy written by magpie reads as the table does
	m := parseKept(shippedKept)
	again := parseKept(keptJSON(f.Through, m))
	for id, by := range m {
		for pid, k := range by {
			if a := again[id][pid]; a.Cost == nil || a.Seen != k.Seen || !a.Cost.Same(*k.Cost) {
				t.Errorf("%s at %s: %+v, written and read %+v", id, pid, k, a)
			}
		}
	}
}
