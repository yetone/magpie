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

// `page-size` sets how big a version of an Artifacts page may be to sync, for
// the kind of sync that is on, and says it back where it isn't what it is
// from the start.
func TestPageSizeCmd(t *testing.T) {
	webdavHome(t)
	if err := webdavCmd([]string{"page-size", "128"}); err == nil || !strings.Contains(err.Error(), "is off") {
		t.Fatalf("with sync off: %v", err)
	}
	if err := davsync.Configure(davsync.Config{URL: "https://dav.example.invalid/dav/", Passphrase: "fixture-passphrase", Keys: true, Pages: true}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		arg  string
		want int
		says bool
	}{{"1024", 1024, true}, {"32", 32, false}, {"128", 128, true}} {
		out, err := stdoutOf(t, func() error { return webdavCmd([]string{"page-size", c.arg}) })
		if err != nil || davsync.Status().PageMB != c.want {
			t.Fatalf("page-size %s: %v, %d MB", c.arg, err, davsync.Status().PageMB)
		}
		if strings.Contains(out, "pages of up to "+c.arg+" MB sync") != c.says {
			t.Fatalf("page-size %s says %q", c.arg, out)
		}
	}
	for _, args := range [][]string{{"page-size"}, {"page-size", "64"}, {"page-size", "-1"}, {"page-size", "all"}, {"page-size", "--help"}, {"page-size", "32", "x"}} {
		if err := webdavCmd(args); args[len(args)-1] != "--help" && (err == nil || !strings.Contains(err.Error(), "32|128|512|1024")) {
			t.Fatalf("%v: %v", args, err)
		}
		if n := davsync.Status().PageMB; n != 128 {
			t.Fatalf("%v left %d MB", args, n)
		}
	}
}
