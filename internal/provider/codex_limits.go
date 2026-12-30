package provider

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The ChatGPT backend tells what a Codex account has used as it answers:
// its x-codex-primary-* and x-codex-secondary-* headers, and a
// codex.rate_limits event ahead of the reply, which Codex itself reads for
// its /status. Read only from /wham/usage, once a minute, an account near
// its usage cap was sent turn after turn on a reading that said 96% while
// the account went to 100% (#1295): what each reply says is kept at once,
// so the cap holds the account from the next turn on.

// CodexLimit is one of an account's windows as a reply tells it: the
// share used (0–100), how long the window runs, and when it renews (zero
// when not said).
type CodexLimit struct {
	Used   float64
	Span   time.Duration
	Resets time.Time
}

// NoteCodexLimits keeps what a reply said of agent's account user (agent
// as its usage is read, Account.UsageAgent) in place of the windows of the
// same span last read, for routing (Allowances) and the Usage page alike.
// An account not read well yet is known from what the reply told, when it
// told the week, until a reading tells the whole of it: a reply names
// only the windows it counts.
func NoteCodexLimits(agent, user string, heard []CodexLimit) {
	if len(heard) == 0 || user == "" {
		return
	}
	// a window full: Codex's own account may be out, which the Codex app
	// is told only as it opens (CodexMayBeUsedUp)
	if agent == "codex" && slices.ContainsFunc(heard, func(h CodexLimit) bool { return h.Used >= 100 }) {
		CodexMayBeUsedUp(user)
	}
	now := time.Now()
	key, card := agent+"/"+strings.ToLower(user), agent
	c := &loginUsageCache
	c.Lock()
	if e, ok := c.m[key]; ok {
		if e.q.Provider != "" {
			card = e.q.Provider
		}
		e.q.Windows = heardWindows(e.q.Windows, heard, now)
		if e.read.Error == "" {
			e.read.Windows = heardWindows(e.read.Windows, heard, now)
		}
		c.m[key] = e
	}
	c.Unlock()
	u := &usedCache
	u.Lock()
	defer u.Unlock()
	m := u.m[agent]
	keep := func(name string, a Allowance) {
		// new ones: what was handed out is read without the lock
		kept := make(map[string]Allowance, len(m)+1)
		for k, v := range m {
			kept[k] = v
		}
		kept[name] = a
		u.m[agent] = kept
	}
	for name, a := range m {
		if !strings.EqualFold(name, user) {
			continue
		}
		a = heardAllowance(a, heard, paceWho(card, user), now)
		if h, ok := u.heard[key]; ok {
			u.heard[key] = heardOnly{h.user, a}
		}
		keep(name, a)
		return
	}
	// not read: its reading failed, was held, or named no window. What
	// the reply told is the account's, until a reading tells it — when
	// it tells a budget (the week): kept as not known, the account went
	// behind every one known for good under Use before expiry and
	// Smart, while the week magpie's own turns started ran out unspent
	// (peterpark8527 on Discord)
	a := toldAllowance(heard)
	if a == nil {
		return
	}
	if u.heard == nil {
		u.heard = map[string]heardOnly{}
	}
	u.heard[key] = heardOnly{user, a}
	if m != nil {
		keep(user, a)
	}
}

// heardOnly is an account's allowance as only its replies told it.
type heardOnly struct {
	user string
	a    Allowance
}

// toldAllowance is the allowance heard tells, nil when it tells no
// budget window (a day or longer): the five hours alone don't say what
// the week has left.
func toldAllowance(heard []CodexLimit) Allowance {
	if !slices.ContainsFunc(heard, func(h CodexLimit) bool { return h.Span >= budgetSpan }) {
		return nil
	}
	a := make(Allowance, 0, len(heard))
	for _, h := range heard {
		a = append(a, Limit{Used: h.Used, Span: h.Span, Resets: h.Resets})
	}
	return a
}

// turnBegunFor is how long after a window started again a reply may still
// tell the one before it: longer than the gateway keeps a socket.
const turnBegunFor = time.Hour

// before says whether h, heard at now, is the window that ran before the
// one known, which is used so much and resets then: started within
// turnBegunFor, it resets later than h by more than resetDrift, and less of it
// is used. A turn begun before the reset tells it so, and put in the new
// window's place it brought last week's share back (zyh6036 on X). A plan
// changed also ends a window sooner; that one is known by its next
// reading, or by what replies tell once turnBegunFor is past.
func (h CodexLimit) before(used float64, resets, now time.Time) bool {
	return !h.Resets.IsZero() && resets.Sub(h.Resets) > resetDrift && h.Used > used &&
		resets.After(now) && now.Sub(resets.Add(-h.Span)) < turnBegunFor
}

// heardWindows is ws, copied, with each window that counts every model
// and runs as long as one heard taking what was
// heard at now, but for the window before it (before).
func heardWindows(ws []QuotaWindow, heard []CodexLimit, now time.Time) []QuotaWindow {
	out := make([]QuotaWindow, len(ws))
	copy(out, ws)
	for i, w := range out {
		if w.Aside || w.Model != "" || w.Span == 0 {
			continue
		}
		for _, h := range heard {
			if h.Span != w.Span || w.ResetsAt != nil && h.before(w.Used, *w.ResetsAt, now) {
				continue
			}
			w.Used = h.Used
			if !h.Resets.IsZero() {
				t := h.Resets
				w.ResetsAt, w.ResetSecs = &t, 0
				soundTimes(&w.ResetsAt)
			}
			out[i] = w
		}
	}
	return out
}

