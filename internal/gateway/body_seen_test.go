package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// seenWords are pieces the random bodies of these tests are made of: words
// the steps ask for, near misses of them, escapes, quotes left open, text
// long enough for mayHoldOddBase64 and leanImages.
func seenWords(r *rand.Rand) []string {
	b64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("magpie!"), 40))
	return []string{
		`"type":"thinking",`, `"type" : "text"`, `"typ`, `"thinking"`, `thinking"`, `"signature":"`, `"advisor_20`,
		`"advisor-20`, `"name":"",`, `"name": null`, `"name":"x"`, `""`, `"`, `\"`, `\\`, `\u0022`, `\u005f`, `\u4e2d`, `\u00`,
		`image/png`, `image\/png`, `srvtoolu_01`, `"a"`, `"ab"`, `"abcdefg"`, `"abcdefgh"`, `"abcdefghi"`,
		`"` + strings.Repeat("w", 63) + `"`, `"` + strings.Repeat("w", 64) + `"`, `"` + strings.Repeat("w", 65) + `"`,
		`"` + b64[:64+r.IntN(80)] + `"`, `"` + strings.ReplaceAll(b64[:80], "b", "-") + `"`,
		`"data:image/png;base64,` + strings.Repeat(b64, 6) + `"`, `"iVBORw0KGgo` + strings.Repeat(b64, 6) + `"`,
		"\n", " ", "{", "}", ",", ":", "[1,2]", "the quick brown fox ", "工具",
	}
}

func seenBody(r *rand.Rand, n int) []byte {
	words := seenWords(r)
	// few kinds a body, so that most needles are absent from it
	r.Shuffle(len(words), func(i, j int) { words[i], words[j] = words[j], words[i] })
	words = words[:3+r.IntN(12)]
	b := make([]byte, 0, n+3000)
	for len(b) < n {
		b = append(b, words[r.IntN(len(words))]...)
	}
	return slices.Clip(b)
}

// seenNeedles are what to ask b for: every word there is, and slices of b
// itself, some with a byte changed.
func seenNeedles(r *rand.Rand, b []byte) []string {
	out := []string{`"type"`, `"tools"`, `"tool_choice"`, `"advisor_`, `"type":"thinking"`, `","`, `""`, `"image"`, "image/", `"x`}
	for _, w := range seenWords(r) {
		if len(w) > 1 {
			out = append(out, w)
		}
	}
	for range 40 {
		n := 2 + r.IntN(80)
		at := r.IntN(len(b) - n)
		s := slices.Clone(b[at : at+n])
		if r.IntN(2) == 0 {
			s[r.IntN(n)] = `"\aw_`[r.IntN(5)]
		}
		out = append(out, string(s))
	}
	return out
}

// seenAnswers fails when anything asked of b, held, isn't what a search of
// the same bytes held by nobody says.
func seenAnswers(t *testing.T, what string, b []byte, needles []string) {
	t.Helper()
	loose := bytes.Clone(b)
	for _, sep := range needles {
		want := bytes.Index(b, []byte(sep))
		for range 2 { // looked for, then remembered
			if got := bodyIndex(b, sep); got != want {
				t.Fatalf("%s: %.90q is at %d, not %d", what, sep, want, got)
			}
		}
		if got, want := bodyCount(b, sep, 3), min(3, bytes.Count(b, []byte(sep))); got != want {
			t.Fatalf("%s: %.90q counted %d times, not %d", what, sep, got, want)
		}
	}
	for _, kv := range [][]string{{`"type"`, `"thinking"`}, {`"type"`, `"thinking"`, `"text"`}, {`"name"`, `""`, "null"}, {`"nam"`, `"x"`}} {
		if got, want := bodyHasValue(b, kv[0], kv[1:]...), bodyHasValue(loose, kv[0], kv[1:]...); got != want {
			t.Fatalf("%s: %v: %v, want %v", what, kv, got, want)
		}
	}
	for range 2 {
		if got, want := mayEscapeASCII(b), escapesASCII(loose); got != want {
			t.Fatalf("%s: escapes: %v, want %v", what, got, want)
		}
	}
	if got, want := mayHoldOddBase64(b), mayHoldOddBase64(loose); got != want {
		t.Fatalf("%s: odd base64: %v, want %v", what, got, want)
	}
	lean, _ := leanImages(b, false)
	want, _ := leanImages(loose, false)
	if !bytes.Equal(lean, want) {
		t.Fatalf("%s: without its pictures it is %d bytes, not %d", what, len(lean), len(want))
	}
}

