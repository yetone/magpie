package sessions

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/testenv"
)

// saidRunsWas and saidWordsWas are how the index took a text's words before
// #2278, a slice a run and a string a word.
func saidRunsWas(text string, each func(run []rune, han bool)) {
	var run []rune
	han := false
	end := func() {
		if len(run) > 0 {
			each(run, han)
			run = run[:0]
		}
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			if !han {
				end()
			}
			han = true
			run = append(run, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			if han {
				end()
			}
			han = false
			run = append(run, unicode.ToLower(r))
		default:
			end()
		}
	}
	end()
}

func saidWordsWas(text string, emit func(string)) {
	saidRunsWas(text, func(run []rune, han bool) {
		if !han {
			emit(string(run[:min(len(run), saidWordMax)]))
			return
		}
		for i := 0; i+1 < len(run); i++ {
			emit(string(run[i : i+2]))
		}
		emit(string(run[len(run)-1:]))
	})
}

func saidWordList(text string) (out []string) {
	saidWords(text, func(w []byte, _ saidKind) { out = append(out, string(w)) })
	return out
}

// TestSaidWordsAsBefore: the words of any text are what they were, in the
// same order, so that an index made before stays right.
func TestSaidWordsAsBefore(t *testing.T) {
	same := func(text string) {
		t.Helper()
		var want []string
		saidWordsWas(text, func(w string) { want = append(want, w) })
		if got := saidWordList(text); !slices.Equal(got, want) {
			t.Fatalf("%q: words %q, want %q", text, got, want)
		}
	}
	for r := range rune(0x20000) { // every character by itself and between others
		same(string(r))
		same("a" + string(r) + "世" + string(r) + "b" + string(r))
	}
	for _, n := range []int{saidWordMax - 1, saidWordMax, saidWordMax + 1, 5 * saidWordMax} {
		for _, c := range []string{"a", "Z", "é", "İ", "𝒳", "世", "가"} {
			same(strings.Repeat(c, n) + " x")
			same("x" + strings.Repeat(c, n) + "世")
		}
	}
	parts := []string{"a", "Z", "9", " ", "_", "-", "é", "É", "e\u0301", "İ", "K", "ß", "ﬁ", "世", "界", "の", "カ", "ｶ", "가", "\u1100", "々", "〇", "。", "，", "𠀀", "😀", "\xff", "\xe4\xb8", "\x00", "٣", "अ", "ि"}
	r := rand.New(rand.NewPCG(2278, 2))
	for range 20000 {
		var b strings.Builder
		for range r.IntN(24) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		same(b.String())
	}
}

// TestSaidWordsMakeNothing: taking the words of a text allocates nothing.
func TestSaidWordsMakeNothing(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	text := strings.Repeat("Fix the OAuth-login, 修复登录问题 déjà vu ", 100)
	words := 0
	if n := testenv.AllocsPerRun(20, func() { saidWords(text, func(w []byte, _ saidKind) { words += len(w) }) }); n > 1 {
		t.Errorf("%.0f objects made for the words of a text", n)
	}
	if words == 0 {
		t.Fatal("no words")
	}
}

// urlUnescapedWas is urlUnescaped as it was, a byte at a time.
func urlUnescapedWas(text string) (string, bool) {
	hex := func(c byte) (byte, bool) {
		switch {
		case '0' <= c && c <= '9':
			return c - '0', true
		case 'a' <= c && c <= 'f':
			return c - 'a' + 10, true
		case 'A' <= c && c <= 'F':
			return c - 'A' + 10, true
		}
		return 0, false
	}
	var b []byte
	changed := false
	for i := 0; i < len(text); {
		j, run := i, []byte(nil)
		for j+2 < len(text) && text[j] == '%' {
			h, ok1 := hex(text[j+1])
			l, ok2 := hex(text[j+2])
			if !ok1 || !ok2 {
				break
			}
			run = append(run, h<<4|l)
			j += 3
		}
		switch {
		case len(run) > 0 && utf8.Valid(run):
			b, changed, i = append(b, run...), true, j
		case len(run) > 0:
			b, i = append(b, text[i:j]...), j
		default:
			b, i = append(b, text[i]), i+1
		}
	}
	if !changed {
		return text, false
	}
	return string(b), true
}

