package access

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// CleanAccounts is a key's account list as kept (#905): each entry
// "<provider>/<account>", an account named by its stable id — or by the
// name it is shown by, resolved to that id, so the command line reads
// while the list keeps what a rename doesn't move — and a key by its
// fingerprint; trimmed, told apart in lower case as accounts are, each
// once, in the order given. Every account the entry names must be one
// its provider has now, so a typo can't quietly hold a key to nothing;
// one gone later — a key rotated, an account signed out — is kept as it
// is, matching nothing.
//
// An entry "<provider>/!<account>" keeps that account out instead
// (LeiWang_2000 on X): the key may use every other account, those signed
// in later too. An account is never both kept out and named.
//
// An entry "@<group>" uses an account group's accounts, and "!@<group>"
// keeps them out (AccountGroup, LeiWang_2000 on X): the group named by
// its id or name, kept by its id, so a group renamed or changed is the
// key's as it is then.
func CleanAccounts(in []string) ([]string, error) {
	var cleaned []string
	var groups []AccountGroup
	groupsRead := false
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if rest, _ := strings.CutPrefix(a, ExcludeMark); strings.HasPrefix(rest, GroupMark) {
			if !groupsRead {
				var err error
				if groups, err = loadGroups(); err != nil {
					return nil, err
				}
				groupsRead = true
			}
			kept, err := cleanGroupEntry(groups, a)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(cleaned, func(o string) bool { return strings.EqualFold(o, kept) }) {
				cleaned = append(cleaned, kept)
			}
			continue
		}
		pid, ref, ok := strings.Cut(a, "/")
		if !ok || pid == "" || ref == "" {
			return nil, errors.New("A key's account is <provider>/<account> or <provider>/<key id>, like codex/me@example.com: " + a)
		}
		if len(a) > 300 {
			return nil, errors.New("A key's account is at most 300 characters")
		}
		// a Remote magpie's own account, "<remote>/<its provider>/<id>"
		// (equinox0253 on Discord): resolved against what the remote
		// lists, the mark before its id
		var kept string
		if rpid, rref, remote := strings.Cut(ref, "/"); remote {
			rref, excl := strings.CutPrefix(strings.TrimSpace(rref), ExcludeMark)
			if rpid = strings.TrimSpace(rpid); rpid == "" || strings.TrimSpace(rref) == "" || strings.Contains(rref, "/") {
				return nil, errors.New("A Remote magpie's account is <remote>/<provider>/<account>, like office/codex/me@example.com: " + a)
			}
			var err error
			if kept, err = provider.ResolveRemoteAccount(pid, rpid, strings.TrimSpace(rref)); err != nil {
				return nil, err
			}
			if excl {
				p, r := cutEntry(kept)
				kept = p + "/" + ExcludeMark + r
			}
		} else {
			ref, excl := strings.CutPrefix(ref, ExcludeMark)
			if ref = strings.TrimSpace(ref); ref == "" {
				return nil, errors.New("A key's account is <provider>/<account> or <provider>/<key id>, like codex/me@example.com: " + a)
			}
			var err error
			if kept, err = provider.ResolveAccount(pid, ref); err != nil {
				return nil, err
			}
			if excl {
				p, r, _ := strings.Cut(kept, "/")
				kept = p + "/" + ExcludeMark + r
			}
		}
		if !slices.ContainsFunc(cleaned, func(o string) bool { return strings.EqualFold(o, kept) }) {
			cleaned = append(cleaned, kept)
		}
	}
	out := cleaned
	for _, a := range out {
		if p, r, ok := excludedEntry(a); ok && slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, p+"/"+r) }) {
			return nil, errors.New("A key's account is either used or kept out, not both: " + p + "/" + r)
		}
		if id, kept, ok := groupEntry(a); ok && kept && slices.Contains(out, GroupMark+id) {
			name := id
			if i := findGroup(groups, id); i >= 0 {
				name = groups[i].Name
			}
			return nil, errors.New("An account group is either used or kept out, not both: " + name)
		}
	}
	if len(out) > 500 {
		return nil, errors.New("A key can list at most 500 accounts")
	}
	return out, nil
}

// ExcludeMark starts an entry's account to keep the key off it:
// "<provider>/!<ref>" (LeiWang_2000 on X). A magpie older than the mark
// reads it as an account no provider has, which holds the key to none of
// that provider's: it fails closed.
const ExcludeMark = "!"

// excludedEntry is the provider and account of an entry that keeps an
// account out, "<provider>/!<ref>".
func excludedEntry(a string) (pid, ref string, ok bool) {
	pid, ref = cutEntry(a)
	if ref, ok = strings.CutPrefix(ref, ExcludeMark); pid == "" || !ok || ref == "" {
		return "", "", false
	}
	return pid, ref, true
}

