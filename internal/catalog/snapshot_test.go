package catalog

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
	"weak"
)

// lookups are the exported questions the loaded catalog answers, by name,
// each asked of a model or provider the files of TestAnswersWhileReloaded
// have. A new one is added here.
func lookups() map[string]func() any {
	const id, own = "claude-haiku-4-5", "anthropic"
	of := []string{own}
	two := func(a, b any) any { return [2]any{a, b} }
	at := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	return map[string]func() any{
		"APIOf":            func() any { return APIOf(own, id) },
		"AtEndpoint":       func() any { return AtEndpoint("https://api.example.com/v1/") },
		"Chats":            func() any { return Chats(id) },
		"ContextOf":        func() any { return ContextOf(id) },
		"ContextOf lab":    func() any { return ContextOf("claude-mythos-5-1") },
		"ContextOf relay":  func() any { return ContextOf("[A] anthropic/" + id + "-thinking") },
		"Deprecated":       func() any { return Deprecated(own, id) },
		"Describe":         func() any { return Describe("claude-mythos-5-1", "") },
		"Drawers":          func() any { return Drawers("openai") },
		"EffortsOf":        func() any { return EffortsOf("claude-fable-5-1") },
		"InputsOf":         func() any { return InputsOf(id) },
		"IsOneLike":        func() any { return IsOneLike(id, func(b string) bool { return b == id }) },
		"IsOneOf":          func() any { return IsOneOf(id, map[string]bool{id: true}) },
		"KinEfforts":       func() any { return two(KinEfforts(of, "claude-fable-5-1")) },
		"Knows":            func() any { return Knows(id) },
		"LastCharged":      func() any { p, s, ok := LastCharged(own, "claude-gone-1"); return []any{p, s, ok} },
		"ListedBy":         func() any { return two(ListedBy(of, "claude-fable-5-1")) },
		"ListedByBorrowed": func() any { return two(ListedByBorrowed(of, "claude-fable-5-1")) },
		"Lists":            func() any { return Lists(id) },
		"MadeModels":       func() any { return MadeModels(of) },
		"MakerLastPriced":  func() any { return two(MakerLastPriced(of, id)) },
		"MakerPriced":      func() any { return two(MakerPriced(of, id)) },
		"MakerPricedNow":   func() any { return two(MakerPricedNow(of, id)) },
		"MediaPricedBy":    func() any { return two(MediaPricedBy([]string{"minimax"}, "image-01")) },
		"NameFor":          func() any { return NameFor(id) },
		"NameOf":           func() any { return NameOf(id) },
		"NamedOwned":       func() any { return NamedOwned([]Model{{ID: id}, {ID: "claude-fable-5"}, {ID: own + "/" + id}}) },
		"NewestFirst":      func() any { return NewestFirst([]Model{{ID: id}, {ID: "claude-mythos-5-1"}, {ID: "claude-fable-5-1"}}) },
		"OutputOf":         func() any { return OutputOf(id) },
		"PriceOf":          func() any { return two(PriceOf(own, id)) },
		"PricedBy":         func() any { return two(PricedBy(of, id)) },
		"PricedBy other":   func() any { return two(PricedBy([]string{"azure", own}, "us.anthropic."+id+"-v1:0")) },
		"Provider":         func() any { return Provider(own) },
		"ProviderName":     func() any { return ProviderName(own) },
		"ProviderPassing":  func() any { return ProviderPassing("azure") },
		"ProviderShared":   func() any { return ProviderShared(own) },
		"Providers":        func() any { return Providers() },
		"Release":          func() any { return Release(of, id) },
		"Release dated":    func() any { return Release(of, id+"-20251001") },
		"ReleasedOf":       func() any { return ReleasedOf(id) },
		"SeesImages":       func() any { return SeesImages(id) },
		"Spelling":         func() any { return Spelling("claude-haiku-4.5") },
		"Thinks":           func() any { return Thinks("claude-fable-5-1") },
		"TierPrice":        func() any { return two(TierPrice(Price{Input: 1, Output: 5}, id, "priority", at)) },
		"Unprefixed":       func() any { return Unprefixed(of, "haiku-4-5") },
		"WholeOf":          func() any { return WholeOf("gpt-6.2-sol", 922_000) },
	}
}

