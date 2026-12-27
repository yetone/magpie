package davsync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// keptFiles is a server's usage folder: every file's version is what it
// holds, and what is asked of it is counted. broken can't be read.
type keptFiles struct {
	items                  map[string][]byte
	reads, writes, removes []string
	broken                 string
}

func (k *keptFiles) list(context.Context) (map[string]string, error) {
	out := map[string]string{}
	for name, b := range k.items {
		out[name] = sum(b)
	}
	return out, nil
}

func (k *keptFiles) read(_ context.Context, name string) ([]byte, error) {
	k.reads = append(k.reads, name)
	if name == k.broken {
		return nil, errors.New("HTTP 502")
	}
	return k.items[name], nil
}

func (k *keptFiles) write(_ context.Context, name string, b []byte) error {
	k.writes = append(k.writes, name)
	k.items[name] = b
	return nil
}

func (k *keptFiles) remove(_ context.Context, name string) error {
	k.removes = append(k.removes, name)
	delete(k.items, name)
	return nil
}

// days are the days of a computer's that the server has, the oldest first.
func (k *keptFiles) days(id string) []string {
	out := []string{}
	for f := range k.items {
		if who, day, ok := usageName(f); ok && who == id {
			out = append(out, day)
		}
	}
	slices.Sort(out)
	return out
}

func (k *keptFiles) asked() string {
	n := 0
	for _, f := range k.reads {
		if strings.HasSuffix(f, usageExt) {
			n++
		}
	}
	w := 0
	for _, f := range k.writes {
		if strings.HasSuffix(f, usageExt) {
			w++
		}
	}
	k.reads, k.writes, k.removes = nil, nil, nil
	return fmt.Sprintf("%d read, %d written", n, w)
}

func olderSetup(t *testing.T, now *time.Time) (context.Context, Config, *keptFiles) {
	t.Helper()
	clock, calls := usage.Clock, usage.LogCalls
	usage.Clock = func() time.Time { return *now }
	usage.LogCalls = func(time.Time) []sessions.Call { return nil }
	t.Cleanup(func() { usage.Clock, usage.LogCalls = clock, calls })
	return context.Background(), Config{Passphrase: "correct horse", Usage: true}, &keptFiles{items: map[string][]byte{}}
}

// roundOf is a share as shareUsage has it go: only an older day's failure
// lets it count as done.
func roundOf(t *testing.T, ctx context.Context, c Config, u *usageState, k *keptFiles) {
	t.Helper()
	if err := shareWith(ctx, c, u, k); err != nil {
		t.Fatal(err)
	}
	u.At, u.Days = usage.Clock(), c.UsageDays
}

func dayAt(now time.Time, back int) string { return now.AddDate(0, 0, -back).Format(time.DateOnly) }

func seenElsewhere() int {
	return usage.QueryPage(usage.All, usage.Filter{Computer: usage.OtherComputers}, 0, 100).Sum.Input
}

