package provider

// agy's account switched by itself when it runs low (#1908), and the
// check every switch of agy's sign-in makes first: nothing running on it.
//
// A switch writes the keyring entry agy and the Antigravity app read.
// One already running keeps the account it read at start, and renews that
// account's token about five minutes before it runs out, writing it back
// into the same entry: the switch is undone within the hour, and the
// account the user was moved off is spent on. So a switch, the user's or
// magpie's, is made only while no agy and no Antigravity app runs on agy's
// own sign-in; one run by the agy-cli plugin for another account (HOME in
// its own folder, SSH_CONNECTION set, so agy keeps that sign-in in a file
// there) never touches the entry and doesn't count. agy's ACP server that
// an editor such as Orca keeps running is ended for a switch once idle,
// and the editor starts it again (agy_acp.go).
//
// With "Switch by itself when an account runs low" on as well
// (Provider.AutoSwitch, off unless the user turns it on), magpie reads the
// account agy is on every loginSwitchEvery; when one of its quota pools
// (Gemini, Claude & GPT, …) is at the subscription's spent share, it
// signs agy in to the first other account whose same pools have room.
// Google's quota is per pool, each with its own windows, so an account
// past its line in one pool is not past it in another: only the pools
// that are spent need room on the next. While agy runs, the switch waits,
// looking at the processes every agyWaitEvery, and is made once they have
// ended, before the next agy starts as far as a look can tell; agy's ACP
// servers alone, idle, are ended for it (agyEndIdleAcp). The
// account magpie moved off is not signed in again by itself: one used up,
// then the next.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// agyFamily and agyEnvOf are how agy's processes are listed and told
// apart, and agySelfPID which of them is magpie itself; a test stands in
// for them (its own PID can be one a fake list gives agy, #8810).
var (
	agyFamily  = proc.Family
	agyEnvOf   = proc.EnvOf
	agySelfPID = os.Getpid
)

// agyWaitEvery is how often a switch waiting for agy to end looks again.
var agyWaitEvery = 10 * time.Second

// agyProcKind is "agy" for the agy CLI, "app" for the Antigravity app's
// main process, "" for anything else: its helpers (--type=…) and the
// language server it ships end with it, and agy's own updater (agy
// --bg-updater), which agy leaves running after it quits, on Windows
// for good (#1762). The updater only fetches and installs a new agy
// (jetski/cli/updater): it never reads or writes the sign-in, so a
// switch made under it holds.
func agyProcKind(args string) string {
	low, base, rest := agyCommand(args)
	if base == "agy" || base == "agy.exe" {
		for _, f := range strings.Fields(rest) {
			if f == "--bg-updater" || strings.HasPrefix(f, "--bg-updater=") {
				return ""
			}
		}
		return "agy"
	}
	if strings.Contains(rest, "--type=") {
		return ""
	}
	// macOS: Antigravity.app/Contents/MacOS/…; Windows:
	// %LOCALAPPDATA%\Programs\antigravity\Antigravity.exe; Linux:
	// …/antigravity/antigravity
	if strings.Contains(low, "/antigravity.app/contents/macos/") ||
		base == "antigravity.exe" && strings.Contains(low, "/antigravity/") ||
		base == "antigravity" && strings.Contains(low, "/antigravity/") {
		return "app"
	}
	return ""
}