// What is remembered of a body being served answers every question as a
// search of it does: of the whole, of a part, and whatever its bytes are.
func TestHeldBodyAnswersAsASearch(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 7))
		b := seenBody(r, validMemoMin+r.IntN(9000))
		off := holdBodyScoped(b, nil)
		needles := seenNeedles(r, b)
		seenAnswers(t, fmt.Sprint("seed ", seed), b, needles)
		b2 := seenBody(r, 3*validMemoMin)
		off2 := holdBodyScoped(b2, nil)
		for range 3 {
			from := r.IntN(len(b2) - validMemoMin)
			part := b2[from : from+validMemoMin+r.IntN(len(b2)-from-validMemoMin)]
			seenAnswers(t, fmt.Sprint("a part, seed ", seed), part, needles)
		}
		off()
		off2()
	}
}

// A changed copy of a body is known by what was known of the body and by
// the changed places: whatever they add, take away, or split.
func TestChangedBodyAnswersAsASearch(t *testing.T) {
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 8))
		b := seenBody(r, 2*validMemoMin+r.IntN(4000))
		off := holdBodyScoped(b, nil)
		needles := seenNeedles(r, b)
		for _, sep := range needles {
			bodyIndex(b, sep)
		}
		mayEscapeASCII(b)
		var edits []bodyEdit
		var out []byte
		words, from := seenWords(r), 0
		for range 1 + r.IntN(3) {
			at := from + r.IntN(min(len(b)-from, 1+r.IntN(30_000)))
			old := min(r.IntN(40), len(b)-at)
			now := words[r.IntN(len(words))]
			if r.IntN(3) == 0 {
				now = now[:r.IntN(len(now)+1)]
			}
			out = append(append(out, b[from:at]...), now...)
			edits = append(edits, bodyEdit{at, old, len(now)})
			if from = at + old; from == len(b) {
				break
			}
		}
		out = slices.Clip(append(out, b[from:]...))
		// slices across the changed places, as they are and were
		moved := 0
		for _, e := range edits {
			for range 12 {
				i := max(0, e.at-r.IntN(20))
				needles = append(needles, string(b[i:min(len(b), i+2+r.IntN(30))]))
				i = max(0, e.at+moved-r.IntN(20))
				needles = append(needles, string(out[i:min(len(out), i+2+r.IntN(30))]))
			}
			moved += e.now - e.old
		}
		needles = slices.DeleteFunc(needles, func(s string) bool { return len(s) < 2 })
		seen := seenAfter(b, out, edits...)
		if seen == nil || seen.words == nil {
			t.Fatal("nothing came along")
		}
		offOut := holdBodyScoped(out, &heldLong{n: len(out), seen: seen})
		seenAnswers(t, fmt.Sprintf("seed %d, edits %v", seed, edits), out, needles)
		offOut()
		off()
	}
}

// No piece of a body is ever said to be missing from it: every piece of
// short bodies, with words in quotes as long as those kept and longer.
func TestWordSetHoldsEveryPiece(t *testing.T) {
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 11))
		b := make([]byte, 1+r.IntN(170))
		every := []int{2, 5, 20, 70}[r.IntN(4)] // a quote each so many bytes
		for i := range b {
			if b[i] = "ab\\ _"[r.IntN(5)]; r.IntN(every) == 0 {
				b[i] = '"'
			}
		}
		b = slices.Clip(b)
		var w wordSet
		w.add(b, 0, len(b))
		for i := range b {
			for j := i + 1; j <= len(b); j++ {
				if w.lack(string(b[i:j])) {
					t.Fatalf("seed %d: %q isn't in %q", seed, b[i:j], b)
				}
			}
		}
	}
	var none wordSet
	none.add([]byte(`{"type":"text"}`), 0, 15)
	for sep, want := range map[string]bool{`"tools"`: true, `"type"`: false, `"no_such_kind_`: true, `"no_such`: false, "tools": false, `"type":"image"`: true} {
		if none.lack(sep) != want {
			t.Errorf("%s: missing %v, want %v", sep, !want, want)
		}
	}
}

// A string as short as base64 is told by, and one shorter or longer.
func TestWordSetOddBase64Lengths(t *testing.T) {
	yes := 0
	for n := 56; n <= 72; n++ {
		for _, c := range []string{"a-", "ab"} {
			body := []byte(`{"data":"` + strings.Repeat(c, n)[:n] + `"}`)
			var w wordSet
			w.add(body, 0, len(body))
			if want := mayHoldOddBase64(body); w.oddBase64 != want {
				t.Errorf("%d of %q: %v, want %v", n, c, w.oddBase64, want)
			} else if want {
				yes++
			}
		}
	}
	if yes == 0 || yes == 34 {
		t.Fatalf("%d of 34: nothing told apart", yes)
	}
}

