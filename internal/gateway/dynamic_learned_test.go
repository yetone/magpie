package gateway

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// learnedEnv is a home of the test's own with nothing learned in it.
func learnedEnv(t *testing.T) {
	t.Helper()
	resetDynamicTestState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
}

func chatLine(role, text string) map[string]any { return map[string]any{"role": role, "content": text} }

// What the user says next decides how the last turn is counted.
func TestDynamicJudgesTheTurnBefore(t *testing.T) {
	read := func(escalate float64) dynamicVerdict { return dynamicVerdict{Escalate: escalate} }
	words := func(escalate float64) dynamicVerdict { return dynamicVerdict{Escalate: escalate, Fallback: true} }
	for _, tc := range []struct {
		name    string
		outcome string
		turn    int
		v       dynamicVerdict
		turns   float64 // how much of a turn is counted
		bad     bool
	}{
		{"went on", "ok", 2, read(0.1), 1, false},
		{"still wrong", "ok", 2, read(0.9), 1, true},
		{"unclear", "ok", 2, read(0.5), 0, false},
		{"still wrong, by its words", "ok", 2, words(0.85), 0.5, true},
		{"went on, by its words", "ok", 2, words(0), 0.5, false},
		{"broken off", "aborted", 2, read(0.1), 0.5, true},
		{"broken off and wrong", "aborted", 2, read(0.6), 1, true},
		{"looped, counted already", "loop", 2, read(0.9), 0, false},
		{"the provider failed", "error", 2, read(0.9), 0, false},
		{"never ended", "", 2, read(0.9), 0, false},
		{"asked again", "ok", 1, read(0.9), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			learnedEnv(t)
			now := time.Now()
			judgeLast(dynamicSession{turn: 1, task: dynTaskDebug, difficulty: 2, lastOutcome: tc.outcome, byProvider: "p", byModel: "m"}, tc.turn, tc.v, now)
			r, _ := learned.get(learnedKey("p", "m", dynTaskDebug))
			if r.Turns != tc.turns || r.Bad > 0 != tc.bad {
				t.Fatalf("counted %+v, want %v of a turn, bad %v", r, tc.turns, tc.bad)
			}
		})
	}
}

// The better models get the harder work, which fails more often. That
// doesn't count against them; failing more than such work does, does.
func TestDynamicLearningIsFairToHardWork(t *testing.T) {
	learnedEnv(t)
	now := time.Now()
	for i := range 200 {
		judgeTurn("p", "best", dynTaskDebug, 2.6, 1, i%4 == 0, now)
		judgeTurn("p", "small", dynTaskDebug, 0.3, 1, i%20 == 0, now)
	}
	best, small := learnedFit("p", "best", dynTaskDebug, now), learnedFit("p", "small", dynTaskDebug, now)
	if math.Abs(best) > 0.05 || math.Abs(small) > 0.05 {
		t.Errorf("each did as such turns do, and is moved by %.3f and %.3f", best, small)
	}
	for i := range 20 {
		judgeTurn("p", "worse", dynTaskDebug, 2.6, 1, i%5 < 3, now)
	}
	if worse := learnedFit("p", "worse", dynTaskDebug, now); worse > -0.15 {
		t.Errorf("failed 3 of 5 hard turns where 1 of 4 is usual, and is moved by %.3f", worse)
	}
}

