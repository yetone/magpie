package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/testenv"
)

// keepRecord is the i-th call of a log whose every block has much text no
// summary shows (the model its agent asked for), one session, one account,
// one key name and one model of its own.
func keepRecord(now time.Time, i, n int) Record {
	b := i / logBlockRows
	r := Record{
		Time: now.Add(-time.Duration(n-i) * time.Second), Agent: "codex", Status: 200,
		Requested: strings.Repeat("r", 200) + fmt.Sprint(i),
		Session:   fmt.Sprint("session-", b), Model: "m", Input: 10, Output: 3,
	}
	switch i % 4 {
	case 0:
		r.Provider, r.ProviderAccount = "openai", fmt.Sprintf("a%d@example.com", b)
	case 1:
		r.Provider, r.ProviderKeyID, r.ProviderKeyName = "relay", fmt.Sprint("k", b), fmt.Sprint("key ", b)
		r.Host = fmt.Sprintf("h%d.example", b%8)
	case 2:
		r.Provider, r.Model, r.CallerKeyID, r.CallerKeyName = "glm", fmt.Sprint("model-", b), fmt.Sprint("ck", b), fmt.Sprint("caller ", b)
	case 3:
		r.Provider, r.Model, r.Served = "glm", "auto", fmt.Sprint("picked-", b)
	}
	return r
}

