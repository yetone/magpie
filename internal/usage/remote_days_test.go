package usage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// fieldWord says which field a string was.
func fieldWord(name string) string { return "<" + name + ">" }

// setFields sets every field of v, the ones of the structs in it too, to
// something that isn't its zero value: a string to its field's word.
func setFields(v reflect.Value, word func(name string) string) {
	for i := range v.NumField() {
		f, at := v.Field(i), v.Type().Field(i)
		if !at.IsExported() {
			continue
		}
		switch {
		case f.Type() == reflect.TypeFor[time.Time]():
			f.Set(reflect.ValueOf(time.Unix(1_790_000_000, 0)))
		case f.Kind() == reflect.Struct:
			setFields(f, word)
		case f.Kind() == reflect.String:
			f.SetString(word(at.Name))
		case f.Type() == reflect.TypeFor[[]string]():
			f.Set(reflect.ValueOf([]string{word(at.Name)}))
		case f.Kind() == reflect.Bool:
			f.SetBool(true)
		case f.CanInt():
			f.SetInt(7)
		case f.CanFloat():
			f.SetFloat(7)
		case f.Kind() == reflect.Pointer:
			p := reflect.New(f.Type().Elem())
			if p.Elem().Kind() == reflect.Struct {
				setFields(p.Elem(), word)
			}
			f.Set(p)
		}
	}
}

// A call is told without its API, so its reasoning level is told by its
// name: the Responses API's "disabled" is Persistent, a client's own isn't.
func TestRemoteCallNamesItsLevel(t *testing.T) {
	for path, want := range map[string]string{"/v1/responses": "persistent", "/v1/chat/completions": "disabled"} {
		r := Row{Record: Record{Agent: "opencode", Endpoint: path, Effort: "disabled"}}
		if got := remoteCallOf(&r).Effort; got != want {
			t.Errorf("sent on %s: told %q, want %q", path, got, want)
		}
	}
}

// What a call told to another computer's magpie has in it is this list
// and nothing else (#6211): with every field of a row set, only these
// names go out, and only these fields' words. A field added to Record
// goes nowhere until it is added to RemoteCall, and here.
func TestRemoteCallTellsTheseFieldsAlone(t *testing.T) {
	var r Row
	setFields(reflect.ValueOf(&r).Elem(), fieldWord)
	r.Source = "log"
	told := func(r Row) (keys, words []string) {
		b, err := json.Marshal(remoteCallOf(&r))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for _, v := range m {
			if s, ok := v.(string); ok && strings.HasPrefix(s, "<") {
				words = append(words, s)
			}
		}
		slices.Sort(words)
		return slices.Sorted(maps.Keys(m)), words
	}
	want := []string{"agent", "cache_read", "cache_unknown", "cache_write", "cache_write_1h", "cost", "effort", "first_text_ms", "flow_ms", "handed_on",
		"in", "kind", "model", "ms", "operation", "out", "provider", "reasoning", "reasoning_hidden", "rejected", "req", "served", "source", "status", "t",
		"tier_sent", "tier_served", "tries", "ttft_ms", "wire"}
	wantWords := []string{"<Agent>", "<Effort>", "<Kind>", "<Model>", "<Operation>", "<Provider>", "<Requested>", "<Served>", "<TierSent>", "<TierServed>", "<Wire>"}
	slices.Sort(wantWords)
	keys, words := told(r)
	if !slices.Equal(keys, want) {
		t.Errorf("a call goes out with %v\nwant %v", keys, want)
	}
	if !slices.Equal(words, wantWords) {
		t.Errorf("a call goes out saying %v\nwant %v", words, wantWords)
	}
	// a reported call's id is what it is counted once by on two computers
	r.Source = SourceReported
	if _, words := told(r); !slices.Contains(words, "<RequestID>") {
		t.Errorf("a reported call goes out without its id: %v", words)
	}
	// one an error ended, by its session file: that it failed, not what it said
	r.Source, r.Status = "log", 0
	if keys, words := told(r); !slices.Contains(keys, "failed") || slices.Contains(words, "<Error>") {
		t.Errorf("a call an error ended goes out as %v %v", keys, words)
	}
	// and the answer round it
	b, _ := json.Marshal(RemoteAnswer{Host: "h", Days: []RemoteDay{{Served: []string{"x"}}}, Providers: map[string]RemoteFace{"p": {Preset: "s"}}})
	const answer = `{"computer":"","name":"","host":"h","from":"","to":"","days":[{"day":"","calls":null,"served":["x"]}],"providers":{"p":{"name":"","preset":"s"}}}`
	if string(b) != answer {
		t.Errorf("the answer is %s\nwant %s", b, answer)
	}
}

