package gateway

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// boundFresh is resetAffinityMapsForTest with the trims' marks and the
// turns under way gone too.
func boundFresh(t *testing.T) {
	t.Helper()
	resetAffinityMapsForTest(t)
	clearBounds := func() {
		sticks.Lock()
		sticks.bound, sticks.forksBound = mapBound{}, mapBound{}
		sticks.Unlock()
		refusedSeals.Lock()
		refusedSeals.bound = mapBound{}
		refusedSeals.Unlock()
		overflowLearned.Lock()
		overflowLearned.bound = mapBound{}
		overflowLearned.Unlock()
		turnRules.Lock()
		turnRules.compacted = map[string]compaction{}
		turnRules.bound, turnRules.compactedBound = mapBound{}, mapBound{}
		turnRules.Unlock()
		forgetRulesRead()
		turnsHeld.Lock()
		turnsHeld.m, turnsHeld.mark = map[string]askingTurn{}, 0
		turnsHeld.Unlock()
	}
	clearBounds()
	t.Cleanup(clearBounds)
}

// turnOver has key's turn be one nothing was asked of for heldFor.
func turnOver(key string) {
	turnsHeld.Lock()
	defer turnsHeld.Unlock()
	delete(turnsHeld.m, key)
}

var boundSeal = sha256.Sum256([]byte("enc-foreign"))

// boundMap is one of the maps trimMap bounds, for a test of all of them:
// put remembers a conversation by its number, last used at t, without a
// trim; add does it by the map's own way in, now; key is what holds that
// conversation's turn; has and size read it.
type boundMap struct {
	name  string
	put   func(i int, t time.Time)
	add   func(i int)
	key   func(i int) string
	has   func(i int) bool
	size  func() int
	bound func() *mapBound
}

