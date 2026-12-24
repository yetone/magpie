package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// Every read of a subscription's accounts asked for all of them in the same
// second: the menu bar's number every three minutes, a page with the cards
// every minute, the hourly model lists, a remote magpie's Refresh. They are
// asked one after another now, and one nobody is using less often
// (usage_pace.go).

// pacedAsk is one request of an account.
type pacedAsk struct {
	user, path string
	at         time.Time
}

// pacedVendor is ChatGPT on loopback, telling accounts apart and noting
// when each was asked.
type pacedVendor struct {
	mu   sync.Mutex
	asks []pacedAsk
	used map[string]int // each account's share used; 12 without
	// hold, when set, runs before an account's /wham/usage is answered:
	// false answers 500
	hold func(user string, r *http.Request) bool
}

func (v *pacedVendor) set(user string, used int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.used == nil {
		v.used = map[string]int{}
	}
	v.used[user] = used
}

func (v *pacedVendor) holding(f func(user string, r *http.Request) bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.hold = f
}

// asked are the asks of path since the last call to forget, in order.
func (v *pacedVendor) asked(path string) (out []pacedAsk) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, a := range v.asks {
		if a.path == path {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b pacedAsk) int { return a.at.Compare(b.at) })
	return out
}

func (v *pacedVendor) users(path string) (out []string) {
	for _, a := range v.asked(path) {
		out = append(out, a.user)
	}
	slices.Sort(out)
	return out
}

func (v *pacedVendor) forget() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.asks = nil
}

const (
	usagePath        = "/backend-api/wham/usage"
	resetCreditsPath = "/backend-api/wham/rate-limit-reset-credits"
	modelsPath       = "/backend-api/codex/models"
)

// pacedAccounts signs Codex in (me@example.com, in use) and saves n-1 more
// ChatGPT accounts, all of them the fake's, with turns gap apart and all of
// them within spread. Nothing has been read yet.
func pacedAccounts(t *testing.T, n int, gap, spread time.Duration) (*pacedVendor, []string) {
	t.Helper()
	users := codexAccounts(t, n-1)
	v := &pacedVendor{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := time.Now()
		user := strings.TrimPrefix(r.Header.Get("ChatGPT-Account-Id"), "acct-")
		if user == "1" {
			user = "me@example.com"
		}
		v.mu.Lock()
		v.asks = append(v.asks, pacedAsk{user, r.URL.Path, at})
		hold := v.hold
		v.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case usagePath:
			if hold != nil && !hold(user, r) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			v.mu.Lock()
			used, ok := v.used[user]
			v.mu.Unlock()
			if !ok {
				used = 12
			}
			json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus",
				"rate_limit":               map[string]any{"primary_window": map[string]any{"used_percent": used, "limit_window_seconds": 18000, "reset_after_seconds": 14400}},
				"rate_limit_reset_credits": map[string]any{"available_count": 1}})
		case resetCreditsPath:
			json.NewEncoder(w).Encode(map[string]any{"credits": []any{map[string]any{"id": "c1", "status": "available",
				"expires_at": time.Now().Add(20 * 24 * time.Hour).UTC().Format(time.RFC3339)}}, "available_count": 1})
		case modelsPath:
			w.Write(codexListOf("gpt-6.1-sol", "gpt-6-luna"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	codexListedAt(t, srv.URL)
	resetUsed(t)
	forgetTurns()
	restore := PaceForTest(gap, spread)
	t.Cleanup(func() {
		// no read outlives the turns it was given, nor asks this server
		// once it is gone
		v.holding(nil)
		usedCache.Lock()
		for _, p := range usedCache.passes {
			p.hurry()
		}
		usedCache.Unlock()
		endReadsOut(t, "at the test's end")
		restore()
		forgetTurns()
	})
	return v, users
}

func forgetTurns() {
	forgetUsageReadings()
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	c := &subscriptionUsageCache
	c.Lock()
	c.data, c.at, c.asked, c.began = nil, time.Time{}, false, time.Time{}
	c.Unlock()
	usageComing.Lock()
	usageComing.m = nil
	usageComing.Unlock()
	usageWanted.Lock()
	usageWanted.at = nil
	usageWanted.Unlock()
	usageSeen.Store(0)
	accountWindowsAsked.Store(0)
}

// nextPass has the cards' next read begin now, as its minute being over
// does, and waits for it to end.
func nextPass(t *testing.T) []SubscriptionQuota {
	t.Helper()
	c := &subscriptionUsageCache
	c.Lock()
	c.at = time.Time{}
	c.Unlock()
	SubscriptionUsage(t.Context())
	return passOver(t)
}

// movedClock holds the accounts' clock where it is, to be moved by hand.
func movedClock(t *testing.T) (move func(time.Duration) time.Time) {
	t.Helper()
	var mu sync.Mutex
	now := time.Now()
	loginNow = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	t.Cleanup(func() { endReadsOut(t, "before the clock goes back"); loginNow = time.Now })
	return func(d time.Duration) time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
		return now
	}
}

