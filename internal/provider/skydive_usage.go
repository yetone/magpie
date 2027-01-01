package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// A ChatGPT account's Skydive allowance (#11412, LiaoGuoYin; #10973,
// RanceLee233): what its desktop sessions have used, which ChatGPT counts
// apart from Codex's windows. It is only ever shown. It has a type and a
// cache of its own, and no field of SubscriptionQuota or Quota holds it, so
// nothing that decides by an allowance (routing, caps, the switch to an
// account with room, holds, alerts, resets) nor what is kept on disk or
// told to another magpie can take one of its windows for Codex's.

// SkydiveUsage is what is known of one account's Skydive allowance.
type SkydiveUsage struct {
	User    string          `json:"user"`
	Windows []SkydiveWindow `json:"windows"`
	// ReadAt is when Windows was read
	ReadAt *time.Time `json:"readAt,omitempty"`
	// Unknown: not read yet, or the last read told no window
	Unknown bool `json:"unknown,omitempty"`
}

// SkydiveWindow is one window of it, named as Codex's are.
type SkydiveWindow struct {
	Name string `json:"name"`
	// Used is the percent used, null when ChatGPT didn't say, or said it
	// of a window that has started again since
	Used     *float64   `json:"used"`
	ResetsAt *time.Time `json:"resetsAt,omitempty"`
	Trial    bool       `json:"trial,omitempty"`
}

// skydiveKept is what is kept of an account while magpie runs.
type skydiveKept struct {
	codex       []QuotaWindow // its Codex windows as last read
	codexReads  int           // how often those were read
	codexAt     time.Time     // when they last were
	codexByUser bool          // that read was one the user asked for

	triedReads int       // codexReads at the last read of this one
	triedAt    time.Time // when that read was begun
	notBefore  time.Time // what ChatGPT asked to wait (Retry-After)
	windows    []SkydiveWindow
	readAt     time.Time     // of windows; zero when that read told nothing
	reading    chan struct{} // closed once the read out now is back
}

var skydiveLeft struct {
	sync.Mutex
	m map[string]*skydiveKept // by the account's name, lower-cased
}

func skydiveOf(user string) *skydiveKept {
	c := &skydiveLeft
	if c.m == nil {
		c.m = map[string]*skydiveKept{}
	}
	key := strings.ToLower(user)
	if c.m[key] == nil {
		c.m[key] = &skydiveKept{}
	}
	return c.m[key]
}

// noteCodexRead notes that ChatGPT just told the account user's Codex
// windows: its Skydive allowance is read after such a read and at no other
// time. It sends nothing.
func noteCodexRead(ctx context.Context, user string, windows []QuotaWindow) {
	c := &skydiveLeft
	c.Lock()
	defer c.Unlock()
	k := skydiveOf(user)
	k.codex, k.codexAt, k.codexByUser = slices.Clone(windows), loginNow(), wasAsked(ctx) && !readUnasked(ctx)
	k.codexReads++
}

// skydiveShown is whether magpie shows a Skydive allowance at all: the
// user turned Skydive on, and magpie doesn't leave ChatGPT's accounts
// alone.
func skydiveShown() bool {
	return settings.Ref().Skydive && !settings.AccountDiscoveryOff() && !leftAlone("codex")
}

// due is whether the allowance may be read now: Codex's was since the last
// try, so it is never asked more often than that one, and the last try is
// as old as a Codex reading gets before a timer reads it again, unless the
// user asked for the Codex read. With reads held back (heldRead) only a
// Codex read the user asked for, made just now, lets this one out.
func (k *skydiveKept) due(ctx context.Context, now time.Time) bool {
	if k.reading != nil || k.codexReads == k.triedReads || now.Before(k.notBefore) {
		return false
	}
	if heldRead(ctx) {
		return k.codexByUser && now.Sub(k.codexAt) < time.Minute
	}
	return k.codexByUser || k.triedAt.IsZero() || now.Sub(k.triedAt) >= usageFreshFor()
}

