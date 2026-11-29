package gui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// TestRestartKeepsConnectedAgents: a restart that arranged its replacement
// leaves Codex wired to magpie with Put agents back when quitting on
// (#7069). The relaunch and the restore are faked; the restart and
// shutdown decisions between them are the real ones.
func TestRestartKeepsConnectedAgents(t *testing.T) {
	for _, how := range []string{"plain", "update", "automatic", "fallback"} {
		t.Run(how, func(t *testing.T) {
			sandboxHome(t)
			s := settings.Load()
			s.RestoreOnQuit = true
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			oldServed, oldDetect, oldRestore := servedHere, quitDetect, quitRestore
			oldBundle, oldExe, oldRelaunch, oldHands, oldUpdates := bundleOf, executable, relaunchBinary, handsOver, updates
			t.Cleanup(func() {
				restartArranged.Store(false)
				servedHere, quitDetect, quitRestore = oldServed, oldDetect, oldRestore
				bundleOf, executable, relaunchBinary, handsOver, updates = oldBundle, oldExe, oldRelaunch, oldHands, oldUpdates
			})
			connected := []*agent.Agent{{ID: "codex", Name: "Codex"}}
			servedHere = func() bool { return true }
			quitDetect = func() []*agent.Agent { return connected }
			restored := 0
			quitRestore = func(as []*agent.Agent) ([]string, error) {
				restored++
				return []string{"codex"}, nil
			}
			bundleOf = func() string { return "" }
			exe := filepath.Join(t.TempDir(), "magpie.exe")
			if err := os.WriteFile(exe, []byte("old magpie"), 0o600); err != nil {
				t.Fatal(err)
			}
			self, err := os.Stat(exe)
			if err != nil {
				t.Fatal(err)
			}
			executable = func() (string, error) { return exe, nil }
			handsOver = func() bool { return false } // Windows' relaunch path
			updates = &updater{exe: exe, self: self}
			launches := 0
			relaunchBinary = func(path, aside string, window bool, view string) error {
				if path != exe {
					t.Fatalf("relaunch %q, want the app %q", path, exe)
				}
				launches++
				return nil
			}
			switch how {
			case "plain":
				if !restartSelfNow(false, true, "settings") {
					t.Fatal("plain restart was not arranged")
				}
			case "update", "automatic":
				if err := os.WriteFile(exe, []byte("new magpie version"), 0o600); err != nil {
					t.Fatal(err)
				}
				if !restartInto(false, true, "settings", how == "automatic") {
					t.Fatal("updated restart was not arranged")
				}
			case "fallback":
				ho := &handover{fallback: func() error { return relaunchBinary(exe, "", true, "settings") }}
				if !ho.fail(errors.New("the successor could not take the socket")) {
					t.Fatal("fallback restart was not arranged")
				}
			}
			if launches != 1 {
				t.Fatalf("arranged %d relaunches, want one", launches)
			}
			restoreAgentsOnQuit()
			if restored != 0 {
				t.Fatalf("a %s restart put the connected Codex back on its own provider", how)
			}
		})
	}
}

func TestRestartFailureStillRestoresOnLaterQuit(t *testing.T) {
	for _, how := range []string{"plain", "update", "automatic", "fallback"} {
		t.Run(how, func(t *testing.T) {
			sandboxHome(t)
			s := settings.Load()
			s.RestoreOnQuit = true
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			oldServed, oldDetect, oldRestore := servedHere, quitDetect, quitRestore
			oldBundle, oldExe, oldRelaunch, oldHands, oldUpdates := bundleOf, executable, relaunchBinary, handsOver, updates
			t.Cleanup(func() {
				restartArranged.Store(false)
				servedHere, quitDetect, quitRestore = oldServed, oldDetect, oldRestore
				bundleOf, executable, relaunchBinary, handsOver, updates = oldBundle, oldExe, oldRelaunch, oldHands, oldUpdates
			})
			connected := []*agent.Agent{{ID: "codex", Name: "Codex"}}
			servedHere = func() bool { return true }
			quitDetect = func() []*agent.Agent { return connected }
			restored := 0
			quitRestore = func(as []*agent.Agent) ([]string, error) {
				if len(as) != 1 || as[0] != connected[0] {
					t.Fatalf("restoring a different set of connected agents: %+v", as)
				}
				restored++
				return []string{"codex"}, nil
			}
			bundleOf = func() string { return "" }
			exe := filepath.Join(t.TempDir(), "magpie.exe")
			if err := os.WriteFile(exe, []byte("old magpie"), 0o600); err != nil {
				t.Fatal(err)
			}
			self, err := os.Stat(exe)
			if err != nil {
				t.Fatal(err)
			}
			executable = func() (string, error) { return exe, nil }
			handsOver = func() bool { return false }
			updates = &updater{exe: exe, self: self}
			relaunchBinary = func(string, string, bool, string) error {
				return &update.BlockedError{Err: errors.New("the successor was refused")}
			}
			var restarted bool
			switch how {
			case "plain":
				restarted = restartSelfNow(false, true, "settings")
			case "update", "automatic":
				if err := os.WriteFile(exe, []byte("new magpie version"), 0o600); err != nil {
					t.Fatal(err)
				}
				restarted = restartInto(false, true, "settings", how == "automatic")
			case "fallback":
				ho := &handover{fallback: func() error { return relaunchBinary(exe, "", true, "settings") }}
				restarted = ho.fail(errors.New("the successor could not take the socket"))
			}
			if restarted {
				t.Fatal("a failed restart said the app could quit")
			}
			restoreAgentsOnQuit()
			if restored != 1 {
				t.Fatalf("the later real quit restored agents %d times, want once", restored)
			}
		})
	}
}

func TestRestartKeepsExplicitDisconnect(t *testing.T) {
	oldRestart := restartArranged.Swap(true)
	oldDetect, oldRestore := quitDetect, quitRestore
	t.Cleanup(func() {
		restartArranged.Store(oldRestart)
		quitDetect, quitRestore = oldDetect, oldRestore
	})
	connected := []*agent.Agent{{ID: "codex", Name: "Codex"}}
	quitDetect = func() []*agent.Agent { return connected }
	restored := 0
	quitRestore = func(as []*agent.Agent) ([]string, error) {
		if len(as) != 1 || as[0] != connected[0] {
			t.Fatalf("explicit disconnect got different agents: %+v", as)
		}
		restored++
		return []string{"codex"}, nil
	}
	if err := quitDisconnect(); err != nil {
		t.Fatal(err)
	}
	if restored != 1 {
		t.Fatalf("explicit disconnect restored agents %d times, want once", restored)
	}
}
