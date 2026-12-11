package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// KeySpends is the calls a typed balance's curve is drawn from (TonyRL on
// Discord): each one on the key from a start on that KeySpent and
// KeySpentShared count, this computer's and the synced ones, oldest first,
// with its cost. A later start is served from what was read, a call Append
// writes after is in it at once, and a synced day that can't be read
// makes it unknown.
func TestKeySpendsCallByCall(t *testing.T) {
	spendHome(t)
	a, b := provider.KeyID("sk-a"), provider.KeyID("sk-b")
	now := time.Now().Truncate(time.Second)
	start := now.Add(-2 * time.Hour)
	call := func(at time.Time, key string, in int) Record {
		return Record{Time: at, Agent: "codex", Provider: "relay", Model: "gpt-9", ProviderKeyID: key, Input: in, Status: 200}
	}
	Append(call(now.Add(-time.Hour), a, 1e6))      // $1
	Append(call(now.Add(-50*time.Minute), a, 2e6)) // $2
	Append(call(now.Add(-40*time.Minute), b, 5e6)) // another key's
	Append(call(now.Add(-3*time.Hour), a, 7e6))    // before the start
	rejected := call(now.Add(-30*time.Minute), a, 9e6)
	rejected.Rejected = true
	Append(rejected)
	reported := call(now.Add(-20*time.Minute), a, 9e6)
	reported.Source = SourceReported
	Append(reported)
	if err := KeepShared(SharedDay{Computer: "a1b2c3d4", Name: "A", Day: now.Format(time.DateOnly), Calls: []SharedCall{
		{Record: call(now.Add(-55*time.Minute), a, 4e6)}, // $4 on A
		{Record: call(now.Add(-45*time.Minute), b, 6e6)},
	}}); err != nil {
		t.Fatal(err)
	}
	type spend struct {
		ago time.Duration
		usd float64
	}
	same := func(got []provider.Spend, want ...spend) bool {
		if len(got) != len(want) {
			return false
		}
		for i, w := range want {
			if !got[i].At.Equal(now.Add(-w.ago)) || math.Abs(got[i].USD-w.usd) > 1e-9 {
				return false
			}
		}
		return true
	}
	got, ok := KeySpends(a, start)
	if !ok || !same(got, spend{time.Hour, 1}, spend{55 * time.Minute, 4}, spend{50 * time.Minute, 2}) {
		t.Fatalf("key a's calls %+v %v", got, ok)
	}
	sum := 0.0
	for _, s := range got {
		sum += s.USD
	}
	if shared, _ := KeySpentShared(a, start); math.Abs(sum-(KeySpent(a, start)+shared)) > 1e-9 {
		t.Errorf("the calls add up to %v, KeySpent and KeySpentShared to %v and %v", sum, KeySpent(a, start), shared)
	}
	// a later start: the calls from it on
	if got, _ := KeySpends(a, now.Add(-52*time.Minute)); !same(got, spend{50 * time.Minute, 2}) {
		t.Errorf("from 52 minutes back %+v", got)
	}
	// a call written since is in at once
	Append(call(now, a, 3e6))
	if got, _ := KeySpends(a, start); !same(got, spend{time.Hour, 1}, spend{55 * time.Minute, 4}, spend{50 * time.Minute, 2}, spend{0, 3}) {
		t.Errorf("after a new call %+v", got)
	}
	// a synced day that can't be read: unknown, not no calls
	dir := filepath.Join(OthersDir(), "e5f6a7b8")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, now.Format(time.DateOnly)+".json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := KeySpends(a, start); ok {
		t.Errorf("an unreadable synced day read as %+v", got)
	}
}