// SkydiveLeft is the Skydive allowance of the ChatGPT accounts users, those
// signed in on this computer, read first for each that is due (due). With
// ctx up before all are read, reading is true and what is known is told.
// With Skydive off it is nil and nothing is asked.
func SkydiveLeft(ctx context.Context, users []string) (out []SkydiveUsage, reading bool) {
	if len(users) == 0 || !skydiveShown() {
		return nil, false
	}
	var logins []Login
	for _, l := range Logins("codex") {
		if slices.ContainsFunc(users, func(u string) bool { return strings.EqualFold(u, l.User) }) {
			logins = append(logins, l)
		}
	}
	// the one in use first, as Codex's are read
	slices.SortStableFunc(logins, func(a, b Login) int {
		switch {
		case a.Active == b.Active:
			return 0
		case a.Active:
			return -1
		}
		return 1
	})

	c := &skydiveLeft
	c.Lock()
	var due []Login
	var keys []string
	now := loginNow()
	for _, l := range logins {
		if k := skydiveOf(l.User); k.due(ctx, now) {
			k.reading, k.triedReads, k.triedAt = make(chan struct{}), k.codexReads, now
			due, keys = append(due, l), append(keys, "skydive/"+strings.ToLower(l.User))
		}
	}
	var wait []chan struct{}
	for _, l := range logins {
		if k := skydiveOf(l.User); k.reading != nil {
			wait = append(wait, k.reading)
		}
	}
	c.Unlock()
	var turns []time.Time
	if !together(ctx) {
		turns = takeTurns(usageHost(Login{Agent: "codex"}), keys, 0, time.Now())
	}
	for i, l := range due {
		at := time.Time{}
		if turns != nil {
			at = turns[i]
		}
		goRead(func() { keepSkydive(ctx, l, at) })
	}
	for _, ch := range wait {
		select {
		case <-ch:
		case <-ctx.Done():
			reading = true
		}
	}

	out = make([]SkydiveUsage, 0, len(logins))
	now = loginNow()
	c.Lock()
	defer c.Unlock()
	for _, l := range logins {
		out = append(out, skydiveOf(l.User).usage(l.User, now))
	}
	return out, reading
}

// usage is what is kept as it stands now: a window whose reset has passed
// has started again, and nothing has read it since.
func (k *skydiveKept) usage(user string, now time.Time) SkydiveUsage {
	u := SkydiveUsage{User: user, Windows: []SkydiveWindow{}, Unknown: len(k.windows) == 0}
	for _, w := range k.windows {
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			w.Used, w.ResetsAt = nil, nil
		}
		u.Windows = append(u.Windows, w)
	}
	if !k.readAt.IsZero() {
		at := k.readAt
		u.ReadAt = &at
	}
	return u
}

// keepSkydive reads l's Skydive allowance at its turn and keeps what it
// told. A read that failed keeps nothing: unknown, whatever was known
// before. The failure is said nowhere else: it is no word on the account's
// Codex allowance, nor on its sign-in, which Codex's own read judges.
func keepSkydive(ctx context.Context, l Login, at time.Time) {
	// for all who wait for it, and due() has let it out
	ctx = netproxy.Hold(Asked(context.WithoutCancel(ctx)), nil)
	new(usagePass).wait(ctx, at)
	ctx, release, _ := takeUsageSlot(ctx, l)
	ctx, cancel := context.WithTimeout(ctx, subscriptionTimeout)
	defer cancel()
	context.AfterFunc(ctx, release)
	a, err := readSkydive(ctx, l)

	c := &skydiveLeft
	c.Lock()
	defer c.Unlock()
	k, now := skydiveOf(l.User), loginNow()
	k.windows, k.readAt = nil, time.Time{}
	if err == nil {
		if ws := a.windows(now); !codexsOwn(ws, k.codex) {
			k.windows, k.readAt = ws, now
		}
	}
	var refused *accountStatusError
	if errors.As(err, &refused) {
		k.notBefore = now.Add(refused.retryAfter)
	}
	close(k.reading)
	k.reading = nil
}

// skydiveAnswer is what is read of /wham/usage?source=skydive.
type skydiveAnswer struct {
	UserID    string `json:"user_id"`
	AccountID string `json:"account_id"`
	RateLimit struct {
		Primary   json.RawMessage `json:"primary_window"`
		Secondary json.RawMessage `json:"secondary_window"`
	} `json:"rate_limit"`
}

