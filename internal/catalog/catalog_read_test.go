package catalog

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// readSample has everything the reader reads, and what it must pass over:
// escapes, letters past ASCII, nulls, tiers, modes, a model of nothing.
const readSample = `{
 "openai": {"id":"openai","env":["OPENAI_API_KEY"],"npm":"@ai-sdk/openai","name":"OpenAI","doc":"https:\/\/x","models":{
  "a": {"id":"a","name":"A \"quoted\" \u00e9\ud83d\ude00","description":"d\n","family":"gpt","attachment":true,"reasoning":true,
   "reasoning_options":[{"type":"effort","values":["low","high"]},{"type":"budget_tokens","min":1024}],
   "temperature":false,"release_date":"2026-01-01","modalities":{"input":["text","image"],"output":["text"]},
   "limit":{"context":400000,"input":272000,"output":128000},"canonical_model_id":"openai/a","open_weights":false,
   "cost":{"input":1.25,"output":1e1,"cache_read":0.125,"tiers":[{"input":2.5,"output":15,"tier":{"type":"context","size":272000}}]},
   "experimental":{"modes":{"fast":{"cost":{"input":2.5,"output":20},"provider":{"body":{"service_tier":"priority"}}}}},
   "provider":{"npm":"@ai-sdk/openai","api":"x"},"status":"beta"},
  "claude-b": {"id":"claude-b","name":"Клод","temperature":true,"cost":{"input":3,"output":15,"cache_read":0.3,"cache_write":3.75},
   "limit":{"context":200000,"output":-0},"modalities":{"input":[],"output":null},"family":null,"weights":[{"k":[1.5e-3,null,{}]}]},
  "c": null, "d": {}, "e": {"cost":null,"limit":null,"provider":null,"experimental":null,"reasoning_options":null,"modalities":null}}},
 "none": {"models":null}, "empty": {"id":"empty","models":{},"env":null}
}`

const readV2Sample = `{"x":{"name":"X","models":{
 "e":{"id":"e","canonical_id":"x/e","type":"embedding","name":"E","family":"f","release_date":"2026-01-01","modalities":{"input":["text"]},
  "limit":{"context":8192,"output":1},"cost":{"text":{"input":{"price":0.1,"cache":{"read":0.01}},"output":{"price":0}}},"more":[{}]},
 "n":null,
 "t":{"type":"text","cost":{"multipliers":[{"when":{"batch":true},"by":0.5}],"text":{
   "input":{"price":1.25,"cache":{"read":0.125,"write":{"1h":2.5,"5m":1.5625}},"overrides":[
     {"when":{"context":{"gt":200000}},"price":2.5,"cache":{"read":0.25,"write":3.125}},{"when":{"region":"eu"},"price":1.4},null]},
   "output":{"price":10,"reasoning":{"price":10},"overrides":[{"when":{"context":{"gt":200000}},"price":15}]}}}},
 "v":{"type":"video","cost":{"video":{"output":{"price":0.4,"unit":"second","overrides":[{"when":{"resolution":{"equals":"4k"}},"price":0.6}]}},
   "audio":{"input":{"price":6e-3,"unit":"minute","cache":null,"overrides":null}},"image":{"input":null},"web_search":{},"text":null}},
 "w":{"cost":{"text":{"input":{"price":null,"unit":null,"cache":{"read":null,"write":null},"overrides":[]}}}},
 "same":{"cost":{"text":{"input":{"price":0.1,"cache":{"read":0.01}},"output":{"price":0}}}},"free":{"cost":{}},"odd":{"cost":[1]},
 "words":{"cost":{"text":{"input":{"price":"dear"}},"audio":{"output":{"price":1}}}},
 "twice":{"cost":{"text":{"input":{"price":1,"price":2}},"text":{"output":{"price":3}}}},
 "again":{"cost":{"text":{"input":{"price":4}},"text":[1]}},"gone":{"cost":{"text":{"input":{"price":5}},"text":{}}},
 "case":{"cost":{"text":{"Input":{"Price":7}}}}}},"y":{"models":null},"z":null}`

// scraps gives what it holds a few bytes at a time.
type scraps struct {
	b    []byte
	n, i int
}

