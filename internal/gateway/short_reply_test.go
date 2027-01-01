package gateway

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// What a kept turn or a hook reads of a reply is in its spool. The page a
// recent call's text is joined from was filled for these writers too, and
// as no one asked them for that text, never given back.
func TestConversationWriterFillsNoPage(t *testing.T) {
	full := &spool{limit: conversationBodyMax, pattern: "magpie-test-*"}
	defer full.discard()
	rec := httptest.NewRecorder()
	w := &conversationWriter{captureResponseWriter: &captureResponseWriter{ResponseWriter: rec, full: full}}
	w.Write([]byte("data: a\n\n"))
	var words any = w
	words.(interface {
		writeWord(streamWord) (int, error)
	}).writeWord(streamWord{b: []byte("data: b\n\n")})
	got, err := full.read()
	if want := "data: a\n\ndata: b\n\n"; err != nil || string(got) != want || rec.Body.String() != want {
		t.Fatalf("kept %q (%v), sent %q, want %q", got, err, rec.Body, want)
	}
	if w.body.n != 0 || w.body.pages[0] != nil {
		t.Fatalf("%d bytes held in pages no one reads", w.body.n)
	}
}

// TestShortStagesStartInKeptArrays: the stages of a short reply hold their
// events in the arrays the reply before it gave back, where each grew its
// own from nothing.
func TestShortStagesStartInKeptArrays(t *testing.T) {
	ev := bytes.Repeat([]byte("x"), 700)
	reply := func() {
		var in [8]stageBuf
		for i := range in {
			for range 3 {
				in[i].add(ev)
				in[i].give(len(ev))
			}
			in[i].add(ev)
		}
		for i := range in {
			in[i].free()
		}
	}
	reply()
	if n := allocBytes(reply); n > 8<<10 && !raceOn {
		t.Errorf("%d bytes allocated for 8 stages of a short reply, want at most %d", n, 8<<10)
	}
	// one that wouldn't fit doesn't take a start only to grow out of it
	big := bytes.Repeat([]byte("y"), stageStart+1)
	var s stageBuf
	s.set = new(stageSet)
	if a := s.array(len(big)); a != nil {
		t.Errorf("an array of %d for %d bytes", cap(a), len(big))
	}
	if a := s.array(stageStart); cap(a) != stageStart || len(a) != 0 {
		t.Errorf("an array of %d, %d used, for %d bytes", cap(a), len(a), stageStart)
	}
}

// TestShortStageArraysApart: what two stages hold at once is each its own,
// and what a stage gave stays as it was while it goes on.
func TestShortStageArraysApart(t *testing.T) {
	for range 50 {
		var a, b stageBuf
		a.add([]byte("aaaa"))
		b.add([]byte("bbbb"))
		was := a.give(4)
		a.add([]byte("cccc"))
		b.add([]byte("dddd"))
		if string(was) != "aaaa" || string(a.b[a.gone:]) != "cccc" || string(b.b) != "bbbbdddd" {
			t.Fatalf("%q, %q, %q", was, a.b[a.gone:], b.b)
		}
		if got := string(b.take()); got != "bbbbdddd" {
			t.Fatalf("taken %q", got)
		}
		a.free()
		b.free()
	}
}

// withDataSplit is withData as it was: every line in a list first, and the
// event grown a line at a time.
func withDataSplit(ev, data []byte) []byte {
	var out []byte
	put := false
	if bytes.IndexByte(data, '\n') >= 0 {
		data = bytes.ReplaceAll(data, []byte("\n"), []byte("\ndata: "))
	}
	for _, line := range bytes.SplitAfter(ev, []byte("\n")) {
		body := bytes.TrimRight(line, "\r\n")
		if bytes.HasPrefix(body, []byte("data:")) {
			if !put {
				out = append(append(append(out, "data: "...), data...), line[len(body):]...)
				put = true
			}
			continue
		}
		out = append(out, line...)
	}
	return out
}

func TestWithDataInOnePiece(t *testing.T) {
	parts := []string{"event: x", "data: {}", "data:", "id: 1", ": note", "", "retry: 5"}
	ends := []string{"\n", "\r\n", ""}
	for range 3000 {
		var ev strings.Builder
		for range rand.IntN(6) {
			ev.WriteString(parts[rand.IntN(len(parts))] + ends[rand.IntN(len(ends))])
		}
		data := []string{`{"a":1}`, "", "{\n}", "a\nb\nc"}[rand.IntN(4)]
		got, want := withData([]byte(ev.String()), []byte(data)), withDataSplit([]byte(ev.String()), []byte(data))
		if !bytes.Equal(got, want) {
			t.Fatalf("%q with %q is %q, want %q", ev.String(), data, got, want)
		}
	}
	ev := []byte("event: response.output_text.delta\ndata: {\"type\":\"x\"}\n\n")
	data := []byte(`{"type":"response.output_text.delta","delta":"hello"}`)
	if n := testenv.AllocsPerRun(100, func() { withData(ev, data) }); n > 1 && !raceOn {
		t.Errorf("%v allocations an event, want 1", n)
	}
}

