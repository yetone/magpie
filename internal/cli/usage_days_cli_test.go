package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
)

// `usage-days` sets how much of this computer's usage the server keeps, for
// the kind of sync that is on, and says it back (#8034).
func TestUsageDaysCmd(t *testing.T) {
	webdavHome(t)
	if err := webdavCmd([]string{"usage-days", "all"}); err == nil || !strings.Contains(err.Error(), "is off") {
		t.Fatalf("with sync off: %v", err)
	}
	if err := davsync.Configure(davsync.Config{URL: "https://dav.example.invalid/dav/", Passphrase: "fixture-passphrase", Keys: true, Usage: true}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		arg  string
		want int
		says string
	}{
		{"all", davsync.AllUsageDays, "keeps every day of this computer's usage"},
		{"365", 365, "keeps the last 365 days of this computer's usage"},
		{"90", 90, "keeps the last 90 days of this computer's usage"},
	} {
		out, err := stdoutOf(t, func() error { return webdavCmd([]string{"usage-days", c.arg}) })
		if err != nil || davsync.Status().UsageDays != c.want {
			t.Fatalf("usage-days %s: %v, %d days kept", c.arg, err, davsync.Status().UsageDays)
		}
		if !strings.Contains(out, c.says) {
			t.Fatalf("usage-days %s says %q, not %q", c.arg, out, c.says)
		}
	}
	for _, args := range [][]string{{"usage-days"}, {"usage-days", "30"}, {"usage-days", "-1"}, {"usage-days", "--help"}, {"usage-days", "365", "x"}} {
		if err := webdavCmd(args); args[len(args)-1] != "--help" && (err == nil || !strings.Contains(err.Error(), "90|365|all")) {
			t.Fatalf("%v: %v", args, err)
		}
		if n := davsync.Status().UsageDays; n != 90 {
			t.Fatalf("%v left %d days", args, n)
		}
	}
}