// TodayOnceMore's case (#8034, #11423): a computer with years of calls
// keeps all of them on the server, and one set up new has every one of them
// after its sync, not the last 90 days. A day the server has already isn't
// put again, and a day that leaves the window stays.
func TestEveryDayOfUsageReachesANewComputer(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	id, _ := usage.Computer()
	for back, in := range map[int]int{800: 1, 400: 20, 120: 300, 89: 4000, 0: 50000} {
		usage.Append(call(now.AddDate(0, 0, -back), "deepseek-chat", in))
	}
	u := &usageState{}
	roundOf(t, ctx, c, u, k)
	if want := []string{dayAt(now, 89), dayAt(now, 0)}; !slices.Equal(k.days(id), want) {
		t.Fatalf("90 days: the server has %v, want %v", k.days(id), want)
	}
	k.asked()

	// a year, and then every day: the days missing go up, those there stay
	c.UsageDays = 365
	roundOf(t, ctx, c, u, k)
	if want := []string{dayAt(now, 120), dayAt(now, 89), dayAt(now, 0)}; !slices.Equal(k.days(id), want) {
		t.Fatalf("a year: the server has %v, want %v", k.days(id), want)
	}
	if got := k.asked(); got != "0 read, 1 written" {
		t.Fatalf("a year put with %s, want the one day missing", got)
	}
	c.UsageDays = AllUsageDays
	roundOf(t, ctx, c, u, k)
	all := []string{dayAt(now, 800), dayAt(now, 400), dayAt(now, 120), dayAt(now, 89), dayAt(now, 0)}
	if !slices.Equal(k.days(id), all) {
		t.Fatalf("every day: the server has %v, want %v", k.days(id), all)
	}
	if got := k.asked(); got != "0 read, 2 written" {
		t.Fatalf("every day put with %s, want the two days missing", got)
	}
	roundOf(t, ctx, c, u, k)
	if got := k.asked(); got != "0 read, 0 written" {
		t.Fatalf("a share with nothing new: %s", got)
	}

	// the computer set up new, its own choice still 90 days
	b.use(t)
	nu := &usageState{}
	nc := c
	nc.UsageDays = 0
	roundOf(t, ctx, nc, nu, k)
	if got := seenElsewhere(); got != 54321 {
		t.Fatalf("a new computer sees %d tokens of the other's, want all 54321", got)
	}
	k.asked()
	roundOf(t, ctx, nc, nu, k)
	if got := k.asked(); got != "0 read, 0 written" {
		t.Fatalf("the new computer's second share: %s", got)
	}
	if !slices.Equal(k.days(id), all) {
		t.Fatalf("the new computer took the other's days away: %v", k.days(id))
	}

	// a week on, the day that was the window's last is still there
	now = now.AddDate(0, 0, 7)
	a.use(t)
	roundOf(t, ctx, c, u, k)
	if got := k.days(id); !slices.Contains(got, dayAt(now, 96)) || len(got) != len(all) {
		t.Fatalf("a week later the server has %v", got)
	}
}

// Keeping fewer days takes this computer's own past them off the server and
// nobody else's; its history stays here, and asked for again goes up again.
func TestFewerDaysOfUsageTakeOnlyOwnAway(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	c.UsageDays = AllUsageDays
	a, b := newComputer(t), newComputer(t)
	ids := map[computer]string{}
	states := map[computer]*usageState{a: {}, b: {}}
	for _, who := range []computer{a, b} {
		who.use(t)
		ids[who], _ = usage.Computer()
		usage.Append(call(now.AddDate(0, 0, -500), "deepseek-chat", 7))
		usage.Append(call(now, "deepseek-chat", 7))
		roundOf(t, ctx, c, states[who], k)
	}
	both := []string{dayAt(now, 500), dayAt(now, 0)}
	for _, days := range []int{365, 0} {
		b.use(t)
		c.UsageDays = days
		roundOf(t, ctx, c, states[b], k)
		if got := k.days(ids[b]); !slices.Equal(got, both[1:]) {
			t.Fatalf("%d days: the server still has %v of its own", days, got)
		}
		if got := k.days(ids[a]); !slices.Equal(got, both) {
			t.Fatalf("%d days: the other computer's went too: %v left", days, got)
		}
		own, _ := usage.OwnDays(now.AddDate(0, 0, -600))
		if len(own) != 2 {
			t.Fatalf("%d days: its history here went too: %d days left", days, len(own))
		}
		c.UsageDays = AllUsageDays
		roundOf(t, ctx, c, states[b], k)
		if got := k.days(ids[b]); !slices.Equal(got, both) {
			t.Fatalf("every day again: the server has %v", got)
		}
	}
}

// A long history goes up and comes in over several shares, the newest days
// first, each going on where the one before stopped.
func TestOlderUsageGoesOnAtTheNextShare(t *testing.T) {
	w, r := olderWrites, olderReads
	olderWrites, olderReads = 3, 2
	t.Cleanup(func() { olderWrites, olderReads = w, r })
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	c.UsageDays = AllUsageDays
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	id, _ := usage.Computer()
	for i := range 5 {
		usage.Append(call(now.AddDate(0, 0, -100-i), "deepseek-chat", 1))
	}
	u := &usageState{}
	roundOf(t, ctx, c, u, k)
	if want := []string{dayAt(now, 102), dayAt(now, 101), dayAt(now, 100)}; !slices.Equal(k.days(id), want) {
		t.Fatalf("the first share put %v, want the newest three %v", k.days(id), want)
	}
	roundOf(t, ctx, c, u, k)
	if got := k.days(id); len(got) != 5 {
		t.Fatalf("the second share left %v", got)
	}
	b.use(t)
	nu := &usageState{}
	for i, want := range []int{2, 4, 5, 5} {
		roundOf(t, ctx, c, nu, k)
		if got := seenElsewhere(); got != want {
			t.Fatalf("share %d: %d of the other's days here, want %d", i+1, got, want)
		}
	}
	// what one share takes away is bounded the same
	a.use(t)
	c.UsageDays = 0
	roundOf(t, ctx, c, u, k)
	roundOf(t, ctx, c, u, k)
	if got := k.days(id); len(got) != 0 {
		t.Fatalf("two shares after 90 days was chosen, the server has %v", got)
	}
}