// cutEntry is an account entry's provider and account, cut at its last
// "/": "codex/<id>" is codex's, and a Remote magpie's own account,
// "office/codex/<id>" (equinox0253 on Discord), is the provider
// "office/codex"'s, which no candidate of this magpie is: the entry
// holds what the remote serves, by the hold this magpie passes on to it
// (RemoteHeld), never which of this magpie's keys for the remote serves.
// An account's id is a hash, a key's fingerprint, never with a "/". No
// "/" is no provider: "", a.
func cutEntry(a string) (pid, ref string) {
	a = strings.TrimSpace(a)
	i := strings.LastIndex(a, "/")
	if i < 0 {
		return "", a
	}
	return a[:i], a[i+1:]
}

// Excluded says the entry keeps an account out, "<provider>/!<ref>".
func Excluded(a string) bool {
	_, _, ok := excludedEntry(a)
	return ok
}

// picksAccounts says some entry names an account to use, not only ones
// kept out.
func picksAccounts(accounts []string) bool {
	return slices.ContainsFunc(accounts, func(a string) bool { return !Excluded(a) })
}

// AllowsAccount says the provider pid's account or key ref is among the
// key's accounts — "<provider>/<ref>", told apart in lower case, as
// accounts are. The list holds a key to some accounts **of the providers
// it names**: a provider it names no account of, the key uses as it
// always did, its every account and key. Any, for a key that lists none.
// An account the list keeps out ("<provider>/!<ref>") is never one, and
// keeps the key off no other: every account its provider signs in later
// is one the key may use.
func (who Identity) AllowsAccount(pid, ref string) bool {
	if len(who.Accounts) == 0 {
		return true
	}
	if slices.Contains(who.Accounts, heldToNothing) {
		return false // an account group gone, or with no account (expandGroups)
	}
	pid = strings.ToLower(strings.TrimSpace(pid))
	ref = strings.ToLower(strings.TrimSpace(ref))
	key := pid + "/" + ref
	named, used := false, false
	for _, a := range who.Accounts {
		a = strings.ToLower(strings.TrimSpace(a))
		if p, r, ok := excludedEntry(a); ok {
			if p == pid && r == ref && ref != "" {
				return false
			}
			continue
		}
		if a == key {
			used = true
		} else if p, _ := cutEntry(a); p != "" && p == pid {
			named = true
		}
	}
	return used || !named
}

// heldToNone is the account an entry "<provider>/<heldToNone>" names: none
// a provider has, so the list names the provider and allows none of it.
const heldToNone = "\x00"

// NoneOf is the entry that names provider pid and none of its accounts:
// given to HeldToAgent it keeps a request off the provider altogether (the
// gateway's barredHold, a provider kept to other agents).
func NoneOf(pid string) string { return pid + "/" + heldToNone }

// IsNone is whether an entry names a provider and none of its accounts
// (NoneOf).
func IsNone(entry string) bool { return strings.HasSuffix(entry, "/"+heldToNone) }

// Bars is whether who is held to none of provider pid (NoneOf): one with
// no account and no key to hold (a local ollama) is asked this in place
// of AllowsAccount, where a list naming it holds nothing else of it.
func (who Identity) Bars(pid string) bool {
	return slices.ContainsFunc(who.Accounts, func(a string) bool { return strings.EqualFold(a, NoneOf(pid)) })
}

// HeldToGroup is who held to a routing group's accounts too (accounts,
// a Group's Accounts, in the key's form): a provider the group names is
// used only on the accounts the group names that the key may use as well,
// none when the two share none, never one either leaves out; a provider
// only the key names, on the key's; one neither names, on every account
// it has. Group is set to the group's name, for the error to say whose
// accounts held the request. A group naming no account is who as it is.
// Everything that holds a request to its key's accounts
// (AllowsAccount) holds it to the group's then, by the one rule.
func (who Identity) HeldToGroup(group string, accounts []string) Identity {
	if out, ok := who.heldTo(accounts); ok {
		out.Group, out.agentOnly = group, false
		if who.agentSet {
			// the group holds the request without its agent's choice too
			kept, _ := Identity{Accounts: who.keyAccounts}.heldTo(accounts)
			out.keyAccounts = kept.Accounts
		}
		return out
	}
	return who
}

// HeldToAgent is who held to the accounts agent was set to use (accounts,
// "<provider>/<ref>", one a provider), by HeldToGroup's rule: a provider
// one names is used on that account or key alone, while it is one the
// caller's key may use as well; every other provider as before. Agent is
// set, for the error to say whose choice held the request.
func (who Identity) HeldToAgent(agent string, accounts []string) Identity {
	if out, ok := who.heldTo(accounts); ok {
		out.Agent, out.agentOnly = agent, len(who.Accounts) == 0 || who.agentOnly
		if !who.agentSet {
			out.keyAccounts, out.agentSet = who.Accounts, true
		}
		return out
	}
	return who
}

