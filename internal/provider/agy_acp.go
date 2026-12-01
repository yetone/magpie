package provider

// agy's ACP server (`agy acp`), which an editor drives in place of agy's
// terminal: Orca keeps one running per chat between messages (`agy.exe
// acp --dangerously-skip-permissions`) and stops it itself only after 30
// idle minutes (nativeChatIdleStopMinutes), so a switch waiting for agy
// to quit waited for good (Yanzhongixuy on X, #8429). Like agy itself,
// a running ACP server keeps the account it read at its first session
// and renews that account's token into agy's sign-in, writing it back
// over a switch: agy 1.5.21 did so against a stand-in for Google, and a
// new one started on the switched sign-in loaded the old conversation
// (session/load) on the new account. So one that is idle is ended for a
// switch, and the editor starts it again for the next message:
//
//   - idle is no conversation written to for agyQuietBeforeQuit, as for
//     the Antigravity app: a turn keeps a conversation's -wal written to,
//     and an idle ACP server keeps none;
//   - only an ACP server on the user's own folder, whose conversations
//     are the ones looked at: one with --gemini-dir or --app-data-dir
//     (T3 Code's) is not, and nor is one without its log in
//     ~/.gemini/antigravity-cli/log (acp-server-<time>-<pid>.log, named
//     by its pid), as with GEMINI_HOME set elsewhere;
//   - only when nothing else of agy's runs but the app: an agy in a
//     terminal and the agy-cli plugin's still hold the switch back.
//
// The command line's switch still refuses (SwitchLogin): it says what to
// quit, and ends nothing.

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// agyAcpEnd ends an ACP server (its children with it on Windows), and
// agyAcpGone is how long its end is waited for; a test stands in.
var (
	agyAcpEnd  = proc.End
	agyAcpGone = 10 * time.Second
)

// agyAcpEnded is when agyEndIdleAcp last ended one (Unix nanoseconds):
// a switch it is ended for and still refused (an editor that started it
// again at once) waits for the next full look, so agy's usage isn't read
// again every agyWaitEvery (agyAcpOnlyHolds).
var agyAcpEnded atomic.Int64

// agyAcpOnlyHolds says magpie's own switch waiting on r can be tried
// before the next full look: r is idle ACP servers alone, the app not
// running, and none was ended for a switch within loginSwitchEvery.
func agyAcpOnlyHolds(r AgyRunning) bool {
	return !r.App && time.Since(time.Unix(0, agyAcpEnded.Load())) >= loginSwitchEvery && agyAcpIdle(r)
}

// agyOwnAcp says args is agy's ACP server on agy's own folder: agy with
// acp its first word that isn't a flag, and no folder of its own.
func agyOwnAcp(args string) bool {
	if agyProcKind(args) != "agy" {
		return false
	}
	_, _, rest := agyCommand(args)
	sub := ""
	for _, f := range strings.Fields(rest) {
		// as --gemini-dir or --gemini_dir (agy's updater)
		if n := strings.ReplaceAll(f, "_", "-"); strings.HasPrefix(n, "--gemini-dir") || strings.HasPrefix(n, "--app-data-dir") {
			return false
		}
		if sub == "" && !strings.HasPrefix(f, "-") {
			sub = f
		}
	}
	return sub == "acp"
}

// agyAcpIdle says r is ACP servers of agy's own alone, beside the app at
// most, each with its log in the user's folder, and no conversation
// written to within agyQuietBeforeQuit: ending them cuts no turn short.
func agyAcpIdle(r AgyRunning) bool {
	if len(r.Plugin) > 0 || len(r.PIDs) == 0 || len(r.Acp) != len(r.PIDs) {
		return false
	}
	if agyTurnWithin(agyQuietBeforeQuit) != "" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	es, err := os.ReadDir(filepath.Join(home, ".gemini", "antigravity-cli", "log"))
	if err != nil {
		return false
	}
	for _, pid := range r.Acp {
		end := fmt.Sprintf("-%d.log", pid)
		if !slices.ContainsFunc(es, func(e os.DirEntry) bool {
			return strings.HasPrefix(e.Name(), "acp-server-") && strings.HasSuffix(e.Name(), end)
		}) {
			return false
		}
	}
	return true
}

// agyEndIdleAcp ends r's ACP servers for the switch to to when they are
// idle (agyAcpIdle), and answers once they are gone: true, for the
// switch to be tried again, false when they weren't idle or didn't end.
func agyEndIdleAcp(ctx context.Context, r AgyRunning, to string) bool {
	if !agyAcpIdle(r) {
		return false
	}
	agyAcpEnded.Store(time.Now().UnixNano())
	for _, pid := range r.Acp {
		if err := agyAcpEnd(pid); err != nil {
			log.Printf("agy: ending agy's idle ACP server (pid %d) for the switch to %s: %v", pid, to, err)
			return false
		}
	}
	log.Printf("agy: ended agy's idle ACP server (pid %s) for the switch to %s; the editor that runs it starts it again on %s for its next message", strings.Trim(fmt.Sprint(r.Acp), "[]"), to, to)
	deadline := time.Now().Add(agyAcpGone)
	for {
		now, err := agyRunningNow(ctx)
		if err == nil && !slices.ContainsFunc(r.Acp, func(pid int) bool { return slices.Contains(now.PIDs, pid) }) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}