// gate is what a held answer waits for: open lets it go, as the test's end
// does.
func gate(t *testing.T) (shut <-chan struct{}, open func()) {
	c := make(chan struct{})
	open = sync.OnceFunc(func() { close(c) })
	t.Cleanup(open)
	return c, open
}

// await fails the test when c isn't closed in a minute.
func await(t *testing.T, c <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(time.Minute):
		t.Fatalf("%s: not in a minute", what)
	}
}

// passOver waits for the cards' read under way to end, and is the cards.
func passOver(t *testing.T) []SubscriptionQuota {
	t.Helper()
	c := &subscriptionUsageCache
	for {
		c.Lock()
		done, data := c.pending, c.data
		c.Unlock()
		if done == nil {
			return data
		}
		await(t, done, "the end of the read under way")
	}
}

// inTurn fails unless the i-th ask came i gaps or more after start: a turn
// is never early, however busy the machine.
func inTurn(t *testing.T, what string, asks []pacedAsk, n int, start time.Time, gap time.Duration) {
	t.Helper()
	if len(asks) != n {
		t.Errorf("%s: %d asks, want %d", what, len(asks), n)
	}
	for i, a := range asks {
		if after := a.at.Sub(start); after < time.Duration(i)*gap {
			t.Errorf("%s: ask %d of %d (%s) came %s after the start, want %s or later", what, i+1, len(asks), a.user, after, time.Duration(i)*gap)
			return
		}
	}
}

// With 1, 5 and 30 accounts, each of what reads them all asks the one in
// use first and the others a gap apart, the reset credits with them, and
// has every account's number in the end.
func TestUsageAsksOneAccountAfterAnother(t *testing.T) {
	const gap, spread = 60 * time.Millisecond, 600 * time.Millisecond
	reads := []struct {
		name string
		read func(t *testing.T, users []string) map[string]SubscriptionQuota
	}{
		{"cards", func(t *testing.T, users []string) map[string]SubscriptionQuota {
			got := map[string]SubscriptionQuota{}
			for _, q := range nextPass(t) {
				if q.Provider == "codex" {
					got[q.User] = q
				}
			}
			return got
		}},
		{"cards, pressed", func(t *testing.T, users []string) map[string]SubscriptionQuota {
			AskUsage()
			SubscriptionUsage(Asked(t.Context()))
			got := map[string]SubscriptionQuota{}
			for _, q := range passOver(t) {
				if q.Provider == "codex" {
					got[q.User] = q
				}
			}
			return got
		}},
		{"editor", func(t *testing.T, users []string) map[string]SubscriptionQuota {
			return LoginUsage(t.Context(), "codex")
		}},
		{"routing", func(t *testing.T, users []string) map[string]SubscriptionQuota {
			// known already, so nobody waits for all of them
			usedCache.Lock()
			usedCache.m["codex"] = map[string]Allowance{}
			usedCache.Unlock()
			Allowances("codex")
			usedCache.Lock()
			done := usedCache.loading["codex"]
			usedCache.Unlock()
			if done == nil {
				t.Fatal("routing read nothing")
			}
			await(t, done, "routing's read")
			got := map[string]SubscriptionQuota{}
			for user, a := range Allowances("codex") {
				used, _ := a.For("gpt-6-luna", time.Now())
				got[user] = SubscriptionQuota{Windows: []QuotaWindow{{Used: used}}}
			}
			return got
		}},
	}
	for _, r := range reads {
		for _, n := range []int{1, 5, 30} {
			t.Run(fmt.Sprintf("%s/%d", r.name, n), func(t *testing.T) {
				v, users := pacedAccounts(t, n, gap, spread)
				start := time.Now()
				got := r.read(t, users)
				if failed := unread(users, got); len(failed) > 0 {
					t.Errorf("%d of %d accounts not read:\n%s", len(failed), n, shortList(failed))
				}
				each := min(gap, spread/time.Duration(n))
				asks := v.asked(usagePath)
				inTurn(t, "usage", asks, n, start, each)
				inTurn(t, "reset credits", v.asked(resetCreditsPath), n, start, each)
			})
		}
	}
}