// agyCommand splits a command line into its program, lowercased with
// forward slashes, the program's own name, and the rest.
func agyCommand(args string) (low, base, rest string) {
	exe := args
	if strings.HasPrefix(exe, `"`) {
		if i := strings.Index(exe[1:], `"`); i >= 0 {
			exe, rest = exe[1:1+i], exe[2+i:]
		}
	} else if i := strings.IndexByte(exe, ' '); i >= 0 {
		exe, rest = exe[:i], exe[i:]
	}
	low = strings.ToLower(strings.ReplaceAll(exe, `\`, "/"))
	return low, low[strings.LastIndexByte(low, '/')+1:], rest
}

// AgyRunning is what runs on agy's own sign-in now: the Antigravity
// app, and agy CLIs by pid, the agy-cli plugin's own apart (Plugin: kept
// for a request served before Only switch was ticked, each ends after ten
// idle minutes). As a switch's refusal it names them for the user to
// quit; the GUI says the same in the reader's language (code
// agy_running). Acp is those of PIDs that are agy's ACP server on the
// user's own folder (agyOwnAcp), which an editor such as Orca keeps
// running between messages and starts again by itself: ended for a
// switch once idle (agy_acp.go).
type AgyRunning struct {
	App    bool
	PIDs   []int
	Plugin []int
	Acp    []int
}

func (r AgyRunning) none() bool { return !r.App && len(r.PIDs) == 0 && len(r.Plugin) == 0 }

// names is r as the user would quit it: "the Antigravity app",
// "agy (pid 123)".
func (r AgyRunning) names() []string {
	var out []string
	if r.App {
		out = append(out, "the Antigravity app")
	}
	for _, pid := range r.PIDs {
		out = append(out, fmt.Sprintf("agy (pid %d)", pid))
	}
	for _, pid := range r.Plugin {
		out = append(out, fmt.Sprintf("agy (pid %d, the Antigravity CLI plugin's, which ends by itself within ten minutes)", pid))
	}
	return out
}

func (r *AgyRunning) Error() string {
	return fmt.Sprintf("quit %s first: while it runs it keeps the account it started on, and writes it back over a switch; nothing was changed", strings.Join(r.names(), ", "))
}

// AgyUnlistedError is a switch refused because the processes couldn't be
// listed: whether agy runs is unknown.
type AgyUnlistedError struct{ Err error }

func (e *AgyUnlistedError) Error() string {
	return fmt.Sprintf("magpie couldn't tell whether agy or the Antigravity app is running (%v); nothing was changed", e.Err)
}

func (e *AgyUnlistedError) Unwrap() error { return e.Err }

// agyRunningOwn lists what runs on agy's own sign-in now (AgyRunning's
// names). A process whose environment can't be read is counted: it may
// be on the keyring. One magpie started (the agy-cli plugin's) is told by
// its environment too; on Windows, which doesn't tell it, one of
// magpie's is the plugin's, which runs agy on the keyring for a moment
// only to read its usage.
func agyRunningOwn(ctx context.Context) ([]string, error) {
	r, err := agyRunningNow(ctx)
	return r.names(), err
}

func agyRunningNow(ctx context.Context) (AgyRunning, error) {
	var r AgyRunning
	ps, err := agyFamily(ctx)
	if err != nil {
		return r, err
	}
	me := agySelfPID()
	parent := make(map[int]int, len(ps))
	for _, p := range ps {
		parent[p.PID] = p.PPID
	}
	mine := func(pid int) bool {
		for i := 0; i < 64 && pid > 1; i++ {
			if pid = parent[pid]; pid == me {
				return true
			}
		}
		return false
	}
	for _, p := range ps {
		if p.PID == me {
			continue
		}
		switch agyProcKind(p.Args) {
		case "app":
			r.App = true
		case "agy":
			env, err := agyEnvOf(ctx, p.PID, "SSH_CONNECTION")
			if err == nil && env["SSH_CONNECTION"] != "" {
				continue // its sign-in is in a file under its HOME
			}
			if !mine(p.PID) {
				r.PIDs = append(r.PIDs, p.PID)
				if agyOwnAcp(p.Args) {
					r.Acp = append(r.Acp, p.PID)
				}
			} else if !errors.Is(err, proc.ErrNoEnv) {
				r.Plugin = append(r.Plugin, p.PID)
			}
		}
	}
	return r, nil
}

// agyQuitFirst is a switch's refusal while something runs on agy's
// sign-in (*AgyRunning): nil when nothing does. A listing that fails is
// unknown, and refused (*AgyUnlistedError).
func agyQuitFirst(ctx context.Context) error {
	r, err := agyRunningNow(ctx)
	if err != nil {
		return &AgyUnlistedError{err}
	}
	if !r.none() {
		return &r
	}
	return nil
}

// agyPoolsPast is the pools of q, by name, with a window of their own at
// share or past at now ("" for a window of the whole account's), and
// whether q is spent outright: held, or at its usage cap.
func agyPoolsPast(q SubscriptionQuota, share float64, caps WindowCaps, now time.Time) (pools []string, all bool) {
	// a pool's window is the pool's alone, set aside by the plugin or not
	whole := q
	whole.Windows = slices.DeleteFunc(slices.Clone(q.Windows), func(w QuotaWindow) bool { return w.Pool != "" })
	if q.Held || capReached(q, caps, now) || usedPast(whole, share, now) {
		return nil, true
	}
	for _, w := range q.Windows {
		if w.Pool == "" || w.Model != "" || w.Family != "" || w.Text || w.Used < share || resetPassed(w, now) {
			continue
		}
		if !slices.Contains(pools, w.Pool) {
			pools = append(pools, w.Pool)
		}
	}
	return pools, false
}

// agyHasRoom says q has room in each of pools below share: read, not
// held, with a window of each pool's own, none at share.
func agyHasRoom(q SubscriptionQuota, pools []string, share float64, caps WindowCaps, now time.Time) bool {
	if q.Error != "" {
		return false
	}
	past, all := agyPoolsPast(q, share, caps, now)
	if all {
		return false
	}
	for _, pool := range pools {
		if slices.Contains(past, pool) || !slices.ContainsFunc(q.Windows, func(w QuotaWindow) bool { return w.Pool == pool && w.Model == "" && w.Family == "" }) {
			return false
		}
	}
	return true
}

// agyAutoSwitching says magpie switches agy's account by itself: Only
// switch agy's sign-in and Switch by itself are both on. Unread, it
// doesn't: the keyring is written only on the user's word.
func agyAutoSwitching() bool {
	id := agySwitcher()
	if id == "" {
		return false
	}
	p, err := Find(id)
	return err == nil && p.AutoSwitch && !leftAlone(id)
}

// nextAgyLogin is the account, agy-cli's or agy-tui's, agy should be signed in to instead
// of the one it is on (from), when that one is spent: the first other
// account that is on, signed in, and has room in every pool from is past
// its line in. ok is false when agy should stay; then why, when not "",
// is what keeps magpie from telling whether agy should switch, or from
// switching it: the reading of the account agy is on failed, or no other
// account has room (#1762: a switch that never came said nothing).
func nextAgyLogin(ctx context.Context) (from, to string, ok bool, why string) {
	if !agyAutoSwitching() {
		return "", "", false, ""
	}
	id := agySwitcher()
	// the account agy is really on, read from its keyring, not magpie's
	// own pick: signed in outside magpie, agy is on another (qq101251 on
	// GitHub, #8429), and that one's usage is what says it is spent
	ls := Logins(id)
	s := MarkAgyOn(ls)
	if s.Unread != "" {
		return "", "", false, "agy's sign-in couldn't be read (" + s.Unread + "), so the account it is on is unknown"
	}
	var spares []string
	for _, l := range ls {
		switch {
		case l.Active:
			from = l.User
		case l.On && l.Lapsed == "" && !l.Token && !l.AccessOnly:
			spares = append(spares, l.User)
		}
	}
	if from == "" {
		if s.On != "" {
			return "", "", false, fmt.Sprintf("agy is signed in to %s, which isn't one of %s's accounts in magpie", s.On, id)
		}
		return "", "", false, fmt.Sprintf("agy is signed in to no %s account magpie has", id)
	}
	if len(spares) == 0 {
		return "", "", false, fmt.Sprintf("%s is the only %s account that is on and signed in", from, id)
	}
	share, _ := loginSwitching(id)
	now := time.Now()
	// the one reading of agy's usage magpie makes by itself (usageWithheld),
	// as printOnly: agy -p /usage alone (pluginLoginQuota)
	ctx = agySwitchReading(ctx)
	q, known := someLoginUsage(ctx, id, from)[from]
	// agy's ACP server refused a turn on from's quota since the last
	// switch: spent now, whatever the reading says yet (#8384, #8429)
	kind, refused := agyQuotaSpent(from, AgySwitchedAt(), now)
	if (!known || q.Error != "") && !refused {
		e := q.Error
		if !known {
			e = "no reading"
		}
		return "", "", false, fmt.Sprintf("%s's usage couldn't be read (%s), so whether it is spent is unknown", from, e)
	}
	var pools []string
	all := true
	if known && q.Error == "" {
		pools, all = agyPoolsPast(q, share, AccountCapsOf(id, from), now)
	}
	if !all && len(pools) == 0 && refused {
		pools = agyQuotaPools(q, kind)
		all = len(pools) == 0
	}
	if !all && len(pools) == 0 {
		return "", "", false, ""
	}
	if refused {
		log.Printf("agy: agy's ACP server was refused on %s's %s quota (RESOURCE_EXHAUSTED, 429); looking for an account with room now", from, kind)
	}
	// the spares only once the one agy is on is spent (someLoginUsage)
	u := someLoginUsage(ctx, id, spares...)
	for _, user := range spares {
		if q, known := u[user]; known && agyHasRoom(q, pools, share, AccountCapsOf(id, user), now) {
			return from, user, true, ""
		}
	}
	var each []string
	for _, user := range spares {
		switch q, known := u[user]; {
		case !known:
			each = append(each, user+": no reading")
		case q.Error != "":
			each = append(each, user+": "+q.Error)
		default:
			each = append(each, user+": spent")
		}
	}
	return "", "", false, fmt.Sprintf("%s has used its allowance, and no other account has room (%s)", from, strings.Join(each, "; "))
}

// agyPending is the switch a running agy holds back: from the account
// it is on to the one it goes to, zero for none. picked says the user
// picked it (agy_pick.go), through agent, rather than magpie.
var agyPending struct {
	sync.Mutex
	from, to string
	agent    string
	picked   bool
	said     bool       // its wait was logged
	running  AgyRunning // what it waits for
	turn     bool       // and a turn under way
	whyNot   string     // why no switch is made, as last logged
}

// AgyWait is a switch magpie makes by itself that a running agy or
// Antigravity app holds back: from the account agy is on, which is spent,
// to the next with room, once what runs has quit. The editor and agy's
// Agents rows say it, so a switch that hasn't come is not a mystery.
// Picked is the user's own pick held for later (agy_pick.go), Turn a
// turn under way that holds it too, Quits that magpie quits and reopens
// the idle Antigravity app for it.
type AgyWait struct {
	From   string `json:"from"`
	To     string `json:"to"`
	App    bool   `json:"app,omitempty"`
	PIDs   []int  `json:"pids,omitempty"`
	Plugin []int  `json:"plugin,omitempty"`
	Picked bool   `json:"picked,omitempty"`
	Turn   bool   `json:"turn,omitempty"`
	Quits  bool   `json:"quits,omitempty"`
}

// AgyWaiting is the switch waiting now, nil for none, or once Switch
// automatically is off for one magpie makes by itself.
func AgyWaiting() *AgyWait {
	agyPending.Lock()
	w := AgyWait{From: agyPending.from, To: agyPending.to, App: agyPending.running.App, PIDs: slices.Clone(agyPending.running.PIDs), Plugin: slices.Clone(agyPending.running.Plugin), Picked: agyPending.picked, Turn: agyPending.turn, Quits: AgyAppQuit != nil}
	agyPending.Unlock()
	if w.To == "" || !w.Picked && !agyAutoSwitching() {
		return nil
	}
	return &w
}

// SwitchAgyWhenSpent signs agy in to the next agy-cli account with room
// when the one it is on is spent (nextAgyLogin), once nothing runs on
// agy's sign-in, and answers the account it signed agy in to, "" when it
// stayed. waiting says a switch is due and held back by a running agy or
// Antigravity app.
func SwitchAgyWhenSpent(ctx context.Context) (to string, waiting bool, err error) {
	if agyPickWaiting() { // the user's own pick goes first (retryAgyPick)
		return "", true, nil
	}
	from, to, ok, why := nextAgyLogin(ctx)
	agyPending.Lock()
	if why != "" && why != agyPending.whyNot {
		log.Printf("agy: not switched by itself: %s", why)
	}
	agyPending.whyNot = why
	if !ok && !agyPending.picked {
		agyPending.from, agyPending.to, agyPending.said, agyPending.running, agyPending.turn = "", "", false, AgyRunning{}, false
	}
	agyPending.Unlock()
	if !ok {
		return "", false, nil
	}
	return switchAgyWhenFree(ctx, from, to)
}

// switchAgyWhenFree switches agy from from to to, unless something runs
// on agy's sign-in: then it is kept as pending, for the next look. agy's
// idle ACP servers alone are ended for it (agyEndIdleAcp), never the
// Antigravity app.
func switchAgyWhenFree(ctx context.Context, from, to string) (string, bool, error) {
	id := agySwitcher()
	if id == "" { // turned off since the look
		return "", false, nil
	}
	err := switchLoginBy(id, to, true)
	if busy, _, _ := agyBusy(err); busy != nil && !busy.App && agyEndIdleAcp(ctx, *busy, to) {
		err = switchLoginBy(id, to, true)
	}
	// a turn under way holds it back as what runs does: made at a later
	// look, not logged as a failure at each one
	if busy, turn, ok := agyBusy(err); ok {
		agyPending.Lock()
		defer agyPending.Unlock()
		if agyPending.picked { // the user picked meanwhile: theirs stays
			return "", true, nil
		}
		var r AgyRunning
		what := "the turn under way has finished"
		if busy != nil {
			r, what = *busy, strings.Join(busy.names(), ", ")+" has quit"
		}
		if !agyPending.said || !strings.EqualFold(agyPending.to, to) {
			log.Printf("agy: %s has used its allowance; the switch to %s is put off until %s: while it runs it keeps %s's sign-in and writes it back over a switch", from, to, what, from)
		}
		agyPending.from, agyPending.to, agyPending.said, agyPending.running, agyPending.turn = from, to, true, r, turn
		return "", true, nil
	}
	agyPending.Lock()
	if !agyPending.picked {
		agyPending.from, agyPending.to, agyPending.said, agyPending.running, agyPending.turn = "", "", false, AgyRunning{}, false
	}
	agyPending.Unlock()
	if err != nil {
		return "", false, err
	}
	share, _ := loginSwitching(id)
	log.Printf("agy: %s has used %g%% or more of its allowance; signed it in to %s", from, share, to)
	return to, false, nil
}

// KeepAgyOnAnAccountWithRoom is the look SwitchAgyWhenSpent makes, every
// loginSwitchEvery, and every agyWaitEvery while a switch waits for agy
// to end: then only the processes are listed, and the account agy is on
// is read again at the usual pace. A pick of the user's held for later
// (agy_pick.go) is looked at first, at once when it is held (agyWake),
// then every agyWaitEvery, and magpie's own look waits for it.
func KeepAgyOnAnAccountWithRoom(ctx context.Context) {
	agyLoopOn.Add(1)
	defer agyLoopOn.Add(-1)
	t := time.NewTimer(firstSignInLook)
	defer t.Stop()
	var full, refusal time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-agyWake:
		}
		if agyPickWaiting() { // the user's pick, looked at every agyWaitEvery
			c, cancel := context.WithTimeout(ctx, 3*time.Minute)
			retryAgyPick(c)
			cancel()
			if agyPickWaiting() {
				t.Reset(agyWaitEvery)
				continue
			}
		}
		agyPending.Lock()
		pending := agyPending.to != ""
		agyPending.Unlock()
		c, cancel := context.WithTimeout(ctx, time.Minute)
		waiting := false
		var err error
		due := !time.Now().Before(full)
		if !due && !pending {
			if at := agyQuotaNewest(); at.After(refusal) && at.After(AgySwitchedAt()) && agyAutoSwitching() {
				refusal, due = at, true
			}
		}
		if due || pending {
			// between full looks, only once agy has ended: then the look
			// is made again, the user's own switch since included
			// (agy's idle ACP servers alone are ended for it). A full
			// look lists no processes here: it lists them only if it has
			// a switch to make, and every 5 minutes a list of every
			// process (ps -A) was made for nothing, agy or no agy.
			held := false
			if !due {
				running, lerr := agyRunningNow(c)
				if held = lerr != nil || !running.none() && !agyAcpOnlyHolds(running); held && lerr == nil {
					agyPending.Lock()
					agyPending.running = running
					agyPending.Unlock()
				}
			}
			if held {
				waiting = true
			} else {
				if due {
					full = time.Now().Add(loginSwitchEvery)
				}
				_, waiting, err = SwitchAgyWhenSpent(c)
			}
		}
		cancel()
		if err != nil {
			log.Printf("agy: switching to an account with room: %v", err)
		}
		next := time.Until(full)
		if waiting {
			next = min(next, agyWaitEvery)
		}
		// agy's ACP servers' logs, looked at every agyWaitEvery between
		// full looks: a quota refusal logged since brings the next at once
		if agyAutoSwitching() {
			next = min(next, agyWaitEvery)
		}
		t.Reset(max(next, time.Second))
	}
}
