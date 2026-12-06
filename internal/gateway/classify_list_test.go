package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// clsListed is intented's group asking c/cls first and d/cls2 when c/cls
// can't answer (qinzhidaoa on X: the one classifier they had, MiMo on
// OpenCode Go, answered 502 ECONNRESET, and every turn lost its intent).
func clsListed(t *testing.T, rules ...provider.Rule) (*Server, *clsUp, *clsUp) {
	t.Helper()
	resetClassified(t)
	s, _, _, c := intented(t, rules...)
	d := &clsUp{answer: "0"}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "d", Name: "D", Key: "kd", Models: []string{"cls2"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("d", srv.URL+"/v1", []catalog.Model{{ID: "cls2", Context: 32000}}); err != nil {
		t.Fatal(err)
	}
	g, _, _ := provider.FindGroup("group/r")
	g.SetClassifiers([]string{"c/cls", "d/cls2"})
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := provider.FindGroup("group/r"); strings.Join(g.Classifiers(), ",") != "c/cls,d/cls2" {
		t.Fatalf("saved %q %q", g.Classifier, g.ClassifierMore)
	}
	return s, c, d
}

// The first classifier failing, the next is asked, and the turn goes by
// its answer; the decision says who answered and why the first didn't.
// Resting after its failure, the first isn't asked again: the next is,
// at once.
func TestClassifierListFailsOver(t *testing.T) {
	s, c, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	c.set("", 502)
	d.set("1", 0)
	out, r := postOK(t, s, "fo1", chat("rename this package", nil, 0, ""))
	cl := r.Rule.Classified
	if !strings.Contains(out, "from kb") || r.Rule.N != 1 || cl.By != "d/cls2" || cl.Intent != "refactoring" || cl.Error != "" {
		t.Fatalf("502 then an answer: %s %+v %+v", out, r.Rule, cl)
	}
	if len(cl.Tried) != 1 || cl.Tried[0].By != "c/cls" || !strings.Contains(cl.Tried[0].Error, "classifier down") {
		t.Fatalf("tried: %+v", cl.Tried)
	}
	if _, _, ok := GroupClassifierFailure("r", ClassifiersKey([]string{"c/cls", "d/cls2"})); ok {
		t.Fatal("a failure said for the group though its second classifier answered")
	}
	asked := c.n()
	_, r = postOK(t, s, "fo2", chat("rename that package", nil, 0, ""))
	cl = r.Rule.Classified
	if c.n() != asked || cl.By != "d/cls2" || r.Rule.N != 1 || len(cl.Tried) != 1 || !strings.Contains(cl.Tried[0].Error, "not asked again") {
		t.Fatalf("resting: asked %d more, %+v", c.n()-asked, cl)
	}
}

// Every classifier failing, the turn goes as one did with a single
// classifier failing: the intent the turn before had, or none, and the
// group says why each couldn't.
func TestClassifierListAllFail(t *testing.T) {
	s, c, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	c.set("1", 0)
	out, r := postOK(t, s, "af", chat("rename this package", nil, 0, ""))
	if !strings.Contains(out, "from kb") || r.Rule.Classified.By != "c/cls" || len(r.Rule.Classified.Tried) != 0 || d.n() != 0 {
		t.Fatalf("turn 1, the first answering: %s %+v (d asked %d)", out, r.Rule.Classified, d.n())
	}
	c.set("", 500)
	d.set("", 503)
	out, r = postOK(t, s, "af", chat("rename this package", []string{"and the tests"}, 0, ""))
	cl := r.Rule.Classified
	if !strings.Contains(out, "from kb") || cl.Intent != "refactoring" || cl.Fallback != "previous" || cl.By != "d/cls2" || len(cl.Tried) != 1 {
		t.Fatalf("both down, an intent before: %s %+v", out, cl)
	}
	why, _, ok := GroupClassifierFailure("r", ClassifiersKey([]string{"c/cls", "d/cls2"}))
	if !ok || !strings.Contains(why, "c/cls: ") || !strings.Contains(why, "d/cls2: ") {
		t.Fatalf("the group's failure: %q %v", why, ok)
	}
	out, r = postOK(t, s, "af2", chat("rename everything", nil, 0, ""))
	if cl := r.Rule.Classified; !strings.Contains(out, "from ka") || r.Rule.N != 0 || cl.Fallback != "" || cl.Error == "" {
		t.Fatalf("both down, none before: %s %+v %+v", out, r.Rule, cl)
	}
}

// One that answers, though with nothing a rule can take, has answered:
// the next isn't asked a second time for the same turn.
func TestClassifierListAnswerIsNotPassedOver(t *testing.T) {
	s, c, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	c.set("maybe", 0)
	d.set("1", 0)
	_, r := postOK(t, s, "an", chat("rename this package", nil, 0, ""))
	if cl := r.Rule.Classified; d.n() != 0 || cl.By != "c/cls" || !strings.Contains(cl.Error, "not a number") {
		t.Fatalf("d asked %d times: %+v", d.n(), cl)
	}
}

// classifyWaitSet saves Settings' Intent classifier timeout as seconds,
// as the GUI's choice does.
func classifyWaitSet(t *testing.T, seconds int) {
	t.Helper()
	st := settings.Load()
	st.ClassifyTimeout = seconds
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// Yi_timeL on X: with Intent classifier timeout set to 15 seconds and two
// classifiers in a routing group, the first was stopped at 10 seconds
// (499, canceled) and the second asked. One with others after it was
// given two thirds of the wait, left*(Then+1)/(Then+2), not the 15 the
// setting names. Each classifier is given the whole of it: a first that
// answers at 12 of its 15 seconds routes the turn, and the second isn't
// asked.
func TestClassifierListGivesEachTheWholeWait(t *testing.T) {
	was := classifyUnit
	// 15 seconds are 6s, the first answers at 4.8s; two thirds were 4s
	classifyUnit = 400 * time.Millisecond
	t.Cleanup(func() { classifyUnit = was })
	s, c, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	classifyWaitSet(t, 15)
	c.set("1", 0)
	c.mu.Lock()
	c.wait = 12 * classifyUnit
	c.mu.Unlock()
	d.set("1", 0)
	out, r := postOK(t, s, "ew1", chat("rename this package", nil, 0, ""))
	cl := r.Rule.Classified
	if !strings.Contains(out, "from kb") || cl.By != "c/cls" || cl.Intent != "refactoring" || cl.Error != "" || len(cl.Tried) != 0 || d.n() != 0 {
		t.Fatalf("the first answering at 12 of its 15 seconds: %s %+v (d asked %d)", out, cl, d.n())
	}
}

// A first classifier that hangs is given its whole wait, and is rested
// for it as for a 502; the next is then given a whole wait of its own.
func TestClassifierListHangingFirstHasItsWait(t *testing.T) {
	was := classifyUnit
	classifyUnit = 400 * time.Millisecond // 15 seconds unset are 6s
	t.Cleanup(func() { classifyUnit = was })
	s, c, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	c.set("1", 0)
	c.mu.Lock()
	c.wait = 30 * time.Second
	c.mu.Unlock()
	d.set("1", 0)
	t0 := time.Now()
	out, r := postOK(t, s, "sw1", chat("rename this package", nil, 0, ""))
	took := time.Since(t0)
	cl := r.Rule.Classified
	if !strings.Contains(out, "from kb") || cl.By != "d/cls2" || cl.Intent != "refactoring" || len(cl.Tried) != 1 || !strings.Contains(cl.Tried[0].Error, "no answer in 6s") {
		t.Fatalf("the first hanging: %s %+v", out, cl)
	}
	if took < 6*time.Second || took > 20*time.Second { // its 6s, not the 30s hang
		t.Fatalf("took %s", took)
	}
	asked := c.n()
	_, r = postOK(t, s, "sw2", chat("rename that package", nil, 0, ""))
	if c.n() != asked || r.Rule.Classified.By != "d/cls2" || r.Rule.N != 1 {
		t.Fatalf("after: asked %d more, %+v", c.n()-asked, r.Rule.Classified)
	}
}

// A request's classifiers together are given no more than the most the
// setting goes to (ClassifyTimeoutMost), so a turn is never held past
// the unrouted watch by classifiers that don't answer: given 40 seconds,
// the first hanging has its 40, and the next only the 20 left, cut
// short by it, so not rested.
func TestClassifierListWaitsNoMoreThanTheMost(t *testing.T) {
	was := classifyUnit
	classifyUnit = 50 * time.Millisecond // 40 seconds are 2s, the most 3s
	t.Cleanup(func() { classifyUnit = was })
	s, c, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	classifyWaitSet(t, 40)
	for _, u := range []*clsUp{c, d} {
		u.set("1", 0)
		u.mu.Lock()
		u.wait = 30 * time.Second
		u.mu.Unlock()
	}
	t0 := time.Now()
	out, r := postOK(t, s, "mo1", chat("rename this package", nil, 0, ""))
	took := time.Since(t0)
	cl := r.Rule.Classified
	if !strings.Contains(out, "from ka") || cl.By != "d/cls2" || len(cl.Tried) != 1 || !strings.Contains(cl.Tried[0].Error, "no answer in 2s") || !strings.Contains(cl.Error, "left of") {
		t.Fatalf("both hanging: %s %+v", out, cl)
	}
	if took < 3*time.Second || took > 15*time.Second {
		t.Fatalf("took %s", took)
	}
	classified.Lock()
	_, restC := classified.failed["c/cls"]
	_, restD := classified.failed["d/cls2"]
	classified.Unlock()
	if !restC || restD {
		t.Fatalf("resting: c %v d %v", restC, restD)
	}
}

// effortUp answers a question of intent with its answer and fails one
// of effort with a 502.
type effortUp struct {
	clsUp
}

func (u *effortUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.asked = append(u.asked, string(b))
	answer := u.answer
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(string(b), "Levels:") {
		w.WriteHeader(502)
		io.WriteString(w, `{"error":{"message":"effort down"}}`)
		return
	}
	io.WriteString(w, `{"id":"c","choices":[{"index":0,"message":{"role":"assistant","content":`+quote(answer)+`},"finish_reason":"stop"}],"usage":{"prompt_tokens":50,"completion_tokens":1}}`)
}

// A first classifier that tells the intent but fails to say how hard the
// turn is has answered (2bb010ad1): its intent routes the turn, and the
// next isn't asked.
func TestClassifierListEffortFailureHoldsTheIntent(t *testing.T) {
	s, _, d := clsListed(t, provider.Rule{Use: "b/big", Intent: "refactoring"})
	e := &effortUp{clsUp: clsUp{answer: "1"}}
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "c", Name: "C", Key: "kc", Models: []string{"cls"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("c", srv.URL+"/v1", []catalog.Model{{ID: "cls", Context: 32000}}); err != nil {
		t.Fatal(err)
	}
	g, _, _ := provider.FindGroup("group/r")
	g.Effort = provider.EffortAuto
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	d.set("1", 0)
	out, r := postOK(t, s, "ef", chat("rename this package", nil, 0, `,"reasoning_effort":"low"`))
	cl := r.Rule.Classified
	if !strings.Contains(out, "from kb") || cl.By != "c/cls" || cl.Intent != "refactoring" || cl.EffortError == "" || cl.Error != "" || d.n() != 0 {
		t.Fatalf("%s %+v (d asked %d)", out, cl, d.n())
	}
}