// The turns themselves: the accounts in use at once, the last of any
// number within usageSpread, and two passes that overlap share them.
func TestUsageTurns(t *testing.T) {
	t.Cleanup(func() { usageComing.Lock(); usageComing.m = nil; usageComing.Unlock() })
	oldGap := usageGap
	usageGap = 1200 * time.Millisecond
	t.Cleanup(func() { usageGap = oldGap })
	now := time.Now()
	names := func(n int, of string) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf("%s%d", of, i))
		}
		return out
	}
	for _, c := range []struct {
		n   int
		gap time.Duration
	}{{1, 1200 * time.Millisecond}, {5, 1200 * time.Millisecond}, {30, 8 * time.Second / 30}, {400, 20 * time.Millisecond}} {
		usageComing.Lock()
		usageComing.m = nil
		usageComing.Unlock()
		at := takeTurns("h", names(c.n, "a"), 1, now)
		for i := range at {
			if d := at[i].Sub(now); d != time.Duration(i)*c.gap || d > usageSpread {
				t.Fatalf("%d accounts: turn %d at %s, want %s and within %s", c.n, i, d, time.Duration(i)*c.gap, usageSpread)
			}
		}
	}
	usageComing.Lock()
	usageComing.m = nil
	usageComing.Unlock()
	first := takeTurns("h", names(4, "a"), 1, now)
	// one in use there is at once, whatever is coming; those with a turn
	// keep it; a new one comes after them; another vendor's is its own
	again := takeTurns("h", []string{"b0", "a1", "a3", "b1"}, 1, now)
	if want := []time.Time{now, first[1], first[3], first[3].Add(1200 * time.Millisecond)}; !slices.Equal(again, want) {
		t.Fatalf("a second pass's turns %v, want %v", again, want)
	}
	if other := takeTurns("other", names(2, "c"), 1, now); !other[1].Equal(now.Add(1200 * time.Millisecond)) {
		t.Fatalf("another vendor's second account at %s", other[1].Sub(now))
	}
	// however much is coming, no turn is past usageSpread
	for i := range 5 {
		for _, at := range takeTurns("h", names(6, fmt.Sprintf("p%d-", i)), 0, now) {
			if at.Sub(now) > usageSpread {
				t.Fatalf("pass %d: a turn %s away", i, at.Sub(now))
			}
		}
	}
}

// An account whose answer takes long holds back none after it: they are
// all asked while it is still out.
func TestUsageSlowAccountHoldsBackNone(t *testing.T) {
	v, users := pacedAccounts(t, 5, 20*time.Millisecond, 8*time.Second)
	others := make(chan struct{})
	var mu sync.Mutex
	left := len(users) - 1
	slow := users[0]
	v.holding(func(user string, r *http.Request) bool {
		if user != slow {
			mu.Lock()
			if left--; left == 0 {
				close(others)
			}
			mu.Unlock()
			return true
		}
		select {
		case <-others:
			return true
		case <-r.Context().Done(): // given up on with the others not asked
			return false
		}
	})
	if failed := unread(users, LoginUsage(t.Context(), "codex")); len(failed) > 0 {
		t.Fatalf("not read:\n%s", shortList(failed))
	}
}

// An account the vendor answers with an error keeps the number it had, and
// no other goes without. It is asked again at the next pass, idle as it is.
func TestUsageFailedAccountKeepsItsNumber(t *testing.T) {
	v, users := pacedAccounts(t, 5, 10*time.Millisecond, 8*time.Second)
	move := movedClock(t)
	nextPass(t)
	bad := users[1]
	for _, u := range users {
		v.set(u, 40)
	}
	v.holding(func(user string, _ *http.Request) bool { return user != bad })
	v.forget()
	move(20 * time.Minute)
	cards := nextPass(t)
	for _, u := range users {
		q := cardOf(cards, "codex", u)
		if q == nil || len(q.Windows) != 1 {
			t.Fatalf("%s has no card with a number: %+v", u, q)
		}
		want := 40.0
		if u == bad {
			want = 12
		}
		if q.Windows[0].Used != want || (q.ReadError != "") != (u == bad) {
			t.Errorf("%s: %v%% used, read error %q", u, q.Windows[0].Used, q.ReadError)
		}
	}
	v.holding(nil)
	v.forget()
	move(time.Minute)
	nextPass(t)
	if got := v.users(usagePath); !slices.Contains(got, bad) || !slices.Contains(got, "me@example.com") || len(got) != 2 {
		t.Errorf("a minute later asked %v, want the one in use and the one that failed", got)
	}
}

