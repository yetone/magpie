package cli

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The keys found to read one account's balance are one line of magpie
// quota's table, as they are one row of the Usage page (sharedBalances,
// usage-shared-balance.test.cjs has the same cards), with the balance as
// last read; --json names every key, and says which are one account's and
// which may be (#4413).
func TestQuotaTableTellsAnAccountsBalanceOnce(t *testing.T) {
	card := func(user, balance, shared string, maybe bool) provider.Quota {
		return provider.Quota{Provider: "relay", Kind: "key", User: user, Balance: balance, SharedBalance: shared, MaybeShared: maybe}
	}
	qs := []provider.Quota{
		card("k1", "$14.74", "k1", false), card("k2", "$14.74", "k1", false), card("k3", "$14.74", "k1", false),
		card("two-a", "$9.10", "two-a", false), card("two-b", "$9.10", "two-a", false),
		card("alone", "$14.74", "", false), card("may-a", "$5.00", "", true), card("may-b", "$5.00", "", true),
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); done <- b }()
	printQuotas(qs, nil)
	w.Close()
	os.Stdout = old
	lines := strings.Split(strings.TrimSpace(string(<-done)), "\n")
	want := [][2]string{{"k1 +2 keys", "$14.74"}, {"two-a +1 key ", "$9.10"}, {"alone", "$14.74"}, {"may-a", "$5.00"}, {"may-b", "$5.00"}}
	lines = lines[:max(0, len(lines)-1)] // what the figures mean
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), strings.Join(lines, "\n"))
	}
	for i, l := range lines {
		if !strings.Contains(l, want[i][0]) || !strings.Contains(l, want[i][1]) || strings.Count(l, "$") != 1 {
			t.Errorf("line %d is %q, want %q", i, l, want[i])
		}
	}
	if strings.Contains(lines[2]+lines[3]+lines[4], "+") {
		t.Errorf("a key on its own stands for others: %q", lines[2:])
	}
	b, _ := json.Marshal(qs)
	if s := string(b); strings.Count(s, `"sharedBalance":"k1"`) != 3 || strings.Count(s, `"maybeShared":true`) != 2 || strings.Count(s, `"user":`) != 8 {
		t.Errorf("--json: %s", s)
	}
}