func (s *scraps) Read(p []byte) (int, error) {
	if len(s.b) == 0 {
		return 0, io.EOF
	}
	s.i++
	n := min(1+s.i%s.n, len(p), len(s.b))
	copy(p, s.b[:n])
	s.b = s.b[n:]
	return n, nil
}

// plainProvider is a provider with its models as models.dev writes them.
type plainProvider struct {
	mdProvider
	Models map[string]mdModel
}

// plain is v with each provider's models as the map they are written as:
// two sets of the same models needn't have their rows' numbers alike.
func plain(v any) any {
	all, ok := v.(map[string]mdProvider)
	if !ok || all == nil {
		return v
	}
	out := make(map[string]plainProvider, len(all))
	for id, p := range all {
		q := plainProvider{p, p.Models.asMap()}
		q.mdProvider.Models = nil
		out[id] = q
	}
	return out
}

// asJSON holds what read makes of b, whole and in scraps through a buffer
// of a few bytes, to encoding/json's: the same, or left to it.
func asJSON[T any](t *testing.T, b []byte, read func(*catalogReader, io.Reader) (T, error)) (sure bool) {
	t.Helper()
	got, err := read(newCatalogReader(newShared()), bytes.NewReader(b))
	d := newCatalogReader(newShared())
	d.buf = make([]byte, 8)
	scrapped, err2 := read(d, &scraps{b: b, n: 7})
	if (err == nil) != (err2 == nil) || !reflect.DeepEqual(plain(got), plain(scrapped)) {
		t.Fatalf("read in scraps it is another catalog (%v, %v):\n%s", err, err2, b)
	}
	if err != nil {
		return false
	}
	var want T
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatalf("read a catalog encoding/json says is none (%v):\n%s", err, b)
	}
	if !reflect.DeepEqual(plain(got), plain(want)) {
		t.Fatalf("read\n%+v\nwant encoding/json's\n%+v\nof %s", plain(got), plain(want), b)
	}
	return true
}

func readModels(d *catalogReader, r io.Reader) (map[string]mdProvider, error) { return d.providers(r) }
func readLabFile(d *catalogReader, r io.Reader) (map[string]mdModel, error)   { return d.labs(r) }
func readV2File(d *catalogReader, r io.Reader) (map[string]v2Provider, error) { return d.v2(r) }

func bundledForTest(t testing.TB) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(bundledGz))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Read a piece at a time, models.dev's catalog is what encoding/json makes
// of it, to the last field.
func TestCatalogReadAPieceAtATimeIsTheSame(t *testing.T) {
	if !asJSON(t, bundledForTest(t), readModels) {
		t.Error("the catalog magpie ships with was left to encoding/json")
	}
	if !asJSON(t, []byte(readSample), readModels) {
		t.Error("the sample was left to encoding/json")
	}
	if !asJSON(t, []byte(readV2Sample), readV2File) {
		t.Error("the v2 sample was left to encoding/json")
	}
	var all map[string]struct{ Models json.RawMessage }
	if err := json.Unmarshal([]byte(readSample), &all); err != nil {
		t.Fatal(err)
	}
	if !asJSON(t, all["openai"].Models, readLabFile) {
		t.Error("the lab sample was left to encoding/json")
	}
}

