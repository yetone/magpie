package provider

// A Claude sign-in Anthropic refused. Claude Code refreshes the sign-ins it
// runs on itself; when Anthropic refuses a refresh (invalid_grant), Claude
// Code empties the tokens where it keeps them (Claude Code 2.1.x), and each
// run on that sign-in fails with "OAuth session expired and could not be
// refreshed" until the account is signed in again. Waiting doesn't mend it,
// so magpie doesn't rest the account and try it again: it keeps the refusal
// on the saved login, for the credential it was made on (Refused), and
// passes over the login while it still has that credential. A credential
// changed since — Claude Code refreshed it after all, or the account was
// signed in again — is not the one refused.

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// claudeAuthLapse is why a saved Claude account whose credential Anthropic
// refused can't be used.
const claudeAuthLapse = "Claude Code could not authenticate this account; sign in again in magpie"

// ClaudeSignInRequired says message is Claude Code's, or magpie's, word that
// a Claude sign-in is gone and has to be made again: not a failure of the
// moment, as a network error or another Claude Code holding the refresh is
// ("Failed to refresh OAuth token: another Claude Code process is
// refreshing it").
//
// Claude Code 2.1 says most of them in words of its own, told as its
// authentication_failed: "Not logged in · Please run /login" for a sign-in
// it no longer has (as one whose refresh Anthropic refused, emptied),
// "Login expired · Please run /login", and Anthropic's 401 as "Failed to
// authenticate. API Error: 401 …" (or "Please run /login · API Error:
// 401 …"). Its word for a moment's failure, "Authentication error · This
// may be a temporary network issue, please try again", is not one.
func ClaudeSignInRequired(message string) bool {
	for _, text := range []string{
		"OAuth session expired and could not be refreshed", // Claude Code: its refresh refused
		"OAuth token revoked",                              // Claude Code: Anthropic revoked it
		"OAuth access token has been revoked",              // Anthropic's own 401
		"Not logged in · Please run /login",                // Claude Code: no sign-in, or an emptied one
		"Login expired · Please run /login",                // Claude Code: its refresh refused
		"Authentication required · Sign in again to continue",
		"Failed to authenticate. API Error: 401", // Claude Code: Anthropic's 401
		"Please run /login · API Error: 401",
		claudeAuthLapse, claudeLogoutLapse, claudeGoneLapse, claudeSignInAgain,
	} {
		if strings.Contains(message, text) {
			return true
		}
	}
	return false
}

// claudeSignInAgain is what magpie adds to Claude Code's own word that a
// run's sign-in is gone (ClaudeSignInLostWords): its "Please run /login"
// is for Claude Code's own window, which magpie's accounts aren't signed
// in from.
const claudeSignInAgain = "sign in to this account again in magpie"

// ClaudeCodeSignInLost says a Claude Code run failed for its account's
// sign-in: its words say so (ClaudeSignInRequired), or Claude Code told
// the failure as authentication_failed (the kind on its assistant line),
// with no status or a 401, and not in its words for a moment's failure.
// A 403 told so may be about the organization or the request, not the
// sign-in, and stays as it was.
func ClaudeCodeSignInLost(kind string, status int, message string) bool {
	if ClaudeSignInRequired(message) {
		return true
	}
	if kind != "authentication_failed" || status != 0 && status != 401 {
		return false
	}
	m := strings.ToLower(message)
	return !strings.Contains(m, "temporary") && !strings.Contains(m, "try again") &&
		!strings.Contains(m, "won't change") && !strings.Contains(m, "won't help")
}

// ClaudeSignInLostWords is message, a Claude Code run's word that its
// sign-in is gone, with where to sign in again: the account in magpie.
func ClaudeSignInLostWords(message string) string {
	if strings.Contains(message, "magpie") {
		return message
	}
	return strings.TrimRight(message, " .") + " · " + claudeSignInAgain
}

// version tells a credential from the one it is refreshed to: a refresh
// replaces both tokens.
func (c claudeCredentials) version() string {
	sum := sha256.Sum256([]byte(c.OAuth.AccessToken + "\x00" + c.OAuth.RefreshToken))
	return hex.EncodeToString(sum[:])
}

