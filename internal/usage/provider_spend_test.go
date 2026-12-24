package usage

import (
	"math"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func forgetProviderSpend() {
	for _, m := range []*useMemo{&providerSpendMemo, &modelSpendMemo} {
		m.Lock()
		m.path, m.sums = "", nil
		m.Unlock()
	}
}

// ProviderSpent (#1410's budget) is what magpie's calls to a provider cost
// from a start on, at the Usage page's prices: every key and model of it
// together, not another provider's, not one before the start, not one
// turned away before it went out nor one an app reported. A call Append
// writes after the sum is read counts at once, though the sum is kept for
// minutes; a handed-on try's cost counts, but not as a call of its own.
func TestProviderSpentCountsItsCalls(t *testing.T) {
	spendHome(t)
	forgetProviderSpend()
	t.Cleanup(forgetProviderSpend)
	// another provider's calls priced too, so one counted would show
	s := settings.Load()
	s.ModelPrices["other/gpt-9"] = s.ModelPrices["relay/gpt-9"]
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	start := now.Add(-2 * time.Hour)
	call := func(at time.Time, prov, key string, in int) Record {
		return Record{Time: at, Agent: "codex", Provider: prov, Model: "gpt-9", ProviderKeyID: provider.KeyID(key), Input: in, Status: 200}
	}
	Append(call(now.Add(-time.Hour), "relay", "sk-a", 1e6))          // $1
	Append(call(now.Add(-50*time.Minute), "relay", "sk-b", 2e6))     // $2, another key of it
	Append(call(now.Add(-40*time.Minute), "other", "sk-a", 5e6))     // another provider's
	Append(call(now.Add(-3*time.Hour), "relay", "sk-a", 7e6))        // before the start
	rejected := call(now.Add(-30*time.Minute), "relay", "sk-a", 9e6) // turned away
	rejected.Rejected = true
	Append(rejected)
	reported := call(now.Add(-20*time.Minute), "relay", "sk-a", 9e6)
	reported.Source = SourceReported
	Append(reported)
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	if got, n, ok := ProviderSpent("relay", start); !ok || !near(got, 3) || n != 2 {
		t.Fatalf("relay spent %v in %d calls (%v), want 3 in 2", got, n, ok)
	}
	// counted at once, kept sum or not
	Append(call(now.Add(-time.Minute), "relay", "sk-a", 4e6))
	handed := call(now, "relay", "sk-b", 1e6)
	handed.HandedOn = true
	Append(handed)
	if got, n, _ := ProviderSpent("relay", start); !near(got, 8) || n != 3 {
		t.Fatalf("after two more, relay spent %v in %d calls, want 8 in 3", got, n)
	}
	// read fresh, the same
	forgetProviderSpend()
	if got, n, _ := ProviderSpent("relay", start); !near(got, 8) || n != 3 {
		t.Fatalf("read again, relay spent %v in %d calls, want 8 in 3", got, n)
	}
	if got, _, ok := ProviderSpent("none", start); !ok || got != 0 {
		t.Fatalf("a provider with no calls spent %v (%v)", got, ok)
	}
}

// No usage log yet is nothing spent; one there that can't be read is
// unknown, never nothing: a budget would let a provider through on a
// guess.
func TestProviderSpentUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file's mode doesn't keep its owner out on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	spendHome(t)
	forgetProviderSpend()
	t.Cleanup(forgetProviderSpend)
	start := time.Now().Add(-time.Hour)
	if got, _, ok := ProviderSpent("relay", start); !ok || got != 0 {
		t.Fatalf("no log: %v %v", got, ok)
	}
	Append(Record{Time: time.Now(), Agent: "codex", Provider: "relay", Model: "gpt-9", Input: 1e6, Status: 200})
	forgetProviderSpend()
	if err := os.Chmod(Path(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(Path(), 0o600) })
	if got, _, ok := ProviderSpent("relay", start); ok {
		t.Fatalf("an unreadable log read as $%v spent", got)
	}
	os.Chmod(Path(), 0o600)
	if got, _, ok := ProviderSpent("relay", start); !ok || math.Abs(got-1) > 1e-9 {
		t.Fatalf("readable again: %v %v", got, ok)
	}
}

