package gateway

import (
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// probeEnv is a Dynamic group whose two frontier models are as good and as
// dear. The first is known to answer a little faster than a speed not known
// is weighed at; the second was never asked.
type probeEnv struct {
	*dynamicTestEnv
	verdict dynamicVerdict
}

func setupProbeEnv(t *testing.T) *probeEnv {
	env := &probeEnv{
		dynamicTestEnv: setupDynamicTestEnv(t, provider.Group{}),
		verdict:        dynamicVerdict{Difficulty: 2.7, Task: dynTaskArchitecture, Via: classifySystemOne},
	}
	env.server.askDynamic = func(time.Duration, bool, access.Identity, string, dynamicPrevContext, string) (dynamicVerdict, error) {
		return env.verdict, nil
	}
	env.delay["front-xl"], env.delay["front-xl-b"] = 20*time.Millisecond, 20*time.Millisecond
	answersAt("pfront/front-xl", 1200, 60)
	return env
}

// answersAt leaves a model's speed as many answers would: one more hardly
// moves it.
func answersAt(id string, ttft, tps float64) {
	speeds.edit(func(recs map[string]speedRec) bool {
		recs[id] = speedRec{TTFT: ttft, TTFTW: 1e6, At: time.Now(), TPS: tps, TPSW: 1e6, TPSAt: time.Now()}
		return true
	})
}

// probeDue has the next turn that may time a model do it.
func probeDue() {
	dynProbes.Lock()
	dynProbes.n["dyn"] = routes.ProbeEvery - 1
	dynProbes.Unlock()
}

func (e *probeEnv) ask(t *testing.T, session string, stream bool, messages ...map[string]any) *DynamicDecision {
	t.Helper()
	w, rt := e.send(t, session, messages, "", nil, stream)
	if w.Code != http.StatusOK || rt.Dynamic == nil {
		t.Fatalf("%s: %d %s", session, w.Code, w.Body)
	}
	return rt.Dynamic
}

// A model never asked, as good as the one picked, gets one turn in
// routes.ProbeEvery, is timed by its answer, and from then on is picked by
// how fast it was: after a restart too.
func TestDynamicTimesAModelItNeverAsked(t *testing.T) {
	design := chatLine("user", "design the store")
	probe := func(t *testing.T, env *probeEnv) *DynamicDecision {
		t.Helper()
		for i := range routes.ProbeEvery {
			d := env.ask(t, "s"+string(rune('a'+i)), true, design)
			if want := i == routes.ProbeEvery-1; d.Probe != want {
				t.Fatalf("turn %d: %+v", i+1, d)
			} else if !want && d.PickedModel != "pfront/front-xl" {
				t.Fatalf("turn %d went to %s", i+1, d.PickedModel)
			} else if want && (d.PickedModel != "pfront2/front-xl-b" || env.hits[len(env.hits)-1] != "front-xl-b" || d.Top[0].Model != d.PickedModel) {
				t.Fatalf("the turn to time a model went as %+v", d)
			}
		}
		return nil
	}
	t.Run("fast, it is picked from then on", func(t *testing.T) {
		env := setupProbeEnv(t)
		probe(t, env)
		if d := env.ask(t, "after", true, design); d.PickedModel != "pfront2/front-xl-b" || d.Probe {
			t.Errorf("answered in 20 ms, and the next turn went as %+v", d)
		}
		flushSticks()
		forgetSpeeds() // a restart
		if d := env.ask(t, "later", true, design); d.PickedModel != "pfront2/front-xl-b" || d.Probe {
			t.Errorf("after a restart a turn went as %+v", d)
		}
	})
	t.Run("slow, it isn't until its speed is old", func(t *testing.T) {
		env := setupProbeEnv(t)
		probe(t, env)
		answersAt("pfront2/front-xl-b", 12000, 20)
		now := time.Now()
		dynamicClock = func() time.Time { return now.Add(2 * probeAgain) }
		for i := range 2 * routes.ProbeEvery {
			answersAt("pfront/front-xl", 1200, 60)
			if d := env.ask(t, "t"+string(rune('a'+i)), true, design); d.PickedModel != "pfront/front-xl" || d.Probe {
				t.Fatalf("answered in 12 s, and turn %d after went as %+v", i+1, d)
			}
		}
	})
	t.Run("the other answers when it can't", func(t *testing.T) {
		env := setupProbeEnv(t)
		env.status["front-xl-b"] = http.StatusInternalServerError
		probeDue()
		d := env.ask(t, "s", true, design)
		if n := len(env.hits); !d.Probe || env.hits[n-2] != "front-xl-b" || env.hits[n-1] != "front-xl" {
			t.Errorf("went as %+v, asked %v", d, env.hits)
		}
	})
}

// The cache a model made while it was being timed doesn't keep the
// conversation with it when it turns out slow.
func TestDynamicProbeDoesNotKeepASlowModel(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ttft, tps float64
		want      string
	}{
		{"slow", 12000, 20, "pfront/front-xl"},
		{"fast", 600, 90, "pfront2/front-xl-b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupProbeEnv(t)
			env.cached["front-xl-b"] = 35000
			probeDue()
			design := chatLine("user", "design the store")
			if d := env.ask(t, "s", true, design); !d.Probe {
				t.Fatalf("not timed: %+v", d)
			}
			answersAt("pfront2/front-xl-b", tc.ttft, tc.tps)
			d := env.ask(t, "s", true, design, chatLine("assistant", "ok"), chatLine("user", "and the index"))
			if d.PickedModel != tc.want || d.CacheTokens == 0 || d.CacheKept != (tc.want == "pfront2/front-xl-b") {
				t.Errorf("the turn after went as %+v", d)
			}
		})
	}
}

