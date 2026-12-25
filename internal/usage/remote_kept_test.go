package usage

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const studioID = "bbbb0000bbbb0000"

// told is what the Studio answers for one day: a call a minute from
// minute from of noon on, each of as many tokens as it is minutes past.
func told(noon time.Time, from, to int) RemoteAnswer {
	day := noon.Format(time.DateOnly)
	d := RemoteDay{Day: day}
	for i := from; i <= to; i++ {
		cost := 1.0
		d.Calls = append(d.Calls, RemoteCall{Time: noon.Add(time.Duration(i) * time.Minute), Agent: "claude", Provider: "plan", Model: "m", Input: i, Status: 200, Cost: &cost})
	}
	return RemoteAnswer{Computer: studioID, Name: "Studio", From: day, To: day, Days: []RemoteDay{d}}
}

func keepTold(t *testing.T, a RemoteAnswer, now time.Time) bool {
	t.Helper()
	changed, err := KeepRemote("studio", "", a.To, a, now)
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

// syncTold is the same day as a sync brings it, each call with its repository.
func syncTold(t *testing.T, a RemoteAnswer) {
	t.Helper()
	d := SharedDay{Computer: a.Computer, Name: "Studio by sync", Day: a.Days[0].Day}
	for _, c := range a.Days[0].Calls {
		s := c.shared()
		s.Repo = "github.com/me/synced"
		d.Calls = append(d.Calls, s)
	}
	if err := KeepShared(d); err != nil {
		t.Fatal(err)
	}
}

// inputsOf are the tokens of each call the page lists for the filter.
func inputsOf(f Filter) []int {
	var in []int
	for _, r := range QueryPage(All, f, 0, 500).Rows {
		in = append(in, r.Input)
	}
	slices.Sort(in)
	return in
}

// A day of the Studio's that a sync brings and its Remote magpie tells too
// (#6211) counts once, by the copy that knows more of it, whichever came
// last: one that is behind never takes a call away. The same calls count
// by the synced copy, which knows their repository. Each reader of the
// kept days says the same.
func TestDaySyncedAndToldCountsOnce(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(t *testing.T, noon time.Time)
		want []int
		sync bool // the synced copy counts
	}{
		{"told alone", func(t *testing.T, n time.Time) { keepTold(t, told(n, 1, 3), n) }, []int{1, 2, 3}, false},
		{"told more than was synced", func(t *testing.T, n time.Time) { syncTold(t, told(n, 1, 2)); keepTold(t, told(n, 1, 3), n) }, []int{1, 2, 3}, false},
		{"then synced as much", func(t *testing.T, n time.Time) {
			syncTold(t, told(n, 1, 2))
			keepTold(t, told(n, 1, 3), n)
			syncTold(t, told(n, 1, 3))
		}, []int{1, 2, 3}, true},
		{"then synced more", func(t *testing.T, n time.Time) { keepTold(t, told(n, 1, 2), n); syncTold(t, told(n, 1, 4)) }, []int{1, 2, 3, 4}, true},
		{"an old sync comes late", func(t *testing.T, n time.Time) { keepTold(t, told(n, 1, 3), n); syncTold(t, told(n, 1, 1)) }, []int{1, 2, 3}, false},
		{"told as much as was synced", func(t *testing.T, n time.Time) { syncTold(t, told(n, 1, 3)); keepTold(t, told(n, 1, 3), n) }, []int{1, 2, 3}, true},
		{"told less than was synced", func(t *testing.T, n time.Time) { syncTold(t, told(n, 1, 3)); keepTold(t, told(n, 1, 2), n) }, []int{1, 2, 3}, true},
		{"told of no calls", func(t *testing.T, n time.Time) {
			syncTold(t, told(n, 1, 3))
			a := told(n, 1, 0)
			a.Days = nil
			keepTold(t, a, n)
		}, []int{1, 2, 3}, true},
		{"synced copy deleted there", func(t *testing.T, n time.Time) {
			syncTold(t, told(n, 1, 3))
			keepTold(t, told(n, 1, 3), n)
			DropShared(studioID, n.Format(time.DateOnly))
			keepTold(t, told(n, 1, 3), n)
		}, []int{1, 2, 3}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			noon := remoteHome(t)
			Append(Record{Time: noon, Agent: "codex", Provider: "p", Model: "m", Input: 1000, Status: 200})
			c.do(t, noon)
			if got := inputsOf(Filter{Computer: studioID}); !slices.Equal(got, c.want) {
				t.Errorf("the Studio's calls are %v, want %v", got, c.want)
			}
			if got, want := inputsOf(Filter{}), append(slices.Clone(c.want), 1000); !slices.Equal(got, want) {
				t.Errorf("all calls are %v, want %v", got, want)
			}
			n, repo := 0, false
			for _, r := range sharedRecords(time.Time{}) {
				n++
				repo = repo || r.Repo != ""
			}
			if n != len(c.want) || repo != c.sync {
				t.Errorf("%d records kept, the synced copy's %v; want %d, %v", n, repo, len(c.want), c.sync)
			}
			name := "Studio"
			if len(SharedKept()) > 0 {
				name = "Studio by sync"
			}
			if got := ComputerNames(); !maps.Equal(got, map[string]string{studioID: name}) {
				t.Errorf("the computers are %v, want %s", got, name)
			}
		})
	}
}