// The one in use is read at every pass; the others every 15 minutes, 5 with
// the cards in sight or an alert set; a pressed refresh reads them all.
func TestUsageIdleAccountsReadLessOften(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	move := movedClock(t)
	all := slices.Sorted(slices.Values(users))
	me := []string{"me@example.com"}
	pass := func(what string, after time.Duration, want []string) {
		t.Helper()
		move(after)
		v.forget()
		nextPass(t)
		if got := v.users(usagePath); !slices.Equal(got, want) {
			t.Errorf("%s: asked %v, want %v", what, got, want)
		}
		if got := v.users(resetCreditsPath); !slices.Equal(got, want) {
			t.Errorf("%s: reset credits asked of %v, want %v", what, got, want)
		}
	}
	pass("the first", 0, all)
	for i := range 3 {
		pass(fmt.Sprintf("menu bar, %d minutes on", 3*(i+1)), 3*time.Minute, me)
	}
	pass("menu bar, 12 minutes on", 3*time.Minute, all) // 15 by the next one
	for i := range 3 {
		UsageSeen()
		pass(fmt.Sprintf("in sight, %d minutes on", i+1), time.Minute, me)
	}
	UsageSeen()
	pass("in sight, 4 minutes on", time.Minute, all)

	// an alert set: as in sight
	s := settings.Load()
	s.UsageAlert = 80
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	pass("an alert, 3 minutes on", 3*time.Minute, all) // 6 by the next one
	pass("an alert, a minute later", time.Minute, me)

	v.forget()
	move(31 * time.Second)
	AskUsage()
	SubscriptionUsage(Asked(t.Context()))
	passOver(t)
	if got := v.users(usagePath); !slices.Equal(got, all) {
		t.Errorf("a pressed refresh asked %v, want every account", got)
	}
}

// What makes an account one in use besides Codex being signed in to it: it
// answered lately, or a gateway key's limit asked for its number.
func TestUsageInUseAccounts(t *testing.T) {
	_, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	now := time.Now()
	ls := Logins("codex")
	in := func(served map[string]time.Time) (out []string) {
		for _, l := range usageInUse("codex", ls, served, now) {
			out = append(out, l.User)
		}
		slices.Sort(out)
		return out
	}
	if got := in(nil); !slices.Equal(got, []string{"me@example.com"}) {
		t.Errorf("nothing served: %v", got)
	}
	served := map[string]time.Time{
		"codex@" + users[0]: now.Add(-14 * time.Minute),
		"codex@" + users[1]: now.Add(-3 * time.Hour),
	}
	if got := in(served); !slices.Equal(got, []string{"me@example.com", users[0]}) {
		t.Errorf("one served 14 minutes ago: %v", got)
	}
	delete(served, "codex@"+users[0])
	if got := in(served); !slices.Equal(got, []string{"me@example.com", users[1]}) {
		t.Errorf("the last one served, hours ago: %v", got)
	}
	wantUsage("codex", users[2])
	if got := in(nil); !slices.Equal(got, []string{"me@example.com", users[2]}) {
		t.Errorf("one a key's limit goes by: %v", got)
	}
}

// The accounts in use have the first turns, though the others were read
// longer ago.
func TestUsageInUseTurnsFirst(t *testing.T) {
	const gap = time.Second
	_, users := pacedAccounts(t, 5, gap, 8*time.Second)
	inUse := []string{"me@example.com", users[2]}
	wantUsage("codex", users[2])
	now := time.Now()
	loginUsageCache.Lock()
	loginUsageCache.m = map[string]loginUsageEntry{}
	for i, u := range users {
		age := time.Duration(20+i) * time.Minute
		if slices.Contains(inUse, u) {
			age = 2 * time.Minute
		}
		loginUsageCache.m["codex/"+u] = loginUsageEntry{at: now.Add(-age)}
	}
	loginUsageCache.Unlock()
	p := &usagePass{}
	p.plan(t.Context(), Logins("codex"))
	if len(p.turns) != len(users) {
		t.Fatalf("%d turns, want %d", len(p.turns), len(users))
	}
	start := p.turns["codex/"+users[0]].at
	for _, turn := range p.turns {
		if turn.at.Before(start) {
			start = turn.at
		}
	}
	for u, turn := range p.turns {
		in := slices.Contains(inUse, strings.TrimPrefix(u, "codex/"))
		if after := turn.at.Sub(start); in != (after <= gap) || in == turn.late {
			t.Errorf("%s, in use %v: its turn %s after the first, late %v", u, in, after, turn.late)
		}
	}
}