// An old day that can't be used holds nothing back: sealed with a
// passphrase from before, it is left out and not read again; one the server
// fails to hand over is said, and tried again at the next share, while the
// rest came in. This computer's own from before are put again.
func TestAnOldDayThatWontOpen(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	c.UsageDays = AllUsageDays
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	id, _ := usage.Computer()
	for back, in := range map[int]int{300: 1, 200: 20, 150: 300} {
		usage.Append(call(now.AddDate(0, 0, -back), "deepseek-chat", in))
	}
	u := &usageState{}
	roundOf(t, ctx, c, u, k)
	file := func(back int) string { return id + "-" + dayAt(now, back) + usageExt }
	old, err := openSealed(k.items[file(200)], file(200), c.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSealed(ctx, k, file(200), old, "another"); err != nil {
		t.Fatal(err)
	}
	k.broken = file(150)
	k.asked()

	b.use(t)
	nu := &usageState{}
	err = shareWith(ctx, c, nu, k)
	if _, only := err.(olderFault); !only || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("a day that couldn't be read: %v, want it told as an older day's alone", err)
	}
	if got := seenElsewhere(); got != 1 {
		t.Fatalf("%d of the other's here, want the day that opens", got)
	}
	k.broken = ""
	k.asked()
	roundOf(t, ctx, c, nu, k)
	if got := seenElsewhere(); got != 301 {
		t.Fatalf("%d of the other's here once the server answered, want 301", got)
	}
	if got := k.asked(); got != "1 read, 0 written" {
		t.Fatalf("the next share: %s, want the one that failed alone", got)
	}

	// the owner, its state new as after a passphrase changed
	a.use(t)
	u = &usageState{}
	kept := k.items[file(300)]
	roundOf(t, ctx, c, u, k)
	if _, err := openSealed(k.items[file(200)], file(200), c.Passphrase); err != nil {
		t.Fatalf("its own day from before the passphrase changed still can't be opened: %v", err)
	}
	if string(k.items[file(300)]) != string(kept) {
		t.Fatal("a day the server had was put again")
	}
}

// A computer that didn't sync for days (off, away from the server) puts
// every day since its last share, not yesterday and today alone, and the
// rest of the day that share was on.
func TestDaysWithoutASyncAreSharedToo(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	id, _ := usage.Computer()
	usage.Append(call(now.AddDate(0, 0, -5), "deepseek-chat", 1))
	usage.Append(call(now, "deepseek-chat", 20))
	u := &usageState{}
	roundOf(t, ctx, c, u, k)
	usage.Append(call(now.Add(3*time.Hour), "deepseek-chat", 300))
	now = now.AddDate(0, 0, 10)
	for back, in := range map[int]int{6: 4000, 3: 50000, 0: 600000} {
		usage.Append(call(now.AddDate(0, 0, -back), "deepseek-chat", in))
	}
	k.asked()
	roundOf(t, ctx, c, u, k)
	if want := []string{dayAt(now, 15), dayAt(now, 10), dayAt(now, 6), dayAt(now, 3), dayAt(now, 0)}; !slices.Equal(k.days(id), want) {
		t.Fatalf("ten days without a sync: the server has %v, want %v", k.days(id), want)
	}
	if got := k.asked(); got != "0 read, 4 written" {
		t.Fatalf("ten days without a sync: %s, want the days since alone", got)
	}
	roundOf(t, ctx, c, u, k)
	if got := k.asked(); got != "0 read, 0 written" {
		t.Fatalf("a share with nothing new: %s", got)
	}
	b.use(t)
	roundOf(t, ctx, c, &usageState{}, k)
	if got := seenElsewhere(); got != 654321 {
		t.Fatalf("the other computer sees %d tokens, want all 654321", got)
	}
}

