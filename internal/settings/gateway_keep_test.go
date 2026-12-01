package settings

import (
	"testing"
	"time"
)

// How long and how much recorded gateway conversations are kept
// (wangdepan on X): 7 days and 256 MiB while unset, as before; a number
// of days or MiB the user picks, or -1 for ever and no limit; anything
// else refused. A sync or a restored backup keeps this computer's.
func TestGatewayKeepKeptAndBounded(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := Load()
	if d, ok := s.GatewayKeep(); !ok || d != 7*24*time.Hour {
		t.Fatalf("unset: %v, %v", d, ok)
	}
	if b, ok := s.GatewayKeepBytes(); !ok || b != 256<<20 {
		t.Fatalf("unset: %d, %v", b, ok)
	}
	for _, n := range []int{1, 30, 365, GatewayKeepDaysMost} {
		if err := Save(Settings{GatewayKeepDays: n, GatewayKeepMB: n}); err != nil {
			t.Fatalf("%d: %v", n, err)
		}
		s := Load()
		d, ok := s.GatewayKeep()
		b, bok := s.GatewayKeepBytes()
		if s.GatewayKeepDays != n || !ok || d != time.Duration(n)*24*time.Hour || !bok || b != int64(n)<<20 {
			t.Fatalf("%d read back as %d days (%v, %v), %d bytes (%v)", n, s.GatewayKeepDays, d, ok, b, bok)
		}
	}
	if err := Save(Settings{GatewayKeepDays: -1, GatewayKeepMB: -1}); err != nil {
		t.Fatal(err)
	}
	s = Load()
	if _, ok := s.GatewayKeep(); ok {
		t.Error("-1 days has an end")
	}
	if _, ok := s.GatewayKeepBytes(); ok {
		t.Error("-1 MiB has a limit")
	}
	for _, n := range []int{-2, GatewayKeepDaysMost + 1} {
		if Save(Settings{GatewayKeepDays: n}) == nil {
			t.Errorf("%d days accepted", n)
		}
	}
	for _, n := range []int{-2, GatewayKeepMBMost + 1} {
		if Save(Settings{GatewayKeepMB: n}) == nil {
			t.Errorf("%d MiB accepted", n)
		}
	}
	var synced Settings
	synced.KeepOwn(Settings{GatewayKeepDays: -1, GatewayKeepMB: 1024})
	if synced.GatewayKeepDays != -1 || synced.GatewayKeepMB != 1024 {
		t.Errorf("a sync made this computer's %d days, %d MiB", synced.GatewayKeepDays, synced.GatewayKeepMB)
	}
}
