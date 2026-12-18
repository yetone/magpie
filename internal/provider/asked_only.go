package provider

import (
	"maps"
	"slices"
)

// askedOnly are the plugin providers (by the plugin's own id) of a vendor
// known to ban an account it sees used outside its own apps: Google's
// Antigravity, through agy-cli, agy-tui and the withdrawn Antigravity
// plugin. Such an account acts only when the user asks it to or a request
// is routed to it, never on magpie's own: Google banned an account that
// had only been added in magpie, with no model of it wired to any agent
// (🙌DPRK🙌 on Discord, 12-03), and others after (ErEbus). So magpie
// reads none of its usage on its own (usageWithheld) but the account agy
// is signed in to, the one the user runs agy on, through agy's read-only
// `agy usage` (agy_auto_read.go), puts none of its
// search APIs on the web search's list by itself (AdoptSignedInSearch),
// and asks its models only on a sign-in to it or the user's Fetch: never
// at start, in the hourly listing, after a plugin's update or for a
// request (plugin.ListingAskedOnly, newDue). Its list is the one it told
// last until then, but for a plugin that says it makes its list of what
// it keeps (provider.localModels): magpie's own listings ask it that list,
// offline, so an update's new capabilities are seen (#10574).
//
// The list is short and named on purpose. WorkBuddy's accounts were
// banned after requests through other agents, not for being idle, and
// its daily check-in is the user's to turn on; Claude's accounts are no
// plugin's. Each one added here costs its users the models its vendor
// adds until they fetch the list.
var askedOnly = map[string]bool{agyCLIID: true, "agy-tui": true, "antigravity": true}

// AskedOnly says the plugin provider id acts only when asked (askedOnly).
func AskedOnly(id string) bool { return askedOnly[id] }

// askedOnlyIDs is askedOnly's ids, sorted, for plugin.ListingAskedOnly.
func askedOnlyIDs() []string { return slices.Sorted(maps.Keys(askedOnly)) }