func boundMaps() []boundMap {
	stickAt := func(i int) string { return fmt.Sprintf("cc/m|ses-%06d", i) }
	ruleAt := func(i int) string { return fmt.Sprintf("group:g|ses-%06d|open", i) }
	c := candidate{p: provider.Provider{ID: "a", Key: "k"}, model: "m", rest: "a"}
	locked := func(l interface{ Lock() }, unlock func(), f func()) {
		l.Lock()
		defer unlock()
		f()
	}
	inSticks := func(f func()) { locked(&sticks, sticks.Unlock, f) }
	inRules := func(f func()) { locked(&turnRules, turnRules.Unlock, f) }
	inSeals := func(f func()) { locked(&refusedSeals, refusedSeals.Unlock, f) }
	inOverflow := func(f func()) { locked(&overflowLearned, overflowLearned.Unlock, f) }
	forkAt := func(i int) string { return fmt.Sprintf("cc/m|magpie-history-%06d", i) }
	return []boundMap{
		{
			name: "sticks", key: stickAt,
			put: func(i int, at time.Time) {
				inSticks(func() { sticks.m[stickAt(i)] = stick{rest: "a", who: c.who(), model: "m", turn: 1, at: at} })
			},
			add:   func(i int) { answered(stickAt(i), &c, 1, Usage{Input: 1024}) },
			has:   func(i int) (ok bool) { inSticks(func() { _, ok = sticks.m[stickAt(i)] }); return },
			size:  func() (n int) { inSticks(func() { n = len(sticks.m) }); return },
			bound: func() *mapBound { return &sticks.bound },
		},
		{
			name: "forks", key: stickAt,
			put: func(i int, at time.Time) {
				inSticks(func() {
					sticks.m[stickAt(i)] = stick{rest: "a", who: c.who(), model: "m", turn: 1, at: at}
					sticks.forks[forkAt(i)] = stickAt(i)
				})
			},
			add: func(i int) {
				inSticks(func() {
					sticks.m[stickAt(i)] = stick{rest: "a", who: c.who(), model: "m", turn: 1, at: time.Now()}
				})
				in := http.Header{}
				in.Set("X-Magpie-Session", fmt.Sprintf("ses-%06d", i))
				strictStick("cc/m", in, stickAt(i), fmt.Appendf(nil, `{"messages":[{"role":"user","content":"open %d"},{"role":"assistant","content":"reply"},{"role":"user","content":"next"}]}`, i))
			},
			// strictStick names the history by its own hash
			has: func(i int) (ok bool) {
				inSticks(func() {
					for _, k := range sticks.forks {
						ok = ok || k == stickAt(i)
					}
				})
				return
			},
			size:  func() (n int) { inSticks(func() { n = len(sticks.forks) }); return },
			bound: func() *mapBound { return &sticks.forksBound },
		},
		{
			name: "refusedSeals", key: stickAt,
			put: func(i int, at time.Time) {
				inSeals(func() {
					refusedSeals.m[stickAt(i)+"|acct"] = sealsRefused{at: at, conv: stickAt(i), seals: map[[sha256.Size]byte]bool{boundSeal: true}}
				})
			},
			add:   func(i int) { noteRefused(stickAt(i), "acct", [][sha256.Size]byte{boundSeal}) },
			has:   func(i int) (ok bool) { inSeals(func() { _, ok = refusedSeals.m[stickAt(i)+"|acct"] }); return },
			size:  func() (n int) { inSeals(func() { n = len(refusedSeals.m) }); return },
			bound: func() *mapBound { return &refusedSeals.bound },
		},
		{
			name: "overflowLearned", key: stickAt,
			put: func(i int, at time.Time) {
				inOverflow(func() { overflowLearned.m[stickAt(i)] = map[string]refusedLong{"a\x00m": {at: at, bytes: 1000}} })
			},
			add:   func(i int) { noteOverflow(stickAt(i), &c, 1000) },
			has:   func(i int) (ok bool) { inOverflow(func() { _, ok = overflowLearned.m[stickAt(i)] }); return },
			size:  func() (n int) { inOverflow(func() { n = len(overflowLearned.m) }); return },
			bound: func() *mapBound { return &overflowLearned.bound },
		},
		{
			name: "turnRules", key: ruleAt,
			put: func(i int, at time.Time) {
				inRules(func() { turnRules.m[ruleAt(i)] = turnRule{turn: 1, at: at} })
			},
			add: func(i int) {
				ruleFor(ruleAt(i), provider.Group{ID: "g", Name: "G", Rules: []provider.Rule{{Tokens: 1, Use: "a/big"}}},
					[]provider.Member{{ID: "a/big", Provider: provider.Provider{ID: "a"}, Model: "big"}},
					&Request{Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hello world"}}}}}, "", nil, "")
			},
			has:   func(i int) (ok bool) { inRules(func() { _, ok = turnRules.m[ruleAt(i)] }); return },
			size:  func() (n int) { inRules(func() { n = len(turnRules.m) }); return },
			bound: func() *mapBound { return &turnRules.bound },
		},
		{
			name: "compacted", key: ruleAt,
			put: func(i int, at time.Time) {
				inRules(func() { turnRules.compacted[ruleConv(ruleAt(i))] = compaction{from: ruleAt(i), at: at} })
			},
			add: func(i int) {
				// an agent asking for a compaction in a turn decided before
				inRules(func() {
					carryCompacted(ruleAt(i), &Request{sessioned: true, Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text,
						Text: "Your task is to create a detailed summary of the conversation so far, paying close attention to the user's explicit requests"}}}}},
						turnRule{turn: 1}, true, 1, false, time.Now())
				})
			},
			has:   func(i int) (ok bool) { inRules(func() { _, ok = turnRules.compacted[ruleConv(ruleAt(i))] }); return },
			size:  func() (n int) { inRules(func() { n = len(turnRules.compacted) }); return },
			bound: func() *mapBound { return &turnRules.compactedBound },
		},
	}
}

// A conversation with a turn under way is never let go, though all the
// others were used after it: not while a request of it is answered, nor
// between two of its tool rounds. One whose turn is over is. So it is with
// conversations nobody asked anything of for longer than stickKeep.
func TestTrimLeavesTurnsUnderWay(t *testing.T) {
	for _, m := range boundMaps() {
		t.Run(m.name, func(t *testing.T) { leavesTurnsUnderWay(t, m, 20*time.Minute) })
		t.Run(m.name+" past stickKeep", func(t *testing.T) { leavesTurnsUnderWay(t, m, stickKeep+time.Hour) })
	}
}

