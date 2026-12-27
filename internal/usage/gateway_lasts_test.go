package usage

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// What finds the gateway's sessions reads the same ones, last used at the
// same time and in the same order, as the projection the Sessions page
// draws: as calls come in over a block's edge, of the calls the projection
// leaves out, when a client is counted as another agent, and when the log
// is written over. It builds no projection, and counts a full block once.
func TestGatewayLastsAreTheProjections(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC))
	writeFoldLog(t, now, 3*logBlockRows+100)
	counted := 0
	lastsCounted = func(blocks int) { counted += blocks }
	t.Cleanup(func() { lastsCounted = nil })
	check := func(step string, blocks int) []GatewayLast {
		t.Helper()
		ForgetGatewaySessions()
		builds := gatewayBuilds.Load()
		counted = 0
		got := GatewayLasts()
		if GatewaySessionsKept() || gatewayBuilds.Load() != builds {
			t.Fatalf("%s: a projection was built for the list", step)
		}
		if counted != blocks {
			t.Fatalf("%s: counted %d blocks, want %d", step, counted, blocks)
		}
		want := GatewaySessions(time.Time{}, nil)
		same := func(how string, got []GatewayLast) {
			t.Helper()
			if len(got) == 0 || len(got) != len(want) {
				t.Fatalf("%s, %s: %d sessions, the projection has %d", step, how, len(got), len(want))
			}
			for i, w := range want {
				if g := got[i]; g.Agent != w.Agent || g.ID != w.ID || !g.Last.Equal(w.Last) {
					t.Fatalf("%s, %s: session %d is %+v, the projection's %s %s %v", step, how, i, g, w.Agent, w.ID, w.Last)
				}
			}
		}
		same("counted", got)
		counted = 0
		same("from the projection", GatewayLasts())
		if counted != 0 {
			t.Fatalf("%s: counted %d blocks beside a kept projection", step, counted)
		}
		return got
	}
	check("first", 4)
	check("again", 1)

	// what the projection leaves out, each the last use there would be
	late := now.Add(-time.Second)
	base := Record{Time: late, Agent: "codex", Provider: "openai", Model: "m", Input: 5, Status: 200}
	add := func(id string, change func(*Record)) {
		r := base
		r.Session = id
		change(&r)
		Append(r)
	}
	add("s0-0", func(r *Record) { r.Provider, r.Status, r.Input = "", 429, 0 })
	add("refused", func(r *Record) { r.Provider, r.Status, r.Input = "", 429, 0 })
	add("reported", func(r *Record) { r.Source = SourceReported })
	add("tried", func(r *Record) { r.HandedOn, r.Input, r.Status = true, 0, 500 })
	add("", func(*Record) {})
	// and what it has: a turn handed on that used something, a failed one,
	// one that took a while, two of one time, and one session of two agents
	add("handed on", func(r *Record) { r.HandedOn = true })
	add("cache only", func(r *Record) { r.HandedOn, r.Input, r.CacheWrite = true, 0, 7 })
	add("failed", func(r *Record) { r.Status, r.Input = 500, 0 })
	add("long", func(r *Record) { r.Time, r.Millis = late.Add(-time.Minute), 90_000 })
	add("negative", func(r *Record) { r.Millis = -5000 })
	add("two agents", func(*Record) {})
	add("two agents", func(r *Record) { r.Agent, r.Time = "pi", late.Add(-time.Hour) })
	add("bridge", func(r *Record) { r.Agent = "hermes-codex-thread-bridge" })
	got := check("what is left out", 1)
	has := map[string]bool{}
	for _, g := range got {
		has[g.Agent+"|"+g.ID] = true
	}
	for _, id := range []string{"refused", "reported", "tried", ""} {
		if has["codex|"+id] {
			t.Fatalf("listed %q", id)
		}
	}
	for _, k := range []string{"codex|handed on", "codex|cache only", "codex|failed", "codex|two agents", "pi|two agents", "hermes-codex-thread-bridge|bridge"} {
		if !has[k] {
			t.Fatalf("not listed: %s", k)
		}
	}

	for i := range logBlockRows {
		r := foldRecord(now, i)
		r.Session = fmt.Sprintf("later%d", i%50)
		r.Time = now.Add(-time.Duration(i) * time.Second)
		Append(r)
	}
	check("appended a block", 2)
	check("appended a block, again", 1)

	s := settings.Load()
	s.ClientAgents = map[string]string{"hermes-codex-thread-bridge": "codex"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	got = check("a client counted as an agent", 5)
	for _, g := range got {
		if g.ID == "bridge" && g.Agent != "codex" {
			t.Fatalf("the bridge's session is %s's", g.Agent)
		}
	}

	writeFoldLog(t, now, 2*logBlockRows+7)
	check("written over", 3)
	writeFoldLog(t, now.Add(-90*time.Minute), 3*logBlockRows+7)
	check("written over by a longer log", 4)
	// the projection check left kept is of the log before this call
	add("after it", func(r *Record) { r.Time = now })
	if got := GatewayLasts(); got[0].ID != "after it" {
		t.Fatalf("beside an older projection: the last used is %+v", got[0])
	}
	writeFoldLog(t, now, 7)
	check("written over by less than a block", 1)
}

// A caller may change its list: what is kept is its own.
func TestGatewayLastsAreTheCallers(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC))
	writeFoldLog(t, now, logBlockRows+10)
	first := GatewayLasts()
	want := slices.Clone(first)
	clear(first)
	if got := GatewayLasts(); !slices.Equal(got, want) {
		t.Fatalf("after its caller cleared a list: %d sessions, the first %+v, want %d, %+v", len(got), got[0], len(want), want[0])
	}
}

// The projection goes once nothing has read it for derivedIdle, whoever
// built it: the hourly distilling and the Sessions page's list ask for no
// stats, so the app's own clock for them (statsIdle) never ran, and what
// they built stayed for the life of the process.
func TestIdleGatewayProjectionLetGo(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC))
	writeFoldLog(t, now, 100)
	ForgetGatewaySessions()
	gatewayKept.off = false
	t.Cleanup(func() { gatewayKept.off = true })
	GatewaySessions(time.Time{}, nil)
	if !gatewayKept.armed.Load() {
		t.Fatal("reading the projection armed no check")
	}
	gatewayKept.check()
	if !GatewaySessionsKept() || !gatewayKept.armed.Load() {
		t.Fatal("let go while it was being read")
	}
	// the heatmap's reads are not its own: an open Requests page asks for
	// it every few seconds
	gatewayKept.last.Store(time.Now().Add(-2 * derivedIdle).UnixNano())
	derivedUsed()
	gatewayKept.check()
	if GatewaySessionsKept() || gatewayKept.armed.Load() {
		t.Fatal("kept with nothing reading it")
	}
	if len(GatewaySessions(time.Time{}, nil)) == 0 || !GatewaySessionsKept() || !gatewayKept.armed.Load() {
		t.Fatal("the next ask did not build it, or arm the check, again")
	}
}