// The days an older magpie left out are put at the first share of this one,
// and none that is there again: its state doesn't say which day it had made
// its days up to.
func TestDaysAnOlderMagpieLeftOutAreShared(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	newComputer(t).use(t)
	id, _ := usage.Computer()
	for _, back := range []int{30, 20, 0} {
		usage.Append(call(now.AddDate(0, 0, -back), "deepseek-chat", 1))
	}
	u := &usageState{}
	roundOf(t, ctx, c, u, k)
	// as if it had never put the day 20 days ago, and had put the one 30
	// days ago as this one wouldn't make it now
	delete(u.Sent, madeOn)
	delete(u.Sent, dayAt(now, 20))
	delete(k.items, id+"-"+dayAt(now, 20)+usageExt)
	u.Sent[dayAt(now, 30)] = "otherwise"
	k.asked()
	roundOf(t, ctx, c, u, k)
	if want := []string{dayAt(now, 30), dayAt(now, 20), dayAt(now, 0)}; !slices.Equal(k.days(id), want) {
		t.Fatalf("the server has %v, want %v", k.days(id), want)
	}
	if got := k.asked(); got != "0 read, 1 written" {
		t.Fatalf("%s, want the day left out alone", got)
	}
	if u.Sent[madeOn] != dayAt(now, 0) {
		t.Fatalf("made up to %q", u.Sent[madeOn])
	}
}

// Away for longer than the window, a computer that keeps more on the server
// puts the days that left the window meanwhile too, and the rest of the last
// one it had put in part.
func TestLongerWithoutASyncThanTheWindow(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	c.UsageDays = AllUsageDays
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	id, _ := usage.Computer()
	usage.Append(call(now.AddDate(0, 0, -200), "deepseek-chat", 1))
	usage.Append(call(now, "deepseek-chat", 20))
	u := &usageState{}
	roundOf(t, ctx, c, u, k)
	usage.Append(call(now.Add(3*time.Hour), "deepseek-chat", 300))
	now = now.AddDate(0, 0, 150)
	for back, in := range map[int]int{100: 4000, 50: 50000, 0: 600000} {
		usage.Append(call(now.AddDate(0, 0, -back), "deepseek-chat", in))
	}
	k.asked()
	roundOf(t, ctx, c, u, k)
	if want := []string{dayAt(now, 350), dayAt(now, 150), dayAt(now, 100), dayAt(now, 50), dayAt(now, 0)}; !slices.Equal(k.days(id), want) {
		t.Fatalf("150 days without a sync: the server has %v, want %v", k.days(id), want)
	}
	if got := k.asked(); got != "0 read, 4 written" {
		t.Fatalf("150 days without a sync: %s, want the days since alone", got)
	}
	b.use(t)
	roundOf(t, ctx, c, &usageState{}, k)
	if got := seenElsewhere(); got != 654321 {
		t.Fatalf("the other computer sees %d tokens, want all 654321", got)
	}
}

// A log that can't be read whole puts no older day: one put with calls
// missing would stay so on the server.
func TestNoOlderUsageFromALogReadInPart(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no file mode keeps the log from being read here")
	}
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local)
	ctx, c, k := olderSetup(t, &now)
	c.UsageDays = AllUsageDays
	a := newComputer(t)
	a.use(t)
	id, _ := usage.Computer()
	usage.Append(call(now.AddDate(0, 0, -200), "deepseek-chat", 1))
	arch := filepath.Join(filepath.Dir(usage.OthersDir()), "usage-archive")
	if err := os.MkdirAll(arch, 0o700); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(arch, "usage-000001.jsonl.gz")
	if err := os.WriteFile(part, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if usage.WholeLog(time.Time{}) == nil {
		t.Fatal("the log reads whole with that part there")
	}
	u := &usageState{}
	err := shareWith(ctx, c, u, k)
	if _, only := err.(olderFault); !only {
		t.Fatalf("%v, want the log's fault told as the older days' alone", err)
	}
	if got := k.days(id); len(got) != 0 || u.Back != "" {
		t.Fatalf("put %v from a log read in part (back to %q)", got, u.Back)
	}
	os.Remove(part)
	roundOf(t, ctx, c, u, k)
	if got := k.days(id); len(got) != 1 {
		t.Fatalf("the log read whole again: %v on the server", got)
	}
}

