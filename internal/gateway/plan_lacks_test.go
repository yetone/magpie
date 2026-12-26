package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// traePlan1005 is what the Trae plugin answers for a model the account's
// plan doesn't offer (plugins#1501).
const traePlan1005 = `{"error":{"message":"Trae CN: the model glm-5.4 is not available to this account's plan (Pro+) (code 1005, plan 2)"}}`

// planCand is user's account of the plugin's, asked for model.
func planCand(plug, user, model string) candidate {
	p := provider.PluginAccountForTest(plug, plug, plug)
	p.Account.User = user
	return candidate{p: p, model: model, rest: plug + "@" + user}
}

// FarSignalX on X: MiniMax-M3.1-Flash was refused on three free MiniMax
// accounts, "MiniMax Code serves it with an M Plan", and asked again on
// each about every ten minutes. Such a model rests longer each time it is
// refused so once its rest has ended, half an hour to a day, on that
// account alone; "Try now" and an answer start it over.
func TestPlanLacksRestsLongerEachTime(t *testing.T) {
	near := func(d, want time.Duration) bool { return restNear(d, want, time.Minute) }
	for _, x := range []struct{ plug, model, body string }{
		{"minimax-code", "MiniMax-M3.1-Flash", unpaid1008},
		{"minimax-code-global", "MiniMax-M3.1-Flash", unpaid1008},
		{"trae-cn", "glm-5.4", traePlan1005},
		{"trae-global", "glm-5.4", strings.Replace(traePlan1005, "Trae CN", "Trae", 1)},
	} {
		t.Run(x.plug, func(t *testing.T) {
			fresh(t)
			s := New()
			c := planCand(x.plug, "a@example.com", x.model)
			refuse := func() Rest { return s.restAfter(&c, http.StatusForbidden, http.Header{}, []byte(x.body)) }
			for i, want := range planLadder {
				r := refuse()
				if r.Why != failOther || r.By != byPlan || r.Failures != i+1 || !near(time.Until(r.Until), want) {
					t.Fatalf("refusal %d: rests %v (%s, by %s, failures %d), want %v", i+1, time.Until(r.Until).Round(time.Second), r.Why, r.By, r.Failures, want)
				}
				// refused again while it rests: the same rung
				if r := refuse(); r.Failures != i+1 || !near(time.Until(r.Until), want) {
					t.Fatalf("refusal %d again while resting: %v, failures %d", i+1, time.Until(r.Until).Round(time.Second), r.Failures)
				}
				expire(c.restID())
			}
			if r := refuse(); !near(time.Until(r.Until), planLadder[len(planLadder)-1]) {
				t.Fatalf("past the ladder: %v", time.Until(r.Until).Round(time.Second))
			}
			// the account's other models, and the model on another account
			for _, other := range []candidate{planCand(x.plug, "a@example.com", "other"), planCand(x.plug, "b@example.com", x.model)} {
				if _, _, held := timedHeld([]candidate{other}); held {
					t.Fatalf("%s rests too", other.restID())
				}
			}
			if !s.Unrest(c.restID()) {
				t.Fatal("Try now lifted nothing")
			}
			if r := refuse(); r.Failures != 1 || !near(time.Until(r.Until), planLadder[0]) {
				t.Fatalf("after Try now: %v, failures %d", time.Until(r.Until).Round(time.Second), r.Failures)
			}
			expire(c.restID())
			refuse()
			servedCandidate(&c, 1)
			if r := refuse(); r.Failures != 1 || !near(time.Until(r.Until), planLadder[0]) {
				t.Fatalf("after an answer: %v, failures %d", time.Until(r.Until).Round(time.Second), r.Failures)
			}
		})
	}
}

// Only a refusal that says the plan, from a vendor whose words magpie
// knows, gets the long rest: one with an end of its own, another vendor's
// in the same words, a key's and any other refusal of a model rest as
// before, ten minutes at most however often they come.
func TestPlanLacksOnlyWhenThePlanIsSaid(t *testing.T) {
	const model = "MiniMax-M3.1-Flash"
	soon := strings.Replace(unpaid1008, "The account's other models are not affected.", "Please try again in 5 minutes.", 1)
	key := candidate{p: provider.Provider{ID: "relay", Key: "sk-x"}, model: model, rest: "relay#k"}
	for _, x := range []struct {
		name   string
		c      candidate
		status int
		header http.Header
		body   string
	}{
		{"its end told in a header", planCand("minimax-code", "a@example.com", model), 403, http.Header{"Retry-After": {"120"}}, unpaid1008},
		{"its end told in words", planCand("minimax-code", "a@example.com", model), 403, nil, soon},
		{"not a 403", planCand("minimax-code", "a@example.com", model), 503, nil, unpaid1008},
		{"the model named by no plan", planCand("minimax-code", "a@example.com", model), 403, nil, `{"error":{"message":"model MiniMax-M3.1-Flash is not available"}}`},
		{"Trae's with no plan named", planCand("trae-cn", "a@example.com", "glm-5.4"), 403, nil, `{"error":{"message":"Trae CN: the model glm-5.4 is not available (code 4001)"}}`},
		{"another vendor in these words", planCand("workbuddy", "a@example.com", model), 403, nil, unpaid1008},
		{"MiniMax's words from Trae", planCand("trae-cn", "a@example.com", model), 403, nil, unpaid1008},
		{"a key", key, 403, nil, unpaid1008},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			s := New()
			h := x.header
			if h == nil {
				h = http.Header{}
			}
			for i := range 6 {
				r := s.restAfter(&x.c, x.status, h, []byte(x.body))
				if d := time.Until(r.Until); r.By == byPlan || d > longestRetry+wallSlack {
					t.Fatalf("refusal %d: rests %v by %s", i+1, d.Round(time.Second), r.By)
				}
				expire(x.c.restID())
				expire(x.c.restKey())
			}
		})
	}
}

