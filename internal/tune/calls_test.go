package tune

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/sessions"
)

// costPlainly is replay.at said plainly: every call of every stream walked
// at the threshold, its weights looked up by its model.
func costPlainly(ss [][]Call, threshold, after, b, rework int, prices map[Name]Weights) (float64, int, int) {
	cost, n, over := 0.0, 0, 0
	summary := max(0, after-b)
	for _, s := range ss {
		w := prices[s[0].Model]
		ctx := int(s[0].Prompt)
		cost += float64(ctx)*w.Write + float64(s[0].Out)*w.Out
		for i := 1; i < len(s); i++ {
			w = prices[s[i].Model]
			d := int(s[i].Prompt - s[i-1].Prompt)
			if d < 0 || compacted(s[i-1].Prompt, s[i].Prompt) {
				d = 0
			}
			if ctx+d > threshold && ctx > after {
				cost += float64(ctx)*w.Read + float64(summary)*w.Out + float64(summary+rework)*w.Write
				ctx = after + rework
				n++
			}
			if ctx+d > threshold {
				over++
			}
			cost += float64(ctx)*w.Read + float64(d)*w.Write + float64(s[i].Out)*w.Out
			ctx += d
		}
	}
	return cost, n, over
}

// madeUp is k conversations of several models, some compacted, some with a
// call past any threshold.
func madeUp(seed uint64, k int) []Call {
	r := rand.New(rand.NewPCG(seed, 1))
	models := []Name{NameOf("claude-opus-5-5"), NameOf("claude-haiku-5-5"), NameOf("copilot/claude-opus-5-5")}
	t0 := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC).UnixNano()
	var out []Call
	for s := range k {
		p, m := 5000+r.IntN(40000), models[r.IntN(3)]
		for i := range 1 + r.IntN(400) {
			if r.IntN(20) == 0 {
				m = models[r.IntN(3)]
			}
			out = append(out, Call{At: t0 + int64(s)*int64(time.Hour) + int64(i)*int64(time.Minute), Stream: NameOf(fmt.Sprint("made/", s)), Model: m, Prompt: int32(p), Out: int32(r.IntN(3000))})
			switch d := r.IntN(40); {
			case d == 0 && p > 60000:
				p = 20000 + r.IntN(20000)
			case d == 1:
				p += 150000 + r.IntN(300000)
			case d == 2:
				p -= r.IntN(3000)
			default:
				p += r.IntN(6000)
			}
		}
	}
	return out
}

func TestReplayCostsAsEachCallWalked(t *testing.T) {
	prices := map[Name]Weights{
		NameOf("claude-opus-5-5"):         {Read: 0.1, Write: 1.25, Write1h: 2, Out: 5},
		NameOf("claude-haiku-5-5"):        {Read: 0.1, Write: 2, Write1h: 2, Out: 5},
		NameOf("copilot/claude-opus-5-5"): {Read: 0.05, Write: 1.25, Write1h: 1.25, Out: 7},
	}
	held, cut, over := 0, 0, 0
	for seed := range uint64(20) {
		ss := streams(Calls{madeUp(seed, 12)})
		r := newReplay(ss, prices)
		for th := 40000; th <= 1000000; th += 30000 {
			c, n, o := r.at(th, 30000, 12000, 9000)
			wc, wn, wo := costPlainly(ss, th, 30000, 12000, 9000, prices)
			if n != wn || o != wo || math.Abs(c-wc) > wc*1e-12 {
				t.Fatalf("seed %d at %d: %v, %d compactions, %d over; each call walked, %v, %d, %d", seed, th, c, n, o, wc, wn, wo)
			}
			cut, over = cut+n, over+o
			for _, s := range r.streams {
				if s.peak <= th {
					held++
				}
			}
		}
	}
	if held == 0 || cut == 0 || over == 0 {
		t.Fatalf("%d streams under a threshold, %d compactions, %d calls over: want some of each", held, cut, over)
	}
}

// A range's calls stay held while the Context tab may ask again, so what
// one takes is bounded, and so is what the collector follows in it.
func TestCallIsSmallAndPlain(t *testing.T) {
	if n := unsafe.Sizeof(Call{}); n > 40 {
		t.Errorf("a call takes %d bytes, more than 40", n)
	}
	ty := reflect.TypeFor[Call]()
	for i := range ty.NumField() {
		switch f := ty.Field(i); f.Type.Kind() {
		case reflect.Int64, reflect.Int32, reflect.Uint32, reflect.Bool:
		default:
			t.Errorf("%s is a %s: a call holds no pointer", f.Name, f.Type)
		}
	}
}

