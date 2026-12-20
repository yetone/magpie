package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A provider's info made in a poll's rows is the one made alone, whatever
// the rows held before: rows of another provider, of more models, or of
// the same provider in the poll before.
func TestModelRowsCarryNothingOver(t *testing.T) {
	infoSetsHome(t)
	a := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1"}
	b := provider.Provider{ID: "other", Name: "Other", Chat: "https://other.example/v1"}
	aAvail := append(infoModels("a", 9), catalog.Model{ID: "same", Name: "Same", Tag: "tagged", Rate: 2, Images: true})
	la := provider.Listing{Available: aAvail, Exposed: aAvail[:4], Newest: aAvail[:2]}
	bAvail := infoModels("b", 3)
	lb := provider.Listing{Available: bAvail, Exposed: bAvail[1:2]}
	alone := map[string]string{
		"a": infoJSON(t, providerInfoWith(a, la, nil, nil)),
		"b": infoJSON(t, providerInfoWith(b, lb, nil, nil)),
	}
	rows := new(modelRows)
	for poll, order := range [][]string{{"a", "b"}, {"b", "a"}, {"b"}, {"a", "a", "b"}, {"a", "b"}} {
		sets := infoSets{rows: rows}
		for _, name := range order {
			p, l := a, la
			if name == "b" {
				p, l = b, lb
			}
			if got := infoJSON(t, providerInfoIn(p, l, nil, nil, &sets)); got != alone[name] {
				t.Fatalf("poll %d, %s in the rows:\n%s\nwant, as made alone:\n%s", poll, name, got, alone[name])
			}
		}
		rows.done()
		for i, m := range rows.buf {
			if m.ID != "" || m.Efforts != nil || m.Tag != "" {
				t.Fatalf("poll %d: row %d kept %+v after done", poll, i, m)
			}
		}
	}
}

// A provider's rows never reach the next one's: an append past what it
// took makes a slice of its own.
func TestModelRowsTakeIsCapped(t *testing.T) {
	rows := &modelRows{buf: make([]modelJSON, 5)}
	x := rows.take(2)
	y := rows.take(3)
	x = append(x, modelJSON{ID: "x0"}, modelJSON{ID: "x1"}, modelJSON{ID: "x2"})
	y = append(y, modelJSON{ID: "y0"})
	if y[0].ID != "y0" || x[2].ID != "x2" || rows.buf[2].ID != "y0" {
		t.Fatalf("x %v y %v buf %v", x, y, rows.buf)
	}
	if z := rows.take(1); cap(z) != 1 || len(z) != 0 {
		t.Fatalf("a take past the rows: len %d cap %d", len(z), cap(z))
	}
}

// Each poll of the Providers page made every model's row anew, ~640
// bytes a model, 750 KB a poll with 40 providers of 30 models. A poll
// makes them in what the poll before made.
func TestProvidersPollMakesModelRowsOnce(t *testing.T) {
	if raceOn {
		t.Skip("-race: sync.Pool drops what it holds, so allocations are not what a build allocates")
	}
	infoSetsHome(t)
	for i := range 12 {
		p := provider.Provider{ID: fmt.Sprintf("p%02d", i), Name: fmt.Sprintf("Provider %d", i), Key: fmt.Sprintf("sk-%d", i), Chat: "http://127.0.0.1:1/v1"}
		for j := range 60 {
			p.Models = append(p.Models, fmt.Sprintf("model-%d-%d", i, j))
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	// the poll as it was: every row made anew
	mux.HandleFunc("GET /api/providers-anew", func(rw http.ResponseWriter, _ *http.Request) {
		s := providersState()
		if sum, ok := writeProvidersJSON(rw, s); ok {
			keepProvidersSummed(s, sum)
		}
	})
	// as the app serves it: a poll's files are held, read once
	h := held(mux)
	poll := func() { h.ServeHTTP(&sinkWriter{}, httptest.NewRequest("GET", "/api/providers", nil)) }
	anew := func() { h.ServeHTTP(&sinkWriter{}, httptest.NewRequest("GET", "/api/providers-anew", nil)) }
	n := 0
	for _, p := range providersState().Providers {
		n += len(p.Models)
	}
	if n < 12*60 {
		t.Fatalf("%d model rows, want %d", n, 12*60)
	}
	least := func(f func()) uint64 {
		f()
		f()
		var lo uint64
		for i := range 5 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			if d := b.TotalAlloc - a.TotalAlloc; i == 0 || d < lo {
				lo = d
			}
		}
		return lo
	}
	made, rowsMade := least(poll), least(anew)
	rowBytes := uint64(n) * uint64(unsafe.Sizeof(modelJSON{}))
	if made+rowBytes*6/10 > rowsMade {
		t.Fatalf("a poll allocated %d bytes, %d made with its rows anew: its %d rows (%d bytes) were made again", made, rowsMade, n, rowBytes)
	}
}