// A call kept from another computer counts as it did there: what goes out
// comes back as the same call, its cost its own.
func TestRemoteCallComesBackTheSame(t *testing.T) {
	var r Row
	setFields(reflect.ValueOf(&r).Elem(), fieldWord)
	r.Source, r.Cost, r.Priced = SourceReported, 1.25, true
	b, _ := json.Marshal(remoteCallOf(&r))
	var c RemoteCall
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	got := c.shared()
	if got.OwnCost == nil || *got.OwnCost != 1.25 || got.Source != SourceReported || got.RequestID != r.RequestID || !got.Time.Equal(r.Time) {
		t.Fatalf("came back as %+v", got)
	}
	back := Row{Record: got.Record, Source: got.Source, Cost: *got.OwnCost, Priced: true}
	if again, _ := json.Marshal(remoteCallOf(&back)); string(again) != string(b) {
		t.Errorf("came back as\n%s\nwant\n%s", again, b)
	}
	r.Source, r.Status, r.Priced = "log", 0, false
	if got := remoteCallOf(&r).shared(); got.Error != remoteFailed || !got.Failed() || got.OwnCost != nil || got.RequestID != "" {
		t.Errorf("a failed call from a session file came back as %+v", got)
	}
}

// remoteHome is a sandbox whose clock stands at yesterday's noon: no call
// of its day is later than now, at any hour the test runs.
func remoteHome(t *testing.T) time.Time {
	t.Helper()
	settleHome(t)
	now := time.Now()
	noon := time.Date(now.Year(), now.Month(), now.Day()-1, 12, 0, 0, 0, time.Local)
	was := Clock
	Clock = func() time.Time { return noon }
	t.Cleanup(func() { Clock = was })
	return noon
}

func dayInputs(a RemoteAnswer) map[string][]int {
	got := map[string][]int{}
	for _, d := range a.Days {
		for _, c := range d.Calls {
			got[d.Day] = append(got[d.Day], c.Input)
		}
	}
	return got
}

