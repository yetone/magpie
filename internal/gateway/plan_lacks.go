package gateway

import (
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// byPlan is Rest.By for a model the account's plan doesn't have
// (planLacks), resting on planLadder.
const byPlan = "plan"

// planLadder is how long a model sits out on an account whose vendor says
// the account's plan doesn't have it, by how many times in a row it said
// so: that changes when the user buys a plan, not in ten minutes
// (FarSignalX on X: MiniMax-M3.1-Flash on three free MiniMax accounts, each
// asked, and refused, about every ten minutes). A changed plan read
// (planChanged), the account signed in again, "Retry now" and an answer
// each start it over.
var planLadder = []time.Duration{30 * time.Minute, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour}

// planLacksWords are, by the account's vendor (Rest.agent), the words of its
// refusal of a model the account's plan doesn't have. A vendor is here only
// when its words say the plan and nothing else, and magpie reads the
// account's plan, so that buying one ends the rest. Every other model
// refused rests as before, up to longestRetry.
var planLacksWords = map[string]*lazyre.RE{
	// "model MiniMax-M3.1-Flash is not available to this MiniMax Code
	// account (MiniMax 1008): MiniMax Code serves it with an M Plan (Go,
	// Explore, Build or Scale). …" (the minimax plugin's modelUnpaid)
	"plugin:minimax-code":        minimaxPlan,
	"plugin:minimax-code-global": minimaxPlan,
	// "Trae CN: the model glm-5.4 is not available to this account's plan
	// (Free) (code 1005, plan 2); …" (the trae plugin's, plugins#1501)
	"plugin:trae-cn":     traePlan,
	"plugin:trae-global": traePlan,
}

var (
	minimaxPlan = lazyre.New(`is not available to this [^"]{1,40} account \(MiniMax 1008\): [^"]{1,40} serves it with an M Plan`)
	traePlan    = lazyre.New(`is not available to this account's plan[^"]*\(code \w+, plan `)
)

// planLacks says c's vendor refused the model because the account's plan
// doesn't have it, for good until the plan changes. Not a refusal that
// names a time, or says to try again soon: that one passes by itself.
func planLacks(c *candidate, status int, header http.Header, body []byte, now time.Time) bool {
	a := c.p.Account
	if a == nil || c.model == "" || status != http.StatusForbidden {
		return false
	}
	words := planLacksWords[a.UsageAgent()]
	if words == nil {
		return false
	}
	body = wordsOf(body)
	return words.Match(body) && !vendorSaidWhen(header, body) && !creditSoon.Match(body)
}

// planRest is how long id rests for a model its plan doesn't have, and the
// rung: the same one while the last rest still runs, one up once it has
// ended. now is the refusal's.
func planRest(c *candidate, id string, now time.Time) (time.Duration, int) {
	n := 1
	restingUntil.Lock()
	if prev, ok := restingUntil.note[id]; ok && prev.By == byPlan {
		n = max(prev.Failures, 1)
		if !now.Before(restingUntil.m[id]) {
			n++
		}
	}
	restingUntil.Unlock()
	n = min(n, len(planLadder))
	return min(planLadder[n-1], c.p.RestCapOr(planLadder[len(planLadder)-1])), n
}

// planKept says r is a model's rest on planLadder: kept in rests.json, or
// each restart asked the model again and started it over.
func planKept(r Rest) bool { return r.Why == failOther && r.By == byPlan }

// planChanged lifts what rests because user of agent's plan lacked it
// (provider.OnPlan): the plan was read as another, or the account signed
// in to again.
func planChanged(agent, user string) {
	var lifted []string
	restingUntil.Lock()
	now := time.Now()
	for k, r := range restingUntil.note {
		if r.By != byPlan || r.agent != agent || !strings.EqualFold(r.user, user) {
			continue
		}
		delete(restingUntil.m, k)
		delete(restingUntil.note, k)
		liftedLocked(k, now)
		lifted = append(lifted, k)
	}
	restingUntil.Unlock()
	if len(lifted) == 0 {
		return
	}
	for _, k := range lifted {
		forgetLacks(k, false)
	}
	saveRests()
}

func init() { provider.OnPlan(planChanged) }