// One complaint moves a model a little, several a lot, never past the
// bounds, and all of it wears off.
func TestDynamicLearningIsBounded(t *testing.T) {
	learnedEnv(t)
	now := time.Now()
	var at []float64
	for range 60 {
		judgeTurn("p", "m", dynTaskCoding, 1.3, 1, true, now)
		at = append(at, learnedFit("p", "m", dynTaskCoding, now))
	}
	if at[0] < -0.13 || at[0] > -0.05 {
		t.Errorf("one complaint moves it by %.3f", at[0])
	}
	if at[5] > 2*at[0] {
		t.Errorf("six complaints move it by %.3f, one by %.3f", at[5], at[0])
	}
	for _, v := range at {
		if v < -learnedDown {
			t.Fatalf("moved by %.3f", v)
		}
	}
	// Always wrong where others hardly are, and always right where they fail.
	for range 100 {
		judgeTurn("p", "fine", dynTaskDebug, 1.3, 1, false, now)
		judgeTurn("p", "poor", dynTaskDebug, 2.6, 1, true, now)
	}
	for range 40 {
		judgeTurn("p", "worst", dynTaskDebug, 1.3, 1, true, now)
		judgeTurn("p", "best", dynTaskDebug, 2.6, 1, false, now)
	}
	if worst, best := learnedFit("p", "worst", dynTaskDebug, now), learnedFit("p", "best", dynTaskDebug, now); worst != -learnedDown || best != learnedUp {
		t.Errorf("the worst is moved by %.3f and the best by %.3f", worst, best)
	}
	if later := learnedFit("p", "m", dynTaskCoding, now.Add(4*learnedHalfLife)); later < -0.20 {
		t.Errorf("eight weeks on it is still moved by %.3f", later)
	}
	if other := learnedFit("p", "m", dynTaskQA, now); other != 0 {
		t.Errorf("another kind of task is moved by %.3f", other)
	}
	if all := learnedFit("p", "m", "", now); all >= 0 {
		t.Errorf("its place in the lanes is moved by %.3f", all)
	}
}

// Told time after time that a model got a kind of task wrong, the group
// sends such tasks to another as good, after a restart too, and other
// tasks where they went.
func TestDynamicLeavesWhatFailsTheUser(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{})
	var next dynamicVerdict
	env.server.askDynamic = func(time.Duration, bool, access.Identity, string, dynamicPrevContext, string) (dynamicVerdict, error) {
		return next, nil
	}
	ask := func(session string, v dynamicVerdict, messages ...map[string]any) string {
		t.Helper()
		next = v
		w, rt := env.sendChat(t, session, messages, "", nil)
		if w.Code != http.StatusOK || rt.Dynamic == nil {
			t.Fatalf("%s: %d %s", session, w.Code, w.Body)
		}
		return rt.Dynamic.PickedModel
	}
	debug := dynamicVerdict{Difficulty: 2.7, Task: dynTaskDebug, Via: classifySystemOne}
	design := dynamicVerdict{Difficulty: 2.7, Task: dynTaskArchitecture, Via: classifySystemOne}
	wrong := debug
	wrong.Escalate = 0.9

	first := ask("s0", debug, chatLine("user", "find the deadlock"))
	designer := ask("d0", design, chatLine("user", "design the store"))
	for i := range 8 {
		s := "s" + string(rune('a'+i))
		if ask(s, debug, chatLine("user", "find the deadlock")) != first {
			break
		}
		ask(s, wrong, chatLine("user", "find the deadlock"), chatLine("assistant", "found"), chatLine("user", "still wrong"))
	}
	if got := ask("new", debug, chatLine("user", "find the deadlock")); got == first {
		t.Fatalf("%s got it wrong time after time and is still picked", got)
	}
	if got := ask("d1", design, chatLine("user", "design the store")); got != designer {
		t.Errorf("a design went to %s, now to %s", designer, got)
	}
	learned.forget() // a restart
	if got := ask("later", debug, chatLine("user", "find the deadlock")); got == first {
		t.Errorf("after a restart %s is picked again", got)
	}
}