// The days another computer is told: this computer's own calls, whoever
// made them and from the agents' session files too; not those another
// magpie passed on here, which that computer counts itself (#6211: once in
// the total), nor another computer's days kept here.
func TestRemoteDaysAreThisComputersOwn(t *testing.T) {
	noon := remoteHome(t)
	home := os.Getenv("HOME")
	put := func(ago int, in int, change func(*Record)) {
		r := Record{Time: noon.AddDate(0, 0, -ago).Add(-time.Hour), Agent: "claude", Session: "sess-secret", Provider: "anthropic", ProviderAccount: "alice@example.com",
			Model: "claude-opus-5-5", CallerKeyID: "key-secret", CallerKeyName: "Dad", Host: "chatgpt.com as alice@example.com", Input: in, Output: 1, Status: 200, RequestID: fmt.Sprint("rid-secret-", in)}
		if change != nil {
			change(&r)
		}
		Append(r)
	}
	put(2, 1, nil)
	put(1, 2, nil)
	put(0, 3, func(r *Record) { r.CallerKeyID, r.CallerKeyName = "", "" })
	put(0, 4, func(r *Record) { r.Via = "Air" })
	put(0, 5, func(r *Record) { r.Status, r.Error = 500, "error-secret of /Users/alice/very-private" })
	repotest.Put(t, filepath.Join(home, "very-private", "x"), "x")
	claudeIn(t, "own-session", filepath.Join(home, "very-private"), noon.Add(-2*time.Hour), 6)
	if err := KeepShared(SharedDay{Computer: "aaaa0000aaaa0000", Name: "Air", Day: noon.Format(time.DateOnly), Calls: []SharedCall{{Record: Record{Time: noon, Agent: "claude", Model: "m", Input: 7, Status: 200}}}}); err != nil {
		t.Fatal(err)
	}

	a, _ := RemoteDays(noon.AddDate(0, 0, -5), noon, 1000)
	at := func(ago int) string { return noon.AddDate(0, 0, -ago).Format(time.DateOnly) }
	want := map[string][]int{at(2): {1}, at(1): {2}, at(0): {6, 3, 5}}
	if got := dayInputs(a); !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("told %v, want %v", got, want)
	}
	if len(a.Days) != 3 || a.Days[0].Day != at(0) || a.From != at(5) || a.To != at(0) {
		t.Errorf("the answer runs %s to %s: %+v", a.From, a.To, a.Days)
	}
	if id, name := Computer(); a.Computer != id || a.Name != name || id == "" {
		t.Errorf("the answer is %q %q's", a.Computer, a.Name)
	}
	for _, d := range a.Days {
		for _, c := range d.Calls {
			if c.Cost == nil {
				t.Errorf("the call of %d tokens has no cost, though its model has a price", c.Input)
			}
		}
	}
	b, _ := json.Marshal(a)
	for _, no := range []string{"secret", "alice", "Dad", "chatgpt.com", "very-private", home, "own-session"} {
		if strings.Contains(string(b), no) {
			t.Errorf("the answer says %q: %s", no, b)
		}
	}
}

// An answer is whole days, the newest first, and stops before the day that
// would make it too large, saying from which day it covers: asked again
// for the days before that, every call comes once.
func TestRemoteDaysAnswerInParts(t *testing.T) {
	noon := remoteHome(t)
	want := map[string][]int{}
	n := 0
	for _, ago := range []int{9, 6, 5, 5, 5, 2, 0} {
		n++
		at := noon.AddDate(0, 0, -ago).Add(time.Duration(n-20) * time.Minute)
		Append(Record{Time: at, Agent: "codex", Provider: "openai", Model: "gpt-5.5", Input: n, Status: 200})
		want[at.Format(time.DateOnly)] = append(want[at.Format(time.DateOnly)], n)
	}
	from, to := noon.AddDate(0, 0, -9), noon
	got, parts := map[string][]int{}, 0
	for {
		a, _ := RemoteDays(from, to, 2)
		if parts++; parts > 9 {
			t.Fatal("never came to the first day")
		}
		for day, in := range dayInputs(a) {
			if day < a.From || day > a.To {
				t.Errorf("%s isn't within %s to %s", day, a.From, a.To)
			}
			got[day] = append(got[day], in...)
		}
		if a.From <= from.Format(time.DateOnly) {
			break
		}
		at, err := time.ParseInLocation(time.DateOnly, a.From, time.Local)
		if err != nil || !at.Before(to.AddDate(0, 0, 1)) {
			t.Fatal(a.From, err)
		}
		to = at.AddDate(0, 0, -1)
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("in parts: %v\nwant %v", got, want)
	}
	if parts < 3 {
		t.Errorf("came in %d parts: the bound isn't kept", parts)
	}
	// no further back than a sync keeps, and never past today
	a, _ := RemoteDays(noon.AddDate(-1, 0, 0), noon.AddDate(0, 0, 9), 1000)
	if a.To != noon.Format(time.DateOnly) || a.From != noon.AddDate(0, 0, 1-remoteStep).Format(time.DateOnly) {
		t.Errorf("a year was asked for and %s to %s told", a.From, a.To)
	}
	old := noon.AddDate(0, 0, -SharedDays-5)
	if a, _ := RemoteDays(old, old.AddDate(0, 0, 1), 1000); len(a.Days) != 0 {
		t.Errorf("days before the %d a sync keeps were told: %+v", SharedDays, a)
	}
}
