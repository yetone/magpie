package usage

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unique"
)

// decoderScan is scanPageDisk as a json.Decoder read the file before.
func decoderScan(b []byte) []pageDiskHead {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('[') {
		return nil
	}
	var heads []pageDiskHead
	for dec.More() {
		from := dec.InputOffset()
		for from < int64(len(b)) && (b[from] == ',' || b[from] == ' ' || b[from] == '\n' || b[from] == '\r' || b[from] == '\t') {
			from++
		}
		var h pageDiskHead
		if dec.Decode(&h) != nil || from >= int64(len(b)) || b[from] != '{' {
			return nil
		}
		h.from, h.to = from, dec.InputOffset()
		var e struct {
			Cells []json.RawMessage `json:"cells"`
		}
		json.Unmarshal(b[h.from:h.to], &e)
		h.cells = len(e.Cells)
		heads = append(heads, h)
	}
	if t, err := dec.Token(); err != nil || t != json.Delim(']') {
		return nil
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil
	}
	return heads
}

func sameHeads(a, b []pageDiskHead) bool {
	return slices.EqualFunc(a, b, func(x, y pageDiskHead) bool {
		return x.Key == y.Key && x.Cut.Equal(y.Cut) && x.Since.Equal(y.Since) && x.from == y.from && x.to == y.to && x.cells == y.cells
	})
}

// The file's pages are found where the decoder found them, with their
// keys, cut and since, however the file was written: by this code, by
// another as indented JSON, with its cells anywhere in a page, keys
// holding brackets and quotes; and a file cut short or broken holds none.
func TestScanPageDiskFindsWhatTheDecoderDid(t *testing.T) {
	cut := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var pages []pageDiskEntry
	for i, key := range []string{"", "plain", `a"]}{[,:\`, "é \x01", strings.Repeat("k", 300)} {
		e := pageDiskEntry{Key: key, Cut: cut.AddDate(0, 0, -i), At: cut, Kept: i}
		if i%2 == 1 {
			e.Since = cut.AddDate(0, -1, 0)
		}
		for j := range i * 3 {
			e.Cells = append(e.Cells, pageDiskCell{Model: fmt.Sprintf(`m"%d]`, j), N: j, D: Totals{Calls: j, Rates: &Rates{Speed: speedHist{{1, 2}, {9, 1}}}}})
		}
		if i == 2 {
			e.Speeds = speedRank{"x\x00y": &modelHist{Requests: 2, Speed: speedHist{{3, 4}}}}
		}
		pages = append(pages, e)
	}
	compact, _ := json.Marshal(pages)
	indented, _ := json.MarshalIndent(pages, "", "  ")
	tabbed, _ := json.MarshalIndent(pages, "\r\n", "\t")
	files := [][]byte{
		compact, indented, tabbed,
		[]byte(`[]`), []byte(" [ ] \n"), []byte(`[{}]`),
		[]byte(`[{"cells":[{"n":1,"d":{}},{"n":2,"d":{}}],"key":"first"}]`),
		[]byte(`[{"key":"last","cut":"2026-12-01T00:00:00Z","cells":[ {"n":1} , {} ]}]`),
		[]byte(`[{"cells":[],"key":"empty"} , {"key":"none"},{ "cells" : [ ] , "since":"2026-11-01T00:00:00Z" ,"key":"spaced" }]`),
		[]byte(`[{"key":"a","cells":[[1,[2]],{"x":"]"}],"key":"b"}]`),
	}
	if len(decoderScan(compact)) != len(pages) || len(decoderScan(files[6])) != 1 {
		t.Fatal("the decoder found none")
	}
	for _, f := range files {
		want, got := decoderScan(f), scanPageDisk(f)
		if !sameHeads(got, want) {
			t.Fatalf("%.80s…: got %+v, want %+v", f, got, want)
		}
		for i := range f {
			if got := scanPageDisk(f[:i]); got != nil {
				t.Fatalf("%.80s… cut at %d: found %+v", f, i, got)
			}
		}
	}
	for _, f := range []string{
		``, `x`, `{"key":"a"}`, `[1]`, `[{"key":1}]`, `[{"key":"a"} {"key":"b"}]`, `[{"key":"a"},]`, `[{"key":"a"}]x`,
		`[{"key":"a"}][]`, `[{"key":"a" "cells":[]}]`, `[{"key":"a","cells":[] "x":1}]`, `[{"cells":[],,"key":"a"}]`,
		`[{"key":"a",}]`, `[{,"key":"a"}]`, `[{"key":"a","cut":"never"}]`, `[{"key":"a"`, `[{"key":"a\"}]`,
	} {
		if want, got := decoderScan([]byte(f)), scanPageDisk([]byte(f)); got != nil || want != nil {
			t.Errorf("%s: found %+v, the decoder %+v", f, got, want)
		}
	}
}

