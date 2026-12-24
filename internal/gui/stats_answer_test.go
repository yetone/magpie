package gui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// statsAnswer writes the stats answer a day at a time, and the answer is
// byte for byte what the Encoder of the whole gave: the page's tag rests
// on those bytes. A field added to Stats shows here as a difference.
func TestStatsAnswerWritesWhatEncodeDid(t *testing.T) {
	// Active's hours are sessions' own type, so they come in as JSON does.
	var active sessions.Active
	if err := json.Unmarshal([]byte(`{"agent":"claude","cwd":"引号\"","seconds":61,"hours":[1,2]}`), &active); err != nil {
		t.Fatal(err)
	}
	day := func(date string) sessions.Day {
		return sessions.Day{Date: date,
			Usage:  []sessions.Usage{{Agent: "codex", Cwd: "/a<b>&c", Model: "gpt x", Tokens: sessions.Tokens{Input: 3, CacheWrite1h: 1}, Cost: 1e21, Priced: true}},
			Active: []sessions.Active{active}}
	}
	for _, c := range []struct {
		st            sessions.Stats
		agents, repos map[string]string
		others        []usage.RepoUse
	}{
		{sessions.Stats{}, nil, nil, nil},
		{sessions.Stats{From: "2026-10-01", To: "2026-10-30", Days: []sessions.Day{}, Keys: []string{}}, map[string]string{}, map[string]string{}, []usage.RepoUse{}},
		{sessions.Stats{From: "<", To: "&", Days: []sessions.Day{day("2026-10-29"), {Date: "2026-10-30"}, day("x")}, Keys: []string{"codex:1", "a<b"}, Sessions: []sessions.Summary{{Key: "hidden"}}}, map[string]string{"codex": "Codex", "z": "<Z>"},
			map[string]string{"/a<b>&c": "github.com/a/b"}, []usage.RepoUse{{Computer: "<Studio>", Repo: "github.com/a/b", Agent: "codex", Model: "gpt x", Tokens: sessions.Tokens{Input: 3}, Cost: 1e21, Priced: true}}},
	} {
		var want bytes.Buffer
		if err := json.NewEncoder(&want).Encode(struct {
			sessions.Stats
			Agents map[string]string `json:"agents"`
			Repos  map[string]string `json:"repos,omitempty"`
			Others []usage.RepoUse   `json:"others,omitempty"`
		}{c.st, c.agents, c.repos, c.others}); err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := statsAnswer(&got, c.st, c.agents, c.repos, c.others); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("\n got %s\nwant %s", got.Bytes(), want.Bytes())
		}
	}
}

// writeSame holds no answer-sized buffer, and keeps none for the next:
// the stats' answers were 12.5 MB of a warm start's live heap (#2278).
// What it sends, and its tag, are the bytes write gave.
func TestSameAnswerNotHeldWhole(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 4<<20)
	write := func(w io.Writer) error {
		for i := 0; i < len(big); i += 64 << 10 {
			if _, err := w.Write(big[i : i+64<<10]); err != nil {
				return err
			}
		}
		return nil
	}
	w := httptest.NewRecorder()
	tag := writeSame(w, httptest.NewRequest("GET", "/x", nil), write) // warm
	sum := sha256.Sum256(big)
	if !bytes.Equal(w.Body.Bytes(), big) || tag != hex.EncodeToString(sum[:16]) {
		t.Fatalf("answer of %d bytes, tag %q: not what write gave", w.Body.Len(), tag)
	}
	got := leastAlloc(func() {
		w = httptest.NewRecorder()
		w.Body.Grow(len(big) + 1<<20) // the recorder's copy isn't magpie's
	}, func() {
		writeSame(w, httptest.NewRequest("GET", "/x", nil), write)
	})
	if got > uint64(len(big)/4) {
		t.Fatalf("writeSame allocated %d bytes for a %d-byte answer", got, len(big))
	}
	same := httptest.NewRequest("GET", "/x", nil)
	same.Header.Set("X-Magpie-Had", tag)
	w = httptest.NewRecorder()
	writeSame(w, same, write)
	if w.Header().Get("X-Magpie-Same") != "1" || w.Body.Len() != 0 {
		t.Fatalf("asked with its own tag: same %q, %d bytes", w.Header().Get("X-Magpie-Same"), w.Body.Len())
	}
}

// writeJSONRows holds no answer-sized buffer: the list goes out a row at a
// time, and the whole answer was 25 MB of a warm start's live heap (#2278).
func TestJSONRowsNotHeldWhole(t *testing.T) {
	if raceOn {
		t.Skip("-race: sync.Pool drops what it holds, so allocations are not what a build allocates")
	}
	big := string(bytes.Repeat([]byte("x"), 64<<10))
	rows := make([]rowsBufRow, 64)
	for i := range rows {
		rows[i] = rowsBufRow{Name: big, N: float64(i)}
	}
	w := httptest.NewRecorder()
	writeJSONRows(w, httptest.NewRequest("GET", "/x", nil), "rows", rowsMade(rows), struct{}{}) // warm
	got := leastAlloc(func() {
		w = httptest.NewRecorder()
		w.Body.Grow(len(rows)*len(big) + 1<<20) // the recorder's copy isn't magpie's
	}, func() {
		writeJSONRows(w, httptest.NewRequest("GET", "/x", nil), "rows", rowsMade(rows), struct{}{})
	})
	answer := uint64(w.Body.Len())
	if got > answer/4 {
		t.Fatalf("writeJSONRows allocated %d bytes for a %d-byte answer", got, answer)
	}
}

// leastAlloc is the least TotalAlloc of five calls of measure, each read
// on its own after prep: TotalAlloc is the whole process's, so another
// goroutine's burst lands in one round, not in all five (#5244). A cost
// in every round, like a copy of os.Environ, still counts (#8886).
func leastAlloc(prep, measure func()) uint64 {
	least := ^uint64(0)
	for range 5 {
		prep()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		measure()
		runtime.ReadMemStats(&after)
		least = min(least, after.TotalAlloc-before.TotalAlloc)
	}
	return least
}