// A request the Studio passed on to this computer is in this computer's
// log and told by the Studio too: it counts once, as the Studio's. Before
// the Studio's days are here, it is this computer's.
func TestToldDayHidesWhatItPassedOnHere(t *testing.T) {
	noon := remoteHome(t)
	Append(Record{Time: noon.Add(2 * time.Minute), Agent: "claude", Provider: "p", Model: "m", Input: 2, Status: 200, Via: "studio"})
	Append(Record{Time: noon.Add(2 * time.Minute), Agent: "claude", Provider: "p", Model: "m", Input: 50, Status: 200})
	if got := inputsOf(Filter{}); !slices.Equal(got, []int{2, 50}) {
		t.Fatalf("before: %v", got)
	}
	keepTold(t, told(noon, 1, 3), noon)
	if got := inputsOf(Filter{Computer: ThisComputer}); !slices.Equal(got, []int{50}) {
		t.Errorf("this computer's calls are %v, want its own alone", got)
	}
	if got := inputsOf(Filter{}); !slices.Equal(got, []int{1, 2, 3, 50}) {
		t.Errorf("all calls are %v, want each once", got)
	}
}

// What the Studio told goes with its last way here: the key turned off
// there or the Remote magpie removed; and when the address answers as
// another computer. What a sync brought stays.
func TestToldDaysGoWithTheRemoteMagpie(t *testing.T) {
	noon := remoteHome(t)
	keepTold(t, told(noon, 1, 3), noon)
	if _, err := KeepRemote("studio-vpn", "Home", noon.Format(time.DateOnly), told(noon, 1, 3), noon); err != nil {
		t.Fatal(err)
	}
	if got := ComputerNames()[studioID]; got != "Home" {
		t.Errorf("it is called %q, want its name here", got)
	}
	KeepRemotes(func(id string) bool { return id != "studio" })
	if c, ok := RemoteThrough("studio-vpn"); !ok || c.ID != studioID || !c.At.Equal(noon) || len(inputsOf(Filter{})) != 3 {
		t.Fatalf("with one way left: %+v %v %v", c, ok, inputsOf(Filter{}))
	}
	if _, ok := RemoteThrough("studio"); ok {
		t.Error("still read through the one removed")
	}
	if got := RemoteOnly(); !slices.Equal(got, []string{studioID}) {
		t.Errorf("read through a Remote magpie alone: %v", got)
	}
	syncTold(t, told(noon.AddDate(0, 0, -1), 7, 7))
	if got := RemoteOnly(); len(got) != 0 {
		t.Errorf("a synced computer is told as one no sync brought: %v", got)
	}
	other := told(noon, 5, 5)
	other.Computer = "cccc0000cccc0000"
	if _, err := KeepRemote("studio-vpn", "", other.To, other, noon); err != nil {
		t.Fatal(err)
	}
	if got := inputsOf(Filter{}); !slices.Equal(got, []int{5, 7}) {
		t.Errorf("the address another computer's now: %v, want its call and the synced one", got)
	}
	KeepRemotes(func(string) bool { return false })
	if got := inputsOf(Filter{}); !slices.Equal(got, []int{7}) {
		t.Errorf("none left: %v, want the synced call alone", got)
	}
	if left, _ := os.ReadDir(RemoteDir()); len(left) != 0 {
		t.Errorf("files stay: %v", left)
	}
}

