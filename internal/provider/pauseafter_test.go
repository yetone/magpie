package provider

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// work is IsaacInJoy's rule (on X): 08:30 to 17:30, 100M tokens.
func work(zone string) Rule {
	return Rule{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 100e6}, Time: &TimeWindow{From: "08:30", To: "17:30", Zone: zone}}
}

// An amount is a pause's, of a count that can be; a pause with one needs
// no hours, and the hours of every day are kept only as the clock whose
// day it is.
func TestCleanPauseAfter(t *testing.T) {
	clean := func(r Rule) (Rule, error) {
		rs, err := cleanRules([]Rule{r}, []string{"a/x"})
		if err != nil {
			return r, err
		}
		return rs[0], nil
	}
	for _, r := range []Rule{
		work("Asia/Shanghai"),
		{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 1}},
		{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: MaxBudgetTokens, CacheReads: true}, Agents: []string{"codex"}},
		{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 5}, Time: &TimeWindow{From: "00:00", To: "00:00", Zone: "Asia/Tokyo"}},
	} {
		got, err := clean(r)
		if err != nil || got.After == nil || *got.After != *r.After {
			t.Errorf("%+v: %+v %v", r, got, err)
		}
		if r.Time != nil && (got.Time == nil || got.Time.Zone != r.Time.Zone) {
			t.Errorf("%+v lost its clock: %+v", r, got.Time)
		}
	}
	if got, err := clean(Rule{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 5}, Time: &TimeWindow{From: "00:00", To: "00:00"}}); err != nil || got.Time != nil {
		t.Errorf("a whole day on this computer's clock is no hours: %+v %v", got.Time, err)
	}
	for _, r := range []Rule{
		{Use: "a/x", Pause: true, After: &PauseAfter{}},
		{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: -1}},
		{Use: "a/x", Pause: true, After: &PauseAfter{Tokens: MaxBudgetTokens + 1}},
		{Use: "a/x", After: &PauseAfter{Tokens: 5}, Agents: []string{"codex"}}, // sends to it
		{Use: "a/x", Pause: true, Time: &TimeWindow{From: "00:00", To: "00:00"}},
	} {
		if _, err := clean(r); err == nil {
			t.Errorf("%+v %+v saved", r, r.After)
		}
	}
	// what the caller keeps isn't what was saved
	r := work("")
	got, _ := clean(r)
	r.After.Tokens = 1
	if got.After.Tokens != 100e6 {
		t.Error("the rule saved shares its amount with the one given")
	}
}

// Kept with its conditions inside the amount, and read back the same; one
// a page sends with them beside it is read too, and any other rule is
// written as it always was.
func TestPauseAfterOnDisk(t *testing.T) {
	r := work("Asia/Shanghai")
	r.After.CacheReads = true
	r.Agents, r.Folders, r.ExceptFolders = []string{"codex"}, []string{"/w"}, []string{"/w/x"}
	r.Where = []Cond{{Field: "agent", Op: "is", Value: "codex"}}
	b, err := json.Marshal([]Rule{r})
	if err != nil {
		t.Fatal(err)
	}
	var top []map[string]any
	if json.Unmarshal(b, &top); len(top) != 1 || len(top[0]) != 3 || top[0]["use"] != "a/x" || top[0]["pause"] != true || top[0]["after"] == nil {
		t.Fatalf("%s", b)
	}
	var back []Rule
	if err := json.Unmarshal(b, &back); err != nil || len(back) != 1 {
		t.Fatal(err, back)
	}
	if a, b := fmt.Sprintf("%+v %+v %+v", plainOf(r), *r.After, *r.Time), fmt.Sprintf("%+v %+v %+v", plainOf(back[0]), *back[0].After, *back[0].Time); a != b {
		t.Fatalf("back as\n%s\nnot\n%s", b, a)
	}
	var beside Rule
	if err := json.Unmarshal([]byte(`{"use":"a/x","pause":true,"after":{"tokens":100000000},"time":{"from":"08:30","to":"17:30"},"agents":["codex"]}`), &beside); err != nil ||
		beside.After == nil || beside.After.Tokens != 100e6 || beside.Time == nil || beside.Time.From != "08:30" || len(beside.Agents) != 1 {
		t.Fatalf("%+v %v", beside, err)
	}
	plain := Rule{Use: "a/x", Pause: true, Time: &TimeWindow{From: "08:30", To: "17:30"}}
	b, _ = json.Marshal(plain)
	if want := `{"use":"a/x","time":{"from":"08:30","to":"17:30"},"pause":true}`; string(b) != want {
		t.Fatalf("%s, not %s", b, want)
	}
	if err := json.Unmarshal([]byte(`{"use":"a/x","pause":true,"after":{"tokens":"many"}}`), &beside); err == nil {
		t.Error("an amount that is no number read")
	}
}

