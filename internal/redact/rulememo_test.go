package redact

import (
	"strings"
	"testing"
	"time"
)

func resetRuleMemo() {
	ruleMemo.Lock()
	ruleMemo.cur, ruleMemo.old = ruleGen{}, ruleGen{}
	ruleMemo.Unlock()
}

// TestRulesRunOnceAText: a history masked for a vendor again on the next
// turn has the rules run only over what it did not have before (#4353),
// and comes out as it did.
func TestRulesRunOnceAText(t *testing.T) {
	Forget()
	resetRuleMemo()
	o := Options{Secrets: true, Personal: true, Route: "codex"}
	first := codexHistory(40)
	want, _ := MaskJSON(first, o)
	runs := ruleRuns.Load()
	next := codexHistory(41)
	got, _ := MaskJSON(next, o)
	// the new turn's own, short and long: what was asked, and its tool's
	// output (the command is the one before's)
	if n := ruleRuns.Load() - runs; n != 2 {
		t.Fatalf("the rules ran over %d texts for one new turn", n)
	}
	runs = ruleRuns.Load()
	if again, _ := MaskJSON(next, o); string(again) != string(got) || ruleRuns.Load() != runs {
		t.Fatalf("the same turn again had the rules run over %d texts", ruleRuns.Load()-runs)
	}
	if !strings.HasPrefix(string(got), string(want[:len(want)-len(`],"stream":true}`)])) {
		t.Fatal("the history masked again is not what it was")
	}
	Forget()
	resetRuleMemo()
	if again, _ := MaskJSON(next, o); string(again) != string(got) {
		t.Fatal("remembered and fresh rule finds differ")
	}
}

// TestRuleMemoKeysWhatTheRulesRead: what the rules found is not taken for
// a text read under other options, the user's own rules or another day.
func TestRuleMemoKeysWhatTheRulesRead(t *testing.T) {
	defer func(c func() time.Time) { dateClock = c }(dateClock)
	dateClock = func() time.Time { return time.Date(2026, 10, 24, 9, 30, 0, 0, time.Local) }
	resetRuleMemo()
	text := strings.Repeat("filler words with nothing in them ", 8) + "DOB: 03/05/1990, mail rkato@quill.dev, token ACME-7f3k9q2w8e4r6t1y"
	mine := []Rule{{Kind: "ACME", Prefix: "ACME-", Regex: `ACME-[0-9a-z]{16}`}}
	kinds := func(o Options) string {
		var out []string
		for _, sp := range ruleSpans(text, o) {
			out = append(out, sp.kind)
		}
		return strings.Join(out, ",")
	}
	secrets := kinds(Options{Secrets: true})
	all := kinds(Options{Secrets: true, Personal: true})
	if secrets == all {
		t.Fatalf("personal data on finds what secrets alone do: %q", all)
	}
	if got := kinds(Options{Secrets: true}); got != secrets {
		t.Fatalf("the same options found %q, then %q", secrets, got)
	}
	if got := kinds(Options{Secrets: true, Rules: mine}); !strings.Contains(got, "ACME") {
		t.Fatalf("the user's own rule went unread: %q", got)
	}
	off := kinds(Options{Secrets: true, Personal: true, Kinds: map[string]bool{"birthday": false}})
	if strings.Contains(off, "BIRTHDAY") || !strings.Contains(all, "BIRTHDAY") {
		t.Fatalf("birthdays turned off still found (%q; with them on %q)", off, all)
	}
	// the day after the date: no birthday, a date an agent runs on
	dateClock = func() time.Time { return time.Date(1990, 3, 6, 9, 30, 0, 0, time.Local) }
	if got := kinds(Options{Secrets: true, Personal: true}); strings.Contains(got, "BIRTHDAY") {
		t.Fatalf("a date of yesterday found as a birthday, as it was 36 years on: %q", got)
	}
}

// A text the rules found something in keeps its own places, beside many
// they found nothing in, past the turnover too.
func TestRuleGenKeepsPlaces(t *testing.T) {
	resetRuleMemo()
	defer resetRuleMemo()
	key := func(i int) (k ruleKey) {
		k[0], k[1], k[2] = byte(i), byte(i>>8), byte(i>>16)
		return k
	}
	places := func(i int) []span {
		if i%7 != 0 {
			return nil
		}
		return []span{{start: i, end: i + 1, kind: "EMAIL"}}
	}
	ruleMemo.Lock()
	defer ruleMemo.Unlock()
	const n = ruleMemoEntries + 500
	for i := range n {
		ruleAdd(key(i), places(i))
	}
	ruleAdd(key(n-1), []span{{start: 1, end: 2, kind: "PHONE"}}) // a second look at once
	if got := ruleMemo.cur.texts.len(); got != 500 {
		t.Fatalf("the newer generation holds %d texts, want 500", got)
	}
	if last := ruleMemo.old.texts.last; last != nil {
		t.Errorf("the older generation keeps a map of %d texts", len(last))
	}
	for i := range n - 1 {
		g := &ruleMemo.old
		if i >= ruleMemoEntries {
			g = &ruleMemo.cur
		}
		got, ok := g.get(key(i))
		if want := places(i); !ok || !sameSpans(got, want) {
			t.Fatalf("text %d: %v (%v), want %v", i, got, ok, want)
		}
	}
	if got, _ := ruleMemo.cur.get(key(n - 1)); len(got) != 1 || got[0].kind != "PHONE" {
		t.Errorf("the second look left %v", got)
	}
	if _, ok := ruleMemo.cur.get(key(n + 1)); ok {
		t.Error("a text never seen is known")
	}
}

// A text still sent when the generations turn over is not read again, and
// is held by the newer from then on.
func TestRuleMemoKeepsWhatIsInUse(t *testing.T) {
	resetRuleMemo()
	defer resetRuleMemo()
	o := Options{Secrets: true, Personal: true}
	const s = "mail rkato@quill.dev"
	want := ruleSpans(s, o)
	if len(want) != 1 {
		t.Fatalf("the address was not found: %v", want)
	}
	for turn := range 3 {
		ruleMemo.Lock()
		ruleMemo.old, ruleMemo.cur = ruleMemo.cur, ruleGen{}
		ruleMemo.Unlock()
		runs := ruleRuns.Load()
		got := ruleSpans(s, o)
		if n := ruleRuns.Load() - runs; n != 0 || !sameSpans(got, want) {
			t.Fatalf("turnover %d: %v after %d runs, want %v after none", turn, got, n, want)
		}
	}
}