// A turn with more to lose than a little speed isn't used to time a model,
// and the next one that may be is.
func TestDynamicNeverTimesAModelThen(t *testing.T) {
	user, assistant := chatLine("user", "design the store"), chatLine("assistant", "ok")
	next := chatLine("user", "and the index")
	for _, tc := range []struct {
		name string
		turn func(t *testing.T, env *probeEnv) *DynamicDecision
	}{
		{"the answer isn't streamed", func(t *testing.T, env *probeEnv) *DynamicDecision {
			probeDue()
			return env.ask(t, "s", false, user)
		}},
		{"within a turn", func(t *testing.T, env *probeEnv) *DynamicDecision {
			env.ask(t, "s", true, user)
			probeDue()
			d := env.ask(t, "s", true, user,
				map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{{"id": "t1", "type": "function", "function": map[string]any{"name": "read", "arguments": "{}"}}}},
				map[string]any{"role": "tool", "tool_call_id": "t1", "content": "file"})
			if d.Phase != "within_turn" {
				t.Fatalf("went as %+v", d)
			}
			return d
		}},
		{"the last answer was wrong", func(t *testing.T, env *probeEnv) *DynamicDecision {
			// From a weaker model to a better one: no cache holds it there.
			first := chatLine("user", "tidy the store")
			env.verdict.Difficulty = 1.2
			if d := env.ask(t, "s", true, first); d.PickedModel != "pwork/work-mid" {
				t.Fatalf("began as %+v", d)
			}
			probeDue()
			env.verdict.Difficulty, env.verdict.Escalate = 2.7, 0.9
			d := env.ask(t, "s", true, first, assistant, next)
			env.verdict.Escalate = 0
			if !d.Escalated || d.CacheKept {
				t.Fatalf("went as %+v", d)
			}
			return d
		}},
		{"the conversation is cached", func(t *testing.T, env *probeEnv) *DynamicDecision {
			// Little is cached and the model has become slower, so one as
			// fast as can be would win.
			env.cached["front-xl"] = 5000
			env.ask(t, "s", true, user)
			probeDue()
			answersAt("pfront/front-xl", 3000, 40)
			d := env.ask(t, "s", true, user, assistant, next)
			if !d.CacheKept {
				t.Fatalf("went as %+v", d)
			}
			answersAt("pfront/front-xl", 1200, 60)
			return d
		}},
		{"a long conversation", func(t *testing.T, env *probeEnv) *DynamicDecision {
			probeDue()
			return env.ask(t, "s", true, chatLine("user", strings.Repeat("a long log line\n", probeBytes/16)), assistant, next)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupProbeEnv(t)
			if d := tc.turn(t, env); d.Probe || d.PickedModel != "pfront/front-xl" {
				t.Errorf("went as %+v", d)
			}
			if d := env.ask(t, "new", true, user); !d.Probe {
				t.Errorf("the turn after wasn't used either: %+v", d)
			}
		})
	}
}

