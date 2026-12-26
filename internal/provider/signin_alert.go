package provider

// Sign-in alerts (steven_4422 on Discord): a notification when an account
// in use has to be signed in again, and, for Claude, before its sign-in
// ends. Until now a sign-in its vendor refused or revoked showed only on
// the account's row (Sign-in required, Sign in again) and the row's
// Signed out pill, seen only by opening magpie. The test of an account that
// has to be signed in again is the one the Providers page uses
// (renderAccounts in app.js), so a notification names exactly the rows
// that say so. Each is said once, until the account is usable again; what
// was said is kept in a file, so a restart doesn't say it again.
//
// Claude Code keeps when a sign-in's refresh token ends
// (claudeAiOauth.refreshTokenExpiresAt, from the token reply's
// refresh_token_expires_in, else 30 days from the sign-in) and says "Your
// login expires in N days · run /login to renew" from three days before;
// past it, it takes the sign-in for none. A refresh doesn't move it unless
// Anthropic sends a new one. magpie tells the same, from the same field.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/plugin"
)

// SignInAlert is a sign-in to tell the user of. Kind is "lapsed" for an
// account that has to be signed in again, "ending" for one whose sign-in
// ends at EndsAt.
type SignInAlert struct {
	Provider string // the provider's id: the row a click opens
	Name     string
	User     string
	Kind     string
	EndsAt   *time.Time
	num      string // the plugin's own number for the account (workBuddyNumber), "" for none
}

// logged is the alert as magpie's log says it. A WorkBuddy account goes by
// the number its plugin's own log lines give it: the account's name there
// is often the user's phone number, and a user hands these lines to others
// when they report a sign-out (plugins#2156).
func (a SignInAlert) logged() string {
	who := " " + a.User
	if a.Provider == "workbuddy" || a.Provider == WorkBuddyAIID {
		who = ""
		if a.num != "" {
			who = " sign-in " + a.num
		}
	}
	return "sign-in alert: " + a.Kind + " " + a.Name + who
}

// workBuddyNumber is what the WorkBuddy plugin's log lines call the account
// of auth, one of its saved sign-ins: the first eight digits of a hash of
// its id and enterprise (invalidKey and whose, in the plugin's index.mjs).
// "" for one the plugin names by no number either: a key, WorkBuddy.app's
// sign-in, or one with no account id.
func workBuddyNumber(auth map[string]any) string {
	uid := str(auth["uid"])
	if src := str(auth["source"]); src == "desktop" || src == "key" || uid == "" || strings.HasPrefix(uid, "anonymous_") {
		return ""
	}
	sum := sha256.Sum256([]byte("sign-in\n" + uid + "\n" + strings.TrimSpace(str(auth["enterpriseId"]))))
	return hex.EncodeToString(sum[:4])
}

// workBuddyLoginNumber is workBuddyNumber of the account called user of the
// plugin's provider id, "" when it isn't listed.
func workBuddyLoginNumber(id, user string) string {
	pp, ok := PluginOf(id)
	if !ok {
		return ""
	}
	for _, l := range pluginLogins(pp) {
		if l.User == user {
			return workBuddyNumber(plugin.Auths(pp.ID)[l.acct.Key])
		}
	}
	return ""
}

// needsSignIn says an account of agent marked lapsed has to be signed in
// again, as the Providers page decides it (renderAccounts' unusable and
// signedOut): any mark on a Claude, Copilot or plugin account, and on
// another built-in one a mark that says so (signInGone, app.js's
// SIGN_IN_GONE). A plugin's usage read that says so marks the account
// too (pluginLoginQuota), so its mark covers the page's other case.
func needsSignIn(agent string, isPlugin bool, lapsed string) bool {
	if lapsed == "" {
		return false
	}
	return agent == "claude" || agent == "copilot" || isPlugin || signInGone.MatchString(lapsed)
}