func plainOf(r Rule) Rule { r.After, r.Time = nil, nil; return r }

// A magpie from before amounts, reading the file on another computer or
// after a downgrade, ignores the rule: it neither keeps the model out all
// through its hours nor sends anything to it. The readers are copies of
// what they did: the first that had pauses (c98160c045), and the last
// before amounts (5de298f3de).
func TestPauseAfterReadByOlderMagpies(t *testing.T) {
	type oldRule struct {
		Use           string      `json:"use"`
		Pause         bool        `json:"pause"`
		Time          *TimeWindow `json:"time"`
		Agents        []string    `json:"agents"`
		Folders       []string    `json:"folders"`
		ExceptFolders []string    `json:"exceptFolders"`
		Where         []Cond      `json:"where"`
	}
	readers := map[string]func(oldRule) bool{ // whether it pauses at some time, for some agent
		"first": func(r oldRule) bool { return r.Pause && !(r.Time == nil && len(r.Agents) == 0) },
		"last": func(r oldRule) bool {
			return r.Pause && !(r.Time == nil && len(r.Agents) == 0 && len(r.Where) == 0 && len(r.Folders) == 0 && len(r.ExceptFolders) == 0)
		},
	}
	full := work("Asia/Shanghai")
	full.Agents, full.Folders, full.ExceptFolders = []string{"codex"}, []string{"/w"}, []string{"/w/x"}
	full.Where = []Cond{{Field: "agent", Op: "is", Value: "codex"}}
	for _, r := range []Rule{work(""), full, {Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 5}}} {
		b, _ := json.Marshal(r)
		var o oldRule
		if err := json.Unmarshal(b, &o); err != nil {
			t.Fatal(err)
		}
		for name, pauses := range readers {
			if pauses(o) {
				t.Errorf("the %s reader pauses the model by %s", name, b)
			}
		}
		if !o.Pause {
			t.Errorf("%s reads as a rule that sends to the model", b)
		}
	}
	// a plain pause still reads as one there
	b, _ := json.Marshal(Rule{Use: "a/x", Pause: true, Time: &TimeWindow{From: "08:30", To: "17:30"}})
	var o oldRule
	json.Unmarshal(b, &o)
	for name, pauses := range readers {
		if !pauses(o) {
			t.Errorf("the %s reader doesn't pause by %s", name, b)
		}
	}
}