// A turn another model answered, the one picked being down, is counted for
// the one that answered.
func TestDynamicCountsWhoAnswered(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{})
	v := dynamicVerdict{Difficulty: 1.3, Task: dynTaskCoding, Via: classifySystemOne}
	env.server.askDynamic = func(time.Duration, bool, access.Identity, string, dynamicPrevContext, string) (dynamicVerdict, error) {
		return v, nil
	}
	env.status["work-mid"] = 500
	w, rt := env.sendChat(t, "s", []map[string]any{chatLine("user", "add a flag")}, "", nil)
	if w.Code != http.StatusOK || rt.Dynamic.PickedModel != "pwork/work-mid" {
		t.Fatalf("%d, picked %+v", w.Code, rt.Dynamic)
	}
	answered := env.hits[len(env.hits)-1]
	v.Escalate = 0.9
	env.sendChat(t, "s", []map[string]any{chatLine("user", "add a flag"), chatLine("assistant", "added"), chatLine("user", "still broken")}, "", nil)
	if r, ok := learned.get(learnedKey("pwork", "work-mid", dynTaskCoding)); ok {
		t.Errorf("the model that was down is counted: %+v", r)
	}
	by := map[string]string{"front-xl": "pfront", "front-xl-b": "pfront2", "fast-mini": "pfast"}[answered]
	if r, _ := learned.get(learnedKey(by, answered, dynTaskCoding)); r.Bad <= 0 || r.Turns != 1 {
		t.Errorf("%s/%s answered and is counted as %+v", by, answered, r)
	}
}

// A model that looped is counted as it did, once, whoever answered after it
// and whatever the user says next. A compaction that goes well in between
// doesn't hide the loop from the next turn.
func TestDynamicLoopIsCountedOnce(t *testing.T) {
	env := setupDynamicTestEnv(t, provider.Group{})
	v := dynamicVerdict{Difficulty: 1.3, Task: dynTaskCoding, Via: classifySystemOne}
	env.server.askDynamic = func(time.Duration, bool, access.Identity, string, dynamicPrevContext, string) (dynamicVerdict, error) {
		return v, nil
	}
	talk := []map[string]any{chatLine("user", "add a flag")}
	if _, rt := env.sendChat(t, "s", talk, "", nil); rt.Dynamic.PickedModel != "pwork/work-mid" {
		t.Fatalf("picked %+v", rt.Dynamic)
	}
	dynSessions.Lock()
	var key string
	for k := range dynSessions.m {
		key = k
	}
	dynSessions.Unlock()
	recordDynamicTries([]Try{{ID: "pwork", Model: "work-mid", Fail: failLoop, Status: 502}}, nil, nil, "pwork", key, "pwork/work-mid", time.Now())

	talk = append(talk, chatLine("assistant", "flag flag flag"))
	compact := append(talk[:len(talk):len(talk)], chatLine("user", "Your task is to create a detailed summary of the conversation so far, paying close attention to the user's explicit requests and your previous actions."))
	if _, rt := env.sendChat(t, "s", compact, "", nil); rt.Dynamic.Phase != "offload_compact" {
		t.Fatalf("the compaction went as %+v", rt.Dynamic)
	}
	v.Escalate = 0.9
	_, rt := env.sendChat(t, "s", append(talk, chatLine("user", "you are stuck")), "", nil)
	if rt.Dynamic.EscalateWhy != "loop" {
		t.Errorf("the turn after a loop went as %+v", rt.Dynamic)
	}
	if r, _ := learned.get(learnedKey("pwork", "work-mid", dynTaskCoding)); r.Turns != 1 || r.Bad <= 0 {
		t.Errorf("one loop is counted as %+v", r)
	}
}

