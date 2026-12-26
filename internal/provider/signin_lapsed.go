package provider

import (
	"strings"
	"sync"
)

// An account whose sign-in is gone stays in its pool: signed out by its
// vendor, its subscription ended, its refresh refused. Its row says "sign
// in again", and the gateway asked it all the same, first when it was
// first in the list or held the conversation, so every request began with
// its refusal and a conversation kept to it (Stays: Strict) ended there,
// until the account was turned off by hand (gaubeebangeel on X).
// SignedOut tells the gateway which ones are signed out now, so it asks
// them only after every other, and a request one refuses goes on at once.
//
// Only a mark the account's own code keeps counts, never a status read
// here: a plugin's account marked by what its plugin said
// (notePluginSignIn: X-Magpie-Sign-In "expired", or a 401 the plugin
// didn't keep), cleared by a usage reading or a request it serves; a
// built-in's saved account whose refresh the vendor refused
// (savedRefreshFailed), cleared when it is signed in again; a sign-in the
// vendor revoked (SignInMarked); a Copilot account GitHub refused with
// the token it has now (copilotLapsedOn). A Claude account is left out:
// claude_auth.go passes over a refused one itself, and asks a doubted one
// again when its retry is due, which an account asked last would never
// get to.

// SignedOut reads which accounts are signed out now: the reader goes by
// logins.json as read at its first call, for one request's candidates.
func SignedOut() *SignInsGone { return &SignInsGone{} }

// SignInsGone is what SignedOut reads by. A type and not a func: asked
// through a func, the provider asked about would be made on the heap.
type SignInsGone struct {
	ls   []savedLogin
	read bool
}

func (s *SignInsGone) logins() []savedLogin {
	if !s.read {
		s.ls, s.read = sharedLogins(), true
	}
	return s.ls
}

// Out says p's account is signed out.
func (s *SignInsGone) Out(p *Provider) bool {
	a := p.Account
	switch {
	case a == nil || a.Agent == "claude":
		return false
	case p.IsPlugin():
		agent, key := "plugin:"+a.plugin.ID, a.pluginKey
		if key == "" {
			return false
		}
		for _, l := range s.logins() {
			if l.Agent == agent && l.Home == key {
				return l.Lapsed != "" && l.Hidden == ""
			}
		}
		return false
	case a.Agent == "copilot":
		return copilotOutNow(a.User)
	case SignInMarked(a):
		return true
	}
	for _, l := range s.logins() {
		// the agent's own sign-in's row is told by the agent's own
		// files, never by a mark kept here (Logins)
		if l.Agent == a.Agent && strings.EqualFold(l.User, a.User) && !l.own() {
			// a mark its row shows as Sign in again (needsSignIn)
			return signInGone.MatchString(l.Lapsed)
		}
	}
	return false
}

// copilotOut is the Copilot accounts GitHub refused with the token each
// has now, by accountKey: told each time the accounts are listed
// (copilotLogins), as a request plans its candidates, and at each trade
// for a session token (copilotSessionDone). A new sign-in has a token not
// refused, so it is never asked last for the old one.
var copilotOut = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

func copilotOutNote(user string, out bool) {
	copilotOut.Lock()
	defer copilotOut.Unlock()
	if out {
		copilotOut.m[accountKey(user)] = true
	} else {
		delete(copilotOut.m, accountKey(user))
	}
}

func copilotOutNow(user string) bool {
	copilotOut.Lock()
	defer copilotOut.Unlock()
	return copilotOut.m[accountKey(user)]
}