// Which days are asked for: the newest first, a step at a time, back to
// the oldest a sync keeps; then the newest three again when a minute old,
// the others when a day is; and an answer cut short is gone on from.
func TestRemoteNextDays(t *testing.T) {
	noon := remoteHome(t)
	at := func(ago int) string { return noon.AddDate(0, 0, -ago).Format(time.DateOnly) }
	keep := func(from, to string, now time.Time) {
		t.Helper()
		if _, err := KeepRemote("studio", "", to, RemoteAnswer{Computer: studioID, From: from, To: to}, now); err != nil {
			t.Fatal(err)
		}
	}
	want := func(now time.Time, from, to string) {
		t.Helper()
		if f, u, ok := RemoteNext("studio", now); f != from || u != to || ok != (to != "") {
			t.Fatalf("asks for %s to %s (%v), want %s to %s", f, u, ok, from, to)
		}
	}
	want(noon, at(29), at(-1))
	keep(at(3), at(-1), noon) // cut short: as many calls as go in one answer
	want(noon, at(34), at(4))
	keep(at(34), at(4), noon)
	want(noon, at(65), at(35))
	keep(at(65), at(35), noon)
	want(noon, at(SharedDays-2), at(66))
	keep(at(SharedDays-2), at(66), noon)
	want(noon, "", "")
	want(noon.Add(59*time.Second), "", "")
	want(noon.Add(time.Minute), at(1), at(-1))
	keep(at(1), at(-1), noon.Add(23*time.Hour))
	want(noon.Add(23*time.Hour), at(-2), at(-2)) // tomorrow is another day now
	keep(at(-2), at(-2), noon.Add(23*time.Hour))
	want(noon.Add(23*time.Hour), "", "")
	want(noon.Add(24*time.Hour), at(0), at(-2))
	keep(at(0), at(-2), noon.Add(24*time.Hour))
	want(noon.Add(24*time.Hour), at(32), at(2))
}

// What another computer says is written here only as a call can be: of its
// day, on one line, no less than nothing; never as this computer's own nor
// into a folder of its choosing.
func TestToldCallsAreChecked(t *testing.T) {
	noon := remoteHome(t)
	self, _ := Computer()
	for _, id := range []string{self, "", "../../../etc", "Not-Hex-0000", strings.Repeat("a", 65)} {
		a := told(noon, 1, 1)
		a.Computer = id
		if _, err := KeepRemote("studio", "", a.To, a, noon); err == nil {
			t.Errorf("computer %q is kept", id)
		}
	}
	a := told(noon, 1, 1)
	for _, c := range []struct{ from, asked string }{{"", a.To}, {a.From, "x"}, {noon.AddDate(0, 0, 1).Format(time.DateOnly), a.To}, {"2000-01-01", a.To}} {
		a.From = c.from
		if _, err := KeepRemote("studio", "", c.asked, a, noon); err == nil {
			t.Errorf("days from %q to %q are kept", c.from, c.asked)
		}
	}
	if left, _ := os.ReadDir(RemoteDir()); len(left) != 0 {
		t.Fatalf("refused, yet written: %v", left)
	}
	a = told(noon, 1, 4)
	calls := a.Days[0].Calls
	calls[0].Time = noon.AddDate(0, 0, 3)
	calls[1].Input, calls[1].Millis, *calls[1].Cost = -5, -5, -5
	calls[2].Model, calls[2].Agent, calls[2].Source = "a\nb\x00"+strings.Repeat("x", 500), "\x1b[2Jsly", "elsewhere"
	a.Days = append(a.Days, RemoteDay{Day: "../../x", Calls: []RemoteCall{calls[3]}})
	keepTold(t, a, noon)
	got := fmt.Sprintln(inputsOf(Filter{}))
	if got != "[0 3 4]\n" {
		t.Errorf("kept %s", got)
	}
	for _, r := range sharedRecords(time.Time{}) {
		if r.Millis < 0 || r.OwnCost != nil && *r.OwnCost < 0 || strings.ContainsAny(r.Model+r.Agent, "\n\x00\x1b") || len(r.Model) > 200 {
			t.Errorf("kept %+v", r)
		}
	}
}

