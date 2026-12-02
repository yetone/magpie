package budget

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A key's account limit can stop at a share of the account's window
// (pppuuu on Discord): once the vendor reports the account's week 80%
// used, the key is refused whatever it spent itself, and the rest is the
// owner's. A share magpie can't read holds the key too, a key limit
// failing closed, and its 429 asks again in a minute, not at a reset.
func TestAccountStopAtShareOfWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Cleanup(Forget)
	// the window is read once the limit is set: an account's limit counts
	// from when it was set (Since), so the clock starts after that
	var now, start, reset time.Time
	clock := func() {
		now = time.Now().Round(0)
		start, reset = now.Add(-2*24*time.Hour), now.Add(5*24*time.Hour)
	}
	clock()
	t.Cleanup(provider.AccountWindowVia(func(account, name string, at time.Time) (time.Time, time.Time, bool) {
		if account != "codex/me@example.com" || name != "Weekly" {
			return time.Time{}, time.Time{}, false
		}
		return start, reset, true
	}))
	type reading struct {
		used  float64
		known bool
	}
	read := reading{42, true}
	var stops []float64
	t.Cleanup(provider.AccountWindowUsedVia(func(account, name string, stop float64, at time.Time) (float64, time.Time, bool) {
		stops = append(stops, stop)
		if account != "codex/me@example.com" || name != "Weekly" || !read.known {
			return 0, time.Time{}, false
		}
		return read.used, reset, true
	}))

	if _, err := access.Update("add-key", access.Change{Name: "Friend"}); err != nil {
		t.Fatal(err)
	}
	ks, _ := access.List()
	k := ks[0]
	// a stop belongs to an account's window, from 1 to 100
	for _, l := range []access.Limit{
		{Period: "week", UsedPct: 80},
		{Period: "account", Account: "codex/me@example.com", AccountWindow: "Weekly", UsedPct: 101},
		{Period: "account", Account: "codex/me@example.com", AccountWindow: "Weekly", UsedPct: -1},
	} {
		if _, err := access.Update("limit-key", access.Change{Key: k.ID, Limit: &l}); err == nil {
			t.Fatalf("taken: %+v", l)
		}
	}
	// a stop alone is a limit
	if _, err := access.Update("limit-key", access.Change{Key: k.ID, Limit: &access.Limit{Period: "account", Account: "codex/me@example.com", AccountWindow: "Weekly", UsedPct: 80}}); err != nil {
		t.Fatal(err)
	}
	ks, _ = access.List()
	k = ks[0]
	if k.Limit == nil || k.Limit.UsedPct != 80 {
		t.Fatalf("kept: %+v", k.Limit)
	}
	who := access.Identity{KeyID: k.ID, KeyName: k.Name, Limit: k.Limit, More: k.More}
	if !who.Limited() {
		t.Fatal("a key with a stop alone isn't held to a limit")
	}
	refused := func(at time.Time) *Refusal {
		t.Helper()
		Forget()
		_, r := Reserve(who, -1, "", at)
		return r
	}
	clock()
	if !k.Limit.Since.After(start) || k.Limit.Since.After(now) {
		t.Fatalf("since %v, window %v to %v", k.Limit.Since, start, now)
	}
	Append(usage.Record{Time: now, Provider: "p", Model: "m", Input: 5_000_000, Status: 200, CallerKeyID: k.ID})

	// 42% of 80: let through, whatever the key spent
	if r := refused(now); r != nil {
		t.Fatalf("refused below the stop: %v", r)
	}
	st := All(k, now)[0]
	if st.UsedPct != 80 || st.AccountUsed != 42 || st.AccountUsedUnknown || st.Stopped || st.Spent || st.Tokens != 5_000_000 {
		t.Fatalf("status below: %+v", st)
	}
	if len(stops) == 0 || stops[0] != 80 {
		t.Fatalf("the stop wasn't passed to the reading: %v", stops)
	}

	// at the stop: refused until the window resets
	read = reading{80, true}
	r := refused(now)
	if r == nil {
		t.Fatal("not refused at 80% of 80%")
	}
	if !strings.Contains(r.Error(), "stops at 80% used of the Weekly window of codex/me@example.com, which is 80% used") || !strings.Contains(r.Error(), "resets at") {
		t.Errorf("refusal: %s", r.Error())
	}
	if got := r.RetryAfter(now); got < 5*86400-1 || got > 5*86400+1 || !r.ResetAt().Equal(reset) {
		t.Errorf("retry after %ds, at %v", got, r.ResetAt())
	}
	st = All(k, now)[0]
	if !st.Stopped || !st.Spent || st.AccountUsed != 80 {
		t.Fatalf("status at the stop: %+v", st)
	}
	if b := Binding(All(k, now)); b == nil || !b.Stopped {
		t.Fatalf("binding: %+v", b)
	}
	if sp := Spent(who, now); len(sp) != 0 {
		t.Fatalf("a whole-key stop is a scope: %+v", sp)
	}

	// can't be read: refused, asked again in a minute
	read = reading{}
	r = refused(now)
	if r == nil {
		t.Fatal("let through on a share not read")
	}
	if !r.AccountUsedUnknown || !strings.Contains(r.Error(), "can't read how much of that window is used now") || r.RetryAfter(now) != 60 {
		t.Errorf("unknown: %+v %s retry %d", r.Status, r.Error(), r.RetryAfter(now))
	}
	if d := time.Until(r.ResetAt()); d < 50*time.Second || d > 70*time.Second {
		t.Errorf("unknown asks again in %v", d)
	}
	if st := All(k, now)[0]; !st.AccountUsedUnknown || !st.Stopped || !st.Spent {
		t.Errorf("unknown status: %+v", st)
	}

	// a token cap spent beside an unknown share: the cap's refusal, at the reset
	if _, err := access.Update("limit-key", access.Change{Key: k.ID, Limit: &access.Limit{Period: "account", Account: "codex/me@example.com", AccountWindow: "Weekly", Tokens: 1000, UsedPct: 80}}); err != nil {
		t.Fatal(err)
	}
	ks, _ = access.List()
	who.Limit = ks[0].Limit
	r = refused(now)
	if r == nil || !strings.Contains(r.Error(), "has used 5000000 of its 1000") || r.RetryAfter(now) < 5*86400-1 {
		t.Fatalf("capped: %v", r)
	}
}

// Binding names the limit nearest its stop: a stop at 50% read 45% is
// fuller than a token cap a tenth used.
func TestAccountStopShareInBinding(t *testing.T) {
	all := []Status{
		{Period: "day", TokenLimit: 1000, Tokens: 100},
		{Period: "account", UsedPct: 50, AccountUsed: 45},
	}
	if b := Binding(all); b == nil || b.UsedPct != 50 {
		t.Fatalf("binding: %+v", b)
	}
}
