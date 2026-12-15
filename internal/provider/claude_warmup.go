package provider

// Starting a Claude account's next window as soon as the last one resets,
// as codex_warmup.go does a ChatGPT account's: a Claude window, the 5-hour
// one and the weekly one, starts at the account's first request after it
// resets. The request goes through Claude Code itself, as the gateway's
// Claude Subscription does, so it is Claude Code's own; the gateway, which
// runs Claude Code, says how.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

func claudeWarmPath() string { return filepath.Join(filepath.Dir(Path()), "claude-warmup.json") }

// claudeWarmUsage is each Claude account's windows, the cached reads the
// Usage page shares; an account whose sign-in lapsed is left out.
func claudeWarmUsage(ctx context.Context) map[string]SubscriptionQuota {
	u := LoginUsage(ctx, "claude")
	for _, l := range Logins("claude") {
		if l.Lapsed != "" {
			delete(u, l.User)
		}
	}
	return u
}

// warmClaudeLogin is a warm-up's send for the Claude accounts: send asks
// Claude Code, with configDir the config directory of a saved account
// (claude_dirs.go), "" for the one Claude Code is signed in to.
func warmClaudeLogin(send func(ctx context.Context, configDir string) error) func(context.Context, string) error {
	return func(ctx context.Context, user string) error {
		// the account's own proxy, which send's Claude Code runs with too
		ctx = ViaLogin(ctx, "claude", user)
		ctx, heard := withWarmHeard(ctx)
		ls := Logins("claude")
		i := slices.IndexFunc(ls, func(l Login) bool { return strings.EqualFold(l.User, user) })
		if i < 0 {
			return fmt.Errorf("no Claude account %q", user)
		}
		var err error
		if !ls[i].Active {
			err = inSavedClaudeDir(ls[i].User, func(dir string) error { return send(ctx, dir) })
		} else {
			err = send(ctx, "")
		}
		// "You've hit your weekly limit · resets Nov 24 at 5am": out till
		// then, for the switch too (claude_said_out.go)
		if err != nil {
			noteClaudeSaid(ls[i].User, err.Error(), time.Now())
		} else if ws := heard.told(); len(ws) > 0 {
			// what the run's rate_limit_event said the account has left:
			// a setup-token account's usage is never read, so this is all
			// the Usage page and routing know of it
			NoteClaudeLimits(ls[i].User, ws)
		}
		return err
	}
}

// warmHeard is what a warm-up's Claude Code run said of the account's
// allowance in its rate_limit_event (ClaudeWarmTold): the windows it told
// a share used of, and when each window it named renews. A reset told is
// the window started: Anthropic gives one only to a window that runs.
// Before, a warm-up read nothing of its run but the result, so whether a
// window started was known only from the next usage read, which a
// setup-token account never has (DD on Discord), and each warm-up of such
// an account was taken as one that left its window not started.
type warmHeard struct {
	mu     sync.Mutex
	limits []ClaudeLimit
	resets map[string]time.Time // by window name (claudeKinds)
}

type warmHeardKey struct{}

// withWarmHeard is ctx with somewhere for ClaudeWarmTold to put what a
// run said, the one ctx has already when it has one.
func withWarmHeard(ctx context.Context) (context.Context, *warmHeard) {
	if h, ok := ctx.Value(warmHeardKey{}).(*warmHeard); ok {
		return ctx, h
	}
	h := &warmHeard{}
	return context.WithValue(ctx, warmHeardKey{}, h), h
}

// ClaudeWarmTold tells the warm-up whose run ctx is what the run's
// rate_limit_event said: ls, the windows it told a share used of
// (gateway's claudeLimits), and resets, when each window it named renews,
// by Claude Code's kind (five_hour) in Unix seconds. Nothing outside a
// warm-up.
func ClaudeWarmTold(ctx context.Context, ls []ClaudeLimit, resets map[string]int64) {
	h, ok := ctx.Value(warmHeardKey{}).(*warmHeard)
	if !ok {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.limits = append(h.limits, ls...)
	for kind, at := range resets {
		i := slices.IndexFunc(claudeKinds, func(k struct {
			kind, name, model string
			span              time.Duration
		}) bool {
			return k.kind == kind
		})
		if i < 0 || at <= 0 {
			continue
		}
		if h.resets == nil {
			h.resets = map[string]time.Time{}
		}
		h.resets[claudeKinds[i].name] = time.Unix(at, 0)
	}
}

// told is the windows the run told a share used of.
func (h *warmHeard) told() []ClaudeLimit {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.limits)
}

// resetOf is when the run said window name renews, if it said and that
// is after now: the window runs.
func (h *warmHeard) resetOf(name string, now time.Time) (time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.resets[name]
	return t, ok && t.After(now)
}

// claudeWindowsExpected is the windows every Claude account has: Anthropic
// leaves them out (null) for an account never used.
var claudeWindowsExpected = []QuotaWindow{{Name: "5 hours", Span: 5 * time.Hour}, {Name: "7 days", Span: 7 * 24 * time.Hour}}

// claudeWarmedNow has what the Claude account user has left read again,
// not taken from the last few minutes' read: the window a warm-up started
// has its reset known, and routing ranks the account by it at once. The
// next read is due as for an account never read (claudeWindows), and what
// is kept keeps its own time until then: cleared, the card stamped the
// windows read before the warm-up as read just now, and no read was due
// (koohoko5924).
func claudeWarmedNow(user string) {
	key := strings.ToLower(user)
	c := &claudeUsage
	c.Lock()
	if e, ok := c.m[key]; ok {
		e.tried = time.Time{}
		c.m[key] = e
	}
	c.Unlock()
	StaleAllowance("claude", user)
}

// ClaudeWarmed is when magpie last started a window of each Claude account,
// by user as kept (lower-cased).
func ClaudeWarmed() map[string]time.Time { return codexWarmedIn(claudeWarmPath()) }

// KeepClaudeWindowsWarm starts the Claude accounts' windows as they reset,
// while settings say to, each with one request send makes.
func KeepClaudeWindowsWarm(ctx context.Context, send func(ctx context.Context, configDir string) error) {
	w := codexWarmer{path: claudeWarmPath(), now: time.Now, usage: claudeWarmUsage, send: warmClaudeLogin(send),
		expect: claudeWindowsExpected, warmed: claudeWarmedNow, held: claudeHeldFull, zone: warmZone(settings.ClockClaudeWarm),
		pause: warmSpacing}
	keepWarm(ctx, "claude", w, func() (string, []string) { s := settings.Load(); return s.ClaudeWarmup, s.ClaudeWarmAts })
}

// claudeHeldFull says whether the Claude account user, read as q, is held at 100% of
// a used-up window rather than spending extra usage: set so for every
// account (ClaudeExtraUsage), or its extra usage at the cap set on its
// Usage credits (Allowance.extraCapped).
func claudeHeldFull(user string, q SubscriptionQuota, now time.Time) bool {
	if !ClaudeExtraUsage() {
		return true
	}
	return allowanceOf(q.Windows, now).extraCapped("", AccountCapsOf("claude", user), now).Credits
}