// The same answer again changes nothing here, so nothing drawn from the
// kept days is made anew; one with a call more does.
func TestToldAgainChangesNothing(t *testing.T) {
	noon := remoteHome(t)
	if !keepTold(t, told(noon, 1, 3), noon) {
		t.Error("the first answer is said to change nothing")
	}
	before, _ := sharedSources(time.Time{})
	if keepTold(t, told(noon, 1, 3), noon.Add(time.Minute)) {
		t.Error("the same answer is said to change something")
	}
	if after, _ := sharedSources(time.Time{}); !slices.Equal(before, after) {
		t.Errorf("the same answer is written again: %v, was %v", after, before)
	}
	if !keepTold(t, told(noon, 1, 4), noon.Add(2*time.Minute)) || len(inputsOf(Filter{})) != 4 {
		t.Errorf("a call more isn't kept: %v", inputsOf(Filter{}))
	}
}

// A computer's name is kept before its first day: a page drawn between the
// two goes on calling it by its id, as only a changed day has it drawn
// again. So a new name with no new day has it drawn again too.
func TestToldNameIsThereBeforeItsDays(t *testing.T) {
	noon := remoteHome(t)
	day := noon.Format(time.DateOnly)
	stuck := func(f string) { // a folder where the day would be written
		t.Helper()
		if err := os.MkdirAll(filepath.Join(f, "in the way"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// known already, by another name: one nothing leads to is cleared first
	if err := (remoteAbout{Name: "Before", Through: []string{"studio"}}).write(studioID); err != nil {
		t.Fatal(err)
	}
	stuck(remoteFile(studioID, day))
	if _, err := KeepRemote("studio", "", day, told(noon, 1, 3), noon); err == nil {
		t.Fatal("the day was written")
	}
	if got := readAbout(studioID).Name; got != "Studio" {
		t.Errorf("its name when the first day is written is %q", got)
	}
	os.RemoveAll(RemoteDir())
	stuck(sharedFile(studioID, day))
	if err := KeepShared(SharedDay{Computer: studioID, Name: "Studio by sync", Day: day}); err == nil {
		t.Fatal("the synced day was written")
	}
	if got, _ := os.ReadFile(nameFile(studioID)); string(got) != "Studio by sync" {
		t.Errorf("a synced one's name when its first day is written is %q", got)
	}
	os.RemoveAll(OthersDir())

	called := func() string { return QueryPage(All, Filter{}, 0, 10).Names[studioID] }
	keepTold(t, told(noon, 1, 3), noon)
	if got := called(); got != "Studio" {
		t.Fatalf("the page calls it %q", got)
	}
	if changed, err := KeepRemote("studio", "Home", day, told(noon, 1, 3), noon.Add(time.Minute)); err != nil || !changed {
		t.Errorf("a new name: changed %v, %v", changed, err)
	}
	if got := called(); got != "Home" {
		t.Errorf("named Home here, the page goes on calling it %q", got)
	}
}
