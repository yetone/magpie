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
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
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
	// a turn that ended in a quota refusal wrote its conversation just
	// now, and is over (agyAcpRefused); the app's own turns are another's
	if agyTurnWithin(agyQuietBeforeQuit) != "" && (r.App || !agyAcpRefused(r.Acp)) {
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

// A quota refusal agy's ACP server logs (#8384, #8429): agy 1.5.21 writes
// a turn's end on a used-up quota as
//
//	E1201 16:11:07.474350     253 errorreport.go:282] agent executor error: generating and executing: transport error (ResourceExhausted, HTTP 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 95h50m36s.: RESOURCE_EXHAUSTED (code 429): …
//
// in its log, after "applyAuthResult: email=…" for the account it runs
// on, and each prompt it is sent as "ACP Request received:
// session/prompt". Orca shows the refusal and stops, so the account is
// spent now, not at the next reading of its usage (loginSwitchEvery
// away), and the turn is over: the server is idle until its next prompt
// (agyAcpRefused). "Individual" is the Gemini models' quota, "Third-party"
// the Claude and GPT models' (routing.go's antigravityPoolQuota). A bare
// "Resource has been exhausted" is a refusal of the request, not a quota,
// and counts for nothing.
var (
	agyQuotaLine  = lazyre.New(`(?i)\bagent executor error:.*\b429\b.*?\b(individual|third-party) quota reached\b`)
	agyQuotaReset = lazyre.New(`(?i)\bresets in ((?:\d+h)?(?:\d+m)?(?:\d+(?:\.\d+)?s)?)`)
	agyAuthLine   = lazyre.New(`\bapplyAuthResult: email=([^,\s]+)`)
	agyGlogTime   = lazyre.New(`^[IWEF](\d{4} \d{2}:\d{2}:\d{2}(?:\.\d+)?)\s`)
)

const agyPromptLine = "ACP Request received: session/prompt"

// agyAcpLog is what one ACP server's log has said, read as it grows.
type agyAcpLog struct {
	off  int64
	pid  int
	as   string // the account it last signed in as
	turn bool   // a prompt came after its last refusal
	// its last prompt, when its line tells
	prompt time.Time
	// its last quota refusal: when, on which account, which quota, and
	// until when it says
	quota  time.Time
	quotaA string
	kind   string
	until  time.Time
}

var agyAcpLogs = struct {
	sync.Mutex
	m map[string]*agyAcpLog
}{m: map[string]*agyAcpLog{}}

// agyAcpLogDir is where agy's ACP servers on the user's own folder log.
func agyAcpLogDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "log")
}

// agyAcpTail is how much of a log first seen is read: its start, for the
// account, and its end.
const (
	agyAcpHead = 64 << 10
	agyAcpTail = 1 << 20
)

// agyGlogAt is when a glog line was written, in local time, which names
// no year: the latest one not past now.
func agyGlogAt(line string, now time.Time) (time.Time, bool) {
	m := agyGlogTime.FindStringSubmatch(line)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("0102 15:04:05.999999999", m[1], time.Local)
	if err != nil {
		return time.Time{}, false
	}
	t = time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.Local)
	if t.After(now.Add(24 * time.Hour)) {
		t = t.AddDate(-1, 0, 0)
	}
	return t, true
}

// read takes in a log's whole lines, in order.
func (l *agyAcpLog) read(b []byte, now time.Time) {
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case strings.Contains(line, "applyAuthResult: email="):
			if m := agyAuthLine.FindStringSubmatch(line); m != nil {
				l.as = m[1]
			}
		case strings.Contains(line, agyPromptLine):
			l.turn = true
			if at, ok := agyGlogAt(line, now); ok {
				l.prompt = at
			}
		case strings.Contains(line, "quota reached"):
			m := agyQuotaLine.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			at, ok := agyGlogAt(line, now)
			if !ok {
				continue
			}
			l.turn = false
			l.quota, l.quotaA, l.kind = at, l.as, strings.ToLower(m[1])
			l.until = at.Add(loginSwitchEvery) // it doesn't say: until the next reading
			if r := agyQuotaReset.FindStringSubmatch(line); r != nil && r[1] != "" {
				if d, err := time.ParseDuration(r[1]); err == nil && d > 0 {
					l.until = at.Add(d)
				}
			}
		}
	}
}

// agyAcpScan reads what agy's ACP servers' logs have added since the last
// scan: a log is read once, then only as it grows. One untouched for a
// day is let go.
func agyAcpScan() {
	dir := agyAcpLogDir()
	es, err := os.ReadDir(dir)
	now := time.Now()
	agyAcpLogs.Lock()
	defer agyAcpLogs.Unlock()
	seen := map[string]bool{}
	if err == nil {
		for _, e := range es {
			name := e.Name()
			if !strings.HasPrefix(name, "acp-server-") || !strings.HasSuffix(name, ".log") {
				continue
			}
			fi, err := e.Info()
			if err != nil || now.Sub(fi.ModTime()) > 24*time.Hour {
				continue
			}
			p := filepath.Join(dir, name)
			seen[p] = true
			l := agyAcpLogs.m[p]
			if l != nil && fi.Size() == l.off {
				continue
			}
			if l == nil || fi.Size() < l.off { // new, or written anew
				l = &agyAcpLog{}
				if i := strings.LastIndexByte(strings.TrimSuffix(name, ".log"), '-'); i >= 0 {
					l.pid, _ = strconv.Atoi(strings.TrimSuffix(name, ".log")[i+1:])
				}
				agyAcpLogs.m[p] = l
			}
			l.scan(p, fi.Size(), now)
		}
	}
	for p := range agyAcpLogs.m {
		if !seen[p] {
			delete(agyAcpLogs.m, p)
		}
	}
}

