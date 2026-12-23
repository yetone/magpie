package provider

import (
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// Which of a Remote magpie's cards are shown, and which of several copies
// of one account's card (X on 0.1.3678: three magpies each other's Remote,
// A → B → C → A, and A's "only one local model" Remote still told Kiro and
// Codex, by remote-B/kiro and remote-B/remote-C/remote-A/remote-B/…/kiro,
// the same account at different hours).
//
//   - A card is shown for a Remote only when the Remote is enabled for a
//     model of the provider the card is of (remoteCardWanted): the
//     card's id is the provider path of one of those models' ids, or a
//     parent of it, whole parts only (provider/model, as that remote lists
//     them; relay/strata enabled does not tell relay/kiro).
//   - A card whose way names a magpie twice, or this one and another, is
//     no card (catalog.Loops): it isn't kept (keepRemoteCards) nor told.
//   - One account's copies are one card, the newest complete reading
//     (oneCardPerAccount), whatever the way each came by.

// remoteCardWanted says whether a card of provider id (as the remote p
// tells it: "kiro", "remote-C/kiro") is of a provider p is enabled for.
// It is unknown, and so wanted, while p's list isn't read, or a model of
// it is listed with no provider before its name; and all are wanted when p
// is set to serve no model (Select none), which still reads usage.
func remoteCardWanted(p Provider) func(id string) bool {
	return remoteCardScope(p).wanted
}

// cardScope is which of a Remote magpie's cards are shown here (wanted),
// and the ids there of the routing groups it is enabled for whose
// members' providers it didn't tell (untold).
type cardScope struct {
	wanted func(id string) bool
	untold []string
}

// remoteCardScope is remoteCardWanted with the groups it couldn't place.
// A routing group of p's that p is enabled for wants the cards of its
// members' providers, as p's list names them (magpie_cards, huige545 on
// X: ticked for group/astra and zhipu/*, the Codex accounts astra routes
// to showed nowhere here). A magpie before that field doesn't say, and
// such a group wants no card: which providers it reaches is unknown, and
// a card shown for it might be one the key never reaches.
func remoteCardScope(p Provider) cardScope {
	all := cardScope{wanted: func(string) bool { return true }}
	// Select none serves no model, "while its balance and usage are still
	// read and shown" (Provider.NoModels): a Remote kept for its quotas
	// alone tells every card it has (a user on X, 0.1.3929)
	if p.ServesNone() {
		return all
	}
	// only the user's picks narrow the cards. With none picked, what is
	// exposed is whatever the remote lists, and a provider the remote set to
	// usage only lists no model, so its cards would be dropped (fcooji on X,
	// 0.1.3959: Claude Code usage only there, its usage gone here)
	if !p.picking() {
		return all
	}
	ms := p.Exposed()
	if len(ms) == 0 {
		return all
	}
	var ids, paths, untold []string
	for _, m := range ms {
		switch {
		case !remoteGroupModel(m):
			ids = append(ids, m.ID)
		case m.CardsTold:
			paths = append(paths, m.Cards...)
		default:
			untold = append(untold, m.ID)
		}
	}
	return cardScope{wanted: cardWantedFor(ids, paths...), untold: untold}
}

// remoteGroupModel is whether m, a model of a Remote magpie's list, is
// one of its routing groups: its list says so (magpie_by, or the members'
// providers it tells), or, from a magpie before magpie_by, its id is a
// group's.
func remoteGroupModel(m catalog.Model) bool {
	return m.By == catalog.ByGroup || m.CardsTold || strings.HasPrefix(m.ID, GroupPrefix) || strings.HasPrefix(m.ID, AutoPrefix)
}

// cardWantedFor is remoteCardWanted for the enabled model ids as the remote
// lists them: a model's provider path is its id less the last part
// ("relay/strata/m" is of relay/strata). A card is wanted when its id is
// such a path or one of its parents, whole parts only: relay/strata
// enabled tells relay/strata and relay, never relay/kiro or relay/strat.
// A model with no provider before its name leaves it unknown, so wanted.
// paths are provider paths wanted as they are (a routing group's
// members', magpie_cards), with their parents.
func cardWantedFor(ids []string, paths ...string) func(id string) bool {
	want := map[string]bool{}
	add := func(path string) {
		for {
			want[path] = true
			j := strings.LastIndex(path, "/")
			if j < 0 {
				break
			}
			path = path[:j]
		}
	}
	for _, mid := range ids {
		i := strings.LastIndex(mid, "/")
		if i <= 0 {
			return func(string) bool { return true }
		}
		add(mid[:i])
	}
	for _, path := range paths {
		if path != "" {
			add(path)
		}
	}
	return func(id string) bool { return want[id] }
}

// GroupCards is what this magpie's list tells another magpie of the
// routing group e (magpie_cards): the provider paths here of the quota
// cards of its members, as this magpie's cards go by (CachedCards):
// a provider's id, or for a member on a Remote magpie here, that one's id
// and the provider path there ("office/codex"); and whether it is told
// at all. A member whose providers aren't known here (a group of a Remote
// magpie too old to tell them) adds none. membersOf finds a group's
// members by its id (FindGroup's).
func GroupCards(e Entry, membersOf func(string) []Member) ([]string, bool) {
	var out []string
	switch {
	case e.Group != "":
		out = []string{}
		if membersOf == nil {
			return out, true
		}
		for _, m := range membersOf(e.ID) {
			for _, c := range memberCards(m.Provider, m.Model) {
				if !slices.Contains(out, c) {
					out = append(out, c)
				}
			}
		}
	case e.Provider != nil && e.Provider.IsRemoteMagpie() && e.CardsTold:
		// a Remote magpie's group, passed on down a chain of magpies
		out = make([]string, 0, len(e.Cards))
		for _, c := range e.Cards {
			out = append(out, e.Provider.ID+"/"+c)
		}
	default:
		return nil, false
	}
	return out, true
}

// memberCards is the card paths of a routing group's member, model of p.
func memberCards(p Provider, model string) []string {
	if !p.IsRemoteMagpie() {
		return []string{p.ID}
	}
	if strings.HasPrefix(model, GroupPrefix) || strings.HasPrefix(model, AutoPrefix) {
		// one of that magpie's own groups: what its list told of it
		e, ok := EntryOf(p.ID + "/" + model)
		if !ok || !e.CardsTold {
			return nil
		}
		out := make([]string, 0, len(e.Cards))
		for _, c := range e.Cards {
			out = append(out, p.ID+"/"+c)
		}
		return out
	}
	if c := RemoteCardOf(p, model); c != "" {
		return []string{c}
	}
	return nil
}

// RemoteCardOf is the id here of the cards of the remote's provider that
// serves model, a model the Remote magpie p serves as p lists it
// ("codex/gpt-6"): p's id, a slash and the model's provider path there
// ("office/codex"), as namedRemoteCards names them. A card at a parent of
// it ("office/relay" for "relay/strata/m") is cardWantedFor's too, so the
// Routing page's groups look there next (baranwang on X: a group's member
// served by a Remote magpie showed none of the remote's quotas). "" for
// another provider, or a model with no provider before its name there (a
// routing group of the remote's, its members on several of them).
func RemoteCardOf(p Provider, model string) string {
	i := strings.LastIndex(model, "/")
	if !p.IsRemoteMagpie() || i <= 0 || strings.HasPrefix(model, GroupPrefix) {
		return ""
	}
	return p.ID + "/" + model[:i]
}

// withoutLoops is cards less those whose way comes back to this magpie.
func withoutLoops(cards []SubscriptionQuota) []SubscriptionQuota {
	if !slices.ContainsFunc(cards, func(q SubscriptionQuota) bool { return catalog.Loops(q.Via) }) {
		return cards
	}
	out := make([]SubscriptionQuota, 0, len(cards))
	for _, q := range cards {
		if !catalog.Loops(q.Via) {
			out = append(out, q)
		}
	}
	return out
}

// cardAccountKey is what one account's copies share, whatever the way they
// came by; "" for a card that is no account's (a remote's own stand-in,
// a gateway key's limit, a key).
func cardAccountKey(q SubscriptionQuota) string {
	// a key's User is its name, which two keys may share
	if q.GatewayKey != nil || q.Provider == "" || q.Kind != "subscription" {
		return ""
	}
	leaf := q.Provider[strings.LastIndex(q.Provider, "/")+1:]
	if q.User != "" {
		return q.Kind + "\x00" + leaf + "\x00" + strings.ToLower(strings.TrimSpace(q.User))
	}
	// a key has no one's name: two keys of one name stay two cards
	return ""
}

func cardComplete(q SubscriptionQuota) bool {
	return q.Error == "" && (len(q.Windows) > 0 || q.Balance != "")
}

func cardReadAt(q SubscriptionQuota) time.Time {
	switch {
	case q.ReadAt != nil:
		return *q.ReadAt
	case q.AsOf != nil:
		return *q.AsOf
	case q.From == "":
		// this computer's own, with no time said, is just read
		return time.Now()
	}
	return time.Time{}
}

// newerCard says whether a is to be shown in place of b, copies of one
// account: a complete reading over an incomplete one, the later read,
// then the shorter way.
func newerCard(a, b SubscriptionQuota) bool {
	if ca, cb := cardComplete(a), cardComplete(b); ca != cb {
		return ca
	}
	if ta, tb := cardReadAt(a), cardReadAt(b); !ta.Equal(tb) {
		return ta.After(tb)
	}
	return len(a.Via) < len(b.Via)
}

// oneCardPerAccount is cards with one card of each account: the newest
// complete reading of its copies, in the place of the first copy.
func oneCardPerAccount(cards []SubscriptionQuota) []SubscriptionQuota {
	best := map[string]int{}
	drop := map[int]bool{}
	for i, q := range cards {
		k := cardAccountKey(q)
		if k == "" {
			continue
		}
		j, ok := best[k]
		if !ok {
			best[k] = i
			continue
		}
		if newerCard(q, cards[j]) {
			drop[j] = true
			best[k] = i
		} else {
			drop[i] = true
		}
	}
	if len(drop) == 0 {
		return cards
	}
	out := make([]SubscriptionQuota, 0, len(cards)-len(drop))
	for i, q := range cards {
		if !drop[i] {
			out = append(out, q)
		}
	}
	return out
}

// RemotePaths are the provider paths there that serve model, a model or
// routing group the Remote magpie p lists: "codex" for codex/gpt-6,
// "relay/strata" for relay/strata/m, and a group's members' as its list
// tells them (magpie_cards). ok is false where they aren't known: a group
// of a magpie too old to tell, a model with no provider before its name,
// or another provider than a Remote magpie.
func RemotePaths(p Provider, model string) (paths []string, ok bool) {
	if !p.IsRemoteMagpie() {
		return nil, false
	}
	for _, m := range p.liveByID(model) {
		if m.CardsTold {
			return m.Cards, true
		}
	}
	i := strings.LastIndex(model, "/")
	if i <= 0 || strings.HasPrefix(model, GroupPrefix) || strings.HasPrefix(model, AutoPrefix) {
		return nil, false
	}
	return []string{model[:i]}, true
}