// An escape that an edit completes, with half of it in what was there
// before, is seen in the changed body.
func TestChangedBodyEscapeAcrossTheEdit(t *testing.T) {
	pad := `{"pad":"` + strings.Repeat("words ", validMemoMin/5) + `","text":"`
	for _, c := range []struct{ was, before, old, now string }{
		{`\u00zz`, `\u00`, `zz`, `41`},
		{`\u0z41`, `\u0`, `z`, `0`},
		{`\z0041`, `\`, `z`, `u`},
		{`zu0041`, ``, `z`, `\`},
	} {
		body := []byte(pad + c.was + `"}`)
		at := len(pad) + len(c.before)
		out := slices.Concat(body[:at], []byte(c.now), body[at+len(c.old):])
		off := holdBodyScoped(body, nil)
		if mayEscapeASCII(body) || !mayEscapeASCII(out) {
			t.Fatalf("%s: not the case meant", c.was)
		}
		s := seenAfter(body, out, bodyEdit{at: at, old: len(c.old), now: len(c.now)})
		off()
		if s == nil || s.escape == -1 {
			t.Errorf("%s made %s: no escape seen", c.was, out[len(pad):])
		}
	}
}

// seenKept is what is remembered of the held body b.
func seenKept(b []byte) (at map[string]int, known bool) {
	heldBodies.Lock()
	defer heldBodies.Unlock()
	s := heldBodies.seen[&b[0]]
	if s == nil {
		return nil, false
	}
	return s.at, s.words != nil
}

// A word in quotes the body doesn't have is known to be missing without a
// search, and a word that was looked for isn't looked for again in the
// copy the request goes on as.
func TestMissingWordNeedsNoSearch(t *testing.T) {
	body := largeConversation(provider.Anthropic, "fake/m1", 80_000)
	defer holdBodyScoped(body, nil)()
	for _, sep := range []string{`"no_such_member"`, `"no_such_kind_`} {
		if bodyHas(body, sep) {
			t.Fatalf("%s found", sep)
		}
		if at, _ := seenKept(body); len(at) != 0 {
			t.Fatalf("looked for %s: %v", sep, at)
		}
	}
	if bodyHas(body, "srvtoolu_") {
		t.Fatal("srvtoolu_ found")
	}
	if at, _ := seenKept(body); at["srvtoolu_"] != -1 {
		t.Fatalf("not kept: %v", at)
	}

	// asked for from a buffer that is used again
	buf := []byte("srvtoolv_")
	bodyHasBytes(body, buf)
	copy(buf, "XXXXXXXXX")
	if at, _ := seenKept(body); at["srvtoolv_"] != -1 {
		t.Fatalf("not kept as asked: %v", at)
	}

	line := `x-anthropic-billing-header: cc_version=2.1.0; cc_entrypoint=cli; cch=00000;`
	withLine := bytes.Replace(body, []byte(`"messages"`), fmt.Appendf(nil, `"system":[{"type":"text","text":%q},{"type":"text","text":"hi"}],"messages"`, line), 1)
	defer holdBodyScoped(withLine, nil)()
	bodyHas(withLine, "srvtoolu_")
	bodyIndex(withLine, `"messages"`)
	for name, f := range map[string]func([]byte) ([]byte, func()){
		"model": func(b []byte) ([]byte, func()) { return rewriteModelHeldCut(b, "claude-other", modelCuts{}) },
		"model and thinking": func(b []byte) ([]byte, func()) {
			return rewriteModelAndThinkingOffHeldCut(b, "claude-other", modelCuts{})
		},
		"thinking": thinkingOffUnlessAskedHeld,
		"billing line": func(b []byte) ([]byte, func()) {
			return rewriteModelHeldCut(b, "claude-other", modelCuts{billing: true})
		},
	} {
		out, off := f(withLine)
		if off == nil {
			t.Fatalf("%s: not held", name)
		}
		at, known := seenKept(out)
		if !known || at["srvtoolu_"] != -1 || at[`"messages"`] != bytes.Index(out, []byte(`"messages"`)) {
			t.Errorf("%s: %d bytes from %d, what was known is gone: %v %v", name, len(out), len(withLine), known, at)
		}
		seenAnswers(t, name, out, []string{`"model"`, `"thinking"`, `"disabled"`, `"claude-other"`, `"fake/m1"`, `"system"`, "x-anthropic-billing-header:", "srvtoolu_", `"messages"`, `"type":"disabled"`})
		off()
		if at, known := seenKept(out); known || at != nil {
			t.Errorf("%s: still kept once let go", name)
		}
	}
}

// The needles kept of one body are bounded: those made from a request's
// own ids are new each time.
func TestSeenNeedlesAreBounded(t *testing.T) {
	body := largeConversation(provider.Chat, "fake/m1", 80_000)
	defer holdBodyScoped(body, nil)()
	for i := range 3 * seenMost {
		if bodyHas(body, fmt.Sprintf("call-%d-none", i)) {
			t.Fatal("found")
		}
	}
	if at, _ := seenKept(body); len(at) != seenMost {
		t.Fatalf("%d kept, want %d", len(at), seenMost)
	}
}

// Steps of one request ask at the same time as others end.
func TestSeenAskedAtOnce(t *testing.T) {
	body := largeConversation(provider.Chat, "fake/m1", 60_000)
	want := bytes.Index(body, []byte(`"messages"`))
	for range 20 {
		b := bytes.Clone(body)
		off := holdBodyScoped(b, nil)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				for j := range 30 {
					if i == 0 && j == 15 {
						off()
					}
					if bodyIndex(b, `"messages"`) != want || bodyHas(b, fmt.Sprintf("none-%d", j)) || bodyHas(b, `"none"`) || mayEscapeASCII(b) {
						t.Error("a wrong answer")
						return
					}
				}
			})
		}
		wg.Wait()
	}
}

