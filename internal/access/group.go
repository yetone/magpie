package access

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/settings"
)

// MaxGroupName is how long a key group's name may be, in characters.
const MaxGroupName = 60

// groupShared are the actions whose setting the keys of a group share
// (Key.Group): what a key may use and how its requests go. The rest stay
// each key's own: its name, value and switch, its grants (read-only,
// management, Memory, Library, issuing), its order, and resetting what
// it has used, as each key counts its own usage.
var groupShared = map[string]bool{
	"limit-key": true, "models-key": true, "aliases-key": true, "accounts-key": true,
	"mcp-key": true, "quotas-key": true, "kinds-key": true, "concurrency-key": true,
	"sessions-key": true, "skydive-key": true, "tier-key": true, "efforts-key": true,
	"routing-key": true, "redact-key": true,
}

// GroupShared says whether action's setting is shared by the keys of a
// group (groupShared), so that making it on one key makes it on each.
func GroupShared(action string) bool { return groupShared[action] }

// CleanGroup reads a key group's name: trimmed, "" for none, at most
// MaxGroupName characters, and nothing a list or a terminal would show
// wrong.
func CleanGroup(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxGroupName {
		return "", errors.New("Use a group name of at most 60 characters")
	}
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || r == utf8.RuneError }) {
		return "", errors.New("A group name can't have control characters")
	}
	return name, nil
}

// groupRefusal is why k can't be in a key group, "" when it can: the
// sharing key is given to magpie's own agents, whose settings are set
// apart; a read-only key or the Browser extension's uses no model; an
// issued key is held to what its issuer gave it.
func groupRefusal(k Key, defaultKey bool) string {
	switch {
	case defaultKey:
		return "The sharing key is the one magpie gives agents that reach it from elsewhere, so it can't be in a group: add a key of its own for that"
	case k.Browser || k.ReadOnly:
		return "A read-only key, or the Magpie Browser extension's, uses no model, so it can't be in a group"
	case k.Issuer != "" || !k.Expires.IsZero():
		return "An issued key keeps what its issuer gave it, so it can't be in a group"
	}
	return ""
}

// shareGroup gives every other key of keys[from]'s group keys[from]'s
// shared settings (groupShared). Each keeps its own count: a limit it
// already had in the same window keeps when it began, or was last reset,
// as limit-key keeps one changed in place; a new one starts as a new
// limit does. A key that can't be in a group (one made the sharing key
// since) is left as it is, and gives its group nothing.
func shareGroup(keys []Key, from int, now time.Time) {
	src := keys[from]
	lanID := settings.Shared().LANKeyID
	if src.Group == "" || groupRefusal(src, src.LAN || src.ID == lanID) != "" {
		return
	}
	for j := range keys {
		k := &keys[j]
		if j == from || k.Group != src.Group || groupRefusal(*k, k.LAN || k.ID == lanID) != "" {
			continue
		}
		old := k.limitList()
		ls := src.limitList()
		for n := range ls {
			var prev *Limit
			if m := slices.IndexFunc(old, func(o Limit) bool { return o.sameLimit(&ls[n]) }); m >= 0 {
				prev = &old[m]
			}
			ls[n].Models = slices.Clone(ls[n].Models)
			if ls[n].Monthly != nil {
				m := *ls[n].Monthly
				ls[n].Monthly = &m
			}
			ls[n].Since = sinceOf(prev, &ls[n], now)
		}
		k.setLimits(ls)
		k.Models = slices.Clone(src.Models)
		k.Aliases = maps.Clone(src.Aliases)
		k.Accounts = slices.Clone(src.Accounts)
		k.MCP = slices.Clone(src.MCP)
		k.Quotas = src.Quotas
		k.Kinds = src.Kinds
		k.MaxConcurrency = src.MaxConcurrency
		k.NoQueue = src.NoQueue
		k.MaxSessions = src.MaxSessions
		k.SkydiveMinutes = src.SkydiveMinutes
		k.ServiceTier = src.ServiceTier
		k.EffortMin, k.EffortMax = src.EffortMin, src.EffortMax
		k.Redact = src.Redact
		k.Routing = src.Routing
	}
}

// groupSource is the key of group g, other than the key except, that a
// key joining g takes its settings from: one that can be in a group, -1
// for none (a new group).
func groupSource(keys []Key, g, except string) int {
	if g == "" {
		return -1
	}
	lanID := settings.Shared().LANKeyID
	return slices.IndexFunc(keys, func(k Key) bool {
		return k.ID != except && k.Group == g && groupRefusal(k, k.LAN || k.ID == lanID) == ""
	})
}