func TestDynamicProbeTakesOnlyWhatMayWin(t *testing.T) {
	now := time.Now()
	const weight = 0.20
	base := func() ([]dynamicUnit, []DynamicCandidate) {
		us := []dynamicUnit{}
		for _, id := range []string{"a", "b", "c"} {
			us = append(us, dynamicUnit{
				key: id + "/m", awake: true, profile: dynamicProfile{Tier: provider.DynamicTierFrontier},
				head: candidate{p: provider.Provider{ID: id}, rest: id, model: "m"},
			})
		}
		return us, []DynamicCandidate{
			{Total: 0.80, Quality: 0.90, Health: 0.9}, {Total: 0.76, Quality: 0.85, Health: 0.9}, {Total: 0.60, Quality: 0.90, Health: 0.9},
		}
	}
	try := func(us []dynamicUnit, sc []DynamicCandidate) int {
		dynProbes.Lock()
		dynProbes.n["g"] = routes.ProbeEvery - 1
		dynProbes.Unlock()
		return dynamicProbe("g", us, []int{0, 1, 2}, sc, weight, provider.DynamicTierFrontier, now)
	}
	for _, tc := range []struct {
		name string
		with func(us []dynamicUnit, sc []DynamicCandidate)
		want int
	}{
		{"as good, its speed not known", func([]dynamicUnit, []DynamicCandidate) {}, 1},
		{"the likelier of two", func(_ []dynamicUnit, sc []DynamicCandidate) { sc[2].Total = 0.77 }, 2},
		{"resting", func(us []dynamicUnit, _ []DynamicCandidate) { us[1].awake = false }, 0},
		{"failing", func(_ []dynamicUnit, sc []DynamicCandidate) { sc[1].Health = 0.3 }, 0},
		{"less suited", func(_ []dynamicUnit, sc []DynamicCandidate) { sc[1].Quality = 0.75 }, 0},
		{"below the floor", func(us []dynamicUnit, _ []DynamicCandidate) { us[1].profile.Tier = provider.DynamicTierFast }, 0},
		{"its allowance all but used up", func(us []dynamicUnit, _ []DynamicCandidate) {
			us[1].hasAllow, us[1].usedPct = true, routes.UsedShare
		}, 0},
		{"no pick however fast", func(_ []dynamicUnit, sc []DynamicCandidate) { sc[1].Total = 0.71 }, 0},
		{"measured lately", func([]dynamicUnit, []DynamicCandidate) { answersAt("b/m", 3000, 30) }, 0},
		{"measured half a day ago", func(_ []dynamicUnit, sc []DynamicCandidate) {
			sc[1].Total = 0.79 // near enough that the little not known might win
			speeds.edit(func(recs map[string]speedRec) bool {
				at := now.Add(-12 * time.Hour)
				recs["b/m"] = speedRec{TTFT: 3000, TTFTW: 1, At: at, TPS: 30, TPSW: 1, TPSAt: at}
				return true
			})
		}, 0},
		{"tried lately", func(us []dynamicUnit, sc []DynamicCandidate) {
			if try(us, sc) != 1 {
				t.Error("not tried the first time")
			}
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			learnedEnv(t)
			us, sc := base()
			tc.with(us, sc)
			if got := try(us, sc); got != tc.want {
				t.Errorf("took %d, want %d", got, tc.want)
			}
		})
	}
}

// What was measured counts in full for an hour, then for less and less.
func TestDynamicSpeedFades(t *testing.T) {
	learnedEnv(t)
	c := &candidate{p: provider.Provider{ID: "p"}, rest: "p", model: "m"}
	if score, best, sure := speedGuess(c, time.Now()); score != speedUnknown || best != 1 || sure != 0 {
		t.Errorf("never asked: %.3f, at best %.3f, sure %.3f", score, best, sure)
	}
	answersAt("p/m", 15000, 0.001)
	at := time.Now()
	last := -1.0
	for _, tc := range []struct {
		after time.Duration
		sure  float64
	}{{0, 1}, {59 * time.Minute, 1}, {speedStale + speedFades, 0.5}, {speedStale + 3*speedFades, 0.125}} {
		score, best, sure := speedGuess(c, at.Add(tc.after))
		if math.Abs(sure-tc.sure) > 0.01 || math.Abs(score-speedUnknown*(1-tc.sure)) > 0.01 || math.Abs(best-(1-tc.sure)) > 0.01 {
			t.Errorf("%v on: %.3f, at best %.3f, sure %.3f", tc.after, score, best, sure)
		}
		if score < last {
			t.Errorf("%v on it counts as slower than before", tc.after)
		}
		last = score
	}
}