// A command that shows nothing until the last answer has them all asked at
// once, however long the turns: each answer here waits for every account's
// ask.
func TestUsageTogetherTakesNoTurns(t *testing.T) {
	for _, r := range []struct {
		name string
		read func(ctx context.Context) map[string]SubscriptionQuota
	}{
		{"cards", func(ctx context.Context) map[string]SubscriptionQuota {
			got := map[string]SubscriptionQuota{}
			for _, q := range SubscriptionUsage(ctx) {
				if q.Provider == "codex" {
					got[q.User] = q
				}
			}
			return got
		}},
		{"rows", func(ctx context.Context) map[string]SubscriptionQuota { return LoginUsageShown(ctx, "codex") }},
	} {
		t.Run(r.name, func(t *testing.T) {
			v, users := pacedAccounts(t, 5, time.Hour, 24*time.Hour)
			all, open := gate(t)
			var mu sync.Mutex
			asked := map[string]bool{}
			v.holding(func(user string, _ *http.Request) bool {
				mu.Lock()
				asked[user] = true
				if len(asked) == len(users) {
					open()
				}
				mu.Unlock()
				<-all
				return true
			})
			ctx, cancel := context.WithTimeout(Together(Asked(t.Context())), 20*time.Second)
			defer cancel()
			got := r.read(ctx)
			open()
			if failed := unread(users, got); len(failed) > 0 {
				t.Errorf("%d of %d accounts not read:\n%s", len(failed), len(users), shortList(failed))
			}
		})
	}
}

// Routing goes by a number over a minute old once, and has the account
// read in the background at that moment, in use or not: the request isn't
// held for it, and the next one goes by the new number.
func TestRoutingReadsAnOldIdleNumber(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	idle := users[2]
	used := func() float64 {
		u, _ := Allowances("codex")[idle].For("gpt-6-luna", time.Now())
		return u
	}
	if u := used(); u != 12 {
		t.Fatalf("at first %v%%", u)
	}
	// what the menu bar's number leaves behind: the one in use read since,
	// the idle one 14 minutes old
	old := time.Now().Add(-14 * time.Minute)
	usedCache.Lock()
	usedCache.at["codex"] = old
	usedCache.Unlock()
	loginUsageCache.Lock()
	e := loginUsageCache.m["codex/"+idle]
	e.at = old
	loginUsageCache.m["codex/"+idle] = e
	loginUsageCache.Unlock()
	v.set(idle, 97)
	v.forget()
	asked := make(chan struct{})
	answer, open := gate(t)
	v.holding(func(user string, r *http.Request) bool {
		if user == idle {
			close(asked)
			<-answer
		}
		return true
	})
	if u := used(); u != 12 { // while the vendor hasn't answered
		t.Fatalf("the request went by %v%%, want the number there was", u)
	}
	await(t, asked, "the idle account's ask")
	usedCache.Lock()
	done := usedCache.loading["codex"]
	usedCache.Unlock()
	open()
	await(t, done, "routing's read")
	if u := used(); u != 97 {
		t.Fatalf("the next request went by %v%%, want 97", u)
	}
	if got := v.users(usagePath); !slices.Equal(got, []string{idle}) {
		t.Errorf("asked %v: only %s was old", got, idle)
	}
}

// A gateway key's limit that goes by a window of an account nobody uses has
// it read when its number is too old, without waiting for it.
func TestKeyLimitReadsItsIdleAccount(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	idle := users[3]
	move := movedClock(t)
	nextPass(t)
	// the reading of the account's 5 hours, as keepLast has it
	used, _, known := AccountWindowUsed("codex/"+idle, "5 hours", 80, move(0))
	if !known || used != 12 {
		t.Fatalf("at first %v%%, known %v", used, known)
	}
	for range 3 { // the menu bar's
		move(3 * time.Minute)
		nextPass(t)
	}
	v.set(idle, 79)
	v.forget()
	asked := make(chan struct{})
	answer, open := gate(t)
	v.holding(func(user string, r *http.Request) bool {
		if user == idle {
			close(asked)
			<-answer
		}
		return true
	})
	c := &subscriptionUsageCache
	c.Lock()
	c.at = time.Time{}
	c.Unlock()
	now := move(2 * time.Minute)
	if used, _, _ := AccountWindowUsed("codex/"+idle, "5 hours", 80, now); used != 12 {
		t.Fatalf("held for the vendor: %v%%", used)
	}
	await(t, asked, "the idle account's ask")
	open()
	endReadsOut(t, "the key's read")
	if used, _, _ := AccountWindowUsed("codex/"+idle, "5 hours", 80, now); used != 79 {
		t.Fatalf("then %v%%, want 79", used)
	}
	if got := v.users(usagePath); !slices.Equal(got, []string{"me@example.com", idle}) {
		t.Errorf("asked %v, want the one in use and the key's", got)
	}
}

