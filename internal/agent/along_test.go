package agent

import (
	"os"
	"slices"
	"testing"
)

// orcaHere is orcaSandbox with Orca's data folder there, found the way a
// Linux machine finds it, so the agents on this machine (local) list it.
func orcaHere(t *testing.T) (a, cx, cc *Agent) {
	t.Helper()
	wasOS, wasR := orcaOS, removedOS
	t.Cleanup(func() { orcaOS, removedOS = wasOS, wasR })
	orcaOS, removedOS = "linux", "linux"
	a, cx, cc = orcaSandbox(t)
	if err := os.MkdirAll(a.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if !a.Detected() {
		t.Fatal("Orca not found by its data folder")
	}
	return a, cx, cc
}

func namesOf(as []*Agent) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Name)
	}
	return out
}

// eerttreeeert on X: on the Agents page Codex and Orca switched each
// other on and off, with nothing said why. Orca runs the user's own Codex
// on ~/.codex/config.toml, so they can't be switched apart; what moved
// with the agent switched is said, and a Disconnect names it first.
func TestOrcaAndCodexSwitchTogetherSaid(t *testing.T) {
	t.Run("Codex alone installed", func(t *testing.T) {
		a, cx, cc := orcaHere(t)
		if err := os.RemoveAll(cc.Dir); err != nil {
			t.Fatal(err)
		}
		if cc.Detected() {
			t.Fatal("Claude Code still found")
		}
		if got := namesOf(a.Runs()); !slices.Equal(got, []string{"Codex"}) {
			t.Fatalf("Orca runs %v", got)
		}
		l := LinkedOf(cx)
		if _, err := cx.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		if !a.Wired() {
			t.Fatal("Orca not on magpie with the Codex it runs")
		}
		if got, want := l.Said(), "Orca runs Codex on Codex's own settings, so Orca is on magpie too."; got != want {
			t.Errorf("Codex connected: said %q, want %q", got, want)
		}
		if got := namesOf(Along(cx, RanBy(local()))); !slices.Equal(got, []string{"Orca"}) {
			t.Errorf("Codex's Disconnect takes along %v, want Orca", got)
		}
		l = LinkedOf(cx)
		if err := cx.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if got, want := l.Said(), "Orca runs Codex on Codex's own settings, so Orca is off magpie too."; got != want {
			t.Errorf("Codex disconnected: said %q, want %q", got, want)
		}
		l = LinkedOf(a)
		if _, err := a.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		if !cx.Wired() {
			t.Fatal("Codex not connected with Orca")
		}
		// Orca's own notice says it connected Codex (noticeOrcaJoined)
		if got := l.Said(); got != "" {
			t.Errorf("Orca connected: said %q beside its notice %q", got, a.Notice())
		}
		if got := namesOf(Along(a, RanBy(local()))); !slices.Equal(got, []string{"Codex"}) {
			t.Errorf("Orca's Disconnect takes along %v, want Codex", got)
		}
		l = LinkedOf(a)
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if cx.Wired() {
			t.Fatal("Codex left on")
		}
		if got, want := l.Said(), "Orca runs Codex on Codex's own settings, so turning Orca off took Codex off magpie too."; got != want {
			t.Errorf("Orca disconnected: said %q, want %q", got, want)
		}
	})
	t.Run("both installed", func(t *testing.T) {
		a, cx, cc := orcaHere(t)
		l := LinkedOf(cx)
		if _, err := cx.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		// Claude Code is off magpie, so Orca is too: nothing moved
		if a.Wired() {
			t.Fatal("Orca on magpie with Claude Code off it")
		}
		if got := l.Said(); got != "" {
			t.Errorf("said %q with Orca still off", got)
		}
		if got := Along(cx, RanBy(local())); len(got) != 0 {
			t.Errorf("Codex's Disconnect takes along %v with Orca off", namesOf(got))
		}
		l = LinkedOf(cc)
		if _, err := cc.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		if got, want := l.Said(), "Orca runs Claude Code on Claude Code's own settings, so Orca is on magpie too."; got != want {
			t.Errorf("Claude Code connected: said %q, want %q", got, want)
		}
		// both the user's own: Orca's Disconnect takes both, as it does
		if got := namesOf(Along(a, RanBy(local()))); !slices.Equal(got, []string{"Codex", "Claude Code"}) {
			t.Errorf("Orca's Disconnect takes along %v", got)
		}
		l = LinkedOf(a)
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if cx.Wired() || cc.Wired() {
			t.Fatalf("Codex wired %v, Claude Code wired %v", cx.Wired(), cc.Wired())
		}
		want := "Orca runs Codex on Codex's own settings, so turning Orca off took Codex off magpie too. Orca runs Claude Code on Claude Code's own settings, so turning Orca off took Claude Code off magpie too."
		if got := l.Said(); got != want {
			t.Errorf("Orca disconnected: said %q, want %q", got, want)
		}
	})
	t.Run("one joined, one theirs", func(t *testing.T) {
		a, cx, cc := orcaHere(t)
		if _, err := cc.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		if _, err := a.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		// only the Codex Orca connected goes off with it; the user's
		// Claude Code stays
		if got := namesOf(Along(a, RanBy(local()))); !slices.Equal(got, []string{"Codex"}) {
			t.Errorf("Orca's Disconnect takes along %v, want Codex", got)
		}
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if cx.Wired() || !cc.Wired() {
			t.Errorf("Codex wired %v, Claude Code wired %v", cx.Wired(), cc.Wired())
		}
	})
}