// Every answer of the catalog is the one it gives at rest while it is
// reset, fetched again and let go for idleness beside it: no listed model
// is unknown for a moment, without a window or a price (#11304). Each
// table was a variable of its own, made empty and then filled in place,
// and read by whoever asked without a lock: with -race it is the data race
// CI met, and without it an answer that was missing, or a map read while
// it is written, which ends the process.
func TestAnswersWhileReloaded(t *testing.T) {
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	// a provider at an address, a model with an input limit below its
	// window and one that draws, beside the Claude catalog of 10-27
	api := []byte(strings.Replace(string(read(claudeAPI10_27)), "{", `{"openai":{"id":"openai","name":"OpenAI","api":"https://api.example.com/v1","models":{
		"gpt-6.2-sol":{"id":"gpt-6.2-sol","name":"GPT-6.2 Sol","limit":{"context":1050000,"input":922000,"output":128000},"cost":{"input":2,"output":12}},
		"gpt-image-2":{"id":"gpt-image-2","name":"GPT Image 2","modalities":{"input":["text","image"],"output":["image"]},"release_date":"2026-04-21"}}},`, 1))
	labs, v2 := read(claudeLabs10_27), read(mediaV2_12_13)
	freshCache(t)
	// the same catalog in other bytes each time, so Sync resets
	var fetched atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.json":
			w.Write(append(bytes.Clone(api), strings.Repeat("\n", int(fetched.Add(1)%2))...))
		case "/models.json":
			w.Write(labs)
		default:
			w.Write(v2)
		}
	}))
	t.Cleanup(srv.Close)
	was := modelsDevURL
	modelsDevURL = srv.URL + "/api.json"
	t.Cleanup(func() { modelsDevURL = was; labsTried.Store(false); v2Tried.Store(false) })
	if err := Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	asks := lookups()
	want := map[string]any{}
	for name, ask := range asks {
		want[name] = ask()
	}
	if want["ContextOf"] != 200_000 || want["ContextOf lab"] != 1_000_000 || want["WholeOf"] != 1_050_000 ||
		want["ReleasedOf"] == "" || len(want["InputsOf"].([]string)) == 0 || !want["PricedBy"].([2]any)[1].(bool) ||
		!want["MediaPricedBy"].([2]any)[1].(bool) || len(want["AtEndpoint"].([]string)) != 1 {
		t.Fatalf("fixture: %+v", want)
	}

	var over atomic.Bool
	var wg sync.WaitGroup
	wrong := make(chan string, 1)
	for range 4 {
		wg.Go(func() {
			for !over.Load() {
				for name, ask := range asks {
					if got := ask(); !reflect.DeepEqual(got, want[name]) {
						select {
						case wrong <- fmt.Sprintf("%s = %+v while the catalog was read again, %+v at rest", name, got, want[name]):
						default:
						}
						return
					}
				}
			}
		})
	}
	drops := loadDrops.Load()
	for i := range 30 {
		switch i % 3 {
		case 0:
			Reset()
		case 1:
			loadKept.last.Store(0) // read long ago
			dropIdleLoad()
		case 2:
			if err := Sync(context.Background()); err != nil {
				t.Error(err)
			}
		}
		ContextOf("claude-haiku-4-5") // the next round has one to let go
	}
	over.Store(true)
	wg.Wait()
	select {
	case w := <-wrong:
		t.Fatal(w)
	default:
	}
	if loadDrops.Load() == drops || fetched.Load() < 10 {
		t.Fatalf("%d let go, %d fetched: nothing was tried", loadDrops.Load()-drops, fetched.Load())
	}
}