// SignInNeeded says every account of p in use has to be signed in again,
// as the Providers page shows it (needsSignIn): a model of p is asked of
// none of them, each refused for its sign-in. False when one is usable,
// or none is in use or known.
func (p *Provider) SignInNeeded() bool {
	a := p.Account
	if a == nil {
		return false
	}
	agent, isPlugin := a.Agent, false
	if _, ok := PluginOf(p.ID); ok && p.IsPlugin() {
		agent, isPlugin = p.ID, true // its accounts go by the provider's id
	}
	used := false
	for _, l := range Logins(agent) {
		if !l.On && !l.Active {
			continue
		}
		if !needsSignIn(a.Agent, isPlugin, l.Lapsed) {
			return false
		}
		used = true
	}
	return used
}

// claudeEndsWithin is how long before a Claude sign-in ends it is told
// of, in a notification and on the account's row and card (DIYgod on X:
// two idle accounts on a remote magpie ended with nothing said). The end
// is fixed at sign-in: no refresh or keep-alive moves it (the Agent SDK's
// loginExpiresAt: "the end of the login's refresh chain as stored at
// sign-in, which renewing the access token does not move"), and it can
// come up to three days before the date kept, so Claude Code's own three
// days could tell of it after it came.
const claudeEndsWithin = 7 * 24 * time.Hour

// claudeEndsSkew is Claude Code's own warning's three days (vb in its
// Stn): a sign-in whose access token outlasts its refresh token's end by
// more is one whose end is not that one.
const claudeEndsSkew = 3 * 24 * time.Hour

// claudeSignInEnds is when the Claude sign-in auth ends, as Claude Code
// reads it: its refresh token's end, unless its access token outlasts that
// by more than the warning (a sign-in whose end is not the refresh
// token's). ok is false when it says none.
func claudeSignInEnds(auth []byte) (at time.Time, ok bool) {
	c, parsed := parseClaudeCredentials(auth)
	if !parsed || c.OAuth.RefreshToken == "" || c.OAuth.RefreshExpiresAt <= 0 {
		return time.Time{}, false
	}
	if c.OAuth.ExpiresAt > c.OAuth.RefreshExpiresAt+claudeEndsSkew.Milliseconds() {
		return time.Time{}, false
	}
	return time.UnixMilli(c.OAuth.RefreshExpiresAt), true
}

// claudeEndShown is when the Claude sign-in auth ends, as its account's
// row and card say it: within claudeEndsWithin of now, or past; nil
// further off, and for a sign-in that says no end, which Claude Code
// takes for none known and says nothing of either.
func claudeEndShown(auth []byte, now time.Time) *time.Time {
	at, ok := claudeSignInEnds(auth)
	if !ok || at.Sub(now) > claudeEndsWithin {
		return nil
	}
	at = at.UTC()
	return &at
}

// claudeEndsShown is claudeEndShown of each saved Claude account still
// signed in, by its user in lower case.
func claudeEndsShown(now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for _, l := range sharedLogins() {
		if l.Agent != "claude" || claudeSignedOut(l) != "" {
			continue
		}
		if at := claudeEndShown(l.Auth, now); at != nil {
			out[strings.ToLower(l.User)] = *at
		}
	}
	return out
}

// withSignInEnds is qs with SignInEnds set on the card of each Claude
// account of this computer's whose sign-in ends soon or has ended
// (claudeEndShown). A Remote magpie's cards keep what it told: the
// account's end goes to the magpie reading its cards with them.
func withSignInEnds(qs []SubscriptionQuota, now time.Time) []SubscriptionQuota {
	var ends map[string]time.Time
	cloned := false
	for i := range qs {
		q := qs[i]
		if q.From != "" || q.Provider != "claude" || q.User == "" {
			continue
		}
		if ends == nil {
			ends = claudeEndsShown(now)
		}
		at, ok := ends[strings.ToLower(q.User)]
		if !ok && q.SignInEnds == nil {
			continue
		}
		if !cloned {
			// a cache's array is never written into
			qs, cloned = slices.Clone(qs), true
		}
		qs[i].SignInEnds = nil
		if ok {
			qs[i].SignInEnds = &at
		}
	}
	return qs
}