// mapHist is speedHist's UnmarshalJSON through a map, as before.
func mapHist(b []byte) (speedHist, error) {
	var m map[uint16]uint32
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	out := make(speedHist, 0, len(m))
	for bin, n := range m {
		out = append(out, histCount{bin, n})
	}
	slices.SortFunc(out, func(a, b histCount) int { return cmp.Compare(a.bin, b.bin) })
	return out, nil
}

// A histogram reads back as the map read it, whether MarshalJSON wrote it
// or a map did, in a map's order, with spaces, or out of range.
func TestSpeedHistReadsAsTheMapDid(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 9))
	inputs := []string{`{}`, `null`, `{"0":0}`, `{"65535":4294967295}`, `{"65536":1}`, `{"1":4294967296}`, `{"01":2}`, `{"1":02}`,
		`{"5":1,"3":2}`, `{"3":1,"3":2}`, `{ "1":2}`, `{"1" :2}`, `{"1":2,}`, `{"-1":2}`, `{"1":-2}`, `{"1":2.5}`, `{"1":2e3}`, `{"":1}`, `{"a":1}`, `[]`, `{"1":2`, `"x"`}
	for range 3000 {
		var h speedHist
		for range r.IntN(40) {
			h.inc(uint16(r.IntN(1000)), uint32(r.IntN(1<<20)))
		}
		b, _ := h.MarshalJSON()
		inputs = append(inputs, string(b))
		m := map[string]uint32{}
		for _, c := range h {
			m[fmt.Sprint(c.bin)] = c.n
		}
		b, _ = json.Marshal(m) // a map's order: "1000" before "400"
		inputs = append(inputs, string(b))
	}
	for _, in := range inputs {
		want, werr := mapHist([]byte(in))
		var got speedHist
		gerr := got.UnmarshalJSON([]byte(in))
		if (gerr != nil) != (werr != nil) || !slices.Equal(got, want) || (got == nil) != (want == nil) {
			t.Fatalf("%s: got %v %v, want %v %v", in, got, gerr, want, werr)
		}
	}
}

// Reading a page of a file this process didn't write (a start's) makes
// its cells' slice once and reads no histogram through a map: before, a
// 3 MB file's page took 33 MB in 372k allocations to read.
func TestPageDiskReadMakesItsCellsOnce(t *testing.T) {
	pageHome(t)
	cut := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	part := &chunkPart{kept: 1, first: cut.AddDate(0, -2, 0)}
	none := unique.Make("")
	for j := range 4000 {
		d := Totals{Calls: j, Input: j * 100, Output: j, Timed: j, Rates: &Rates{}}
		for k := range 30 {
			d.Rates.Speed.inc(uint16(300+k*3+j%5), uint32(1+k))
			d.Rates.Floor.inc(uint16(200+k*2), uint32(2+k))
		}
		part.cells = append(part.cells, pageCell{provider: unique.Make("openai"), agent: unique.Make("codex"), model: unique.Make(fmt.Sprint("m", j%40)), kind: none, callerID: none, callerName: none, account: unique.Make(fmt.Sprint("acct", j%7)), computer: none, bits: cellKeep | cellCharted, bucket: int32(20000 + j), n: j + 1, d: d})
	}
	if err := pageDiskWrite("big", cut, time.Time{}, part); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(pageDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	read := func() (*chunkPart, uint64, uint64) {
		pageDiskIndex.Lock()
		pageDiskIndex.path = "" // as a start finds it
		pageDiskIndex.Unlock()
		runtime.GC()
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		got, _, ok := pageDiskRead("big")
		runtime.ReadMemStats(&b)
		if !ok {
			t.Fatal("the page wasn't read")
		}
		return got, b.TotalAlloc - a.TotalAlloc, b.Mallocs - a.Mallocs
	}
	got, alloc, mallocs := read()
	if len(got.cells) != len(part.cells) || got.cells[3999].n != 4000 || !slices.Equal(got.cells[17].d.Rates.Speed, part.cells[17].d.Rates.Speed) || !slices.Equal(got.cells[17].d.Rates.Floor, part.cells[17].d.Rates.Floor) {
		t.Fatalf("read back %d cells: %+v", len(got.cells), got.cells[17])
	}
	t.Logf("a %.2f MB file read with %.2f MB, %d allocations", float64(st.Size())/1e6, float64(alloc)/1e6, mallocs)
	if raceOn {
		return
	}
	// old: 33.09 MB (10.9× the file) in 372,069 allocations; now 8.32 MB
	// (2.75×) in 28,033
	if alloc > uint64(st.Size())*33/10 || mallocs > 34000 {
		t.Fatalf("a %.2f MB file's page read allocated %.2f MB in %d allocations, want 3.3× its size and 34,000 or fewer", float64(st.Size())/1e6, float64(alloc)/1e6, mallocs)
	}
}