// TestSaidUnescapedAsBefore: escapes are undone as they were, and the words
// of the pieces that have one, with those of the text as written, are the
// words the whole of it undone added.
func TestSaidUnescapedAsBefore(t *testing.T) {
	all := func(texts ...string) map[string]bool {
		set := map[string]bool{}
		for _, text := range texts {
			for _, w := range saidWordList(text) {
				set[w] = true
			}
		}
		return set
	}
	undone, whole := 0, 0
	same := func(text string) {
		t.Helper()
		want, escaped := urlUnescapedWas(text)
		if got, ok := urlUnescaped(text); got != want || ok != escaped {
			t.Fatalf("%q: undone %q (%v), want %q (%v)", text, got, ok, want, escaped)
		}
		pieces := []string{text}
		saidUnescaped(text, func(plain string) {
			pieces = append(pieces, plain)
			undone += len(plain)
		})
		if escaped {
			whole += len(want)
		}
		if got, want := all(pieces...), all(text, want); !maps.Equal(got, want) {
			t.Fatalf("%q: words %v, want %v", text, got, want)
		}
	}
	for _, text := range []string{"", "%", "%2", "%2F", "%%2F", "a%2", "%2F%", "%C3", "%C3%A9", "%C3x%A9", "%ff%2F", "%E4%BD%A0 %E4", "a%20b c", "caf%C3%A9 au lait", "x%0Ay"} {
		same(text)
	}
	r := rand.New(rand.NewPCG(2278, 4))
	parts := []string{"a", "Z9", " ", " ", "\n", "\t", "%", "%2F", "%20", "%e4%bd%a0", "%e4", "%bd%a0", "%C3%A9", "%4", "2", "F", "%25", "世", "\u00a0", "\u3000", "\xe4", "\xbd\xa0", "_", "."}
	for range 40000 {
		var b strings.Builder
		for range r.IntN(24) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		same(b.String())
	}
	link := strings.Repeat("lorem ipsum ", 5000) + "https%3A%2F%2Fapi.example.com " + strings.Repeat("dolor sit ", 5000)
	undone, whole = 0, 0
	same(link)
	if undone == 0 || undone > whole/100 {
		t.Errorf("%d bytes undone of %d for one link", undone, whole)
	}
}

// TestSaidUnescapedOnce: undoing a text's escapes makes one copy of it, and
// none when there is nothing to undo.
func TestSaidUnescapedOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	for text, want := range map[string]float64{strings.Repeat("a%2Fb%E4%BD%A0", 2000): 1, strings.Repeat("50% off, %C3 ", 2000): 0} {
		if n := testenv.AllocsPerRun(20, func() { urlUnescaped(text) }); n != want {
			t.Errorf("%.20q…: %.0f objects made, want %.0f", text, n, want)
		}
	}
}

// saidWordsOf are n words, each another.
func saidWordsOf(of string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%s%d ", of, i)
	}
	return b.String()
}