func leavesTurnsUnderWay(t *testing.T, m boundMap, ago time.Duration) {
	boundFresh(t)
	base := time.Now().Add(-20 * time.Minute)
	const asking, tools, over, idle = 0, 1, 2, 3
	for i := range sticksMost {
		at := base.Add(time.Duration(i) * time.Millisecond)
		if i <= idle {
			at = at.Add(20*time.Minute - ago)
		}
		m.put(i, at)
	}
	var a, b, c turnHold
	a.hold(m.key(asking))
	b.hold(m.key(tools))
	b.letGo() // its reply asked for tools
	c.hold(m.key(over))
	c.ended = true
	c.letGo()
	m.add(sticksMost)
	if n := m.size(); n != sticksKept {
		t.Fatalf("%d kept past %d, want %d", n, sticksMost, sticksKept)
	}
	if !m.has(asking) || !m.has(tools) {
		t.Fatalf("let a turn under way go: being answered kept %v, running its tools kept %v", m.has(asking), m.has(tools))
	}
	if m.has(over) || m.has(idle) {
		t.Fatalf("kept the oldest: turn over %v, idle %v", m.has(over), m.has(idle))
	}
	if !m.has(sticksMost) {
		t.Fatal("let the newest go")
	}
	// over, both are the oldest there are
	a.ended = true
	a.letGo()
	turnOver(m.key(tools))
	for i := range sticksMost {
		m.add(sticksMost + 1 + i)
	}
	if m.has(asking) || m.has(tools) {
		t.Fatalf("kept after their turns: %v, %v", m.has(asking), m.has(tools))
	}
	if n := m.size(); n > sticksMost {
		t.Fatalf("%d kept, past %d", n, sticksMost)
	}
}

// What a request costs the trims is the same however many conversations
// go through: about two entries looked at for each, never the whole map
// again on every request, as it was past 4,096 (#10395). So it is with
// more turns under way than the maps keep, which no trim may let go.
func TestTrimCostStaysFlat(t *testing.T) {
	for _, m := range boundMaps() {
		t.Run(m.name, func(t *testing.T) {
			for _, n := range []int{2 * sticksMost, 6 * sticksMost} {
				boundFresh(t)
				for i := range n {
					m.add(i)
				}
				if per := float64(m.bound().looked) / float64(n); per > 2.5 || m.bound().looked == 0 {
					t.Errorf("%d conversations: %.2f entries looked at for each, want up to 2.5", n, per)
				}
				if s := m.size(); s > sticksMost {
					t.Errorf("%d conversations: %d kept, past %d", n, s, sticksMost)
				}
			}
			boundFresh(t)
			const n = 4 * sticksMost
			under := make([]turnHold, n)
			for i := range n {
				under[i].hold(m.key(i))
				m.add(i)
			}
			if s := m.size(); s != n {
				t.Errorf("%d turns under way: %d kept", n, s)
			}
			if per := float64(m.bound().looked) / n; per > 2.5 {
				t.Errorf("%d turns under way: %.2f entries looked at for each, want up to 2.5", n, per)
			}
			// they end, and the maps come back under their bound
			for i := range under {
				under[i].ended = true
				under[i].letGo()
			}
			for i := range 2*n + 1 {
				if m.size() <= sticksMost {
					break
				}
				m.add(n + i)
			}
			if s := m.size(); s > sticksMost {
				t.Errorf("%d kept after the turns ended, past %d", s, sticksMost)
			}
			turnsHeld.Lock()
			left := len(turnsHeld.m)
			turnsHeld.Unlock()
			if left != 0 {
				t.Errorf("%d turns still held", left)
			}
		})
	}
}

// What a conversation was refused is let go by when it was last gone by,
// not by when it was refused: a long one reads it again on every request,
// and would be refused again, over and over, were it gone.
func TestTrimGoesByLastUse(t *testing.T) {
	maps := boundMaps()
	seals, overflow := maps[2], maps[3]
	for _, x := range []struct {
		m   boundMap
		how string
		use func()
	}{
		{seals, "withoutRefused", func() { withoutRefused(seals.key(0), "acct", []byte(`{}`)) }},
		{seals, "withoutRefusedCarry", func() {
			ctx := context.WithValue(t.Context(), sealScopeKey{}, sealScope{id: "a", key: seals.key(0), who: "acct"})
			withoutRefusedCarry(ctx, provider.Provider{ID: "a"}, &Request{})
		}},
		{overflow, "behindOverflow", func() {
			cs := []candidate{{p: provider.Provider{ID: "a"}, model: "m"}, {p: provider.Provider{ID: "b"}, model: "m"}}
			behindOverflow(overflow.key(0), cs, planned{order: []Weighed{{ID: "a"}, {ID: "b"}}}, 10)
		}},
	} {
		t.Run(x.how, func(t *testing.T) {
			boundFresh(t)
			base := time.Now().Add(-20 * time.Minute)
			for i := range sticksMost {
				x.m.put(i, base.Add(time.Duration(i)*time.Millisecond))
			}
			x.use()
			x.m.add(sticksMost)
			if !x.m.has(0) || x.m.has(1) {
				t.Fatalf("kept the one just used %v, the one after it %v", x.m.has(0), x.m.has(1))
			}
		})
	}
}