// A summary's groups, and the counts a period's next summary carries on
// from, hold no text of the blocks they were counted from: a session's id
// alone used to keep all the text of the block it was read in.
func TestSummaryHoldsNoBlockText(t *testing.T) {
	if raceOn {
		t.Skip("measures the heap")
	}
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	const blocks = 60
	if err := os.MkdirAll(filepath.Dir(Path()), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for i := range blocks * logBlockRows {
		if err := enc.Encode(keepRecord(now, i, blocks*logBlockRows)); err != nil {
			t.Fatal(err)
		}
	}
	f.Close()
	live := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	s := SummarizeTop(Month, 100)
	if len(s.Sessions) != blocks || len(s.CallerKeys) != blocks || len(s.Accounts) < blocks || len(s.Models) < 2*blocks {
		t.Fatalf("%d sessions, %d caller keys, %d accounts, %d models", len(s.Sessions), len(s.CallerKeys), len(s.Accounts), len(s.Models))
	}
	groups := len(s.Sessions) + len(s.CallerKeys) + len(s.Accounts) + len(s.Models) + len(s.ProviderKeys)
	s = Summary{}
	ReleaseScratch()
	with := live()
	summaries.Lock()
	summaries.entries, summaryPrefixes.m = nil, nil
	summaries.Unlock()
	held := with - live()
	t.Logf("%d KB held for %d groups", held>>10, groups)
	// a group and its rates are ~1.5 KB, held in the answer and in the prefix
	if limit := int64(groups) * 4 << 10; held > limit {
		t.Fatalf("a summary of %d groups holds %d KB, more than %d KB", groups, held>>10, limit>>10)
	}
}

// Counting a call into a summary allocates nothing for the groups that are
// there: their keys used to be made for each call.
func TestSummaryCountsWithoutKeysMade(t *testing.T) {
	if raceOn {
		t.Skip("counts allocations")
	}
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	u := newSummaryRun(Month, now, now.AddDate(0, 0, -20), nil)
	u.priceOf = func(Record) *catalog.Price { return nil } // pricing a call has a cost of its own
	var rows []Record
	for i := range 64 {
		r := keepRecord(now, i, 64)
		r.Session += strings.Repeat("0123456789", 4)
		rows = append(rows, r)
	}
	hosts := newSummaryHosts()
	for _, r := range rows {
		hosts.note(r, u.since)
	}
	keyed := u.keying(hosts)
	keyed.keyProviders["relay"] = true
	c := u.newCounts()
	pass := func() {
		for _, r := range rows {
			hosts.note(r, u.since)
			c.add(u, &keyed, r)
		}
	}
	pass()
	if len(c.sessions.own) != 1 || len(c.keys.own) != 1 || len(c.accounts.own) != 1 || len(c.models.own) != 4 {
		t.Fatalf("%d sessions, %d keys, %d accounts, %d models", len(c.sessions.own), len(c.keys.own), len(c.accounts.own), len(c.models.own))
	}
	if n := testenv.AllocsPerRun(20, pass); n > 4 {
		t.Fatalf("%.0f allocations to count %d calls again", n, len(rows))
	}
}

// What a group is named by is what its calls say, whichever of a key's
// parts it is cut from.
func TestSummaryGroupNames(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	u := newSummaryRun(Month, now, now.AddDate(0, 0, -20), nil)
	rows := []Record{
		{Agent: "codex", Provider: "openai", Model: "GPT-X", Session: "s|1", ProviderAccount: "a@b.c", Host: "chatgpt.com as a@b.c"},
		{Agent: "claude", Provider: "relay", Model: "Auto", Served: "Picked-1", Host: "one.example", ProviderKeyID: "k#1", ProviderKeyName: "old", CallerKeyID: "c", CallerKeyName: "before"},
		{Agent: "claude", Provider: "relay", Model: "Auto", Served: "Picked-1", Host: "two.example", ProviderKeyID: "k#1", ProviderKeyName: "new", CallerKeyID: "c", CallerKeyName: "after"},
		{Agent: "claude", Provider: "relay", Model: "Auto", Session: "s", ProviderKeyID: "", Input: 3},
	}
	hosts := newSummaryHosts()
	for i := range rows {
		rows[i].Time, rows[i].Status = now.Add(-time.Minute), 200
		hosts.note(rows[i], u.since)
	}
	keyed := u.keying(hosts)
	keyed.keyProviders["relay"] = true
	c := u.newCounts()
	for _, r := range rows {
		c.add(u, &keyed, r)
	}
	got := map[string]bool{}
	for _, set := range c.sets() {
		for k, g := range set.own {
			got[fmt.Sprintf("%s: id=%s p=%s m=%s h=%s pk=%s/%s a=%s ck=%s/%s ag=%s n=%d", k, g.ID, g.Provider, g.Model, g.Host, g.ProviderKeyID, g.ProviderKeyName, g.Account, g.CallerKeyID, g.CallerKeyName, g.Agent, g.Calls)] = true
		}
	}
	for _, want := range []string{
		"codex: id=codex p= m= h= pk=/ a= ck=/ ag= n=1",
		"claude: id=claude p= m= h= pk=/ a= ck=/ ag= n=3",
		"openai/gpt-x @ a@b.c: id=openai/gpt-x @ a@b.c p=openai m=gpt-x h=a@b.c pk=/ a= ck=/ ag= n=1",
		"relay/auto → picked-1 @ one.example: id=relay/auto → picked-1 @ one.example p=relay m=picked-1 h=one.example pk=/ a= ck=/ ag= n=1",
		"relay/auto → picked-1 @ two.example: id=relay/auto → picked-1 @ two.example p=relay m=picked-1 h=two.example pk=/ a= ck=/ ag= n=1",
		"relay/auto: id=relay/auto p=relay m=auto h= pk=/ a= ck=/ ag= n=1",
		"relay#k#1: id=relay#k#1 p=relay m= h= pk=k#1/new a= ck=/ ag= n=2",
		"relay#: id=relay# p=relay m= h= pk=/ a= ck=/ ag= n=1",
		"openai@a@b.c: id=openai@a@b.c p=openai m= h= pk=/ a=a@b.c ck=/ ag= n=1",
		"c: id=c p= m= h= pk=/ a= ck=c/after ag= n=2",
		"codex|s|1: id=s|1 p= m= h= pk=/ a= ck=/ ag=codex n=1",
		"claude|s: id=s p= m= h= pk=/ a= ck=/ ag=claude n=1",
	} {
		if !got[want] {
			t.Errorf("no group %s", want)
		}
		delete(got, want)
	}
	for g := range got {
		t.Errorf("another group: %s", g)
	}
}