func saidOne(t *testing.T, db *sql.DB, q string, args ...any) (n int) {
	t.Helper()
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// TestSaidWrittenTogether: the sessions read one after another go into the
// index in one commit, which FTS5 writes as one segment.
func TestSaidWrittenTogether(t *testing.T) {
	dir := t.TempDir()
	var list []saidSession
	for i := range 3 { // fewer than FTS5 merges by itself
		list = append(list, saidFile(t, dir, "claude", fmt.Sprintf("c%d", i), time.Now(), claudeAsked, claudeSaid))
	}
	x := saidTestIndex(t, func() []saidSession { return list })
	f, err := x.search(context.Background(), NeedleOf("salt"), "", 10)
	if err != nil || len(f.Hits) != 3 || f.Indexed != 3 {
		t.Fatalf("salt found in %v, %d indexed: %v", saidAgents(f), f.Indexed, err)
	}
	if n := saidOne(t, x.db, `SELECT count(DISTINCT segid) FROM said_idx`); n != 1 {
		t.Fatalf("three sessions made %d segments, want 1", n)
	}
}

// TestSaidBatchWritesAsItFills: what is held is written once it is
// saidBatchBytes, or has been held for saidBatchTime, and not before.
func TestSaidBatchWritesAsItFills(t *testing.T) {
	x := saidTestIndex(t, nil)
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	wrote := 0
	b := saidBatch{db: db, wrote: func(n int) { wrote += n }}
	files := func() int { return saidOne(t, db, `SELECT count(*) FROM files`) }
	b.add(saidWritten{key: "claude:a", chunks: saidReads("alpha one")})
	b.add(saidWritten{key: "claude:b", chunks: saidReads("beta")})
	b.since = time.Now().Add(time.Hour) // however slow the machine is
	if n := files(); n != 0 || wrote != 0 {
		t.Fatalf("%d written at once, %d told", n, wrote)
	}
	b.add(saidWritten{key: "claude:c", chunks: saidReads(strings.Repeat("x ", saidBatchBytes/4), strings.Repeat("y ", saidBatchBytes/4))})
	if n := files(); n != 3 || wrote != 3 {
		t.Fatalf("%d written of a full batch, %d told", n, wrote)
	}
	b.add(saidWritten{key: "claude:d", chunks: saidReads("delta")})
	b.since = time.Now().Add(-saidBatchTime)
	b.add(saidWritten{key: "claude:e", chunks: saidReads("epsilon")})
	if n := files(); n != 5 || wrote != 5 {
		t.Fatalf("%d written after %s, %d told", n, saidBatchTime, wrote)
	}
	b.flush()
	if wrote != 5 {
		t.Fatalf("nothing held is told as %d", wrote-5)
	}
}

// TestSaidBatchLeavesOneOut: a session the database won't take keeps no
// other of its batch out, and leaves nothing of itself.
func TestSaidBatchLeavesOneOut(t *testing.T) {
	x := saidTestIndex(t, nil)
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER no BEFORE INSERT ON files WHEN NEW.key = 'claude:bad' BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	wrote := 0
	b := saidBatch{db: db, wrote: func(n int) { wrote += n }}
	b.add(saidWritten{key: "claude:a", chunks: saidReads("zanzibar")})
	b.add(saidWritten{key: "claude:bad", chunks: saidReads("zanzibar")})
	b.add(saidWritten{key: "claude:z", chunks: saidReads("zanzibar")})
	b.flush()
	if wrote != 2 {
		t.Errorf("%d told, want 2", wrote)
	}
	keys, err := saidFind(context.Background(), db, saidTerms("zanzibar"))
	if err != nil || !reflect.DeepEqual(keys, map[string][]saidSpan{"claude:a": nil, "claude:z": nil}) {
		t.Errorf("found in %v (%v)", keys, err)
	}
	if n := saidOne(t, db, `SELECT count(*) FROM chunks`); n != 2 {
		t.Errorf("%d rows, want 2", n)
	}
	b.add(saidWritten{key: "claude:bad", chunks: saidReads("alone")})
	b.flush()
	if wrote != 2 || len(b.held) != 0 {
		t.Errorf("alone it is told as %d, %d held", wrote-2, len(b.held))
	}
}

// TestSaidStoppedKeepsWhatWasRead: a run told to stop writes what it had
// read by then, and reads no more.
func TestSaidStoppedKeepsWhatWasRead(t *testing.T) {
	dir := t.TempDir()
	var list []saidSession
	for i := range 5 {
		list = append(list, saidFile(t, dir, "claude", fmt.Sprintf("c%d", i), time.Now().Add(-time.Duration(i)*time.Hour), claudeAsked, claudeSaid))
	}
	x := saidTestIndex(t, func() []saidSession { return list })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	scanHook = func(p string, _ int64) {
		if p == list[1].path {
			x.quit.Store(true)
		}
	}
	t.Cleanup(func() { scanHook = nil })
	x.refresh(db)
	if n := saidOne(t, db, `SELECT count(*) FROM files`); n != 2 || x.indexed != 2 {
		t.Fatalf("%d written, %d told, want the 2 read", n, x.indexed)
	}
}

// TestSaidReadTwiceIsKeptOnce: a session another magpie put in the index
// while this one was reading it is there once.
func TestSaidReadTwiceIsKeptOnce(t *testing.T) {
	list := []saidSession{saidFile(t, t.TempDir(), "claude", "c1", time.Now(), claudeAsked, claudeSaid)}
	x := saidTestIndex(t, func() []saidSession { return list })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	other := false
	scanHook = func(string, int64) {
		if !other {
			other = true
			if err := saidWrite(db, []saidWritten{{key: "claude:c1", path: list[0].path, chunks: saidReads("salt")}}); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(func() { scanHook = nil })
	x.refresh(db)
	if n := saidOne(t, db, `SELECT count(*) FROM chunks WHERE key = 'claude:c1'`); !other || n != 1 {
		t.Fatalf("%d rows of it, want 1", n)
	}
}

// TestSaidLongSessionInChunks: a session of more words than a row holds is
// in several, each word found, and the next session has none of them.
func TestSaidLongSessionInChunks(t *testing.T) {
	var words saidWordSet
	words.text(Part{Kind: "text", Role: "user", Text: saidWordsOf("w", saidChunk)})
	words.text(Part{Kind: "text", Role: "user", Text: "w1 %2Fapi.example.com w1"})
	got := words.take()
	if len(got) != 2 || len(strings.Fields(got[0].words)) != saidChunk {
		t.Fatalf("%d chunks", len(got))
	}
	last := strings.Fields(got[1].words)
	slices.Sort(last)
	if want := []string{"2fapi", "api", "com", "example", "w1"}; !slices.Equal(last, want) {
		t.Fatalf("the last chunk is %q, want %q", last, want)
	}
	if got := words.take(); len(got) != 0 {
		t.Fatalf("the next session begins with %d chunks", len(got))
	}
}

// TestSaidTuned: an index has FTS5's settings, one made before too, and what
// it held is still found.
func TestSaidTuned(t *testing.T) {
	x := saidTestIndex(t, nil)
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	tuned := func() bool {
		return saidOne(t, x.db, `SELECT count(*) FROM said_config WHERE k = 'hashsize' AND v = 4194304 OR k = 'automerge' AND v = 8`) == 2
	}
	if !tuned() {
		t.Fatal("a new index has not the settings")
	}
	for _, q := range []string{`INSERT INTO said(said, rank) VALUES('hashsize', 1048576)`, `INSERT INTO said(said, rank) VALUES('automerge', 4)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := saidWrite(db, []saidWritten{{key: "claude:a", chunks: saidReads("zanzibar")}}); err != nil || tuned() {
		t.Fatal("the fixture is not an index made before: ", err)
	}
	x.close()
	if db, err = x.open(); err != nil || !tuned() {
		t.Fatal("an index made before has not the settings: ", err)
	}
	if keys, err := saidFind(context.Background(), db, saidTerms("zanzibar")); err != nil || !saidHas(keys, "claude:a") {
		t.Fatalf("found in %v (%v)", keys, err)
	}
}

// A session whose read fails part way isn't in the index, and what was
// read of it isn't put down as said in the next one.
func TestSaidReadHalfWay(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "omb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE messages(thread_id TEXT, role TEXT, kind TEXT, text TEXT, json TEXT, at INTEGER)`,
		`INSERT INTO messages VALUES('t1', 'user', 'text', 'to zanzibar', '{}', 1), ('t1', NULL, 'text', 'x', '{}', 2)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	half := saidSession{key: "openmausbot:t1", agent: "openmausbot", id: "t1", path: filepath.Join(dir, "omb.db") + "#t1", last: now, total: 1}
	next := saidFile(t, dir, "claude", "c1", now.Add(-time.Minute), claudeAsked, claudeSaid)
	x := saidTestIndex(t, func() []saidSession { return []saidSession{half, next} })
	ctx := context.Background()
	x.search(ctx, NeedleOf("zanzibar"), "", 10)
	if keys, err := saidFind(ctx, x.db, saidTerms("zanzibar")); err != nil || len(keys) != 0 {
		t.Fatalf("the half read is in %v (%v)", keys, err)
	}
	if keys, err := saidFind(ctx, x.db, saidTerms("login")); err != nil || !saidHas(keys, "claude:c1") || len(keys) != 1 {
		t.Fatalf("the next one's are in %v (%v)", keys, err)
	}
}

// saidReads are rows of words read whole.
func saidReads(words ...string) []saidRead {
	out := make([]saidRead, len(words))
	for i, w := range words {
		out[i].words = w
	}
	return out
}

func saidHas(found map[string][]saidSpan, key string) bool {
	_, ok := found[key]
	return ok
}