// HeldByRemote is who held as well to the accounts another magpie's key
// is held to on this magpie's (equinox0253 on Discord: B lets a gateway
// key of its own use one of A's ChatGPT accounts, and passes the hold on
// with each request it sends A). entries are "<provider>/<ref>" to use,
// or "<provider>/!<ref>" to keep out, this magpie's providers and
// accounts. It only ever narrows: an account to use is one who may use
// already, by HeldToGroup's rule (none of a provider when none of those
// named is), and one kept out is kept out on top of who's own. An entry
// with no provider is passed over, and so is every one past the 500th.
func (who Identity) HeldByRemote(entries []string) Identity {
	var use, out []string
	for i, a := range entries {
		if i >= 500 {
			break
		}
		a = strings.TrimSpace(a)
		if pid, ref := cutEntry(a); pid == "" || ref == "" || len(a) > 300 {
			continue
		}
		if Excluded(a) {
			out = append(out, a)
		} else {
			use = append(use, a)
		}
	}
	if len(use) == 0 && len(out) == 0 {
		return who
	}
	if len(use) > 0 {
		held, _ := who.heldTo(use)
		who.Accounts = held.Accounts
	}
	who.Accounts = slices.Clone(who.Accounts)
	for _, a := range out {
		if !slices.ContainsFunc(who.Accounts, func(o string) bool { return strings.EqualFold(o, a) }) {
			who.Accounts = append(who.Accounts, a)
		}
	}
	who.agentOnly = false
	return who
}

// RemoteHeld is the entries of who's accounts that name provider pid's
// own accounts on the Remote magpie pid ("<pid>/<provider>/<ref>", and
// "<pid>/<provider>/!<ref>" kept out), each as that magpie's own
// ("<provider>/<ref>"), for the hold passed on with a request to it
// (HeldByRemote there). A provider of the remote held to none of its
// accounts is "<provider>/-", an account no magpie has. False when who's
// accounts name none of the remote's.
func (who Identity) RemoteHeld(pid string) ([]string, bool) {
	var out []string
	head := strings.ToLower(strings.TrimSpace(pid)) + "/"
	for _, a := range who.Accounts {
		a = strings.TrimSpace(a)
		if len(a) <= len(head) || !strings.EqualFold(a[:len(head)], head) {
			continue
		}
		rest := a[len(head):]
		p, ref := cutEntry(rest)
		if p == "" || ref == "" {
			continue // the remote's own key on this magpie, "<pid>/<fingerprint>"
		}
		if ref == heldToNone {
			rest = p + "/-"
		}
		out = append(out, rest)
	}
	return out, len(out) > 0
}

// AgentOnly says every account who is held to is the one its agent was
// set to use (HeldToAgent), none a gateway key's or a routing group's.
func (who Identity) AgentOnly() bool { return who.agentOnly }

// AsJudged is who marked as held already to all that an ask of magpie's own
// is, for one sent in a context of its own, which tells nothing of the
// request it is made for: judged from there it would be held as one made
// for no request.
func (who Identity) AsJudged() Identity {
	who.judged = true
	return who
}

// Judged says who was marked by AsJudged.
func (who Identity) Judged() bool { return who.judged }

// FromElsewhere is who marked as an agent's that doesn't connect to magpie
// directly on this computer, for an ask of magpie's own made for its
// request in a context of its own (AsJudged's): what it says is that
// agent's still, and a provider that works in a folder here isn't asked
// (provider.StaysHere).
func (who Identity) FromElsewhere() Identity {
	who.elsewhere = true
	return who
}

// Elsewhere says who was marked by FromElsewhere.
func (who Identity) Elsewhere() bool { return who.elsewhere }

// BeforeAgent is who without the accounts its agent was set to use
// (HeldToAgent): what its gateway key, and a routing group, hold it to.
// The agent's choice says which account serves its requests, never what
// the key is: what it is told of this magpie's quotas, usage and limit,
// and the models listed to it (#8635: an unrestricted key read 403
// gateway_key_held on /v1/magpie/quotas from Claude Code set to one key
// of a relay). who itself when no agent's choice holds it.
func (who Identity) BeforeAgent() Identity {
	if !who.agentSet {
		return who
	}
	who.Accounts, who.Agent, who.agentOnly = who.keyAccounts, "", false
	who.keyAccounts, who.agentSet = nil, false
	return who
}

