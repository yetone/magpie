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
//
// has is when each subscription account answered a model, by the same key:
// a mate's refusal doesn't go for one that has (refusedAlike).
var lacking struct {
	sync.Mutex
	m, has map[string]time.Time
}

// lacksKeep is how long an account is remembered to lack a model, or to
// have it.
const lacksKeep = 24 * time.Hour

// noteLacks remembers c's account lacks c's model.
func noteLacks(c *candidate, now time.Time) {
	if c.model == "" {
		return
	}
	lacking.Lock()
	defer lacking.Unlock()
	keepLacking(&lacking.m, c.restID(), now)
	delete(lacking.has, c.restID())
}

// noteHas remembers c's account answered c's model.
func noteHas(c *candidate, now time.Time) {
	if c.model == "" || c.p.Account == nil {
		return
	}
	lacking.Lock()
	defer lacking.Unlock()
	keepLacking(&lacking.has, c.restID(), now)
}

// keepLacking writes key into one of lacking's maps, letting go of what is
// past lacksKeep once it is large. Called with lacking held.
func keepLacking(m *map[string]time.Time, key string, now time.Time) {
	if *m == nil {
		*m = map[string]time.Time{}
	}
	if len(*m) >= 1024 {
		for k, at := range *m {
			if now.Sub(at) >= lacksKeep {
				delete(*m, k)
			}
		}
	}
	(*m)[key] = now
}

// refusedAlike says the refusal by was given, that its account doesn't
// serve the model, goes for c's as well (provider.RefusedAlike): c is the
// same model on a mate of its plan, neither lists it, and c's hasn't
// answered it itself within lacksKeep.
func refusedAlike(by, c *candidate, now time.Time) bool {
	if by.model != c.model || by.p.ID != c.p.ID || by.who() == c.who() || !by.p.RefusedAlike(&c.p, c.model) {
		return false
	}
	lacking.Lock()
	defer lacking.Unlock()
	at, ok := lacking.has[c.restID()]
	return !ok || now.Sub(at) >= lacksKeep
}

// alikeLeft leaves out of a plan the accounts another's refusal goes for
// (refusedAlike), that other one still in it and remembered to lack the
// model (lacking): with several ChatGPT accounts on one plan, a model the
// user typed in that ChatGPT's list lacks is asked of one of them, and
// once refused, of that one again as its rest ends, never of the next
// account each time. Its row says its plan doesn't list the model.
func alikeLeft(cs []candidate, pl planned, now time.Time) ([]candidate, planned) {
	if len(cs) < 2 || len(pl.order) != len(cs) {
		return cs, pl
	}
	lack := make([]bool, len(cs))
	if !someOf(cs, func(c *candidate) bool { return lacksModel(c, now) }) {
		return cs, pl
	}
	for i := range cs {
		lack[i] = lacksModel(&cs[i], now)
	}
	var out []candidate
	var order, left []Weighed
	for i := range cs {
		alike := false
		for k := range cs {
			if alike = !lack[i] && lack[k] && refusedAlike(&cs[k], &cs[i], now); alike {
				break
			}
		}
		if alike {
			left = append(left, pl.order[i:i+1]...)
			left[len(left)-1].Unlisted = true
			continue
		}
		out, order = append(out, cs[i:i+1]...), append(order, pl.order[i:i+1]...)
	}
	if len(left) == 0 {
		return cs, pl
	}
	pl.order, pl.left = order, append(slices.Clip(pl.left), left...)
	return out, pl
}

// withoutAlike is cs less those the refusal by was given goes for
// (refusedAlike), and ws, their rows, less theirs: rows that don't pair
// with cs are kept as they are.
func withoutAlike(cs []candidate, ws []Weighed, by candidate, now time.Time) ([]candidate, []Weighed) {
	return dropCands(cs, ws, func(c *candidate) bool { return refusedAlike(&by, c, now) })
}

// dropCands is cs less those drop names, with the weights ws beside them
// kept paired; weights that don't pair with the list are kept as they are.
func dropCands(cs []candidate, ws []Weighed, drop func(*candidate) bool) ([]candidate, []Weighed) {
	if !someOf(cs, drop) {
		return cs, ws
	}
	paired := len(ws) == len(cs)
	var out []candidate
	var outW []Weighed
	for i := range cs {
		if drop(&cs[i]) {
			continue
		}
		out = append(out, cs[i:i+1]...)
		if paired {
			outW = append(outW, ws[i:i+1]...)
		}
	}
	if !paired {
		outW = ws
	}
	return out, outW
}

// lacksModel says c's account answered c's model as one it doesn't serve
// within lacksKeep, and hasn't answered it since.
func lacksModel(c *candidate, now time.Time) bool {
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
	for i := range cs {
		if lacksModel(&cs[i], now) {
			lack = append(lack, cs[i:i+1]...)
		} else {
			have = append(have, cs[i:i+1]...)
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
		by := indexOf(asked, func(a *candidate) bool { return lacksModel(a, now) && refusedAlike(a, &c, now) })
		switch r, resting := c.resting(); {
		case lacksModel(&c, now):
			why = append(why, c.label()+" answered "+c.model+" as one it doesn't serve before")
		case by >= 0:
			why = append(why, c.label()+" is on the same plan as "+asked[by].label()+", which doesn't serve "+c.model)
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
