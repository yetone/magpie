package provider

// askedOnly are the plugin providers (by the plugin's own id) of a vendor
// known to ban an account it sees used outside its own apps: Google's
// Antigravity, through agy-cli, agy-tui and the withdrawn Antigravity
// plugin. Such an account acts only when the user asks it to or a request
// is routed to it, never on magpie's own: Google banned an account that
// had only been added in magpie, with no model of it wired to any agent
// (🙌DPRK🙌 on Discord, 12-03), and others after (ErEbus). So magpie
// reads none of its usage on its own (usageWithheld) and puts none of its
// search APIs on the web search's list by itself (AdoptSignedInSearch).
//
// The list is short and named on purpose. WorkBuddy's accounts were
// banned after requests through other agents, not for being idle, and
// its daily check-in is the user's to turn on; Claude's accounts are no
// plugin's. Each one added here costs its users the models its vendor
// adds until they fetch the list.
var askedOnly = map[string]bool{agyCLIID: true, "agy-tui": true, "antigravity": true}

// AskedOnly says the plugin provider id acts only when asked (askedOnly).
func AskedOnly(id string) bool { return askedOnly[id] }
