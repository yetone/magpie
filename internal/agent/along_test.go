package agent

import (
	"errors"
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
		// both the user's own: Orca's Disconnect takes neither, and is
		// refused saying how (eerttreeeert on X: turning Orca off took
		// their Codex off too)
		if got := Along(a, RanBy(local())); len(got) != 0 {
			t.Errorf("Orca's Disconnect takes along %v, the user's own", namesOf(got))
		}
		l = LinkedOf(a)
		err := a.Disconnect()
		var f *FollowsError
		if !errors.As(err, &f) || f.App != "Orca" || !slices.Equal(f.Agents, []string{"Codex", "Claude Code"}) {
			t.Fatalf("Orca's Disconnect: %v", err)
		}
		if want := "Orca runs Codex and Claude Code on their own settings, so it is on magpie only while each of them is. To take Orca off magpie, disconnect one of them. Nothing was changed"; err.Error() != want {
			t.Errorf("said %q, want %q", err, want)
		}
		if !cx.Wired() || !cc.Wired() || !a.Wired() || cx.Disconnected() || cc.Disconnected() || a.Disconnected() {
			t.Fatalf("after the refusal: Codex wired %v, Claude Code wired %v, Orca wired %v; marks %v %v %v", cx.Wired(), cc.Wired(), a.Wired(), cx.Disconnected(), cc.Disconnected(), a.Disconnected())
		}
		if got := l.Said(); got != "" {
			t.Errorf("refused, yet said %q", got)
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

// eerttreeeert on X: "关 orca 的时候为什么要把 codex 也关了". Orca's
// Disconnect, and the pick of its default (`magpie orca default`, the
// TUI, /api/set), take off only what magpie connected along with Orca.
// With the user's own Codex alone under it, each is refused naming Codex,
// and nothing is written.
func TestOrcaOffLeavesTheUsersOwnCodex(t *testing.T) {
	a, cx, cc := orcaHere(t)
	if err := os.RemoveAll(cc.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := cx.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() {
		t.Fatal("Orca not on magpie with the Codex it runs")
	}
	cfg := readFile(cx.Path)
	for name, off := range map[string]func() error{
		"Disconnect":     a.Disconnect,
		"default picked": func() error { return a.Pick("provider", "") },
		"field set":      func() error { return a.Field("provider").Set("") },
	} {
		err := off()
		var f *FollowsError
		if !errors.As(err, &f) {
			t.Fatalf("%s: %v", name, err)
		}
		if want := "Orca runs Codex on Codex's own settings, so it is on magpie exactly while Codex is. To take Orca off magpie, disconnect Codex. Nothing was changed"; err.Error() != want {
			t.Errorf("%s said %q, want %q", name, err, want)
		}
		if !cx.Wired() || !a.Wired() || cx.Disconnected() || a.Disconnected() || readFile(cx.Path) != cfg {
			t.Fatalf("%s changed something: Codex wired %v, Orca wired %v, marks %v %v", name, cx.Wired(), a.Wired(), cx.Disconnected(), a.Disconnected())
		}
	}
	// the way it says: Codex's own Disconnect takes Orca off with it
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.Wired() {
		t.Fatal("Orca on magpie with its Codex off")
	}
}

// Quitting with "put agents back" and the gateway's pause disconnect every
// connected agent in a row: Orca, refused while its engines are the
// user's own, is no failure there, and goes off and comes back with them.
func TestOrcaQuitRestoreWithTheUsersOwn(t *testing.T) {
	a, cx, cc := orcaHere(t)
	for _, e := range []*Agent{cx, cc} {
		if _, err := e.ConnectHow(); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := RestoreOnQuit([]*Agent{a, cx, cc})
	if err != nil || !slices.Equal(ids, []string{"codex", "claude"}) {
		t.Fatalf("restored %v: %v", ids, err)
	}
	if a.Wired() || cx.Wired() || cc.Wired() {
		t.Fatalf("after the quit: Orca %v, Codex %v, Claude Code %v", a.Wired(), cx.Wired(), cc.Wired())
	}
	if _, err := RewireOnStart([]*Agent{a, cx, cc}); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() || !cx.Wired() || !cc.Wired() {
		t.Fatalf("after the start: Orca %v, Codex %v, Claude Code %v", a.Wired(), cx.Wired(), cc.Wired())
	}
}