// The first request waits for its accounts' numbers, so none waits a turn.
func TestFirstRequestWaitsForNoTurn(t *testing.T) {
	_, users := pacedAccounts(t, 5, time.Hour, 24*time.Hour)
	old := firstWait
	firstWait = time.Minute
	t.Cleanup(func() { firstWait = old })
	al := Allowances("codex")
	for _, u := range users {
		if _, ok := al[u]; !ok {
			t.Errorf("%s isn't known to the first request", u)
		}
	}
}

// One account asked for by name is read at once, whatever turns the others
// are waiting for: one card's refresh, the switch of an account that ran
// out, a careful limit's read. What it said isn't lost to the pass's older
// reading of it.
func TestUsageOfOneAccountTakesNoTurn(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Hour, 24*time.Hour)
	one := users[1]
	entered := make(chan struct{})
	answer, open := gate(t)
	var once sync.Once
	v.holding(func(user string, r *http.Request) bool {
		if user == "me@example.com" {
			once.Do(func() { close(entered); <-answer })
		}
		return true
	})
	usedCache.Lock()
	usedCache.m["codex"] = map[string]Allowance{}
	usedCache.Unlock()
	Allowances("codex")
	await(t, entered, "the ask of the one in use")
	usedCache.Lock()
	pass, done := usedCache.passes["codex"], usedCache.loading["codex"]
	usedCache.Unlock()

	v.set(one, 55)
	if !ReadUsageNow(t.Context(), "codex", one) {
		t.Fatal("not read")
	}
	known := func(user string) float64 {
		u, _ := Allowances("codex")[user].For("gpt-6-luna", time.Now())
		return u
	}
	if u := known(one); u != 55 {
		t.Errorf("read by name: %v%%, want 55", u)
	}
	if got := someLoginUsage(t.Context(), "codex", users[2])[users[2]]; len(got.Windows) != 1 {
		t.Errorf("the switch's read: %+v", got)
	}
	RefreshUsage(t.Context(), "codex", users[3])
	if got := v.users(usagePath); !slices.Equal(got, []string{"me@example.com", one, users[2], users[3]}) {
		t.Errorf("asked %v", got)
	}
	open()
	pass.hurry()
	await(t, done, "the pass")
	if u := known(one); u != 55 {
		t.Errorf("after the pass %v%%, want 55", u)
	}
	for _, u := range users {
		if a := Allowances("codex")[u]; len(a) == 0 {
			t.Errorf("%s isn't known after the pass", u)
		}
	}
}

// A page that asks again gets the accounts in use as soon as they are in,
// with every other card there at its last number; no card goes empty or
// away while its account waits.
func TestUsageCardsInParts(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	nextPass(t)
	for _, u := range users {
		v.set(u, 40)
	}
	answer, open := gate(t)
	v.holding(func(user string, r *http.Request) bool {
		if user != "me@example.com" {
			<-answer
		}
		return true
	})
	AskUsage()
	cards := SubscriptionUsage(InParts(Asked(t.Context())))
	if !SubscriptionUsageReading() {
		t.Error("the page isn't told more is coming")
	}
	for _, u := range users {
		want := 12.0
		if u == "me@example.com" {
			want = 40
		}
		q := cardOf(cards, "codex", u)
		if q == nil || len(q.Windows) != 1 || q.Windows[0].Used != want {
			t.Errorf("%s, others still being read: %+v, want %v%%", u, q, want)
		}
	}
	open()
	cards = passOver(t)
	for _, u := range users {
		if q := cardOf(cards, "codex", u); q == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 {
			t.Errorf("%s in the end: %+v, want 40%%", u, q)
		}
	}
}

// waits is q at its last number, 12%, told when that was read and nothing
// of a failure; failed is it at that number told why the read failed.
func waits(q *SubscriptionQuota) bool {
	return q != nil && len(q.Windows) == 1 && q.Windows[0].Used == 12 && q.ReadAt != nil && q.AsOf == nil && !q.ReadDeferred && q.ReadError == ""
}

func failed(q *SubscriptionQuota) bool {
	return q != nil && len(q.Windows) == 1 && q.Windows[0].Used == 12 && q.AsOf != nil && !q.ReadDeferred && strings.Contains(q.ReadError, "500")
}

