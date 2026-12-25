package provider

import (
	"errors"
	"regexp/syntax"
	"strings"
	"sync"
	"time"
)

// What a pattern may cost. A group's patterns are matched against every
// model there is each time the catalog changes, and a shared group brings
// patterns somebody else wrote: one written to backtrack without end
// ("re:(?!x)(.*)*(.*)*!") took its time-out on each of a thousand models,
// so a look at the gallery that listed it, an import of it and each read of
// the groups after hung for minutes.

const (
	// patternSlow is more than a pattern that is right takes over one id:
	// that is microseconds
	patternSlow = time.Millisecond
	// patternBudget is what the slow matches of one pattern may take in all
	// before it is given up on, and patternAgain how long it is then: it
	// matches nothing meanwhile
	patternBudget = 300 * time.Millisecond
	patternAgain  = 10 * time.Minute
)

// slowPatterns are the patterns that were slow of late, by their tails
// (patternTail), with what they took.
var slowPatterns = struct {
	sync.Mutex
	of map[string]slowPattern
}{of: map[string]slowPattern{}}

type slowPattern struct {
	took time.Duration
	last time.Time
}

// patternTail is what of a backtracking pattern its cost is kept under: the
// expression after its provider, which is the same work whichever provider
// a shared group's pattern is tried as (WithPatterns).
func patternTail(re string) string {
	if _, tail, ok := strings.Cut(re, "/"); ok {
		return tail
	}
	return re
}

// patternGivenUp is whether the pattern of tail took more than it may.
func patternGivenUp(tail string, now time.Time) bool {
	slowPatterns.Lock()
	defer slowPatterns.Unlock()
	s, ok := slowPatterns.of[tail]
	return ok && s.took > patternBudget && now.Sub(s.last) < patternAgain
}

// patternTook adds a slow match of the pattern of tail to what it took, and
// forgets those not slow for a while.
func patternTook(tail string, took time.Duration, now time.Time) {
	slowPatterns.Lock()
	defer slowPatterns.Unlock()
	for t, s := range slowPatterns.of {
		if now.Sub(s.last) >= patternAgain {
			delete(slowPatterns.of, t)
		}
	}
	s := slowPatterns.of[tail]
	slowPatterns.of[tail] = slowPattern{took: s.took + took, last: now}
}

// PatternTooSlow is whether magpie gave up on pattern p, which matches
// nothing for now: it took far longer over a model's id than a pattern
// does.
func PatternTooSlow(p string) bool {
	re, ok := strings.CutPrefix(patternScopeOf(p), RegexpPrefix)
	return ok && patternGivenUp(patternTail(re), time.Now())
}

// patternScopeOf is pattern p without its "free:" and "magpie/", as
// CleanPattern reads it.
func patternScopeOf(p string) string {
	p = strings.TrimPrefix(strings.TrimSpace(p), "magpie/")
	if scope, ok := strings.CutPrefix(p, FreePrefix); ok {
		p = strings.TrimPrefix(strings.TrimSpace(scope), "magpie/")
	}
	return p
}

const (
	// maxSharedWork is what a shared group's patterns may take in all, and
	// what its rules' regular expressions may, in steps over one character:
	// a glob's are about a quarter of its length, a regular expression's
	// are its program's instructions, some 10 ns each.
	// "re:^(openai|anthropic)/(gpt-5.*|claude-.*)$" is about 50,
	// "^.{0,500}$" a thousand. A rule's are over a request's whole text, on
	// every request: sixty ".{0,999}" took minutes over an agent's system
	// prompt.
	maxSharedWork = 2048
	// backtrackWork is what one that only backtracking reads counts, on top
	// of its length: how long it takes can't be told from it.
	backtrackWork = 256
)

// regexpWork is how many instructions the program of re has, more than
// maxSharedWork for one it doesn't look at as it is longer than that; ok is
// false for one Go's regexp can't read. A few characters can be a long
// program: ".{0,999}" is two thousand.
func regexpWork(re string) (n int, ok bool) {
	if len(re) > maxSharedWork {
		return maxSharedWork + 1, true
	}
	x, err := syntax.Parse(re, syntax.Perl)
	if err != nil {
		return 0, false
	}
	prog, err := syntax.Compile(x.Simplify())
	if err != nil {
		return 0, false
	}
	return len(prog.Inst), true
}

// patternWork is what pattern p counts of maxSharedWork.
func patternWork(p string) int {
	p = patternScopeOf(p)
	re, ok := strings.CutPrefix(p, RegexpPrefix)
	if !ok {
		return len(p)/4 + 1
	}
	if n, ok := regexpWork(re); ok {
		return n
	}
	return backtrackWork + len(re)
}

// onlyBacktracking is whether p is a pattern Go's regexp can't read.
func onlyBacktracking(p string) bool {
	re, ok := strings.CutPrefix(patternScopeOf(p), RegexpPrefix)
	if !ok {
		return false
	}
	_, ok = regexpWork(re)
	return !ok
}

// sharedWork refuses a shared group whose patterns, or whose rules' regular
// expressions, would hold up every read of the groups or every request
// through it.
func sharedWork(g Group) error {
	_, match := ownMembers(g)
	n, seen := 0, map[string]bool{}
	for _, p := range match {
		if seen[p] {
			continue
		}
		seen[p] = true
		if n += patternWork(p); n > maxSharedWork {
			return errors.New("its patterns would take too long to match")
		}
	}
	n = 0
	for _, r := range g.Rules {
		for _, c := range r.Where {
			if !strings.EqualFold(strings.TrimSpace(c.Op), "matches") {
				continue
			}
			w, _ := regexpWork(c.Value)
			if n += w; n > maxSharedWork {
				return errors.New("its rules' regular expressions would take too long to match")
			}
		}
	}
	return nil
}