// The account's turn at Skydive isn't a conversation, and is one an
// account: no number of conversations after it takes it out of the round.
func TestTrimLeavesSkydiveTurns(t *testing.T) {
	boundFresh(t)
	a := candidate{p: provider.Provider{ID: "a", Key: "k1"}, model: "m", rest: "a"}
	sticks.Lock()
	skydiveTook(a)
	sticks.Unlock()
	m := boundMaps()[0]
	for i := range sticksMost + 1 {
		m.add(i)
	}
	sticks.Lock()
	_, ok := sticks.m[skydiveTurnKey(&a)]
	sticks.Unlock()
	if !ok || m.has(0) {
		t.Fatalf("Skydive's turn kept %v, the oldest conversation %v", ok, m.has(0))
	}
}

// A file another magpie wrote is read into a full map without going past
// its bound, and what the request asked for is given though it is the
// oldest of them all.
func TestFileReadIntoAFullMap(t *testing.T) {
	month := time.Now().Add(-20 * 24 * time.Hour)
	write := func(t *testing.T, path string, v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(path), 0o700)
		}
		if err == nil {
			err = os.WriteFile(path, b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	maps := boundMaps()
	t.Run("affinity.json", func(t *testing.T) {
		boundFresh(t)
		saved := map[string]savedStick{"cc/m|asked": {Who: "a#k", Rest: "a", Model: "asked", At: month}}
		for i := range sticksKept - 1 {
			saved[fmt.Sprintf("cc/m|file-%06d", i)] = savedStick{Who: "a#k", Rest: "a", Model: "m", At: month.Add(time.Hour)}
		}
		write(t, sticksPath(), saved)
		for i := range sticksMost {
			maps[0].put(i, time.Now())
		}
		sticks.Lock()
		st, ok := stickOf("cc/m|asked")
		sticks.Unlock()
		if !ok || st.model != "asked" {
			t.Fatalf("the file's own not given: %v %+v", ok, st)
		}
		if n := maps[0].size(); n != sticksKept {
			t.Fatalf("%d kept once the file was read, want %d", n, sticksKept)
		}
	})
	t.Run("turn-rules.json", func(t *testing.T) {
		boundFresh(t)
		saved := map[string]savedRule{"group:g|asked|open": {Turn: 7, At: month}}
		for i := range rulesKept - 1 {
			saved[fmt.Sprintf("group:g|file-%06d|open", i)] = savedRule{Turn: 1, At: month.Add(time.Hour)}
		}
		write(t, rulesPath(), saved)
		for i := range sticksMost {
			maps[4].put(i, time.Now())
		}
		turnRules.Lock()
		tr, ok := ruleOf("group:g|asked|open")
		turnRules.Unlock()
		if !ok || tr.turn != 7 {
			t.Fatalf("the file's own not given: %v %+v", ok, tr)
		}
		if n := maps[4].size(); n != sticksKept {
			t.Fatalf("%d kept once the file was read, want %d", n, sticksKept)
		}
	})
}

// A decision carried on past a compaction, or to a conversation the agent
// rewrote, is one more in the map as any other is.
func TestCarriedDecisionsAreBounded(t *testing.T) {
	rules := boundMaps()[4]
	const from, to = "group:g|ses|open", "group:g|ses|after"
	req := &Request{sessioned: true, Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text,
		Text: "This session is being continued from a previous conversation that ran out of context."}}}}}
	for how, carry := range map[string]func(now time.Time) (turnRule, bool){
		"compacted": func(now time.Time) (turnRule, bool) {
			turnRules.Lock()
			defer turnRules.Unlock()
			turnRules.compacted[ruleConv(from)] = compaction{from: from, at: now}
			return carryCompacted(to, req, turnRule{}, false, 1, true, now)
		},
		"rewritten": func(now time.Time) (turnRule, bool) {
			return carryRewritten(to, req, false, 1, "fix it", 1, now)
		},
	} {
		t.Run(how, func(t *testing.T) {
			boundFresh(t)
			now := time.Now()
			for i := range sticksMost - 1 {
				rules.put(i, now.Add(-time.Minute))
			}
			turnRules.Lock()
			turnRules.m[from] = turnRule{turn: 3, said: "fix it", nth: 1, use: "b/big", n: 2, at: now}
			turnRules.Unlock()
			tr, ok := carry(now)
			if !ok || tr.use != "b/big" {
				t.Fatalf("not carried: %v %+v", ok, tr)
			}
			turnRules.Lock()
			_, kept := turnRules.m[to]
			turnRules.Unlock()
			if n := rules.size(); n != sticksKept || !kept {
				t.Fatalf("%d decisions kept, want %d; the carried one kept %v", n, sticksKept, kept)
			}
		})
	}
}