// Just started, an account whose turn is to come is at its last number on
// the page, told when that was read and not that the read failed. Whoever
// doesn't ask again (an alert) is still told it is a number kept. One whose
// read did fail says so, while it waits to be read again too.
func TestCardsToComeAfterAStart(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	nextPass(t)
	forgetUsageReadings()
	c := &subscriptionUsageCache
	c.Lock()
	c.data, c.at = nil, time.Time{}
	c.Unlock()
	broken := users[1]
	for _, u := range users {
		v.set(u, 40)
	}
	answer, open := gate(t)
	v.holding(func(user string, r *http.Request) bool {
		if user != "me@example.com" {
			<-answer
		}
		return user != broken
	})
	AskUsage()
	page := SubscriptionUsage(InParts(Asked(t.Context())))
	again := SubscriptionUsage(InParts(t.Context()))
	other := SubscriptionUsage(t.Context())
	for _, u := range users {
		if u == "me@example.com" {
			if q := cardOf(page, "codex", u); q == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 {
				t.Errorf("the one in use: %+v, want 40%%", q)
			}
			continue
		}
		for what, cards := range map[string][]SubscriptionQuota{"the page": page, "the page again": again} {
			if q := cardOf(cards, "codex", u); !waits(q) {
				t.Errorf("%s, %s to come: %+v, want 12%% and when that was read", what, u, q)
			}
		}
		if q := cardOf(other, "codex", u); q == nil || q.AsOf == nil || q.ReadError != errStillReading {
			t.Errorf("%s, asked once: %+v, want a reading kept", u, q)
		}
	}
	open()
	for _, q := range passOver(t) {
		if q.User == broken {
			if !failed(&q) {
				t.Errorf("%s, its read failed: %+v, want 12%% and why", q.User, q)
			}
		} else if q.Provider == "codex" && (q.AsOf != nil || q.ReadError != "" || q.Windows[0].Used != 40) {
			t.Errorf("%s in the end: %+v, want 40%%", q.User, q)
		}
	}

	answer, open = gate(t)
	AskUsage()
	page = SubscriptionUsage(InParts(Asked(t.Context())))
	if !SubscriptionUsageReading() {
		t.Error("the page isn't told more is coming")
	}
	if q := cardOf(page, "codex", broken); !failed(q) {
		t.Errorf("%s, its last read failed, to be read again: %+v, want 12%% and why", broken, q)
	}
	if q := cardOf(page, "codex", users[0]); q == nil || q.AsOf != nil || q.ReadError != "" || q.Windows[0].Used != 40 {
		t.Errorf("%s, read well, to be read again: %+v, want 40%%", users[0], q)
	}
	open()
	passOver(t)
}

// A refresh the user presses isn't answered by a timed read that leaves
// accounts out: it reads them all, and the older read doesn't end it.
func TestPressedRefreshOvertakesATimedRead(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	move := movedClock(t)
	nextPass(t)
	move(3 * time.Minute)
	v.forget()
	entered := make(chan struct{})
	answer, open := gate(t)
	var once sync.Once
	v.holding(func(user string, r *http.Request) bool {
		if user == "me@example.com" {
			once.Do(func() { close(entered); <-answer })
		}
		return true
	})
	c := &subscriptionUsageCache
	c.Lock()
	c.at = time.Time{}
	c.Unlock()
	SubscriptionUsage(t.Context()) // timed: the one in use alone
	await(t, entered, "the ask of the one in use")
	for _, u := range users {
		v.set(u, 70)
	}
	AskUsage()
	done := make(chan []SubscriptionQuota, 1)
	go func() { done <- SubscriptionUsage(Asked(t.Context())) }()
	// its accounts are all asked while the timed read is still out
	for start := time.Now(); len(v.users(usagePath)) < len(users); time.Sleep(time.Millisecond) {
		if time.Since(start) > time.Minute {
			t.Fatalf("asked only %v", v.users(usagePath))
		}
	}
	open()
	cards := <-done
	for _, u := range users[:4] {
		if q := cardOf(cards, "codex", u); q == nil || len(q.Windows) != 1 || q.Windows[0].Used != 70 {
			t.Errorf("%s: %+v, want 70%%", u, q)
		}
	}
}

