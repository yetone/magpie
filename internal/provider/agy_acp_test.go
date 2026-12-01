package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// orcaAcp is the command line Orca starts agy's ACP server with on
// Windows (#8429), one per chat, kept between messages.
const orcaAcp = `"C:\Users\u\AppData\Local\agy\agy.exe" acp --dangerously-skip-permissions`

// orcaT stands in for Orca's agy ACP servers: ps is what runs, and
// ending one (agyAcpEnd) takes it out, as the real end does.
type orcaT struct {
	mu    sync.Mutex
	ps    []proc.Kin
	ended []int
	stays bool // ending leaves it running
}

func orca(t *testing.T, ps ...proc.Kin) *orcaT {
	t.Helper()
	o := &orcaT{ps: ps}
	oldF, oldE, oldEnd, oldGone := agyFamily, agyEnvOf, agyAcpEnd, agyAcpGone
	agyFamily = func(context.Context) ([]proc.Kin, error) {
		o.mu.Lock()
		defer o.mu.Unlock()
		return slices.Clone(o.ps), nil
	}
	agyEnvOf = func(context.Context, int, ...string) (map[string]string, error) {
		return nil, proc.ErrNoEnv // Windows tells no environment
	}
	agyAcpEnd = func(pid int) error {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.ended = append(o.ended, pid)
		if !o.stays {
			o.ps = slices.DeleteFunc(o.ps, func(p proc.Kin) bool { return p.PID == pid })
		}
		return nil
	}
	agyAcpGone = 200 * time.Millisecond
	agyAcpEnded.Store(0)
	t.Cleanup(func() {
		agyFamily, agyEnvOf, agyAcpEnd, agyAcpGone = oldF, oldE, oldEnd, oldGone
		agyAcpEnded.Store(0)
	})
	return o
}

func (o *orcaT) endedPIDs() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.ended)
}

// acpLog writes the log agy's ACP server keeps in the user's folder,
// named as agy 1.5.21 names it, by its pid.
func acpLog(t *testing.T, pid int) {
	t.Helper()
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "log")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf("I1201 16:13:24.000000 %d server_oauth.go:221] applyAuthResult: email=a@x.com\n", pid)
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("acp-server-20261201_161324-%d.log", pid)), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
}

// acpTurn writes a step into a conversation of agy's CLI, at when.
func acpTurn(t *testing.T, when time.Time) {
	t.Helper()
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	wal := filepath.Join(dir, "c1.db-wal")
	if err := os.WriteFile(wal, []byte("step"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(wal, when, when); err != nil {
		t.Fatal(err)
	}
}

func agySpentA(t *testing.T) {
	t.Helper()
	if err := SetAutoSwitch(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Hour)
	agyUsage(t, map[string]SubscriptionQuota{
		"a@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini", 100, soon)}},
		"b@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini", 0, soon)}},
	})
}

func TestAgyOwnAcp(t *testing.T) {
	for args, want := range map[string]bool{
		orcaAcp: true,
		`C:\Users\u\AppData\Local\agy\agy.exe acp`:                   true,
		"/Users/u/.local/bin/agy acp --dangerously-skip-permissions": true,
		"/Users/u/.local/bin/agy --verbose acp":                      true,
		"/Users/u/.local/bin/agy":                                    false,
		"/Users/u/.local/bin/agy chat":                               false,
		"/Users/u/.local/bin/agy -p hi":                              false,
		// T3 Code's, on a profile of its own (gateway-sessions.md)
		"/Users/u/.local/bin/agy acp --gemini-dir /Users/u/.t3/userdata/providers/antigravity/p1 --app-data-dir antigravity-acp": false,
		`"C:\Users\u\AppData\Local\agy\agy.exe" acp --gemini_dir=D:\g`:                                                           false,
		`"C:\Users\u\AppData\Local\agy\agy.exe" --bg-updater`:                                                                    false,
		"/bin/zsh -c agy acp": false,
	} {
		if got := agyOwnAcp(args); got != want {
			t.Errorf("agyOwnAcp(%q) = %v, want %v", args, got, want)
		}
	}
}

// Orca keeps agy's ACP server running between messages, one per chat,
// and magpie's switch by itself waited for them to quit, for good
// (Yanzhongixuy on X, #8429). Idle, they are ended and the switch made.
func TestAgyAutoSwitchEndsIdleAcp(t *testing.T) {
	w := agyWorld(t, true)
	agySpentA(t)
	o := orca(t, proc.Kin{PID: 4100, PPID: 900, Args: orcaAcp}, proc.Kin{PID: 4200, PPID: 900, Args: orcaAcp})
	acpLog(t, 4100)
	acpLog(t, 4200)
	acpTurn(t, time.Now().Add(-5*time.Minute)) // a turn long finished
	to, waiting, err := SwitchAgyWhenSpent(context.Background())
	if err != nil || waiting || to != "b@x.com" || agyFirst(t) != "b@x.com" || len(w.kr.writes) == 0 {
		t.Fatalf("SwitchAgyWhenSpent with Orca's idle agy = %q, %v, %v; first %q, %d writes", to, waiting, err, agyFirst(t), len(w.kr.writes))
	}
	if got := o.endedPIDs(); !slices.Equal(got, []int{4100, 4200}) {
		t.Fatalf("ended %v, want Orca's two", got)
	}
	if got := AgyWaiting(); got != nil {
		t.Fatalf("AgyWaiting after the switch = %+v", got)
	}
}