// A file damaged anywhere, or written in a way models.dev doesn't write it,
// is what encoding/json says it is: never read as a catalog where it finds
// none, nor as another one.
func TestDamagedCatalogIsWhatJSONSaysItIs(t *testing.T) {
	bits := []string{"", `"`, `\`, "{", "}", "[", "]", ",", ":", "0", "-", ".", "e", "n", "A", " ", "\x00", "\xff", "null", `"id":"z",`, `"Name":"z",`, `"cost":{"input":9},`}
	step := 1
	if raceOn || testing.Short() {
		step = 7
	}
	read, left := 0, 0
	try := func(b []byte, f func(*testing.T, []byte) bool) {
		if f(t, b) {
			read++
		} else {
			left++
		}
	}
	for _, c := range []struct {
		sample string
		read   func(*testing.T, []byte) bool
	}{
		{readSample, func(t *testing.T, b []byte) bool { return asJSON(t, b, readModels) }},
		{readV2Sample, func(t *testing.T, b []byte) bool { return asJSON(t, b, readV2File) }},
	} {
		for i := 0; i < len(c.sample); i += step {
			try([]byte(c.sample[:i]), c.read)
			for _, bit := range bits {
				try([]byte(c.sample[:i]+bit+c.sample[i:]), c.read)
				try([]byte(c.sample[:i]+bit+c.sample[i+1:]), c.read)
			}
		}
	}
	if read < 1000 || left < 1000 {
		t.Errorf("%d read and %d left to encoding/json: the samples try nothing", read, left)
	}
}

// What the reader leaves to encoding/json is still read, and shared.
func TestCatalogLeftToJSONIsRead(t *testing.T) {
	for name, body := range map[string]string{
		"a key in another case": `{"p":{"Models":{"m":{"id":"m","Name":"M","family":"f"},"n":{"id":"n","family":"f"}}}}`,
		"a key given twice":     `{"p":{"models":{"m":{"id":"m","name":"L","name":"M","family":"f"},"n":{"id":"n","family":"f"}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			whole := wholeRead.Load()
			writeCatalog(t, body)
			c := load()
			if got := c.mdev["p"].Models.one("m").Name; got != "M" {
				t.Errorf("name = %q, want M", got)
			}
			if c.mdev["p"].Models.t != c.t {
				t.Error("its models are over tables of their own, not the catalog's")
			}
			if wholeRead.Load() == whole {
				t.Error("it was read a piece at a time: nothing here is left to encoding/json")
			}
		})
	}
	writeCatalog(t, `{"p":{"models":{"m":{"id":"m","name":"M"}}}} x`)
	if all := load().mdev; len(all) != 0 {
		t.Errorf("a file that is no JSON was read as %v", all)
	}
}

// Loading the catalog makes little but the catalog. Read whole through
// encoding/json, with a map a model for each thing its providers say of it,
// it made 423,000 objects of 33 MB, again after each idle spell.
func TestCatalogLoadAllocatesLittle(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "magpie"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(CachePath(), bundledForTest(t), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	t.Cleanup(Reset)
	pieces, whole := piecesRead.Load(), wholeRead.Load()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	all := load().mdev
	runtime.ReadMemStats(&after)
	n := 0
	for _, p := range all {
		n += p.Models.len()
	}
	if n < 5000 {
		t.Fatalf("%d models loaded", n)
	}
	if piecesRead.Load() == pieces || wholeRead.Load() != whole {
		t.Error("the catalog was not read a piece at a time")
	}
	objects, size := after.Mallocs-before.Mallocs, after.TotalAlloc-before.TotalAlloc
	t.Logf("%d models: %d objects, %.1f MB", n, objects, float64(size)/1e6)
	if objects > 80_000 || size > 20e6 {
		t.Errorf("loading %d models made %d objects of %.1f MB, want at most 80,000 of 20 MB", n, objects, float64(size)/1e6)
	}
}

// Models priced alike share a price, a Claude model's never with another's:
// it is given a 1-hour cache write the other must not have.
func TestSharedPriceKeepsClaudesApart(t *testing.T) {
	cost := `"cost":{"input":3,"output":15,"cache_read":0.3,"cache_write":3.75}`
	writeCatalog(t, `{"p":{"models":{"claude-x":{`+cost+`},"other":{`+cost+`},"another":{`+cost+`}}}}`)
	all := load().mdev
	m := all["p"].Models
	if got := m.one("claude-x").Cost.CacheWrite1h; got != 6 {
		t.Errorf("claude-x's 1-hour cache write is %v, want 6", got)
	}
	if got := m.one("other").Cost.CacheWrite1h; got != 0 {
		t.Errorf("other's 1-hour cache write is %v, want none", got)
	}
	if m.one("other").Cost != m.one("another").Cost {
		t.Error("two models priced alike each have their own price")
	}
}

// A long value and a string of escapes cross the buffer's edge whole.
func TestLongValuesCrossTheBuffer(t *testing.T) {
	long := strings.Repeat(`é\n\u00e9`, 30_000)
	b := `{"p":{"models":{"m":{"id":"m","description":"` + long + `","name":"` + long + `","reasoning_options":[{"type":"effort","values":["` + long + `"]}]}}}}`
	if !asJSON(t, []byte(b), readModels) {
		t.Error("left to encoding/json")
	}
}