// A request holds its turn whatever else of the conversation ends, and no
// longer than heldFor after the last reply.
func TestTurnsHeld(t *testing.T) {
	boundFresh(t)
	ask := func(end bool, keys ...string) {
		h := turnHold{ended: end}
		for _, k := range keys {
			h.hold(k)
		}
		h.letGo()
	}
	ask(true, "s")
	if turnHeld("s") {
		t.Fatal("a turn that ended is under way")
	}
	ask(false, "s")
	ask(true, "s") // Claude Code's title for the session, beside the turn
	if !turnHeld("s") {
		t.Fatal("a side request's end ended the turn")
	}
	var main turnHold
	main.hold("in flight")
	main.hold("in flight") // the same key twice is one request
	ask(true, "in flight")
	if !turnHeld("in flight") {
		t.Fatal("a side request's end ended the request being answered")
	}
	main.ended = true
	main.letGo()
	main.letGo()
	if turnHeld("in flight") {
		t.Fatal("still held once its only request ended the turn")
	}
	sub := turnHold{ended: true, lead: "lead"}
	sub.hold("lead|agent:1")
	sub.hold("lead")
	sub.letGo()
	if turnHeld("lead|agent:1") || !turnHeld("lead") {
		t.Fatalf("a subagent's end: itself held %v, its lead, which goes on, %v", turnHeld("lead|agent:1"), turnHeld("lead"))
	}
	turnsHeld.Lock()
	turnsHeld.m["old"] = askingTurn{until: time.Now().Add(-time.Second)}
	left := time.Until(turnsHeld.m["s"].until)
	turnsHeld.Unlock()
	if turnHeld("old") || turnHeld("") {
		t.Fatal("held past its time")
	}
	if left <= heldFor-time.Minute || left > heldFor {
		t.Fatalf("held for %v more, want %v", left, heldFor)
	}
	// those over go without a look at all of them on every request
	turnsHeld.Lock()
	turnsHeld.m = map[string]askingTurn{}
	for i := range sticksMost {
		turnsHeld.m[fmt.Sprint(i)] = askingTurn{until: time.Now().Add(-time.Second)}
	}
	turnsHeld.Unlock()
	ask(false, "one more")
	turnsHeld.Lock()
	n := len(turnsHeld.m)
	turnsHeld.Unlock()
	if n != 1 {
		t.Fatalf("%d turns held once they were over, want 1", n)
	}
}

func TestTurnEnded(t *testing.T) {
	for stop, want := range map[string]bool{
		"end_turn": true, "stop_sequence": true, "stop": true,
		"tool_use": false, "tool_calls": false, "pause_turn": false, "max_tokens": false, "length": false,
		"completed": false, "STOP": false, "": false,
	} {
		if turnEnded(stop) != want {
			t.Errorf("%q: ended %v, want %v", stop, !want, want)
		}
	}
}

// toolUp is a Chat vendor that answers as the key it is asked with, with
// the reason to stop it is given, and does during before it answers.
type toolUp struct {
	fail   map[string]int
	stop   string
	during func()
}

