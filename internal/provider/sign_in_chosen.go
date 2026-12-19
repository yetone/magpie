package provider

// An account the user signs Codex or Claude Code in to themselves stays
// signed in while it is spent (hey_akie on X: "ChatGPT signed out right
// after I signed in, again and again", magpie's switch moving Codex off the
// account at its next look because it was out). magpie's switch moves the
// sign-in when the account it is on runs out; an account the user put the
// agent on by hand — codex login, the Codex app's sign-in, Claude Code's
// /login, or Use and switch in magpie — is the user's word, and moving it
// off at once undid what they had just done. Such an account is moved off
// only once a look has found it with room since: it runs out again from
// there, as any other. A Claude account used up (a window at 100%, or
// Claude Code said it hit its limit) is moved on to one with room at once
// (claudeUsedUp): Claude Code can do nothing on it, and one signed in to
// while every account was out was otherwise kept there for a week after
// another had room again.
//
// What the agent was signed in to at the last look is kept (Seen), so a
// change since that isn't magpie's own switch is told apart. With none
// kept, the first look after an update, it can't be told and the switch
// goes on as it did.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lastgood"
)

// signInSeen is what magpie knows of an agent's sign-in between its looks.
type signInSeen struct {
	// Seen: the account the agent was signed in to at the last look, or
	// the one magpie's switch signed it in to.
	Seen string `json:"seen,omitempty"`
	// Chose: the account the user signed it in to since (not magpie's
	// switch), not moved off while spent till a look has found it with
	// room.
	Chose string `json:"chose,omitempty"`
}

var signInSeenMu sync.Mutex

func signInSeenPath() string { return filepath.Join(filepath.Dir(Path()), "sign-in-seen.json") }

// readSignInSeen is the record; ok is false when it is there and can't be
// read or doesn't parse: unknown, so no account counts as the user's own.
func readSignInSeen() (map[string]signInSeen, bool) {
	m := map[string]signInSeen{}
	b, err := os.ReadFile(signInSeenPath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, true
	}
	if err != nil || json.Unmarshal(b, &m) != nil {
		return map[string]signInSeen{}, false
	}
	return m, true
}

// changeSignInSeen changes agent's record by f, and writes it when f
// changed it. A record that doesn't parse is kept aside first.
func changeSignInSeen(agent string, f func(*signInSeen)) {
	signInSeenMu.Lock()
	defer signInSeenMu.Unlock()
	m, _ := readSignInSeen()
	was := m[agent]
	s := was
	f(&s)
	if s == was {
		return
	}
	if s == (signInSeen{}) {
		delete(m, agent)
	} else {
		m[agent] = s
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err == nil {
		err = lastgood.KeepUnparsed(signInSeenPath(), lastgood.Into[map[string]signInSeen])
	}
	if err == nil {
		err = writePrivate(signInSeenPath(), append(b, '\n'))
	}
	if err != nil {
		log.Printf("%s: keeping the account it is signed in to: %v", agent, err)
	}
}

// noteSignIn is told the account agent is signed in to as a look starts:
// another than the last look's, not put there by magpie's switch, is the
// user's own (Chose).
func noteSignIn(agent string) {
	on := signedInTo(agent)
	if on == "" {
		return // signed out, or can't be told now: nothing to go by
	}
	changeSignInSeen(agent, func(s *signInSeen) {
		if s.Seen != "" && !strings.EqualFold(s.Seen, on) {
			s.Chose = on
			if agent == "claude" {
				log.Printf("%s: signed in to %s, not by magpie's switch: magpie leaves it there while it runs low, and moves it on to an account with room once it is used up", agent, on)
			} else {
				log.Printf("%s: signed in to %s, not by magpie's switch: magpie leaves it there while it is spent, and moves it on once it has run out after having room", agent, on)
			}
		}
		s.Seen = on
	})
}

// signedInTo is the account agent is signed in to, "" when none or it
// can't be told.
func signedInTo(agent string) string {
	if !slices.Contains(switchedAgents, agent) {
		return ""
	}
	for _, l := range Logins(agent) {
		if l.Active {
			return l.User
		}
	}
	return ""
}

// choseSignIn says user is the account the user signed agent in to
// themselves (noteSignIn), not yet found with room since.
func choseSignIn(agent, user string) bool {
	signInSeenMu.Lock()
	m, ok := readSignInSeen()
	signInSeenMu.Unlock()
	return ok && m[agent].Chose != "" && strings.EqualFold(m[agent].Chose, user)
}

// signedInByMagpie is told the account magpie's switch signed agent in
// to: no choice of the user's.
func signedInByMagpie(agent, user string) {
	changeSignInSeen(agent, func(s *signInSeen) { s.Seen, s.Chose = user, "" })
}

// forgetChosenSignIn drops the user's own account (Chose): found with
// room.
func forgetChosenSignIn(agent string) {
	changeSignInSeen(agent, func(s *signInSeen) { s.Chose = "" })
}

// switchAskedFor is told the user turned agent's switch on again, or to
// only switch its sign-in: the sign-in is magpie's to move from where it is
// now, the first account too when that setting signed it in there
// (signInToFirst), so no account counts as the user's own.
func switchAskedFor(agent string) {
	on := signedInTo(agent)
	changeSignInSeen(agent, func(s *signInSeen) {
		s.Chose = ""
		if on != "" {
			s.Seen = on
		}
	})
}
