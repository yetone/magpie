package gui

import (
	"bytes"
	"encoding/json"
	"hash/maphash"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

type rowsBufRow struct {
	Name string  `json:"name"`
	Note string  `json:"note,omitempty"`
	N    float64 `json:"n"`
}

// madeRows are rows held whole, for writeJSONRows, their sums taken of
// their JSON, all in one buffer: what a row allocates is writeJSONRows' own.
type madeRows[T any] struct {
	rows []T
	b    *bytes.Buffer
	enc  *json.Encoder
}

func rowsMade[T any](rows []T) madeRows[T] {
	b := new(bytes.Buffer)
	return madeRows[T]{rows, b, json.NewEncoder(b)}
}

func (l madeRows[T]) Len() int { return len(l.rows) }

func (l madeRows[T]) Sum(i int) (uint64, error) {
	l.b.Reset()
	err := l.enc.Encode(&l.rows[i])
	return maphash.Bytes(rowSeed, l.b.Bytes()), err
}

func (l madeRows[T]) Row(i int) any { return &l.rows[i] }

// writeJSONRows writes the rows straight into the answer, and the answer is
// byte for byte what Marshal of each row, joined, gave: the page's delta
// and its tag both rest on those bytes.
func TestWriteJSONRowsWritesWhatMarshalDid(t *testing.T) {
	rows := []rowsBufRow{
		{Name: "a<b>&c", Note: "\u2028 línea", N: 1.5},
		{Name: "", N: 0},
		{Name: "引号\"", Note: "x\ny", N: 1e21},
	}
	old := func(rows []rowsBufRow, rest any) []byte {
		var items [][]byte
		for _, r := range rows {
			b, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, b)
		}
		tail, _ := json.Marshal(rest)
		var b bytes.Buffer
		b.WriteString(`{"rows":[`)
		b.Write(bytes.Join(items, []byte(",")))
		b.WriteByte(']')
		if len(tail) > 2 {
			b.WriteByte(',')
			b.Write(tail[1:])
		} else {
			b.WriteByte('}')
		}
		b.WriteByte('\n')
		return b.Bytes()
	}
	for _, rest := range []any{struct{}{}, map[string]any{"total": 3, "at": "<now>"}} {
		for n := 0; n <= len(rows); n++ {
			// twice, so the second is written into a buffer sized from the first
			for range 2 {
				w := httptest.NewRecorder()
				writeJSONRows(w, httptest.NewRequest("GET", "/x", nil), "rows", rowsMade(rows[:n]), rest)
				if want := old(rows[:n], rest); !bytes.Equal(w.Body.Bytes(), want) {
					t.Fatalf("%d rows, rest %v:\n got %q\nwant %q", n, rest, w.Body.Bytes(), want)
				}
			}
		}
	}

	// a row that changed goes in a delta as its own bytes, and the rest as runs
	w := httptest.NewRecorder()
	writeJSONRows(w, httptest.NewRequest("GET", "/x", nil), "rows", rowsMade(rows), struct{}{})
	tag := w.Header().Get("X-Magpie-Tag")
	changed := append([]rowsBufRow(nil), rows...)
	changed[1].Name = "new"
	r := httptest.NewRequest("GET", "/x", nil)
	r.Header.Set("X-Magpie-Had", tag)
	w = httptest.NewRecorder()
	writeJSONRows(w, r, "rows", rowsMade(changed), struct{}{})
	if w.Header().Get("X-Magpie-Delta") != "rows" {
		t.Fatalf("no delta: %q", w.Body)
	}
	mid, _ := json.Marshal(changed[1])
	if want := `{"rows":[[0,1],` + string(mid) + `,[2,1]]}` + "\n"; w.Body.String() != want {
		t.Fatalf("delta\n got %q\nwant %q", w.Body, want)
	}
}

// TestJSONRowsNotCopiedEach: a poll whose answer the page has already
// encodes every row for its hash, and each row handed to the encoder as
// an any was a copy allocated for it, ~2.7 MB a Sessions poll.
func TestJSONRowsNotCopiedEach(t *testing.T) {
	if raceOn {
		t.Skip("-race: sync.Pool drops what it holds, so allocations are not what a build allocates")
	}
	rows := make([]rowsBufRow, 2000)
	for i := range rows {
		rows[i] = rowsBufRow{Name: "row", Note: "a note", N: float64(i)}
	}
	w := httptest.NewRecorder()
	writeJSONRows(w, httptest.NewRequest("GET", "/x", nil), "rows", rowsMade(rows), struct{}{})
	r := httptest.NewRequest("GET", "/x", nil)
	r.Header.Set("X-Magpie-Had", w.Header().Get("X-Magpie-Tag"))
	allocs := testenv.AllocsPerRun(5, func() {
		writeJSONRows(httptest.NewRecorder(), r, "rows", rowsMade(rows), struct{}{})
	})
	if allocs > float64(len(rows))/10 {
		t.Fatalf("a poll of %d rows the page has made %.0f allocations", len(rows), allocs)
	}
}