var errSkydiveUnread = errors.New("the Skydive allowance wasn't read")

// readSkydive asks ChatGPT for l's Skydive allowance as its Codex one is
// asked, with the account's own token, headers and proxy.
func readSkydive(ctx context.Context, l Login) (a skydiveAnswer, err error) {
	ctx = ViaLogin(ctx, "codex", l.User)
	var tok, accountID string
	if l.Active {
		tok, accountID, err = codexToken(ctx, codexHome())
		if live, ok := liveLogin("codex"); err == nil && (!ok || !strings.EqualFold(live.User, l.User)) {
			err = errSkydiveUnread // Codex was signed in to another meanwhile
		}
	} else {
		tok, accountID, err = savedLoginToken(ctx, l.Agent, l.User)
	}
	if err != nil {
		return a, err
	}
	if !skydiveShown() {
		return a, errSkydiveUnread // turned off while it waited
	}
	h := codexAccountHeaders(accountID)
	h["OAI-App-Brand"] = "chatgpt"
	h["x-openai-codex-pricing-chooser"] = "1"
	if err = accountJSON(ctx, strings.TrimSuffix(CodexBase, "/codex")+"/wham/usage?source=skydive", tok, h, &a); err != nil {
		return a, err
	}
	if !a.isOf(tok, accountID) {
		return a, errSkydiveUnread
	}
	return a, nil
}

// isOf is whether the answer is the account's that was asked for. It may
// name the account by its user (account_id the same as user_id), who has
// to be the one the token is of then.
func (a skydiveAnswer) isOf(tok, accountID string) bool {
	switch a.AccountID {
	case "", accountID:
		return true
	case a.UserID:
		const auth = "https://api.openai.com/auth"
		m := jwtClaims(tok)
		return a.UserID == cmp.Or(claimString(m, auth, "chatgpt_user_id"), claimString(m, auth, "user_id"))
	}
	return false
}

func (a skydiveAnswer) windows(now time.Time) (ws []SkydiveWindow) {
	for _, raw := range []json.RawMessage{a.RateLimit.Primary, a.RateLimit.Secondary} {
		if len(raw) > 0 && string(raw) != "null" {
			ws = append(ws, skydiveWindow(raw, now))
		}
	}
	return ws
}

// skydiveWindow is one window as ChatGPT tells it. A share it doesn't
// tell, or one outside 0 to 100, or of a window that is over, is unknown.
func skydiveWindow(raw json.RawMessage, now time.Time) SkydiveWindow {
	var w map[string]any
	json.Unmarshal(raw, &w) // of another shape: nothing in it, so unknown
	num := func(name string) (float64, bool) {
		v, ok := w[name].(float64)
		return v, ok
	}
	secs, _ := num("limit_window_seconds")
	out := SkydiveWindow{Name: quotaDurationName(int64(secs))}
	out.Trial, _ = w["is_trial"].(bool)
	if used, ok := num("used_percent"); ok && used >= 0 && used <= 100 {
		out.Used = &used
	}
	var at time.Time
	if v, _ := num("reset_at"); v > 0 && v < 1e11 {
		at = time.Unix(int64(v), 0)
	} else if v, _ := num("reset_after_seconds"); v > 0 && v < 1e9 {
		at = now.Add(time.Duration(v) * time.Second)
	}
	switch {
	case at.IsZero():
	case !at.After(now):
		out.Used = nil
	case at.Before(now.AddDate(1, 0, 0)): // further off is no time of a reset
		out.ResetsAt = &at
	}
	return out
}

// codexsOwn is whether ws are the account's Codex windows over again: the
// same lengths, resets and shares, something used in each. A backend that
// doesn't know the source asked for answers with those, which say nothing
// of Skydive.
func codexsOwn(ws []SkydiveWindow, codex []QuotaWindow) bool {
	for _, w := range ws {
		if !slices.ContainsFunc(codex, func(q QuotaWindow) bool {
			return w.Used != nil && *w.Used > 0 && *w.Used == q.Used && w.Name == q.Name &&
				w.ResetsAt != nil && q.ResetsAt != nil && w.ResetsAt.Sub(*q.ResetsAt).Abs() <= 2*time.Second
		}) {
			return false
		}
	}
	return len(ws) > 0
}
