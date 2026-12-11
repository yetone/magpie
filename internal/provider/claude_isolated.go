package provider

// Claude accounts kept apart from Claude Code (#9811). Turned on in the
// Claude provider's editor (Provider.Isolated), every Claude account lives
// in magpie's own config directory, claude-accounts/<hash>, the first one
// too, and magpie leaves Claude Code's own sign-in (~/.claude and
// ~/.claude.json, or the Mac's keychain item) alone: it is never read,
// written, locked or watched for which account Claude Code is on. There is
// then no account Claude Code is signed in to: none is Active or Held, the
// keep-alive runs Claude Code in each account's directory, every account
// can be turned off, moved or removed as any other, and the order is the
// gateway's alone. Nothing switches Claude Code's sign-in: not a Use, not
// a used-up account (SwitchWhenSpent), not a new order, not a removal,
// neither Only switch nor Keep signed in to.
//
// The account Claude Code was signed in to when the mode was turned on
// (Held) is not copied into a directory of its own. Claude Code and magpie
// would then hold one refresh token, and Anthropic rotates it on each
// refresh: the first to refresh leaves the other's copy spent, signed out
// (0xAncientTwo on X, claudeSavedDir's errClaudeHeld). So it is listed as
// needing a sign-in in magpie (claudeIsolatedLapse), and signing in there
// gives magpie a sign-in of its own beside Claude Code's, which stays as it
// was. That is worked out each time from Held, never written: turned off
// again, the account is Claude Code's own as before, and the accounts
// signed in while it was on stay in their directories, as the accounts
// behind Claude Code's own always have.

import (
	"errors"
	"fmt"
)

// claudeIsolatedLapse is why the account Claude Code itself is signed in
// to can't be used with the mode on.
const claudeIsolatedLapse = "Claude Code on this computer keeps this sign-in; sign in again in magpie to give magpie one of its own"

// errClaudeIsolated refuses what would move Claude Code's own sign-in.
var errClaudeIsolated = errors.New("magpie keeps its Claude accounts apart from Claude Code's own sign-in: turn off \"Keep accounts apart from Claude Code\" first")

// ClaudeIsolated says the Claude provider keeps its accounts apart from
// Claude Code's own sign-in (Provider.Isolated). It is read for every look
// at Claude Code's sign-in, from the parse kept until providers.json
// changes (storedFile); one that can't be read is its last good
// generation, so a file being written doesn't put the sign-in back in
// reach for a moment.
func ClaudeIsolated() bool {
	for _, p := range storedFile().Providers {
		if p.ID == "claude" {
			return p.Isolated
		}
	}
	return false
}

// claudeApart says agent is Claude Code with its accounts kept apart.
func claudeApart(agent string) bool { return agent == "claude" && ClaudeIsolated() }

// SetClaudeIsolated keeps the Claude provider's accounts apart from Claude
// Code's own sign-in (on), or lets magpie read and switch it again. Turned
// on, it is refused while magpie only switches that sign-in (SwitchOnly),
// which is the opposite ask; Keep signed in to stays on record, unused,
// for when it is turned off.
func SetClaudeIsolated(id string, on bool) error {
	p, err := Find(id)
	if err != nil && id == "claude" && !on && ClaudeIsolated() {
		// every account removed: Claude isn't listed, and turning it off
		// is what lists Claude Code's own sign-in again
		f, rerr := read()
		if rerr != nil {
			return rerr
		}
		for i := range f.Providers {
			if f.Providers[i].ID == "claude" {
				f.Providers[i].Isolated = false
			}
		}
		if err := store(f); err != nil {
			return err
		}
		forgetClaudeCredential()
		rememberLogins(true)
		ForgetAccounts()
		return nil
	}
	if err != nil {
		return err
	}
	if p.ID != "claude" || p.Account == nil || p.Account.Agent != "claude" {
		return fmt.Errorf("%s has no Claude accounts to keep apart", p.Name)
	}
	if on && p.SwitchOnly {
		return fmt.Errorf("turn off \"Only switch %s's sign-in\" first: with it on, magpie only moves that sign-in", loginAgentName("claude"))
	}
	if p.Isolated == on {
		return nil
	}
	p.Isolated = on
	if err := Save(*p); err != nil {
		return err
	}
	if !on {
		// Claude Code's own read again now, not at the next look
		forgetClaudeCredential()
		rememberLogins(true)
	}
	ForgetAccounts()
	return nil
}