// The user's own longest rest holds here too.
func TestPlanLacksKeepsTheUsersLongestRest(t *testing.T) {
	fresh(t)
	s := New()
	c := planCand("minimax-code", "a@example.com", "MiniMax-M3.1-Flash")
	c.p.RestCap = 5
	for i := range 3 {
		if r := s.restAfter(&c, http.StatusForbidden, http.Header{}, []byte(unpaid1008)); !restNear(time.Until(r.Until), 5*time.Minute, time.Minute) {
			t.Fatalf("refusal %d rests %v; the user said 5 minutes", i+1, time.Until(r.Until).Round(time.Second))
		}
		expire(c.restID())
	}
}

// A plan read as another, or the account signed in to again, ends the rest
// and starts it over, on that account alone; the magpie that serves the
// gateway hears it from the one that read it (ToldPath).
func TestPlanLacksEndsWithAChangedPlan(t *testing.T) {
	const model = "MiniMax-M3.1-Flash"
	for _, x := range []struct {
		name string
		tell func(s *Server, agent, user string)
	}{
		{"read here", func(_ *Server, agent, user string) { planChanged(agent, user) }},
		{"read by another magpie", func(s *Server, agent, user string) {
			r := httptest.NewRequest("POST", ToldPath, strings.NewReader(`{"told":"plan","agent":"`+agent+`","user":"`+user+`"}`))
			r.RemoteAddr, r.Host = "127.0.0.1:1", "127.0.0.1:3425"
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("told: %d %s", w.Code, w.Body)
			}
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			s := New()
			a, b := planCand("minimax-code", "a@example.com", model), planCand("minimax-code", "b@example.com", model)
			refuse := func(c candidate) Rest {
				return s.restAfter(&c, http.StatusForbidden, http.Header{}, []byte(unpaid1008))
			}
			// a sibling model rested for something else stays held
			busy := planCand("minimax-code", "a@example.com", "MiniMax-M3.1")
			s.restAfter(&busy, http.StatusForbidden, http.Header{}, []byte(`{"error":{"message":"model MiniMax-M3.1 is not available"}}`))
			for _, c := range []candidate{a, b} {
				refuse(c)
				expire(c.restID())
				refuse(c)
			}
			x.tell(s, "plugin:minimax-code", "A@example.com")
			if r, ok := restOf(a.restID()); ok {
				t.Fatalf("still resting on the plan it had: %+v", r)
			}
			if _, ok := restOf(b.restID()); !ok {
				t.Fatal("the other account's rest went too")
			}
			if _, ok := restOf(busy.restID()); !ok {
				t.Fatal("a rest that isn't the plan's went too")
			}
			if r := refuse(a); r.Failures != 1 {
				t.Fatalf("refused on the new plan: rung %d, want the first", r.Failures)
			}
		})
	}
}

// The rest outlives a restart of magpie, its rung too: from the first rung
// again at each start, the model was asked again every time.
func TestPlanLacksOutlivesRestart(t *testing.T) {
	fresh(t)
	s := New()
	c := planCand("minimax-code", "a@example.com", "MiniMax-M3.1-Flash")
	refuse := func() Rest {
		return s.restAfter(&c, http.StatusForbidden, http.Header{}, []byte(unpaid1008))
	}
	refuse()
	expire(c.restID())
	was := refuse() // the second rung
	saveRests()
	restartRests()
	got, ok := restOf(c.restID())
	if !ok || got.By != byPlan || got.Failures != 2 || got.Until.Sub(was.Until).Abs() > time.Second {
		t.Fatalf("after a restart: %+v %v; was %+v", got, ok, was)
	}
	// told of a new plan, it goes for good: not back with the next start
	planChanged("plugin:minimax-code", "a@example.com")
	restartRests()
	if r, ok := restOf(c.restID()); ok {
		t.Fatalf("a rest a new plan ended is back after a restart: %+v", r)
	}
	// one that ended while magpie was off climbs on from its rung
	refuse()
	expire(c.restID())
	refuse()
	expire(c.restID())
	saveRests()
	restartRests()
	if r := refuse(); r.Failures != 3 {
		t.Fatalf("refused after a restart: rung %d, want 3", r.Failures)
	}
}