// The editor's list is answered as the cards are: those in use at once, the
// others at their last number till they are read, one never read left out.
func TestEditorUsageInParts(t *testing.T) {
	v, users := pacedAccounts(t, 5, time.Millisecond, 8*time.Second)
	before, never, broken, lost := users[0], users[1], users[2], users[3]
	if got := LoginUsageByIDs(t, []string{before, broken}); got != 12 {
		t.Fatalf("an account by its id: %v%%", got)
	}
	forgetUsageReadings()
	for _, u := range users {
		v.set(u, 40)
	}
	answer, open := gate(t)
	v.holding(func(user string, r *http.Request) bool {
		if user == before || user == never {
			<-answer
		}
		return user != broken && user != lost
	})
	got, more := LoginUsageParts(t.Context(), "codex")
	if !more {
		t.Error("the editor isn't told more is coming")
	}
	if q := got["me@example.com"]; len(q.Windows) != 1 || q.Windows[0].Used != 40 {
		t.Errorf("the one in use: %+v", q)
	}
	// read, and it failed, with the others still to come: said at once, and
	// the one with no number to show has no place kept for one
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		q, none := got[broken], got[lost]
		if failed(&q) && strings.Contains(none.Error, "500") {
			break
		} else if !failed(&q) && !waits(&q) || time.Since(start) > time.Minute {
			t.Fatalf("one whose read fails: %+v, want 12%% and why; one never read whose read fails: %+v, want why", q, none)
		}
		if got, more = LoginUsageParts(t.Context(), "codex"); !more {
			t.Error("the editor isn't told more is coming")
		}
	}
	if q := got[before]; !waits(&q) {
		t.Errorf("one read before: %+v, want its last number and when that was read", q)
	}
	if q, ok := got[never]; ok {
		t.Errorf("one never read is said to have %+v", q)
	}
	open()
	endReadsOut(t, "the editor's read")
	got, more = LoginUsageParts(t.Context(), "codex")
	if more {
		t.Error("more is said to come with everything read")
	}
	for _, u := range users {
		if q := got[u]; u == lost {
			if !strings.Contains(q.Error, "500") {
				t.Errorf("%s in the end: %+v, want why", u, q)
			}
		} else if u == broken {
			if !failed(&q) {
				t.Errorf("%s in the end: %+v, want 12%% and why", u, q)
			}
		} else if len(q.Windows) != 1 || q.Windows[0].Used != 40 {
			t.Errorf("%s in the end: %+v", u, q)
		}
	}
	if n := len(v.asked(usagePath)); n != len(users)+2 {
		t.Errorf("%d asks for %d accounts", n, len(users))
	}
}

// LoginUsageByIDs is the share used of the accounts users, each asked for
// by its id.
func LoginUsageByIDs(t *testing.T, users []string) (used float64) {
	t.Helper()
	for _, u := range users {
		q, ok := LoginUsageByID(t.Context(), "codex", LoginID("codex", u))
		if !ok || len(q.Windows) != 1 {
			t.Fatalf("%s: %+v", u, q)
		}
		used = q.Windows[0].Used
	}
	return used
}

// A remote magpie's Refresh of all of a gateway key's cards asks one
// account after another too.
func TestRefreshEachAsksInTurn(t *testing.T) {
	const gap = 60 * time.Millisecond
	v, users := pacedAccounts(t, 5, gap, 8*time.Second)
	var cards []SubscriptionQuota
	for _, u := range users {
		cards = append(cards, SubscriptionQuota{Provider: "codex", User: u})
	}
	start := time.Now()
	RefreshEach(t.Context(), cards)
	inTurn(t, "usage", v.asked(usagePath), len(users), start, gap)
}

// The accounts' model lists, fetched with nobody waiting for them, a gap
// apart; with someone waiting, one after the other's answer as before.
// Out of time, those not asked are asked at the next fetch.
func TestModelListsAskInTurn(t *testing.T) {
	const gap = 60 * time.Millisecond
	v, users := pacedAccounts(t, 5, gap, 8*time.Second)
	for _, u := range users[:4] {
		if err := SetLoginOn("codex", u, true); err != nil {
			t.Fatal(err)
		}
	}
	codexSavedAsked.Lock()
	was := codexSavedAsked.m
	codexSavedAsked.m = map[string]time.Time{}
	codexSavedAsked.Unlock()
	t.Cleanup(func() {
		codexSavedAsked.Lock()
		codexSavedAsked.m = was
		codexSavedAsked.Unlock()
	})
	cut, cancel := context.WithCancel(paced(t.Context()))
	cancel()
	codexFetchSaved(cut)
	if n := len(v.asked(modelsPath)); n != 0 {
		t.Fatalf("%d asks with no time left", n)
	}
	start := time.Now()
	codexFetchSaved(paced(t.Context()))
	inTurn(t, "models", v.asked(modelsPath), len(users)-1, start.Add(gap), gap) // the one in use is asked before them
	for _, u := range users[:4] {
		if ids, _, ok := catalog.LiveShared(accountModels("codex", u)); !ok || len(ids) == 0 {
			t.Errorf("%s has no list", u)
		}
	}
}