// SignInEndDays is the days left until a card's SignInEnds, counted up
// as the app's card counts them (signInEndText): 1 for anything under a
// day, 0 once it has passed.
func SignInEndDays(at, now time.Time) int {
	left := at.Sub(now)
	if left <= 0 {
		return 0
	}
	return int((left + 24*time.Hour - 1) / (24 * time.Hour))
}

// signInState is one account as the alerts see it.
type signInState struct {
	Provider, Name, User string
	Gone                 bool
	EndsAt               *time.Time
	num                  string // SignInAlert.num
}

// signInStates is every account in use of every subscription switched on:
// whether it has to be signed in again, and when a Claude one's sign-in
// ends.
func signInStates() []signInState {
	// one look, held: each account's PluginOf and Logins built the
	// plugins' list and every login again, 2.5 MB a look with real
	// accounts, twice every two minutes (the app's alert and the
	// gateway's hooks each look)
	defer Hold()()
	ends := map[string]time.Time{}
	var out []signInState
	for _, p := range Accounts() {
		a := p.Account
		if a == nil || p.Off {
			continue
		}
		agent, isPlugin := a.Agent, false
		if _, ok := PluginOf(p.ID); ok && p.IsPlugin() {
			agent, isPlugin = p.ID, true // its accounts go by the provider's id
		}
		ls := Logins(agent)
		if agent == "claude" && len(ls) > 0 {
			for _, l := range sharedLogins() {
				if l.Agent == "claude" {
					if at, ok := claudeSignInEnds(l.Auth); ok {
						ends[strings.ToLower(l.User)] = at
					}
				}
			}
		}
		for _, l := range ls {
			if !l.On && !l.Active {
				continue // not in use: nothing is lost while it is signed out
			}
			s := signInState{Provider: p.ID, Name: p.Name, User: l.User, Gone: needsSignIn(a.Agent, isPlugin, l.Lapsed)}
			if at, ok := ends[strings.ToLower(l.User)]; ok && agent == "claude" && !s.Gone {
				s.EndsAt = &at
			}
			if s.Gone && (agent == "workbuddy" || agent == WorkBuddyAIID) {
				s.num = workBuddyLoginNumber(p.ID, l.User)
			}
			out = append(out, s)
		}
	}
	return out
}

// signInSettles is how long an account told of as signed out reads
// usable before it is taken to work again, and a sign-out after that is a
// new one to tell of. One usable reading is not enough: an account's
// sign-out reads differently as it is the one Codex uses or not (only a
// revoked sign-in counts for the one in use), and a refresh or a served
// request can clear its mark a while, so one sign-out read gone, usable
// and gone again a few minutes apart was told of each time (shannnnnks
// on X: "同一个 Codex 账号登出的消息会连续发送 2 次").
const signInSettles = 30 * time.Minute

