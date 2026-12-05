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
