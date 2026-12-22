package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider budget sets a provider's day's, week's or month's budget
// (#1410), each its own, and off takes one off; with no period it lists
// them with what was spent and what is left. A period or an amount it
// doesn't know, --help as a value, and a subscription are refused, and
// nothing is written for them.
func TestBudgetCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	if err := provider.Save(provider.Provider{ID: "ds", Name: "DeepSeek", Key: "k1", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	budgets := func() []provider.SpendCap {
		t.Helper()
		p, err := provider.Find("ds")
		if err != nil {
			t.Fatal(err)
		}
		return p.Budgets
	}
	out, err := stdoutOf(t, func() error { return providerCmd([]string{"provider", "budget", "ds"}) })
	if err != nil || !strings.Contains(out, "DeepSeek · no budget") {
		t.Fatalf("none: %q %v", out, err)
	}
	for _, args := range [][]string{{"ds", "day", "5"}, {"ds", "month", "$100"}} {
		if err := providerCmd(append([]string{"provider", "budget"}, args...)); err != nil {
			t.Fatal(args, err)
		}
	}
	if bs := budgets(); len(bs) != 2 || bs[0].Period != provider.SpendDay || bs[0].USD != 5 || bs[1].Period != provider.SpendMonth || bs[1].USD != 100 {
		t.Fatalf("set: %+v", bs)
	}
	out, err = stdoutOf(t, func() error { return providerCmd([]string{"provider", "budget", "ds"}) })
	if err != nil || !strings.Contains(out, "DeepSeek · $0.00 of $5.00 today · $5.00 left") || !strings.Contains(out, "of $100.00 this month") || !strings.Contains(out, "an estimate") {
		t.Fatalf("listed: %q %v", out, err)
	}
	for _, bad := range [][]string{{"ds", "day", "--help"}, {"ds", "--help", "5"}, {"ds", "year", "5"}, {"ds", "day", "0"}, {"ds", "day", "lots"}, {"ds", "day"}, {"ds", "day", "5", "extra"}, {"nope", "day", "5"}, {"codex", "day", "5"}} {
		if err := providerCmd(append([]string{"provider", "budget"}, bad...)); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	if bs := budgets(); len(bs) != 2 || bs[0].USD != 5 {
		t.Fatalf("a refused value changed the budgets: %+v", bs)
	}
	if err := providerCmd([]string{"provider", "budget", "ds", "day", "off"}); err != nil {
		t.Fatal(err)
	}
	if bs := budgets(); len(bs) != 1 || bs[0].Period != provider.SpendMonth {
		t.Fatalf("off: %+v", bs)
	}
}

// magpie provider budget <id> day 100m tokens (vkbr8958's mail) sets a
// day's budget of tokens beside the money one, --tokens <n> and
// --cache-reads too; listed with what was used and when it renews;
// "tokens off" takes it off alone, off takes the period's both.
func TestBudgetCmdTokens(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	if err := provider.Save(provider.Provider{ID: "ds", Name: "DeepSeek", Key: "k1", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	budgets := func() []provider.SpendCap {
		t.Helper()
		p, err := provider.Find("ds")
		if err != nil {
			t.Fatal(err)
		}
		return p.Budgets
	}
	run := func(args ...string) (string, error) {
		return stdoutOf(t, func() error { return providerCmd(append([]string{"provider", "budget", "ds"}, args...)) })
	}
	if _, err := run("day", "5"); err != nil {
		t.Fatal(err)
	}
	out, err := run("day", "100m", "tokens")
	if err != nil || !strings.Contains(out, "DeepSeek · 0 of 100M tokens today · 100M left · resets") || !strings.Contains(out, "$0.00 of $5.00 today") {
		t.Fatalf("day 100m tokens: %q %v", out, err)
	}
	if _, err := run("month", "--tokens", "2000000000", "--cache-reads"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("week", "500k tokens"); err != nil {
		t.Fatal(err)
	}
	bs := budgets()
	if len(bs) != 4 || bs[0].USD != 5 || bs[1].Tokens != 100e6 || bs[1].CacheReads || bs[2].Tokens != 500e3 || bs[3].Tokens != 2e9 || !bs[3].CacheReads {
		t.Fatalf("set: %+v", bs)
	}
	for _, bad := range [][]string{{"day", "100m", "tokens", "--help"}, {"day", "--tokens"}, {"day", "lots", "tokens"}, {"day", "0", "tokens"}, {"day", "5", "--cache-reads"}, {"day", "100m", "tokens", "200m"}, {"year", "100m", "tokens"}} {
		if _, err := run(bad...); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	if got := budgets(); len(got) != 4 {
		t.Fatalf("a refused value changed the budgets: %+v", got)
	}
	if _, err := run("day", "tokens", "off"); err != nil {
		t.Fatal(err)
	}
	if bs := budgets(); len(bs) != 3 || bs[0].USD != 5 || bs[1].Period != provider.SpendWeek {
		t.Fatalf("tokens off: %+v", bs)
	}
	if _, err := run("day", "100m", "tokens"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("day", "off"); err != nil {
		t.Fatal(err)
	}
	if bs := budgets(); len(bs) != 2 || bs[0].Period != provider.SpendWeek {
		t.Fatalf("day off: %+v", bs)
	}
}