// dueSignIns is what the accounts ss call for, the marks in marks brought
// up to date: an account that has to be signed in again, once until it
// has read usable for signInSettles; a sign-in ending within
// claudeEndsWithin, once for that end. An account listed twice in one
// look (its sign-in read twice) is one account, gone if either reading
// says so. An account not listed now (its plugin not started yet) keeps
// its marks a while, so it isn't told of again when it is.
func dueSignIns(ss []signInState, marks map[string]alertMark, now time.Time) []SignInAlert {
	// one account, one state: gone if a reading says so, and the end
	// told is the soonest read
	var accts []signInState
	at := map[string]int{}
	for _, s := range ss {
		k := signInMarkKey(s)
		i, ok := at[k]
		if !ok {
			at[k] = len(accts)
			accts = append(accts, s)
			continue
		}
		a := &accts[i]
		if s.Gone && !a.Gone {
			a.Gone, a.Name, a.User = true, s.Name, s.User
		}
		if s.EndsAt != nil && (a.EndsAt == nil || s.EndsAt.Before(*a.EndsAt)) {
			a.EndsAt = s.EndsAt
		}
	}
	var out []SignInAlert
	seen := map[string]bool{}
	for _, s := range accts {
		pre := signInMarkKey(s)
		gone, ends := pre+"gone", pre+"ends"
		seen[gone], seen[ends] = true, true
		m, told := marks[gone]
		switch {
		case s.Gone && !told:
			marks[gone] = alertMark{At: now}
			out = append(out, SignInAlert{Provider: s.Provider, Name: s.Name, User: s.User, Kind: "lapsed", num: s.num})
		case s.Gone && m.Usable != nil:
			m.Usable = nil // gone again before it settled: the same sign-out
			marks[gone] = m
		case !s.Gone && told && m.Usable == nil:
			m.Usable = &now
			marks[gone] = m
		case !s.Gone && told && now.Sub(*m.Usable) >= signInSettles:
			delete(marks, gone)
		}
		if s.EndsAt == nil || !s.EndsAt.After(now) || s.EndsAt.Sub(now) > claudeEndsWithin {
			if s.EndsAt == nil || s.EndsAt.Sub(now) > claudeEndsWithin {
				delete(marks, ends) // signed in anew, or not ending yet
			}
			continue
		}
		if m, ok := marks[ends]; ok && sameRun(m.Until, s.EndsAt) {
			continue
		}
		end := *s.EndsAt
		marks[ends] = alertMark{At: now, Until: &end}
		out = append(out, SignInAlert{Provider: s.Provider, Name: s.Name, User: s.User, Kind: "ending", EndsAt: &end})
	}
	for k, m := range marks {
		if !seen[k] && now.Sub(m.At) > alertKeep {
			delete(marks, k)
		}
	}
	return out
}

// signInMarkKey is the start of an account's marks: its provider and its
// label. Two Team seats of one email go by two labels (codexName), so
// each is told of by itself.
func signInMarkKey(s signInState) string {
	return s.Provider + "|" + strings.ToLower(s.User) + "|"
}

func signInAlertPath() string { return filepath.Join(filepath.Dir(Path()), "signin-alerts.json") }

// signInAlertMu keeps the file to one writer in this magpie.
var signInAlertMu sync.Mutex

// checkSignIns says what the accounts ss call for, keeping the marks in
// path. The read, the change and the write are one at a time across
// magpies too (path's .lock): two that read the marks before either wrote
// would each tell of one sign-out, as a magpie handing the gateway to
// another (an update) could.
func checkSignIns(path string, ss []signInState, now time.Time) []SignInAlert {
	signInAlertMu.Lock()
	defer signInAlertMu.Unlock()
	unlock, _ := filelock.Lock(path+".lock", filelock.Wait)
	defer unlock()
	marks := map[string]alertMark{}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &marks) != nil {
			// unknown, not empty: a mark lost would say every lapse again
			return nil
		}
	} else if !os.IsNotExist(err) {
		return nil
	}
	before, _ := json.Marshal(marks)
	out := dueSignIns(ss, marks, now)
	if after, _ := json.Marshal(marks); string(after) != string(before) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		writePrivate(path, append(after, '\n'))
	}
	return out
}

// signInAlertEvery is how often the accounts are looked at: a mark is set
// as a request is refused, so this reads magpie's own files, asking no
// vendor.
const signInAlertEvery = 2 * time.Minute

// WatchSignIns hands send each sign-in alert due, a minute after it starts
// and every signInAlertEvery after, until ctx ends.
func WatchSignIns(ctx context.Context, send func(SignInAlert)) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, a := range checkSignIns(signInAlertPath(), signInStates(), time.Now()) {
			log.Print(a.logged())
			send(a)
		}
		t.Reset(signInAlertEvery)
	}
}

// SignInHooksPath keeps what the gateway's request hooks were told, apart
// from the app's notifications' marks (signInAlertPath): the magpie
// serving the gateway tells its hooks, and the app the user, each once.
func SignInHooksPath() string { return filepath.Join(filepath.Dir(Path()), "signin-hooks.json") }

// SignInAlertsAt is one look at the accounts: the sign-in alerts due, as
// WatchSignIns tells them, with what was told kept in path.
func SignInAlertsAt(path string) []SignInAlert {
	return checkSignIns(path, signInStates(), time.Now())
}