// TestProviderNotMovedToTheHeap: asked of a provider that has none of what
// they look for, as nearly every request finds it, these leave the
// provider, some 3 KB, where it is: each made a func that kept it, and so
// had it copied to the heap on the way in, func made or not.
func TestProviderNotMovedToTheHeap(t *testing.T) {
	if raceOn {
		t.Skip("-race allocates more")
	}
	p := provider.Provider{ID: "heap", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	s := &Server{}
	body := []byte(`{"model":"m"}`)
	for name, ask := range map[string]func(){
		"keyAllows":       func() { keyAllows(r, p) },
		"keyHeldAt":       func() { keyHeldAt(r, p) },
		"withinKeyLevels": func() { s.withinKeyLevels(context.Background(), provider.Chat, body, p, "m") },
		"budgetTake":      func() { budgetTake(p, "m", 10, time.Now()) },
		"countsApart":     func() { s.countsApart(p.ID, "m") },
		"KeyAllowance":    func() { provider.KeyAllowance(p) },
		"PlanServing":     func() { p.PlanServing("m") },
		"offAt":           func() { offAt(p) },
	} {
		ask()
		if n := allocBytes(func() {
			for range 100 {
				ask()
			}
		}) / 100; n > 2<<10 { // some 700 at most, plus what else the process does meanwhile
			t.Errorf("%s: %d bytes a call", name, n)
		}
	}
}

// TestListedAtNoPlace: a provider asked by its own name has no list to
// look at, and nothing is copied for one; a group's are kept as they were.
func TestListedAtNoPlace(t *testing.T) {
	cs := make([]candidate, 6)
	for i := range cs {
		cs[i] = candidate{model: fmt.Sprint("m", i)}
	}
	if got := listedAt(cs); got != nil {
		t.Fatalf("%q of a list with no places", labels(got))
	}
	cs[1].place, cs[4].place = 2, 1
	got := listedAt(cs)
	cs[1], cs[4] = cs[0], cs[0]
	if labels(got) != "m1 m4 " || got[0].place != 2 || got[1].place != 1 {
		t.Fatalf("%q", labels(got))
	}
}

// TestAffineAtLeavesTheListAsItIs: serve reads the list affineAt was given
// after it, for what the tries passed over, so a conversation put first
// must be put first in a list of affineAt's own.
func TestAffineAtLeavesTheListAsItIs(t *testing.T) {
	for _, mode := range []string{"", provider.AffinitySession, provider.AffinityStrict, provider.AffinityOff} {
		for last := range 4 {
			cs, ws := make([]candidate, 4), make([]Weighed, 4)
			for i := range cs {
				id := fmt.Sprint("p", i)
				cs[i] = candidate{p: provider.Provider{ID: id}, model: id, rest: id}
				ws[i] = Weighed{Provider: id}
			}
			key := fmt.Sprintf("list-%s-%d/m|s", mode, last)
			sticks.Lock()
			if sticks.m == nil {
				sticks.m = map[string]stick{}
			}
			sticks.m[key] = stick{rest: cs[last].rest, who: cs[last].who(), model: cs[last].model, turn: 1, at: time.Now(), cacheRead: 100_000}
			sticks.Unlock()
			body := []byte(`{"messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":"c"}]}`)
			got, _, a, _ := affineAt(key, "list", mode, true, false, false, false, http.Header{}, provider.Chat, body, cs, planned{order: ws})
			if labels(cs) != "p0 p1 p2 p3 " || rowsSaid(ws) != rowsSaid([]Weighed{{Provider: "p0"}, {Provider: "p1"}, {Provider: "p2"}, {Provider: "p3"}}) {
				t.Errorf("%q, on %s: the list given is now %q, %q", mode, cs[last].model, labels(cs), rowsSaid(ws))
			}
			want := last
			switch mode {
			case "": // the next one's turn
				want = (last + 1) % 4
			case provider.AffinityOff:
				want = 0
			}
			if got[0].model != fmt.Sprint("p", want) {
				t.Errorf("%q, on p%d: %s first (%s), want p%d", mode, last, got[0].model, a.Why, want)
			}
			sticks.Lock()
			delete(sticks.m, key)
			sticks.Unlock()
		}
	}
}

// TestBehindOthersLeavesTheListAsItIs: with no account used up or on
// credits, as nearly every request finds them, the list is the one given,
// not a copy; with some, a list of its own, the one given left alone.
func TestBehindOthersLeavesTheListAsItIs(t *testing.T) {
	list := func() []candidate {
		var cs []candidate
		for i := range 4 {
			u := fmt.Sprintf("u%d@example.com", i)
			cs = append(cs, candidate{p: provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: u}}, model: fmt.Sprint("m", i), rest: "claude@" + u})
		}
		return cs
	}
	for _, c := range []struct {
		used  map[string]float64
		want  string
		given bool
	}{
		{map[string]float64{"u0@example.com": 20, "u1@example.com": 50}, "m0 m1 m2 m3 ", true},
		{map[string]float64{"u0@example.com": 100, "u2@example.com": 100}, "m1 m3 m0 m2 ", false},
		{map[string]float64{"u2@example.com": 100}, "m0 m1 m3 m2 ", false},
		{map[string]float64{"u0@example.com": 100, "u1@example.com": 100, "u2@example.com": 100, "u3@example.com": 100}, "m0 m1 m2 m3 ", true},
	} {
		capUsage(t, c.used)
		cs := list()
		got, keys := behindOthers(cs, time.Now())
		if labels(got) != c.want || keys != nil {
			t.Errorf("%v: %q (%v), want %q", c.used, labels(got), keys, c.want)
		}
		if labels(cs) != "m0 m1 m2 m3 " {
			t.Errorf("%v: the list given is now %q", c.used, labels(cs))
		}
		if given := &got[0] == &cs[0]; given != c.given {
			t.Errorf("%v: the list given back is the one given: %v, want %v", c.used, given, c.given)
		}
		if sunk := sinkLast(got); labels(cs) != "m0 m1 m2 m3 " || len(sunk) != 4 {
			t.Errorf("%v: sunk, the list given is now %q", c.used, labels(cs))
		}
	}
}