// heardAllowance is heardWindows for an allowance as routing keeps it,
// who's (paceWho), told at now: each window that changed is judged again
// by its pace.
func heardAllowance(a Allowance, heard []CodexLimit, who string, now time.Time) Allowance {
	out := make(Allowance, len(a))
	copy(out, a)
	for i, l := range out {
		if l.Model != "" || l.matches != nil || l.Span == 0 {
			continue
		}
		for _, h := range heard {
			if h.Span != l.Span || h.before(l.Used, l.Resets, now) {
				continue
			}
			l.Used = h.Used
			if !h.Resets.IsZero() {
				l.Resets = h.Resets
			}
			out[i] = l.aheadHeard(who, now)
		}
	}
	return out
}

// CodexGoesOnCredits is whether a ChatGPT account goes on past its
// allowance on credits, told as Codex reads them (/wham/usage's credits,
// the x-codex-credits-* headers, a codex.rate_limits event's credits):
// unlimited, or holding them (has_credits) — a balance said and spent (0
// or less) is none left, whatever has_credits says. A balance not said,
// or not a number, is held.
func CodexGoesOnCredits(has, unlimited bool, balance string) bool {
	if unlimited {
		return true
	}
	if !has {
		return false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(balance), 64)
	return err != nil || n > 0
}

// NoteCodexCredits keeps what a reply said of the credits of agent's
// account user (agent as its usage is read): whether it goes on past its
// allowance on them (CodexGoesOnCredits). ChatGPT says it on every reply,
// the 429 that turns a turn away as out of its allowance too, and Codex
// reads it there (codex-api's parse_credits_snapshot) — /wham/usage alone,
// read once a minute or failing, left an account that had bought credits
// benched as used up until its window renewed, days on, where Codex by
// itself went on on them (@123xtv03k on X). Turned on, those OnCredits
// asked are told, once the account is let spend them (CodexCredits).
func NoteCodexCredits(agent, user string, on bool) {
	if user == "" {
		return
	}
	key := agent + "/" + strings.ToLower(user)
	was := false
	c := &loginUsageCache
	c.Lock()
	if e, ok := c.m[key]; ok {
		for _, w := range e.q.Windows {
			was = was || w.Credits
		}
		e.q.Windows = creditsWindows(e.q.Windows, on)
		if e.read.Error == "" {
			e.read.Windows = creditsWindows(e.read.Windows, on)
		}
		if on && agent == "codex" {
			// the Codex app holds no account with credits (codexHeld)
			e.q.Held, e.read.Held = false, false
		}
		c.m[key] = e
	}
	c.Unlock()
	u := &usedCache
	u.Lock()
	m := u.m[agent]
	for name, a := range m {
		if !strings.EqualFold(name, user) {
			continue
		}
		was = was || a.OnCredits()
		a = creditsAllowance(a, on)
		kept := make(map[string]Allowance, len(m))
		for k, v := range m {
			kept[k] = v
		}
		kept[name] = a
		u.m[agent] = kept
		break
	}
	if h, ok := u.heard[key]; ok {
		u.heard[key] = heardOnly{h.user, creditsAllowance(h.a, on)}
	}
	u.Unlock()
	if on && !was && (agent != "codex" || CodexCredits(user)) {
		tellCredits(agent, user)
	}
}

// creditsWindows is ws, copied, each window that counts every model told
// whether the account goes on past it on credits.
func creditsWindows(ws []QuotaWindow, on bool) []QuotaWindow {
	out := make([]QuotaWindow, len(ws))
	copy(out, ws)
	for i := range out {
		if !out[i].Aside && out[i].Model == "" {
			out[i].Credits = on
		}
	}
	return out
}

// creditsAllowance is creditsWindows for an allowance as routing keeps it.
func creditsAllowance(a Allowance, on bool) Allowance {
	out := make(Allowance, len(a))
	copy(out, a)
	for i := range out {
		if out[i].Model == "" && out[i].matches == nil {
			out[i].Credits = on
		}
	}
	return out
}

// OnCredits asks f to be told of a ChatGPT account found to go on past its
// allowance on credits it was not known to hold (NoteCodexCredits, or a
// reading of its usage), and let spend them: what held it as out of its
// allowance holds it no more.
func OnCredits(f func(agent, user string)) {
	creditsHooks.Lock()
	creditsHooks.fs = append(creditsHooks.fs, f)
	creditsHooks.Unlock()
}

var creditsHooks struct {
	sync.Mutex
	fs []func(agent, user string)
}

// tellCredits tells those OnCredits asked.
func tellCredits(agent, user string) {
	creditsHooks.Lock()
	fs := creditsHooks.fs
	creditsHooks.Unlock()
	for _, f := range fs {
		f(agent, user)
	}
}