// cleared says c is a sign-in Claude Code emptied, as it does one whose
// refresh Anthropic refused: it reads an empty refresh token as no sign-in.
func (c claudeCredentials) cleared() bool {
	o, _ := c.raw["claudeAiOauth"].(map[string]any)
	rt, ok := o["refreshToken"].(string)
	return ok && rt == "" && c.OAuth.AccessToken == ""
}

func claudeLoginVersion(l savedLogin) string {
	if f := claudeAuthOf(l.Auth); f.ok {
		return f.version
	}
	if tok := claudeSetupToken(l.Auth); tok != "" {
		return claudeTokenVersion(tok)
	}
	return ""
}

// claudeAuthFacts is what claudeSignedOut and claudeLoginVersion read of a
// saved sign-in: whether it parses as one (parseClaudeCredentials), and
// its version.
type claudeAuthFacts struct {
	ok      bool
	version string
}

// claudeAuthKept keeps claudeAuthFacts by the sign-in's bytes. Both are
// read for every saved Claude account on each Providers poll, and parsing
// each sign-in whole for them was 15 MB of what forty polls allocated with
// real accounts. The bytes change only when the account is signed in or
// refreshed; at most claudeAuthKeep are kept.
var claudeAuthKept struct {
	sync.Mutex
	m map[string]claudeAuthFacts
}

const claudeAuthKeep = 64

func claudeAuthOf(auth []byte) claudeAuthFacts {
	claudeAuthKept.Lock()
	f, hit := claudeAuthKept.m[string(auth)]
	claudeAuthKept.Unlock()
	if hit {
		return f
	}
	if c, ok := parseClaudeCredentials(auth); ok {
		f = claudeAuthFacts{ok: true, version: c.version()}
	}
	claudeAuthKept.Lock()
	if claudeAuthKept.m == nil || len(claudeAuthKept.m) >= claudeAuthKeep {
		claudeAuthKept.m = map[string]claudeAuthFacts{}
	}
	claudeAuthKept.m[string(auth)] = f
	claudeAuthKept.Unlock()
	return f
}

// ClaudeLoginVersion is the credential the saved Claude account user has
// now, which a run started on it goes by (NoteClaudeSignInFailure).
func ClaudeLoginVersion(user string) string {
	loginsMu.Lock()
	defer loginsMu.Unlock()
	for _, l := range readLogins() {
		if l.Agent == "claude" && strings.EqualFold(l.User, user) {
			return claudeLoginVersion(l)
		}
	}
	return ""
}

// refuseClaudeLogin keeps on l that Anthropic refused its credential
// version, for good: Claude Code emptied the sign-in, or there is none in
// the account's directory to try again. It says whether that changed l.
func refuseClaudeLogin(l *savedLogin, version string) bool {
	if version == "" || l.Refused == version && l.Lapsed == claudeAuthLapse && l.RetryAt.IsZero() {
		return false
	}
	l.Lapsed, l.Refused = claudeAuthLapse, version
	l.RetryAt, l.Retries = time.Time{}, 0
	return true
}

// A refusal Claude Code told in words while the account's directory still
// holds the sign-in's refresh token is not known to be one (k0255947 on
// X: an account signed in nowhere else had to be signed in again every
// two or three days, with no error shown). Claude Code empties the
// sign-in when Anthropic refuses its refresh; a refresh that failed for
// the moment (a network error, a timeout, the token host's 5xx) leaves it
// as it was, and the request on the expired access token then ends in
// the same "Failed to authenticate. API Error: 401" as a sign-in that is
// gone. Kept for good, that refusal stopped Claude Code from ever running
// there again (claudeSavedDir), so the refresh that would have worked was
// never tried. Such a refusal holds claudeRetryFirst, and then one run is
// let through (claudeRetryClaim): Claude Code refreshes the sign-in (the
// account is usable again, takeClaudeDir), empties it (refused for good,
// syncClaudeDir), or fails once more, and the next try waits twice as
// long, up to claudeRetryMost. One run a wait, never one a request, as a
// sign-in that is gone ran Claude Code for every request before
// (gakiclin1 on X).
var claudeRetryFirst = 10 * time.Minute