// Conversations in order in the caller's runs are read where they are;
// one in several runs, or out of order, is put together without a write to
// the caller's.
func TestStreamsLeaveTheCallersCalls(t *testing.T) {
	cs := madeUp(3, 6)
	was := slices.Clone(cs)
	ss := streams(Calls{cs})
	if len(ss) != 6 {
		t.Fatalf("%d conversations, want 6", len(ss))
	}
	at := 0
	for i, s := range ss {
		if &s[0] != &cs[at] {
			t.Errorf("conversation %d was copied", i)
		}
		at += len(s)
	}
	// the same calls in two halves, the later first
	h := len(cs) / 2
	split := streams(Calls{cs[h:], cs[:h]})
	if !reflect.DeepEqual(split, ss) {
		t.Error("two halves given out of order make other conversations")
	}
	back := slices.Clone(cs)
	slices.Reverse(back)
	turned := slices.Clone(back)
	if !reflect.DeepEqual(streams(Calls{back}), ss) {
		t.Error("calls given newest first make other conversations")
	}
	if !slices.Equal(cs, was) || !slices.Equal(back, turned) {
		t.Error("the caller's calls were written to")
	}
}

func TestCallsOf(t *testing.T) {
	mk := func(sub ...bool) (r []Call) {
		for i, s := range sub {
			r = append(r, Call{Prompt: int32(i + 1), Sub: s})
		}
		return r
	}
	a, b, c := mk(true, false, false, true), mk(false, false), mk(true, true)
	cs := Calls{a, b, nil, c}
	if cs.Len() != 8 {
		t.Fatalf("%d calls, want 8", cs.Len())
	}
	sub := cs.Of(func(c *Call) bool { return c.Sub })
	if want := (Calls{a[:1], a[3:], c}); !reflect.DeepEqual(sub, want) {
		t.Errorf("subagents' calls %v, want %v", sub, want)
	}
	if &sub[2][0] != &c[0] {
		t.Error("a run kept whole was copied")
	}
	if n := cs.Of(func(c *Call) bool { return !c.Sub }).Len(); n != 4 {
		t.Errorf("%d calls of the main conversation, want 4", n)
	}
	// a run given is never appended into what it was cut from
	if one := append(sub[0], Call{Prompt: 99}); a[1].Prompt == 99 || len(one) != 2 {
		t.Error("appending to a run wrote over the next call")
	}
}

func TestMedianIsTheSortedMiddle(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	for n := range 300 {
		xs := make([]int, n)
		for i := range xs {
			xs[i] = r.IntN(1 + n/3)
		}
		want := 0
		if n > 0 {
			s := slices.Clone(xs)
			slices.Sort(s)
			want = s[n/2]
		}
		if got := median(slices.Clone(xs)); got != want {
			t.Fatalf("median of %v is %d, want %d", xs, got, want)
		}
	}
}

func TestFromCallReadsWhatTheFileSays(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 123, time.FixedZone("", 8*3600))
	c := sessions.Call{Agent: "claude", File: "/p/x/subagents/agent-1.jsonl", Time: at, Requested: "Claude-Opus-5-5[1M]", Model: "other",
		Tokens: sessions.Tokens{Input: 5, CacheRead: 100, CacheWrite: 20, CacheWrite1h: 7, Output: 9}, Compact: 61400}
	got, ok := FromCall(&c)
	want := Call{At: at.UnixNano(), Stream: NameOf("/p/x/subagents/agent-1.jsonl"), Model: NameOf("claude-opus-5-5"),
		Prompt: 125, Out: 9, Wrote: 20, Wrote1: 7, Compact: 61400, Sub: true, Long: true}
	if !ok || got != want {
		t.Errorf("read %+v %v, want %+v", got, ok, want)
	}
	c = sessions.Call{Agent: "codex", Session: "s1", Model: "gpt-6", Tokens: sessions.Tokens{Input: math.MaxInt64 / 2}}
	if got, ok = FromCall(&c); !ok || got.Stream.String() != "codex/s1" || got.Model.String() != "gpt-6" || got.Prompt != math.MaxInt32 || got.At != math.MinInt64 || got.Sub || got.Long {
		t.Errorf("read %+v %v of a call with no file, no time and a prompt no model takes", got, ok)
	}
	if d := (&want).after(&got); d <= time.Hour {
		t.Errorf("a call is %v after one whose time isn't known, want longer than any cache is kept", d)
	}
	for _, c := range []sessions.Call{{Tokens: sessions.Tokens{Input: 5}, Error: "overloaded"}, {Tokens: sessions.Tokens{Output: 5}}} {
		if _, ok := FromCall(&c); ok {
			t.Errorf("%+v is counted", c)
		}
	}
	if !strings.HasPrefix(want.Stream.String(), "/p/x/") || NameOf("") != 0 || Name(0).String() != "" {
		t.Error("a name isn't read back")
	}
}
