package agent

// Kimi Code's status line, magpie's (makaba on Discord: with Kimi Code on
// magpie, /usage shows no quota). Kimi Code's /usage reads a plan's quota
// only for its own sign-in (isManagedUsageProvider: the provider
// "managed:kimi-code"), so on magpie's provider it shows the session's
// tokens and nothing of the accounts. Kimi Code 0.30 on runs a command of
// the user's for its footer: tui.toml's [status_line] command, run through
// sh -c (cmd.exe /d /s /c on Windows) with a JSON snapshot on stdin, its
// first line in place of the footer's first line, given 300ms and rerun
// at most once a second. The switch on Kimi Code's row writes that command
// to run this magpie's `magpie statusline` (statusline_cli.go), which
// prints Kimi's modes and model, then the windows of the accounts magpie
// serves as the gateway last read them. A command of the user's own is
// never written over: the switch isn't offered while one is there, and on
// is refused. Off and Disconnect take out only magpie's. Kimi reads
// tui.toml when it starts and on /reload; it writes the command back when
// it rewrites the file. Only on this computer, and not for the old
// kimi-cli (~/.kimi), which has no tui.toml.

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// kimiStatusTable is tui.toml's table of the footer's first line.
const kimiStatusTable = "status_line"

// kimiStatusCommand is the command that runs exe's statusline as Kimi Code
// runs it: through sh -c, a path quoted as claudeStatusCommand quotes it;
// on Windows through cmd.exe, where only double quotes keep a path with a
// space one word, and in forward slashes, which claudeStatusOurs reads as
// a POSIX shell does (a bare \ would escape the next letter).
func kimiStatusCommand(exe, goos string) string {
	if goos != "windows" {
		return claudeStatusCommand(exe, goos)
	}
	return `"` + strings.ReplaceAll(exe, `\`, "/") + `" statusline`
}

// kimiStatusField is the statusline switch of Kimi Code's tui.toml in dir;
// legacy is the old kimi-cli, which has none.
func kimiStatusField(at place, dir string, legacy bool) Field {
	path := filepath.Join(dir, "tui.toml")
	// has: tui.toml has a command; ours: it runs magpie's
	cur := func() (has, ours bool, err error) {
		t, err := edit.GetTOMLTable(path, kimiStatusTable)
		if err != nil {
			return false, false, err
		}
		cmd := strings.TrimSpace(t["command"])
		if cmd == "" {
			return false, false, nil
		}
		return true, claudeStatusOurs(cmd), nil
	}
	here := at.base == nil
	return Field{
		Key: "statusline", Label: "status line", Quiet: true,
		Get: func() string {
			if legacy || !here {
				return ""
			}
			if _, ours, _ := cur(); ours {
				return "on"
			}
			return ""
		},
		Set: func(v string) error {
			switch v {
			case "", "off":
				if legacy || !here {
					return nil
				}
				if _, ours, err := cur(); err != nil || !ours {
					return err
				}
				return edit.DelTOMLKey(path, kimiStatusTable, "command")
			case "on":
				if legacy {
					return fmt.Errorf("the old kimi-cli has no status line; magpie's is for Kimi Code")
				}
				if !here {
					return fmt.Errorf("magpie's status line is for Kimi Code on this computer, not in WSL")
				}
				has, ours, err := cur()
				if err != nil {
					return err
				}
				if ours {
					return nil
				}
				if has {
					return fmt.Errorf("%s has a status line command of its own; magpie leaves it as it is (take it out there first, or add `magpie statusline` to the command it runs)", at.native(path))
				}
				return edit.SetTOMLKey(path, kimiStatusTable, "command", kimiStatusCommand(claudeStatusExe(), runtime.GOOS))
			}
			return fmt.Errorf("status line is on or off, not %q", v)
		},
		Options: func(map[string]string) []Option {
			// a distro's file isn't read: a stopped one would start (#3896)
			if legacy || !here {
				return nil
			}
			if has, ours, err := cur(); err != nil || has && !ours {
				return nil
			}
			return []Option{{Value: "on", Note: "the use of the accounts magpie serves, under Kimi Code's prompt"}}
		},
	}
}