const claudeRetryMost = 6 * time.Hour

// claudeRetryGap is the wait before try n+1 of a doubted refusal.
func claudeRetryGap(n int) time.Duration {
	d := claudeRetryFirst
	for ; n > 0 && d < claudeRetryMost; n-- {
		d *= 2
	}
	return min(d, claudeRetryMost)
}

// doubtClaudeLogin keeps on l that Claude Code's words refused its
// credential version while its directory still holds the sign-in: refused
// until it is tried again, claudeRetryFirst on. A refusal l has already of
// that version stands as it is, with its own next try. It says whether
// that changed l.
func doubtClaudeLogin(l *savedLogin, version string, now time.Time) bool {
	if version == "" || l.Refused == version && l.Lapsed == claudeAuthLapse {
		return false
	}
	l.Lapsed, l.Refused = claudeAuthLapse, version
	l.RetryAt, l.Retries = now.Add(claudeRetryGap(0)).UTC(), 0
	return true
}

// claudeDoubted says l's refusal is one doubtClaudeLogin kept, of the
// credential l has now.
func claudeDoubted(l savedLogin) bool {
	return l.Lapsed == claudeAuthLapse && !l.RetryAt.IsZero() && l.Refused != "" && l.Refused == claudeLoginVersion(l)
}

// claudeRetryDue says l's doubted refusal is due to be tried again.
func claudeRetryDue(l savedLogin, now time.Time) bool {
	return claudeDoubted(l) && !now.Before(l.RetryAt)
}

// claudeRetryClaim takes the try a doubted refusal is due, for the run
// about to start: the next one waits its gap, whoever asks meanwhile.
func claudeRetryClaim(l *savedLogin, now time.Time) {
	l.Retries++
	l.RetryAt = now.Add(claudeRetryGap(l.Retries)).UTC()
}

// claudeDirHoldsSignIn says the saved Claude account l's own directory
// may still hold a sign-in Claude Code can refresh: one with a refresh
// token, or one that couldn't be read, which is unknown, not none. Not
// the account Claude Code itself holds, nor one added by setup-token,
// neither of which runs there.
func claudeDirHoldsSignIn(l savedLogin) bool {
	if l.Held || claudeSetupToken(l.Auth) != "" {
		return false
	}
	c, ok, err := readClaudeDirErr(claudeAccountDir(l.User))
	return err != nil || ok && c.OAuth.RefreshToken != ""
}

// NoteClaudeSignInFailure keeps a run's refusal on the saved Claude account
// user, when the run started on the credential the account still has
// (version): one started on an older credential says nothing of this one.
// With the sign-in still in the account's directory, the refusal is
// tried again (doubtClaudeLogin). The run's own error stays in the
// request's trace.
func NoteClaudeSignInFailure(user, version, message string) {
	if !ClaudeSignInRequired(message) {
		return
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	for i := range ls {
		if ls[i].Agent == "claude" && strings.EqualFold(ls[i].User, user) && claudeLoginVersion(ls[i]) == version {
			changed := false
			if claudeDirHoldsSignIn(ls[i]) {
				changed = doubtClaudeLogin(&ls[i], version, time.Now())
			} else {
				changed = refuseClaudeLogin(&ls[i], version)
			}
			if changed {
				_ = writeLogins(ls)
			}
			return
		}
	}
}

// claudeOwnRefused is why the account Claude Code itself is signed in to,
// user, can't be used: Anthropic refused the credential Claude Code holds
// for it now; "" when it didn't.
func claudeOwnRefused(user string) string {
	c, _, ok := claudeCredential()
	if !ok {
		return ""
	}
	v := c.version()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	for _, l := range readLogins() {
		if l.Agent == "claude" && strings.EqualFold(l.User, user) && l.Refused == v && l.Lapsed != "" {
			return l.Lapsed
		}
	}
	return ""
}