func (u *toolUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	w.Header().Set("Content-Type", "application/json")
	if c := u.fail[key]; c != 0 {
		w.WriteHeader(c)
		io.WriteString(w, `{"error":{"message":"slow down"}}`)
		return
	}
	if u.during != nil {
		u.during()
	}
	calls := ""
	if u.stop == "tool_calls" {
		calls = `,"tool_calls":[{"id":"c","type":"function","function":{"name":"ls","arguments":"{}"}}]`
	}
	io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"from `+key+`"`+calls+`},"finish_reason":"`+u.stop+`"}],`+
		`"usage":{"prompt_tokens":3000,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2500}}}`)
}

// flood has more conversations than the maps keep go through them.
func flood() {
	for _, m := range boundMaps() {
		for i := range sticksMost + 1 {
			m.add(i)
		}
	}
}

// Through the gateway: a conversation stays on the account that answered
// it while its turn's tools run, though more conversations than are kept
// were answered meanwhile; one whose turn ended is let go, as the oldest.
func TestTurnKeepsItsAccountPastATrim(t *testing.T) {
	boundFresh(t)
	v := &toolUp{fail: map[string]int{"ka": 429}, stop: "tool_calls"}
	serveOn(t, "a", "ka", []string{"m"}, v, "kb")
	s := New()
	ask := func(session, stop string, rounds int) (string, *Affinity) {
		t.Helper()
		v.stop = stop
		body := strings.Replace(chat("list the files", nil, rounds, ""), "group/r", "a/m", 1)
		out, r := postOK(t, s, session, body)
		return out, r.Affinity
	}
	for session, stop := range map[string]string{"goes on": "tool_calls", "ended": "stop"} {
		if out, _ := ask(session, stop, 0); !strings.Contains(out, "from kb") {
			t.Fatalf("%s: first answer %s", session, out)
		}
	}
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
	v.fail = nil
	flood()
	if out, a := ask("goes on", "tool_calls", 1); !strings.Contains(out, "from kb") || a == nil || !a.Kept {
		t.Fatalf("the turn's next round left the account that has its cache: %s %+v", out, a)
	}
	if out, a := ask("ended", "stop", 1); !strings.Contains(out, "from ka") || a != nil && a.Kept {
		t.Fatalf("the oldest, its turn over, was kept: %s %+v", out, a)
	}
}

// Through the gateway: what a group's rules decided for a turn holds to
// its end, though more conversations than are kept were decided while it
// was answered or ran its tools.
func TestTurnKeepsItsRulePastATrim(t *testing.T) {
	boundFresh(t)
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	v := &toolUp{stop: "tool_calls"}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	p, err := provider.Find("b")
	if err != nil {
		t.Fatal(err)
	}
	p.Chat = up.URL + "/v1"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	// what was decided is read once the turn is held (ruleIn reads the
	// clock first), so no other request's trim comes between; flood's own
	// turns, decided after the request's, hold nothing
	var asked atomic.Bool
	var seen bool
	wasClock := ruleClock
	ruleClock = func() time.Time {
		if pc, _, _, ok := runtime.Caller(1); ok && strings.HasSuffix(runtime.FuncForPC(pc).Name(), ".ruleIn") && asked.CompareAndSwap(true, false) {
			turnsHeld.Lock()
			defer turnsHeld.Unlock()
			if !slices.ContainsFunc(slices.Collect(maps.Values(turnsHeld.m)), func(h askingTurn) bool { return h.asking > 0 }) {
				t.Error("the rules were read before the turn was held")
			}
		}
		return time.Now()
	}
	t.Cleanup(func() { ruleClock = wasClock })
	v.during = func() {
		if !seen {
			seen = true
			flood()
		}
	}
	for i, held := range []bool{false, true, true} {
		asked.Store(true)
		out, r := postOK(t, s, "sess", chat(long(25000), nil, i, ""))
		if asked.Load() {
			t.Fatalf("round %d: never saw the rules read", i)
		}
		if !strings.Contains(out, "from kb") || r.Rule == nil || r.Rule.N != 1 || r.Rule.Held != held {
			t.Fatalf("round %d: %s %+v, want rule 1, held %v", i, out, r.Rule, held)
		}
		if i == 1 {
			flood() // while its tools run
		}
	}
	if !seen {
		t.Fatal("never flooded in flight")
	}
}

// So does the effort a decision model picked for a model's turn: its tool
// rounds don't ask again.
func TestTurnKeepsItsEffortPastATrim(t *testing.T) {
	boundFresh(t)
	s, _, _, j := jevved(t, "")
	v := &toolUp{stop: "tool_calls"}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	p.Chat = up.URL + "/v1"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEffortBy("a/small", "ts/jev-latest"); err != nil {
		t.Fatal(err)
	}
	j.score = 2.4 // high
	for i := range 2 {
		_, r := postOK(t, s, "sess", plainChat("a/small", "redesign the scheduler", nil, i, `,"reasoning_effort":"low"`))
		if r.Rule == nil || r.Rule.Pick != "high" || j.n() != 1 {
			t.Fatalf("round %d: %+v, asked %d times, want once", i, r.Rule, j.n())
		}
		flood()
	}
}

// A subagent's request holds its session's conversation, which waits for
// it, and a compaction in a turn doesn't end it.
func TestTurnHeldThroughSubagentsAndCompactions(t *testing.T) {
	boundFresh(t)
	v := &toolUp{stop: "stop"}
	serveOn(t, "a", "ka", []string{"m"}, v)
	s := New()
	held := func() []string {
		turnsHeld.Lock()
		defer turnsHeld.Unlock()
		var ks []string
		for k, h := range turnsHeld.m {
			ks = append(ks, fmt.Sprintf("%s %d", k, h.asking))
		}
		slices.Sort(ks)
		return ks
	}
	var during []string
	v.during = func() { during = held() }
	post := func(session, sub, body string) {
		t.Helper()
		during = nil
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("x-claude-code-session-id", session)
		if sub != "" {
			req.Header.Set("x-claude-code-agent-id", sub)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	plain := `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`
	post("s1", "", plain)
	if len(during) != 1 || !strings.HasSuffix(during[0], " 1") || len(held()) != 0 {
		t.Fatalf("one request: held %q while answered, %q after", during, held())
	}
	lead := strings.TrimSuffix(during[0], " 1")
	post("s1", "sub", plain)
	if want := []string{lead + " 1", lead + "|agent:sub 1"}; !slices.Equal(during, want) {
		t.Fatalf("a subagent's: held %q, want %q", during, want)
	}
	if got := held(); !slices.Equal(got, []string{lead + " 0"}) {
		t.Fatalf("after it: held %q, want its lead", got)
	}
	turnOver(lead)
	post("s1", "", `{"model":"a/m","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"ok"},`+
		`{"role":"user","content":"Your task is to create a detailed summary of the conversation so far, paying close attention to the user's explicit requests."}]}`)
	if !turnHeld(lead) {
		t.Fatal("a compaction ended the turn it was made in")
	}
}

