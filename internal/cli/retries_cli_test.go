package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #10287 (HeavenZhi on X): `magpie provider retries <id>` sets a
// provider's own retry rules as its editor does, a value that isn't one
// is turned away with nothing saved, and default gives each back to
// Settings'.
func TestRetriesCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "xk", Name: "xk", Chat: "https://example.invalid/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	got := func() (int, string, string) {
		t.Helper()
		p, err := provider.Find("xk")
		if err != nil {
			t.Fatal(err)
		}
		n := -1
		if p.RetryCount != nil {
			n = *p.RetryCount
		}
		return n, p.RetryCodes, p.PassCodes
	}
	if err := retriesCmd([]string{"xk", "count=4", "on=429, 500-599", "pass=400-403"}); err != nil {
		t.Fatal(err)
	}
	if n, on, pass := got(); n != 4 || on != "429, 500-599" || pass != "400-403" {
		t.Fatalf("set: %d %q %q", n, on, pass)
	}
	for _, bad := range [][]string{{"xk", "count=11"}, {"xk", "count=x"}, {"xk", "on=5xx"}, {"xk", "pass=200"}, {"xk", "--help"}, {"xk", "times=3"}} {
		if err := retriesCmd(bad); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
	if n, on, pass := got(); n != 4 || on != "429, 500-599" || pass != "400-403" {
		t.Fatalf("a refused value changed them: %d %q %q", n, on, pass)
	}
	if err := retriesCmd([]string{"xk", "count=0"}); err != nil {
		t.Fatal(err)
	}
	if n, on, _ := got(); n != 0 || on != "429, 500-599" {
		t.Fatalf("count=0 alone: %d %q", n, on)
	}
	if err := retriesCmd([]string{"xk", "count=default", "on=default", "pass=default"}); err != nil {
		t.Fatal(err)
	}
	if n, on, pass := got(); n != -1 || on != "" || pass != "" {
		t.Fatalf("default: %d %q %q", n, on, pass)
	}
}