// A cursor says of each part what a search of the part says.
func TestWordCursorAnswersAsASearch(t *testing.T) {
	for seed := range uint64(80) {
		r := rand.New(rand.NewPCG(seed, 9))
		b := seenBody(r, 3000)
		sep := []string{`"thinking"`, `"a"`, `""`, "image/"}[r.IntN(4)]
		c := cursorIn(b, sep)
		for from := 0; from < len(b); from += r.IntN(40) {
			to := min(len(b), from+r.IntN(200))
			if got, want := c.in(from, to), bytes.Contains(b[from:to], []byte(sep)); got != want {
				t.Fatalf("seed %d: %q in [%d:%d]: %v, want %v", seed, sep, from, to, got, want)
			}
		}
	}
}

// The ids of a request's own calls are read whatever way their kind is
// spelled, and only theirs.
func TestClientToolUseIDsSpelled(t *testing.T) {
	kinds := []string{`"tool_use"`, `"tool\u005fuse"`, `"\u0074ool_use"`, `"text"`, `"tool_result"`, `"tool_use_x"`}
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 10))
		var msgs []string
		var want []string
		one := r.IntN(2) == 0 // only as it is
		for m := range 40 {
			var blocks []string
			for i := range r.IntN(5) {
				k := kinds[r.IntN(len(kinds))]
				if one && strings.Contains(k, `\`) {
					k = kinds[0]
				}
				id := fmt.Sprintf("toolu_%d_%d", m, i)
				blocks = append(blocks, fmt.Sprintf(`{"id":%q,"type":%s,"text":"say \"tool_use\""}`, id, k))
				var s string
				json.Unmarshal([]byte(k), &s)
				if s == "tool_use" {
					want = append(want, id)
				}
			}
			msgs = append(msgs, `{"role":"assistant","content":[`+strings.Join(blocks, ",")+`]}`)
		}
		body := []byte(`{"messages":[` + strings.Join(msgs, ",") + `],"x":"tool_use","pad":"` + strings.Repeat("p", validMemoMin) + `","y":"\"tool_use\"","z":["tool_use"]}`)
		off := holdBodyScoped(body, nil)
		got := clientToolUseIDs(body)
		for m := range 40 {
			for i := range 5 {
				id := fmt.Sprintf("toolu_%d_%d", m, i)
				if has := got != nil && got.has(id); has != slices.Contains(want, id) {
					t.Fatalf("seed %d: %s held: %v", seed, id, has)
				}
			}
		}
		off()
	}
}

// BenchmarkWordSet is the one pass over a body's quotes.
func BenchmarkWordSet(b *testing.B) {
	body := largeConversation(provider.Anthropic, "fake/m1", 1_300_000)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		var w wordSet
		w.add(body, 0, len(body))
	}
}