// What is never ended for it: an ACP server in a turn, or written to
// within agyQuietBeforeQuit; one whose log isn't in the user's folder
// (its conversations aren't the ones looked at); one beside agy in a
// terminal, the app or the plugin's agy; one on a folder of its own.
func TestAgyAutoSwitchLeavesBusyAcp(t *testing.T) {
	for _, c := range []struct {
		name  string
		ps    []proc.Kin
		logs  []int
		turn  time.Duration // ago; 0 for none
		stays bool
	}{
		{name: "in a turn", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp}}, logs: []int{4100}, turn: time.Second},
		{name: "thinking between steps", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp}}, logs: []int{4100}, turn: 90 * time.Second},
		{name: "no log", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp}, {PID: 4200, PPID: 900, Args: orcaAcp}}, logs: []int{4100}},
		{name: "agy in a terminal", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp}, {PID: 20, PPID: 1, Args: `"C:\Users\u\AppData\Local\agy\agy.exe"`}}, logs: []int{4100, 20}},
		{name: "the app", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp}, {PID: 10, PPID: 1, Args: `"C:\Users\u\AppData\Local\Programs\antigravity\Antigravity.exe"`}}, logs: []int{4100}},
		{name: "a folder of its own", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp + ` --gemini-dir C:\t3\p1`}}, logs: []int{4100}},
		{name: "doesn't end", ps: []proc.Kin{{PID: 4100, PPID: 900, Args: orcaAcp}}, logs: []int{4100}, stays: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := agyWorld(t, true)
			agySpentA(t)
			o := orca(t, c.ps...)
			o.stays = c.stays
			for _, pid := range c.logs {
				acpLog(t, pid)
			}
			if c.turn > 0 {
				acpTurn(t, time.Now().Add(-c.turn))
			}
			to, waiting, err := SwitchAgyWhenSpent(context.Background())
			if err != nil || !waiting || to != "" || len(w.kr.writes) != 0 {
				t.Fatalf("SwitchAgyWhenSpent = %q, %v, %v; %d writes", to, waiting, err, len(w.kr.writes))
			}
			if got := o.endedPIDs(); len(got) > 0 && !c.stays {
				t.Fatalf("ended %v", got)
			}
			if got := AgyWaiting(); got == nil || got.To != "b@x.com" {
				t.Fatalf("AgyWaiting = %+v", got)
			}
		})
	}
}

// The gateway's loop, waiting on Orca's agy, makes the switch at its next
// look once it is idle rather than at the next full look, and not again
// within loginSwitchEvery of one it ended: an editor that starts it again
// at once doesn't have agy's usage read every agyWaitEvery.
func TestAgyAcpOnlyHolds(t *testing.T) {
	agyWorld(t, true)
	orca(t)
	acpLog(t, 4100)
	idle := AgyRunning{PIDs: []int{4100}, Acp: []int{4100}}
	if !agyAcpOnlyHolds(idle) {
		t.Fatal("Orca's idle agy holds the switch back to the full look")
	}
	if r := (AgyRunning{App: true, PIDs: []int{4100}, Acp: []int{4100}}); agyAcpOnlyHolds(r) {
		t.Fatal("the app beside it is quit for magpie's own switch")
	}
	agyAcpEnded.Store(time.Now().UnixNano())
	if agyAcpOnlyHolds(idle) {
		t.Fatal("tried again within loginSwitchEvery of an end")
	}
}

// The user's pick ends Orca's idle agy and is made as asked; one in a
// turn is held, and made by the next look once the turn is over.
func TestAgyPickEndsIdleAcp(t *testing.T) {
	t.Run("idle", func(t *testing.T) {
		w := agyWorld(t, true)
		o := orca(t, proc.Kin{PID: 4100, PPID: 900, Args: orcaAcp})
		acpLog(t, 4100)
		pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
		if err != nil || pick != nil || agyFirst(t) != "b@x.com" || len(w.kr.writes) == 0 {
			t.Fatalf("SwitchLoginHow with Orca's idle agy = %+v, %v; first %q", pick, err, agyFirst(t))
		}
		if got := o.endedPIDs(); !slices.Equal(got, []int{4100}) {
			t.Fatalf("ended %v", got)
		}
		if agyPickWaiting() {
			t.Fatal("a pick made is still held")
		}
	})
	t.Run("in a turn", func(t *testing.T) {
		w := agyWorld(t, true)
		o := orca(t, proc.Kin{PID: 4100, PPID: 900, Args: orcaAcp})
		acpLog(t, 4100)
		acpTurn(t, time.Now())
		pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
		if err != nil || pick == nil || !pick.Waiting {
			t.Fatalf("SwitchLoginHow with Orca's agy in a turn = %+v, %v", pick, err)
		}
		retryAgyPick(context.Background())
		if len(w.kr.writes) != 0 || len(o.endedPIDs()) != 0 {
			t.Fatalf("switched in the turn: %d writes, ended %v", len(w.kr.writes), o.endedPIDs())
		}
		acpTurn(t, time.Now().Add(-5*time.Minute))
		retryAgyPick(context.Background())
		if agyFirst(t) != "b@x.com" || agyPickWaiting() || !slices.Equal(o.endedPIDs(), []int{4100}) {
			t.Fatalf("once the turn finished: first %q, held %v, ended %v", agyFirst(t), agyPickWaiting(), o.endedPIDs())
		}
	})
}

// The command line says what to quit, and ends nothing.
func TestAgySwitchLoginLeavesAcp(t *testing.T) {
	agyWorld(t, true)
	o := orca(t, proc.Kin{PID: 4100, PPID: 900, Args: orcaAcp})
	acpLog(t, 4100)
	if err := SwitchLogin(agyCLIID, "b@x.com"); err == nil || agyFirst(t) == "b@x.com" {
		t.Fatalf("SwitchLogin with Orca's agy = %v, first %q", err, agyFirst(t))
	}
	if got := o.endedPIDs(); len(got) != 0 {
		t.Fatalf("ended %v", got)
	}
}