// One answer is one catalog's: a model described while the catalog is
// traded for another has the window, the reply limit, the levels and the
// name of one of the two, never some of each, and models named together
// are named by one.
func TestAnswerIsOneCatalogs(t *testing.T) {
	body := func(n int, word, level string) []byte {
		m := func(id string) string {
			return fmt.Sprintf(`%q:{"id":%q,"name":"%s %s","limit":{"context":%d,"output":%d},"reasoning":true,"reasoning_options":[{"type":"effort","values":[%q]}],"cost":{"input":%d,"output":%d}}`,
				id, id, strings.ToUpper(id[:1])+id[1:], word, n*100_000, n*1000, level, n, n)
		}
		return fmt.Appendf(nil, `{"acme":{"id":"acme","models":{%s,%s}}}`, m("rowan"), m("aspen"))
	}
	bodies := [2][]byte{body(1, "One", "low"), body(2, "Two", "high")}
	writeCatalog(t, string(bodies[0]))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	type answer struct {
		model Model
		named [2]string
	}
	ask := func() answer {
		ms := NamedOwned([]Model{{ID: "rowan"}, {ID: "aspen"}})
		return answer{Describe("rowan", ""), [2]string{ms[0].Name, ms[1].Name}}
	}
	trade := func(i int) {
		if err := os.WriteFile(CachePath()+".new", bodies[i], 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(CachePath()+".new", CachePath()); err != nil {
			t.Fatal(err)
		}
		Reset()
	}
	one := ask()
	trade(1)
	two := ask()
	if one.model.Context != 100_000 || two.model.Context != 200_000 || one.named != [2]string{"Rowan One", "Aspen One"} || two.named != [2]string{"Rowan Two", "Aspen Two"} {
		t.Fatalf("fixture: %+v, %+v", one, two)
	}

	var over atomic.Bool
	var wg sync.WaitGroup
	wrong := make(chan string, 1)
	tell := func(format string, a ...any) {
		select {
		case wrong <- fmt.Sprintf(format, a...):
		default:
		}
	}
	for range 4 {
		wg.Go(func() {
			for !over.Load() {
				a := ask()
				if !reflect.DeepEqual(a.model, one.model) && !reflect.DeepEqual(a.model, two.model) {
					tell("described as %+v: neither %+v nor %+v", a.model, one.model, two.model)
					return
				}
				if a.named != one.named && a.named != two.named {
					tell("named %q: by two catalogs", a.named)
					return
				}
			}
		})
	}
	for i := range 400 {
		trade(i % 2)
		Describe("rowan", "")
	}
	over.Store(true)
	wg.Wait()
	select {
	case w := <-wrong:
		t.Fatal(w)
	default:
	}
}

// The loaded catalog, its tables and what was indexed of it are let go
// together once idle: nothing but the one pointer holds any of them. Tables
// kept beside it were left out of what goes (inputs, wholes and dates, then maps of
// their own).
func TestIdleCatalogIsLetGoWhole(t *testing.T) {
	useCatalogs(t, claudeAPI10_27, claudeLabs10_27)
	for _, ask := range lookups() {
		ask()
	}
	held := map[string]weak.Pointer[byte]{}
	var watch func(name string, v reflect.Value)
	watch = func(name string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				watch(name+"."+v.Type().Field(i).Name, v.Field(i))
			}
		case reflect.Pointer:
			if strings.HasSuffix(name, ".t") && !v.IsNil() {
				held[name] = weak.Make((*byte)(v.UnsafePointer()))
				watch(name, v.Elem())
			}
		case reflect.Map:
			if !v.IsNil() {
				held[name] = weak.Make((*byte)(v.UnsafePointer()))
			}
		case reflect.Slice:
			if v.Cap() > 0 {
				held[name] = weak.Make((*byte)(v.UnsafePointer()))
			}
		}
	}
	watch("catalog", reflect.ValueOf(loadedSnap.Load()).Elem())
	held["catalog"] = weak.Make((*byte)(unsafe.Pointer(loadedSnap.Load())))
	for _, name := range []string{"catalog", "catalog.mdev", "catalog.at", "catalog.facts", "catalog.t.strs", "catalog.wholes", "catalog.media.prices", "catalog.priceIndexes.by", "catalog.pricedMemo.by", "catalog.kept.by", "catalog.levelIndexes.by", "catalog.made.out", "catalog.releases.on", "catalog.unprefixedIndexes.by"} {
		if p, ok := held[name]; !ok || p.Value() == nil {
			t.Fatalf("%s wasn't made: nothing was tried", name)
		}
	}
	loadKept.last.Store(0) // read long ago
	if !dropIdleLoad() {
		t.Fatal("an idle catalog wasn't let go")
	}
	runtime.GC()
	for name, p := range held {
		if p.Value() != nil {
			t.Errorf("something still holds %s of the catalog that was let go", name)
		}
	}
}
