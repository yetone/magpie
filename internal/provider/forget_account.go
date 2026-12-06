package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// LoginRemoval reports the result for one requested login. An empty Error
// means the same removal as ForgetLogin succeeded.
type LoginRemoval struct {
	User  string `json:"user"`
	Error string `json:"error,omitempty"`
}

// forgetOne is ForgetLogin, a test's own failure in its place
var forgetOne = ForgetLogin

// ForgetSelectedLogins removes several of a subscription's accounts at once
// (StringKe on X: dozens of Kiro accounts, some kept and the rest cleared),
// each through ForgetLogin, as its own Remove would: the same records
// cleaned and a plugin's sign-in signed out the same way. Only the users
// named are removed, each once, a user named again in another case
// counted once. The account in use goes last, so whatever it hands over to
// is one not ticked, and it stays when another failed, so it never hands
// over to one that was ticked. A result for each user says what happened.
func ForgetSelectedLogins(agent string, users []string) ([]LoginRemoval, error) {
	if strings.TrimSpace(agent) == "" || len(users) == 0 {
		return nil, errors.New("pick accounts from one subscription")
	}
	if settings.AccountDiscoveryOff() {
		return nil, errAccountDiscoveryOff
	}
	seen := map[string]bool{}
	var results []LoginRemoval
	for _, user := range users {
		if strings.TrimSpace(user) == "" {
			return nil, errors.New("each selected account needs a name")
		}
		key := strings.ToLower(user)
		if !seen[key] {
			results = append(results, LoginRemoval{User: user})
			seen[key] = true
		}
	}
	logins := Logins(agent)
	primary := -1
	failed := false
	for i, r := range results {
		j := slices.IndexFunc(logins, func(l Login) bool { return strings.EqualFold(l.User, r.User) })
		if j < 0 {
			results[i].Error = "this account is no longer listed"
			continue
		}
		login := logins[j]
		results[i].User = login.User
		if login.Active {
			primary = i
			continue
		}
		if err := forgetOne(agent, login.User); err != nil {
			results[i].Error = err.Error()
			failed = true
		}
	}
	if primary >= 0 {
		r := &results[primary]
		if failed {
			r.Error = "remove the other selected accounts before removing the current one"
		} else if err := forgetOne(agent, r.User); err != nil {
			r.Error = err.Error()
		}
	}
	return results, nil
}

// ForgetAccount signs a subscription's accounts out of magpie for good, the
// way past a removal (#694: a removed Qoder came back with its old account
// each time it was added back, and nothing took it away). A plugin's
// sign-ins leave plugin-auth.json (the plugin host's signOut when one runs,
// else under plugin-auth.json.lock) and logins.json, and a moved built-in's
// backup of them goes too, so moving back doesn't bring them either; a
// built-in's saved accounts go as each account's Remove takes them. An
// agent's own sign-in, which magpie only reads, is hidden as Remove hides
// it. Signing in again starts afresh.
func ForgetAccount(id string) error {
	p, ok := find(Accounts(), strings.ToLower(strings.TrimSpace(id)))
	if !ok || p.Account == nil {
		return fmt.Errorf("no signed-in account %q", id)
	}
	if p.IsPlugin() {
		pp, ok := PluginOf(p.ID)
		if !ok {
			pp = *p.Account.plugin
		}
		return forgetPluginAccounts(pp)
	}
	err := forgetLogins(p.Account.Agent)
	// the sign-in an agent is signed in to is one magpie never signs out
	// (Claude Code's may be in the keychain): the refusal is no reason for
	// the removed row to stay for good (ikunbots on X). It leaves the
	// list of the removed, the sign-in itself left as it is.
	var kept *SignedInError
	if errors.As(err, &kept) {
		if terr := forgetKeptAccount(p.ID); terr != nil {
			return terr
		}
		return nil
	}
	return err
}

// forgetLogins forgets each of a built-in's accounts, the one in use first
// last, as the accounts list removes them one by one.
func forgetLogins(agent string) error {
	ls := Logins(agent)
	slices.SortStableFunc(ls, func(a, b Login) int {
		switch {
		case a.Active == b.Active:
			return 0
		case a.Active:
			return 1
		}
		return -1
	})
	var errs []error
	for _, l := range ls {
		if err := ForgetLogin(agent, l.User); err != nil {
			errs = append(errs, err)
		}
	}
	ForgetAccounts()
	return errors.Join(errs...)
}

// forgetPluginAccounts signs every account of the plugin's provider out:
// the ones magpie signed in to through it from plugin-auth.json, and the
// agent's own (a CLI's sign-in the plugin reads) hidden.
func forgetPluginAccounts(pp plugin.Provider) error {
	agent := pluginAgent(pp)
	var errs []error
	keys, users := map[string]bool{}, map[string]bool{}
	var owners []string
	for _, l := range pluginLogins(pp) {
		if l.Own {
			owners = append(owners, l.User)
			continue
		}
		keys[l.acct.Key], users[strings.ToLower(l.User)] = true, true
	}
	own := len(owners) > 0
	// the agent's own sign-in first, while the list still has every
	// account: hidden, as each account's Remove hides it
	for _, u := range owners {
		if err := forgetPluginLogin(pp, u); err != nil {
			errs = append(errs, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if !own {
		// every sign-in kept under the provider's id, listed or not
		if err := plugin.SignOut(ctx, pp.ID, ""); err != nil {
			errs = append(errs, err)
		}
	} else {
		for k := range keys {
			if err := plugin.SignOut(ctx, pp.ID, k); err != nil {
				errs = append(errs, err)
			}
		}
	}
	loginsMu.Lock()
	ls := readLogins()
	n := len(ls)
	ls = slices.DeleteFunc(ls, func(l savedLogin) bool {
		return l.Agent == agent && (!own || keys[l.Home]) && !l.own()
	})
	if len(ls) != n {
		if err := writeLogins(ls); err != nil {
			errs = append(errs, err)
		}
	}
	loginsMu.Unlock()
	if PluginServes(pp.ID) {
		// moving back would bring the accounts forgotten back from the
		// backup the move set aside
		mv := movers[pp.ID]
		err := setMigration(pp.ID, func(m *Migration) {
			m.Accounts = slices.DeleteFunc(m.Accounts, func(a movedAccount) bool { return !a.Own && (!own || keys[a.Key]) })
			m.Backup = slices.DeleteFunc(m.Backup, func(b savedLogin) bool {
				return mv != nil && slices.Contains(mv.agents, b.Agent) && !b.own() && (!own || users[strings.ToLower(b.User)])
			})
		})
		if err != nil {
			errs = append(errs, err)
		}
	}
	ForgetAccounts()
	return errors.Join(errs...)
}