// Each of the maps is written in one place, which bounds it: a write past
// it is how carryCompacted, the files read and Skydive's turns grew them
// without end (ggbdpq, #10395).
func TestConversationMapsHaveOneWriter(t *testing.T) {
	writers := map[string][]string{
		"sticks.m":            {"keepStick", "stickOf"}, // a file's, trimmed once all of them are in
		"sticks.forks":        {"keepFork"},
		"refusedSeals.m":      {"keepRefused"},
		"overflowLearned.m":   {"keepOverflow"},
		"turnRules.m":         {"keepRule", "ruleOf"}, // a file's, as stickOf's
		"turnRules.compacted": {"keepCompaction"},
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := map[string][]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for _, l := range as.Lhs {
					if ix, ok := l.(*ast.IndexExpr); ok {
						l = ix.X
					}
					sel, ok := l.(*ast.SelectorExpr)
					if !ok {
						continue
					}
					if x, ok := sel.X.(*ast.Ident); ok {
						if name := x.Name + "." + sel.Sel.Name; writers[name] != nil {
							found[name] = append(found[name], fn.Name.Name)
						}
					}
				}
				return true
			})
		}
	}
	for name, want := range writers {
		got := found[name]
		slices.SortFunc(got, func(a, b string) int { return cmp.Compare(a, b) })
		if !slices.Equal(got, want) {
			t.Errorf("%s is written in %q, want %q alone: put an entry in it with %s", name, got, want, want[0])
		}
	}
}