// The choice is this computer's: a sync set up again keeps it, a sync next
// has the days without waiting for usageEvery, and only the days offered
// are taken.
func TestUsageDaysChoice(t *testing.T) {
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	newComputer(t).use(t)
	if err := SetUsageDays(AllUsageDays); !errors.Is(err, ErrOff) {
		t.Fatalf("no sync set up: %v, want ErrOff", err)
	}
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true, Usage: true}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -200)
	usage.Append(call(old, "deepseek-chat", 1))
	id, _ := usage.Computer()
	file := "/dav/magpie/usage/" + id + "-" + old.Format(time.DateOnly) + usageExt
	has := func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		_, ok := fake.files[file]
		return ok
	}
	if err := Now(ctx); err != nil || Status().UsageDays != 90 || has() {
		t.Fatalf("unset: %v, %+v, the old day there: %v", err, Status(), has())
	}
	for _, bad := range []int{0, 1, 91, -2} {
		if err := SetUsageDays(bad); err == nil {
			t.Fatalf("%d days taken", bad)
		}
	}
	if err := SetUsageDays(AllUsageDays); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil || Status().UsageDays != AllUsageDays || Status().UsageError != "" || !has() {
		t.Fatalf("every day: %v, %+v, the old day there: %v", err, Status(), has())
	}
	if err := Configure(cfg); err != nil || Status().UsageDays != AllUsageDays {
		t.Fatalf("set up again: %v, %d days", err, Status().UsageDays)
	}
	if err := SetUsageDays(90); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil || Status().UsageDays != 90 || has() {
		t.Fatalf("90 days again: %v, %+v, the old day there: %v", err, Status(), has())
	}
}

// Jianguoyun lists a folder 750 files at a time, the next page's address in
// a Link header: a longer history is listed whole. The password isn't sent
// to a page on another server, and pages that go round end.
func TestWebDAVListsEveryPage(t *testing.T) {
	var link func(page string) string
	asked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		asked = append(asked, page)
		if l := link(page); l != "" {
			w.Header().Set("Link", l)
		}
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/magpie/usage/a-2026-01-0%d%s</D:href><D:propstat><D:prop><D:resourcetype/><D:getetag>v</D:getetag></D:prop></D:propstat></D:response></D:multistatus>`, len(asked), usageExt)
	}))
	defer srv.Close()
	r, err := newRemote(Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "p", Usage: true})
	if err != nil {
		t.Fatal(err)
	}
	list := func(l func(string) string) (map[string]string, error) {
		link, asked = l, nil
		return r.(files).list(context.Background())
	}
	got, err := list(func(page string) string {
		return map[string]string{"": `</other>; rel="prev", </dav/magpie/usage/?page=2>; rel="next"`, "2": `<` + srv.URL + `/dav/magpie/usage/?page=3>; rel=next`}[page]
	})
	if err != nil || len(got) != 3 || len(asked) != 3 {
		t.Fatalf("three pages: %v, %v, asked %q", got, err, asked)
	}
	if got, err := list(func(string) string { return `<http://elsewhere.test/dav/>; rel="next"` }); err == nil || got != nil || len(asked) != 1 {
		t.Fatalf("a page on another server: %v, %v, asked %q", got, err, asked)
	}
	if got, err := list(func(string) string { return `<?page=2>; rel="next"` }); err == nil || got != nil || len(asked) != 2 {
		t.Fatalf("pages that go round: %v, %v, asked %q", got, err, asked)
	}
}

// GitHub's Contents API lists 1,000 files of a folder and says nothing of
// the rest, which three computers' year is past.
func TestGitHubListsPastAThousandFiles(t *testing.T) {
	f := newGithubFixture(t)
	c := githubConfig()
	r, err := newRemote(c)
	if err != nil {
		t.Fatal(err)
	}
	g := r.(*github)
	if err := g.write(context.Background(), "a-2026-01-01"+usageExt, []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	for key := range f.objects {
		if at, ok := strings.CutSuffix(key, "a-2026-01-01"+usageExt); ok {
			for i := range 1500 {
				f.objects[fmt.Sprintf("%sb-%d%s", at, i, usageExt)] = fmt.Appendf(nil, "sealed %d", i)
			}
			break
		}
	}
	f.mu.Unlock()
	got, err := g.list(context.Background())
	if err != nil || len(got) != 1501 || got["b-1499"+usageExt] != f.sha([]byte("sealed 1499")) {
		t.Fatalf("%d of 1501 files listed, %v", len(got), err)
	}
}
