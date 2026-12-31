package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider window sets how many requests each key sends in so many
// minutes, hours or days (CryptoSarom on X), off for none. A number without
// its time, a wrong value and --help are refused and write nothing.
func TestProviderWindowCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k1", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) (string, error) {
		t.Helper()
		return stdoutOf(t, func() error { return providerCmd(append([]string{"provider", "window"}, args...)) })
	}
	kept := func(n, minutes int) {
		t.Helper()
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		if p.WindowRequests != n || p.WindowMinutes != minutes {
			t.Fatalf("saved %d in %d minutes, want %d in %d", p.WindowRequests, p.WindowMinutes, n, minutes)
		}
	}
	const none = "Relay · each account or key: no limit on the requests in a window\n"
	if said, err := call("relay"); err != nil || said != none {
		t.Fatalf("%q %v", said, err)
	}
	for _, c := range []struct {
		n, time, said string
	}{
		{"100", "30m", "100 requests in 30 minutes"},
		{"1", "90m", "1 request in 90 minutes"},
		{"10000", "7d", "10000 requests in 7 days"},
		{"100", "5H", "100 requests in 5 hours"},
	} {
		if said, err := call("relay", c.n, c.time); err != nil || said != "Relay · each account or key: at most "+c.said+"\n" {
			t.Fatalf("%s %s: %q %v", c.n, c.time, said, err)
		}
	}
	kept(100, 300)
	file, err := os.ReadFile(provider.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{}, {"relay", "100"}, {"relay", "0", "5h"}, {"relay", "0"}, {"relay", "-3", "5h"}, {"relay", "10001", "5h"},
		{"relay", "x", "5h"}, {"relay", "2.5", "5h"}, {"relay", "100", "5"}, {"relay", "100", "0m"}, {"relay", "100", "90s"}, {"relay", "100", "8d"},
		{"relay", "100", "-5h"}, {"relay", "100", "NaNd"}, {"relay", "100", "soon"}, {"relay", "off", "5h"}, {"relay", "100", "5h", "more"},
		{"relay", "--help"}, {"relay", "100", "--help"}, {"missing", "100", "5h"}} {
		if said, err := call(bad...); err == nil {
			t.Errorf("%q taken: %s", bad, said)
		}
	}
	if now, err := os.ReadFile(provider.Path()); err != nil || string(now) != string(file) {
		t.Fatalf("a refused one wrote: %v %s", err, now)
	}
	if _, err := call("relay", "100"); err == nil || !strings.Contains(err.Error(), "need its time too") {
		t.Fatalf("a number alone: %v", err)
	}
	if said, err := call("relay", "off"); err != nil || said != none {
		t.Fatalf("%q %v", said, err)
	}
	kept(0, 0)
	const usage = "provider window <id> [<n> <time>|off]"
	if !strings.Contains(providerUsage, usage) {
		t.Fatal("magpie provider's usage doesn't name window")
	}
	if help := helpFor([]string{"provider", "window", "--help"}); !strings.Contains(help, usage) {
		t.Fatal(help)
	}
}