// The hours an amount counts in: fresh each day, past midnight those that
// began the day before, on the window's own clock.
func TestTimeWindowSpan(t *testing.T) {
	name, loc := farZone(t)
	wall := func(day, hour, min int) time.Time { return time.Date(2026, 9, 27+day, hour, min, 0, 0, loc) }
	for _, c := range []struct {
		w                    TimeWindow
		at, start, end, next time.Time
	}{
		{TimeWindow{From: "08:30", To: "17:30"}, wall(2, 8, 30), wall(2, 8, 30), wall(2, 17, 30), wall(3, 8, 30)},
		{TimeWindow{From: "08:30", To: "17:30"}, wall(2, 17, 29), wall(2, 8, 30), wall(2, 17, 30), wall(3, 8, 30)},
		{TimeWindow{From: "22:00", To: "06:00"}, wall(2, 23, 0), wall(2, 22, 0), wall(3, 6, 0), wall(3, 22, 0)},
		{TimeWindow{From: "22:00", To: "06:00"}, wall(3, 5, 59), wall(2, 22, 0), wall(3, 6, 0), wall(3, 22, 0)},
		{TimeWindow{From: "22:00", To: "06:00", Days: []string{"fri"}}, wall(6, 3, 0), wall(5, 22, 0), wall(6, 6, 0), wall(12, 22, 0)},
		{TimeWindow{From: "08:30", To: "17:30", Days: []string{"mon", "fri"}}, wall(1, 9, 0), wall(1, 8, 30), wall(1, 17, 30), wall(5, 8, 30)},
		{TimeWindow{From: "00:00", To: "00:00"}, wall(2, 0, 0), wall(2, 0, 0), wall(3, 0, 0), wall(3, 0, 0)},
		{TimeWindow{From: "00:00", To: "00:00"}, wall(2, 23, 59), wall(2, 0, 0), wall(3, 0, 0), wall(3, 0, 0)},
	} {
		c.w.Zone = name
		start, end, next, ok := c.w.Span(c.at.UTC())
		if !ok || !start.Equal(c.start) || !end.Equal(c.end) || !next.Equal(c.next) {
			t.Errorf("%s at %s: %v %s to %s, then %s; want %s to %s, then %s", c.w.Text(), c.at, ok, start, end, next, c.start, c.end, c.next)
		}
	}
	for _, at := range []time.Time{wall(2, 8, 29), wall(2, 17, 30), {}} {
		if _, _, _, ok := (TimeWindow{From: "08:30", To: "17:30", Zone: name}).Span(at); ok {
			t.Errorf("%s is in no hours", at)
		}
	}
}

// Over a day the clock is put on or back, midnight's and half an hour's
// too, every moment in the hours is between their start and end, and the
// start is one for them all.
func TestTimeWindowSpanAsTheClockChanges(t *testing.T) {
	for _, c := range []struct {
		zone string
		day  time.Time // the day before the change
	}{
		{"America/New_York", time.Date(2026, 3, 7, 0, 0, 0, 0, time.UTC)},   // 02:00 on to 03:00
		{"America/New_York", time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)}, // 02:00 back to 01:00
		{"America/Sao_Paulo", time.Date(2018, 11, 3, 0, 0, 0, 0, time.UTC)}, // 00:00 on to 01:00
		{"America/Sao_Paulo", time.Date(2018, 2, 16, 0, 0, 0, 0, time.UTC)}, // 00:00 back to 23:00
		{"Australia/Lord_Howe", time.Date(2026, 4, 4, 0, 0, 0, 0, time.UTC)},
		{"Australia/Lord_Howe", time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)},
	} {
		if _, err := time.LoadLocation(c.zone); err != nil {
			t.Fatal(err)
		}
		for _, w := range []TimeWindow{
			{From: "00:00", To: "00:00"}, {From: "08:30", To: "17:30"}, {From: "02:30", To: "17:30"}, {From: "01:30", To: "02:30"},
			{From: "22:00", To: "02:30"}, {From: "22:00", To: "01:30"}, {From: "23:30", To: "00:30"}, {From: "00:30", To: "12:00"},
		} {
			w.Zone = c.zone
			var start, end time.Time
			held := 0
			for at := c.day; at.Before(c.day.Add(96 * time.Hour)); at = at.Add(5 * time.Minute) {
				s, e, n, ok := w.Span(at)
				if ok != w.Holds(at) {
					t.Fatalf("%s at %s: in its hours %v, holds %v", w.Text(), at, ok, w.Holds(at))
				}
				if !ok {
					continue
				}
				held++
				if s.After(at) || !e.After(at) || n.Before(e) || e.Sub(s) > 26*time.Hour {
					t.Fatalf("%s at %s: %s to %s, then %s", w.Text(), at, s, e, n)
				}
				if at.Before(end) && !s.Equal(start) {
					t.Fatalf("%s at %s: begun at %s, and just before at %s", w.Text(), at, s, start)
				}
				start, end = s, e
			}
			if held == 0 {
				t.Errorf("%s never held", w.Text())
			}
		}
	}
}

