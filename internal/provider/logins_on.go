package provider

// Several subscriptions in use at once. The agent is signed in to one
// account; any other saved account that's on stands behind it, and the
// gateway sends a request there when the first is out of quota or rate
// limited. Such an account is never put into the agent's own store: its
// tokens stay in logins.json, refreshed there, so each refresh token still
// has exactly one holder.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/filelock"
)

// savedTokenMu keeps two requests from refreshing one saved account at
// once: the second would spend a refresh token the first just rotated. It
// holds across magpies too (#1674): the gateway's refresh and one by a
// magpie run from a terminal would each spend the same refresh token.
var savedTokenMu = filelock.Mutex{Path: func() string { return loginsPath() + ".renew.lock" }}

// SetLoginOn puts a saved account in use beside the agent's own, or takes
// it out. The account the agent is signed in to is always in use. Either
// way a time it was off until is gone: on is on, off is off until turned
// on again (SetLoginOffFor).
func SetLoginOn(agent, user string, on bool) error {
	if err := setLoginOn(agent, user, on); err != nil {
		return err
	}
	return setOffUntil(agent, user, "")
}

func setLoginOn(agent, user string, on bool) error {
	if discoveryOff() {
		return errAccountDiscoveryOff
	}
	if pp, ok := pluginOfAgent(agent); ok {
		return setPluginLoginOn(pp, user, on)
	}
	switch agent {
	case "copilot":
		return setCopilotLoginOn(user, on)
	case ChatGPTAPIID:
		return setSIWCLoginOn(user, on)
	case "gemini", "antigravity":
		return setGoogleLoginOn(agent, user, on)
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	live, ok := liveLogin(agent)
	if !ok && agent == "claude" {
		// Claude Code signed out, the account served in its place is as its own
		if u := claudeStandIn(ls); u != "" {
			live, ok = savedLogin{Agent: agent, User: u}, true
		}
	} else if !ok && agent == "codex" {
		// Codex signed out, so is the account served in its place
		// (codexStandIn)
		if l, found := codexStandIn(ls); found {
			live, ok = l, true
		}
	}
	if ok && strings.EqualFold(live.User, user) {
		// the account the agent is signed in to stays so: off, it is
		// paused, passed over while another is on (#263) — the user's
		// own ChatGPT sign-in kept for Codex's remote control, a shared
		// Pro account doing the work
		if !on && !slices.ContainsFunc(ls, func(l savedLogin) bool { return l.Agent == agent && l.On && !strings.EqualFold(l.User, user) }) {
			return fmt.Errorf("%s is the only %s account in use; turn another on first to pause it", user, agent)
		}
		if claudeApart(agent) {
			// no account is Claude Code's own: off is off, and the next on
			// in the order is first (claudeStandIn)
			for i := range ls {
				if ls[i].Agent == agent && strings.EqualFold(ls[i].User, user) {
					ls[i].On, ls[i].Paused = on, false
					return writeLogins(ls)
				}
			}
		}
		for i := range ls {
			if ls[i].Agent == agent && strings.EqualFold(ls[i].User, user) {
				ls[i].Paused = !on
				return writeLogins(ls)
			}
		}
		if on {
			return nil
		}
		live.Paused, live.Seen = true, time.Now().UTC().Truncate(time.Second)
		return writeLogins(append(ls, live))
	}
	for i := range ls {
		if ls[i].Agent == agent && strings.EqualFold(ls[i].User, user) {
			ls[i].On = on
			return writeLogins(ls)
		}
	}
	return fmt.Errorf("no saved %s account %q", agent, user)
}

// pausedOwn says the account user, the one the agent is signed in to, is
// paused and another of the agent's accounts is on to take its place; the
// last other one off, it is used again.
func pausedOwn(ls []savedLogin, agent, user string) bool {
	paused, others := false, false
	for _, l := range ls {
		if l.Agent != agent {
			continue
		}
		if strings.EqualFold(l.User, user) {
			paused = l.Paused
		} else {
			others = others || l.On
		}
	}
	return paused && others
}

// OwnPaused says the provider is the account a Claude Code or Codex agent
// is signed in to, paused while another of its accounts is on (#263): the
// gateway passes over it, the agent staying signed in to it. A request's
// plan asks it of every account provider: listed once a request, as Logins
// is (#5104), and a write lists it anew.
func (p *Provider) OwnPaused() bool {
	if p.Account == nil || p.Account.token != nil && !p.Account.standIn || !slices.Contains(loginAgents, p.Account.Agent) {
		return false
	}
	return heldOf("ownPaused\x00"+p.Account.Agent+"\x00"+p.Account.User, func() bool {
		return pausedOwn(sharedLogins(), p.Account.Agent, p.Account.User)
	})
}

// AlsoOn is a signed-in agent's other accounts that are on, each as a
// provider of its own, in the order they were saved. Each keeps what the
// user set on the provider, as p has it from All: its queue, limits,
// routing and models (withPicks). A Claude or Codex account is p with
// another sign-in, and had them always; one a sign-in of its own makes
// afresh had none, and a second WorkBuddy AI account queued 62s with the
// wait set to 1s (#1899).
func (p Provider) AlsoOn() []Provider {
	out := p.alsoOn(false)
	for i, q := range out {
		out[i] = withPicks(q, p)
		// a request the caps don't hold is held by none of them
		out[i].CapsPassed = p.CapsPassed
	}
	return out
}

// alsoOn is AlsoOn as each sign-in makes its accounts, without the
// provider's settings; withOff, the accounts turned off too, each marked
// off (Account.off), for a test to be sent to one before it is turned on
// (testAccounts).
func (p Provider) alsoOn(withOff bool) []Provider {
	if p.IsPlugin() {
		return pluginAlsoOn(*p.Account.plugin, withOff)
	}
	if p.Account != nil && p.Account.Agent == "copilot" {
		return copilotAlsoOn(withOff)
	}
	if p.Account != nil && p.Account.Agent == ChatGPTAPIID {
		return siwcAlsoOn(withOff)
	}
	if p.Account != nil && (p.Account.Agent == "gemini" || p.Account.Agent == "antigravity") {
		return googleAlsoOn(p.Account.Agent, withOff)
	}
	if p.Account == nil || p.Account.token != nil && !p.Account.standIn || (p.Account.Agent != "claude" && p.Account.Agent != "codex") {
		return nil
	}
	var out []Provider
	for _, l := range Logins(p.Account.Agent) {
		if l.Active || l.first || !l.On && !withOff {
			continue
		}
		agent, user := l.Agent, l.User
		a := *p.Account
		a.User, a.Plan, a.standIn, a.off = user, l.Plan, false, !l.On
		a.token = func(ctx context.Context) (string, error) {
			tok, _, err := savedLoginToken(ctx, agent, user)
			return tok, err
		}
		if agent == "claude" {
			// Claude Code runs on it in a config directory of its own
			// (claude_dirs.go), and keeps the sign-in there itself
			a.token = func(context.Context) (string, error) { return claudeSavedDir(user) }
		}
		if agent == "codex" {
			a.sign = codexSign(func(ctx context.Context) (string, string, error) { return savedLoginToken(ctx, agent, user) })
			a.renew = func(ctx context.Context, stale string) (string, string, error) {
				return renewSavedLoginFrom(ctx, agent, user, stale)
			}
		}
		q := p
		q.Account = &a
		out = append(out, q)
	}
	return out
}

// offIf is q marked as an account the user turned off when off (alsoOn's
// withOff).
func offIf(q Provider, off bool) Provider {
	if off && q.Account != nil {
		a := *q.Account
		a.off = true
		q.Account = &a
	}
	return q
}

// Token is the access token of a saved account in use beside the agent's
// own — for a Claude account, the config directory Claude Code runs on it
// in; ok is false for the agent's own, which the agent signs itself. A
// Claude account that can't be used, Anthropic having refused its sign-in,
// is an error, whichever it is (claude_auth.go).
func (a *Account) Token(ctx context.Context) (tok string, ok bool, err error) {
	if a == nil {
		return "", false, nil
	}
	if a.token == nil {
		if a.Agent == "claude" {
			if why := claudeOwnRefused(a.User); why != "" {
				return "", false, errors.New(why)
			}
		}
		return "", false, nil
	}
	tok, err = a.token(ctx)
	return tok, true, err
}

// savedLoginToken is a usable access token for a saved account, refreshed
// when it's about to expire and written back to logins.json.
func savedLoginToken(ctx context.Context, agent, user string) (tok, accountID string, err error) {
	return renewSavedLogin(ctx, agent, user, false)
}

// renewSavedLogin is savedLoginToken, with force to refresh the sign-in
// even while its access token is good (keepalive.go). A refresh the vendor
// refuses is kept on the account as lapsed, until one goes through or it is
// signed in again.
func renewSavedLogin(ctx context.Context, agent, user string, force bool) (tok, accountID string, err error) {
	return renewSaved(ctx, agent, user, force, "")
}

// renewSavedLoginFrom refreshes the saved sign-in whose access token stale
// the backend just called expired while it had time left (#2973), unless
// it was renewed since: the token saved by now is returned then, its
// refresh token being the one spent already.
func renewSavedLoginFrom(ctx context.Context, agent, user, stale string) (tok, accountID string, err error) {
	return renewSaved(ctx, agent, user, false, stale)
}

// savedTokenInHand is the token of a saved ChatGPT account with time left,
// as nearly every request finds it: taken with no lock. savedTokenMu is
// held through a refresh, a round trip to OpenAI that can take half a
// minute, and it is one for all the accounts, so one account's refresh
// held the requests of every other (#11204). false for an account renewed
// elsewhere (Codex's own now, or Pi's), for one kept access token only and
// for one with nothing usable, which renewSaved goes into.
func savedTokenInHand(agent, user string) (tok, accountID string, ok bool) {
	if agent != "codex" {
		return "", "", false
	}
	ls := freshLogins()
	// the last of the name, as renewSaved takes it
	i := len(ls) - 1
	for i >= 0 && !(ls[i].Agent == agent && strings.EqualFold(ls[i].User, user)) {
		i--
	}
	if i < 0 || ls[i].AccessOnly || ls[i].Pi {
		return "", "", false
	}
	var a codexAuth
	if json.Unmarshal(ls[i].Auth, &a) != nil || !codexTokenGood(a.Tokens.AccessToken) {
		return "", "", false
	}
	if _, held := heldByCodex(ls[i]); held || codexHeldIn(ls[i]) != "" {
		return "", "", false
	}
	return a.Tokens.AccessToken, codexAccountID(a), true
}

func renewSaved(ctx context.Context, agent, user string, force bool, stale string) (tok, accountID string, err error) {
	if !force && stale == "" {
		if tok, accountID, ok := savedTokenInHand(agent, user); ok {
			return tok, accountID, nil
		}
	}
	ctx = ViaLogin(ctx, agent, user) // refreshed through the account's own proxy
	savedTokenMu.Lock()
	defer savedTokenMu.Unlock()
	var l *savedLogin
	for _, x := range freshLogins() {
		if x.Agent == agent && strings.EqualFold(x.User, user) {
			x := x
			l = &x
		}
	}
	if l == nil {
		return "", "", fmt.Errorf("no saved %s account %q", agent, user)
	}
	var live savedLogin
	held := false
	if agent == "codex" {
		live, held = heldByCodex(*l)
	}
	if held {
		// the account Codex is signed in to now (switched to since this
		// was asked for, or the copy kept of it as it was): one sign-in in
		// two places, whose refresh token a refresh here would spend under
		// Codex. Codex's own auth.json then holds a dead one, and the app
		// of an edu or business workspace, which reads its workspace's
		// settings with it at start, stays paused on "无法加载组织设置"
		// (万贤凯 on Discord). So it is renewed where Codex keeps it, as
		// Codex's own (codexTokenRenewing), and the copy is left as it is:
		// a switch away saves it afresh from Codex's.
		//
		// Unless Codex has it routed to another workspace of the login:
		// the access token names the workspace it bills, whatever
		// chatgpt-account-id says (codexOtherWorkspace), so the account's
		// own token goes, never Codex's.
		if codexOtherWorkspace(*l, live.Auth) {
			return codexOwnAccessToken(*l, stale)
		}
		tok, accountID, err := codexTokenRenewing(ctx, codexHome(), stale)
		if err == nil && codexTokenOfAnother(*l, tok) {
			return codexOwnAccessToken(*l, stale) // switched meanwhile
		}
		return tok, codexOwnWorkspace(*l, accountID), err
	}
	if home := codexHeldIn(*l); home != "" {
		if in, ok := codexLoginIn(home); ok && codexOtherWorkspace(*l, in.Auth) {
			return codexOwnAccessToken(*l, stale)
		}
		// the same for an account Codex is signed in to in another of
		// its folders (CODEX_HOME=~/.codex-work): Codex there refreshes
		// it too, so magpie renews it in that folder, never in a copy
		// whose refresh token would sign that Codex out
		tok, accountID, err := codexTokenRenewing(ctx, home, stale)
		if err != nil {
			// said with no command to run (charliepu on Discord, Windows:
			// "run CODEX_HOME=… codex login"): a refusal marks the account
			// signed out on its row (codexSignInRead), whose Sign in again
			// runs magpie's own sign-in and writes it back to home (addLogin)
			err = fmt.Errorf("%s, signed in to Codex in %s: %w", user, home, err)
			if errors.As(err, new(refreshRefused)) {
				err = codexHeldRefusal{err}
			}
			return "", "", err
		}
		if codexTokenOfAnother(*l, tok) {
			return codexOwnAccessToken(*l, stale)
		}
		return tok, codexOwnWorkspace(*l, accountID), nil
	}
	if agent == "codex" && l.Pi {
		// the account pi is signed in to: renewed in pi's auth.json, as
		// pi renews it, never in a copy whose refresh token would sign
		// pi out (pi_login.go)
		if tok, accountID, held, err := piRenew(ctx, *l, force, stale); held {
			return tok, accountID, err
		}
	}
	var auth []byte
	switch agent {
	case "codex":
		var raw map[string]any
		var a codexAuth
		if json.Unmarshal(l.Auth, &raw) != nil || json.Unmarshal(l.Auth, &a) != nil || a.Tokens.AccessToken == "" {
			return "", "", errors.New("the saved ChatGPT sign-in of " + user + " is unreadable")
		}
		accountID = codexAccountID(a)
		if l.AccessOnly {
			// never refreshed: that would sign out where it came from
			return accessOnlyToken(user, l.Lapsed, a, accountID, force, stale)
		}
		if stale != "" {
			if a.Tokens.AccessToken != stale {
				return a.Tokens.AccessToken, accountID, nil
			}
		} else if !force && codexTokenGood(a.Tokens.AccessToken) {
			return a.Tokens.AccessToken, accountID, nil
		}
		reason := codexRefreshExpiry
		if stale != "" {
			reason = codexRefreshRecovery
		} else if force {
			reason = forcedReason(ctx)
		}
		if tok, err = codexRefresh(ctx, raw, reason); err != nil {
			return savedRefreshFailed(agent, user, err, l.Auth)
		}
		if auth, err = json.MarshalIndent(raw, "", "  "); err != nil {
			return "", "", err
		}
	default:
		return "", "", fmt.Errorf("%s accounts can't be used side by side", agent)
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	if tok, accountID, ok := newerSignIn(ls, agent, user, l.Auth); ok {
		return tok, accountID, nil // what the refresh gave is dropped
	}
	kept := false
	for i := range ls {
		if ls[i].Agent == agent && strings.EqualFold(ls[i].User, user) && holdsAuth(ls[i], l.Auth) {
			ls[i].Auth = auth
			ls[i].Renewed = time.Now().UTC().Truncate(time.Second)
			ls[i].Lapsed = ""
			kept = true
		}
	}
	if !kept {
		// removed while the refresh was out: it stays removed, and the
		// token in hand still serves the one request that asked
		return tok, accountID, nil
	}
	return tok, accountID, writeLogins(ls)
}

// holdsAuth says the saved account l still has the sign-in a refresh was
// asked for with, as any of sent: what came back, new tokens or a
// refusal, is about that sign-in alone. A sign-in to the account takes
// loginsMu alone and doesn't wait for a refresh, in this magpie or
// another's, so the row may have a newer one by then, which has to stay.
func holdsAuth(l savedLogin, sent ...json.RawMessage) bool {
	return slices.ContainsFunc(sent, func(s json.RawMessage) bool {
		return sameAuth(l.Auth, s) || sameRefresh(l.Auth, s)
	})
}

// newerSignIn is the token of the sign-in the saved ChatGPT account user
// has in ls when it isn't sent, the one a refresh went out with
// (holdsAuth): who asked for the refresh is served with it, and never
// with a second refresh of the old one, whose refresh token is spent.
// false when the account has the same sign-in still, or is gone.
func newerSignIn(ls []savedLogin, agent, user string, sent ...json.RawMessage) (tok, accountID string, ok bool) {
	i := pickSaved(ls, func(l savedLogin) bool { return l.Agent == agent && strings.EqualFold(l.User, user) })
	if i < 0 || holdsAuth(ls[i], sent...) {
		return "", "", false
	}
	var a codexAuth
	if json.Unmarshal(ls[i].Auth, &a) != nil || a.Tokens.AccessToken == "" {
		return "", "", false
	}
	return a.Tokens.AccessToken, codexAccountID(a), true
}

// heldByCodex says the saved ChatGPT account l is the one Codex is signed
// in to: the same login, or the same refresh token. Asked under
// savedTokenMu, which a switch holds too, so it can't change before the
// refresh it decides is done.
func heldByCodex(l savedLogin) (live savedLogin, held bool) {
	live, ok := liveLogin("codex")
	if !ok {
		return live, false
	}
	return live, sameLogin(live, l) || sameRefresh(live.Auth, l.Auth)
}

// codexOtherWorkspace says the sign-in Codex holds (held, an auth.json
// sharing the saved account l's refresh token) is routed to another
// workspace than l's own. The Codex app's workspace switch (codex-rs
// login/src/auth/manager/workspace_switching.rs, switch_workspace)
// exchanges the access token for one naming the workspace picked
// (/accounts/switch-workspace-token) and keeps the refresh token, so the
// workspaces of one login share that refresh token and each has its own
// access token. ChatGPT bills a request to the workspace its access
// token names: Codex's sent with l's chatgpt-account-id read and spent
// the workspace Codex is on (LemonFish233 on X: the personal Plus card
// showed the Team seat's plan and week, and a request pinned to Plus got
// the Team seat's rate limits back). Unknown on either side is not
// another.
func codexOtherWorkspace(l savedLogin, held json.RawMessage) bool {
	var a codexAuth
	if json.Unmarshal(held, &a) != nil {
		return false
	}
	ws := codexTokenWorkspace(a.Tokens.AccessToken)
	if ws == "" {
		_, ws = codexWho(held)
	}
	_, own := codexWho(l.Auth)
	return own != "" && ws != "" && ws != own
}

// codexTokenOfAnother says the access token tok names another workspace
// than the saved account l's own.
func codexTokenOfAnother(l savedLogin, tok string) bool {
	_, own := codexWho(l.Auth)
	ws := codexTokenWorkspace(tok)
	return own != "" && ws != "" && ws != own
}

// codexTokenWorkspace is the ChatGPT workspace an access token names, the
// one a request sent with it is billed to; "" when it names none.
func codexTokenWorkspace(tok string) string {
	return claimString(jwtClaims(tok), "https://api.openai.com/auth", "chatgpt_account_id")
}

// codexOwnAccessToken is renewSaved for a saved ChatGPT account whose
// refresh token Codex holds routed to another workspace
// (codexOtherWorkspace): the access token kept for the account, while it
// names its workspace and has time left. It is never refreshed here:
// the refresh token is Codex's, and spent here it would sign Codex out.
// One run out, or the one the backend just turned away (stale), lapses
// the account with a sign-in to make again, its own (a sign-in in magpie
// has a refresh token of its own), or Codex switched back to it, which
// saves it afresh.
func codexOwnAccessToken(l savedLogin, stale string) (tok, accountID string, err error) {
	var a codexAuth
	_ = json.Unmarshal(l.Auth, &a)
	_, own := codexWho(l.Auth)
	tok = a.Tokens.AccessToken
	if ws := codexTokenWorkspace(tok); tok != "" && (ws == "" || ws == own) {
		if stale != "" && tok != stale {
			return tok, own, nil
		}
		// not five minutes early, as a renewal is: it can't be renewed
		if stale == "" && !accessTokenRunOut(tok, time.Now().Add(time.Minute)) {
			return tok, own, nil
		}
	}
	msg := codexSharedLapse(l.User)
	_ = editSideLogin("codex", l.User, func(ls []savedLogin, i int) ([]savedLogin, error) {
		if sameAuth(ls[i].Auth, l.Auth) { // not saved afresh meanwhile
			ls[i].Lapsed = msg
		}
		return ls, nil
	})
	return "", "", refreshRefused(msg)
}

// codexSharedLapse is why a saved ChatGPT account sharing Codex's sign-in
// on another workspace can't be used once its access token is gone.
func codexSharedLapse(user string) string {
	return user + "'s sign-in has expired: it is one sign-in with Codex's, which is on another workspace now, so magpie can't renew it without signing Codex out. Sign in again, or switch Codex to it"
}

// codexOwnWorkspace is the workspace the saved ChatGPT account l is, for
// a token read where Codex holds its sign-in (heldByCodex, codexHeldIn),
// whose own workspace is held: one sign-in reaches every workspace of its
// login, one refresh token for all, and the Codex app's workspace switch
// rewrites only which one auth.json routes to. Taken as it was, the
// account not in use read the one in use's plan, allowance and resets,
// and spent them (JdAZzzzzz on X: a Team seat read as the personal
// Prolite). held when l doesn't say.
func codexOwnWorkspace(l savedLogin, held string) string {
	if _, ws := codexWho(l.Auth); ws != "" {
		return ws
	}
	return held
}

// codexHeldRefusal is a refresh OpenAI refused for an account Codex is
// signed in to in another of its folders (codexHeldIn). savedRefreshFailed
// doesn't mark it, magpie's copy not being the sign-in, so codexSignInRead
// marks it signed out as it does Codex's own.
type codexHeldRefusal struct{ error }

func (e codexHeldRefusal) Unwrap() error { return e.error }

// savedRefreshFailed words a saved account's failed refresh. One the vendor
// refused is marked lapsed on the account: that sign-in is gone and has to be
// made again, in magpie; the agent's own login command would sign the agent
// in, not this account. A refresh that never got an answer marks nothing.
// Nor does one of a sign-in (sent) the account no longer has, signed in to
// again meanwhile: the new sign-in's access token is the answer then
// (newerSignIn).
func savedRefreshFailed(agent, user string, err error, sent ...json.RawMessage) (tok, accountID string, _ error) {
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	if tok, accountID, ok := newerSignIn(ls, agent, user, sent...); ok {
		return tok, accountID, nil
	}
	var refused refreshRefused
	if !errors.As(err, &refused) {
		return "", "", fmt.Errorf("%s: %w", user, err)
	}
	msg := user + "'s sign-in has expired — add the account again to use it"
	marked := false
	for i := range ls {
		if ls[i].Agent == agent && strings.EqualFold(ls[i].User, user) && holdsAuth(ls[i], sent...) {
			ls[i].Lapsed = msg
			marked = true
		}
	}
	if marked {
		_ = writeLogins(ls)
	}
	return "", "", refreshRefused(msg)
}