// KeyHeld is Restricted less the accounts an agent was set to use: a key
// or a group holds who to some models or accounts. A request held by its
// agent's accounts alone is routed as one held to none, those accounts
// aside (the gateway's keyHolds).
func (who Identity) KeyHeld() bool {
	return who.BeforeAgent().Restricted()
}

// NamesProvider says who's accounts name some account of provider pid.
func (who Identity) NamesProvider(pid string) bool {
	for _, a := range who.Accounts {
		if p, _ := cutEntry(a); p != "" && strings.EqualFold(p, pid) {
			return true
		}
	}
	return false
}

// heldTo is HeldToGroup's and HeldToAgent's rule, false when accounts
// names none.
func (who Identity) heldTo(accounts []string) (Identity, bool) {
	named := map[string][]string{} // a provider the group names, in lower case: its entries as written
	var order []string
	for _, a := range accounts {
		a = strings.TrimSpace(a)
		pid, ref := cutEntry(a)
		if pid = strings.ToLower(pid); pid == "" || ref == "" {
			continue
		}
		if _, seen := named[pid]; !seen {
			order = append(order, pid)
		}
		named[pid] = append(named[pid], a)
	}
	if len(order) == 0 {
		return who, false
	}
	var out []string
	for _, a := range who.Accounts {
		if pid, _ := cutEntry(a); named[strings.ToLower(pid)] == nil {
			out = append(out, a)
		}
	}
	for _, pid := range order {
		some := false
		for _, a := range named[pid] {
			_, ref := cutEntry(a)
			if who.AllowsAccount(pid, ref) && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, a) }) {
				out, some = append(out, a), true
			}
		}
		if !some {
			out = append(out, pid+"/"+heldToNone)
		}
	}
	who.Accounts = out
	return who, true
}

// AccountsShown is a key's accounts as words say them: those it may use
// by names[entry] (provider.AccountNames), else the entry itself, and
// those it keeps out as "every account but …" (LeiWang_2000 on X).
func AccountsShown(names map[string]string, accounts []string) string {
	var used, out []string
	var groups map[string]string
	for _, a := range accounts {
		if id, kept, ok := groupEntry(a); ok {
			if groups == nil {
				groups = GroupNames()
			}
			g := "group " + cmp.Or(groups[GroupMark+id], GroupMark+id)
			if kept {
				out = append(out, g)
			} else {
				used = append(used, g)
			}
			continue
		}
		if p, r, ok := excludedEntry(a); ok {
			out = append(out, cmp.Or(names[p+"/"+r], p+"/"+r))
		} else {
			used = append(used, cmp.Or(names[a], a))
		}
	}
	var parts []string
	if len(used) > 0 {
		parts = append(parts, strings.Join(used, ", "))
	}
	if len(out) > 0 {
		parts = append(parts, "every account but "+strings.Join(out, ", "))
	}
	return strings.Join(parts, "; ")
}

// ShownAccounts is who's accounts as a message lists them: the entries
// HeldToGroup adds to name a provider with none of its accounts left out.
// An account kept out stays "<provider>/!<ref>".
func (who Identity) ShownAccounts() []string {
	return slices.DeleteFunc(slices.Clone(who.Accounts), func(a string) bool { return strings.HasSuffix(a, "/"+heldToNone) || a == heldToNothing })
}

// ReplaceAccount moves every key's account list from one of provider
// pid's keys to the fingerprint it has now (#1869: the key's value
// replaced in place), so a key held to it is held to it still. It
// returns how many keys it moved.
func ReplaceAccount(pid, was, now string) (int, error) {
	if was == now {
		return 0, nil
	}
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil {
		return 0, err
	}
	old := strings.ToLower(pid + "/" + was)
	oldOut := strings.ToLower(pid + "/" + ExcludeMark + was)
	moved := 0
	for i := range keys {
		for j, a := range keys[i].Accounts {
			switch strings.ToLower(strings.TrimSpace(a)) {
			case old:
				keys[i].Accounts[j] = pid + "/" + now
				moved++
			case oldOut:
				keys[i].Accounts[j] = pid + "/" + ExcludeMark + now
				moved++
			}
		}
	}
	// and in the account groups, which keys name (LeiWang_2000 on X)
	gs, err := loadGroups()
	if err != nil {
		return 0, err
	}
	inGroups := 0
	for i := range gs {
		for j, a := range gs[i].Accounts {
			if strings.ToLower(strings.TrimSpace(a)) == old {
				gs[i].Accounts[j] = pid + "/" + now
				inGroups++
			}
		}
	}
	if inGroups > 0 {
		if err := saveGroups(gs); err != nil {
			return 0, err
		}
	}
	if moved == 0 {
		return inGroups, nil
	}
	return moved + inGroups, save(keys)
}