// Typed: after=, with hours, days or agents or without, read back the
// same, on this computer's clock unless it says; and only of a pause.
func TestParsePauseAfter(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	g := Group{ID: "g", Members: []string{"zhipu/glm-5.3", "kimi/k3"}}
	for line, want := range map[string]string{
		"pause=glm-5.3 time=08:30-17:30 after=100m":                          "pause=zhipu/glm-5.3 after=100m time=08:30-17:30 tz=Asia/Tokyo",
		"pause=glm-5.3 after=1.5m cache-reads":                               "pause=zhipu/glm-5.3 after=1500k cache-reads tz=Asia/Tokyo",
		"pause=glm-5.3 after=100000000 cache-reads=no agents=codex":          "pause=zhipu/glm-5.3 after=100m agents=codex tz=Asia/Tokyo",
		"pause=glm-5.3 after=2m tz=Europe/Berlin":                            "pause=zhipu/glm-5.3 after=2m tz=Europe/Berlin",
		"pause=glm-5.3 after=2m time=22:00-06:00 days=mon-fri tz=Asia/Seoul": "pause=zhipu/glm-5.3 after=2m time=22:00-06:00 days=mon-fri tz=Asia/Seoul",
	} {
		for _, l := range []string{line, want} { // and what it says is read back the same
			r, _, _, err := ParseRule(g, RuleWords(l))
			if err != nil {
				t.Errorf("%s: %v", l, err)
				continue
			}
			r.InZoneHere()
			rs, err := cleanRules([]Rule{r}, g.Members)
			if err != nil {
				t.Errorf("%s: %v", l, err)
				continue
			}
			if got := rs[0].Line(); !sameWords(got, want) {
				t.Errorf("%s\nsays %s\nnot  %s", l, got, want)
			}
		}
	}
	for _, bad := range []string{
		"use=glm-5.3 agents=codex after=100m", // sends to it
		"pause=glm-5.3 after=0", "pause=glm-5.3 after=-5", "pause=glm-5.3 after=lots", "pause=glm-5.3 after=", "pause=glm-5.3 after",
		"pause=glm-5.3 after=99999999999m",
		"pause=glm-5.3 time=09:00-10:00 cache-reads", // of no amount
		"pause=glm-5.3 after=100m cache-reads=maybe",
		"pause=glm-5.3 after=100m tokens=200k",
		"pause=glm-5.3 tz=Asia/Tokyo",
	} {
		if r, _, _, err := ParseRule(g, RuleWords(bad)); err == nil {
			t.Errorf("%s parsed as %+v", bad, r)
		}
	}
}

func sameWords(a, b string) bool {
	x, y := strings.Fields(a), strings.Fields(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// What a rule with an amount says of itself.
func TestPauseAfterConditions(t *testing.T) {
	for want, r := range map[string]Rule{
		"08:30–17:30|after 100M tokens": work(""),
		"after 100M tokens a day":       {Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 100e6}},
		"with cache reads":              {Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 100e6, CacheReads: true}},
		"Asia/Tokyo":                    {Use: "a/x", Pause: true, After: &PauseAfter{Tokens: 5}, Time: &TimeWindow{From: "00:00", To: "00:00", Zone: "Asia/Tokyo"}},
	} {
		got := strings.Join(r.Conditions(), "|")
		for _, w := range strings.Split(want, "|") {
			if !strings.Contains(got, w) && !strings.Contains(got, strings.ReplaceAll(w, "–", "-")) {
				t.Errorf("%q doesn't say %q", got, w)
			}
		}
	}
}

