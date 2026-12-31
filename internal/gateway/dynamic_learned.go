package gateway

import (
	"math"
	"strconv"
	"time"
)

// What the user's own turns say of a model. A public score is an average
// over everybody's work; what matters is how the model does on this user's.
// Every new turn judges the one before it: the user says it is still wrong,
// or goes on; the model looped; the reply was broken off. That is counted
// for the model that answered and the kind of task, and moves how well the
// model is taken to suit such a task.
//
// Hard turns go to the better models and fail more often, so a turn counts
// by how much worse, or better, it went than this user's turns of the same
// difficulty do. Counted plainly, the best model would come out the worst.

const (
	learnedHalfLife = 14 * 24 * time.Hour
	// learnedPrior is how many turns' worth of doubt a model starts with:
	// one complaint moves it a little, several move it a lot.
	learnedPrior = 6.0
	learnedPull  = 0.80
	learnedDown  = 0.40 // the most it takes off a model's fit
	learnedUp    = 0.10 // and the most it adds

	usualPrior = 10.0
)

// usualBad is how often a turn of each difficulty is taken to go wrong
// before the user's own turns say: easy, ordinary, hard.
var usualBad = [...]float64{0.05, 0.12, 0.23}

// learnedRec is one model on one kind of task, or, under usualKey, every
// turn of one difficulty.
type learnedRec struct {
	// Bad is how many turns went wrong: for a model past what turns so hard
	// usually do, below zero when it does better.
	Bad   float64   `json:"bad"`
	Turns float64   `json:"turns"`
	At    time.Time `json:"at"`
}

func (r learnedRec) decayed(now time.Time) learnedRec {
	if since := now.Sub(r.At); since > 0 && !r.At.IsZero() {
		f := math.Exp2(-since.Hours() / learnedHalfLife.Hours())
		r.Bad *= f
		r.Turns *= f
	}
	return r
}

// learned is dynamic-learned.json: numbers and model names only, nothing of
// what was said, and it goes nowhere.
var learned = &stateFile[learnedRec]{
	name: "dynamic-learned.json",
	most: 4096,
	age:  6 * learnedHalfLife,
	at:   func(r learnedRec) time.Time { return r.At },
}

func learnedKey(providerID, model, task string) string { return providerID + "/" + model + "|" + task }

func usualKey(level int) string { return "|" + strconv.Itoa(level) }

func usualLevel(difficulty float64) int {
	switch {
	case difficulty < 0.8:
		return 0
	case difficulty < 1.8:
		return 1
	}
	return 2
}

// judgeTurn counts one turn of providerID's model that went wrong or right.
// weight is how sure that is, up to 1.
func judgeTurn(providerID, model, task string, difficulty, weight float64, bad bool, now time.Time) {
	if providerID == "" || model == "" || task == "" || weight <= 0 {
		return
	}
	went := 0.0
	if bad {
		went = 1
	}
	level := usualLevel(difficulty)
	learned.edit(func(recs map[string]learnedRec) bool {
		usual := recs[usualKey(level)].decayed(now)
		expected := (usual.Bad + usualPrior*usualBad[level]) / (usual.Turns + usualPrior)
		key := learnedKey(providerID, model, task)
		r := recs[key].decayed(now)
		recs[key] = learnedRec{Bad: r.Bad + weight*(went-expected), Turns: r.Turns + weight, At: now}
		recs[usualKey(level)] = learnedRec{Bad: usual.Bad + weight*went, Turns: usual.Turns + weight, At: now}
		return true
	})
	bumpDynamicVersion()
}

// learnedFit is what the user's turns add to, or take off, how well the
// model suits a task; "" is all of them together, for a model's place in
// the lanes. A model never judged gets 0.
func learnedFit(providerID, model, task string, now time.Time) float64 {
	var bad, turns float64
	add := func(task string) {
		if r, ok := learned.get(learnedKey(providerID, model, task)); ok {
			r = r.decayed(now)
			bad += r.Bad
			turns += r.Turns
		}
	}
	if task != "" {
		add(task)
	} else {
		for _, t := range dynamicTaskOrder {
			add(t)
		}
	}
	if turns == 0 {
		return 0
	}
	return min(learnedUp, max(-learnedDown, -learnedPull*bad/(turns+learnedPrior)))
}

// judgeLast counts how the turn before this one went, by what the user says
// now: once, as a new turn begins. A request with no more turns than the
// last is the agent asking again, or the user going back, and says nothing.
func judgeLast(prev dynamicSession, turn int, v dynamicVerdict, now time.Time) {
	if prev.byModel == "" || turn <= prev.turn {
		return
	}
	sure := 1.0
	if v.Fallback {
		sure = 0.5 // told from a few words, not read by a classifier
	}
	judge := func(weight float64, bad bool) {
		judgeTurn(prev.byProvider, prev.byModel, prev.task, prev.difficulty, weight, bad, now)
	}
	switch prev.lastOutcome {
	case "ok":
		switch {
		case v.Escalate >= 0.70:
			judge(sure, true)
		case v.Escalate < 0.30:
			judge(sure, false)
		}
	case "aborted":
		// Broken off to add something, or because it went wrong.
		if v.Escalate >= 0.50 {
			judge(sure, true)
		} else {
			judge(0.5, true)
		}
	}
	// "loop" was counted as it happened, for the model that looped; an
	// error is the provider's, and says nothing of the model.
}
