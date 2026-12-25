package usage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

func someEffort(n, from int) map[string][]sessions.ModelEffort {
	sums := map[string][]sessions.ModelEffort{}
	for i := range n {
		sums[fmt.Sprintf("019f7b06-34fa-7b80-80e7-%012d", from+i)] = []sessions.ModelEffort{
			{Model: "gpt-5.6-sol", Effort: "high", Tokens: sessions.Tokens{Input: 1222532 + i, Output: 72353, CacheRead: 9984, CacheWrite1h: i % 3}, Reasoning: i, Cost: 0.035602 * float64(i), Priced: i%2 == 0},
			{Model: "gpt-5.6-sol", Tokens: sessions.Tokens{Input: i}},
		}
	}
	return sums
}

// The file is the bytes encoding/json writes of its entries: the last
// written first, one a since, no more than effortDiskPeriods, the others'
// as they were written.
func TestEffortDiskKeepsOtherPeriods(t *testing.T) {
	pageHome(t)
	if err := os.MkdirAll(filepath.Dir(effortDiskPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	var want []effortDiskEntry
	for i, since := range []int{0, 1, 2, 1, 3, 4, 5} { // days; 1 is written twice
		e := effortDiskEntry{Key: fmt.Sprint("k<", i), Cut: day.AddDate(0, 0, 20+i), Sums: someEffort(3, 10*i)}
		if since > 0 {
			e.Since = day.AddDate(0, 0, since)
		}
		if err := effortDiskWrite(e.Key, e.Cut, e.Since, e.Sums); err != nil {
			t.Fatal(err)
		}
		next := []effortDiskEntry{e}
		for _, o := range want {
			if !o.Since.Equal(e.Since) && len(next) < effortDiskPeriods {
				next = append(next, o)
			}
		}
		want = next
		b, err := os.ReadFile(effortDiskPath())
		if err != nil {
			t.Fatal(err)
		}
		if w, _ := json.Marshal(want); string(b) != string(w) {
			t.Fatalf("write %d:\n%s\nwant\n%s", i, b, w)
		}
	}
	for _, e := range want {
		if got, ok := effortDiskRead(e.Key); !ok || !reflect.DeepEqual(got, e.Sums) {
			t.Fatalf("%s read %v %v", e.Key, ok, got)
		}
		if !effortDiskHas(e.Key) {
			t.Fatalf("%s isn't there", e.Key)
		}
	}
	if _, ok := effortDiskRead("k<0"); ok || effortDiskHas("k<0") {
		t.Fatal("an entry written over is read")
	}
}

// Whatever the file holds, its entries read as encoding/json reads them.
func TestEffortDiskReadsAsJSON(t *testing.T) {
	pageHome(t)
	if err := os.MkdirAll(filepath.Dir(effortDiskPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	one := `{"model":"m","effort":"high","input":1,"output":2,"cache_read":3,"cache_write":4,"reasoning":5,"cost":0.1,"priced":true}`
	for _, c := range []struct {
		text string
		ok   bool
	}{
		{`[{"key":"k","cut":"2026-12-23T00:00:00+08:00","sums":{"a":[` + one + `]}}]`, true},
		{`{"key":"k","cut":"2026-12-23T00:00:00+08:00","sums":{"a":[` + one + `]}}`, true}, // as releases before wrote it
		{` [ { "key" : "k" , "sums" : { "a" : [ ` + one + ` , ` + one + ` ] , "b" : [ ] } } ] `, true},
		{`[{"key":"other","sums":{"z":[]}},{"key":"k","sums":{"a":[` + one + `]}}]`, true},
		{`[{"key":"\u006b","sums":{"\u0061\"":[{"model":"a\"b","effort":"\\"},{"model":"a\"b","effort":"\\"},{"model":"a\\","effort":"é\ud800"}]}}]`, true},
		{`[{"key":"k","sums":{"a":[{"model":null,"input":null,"cost":1e-3,"priced":null}]}}]`, true},
		{`[{"key":"k","sums":{"a":null}}]`, true},
		{`[{"key":"k","sums":{"a":[{"Model":"m","new":{"x":[1]}}]}}]`, true},
		{`[{"key":"k","sums":{"a":[],"a":[` + one + `]}}]`, true},
		{`[{"sums":{"a":[` + one + `]},"key":"k","later":1}]`, true},
		{`[{"key":"k","sums":{}}]`, true},
		{`[{"key":"k","sums":{"a":[]},"sums":{"b":[]}}]`, true}, // both, as encoding/json fills one map
		{`[{"key":"k","sums":null}]`, false},
		{`[{"key":"other","sums":5},{"key":"k","sums":{"a":[]}}]`, false},
		{`[{"key":"k"}]`, false},
		{`[{"key":"k","sums":{"a":[{"input":1.5}]}}]`, false},
		{`[{"key":"k","sums":{"a":[{"input":1e3}]}}]`, false},
		{`[{"key":"k","sums":{"a":[{"cost":1e999}]}}]`, false},
		{`[{"key":"k","cut":"soon","sums":{"a":[]}}]`, false},
		{`[{"key":"k","sums":{"a":[` + one + `]}}`, false},
		{`[{"key":"k","sums":{"a":[` + one + `]}}]]`, false},
		{`[]`, false},
		{`null`, false},
		{``, false},
	} {
		if err := os.WriteFile(effortDiskPath(), []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		var all []effortDiskEntry
		if json.Unmarshal([]byte(c.text), &all) != nil {
			var e effortDiskEntry
			if json.Unmarshal([]byte(c.text), &e) == nil {
				all = []effortDiskEntry{e}
			} else {
				all = nil
			}
		}
		var want map[string][]sessions.ModelEffort
		for _, e := range all {
			if e.Key == "k" {
				want = e.Sums
			}
		}
		got, ok := effortDiskRead("k")
		if ok != c.ok || ok != (want != nil) || !reflect.DeepEqual(got, want) {
			t.Errorf("%s\nread %v %+v\nwant %+v", c.text, ok, got, want)
		}
		// what makes a page cold is asked of the key alone, not of sums
		// that can't be read
		if c.ok && !effortDiskHas("k") || !json.Valid([]byte(c.text)) && effortDiskHas("k") {
			t.Errorf("%s: has %v", c.text, !c.ok)
		}
	}
}

// A period's effort is read alone: the file has up to effortDiskPeriods
// of them, megabytes each, and reading one made all of them, twice over
// where a new day begins (#2278).
func TestEffortDiskReadsOnePeriod(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	pageHome(t)
	if err := os.MkdirAll(filepath.Dir(effortDiskPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	for i := range effortDiskPeriods {
		n := 4000
		if i == 0 {
			n = 10
		}
		if err := effortDiskWrite(fmt.Sprint("k", i), day, day.AddDate(0, 0, i), someEffort(n, 0)); err != nil {
			t.Fatal(err)
		}
	}
	st, err := os.Stat(effortDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	made := func(f func()) uint64 {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		f()
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc
	}
	small := made(func() {
		if sums, ok := effortDiskRead("k0"); !ok || len(sums) != 10 {
			t.Fatalf("read %v %d", ok, len(sums))
		}
	})
	// the file's bytes and little else
	if most := uint64(st.Size()) * 5 / 4; small > most {
		t.Fatalf("reading 10 threads of a file of %d bytes made %d; want at most %d", st.Size(), small, most)
	}
	if has := made(func() {
		if !effortDiskHas("k3") || effortDiskHas("k9") {
			t.Fatal("the file's keys")
		}
	}); has > uint64(st.Size())*5/2 {
		t.Fatalf("asking for two keys of a file of %d bytes made %d", st.Size(), has)
	}
}

// A page made cold writes the effort beside its cells when the file has none
// under that key, and leaves one that's there as it is.
func TestColdPageLeavesWrittenEffort(t *testing.T) {
	pageHome(t)
	cut := time.Date(2026, 12, 23, 0, 0, 0, 0, time.Local)
	if err := effortDiskWrite("written", cut, time.Time{}, someEffort(2, 1)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(effortDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	cold := func(effortKey string) {
		if _, ok := pageCold(cut, cut.AddDate(0, 0, -7), nil, nil, [3][]*rowChunk{}, "page", effortKey); !ok {
			t.Fatal("not made")
		}
	}
	cold("written")
	if after, _ := os.ReadFile(effortDiskPath()); !bytes.Equal(before, after) {
		t.Errorf("the effort that was there was written again: %s", after)
	}
	cold("new")
	if !effortDiskHas("new") || !effortDiskHas("written") {
		t.Errorf("has new %v, written %v, want both", effortDiskHas("new"), effortDiskHas("written"))
	}
}