func TestStateFile(t *testing.T) {
	const key = "p/m|coding"
	put := func(turns float64, at time.Time) {
		learned.edit(func(m map[string]learnedRec) bool {
			m[key] = learnedRec{Turns: turns, At: at}
			return true
		})
	}
	turns := func() float64 {
		learned.look()
		r, _ := learned.get(key)
		return r.Turns
	}
	now := time.Now()

	t.Run("written behind, and as the gateway ends", func(t *testing.T) {
		learnedEnv(t)
		was := sticksFlushAfter
		sticksFlushAfter = time.Hour
		t.Cleanup(func() { sticksFlushAfter = was })
		put(1, now)
		if _, err := os.Stat(learned.file()); err == nil {
			t.Fatal("written on a request")
		}
		flushSticks()
		learned.forget()
		if turns() != 1 {
			t.Fatal("lost over a restart")
		}
	})
	t.Run("another magpie's newer records", func(t *testing.T) {
		learnedEnv(t)
		put(1, now)
		other := `{"p/m|coding":{"bad":0,"turns":5,"at":"` + now.Add(time.Minute).Format(time.RFC3339Nano) + `"},"p/other|qa":{"bad":0,"turns":2,"at":"` + now.Format(time.RFC3339Nano) + `"}}`
		if err := os.WriteFile(learned.file(), []byte(other), 0o600); err != nil {
			t.Fatal(err)
		}
		later := now.Add(time.Hour)
		if err := os.Chtimes(learned.file(), later, later); err != nil {
			t.Fatal(err)
		}
		if turns() != 5 {
			t.Errorf("the newer record isn't taken: %v", turns())
		}
		put(7, now.Add(2*time.Minute))
		if err := os.WriteFile(learned.file(), []byte(other), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(learned.file(), later.Add(time.Hour), later.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if turns() != 7 {
			t.Errorf("an older record took a newer one's place: %v", turns())
		}
		learned.edit(func(m map[string]learnedRec) bool {
			m["p/third|qa"] = learnedRec{Turns: 1, At: now}
			return true
		})
		learned.forget()
		learned.look()
		if _, ok := learned.get("p/other|qa"); !ok {
			t.Error("a write dropped the other magpie's record")
		}
	})
	t.Run("a file that can't be read is left alone", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("no mode keeps it from being read")
		}
		learnedEnv(t)
		put(1, now)
		learned.forget()
		if err := os.Chmod(learned.file(), 0); err != nil {
			t.Fatal(err)
		}
		put(9, now)
		if fi, err := os.Stat(learned.file()); err != nil || fi.Mode().Perm() != 0 {
			t.Errorf("it was written over: %v, %v", fi, err)
		}
		if turns() != 9 {
			t.Error("what was learned since isn't kept in memory")
		}
	})
	t.Run("a request doesn't wait for a write", func(t *testing.T) {
		learnedEnv(t)
		put(1, now)
		learned.disk.Lock() // a slow disk
		done := make(chan float64, 1)
		go func() { done <- turns() }()
		select {
		case got := <-done:
			if got != 1 {
				t.Errorf("went by %v", got)
			}
		case <-time.After(10 * time.Second):
			t.Error("waited for the disk")
		}
		learned.disk.Unlock()
	})
	t.Run("removed, it starts over", func(t *testing.T) {
		learnedEnv(t)
		put(1, now)
		if err := os.Remove(learned.file()); err != nil {
			t.Fatal(err)
		}
		if turns() != 0 {
			t.Error("still known after the file was removed")
		}
	})
	t.Run("another home's isn't carried over", func(t *testing.T) {
		learnedEnv(t)
		put(1, now)
		t.Setenv("HOME", t.TempDir())
		t.Setenv("USERPROFILE", os.Getenv("HOME"))
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
		if turns() != 0 {
			t.Error("carried over")
		}
	})
	t.Run("bounded", func(t *testing.T) {
		learnedEnv(t)
		learned.edit(func(m map[string]learnedRec) bool {
			m["old"] = learnedRec{Turns: 1, At: now.Add(-2 * learned.age)}
			for i := range 2 * learned.most {
				m[learnedKey("p", string(rune('a'+i%26))+time.Duration(i).String(), "qa")] = learnedRec{Turns: 1, At: now.Add(-time.Duration(i) * time.Second)}
			}
			return true
		})
		learned.mu.Lock()
		n := len(learned.recs)
		_, old := learned.recs["old"]
		learned.mu.Unlock()
		if n != learned.most || old {
			t.Errorf("%d records kept, the old one %v", n, old)
		}
	})
}
