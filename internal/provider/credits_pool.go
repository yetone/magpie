package provider

// One ChatGPT workspace's credits read through several of its seats: five
// Team seats of one workspace signed in, two of them each telling its
// 16,723.7 credits, and the Usage page's strip saying 33,447.4.
// /wham/usage tells a seat what the workspace has left, not a share of the
// seat's own, while the five hours and the week are each seat's. So the
// seats stay a card each, and CreditsPool says which of them tell one
// balance, for a sum to count it once. Unlike a key's SharedBalance it
// needs no history to go by: the sign-in says its workspace.

import (
	"encoding/json"
	"slices"
	"strings"
)

// codexCreditsPools are the ChatGPT accounts (lower-cased) whose workspace
// (codexAccountID) another account of magpie's is in too, each with the
// name of the first of them. The workspace's id itself is told no one. An
// account whose sign-in doesn't say its workspace is in none.
func codexCreditsPools() map[string]string {
	of, first, n := map[string]string{}, map[string]string{}, map[string]int{}
	for _, l := range sharedLogins() {
		if l.Agent != "codex" {
			continue
		}
		var a codexAuth
		if json.Unmarshal(l.Auth, &a) != nil {
			continue
		}
		id, user := codexAccountID(a), strings.ToLower(l.User)
		if id == "" || of[user] != "" {
			continue
		}
		of[user] = id
		if n[id]++; n[id] == 1 {
			first[id] = l.User
		}
	}
	out := map[string]string{}
	for user, id := range of {
		if n[id] > 1 {
			out[user] = first[id]
		}
	}
	return out
}

// setCreditsPools sets CreditsPool on this computer's ChatGPT cards that
// tell a balance, in place: qs is a copy of the caller's. A remote
// magpie's card keeps what that magpie said.
func setCreditsPools(qs []SubscriptionQuota) {
	tells := func(q SubscriptionQuota) bool { return q.Provider == "codex" && q.From == "" && q.Balance != "" }
	if !slices.ContainsFunc(qs, tells) {
		return
	}
	pools := codexCreditsPools()
	for i, q := range qs {
		if tells(q) {
			qs[i].CreditsPool = pools[strings.ToLower(q.User)]
		}
	}
}