// ProviderUsed (a budget of tokens) counts every call's tokens whether a
// price is known or not: uncached input, output and cache writes, cache
// reads apart for a budget that counts them. Not another provider's, not
// one turned away, and one Append writes after the sum is read at once.
func TestProviderUsedCountsTokensUnpriced(t *testing.T) {
	spendHome(t)
	forgetProviderSpend()
	t.Cleanup(forgetProviderSpend)
	now := time.Now()
	start := now.Add(-2 * time.Hour)
	// "free/x" has no price: it costs $0, its tokens still count
	call := func(prov string, in, out, cr, cw int) Record {
		return Record{Time: now.Add(-time.Hour), Agent: "claude", Provider: prov, Model: "x", Input: in, Output: out, CacheRead: cr, CacheWrite: cw, Status: 200}
	}
	Append(call("free", 100, 20, 1000, 5))
	Append(call("other", 9e6, 9e6, 9e6, 9e6))
	rejected := call("free", 9e6, 0, 0, 0)
	rejected.Rejected = true
	Append(rejected)
	u, err := ProviderUsed("free", start, time.Time{})
	if err != nil || u.USD != 0 || u.Calls != 1 || u.Tokens(false) != 125 || u.Tokens(true) != 1125 {
		t.Fatalf("free used %+v (%v): want $0, 1 call, 125 tokens, 1125 with cache reads", u, err)
	}
	Append(call("free", 10, 1, 0, 0))
	if u, _ := ProviderUsed("free", start, time.Time{}); u.Tokens(false) != 136 || u.Calls != 2 {
		t.Fatalf("after one more: %+v", u)
	}
	forgetProviderSpend()
	if u, _ := ProviderUsed("free", start, time.Time{}); u.Tokens(false) != 136 || u.Tokens(true) != 1136 {
		t.Fatalf("read fresh: %+v", u)
	}
}

// ModelUsed (the amount a pause rule waits for) counts one model's calls:
// not another model's of the provider, nor the same name's of another
// provider, nor one turned away; one Append writes after the sum is read at
// once, and a period begun before its time (reset) has only its own.
func TestModelUsedCountsTheModel(t *testing.T) {
	spendHome(t)
	forgetProviderSpend()
	t.Cleanup(forgetProviderSpend)
	now := time.Now()
	start := now.Add(-2 * time.Hour)
	call := func(prov, model string, ago time.Duration, in, out, cr, cw int) Record {
		return Record{Time: now.Add(-ago), Agent: "claude", Provider: prov, Model: model, Input: in, Output: out, CacheRead: cr, CacheWrite: cw, Status: 200}
	}
	Append(call("relay", "a/big", time.Hour, 100, 20, 1000, 5))
	Append(call("relay", "small", time.Hour, 9e6, 0, 0, 0))
	Append(call("relay/a", "big", time.Hour, 9e6, 0, 0, 0))
	Append(call("relay", "a/big", 3*time.Hour, 9e6, 0, 0, 0)) // before
	rejected := call("relay", "a/big", time.Hour, 9e6, 0, 0, 0)
	rejected.Rejected = true
	Append(rejected)
	is := func(when string, calls int, tokens, withReads int64) {
		t.Helper()
		u, err := ModelUsed("relay", "a/big", start, now.Add(time.Hour))
		if err != nil || u.Calls != calls || u.Tokens(false) != tokens || u.Tokens(true) != withReads {
			t.Fatalf("%s: %+v (%v), want %d calls, %d tokens, %d with cache reads", when, u, err, calls, tokens, withReads)
		}
	}
	is("read", 1, 125, 1125)
	Append(call("relay", "a/big", time.Minute, 10, 1, 0, 0))
	Append(call("relay", "small", time.Minute, 9e6, 0, 0, 0))
	is("after one more", 2, 136, 1136)
	forgetProviderSpend()
	is("read fresh", 2, 136, 1136)
}
