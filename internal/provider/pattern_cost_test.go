package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// endless backtracks without end on any id it doesn't match.
const endless = "re:(?!x)(.*)*(.*)*(.*)*!"

// servingMany serves n models at pid.
func servingMany(pid string, n int) Provider {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("some-models-long-name-%d", i)
	}
	return serving(pid, ids...)
}

func forgetSlow(t *testing.T) {
	t.Helper()
	clear := func() {
		slowPatterns.Lock()
		slowPatterns.of = map[string]slowPattern{}
		slowPatterns.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

func sharedText(t *testing.T, g Group) string {
	t.Helper()
	b, err := json.Marshal(SharedGroup{Magpie: "routing-group", Version: 1, Group: g})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// One pattern written to backtrack without end took its time-out on each
// model there is, so each read of the groups took minutes. It is given up
// on, and the group's other patterns match as ever.
func TestEndlessPatternIsGivenUpOn(t *testing.T) {
	forgetSlow(t)
	shareHome(t, servingMany("here", 150))
	g := Group{ID: "g", Name: "G", Match: []string{endless, "here/*-7"}}
	at := time.Now()
	got := withMatches(providerEntries(), g)
	if d := time.Since(at); d > 8*time.Second {
		t.Fatalf("150 models took %v", d)
	}
	if len(got.Matched) != 1 {
		t.Errorf("matched %q, want here/some-models-long-name-7", got.Matched)
	}
	if !PatternTooSlow(endless) || PatternTooSlow("here/*-7") || PatternTooSlow("re:(?!.*flash).*glm.*") {
		t.Error("which was given up on is told wrong")
	}
}

// A computer that is busy, or was asleep, makes a match look slow: a
// pattern isn't given up on for it, however often it happens.
func TestStalledMatchIsNotThePatterns(t *testing.T) {
	forgetSlow(t)
	n := 0
	b := backtracking{tail: "stalled", match: func(string) (bool, error) {
		if n++; n%2 == 1 {
			time.Sleep(20 * time.Millisecond)
			return false, errors.New("timed out")
		}
		return true, nil
	}}
	for i := range 40 {
		if !b.MatchString("a/m") {
			t.Fatalf("given up on at try %d", i)
		}
	}
}

// What a pattern took is forgotten once it wasn't slow for a while, and one
// given up on is tried again then.
func TestSlowPatternIsTriedAgain(t *testing.T) {
	forgetSlow(t)
	now := time.Now()
	patternTook("p", patternBudget+1, now)
	if !patternGivenUp("p", now) || patternGivenUp("q", now) {
		t.Fatal("not given up on")
	}
	if patternGivenUp("p", now.Add(patternAgain)) {
		t.Error("never tried again")
	}
	for i := range 20 {
		patternTook("rare", patternBudget/2, now.Add(time.Duration(i)*patternAgain))
	}
	if patternGivenUp("rare", now.Add(19*patternAgain)) {
		t.Error("slow once in a while added up")
	}
}

// A shared group whose patterns or conditions take too much work is turned
// away as it is read, by hand or by itself (a newer version of one), and a
// card of the gallery isn't counted for it.
func TestSharedGroupWithEndlessWork(t *testing.T) {
	forgetSlow(t)
	shareHome(t, servingMany("custom", 60))
	big := strings.Repeat(".{0,999}", 40)
	matches := func(v string) []Rule {
		return []Rule{{Use: "custom/some-models-long-name-1", Where: []Cond{{Field: "message", Op: "matches", Value: v}}}}
	}
	for name, g := range map[string]Group{
		"a program of 40000":     {Match: []string{"re:custom/" + big}},
		"one of the free":        {Match: []string{"free:re:custom/" + big}},
		"as a member":            {Members: []string{"re:custom/" + big}},
		"one after magpie/":      {Match: []string{"magpie/re:custom/" + big}},
		"nested without end":     {Match: []string{"re:" + strings.Repeat("(", 100_000) + strings.Repeat(")", 100_000)}},
		"many that backtrack":    {Match: strings.Fields("re:(?!a)x re:(?!b)x re:(?!c)x re:(?!d)x re:(?!e)x re:(?!f)x re:(?!g)x re:(?!h)x")},
		"a condition of 40000":   {Members: []string{"custom/some-models-long-name-1"}, Rules: matches(big)},
		"a condition, by /…/":    {Members: []string{"custom/some-models-long-name-1"}, Rules: matches("/" + big + "/")},
		"conditions, all in all": {Members: []string{"custom/some-models-long-name-1"}, Rules: append(matches(".{0,900}a"), matches(".{0,900}b")...)},
	} {
		g.ID, g.Name = "g", "G"
		_, err := ReadShared(sharedText(t, g))
		var se *ShareError
		if !errors.As(err, &se) || se.Why != "unreadable" {
			t.Errorf("%s: %v", name, err)
		}
		// nor is it saved for a caller that read it some other way
		se = nil
		if _, err := ImportShared(SharedGroup{Magpie: ShareMark, Version: 1, Group: g}, nil, false); !errors.As(err, &se) || se.Why != "unreadable" {
			t.Errorf("%s, imported: %v", name, err)
		}
		if here, of := SharedHere(g, nil); here != 0 || of != 0 {
			t.Errorf("%s: counted %d of %d", name, here, of)
		}
	}
	at := time.Now()
	if here, of := SharedHere(Group{Match: []string{endless, "custom/*"}}, nil); here != 0 || of != 0 {
		t.Errorf("counted %d of %d", here, of)
	}
	if d := time.Since(at); d > time.Second {
		t.Errorf("a card took %v", d)
	}
	// it may be imported: a lookahead is a pattern like any other
	s, err := ReadShared(sharedText(t, Group{ID: "g", Name: "G", Match: []string{endless, "custom/*"}}))
	if err != nil {
		t.Fatal(err)
	}
	at = time.Now()
	if _, err := ImportShared(s, nil, false); err != nil {
		t.Fatal(err)
	}
	if n := len(sharedAt(t, "g").Matched); n != 60 {
		t.Errorf("matches %d models, want 60", n)
	}
	if d := time.Since(at); d > 8*time.Second {
		t.Errorf("importing it took %v", d)
	}
}

// What people write is read as before.
func TestSharedGroupsPeopleWrite(t *testing.T) {
	forgetSlow(t)
	shareHome(t, serving("custom", "glm-5.1", "glm-5-flash", "gpt-5.6"))
	g := Group{ID: "g", Name: "G", Match: []string{
		"custom/*", "free:*", "*claude*opus*", "re:(?!.*flash).*glm.*", "re:.*(?<!-air)", "re:(?!.*(mini|nano)).*gpt-5.*",
		"re:^(openai|anthropic|custom)/(gpt-5.*|claude-.*)$", "re:.*/(glm|kimi|qwen|deepseek|minimax)-[0-9.]+(-(pro|max|plus|turbo))?",
	}, Rules: []Rule{{Use: "custom/glm-5.1", Where: []Cond{
		{Field: "message", Op: "matches", Value: `\b(fix|bug|error|traceback|panic|exception)\b`},
		{Field: "last", Op: "matches", Value: `^[\s\S]{0,300}$`},
		{Field: "system", Op: "matches", Value: `(翻译|translate).{0,40}(中文|chinese)`},
	}}}}
	s, err := ReadShared(sharedText(t, g))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Group.Match) != len(g.Match) || len(s.Group.Rules) != 1 {
		t.Errorf("read as %+v", s.Group)
	}
	if here, of := SharedHere(Group{Match: []string{"re:custom/(glm|gpt)-.*"}}, nil); here != 1 || of != 1 {
		t.Errorf("a card counts %d of %d, want 1 of 1", here, of)
	}
}

// A rule's regular expression is matched against a request's whole text on
// every request: one with a program of a hundred thousand instructions is
// given up on, holding for nothing, and an ordinary one reads a text of any
// length to its end.
func TestRulesPatternOverALongText(t *testing.T) {
	prompt := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 4000)
	was := condLongest
	t.Cleanup(func() { condLongest = was })
	condLongest = 300 * time.Millisecond
	at := time.Now()
	if (Cond{"system", "matches", strings.Repeat(".{0,999}", 60) + "!"}).Holds(RuleRequest{System: []string{prompt}}) {
		t.Error("a pattern with no match in the text holds")
	}
	if d := time.Since(at); d > 20*time.Second {
		t.Errorf("one request's rule took %v", d)
	}
	condLongest = 0
	if (Cond{"message", "matches", strings.Repeat("(a|.)?", 60) + `[\s\S]*$`}).Holds(RuleRequest{Message: strings.Repeat(prompt, 10)}) {
		t.Error("a pattern cut short holds")
	}
	condLongest = 10 * time.Minute
	long := strings.Repeat(prompt, 20) + "ticket ÅB-42"
	for p, want := range map[string]bool{`\bticket åb-\d+$`: true, `(ticket|issue) (bug|fix|åb)-(1|2|3)[0-9]?$`: false} {
		x, err := condRe(p)
		if err != nil {
			t.Fatal(err)
		}
		x = &condPattern{re: x.re, work: condSteps}
		if x.MatchString(long) != want || x.re.MatchString(long) != want {
			t.Errorf("%s over a long text: %v, want %v", p, !want, want)
		}
	}
}