// scan reads p from where it was left, up to its last whole line. A
// long log first seen is read at its start, for the account, and its
// last agyAcpTail from the first whole line there.
func (l *agyAcpLog) scan(p string, size int64, now time.Time) {
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	midLine := false
	if l.off == 0 && size > agyAcpHead+agyAcpTail {
		head := make([]byte, agyAcpHead)
		n, _ := io.ReadFull(f, head)
		if i := bytes.LastIndexByte(head[:n], '\n'); i >= 0 {
			l.read(head[:i], now)
		}
		l.off, midLine = size-agyAcpTail, true
	}
	if _, err := f.Seek(l.off, io.SeekStart); err != nil {
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, size-l.off))
	if err != nil {
		return
	}
	if midLine {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return
		}
		b, l.off = b[i+1:], l.off+int64(i+1)
	}
	end := bytes.LastIndexByte(b, '\n')
	if end < 0 {
		return
	}
	l.read(b[:end], now)
	l.off += int64(end + 1)
}

// agyQuotaSpent says agy's ACP server logged a quota refusal for email
// since since (the last switch), whose quota hasn't reset yet: kind is
// "individual" or "third-party".
func agyQuotaSpent(email string, since, now time.Time) (kind string, ok bool) {
	agyAcpScan()
	agyAcpLogs.Lock()
	defer agyAcpLogs.Unlock()
	var at time.Time
	for _, l := range agyAcpLogs.m {
		if l.quota.After(since) && l.quota.After(at) && now.Before(l.until) && l.quotaA != "" && strings.EqualFold(l.quotaA, email) {
			at, kind, ok = l.quota, l.kind, true
		}
	}
	return kind, ok
}

// agyQuotaNewest is the latest quota refusal any ACP server logged.
func agyQuotaNewest() time.Time {
	agyAcpScan()
	agyAcpLogs.Lock()
	defer agyAcpLogs.Unlock()
	var at time.Time
	for _, l := range agyAcpLogs.m {
		if l.quota.After(at) {
			at = l.quota
		}
	}
	return at
}

// agyQuotaPools is the pool of q a refusal of kind's quota is about: the
// most used of the Gemini pools for "individual", of the others for
// "third-party"; nil when q has none.
func agyQuotaPools(q SubscriptionQuota, kind string) []string {
	best, used := "", -1.0
	for _, w := range q.Windows {
		if w.Pool == "" || w.Model != "" || w.Family != "" || w.Text {
			continue
		}
		if strings.HasPrefix(strings.ToLower(w.Pool), "gemini") != (kind == "individual") {
			continue
		}
		if w.Used > used {
			best, used = w.Pool, w.Used
		}
	}
	if best == "" {
		return nil
	}
	return []string{best}
}

// agyAcpRefused says each of pids' last turn, as its log tells, ended in
// a quota refusal, with no prompt since and no conversation written to
// past agyQuotaSettle after it: it is idle, though the refused turn wrote
// its conversation within agyQuietBeforeQuit.
func agyAcpRefused(pids []int) bool {
	if len(pids) == 0 {
		return false
	}
	agyAcpScan()
	agyAcpLogs.Lock()
	var last time.Time
	for _, pid := range pids {
		found := false
		for _, l := range agyAcpLogs.m {
			if l.pid == pid && !l.quota.IsZero() && !l.turn {
				found = true
				if l.quota.After(last) {
					last = l.quota
				}
				break
			}
		}
		if !found {
			agyAcpLogs.Unlock()
			return false
		}
	}
	agyAcpLogs.Unlock()
	return agyTurnWithin(time.Since(last.Add(agyQuotaSettle))) == ""
}

// agyTurnRefused says the turn agy last wrote a conversation for, in the
// user's folder or in homes, ended in a quota refusal: the newest one
// any ACP server logged, with no prompt to any since, and no
// conversation written to past agyQuotaSettle after it. The turn check
// (agyTurnUnderWay) holds a switch back for agyBusyWindow after a turn;
// one refused is over, and its account spent.
func agyTurnRefused(homes ...string) bool {
	agyAcpScan()
	agyAcpLogs.Lock()
	var last time.Time
	for _, l := range agyAcpLogs.m {
		if l.quota.After(last) {
			last = l.quota
		}
	}
	for _, l := range agyAcpLogs.m {
		if l.prompt.After(last) || l.turn && l.prompt.IsZero() {
			last = time.Time{}
		}
	}
	agyAcpLogs.Unlock()
	return !last.IsZero() && agyTurnWithin(time.Since(last.Add(agyQuotaSettle)), homes...) == ""
}

// agyQuotaSettle is how long after a refusal its turn may still write
// its conversation: a prompt sent since is a turn of its own.
var agyQuotaSettle = 10 * time.Second
