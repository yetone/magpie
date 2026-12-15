package gateway

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// lacking remembers, by account or key and model (candidate.restID), each
// one that answered the model as one it doesn't serve (unservedTry):
// Anthropic's 404 "may not have access to it" for Claude Mythos 5.2 on a
// Claude account without it. The model's rest for that (restAfterMarked's
// unserved) is a minute, longer each time, up to ten; the memory is a
// day, so the account goes behind every one not known to lack the model
// (restLast) and is never the one resting member asked in place of one
// that has it (probeLeft). Before, DD on Discord: of two setup-token
// accounts, B without Mythos was asked first, its 404 passed on to A,
// and twenty seconds later, A resting a moment for something of its own
// and B for Mythos, probeOne kept only B, back sooner, whose 404 went to
// Claude Code with A never asked. An answer of the model clears it, and
// so does "Try now" (Unrest).
var lacking struct {
	sync.Mutex
	m map[string]time.Time
}

// lacksKeep is how long an account is remembered to lack a model.
const lacksKeep = 24 * time.Hour

// noteLacks remembers c's account lacks c's model.
func noteLacks(c candidate, now time.Time) {
	if c.model == "" {
		return
	}
	lacking.Lock()
	defer lacking.Unlock()
	if lacking.m == nil {
		lacking.m = map[string]time.Time{}
	}
	if len(lacking.m) >= 1024 {
		for k, at := range lacking.m {
			if now.Sub(at) >= lacksKeep {
				delete(lacking.m, k)
			}
		}
	}
	lacking.m[c.restID()] = now
}

// lacksModel says c's account answered c's model as one it doesn't serve
// within lacksKeep, and hasn't answered it since.
func lacksModel(c candidate, now time.Time) bool {
	if c.model == "" {
		return false
	}
	lacking.Lock()
	defer lacking.Unlock()
	at, ok := lacking.m[c.restID()]
	return ok && now.Sub(at) < lacksKeep
}

// forgetLacks lets go of what is remembered under key, a restID, and with
// under each restID key is the account of (key/model).
func forgetLacks(key string, under bool) {
	lacking.Lock()
	defer lacking.Unlock()
	delete(lacking.m, key)
	if under {
		for k := range lacking.m {
			if strings.HasPrefix(k, key+"/") {
				delete(lacking.m, k)
			}
		}
	}
}

// lackersApart splits cs into those not known to lack their model and
// those that are (lacksModel), each in cs's order. When every one lacks
// it, none is set apart: a lone candidate still gets a real answer.
func lackersApart(cs []candidate, now time.Time) (have, lack []candidate) {
	for _, c := range cs {
		if lacksModel(c, now) {
			lack = append(lack, c)
		} else {
			have = append(have, c)
		}
	}
	if len(have) == 0 {
		return cs, nil
	}
	return have, lack
}

// notPassedOn is why a request whose last try failed as failed went to no
// one else, for app.log (DD on Discord: two 404s from an account without
// the model, and nothing there said why the account that has it wasn't
// asked). asked are the candidates tried; all, those routing had before
// it kept only one resting member (probeLeft); strictLeft, those Strict
// left out; leftOut, how many the plan left out (held, capped, barred,
// not listing the model).
func notPassedOn(asked, all, strictLeft []candidate, leftOut int, now time.Time) string {
	var why []string
	seen := map[string]bool{}
	for _, c := range asked {
		seen[c.restID()] = true
	}
	say := func(c candidate, strict bool) {
		if seen[c.restID()] {
			return
		}
		seen[c.restID()] = true
		switch r, resting := restingOf(c); {
		case lacksModel(c, now):
			why = append(why, c.label()+" answered "+c.model+" as one it doesn't serve before")
		case strict:
			why = append(why, c.label()+" left out as the conversation is kept on another (Stays: Strict)")
		case resting:
			why = append(why, fmt.Sprintf("%s resting until %s (%s), and only the one back soonest is asked", c.label(), r.Until.Local().Format("15:04:05"), restFail(r, r.Status, nil)))
		default:
			why = append(why, c.label()+" left out")
		}
	}
	for _, c := range all {
		say(c, false)
	}
	for _, c := range strictLeft {
		say(c, true)
	}
	if leftOut > 0 {
		why = append(why, fmt.Sprintf("%d more left out by routing (held, capped, set not to serve it, or not listing it)", leftOut))
	}
	if len(why) == 0 {
		return "no other account or key serves " + modelsOf(asked)
	}
	return strings.Join(why, "; ")
}

// modelsOf names the models cs ask for, once each.
func modelsOf(cs []candidate) string {
	var ms []string
	for _, c := range cs {
		if c.model != "" && !slices.Contains(ms, c.model) {
			ms = append(ms, c.model)
		}
	}
	if len(ms) == 0 {
		return "the model"
	}
	return strings.Join(ms, ", ")
}