// A model stays in until its amount is gone, and carries the amount to be
// looked at again; gone, it is out until the hours end, with what was used
// said; not known, it is out for a minute.
func TestPausedOutByAmount(t *testing.T) {
	sub := Group{ID: "cheap", Members: []string{"c/m", "d/m"}}
	ms := []Member{
		{ID: "a/x", Path: []string{"a/x"}, Provider: Provider{ID: "a"}, Model: "x", Effort: "high"},
		{ID: "group/cheap", Path: []string{"group/cheap", "c/m"}, Via: []Group{sub}, Provider: Provider{ID: "c"}, Model: "m"},
		{ID: "group/cheap", Path: []string{"group/cheap", "d/m"}, Via: []Group{sub}, Provider: Provider{ID: "d"}, Model: "m"},
	}
	used := map[ModelRef]int64{}
	unread := ""
	asked := 0
	judge := func(a PauseAmount) (u AmountUse) {
		asked++
		if !a.Start.Equal(at(2, 8, 30)) || !a.End.Equal(at(2, 17, 30)) || !a.Next.Equal(at(3, 8, 30)) {
			t.Errorf("asked of %s to %s, then %s", a.Start, a.End, a.Next)
		}
		for _, m := range a.Models {
			u.Used += used[m]
		}
		u.Unread = unread
		return u
	}
	g := Group{ID: "top", Rules: []Rule{work("")}}
	at10 := at(2, 10, 0)
	kept, paused := PausedOut(g, ms, "codex", "", at10, judge)
	if len(kept) != 3 || len(paused) != 0 || len(kept[0].Amounts) != 1 || kept[0].Amounts[0].Tokens != 100e6 || len(kept[1].Amounts) != 0 {
		t.Fatalf("%+v %+v", kept, paused)
	}
	if ms[0].Amounts != nil {
		t.Error("the members given were written to")
	}
	used[ModelRef{"a", "x"}] = 100e6
	kept, paused = PausedOut(g, ms, "codex", "", at10, judge)
	if len(kept) != 2 || len(paused) != 1 || paused[0].Member != "a/x:high" || paused[0].Rule != 1 || paused[0].After == nil ||
		paused[0].After.Used != 100e6 || paused[0].After.Tokens != 100e6 || !paused[0].After.Until.Equal(at(2, 17, 30)) {
		t.Fatalf("%+v %+v", kept, paused)
	}
	// outside the hours, and of a time whose use isn't known, nobody asks
	asked = 0
	if kept, paused = PausedOut(g, ms, "codex", "", at(2, 17, 30), judge); len(kept) != 3 || len(paused) != 0 || asked != 0 {
		t.Fatalf("%+v, asked %d times", paused, asked)
	}
	if kept, paused = PausedOut(g, ms, "codex", "", at10, nil); len(kept) != 3 || len(paused) != 0 {
		t.Fatalf("%+v", paused)
	}
	// a group in the group is one amount for its models together
	g.Rules[0].Use = "group/cheap"
	used = map[ModelRef]int64{{"c", "m"}: 60e6, {"d", "m"}: 39e6}
	if kept, _ = PausedOut(g, ms, "codex", "", at10, judge); len(kept) != 3 || len(kept[1].Amounts) != 1 || len(kept[1].Amounts[0].Models) != 2 {
		t.Fatalf("%+v", kept)
	}
	used[ModelRef{"d", "m"}] = 40e6
	if kept, paused = PausedOut(g, ms, "codex", "", at10, judge); len(kept) != 1 || len(paused) != 2 {
		t.Fatalf("%+v", kept)
	}
	// unknown is never nothing
	used, unread = nil, "the log can't be read"
	kept, paused = PausedOut(g, ms, "codex", "", at10, judge)
	if len(kept) != 1 || len(paused) != 2 || paused[0].After.Unread != unread || !paused[0].After.Until.Equal(at10.Add(AmountUnreadRetry)) {
		t.Fatalf("%+v %+v", kept, paused)
	}
	// the hours end before the minute does
	if _, paused = PausedOut(g, ms, "codex", "", at(2, 17, 30).Add(-10*time.Second), judge); len(paused) != 2 || !paused[0].After.Until.Equal(at(2, 17, 30)) {
		t.Fatalf("%+v", paused)
	}
}
