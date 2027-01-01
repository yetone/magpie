package gateway

// The routing behind a Remote magpie, on the stage (enocxzlw on X): a
// routing group's member that is another magpie was drawn as one leaf,
// "Remote magpie · group/x · one key", though that magpie routes the
// group over members, strategies and accounts of its own. The magpie that
// asks reads them here (GET /v1/magpie/plan?model=), with the gateway key
// it sends requests with, and hangs them under the leaf.
//
// What is told is what the key may already use, and less: the group's
// name and routing, the groups in it, and each member's provider, model
// and how many accounts or keys serve it, how many of them would take a
// request now. Never an account, its email or label, a key or its name:
// a member pinned to an account is told as its provider's model. A key
// that may see this computer's usage (access.Key.Usage, #6211) is told
// also why and until when a member's accounts sit out, and any other key
// no more than before. A key held to a budget, models or accounts is told
// nothing of this magpie's accounts (heldRefused), nor a group bound to
// other keys (groupBarred), which is answered as no group at all.

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// RemotePlan is a routing group as another magpie is told it.
type RemotePlan struct {
	ID      string `json:"id"`
	Ref     string `json:"ref"`
	Name    string `json:"name"`
	Routing string `json:"routing"`
	// Subs are the groups in the group, each with the group it is in
	Subs    []RemotePlanSub    `json:"subs,omitempty"`
	Members []RemotePlanMember `json:"members"`
	// Rests: the key is told what its members' accounts sit out for, so
	// one without a Rest is known not to
	Rests bool `json:"rests,omitempty"`
}

// RemotePlanSub is a group in a RemotePlan's group.
type RemotePlanSub struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Routing string `json:"routing"`
	In      string `json:"in"`
}

// RemotePlanMember is one of a RemotePlan's members: a provider's model,
// on the way down the groups in the group Via names (their ids,
// outermost first), in the order a request would try them now.
type RemotePlanMember struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Icon     string `json:"icon,omitempty"`
	Preset   string `json:"preset,omitempty"`
	Model    string `json:"model"`
	Fixed    string `json:"fixed,omitempty"`
	// Kind: "account", "key", or "provider" for one with a key of its own
	Kind     string   `json:"kind"`
	Fallback bool     `json:"fallback,omitempty"`
	Via      []string `json:"via,omitempty"`
	// N is how many accounts or keys serve it; Ready how many of them a
	// request would be sent to now (not resting, signed out, paused or at
	// a cap)
	N     int `json:"n"`
	Ready int `json:"ready"`
	// Resting is how many of N rest after a failure, or are held at a
	// usage cap, and Rest what the one of them back soonest waits for: told
	// only to a key that may see this computer's usage
	Resting int             `json:"resting,omitempty"`
	Rest    *RemotePlanRest `json:"rest,omitempty"`
}

// RemotePlanRest is why one of a member's accounts or keys sits out and
// when it is back, in the terms the Routing page has for one here (Rest):
// never what the vendor said, which may name the account.
type RemotePlanRest struct {
	Why    string `json:"why"`
	Status int    `json:"status,omitempty"`
	By     string `json:"by,omitempty"`
	Rate   bool   `json:"rate,omitempty"`
	// Cap: not a failure, held at the usage cap set on it
	Cap   bool       `json:"cap,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

// remotePlanRest is what row waits for, nil when it doesn't sit out for a
// failure or a cap.
func remotePlanRest(row PlanRow) *RemotePlanRest {
	switch r := row.Rest; {
	case r != nil:
		until := r.Until
		return &RemotePlanRest{Why: r.Why, Status: r.Status, By: r.By, Rate: r.Rate, Until: &until}
	case row.Capped > 0 && row.Unread == "" && !row.SignedOut:
		return &RemotePlanRest{Why: failQuota, Cap: true, Until: row.CapBack}
	}
	return nil
}

// sooner says whether r is back before o: one whose time isn't known last.
func (r *RemotePlanRest) sooner(o *RemotePlanRest) bool {
	if o == nil {
		return true
	}
	return r.Until != nil && (o.Until == nil || r.Until.Before(*o.Until))
}

// remotePlanMax is the most members told: the stage hangs each under the
// leaf, and a group past it is a list no one reads there.
const remotePlanMax = 64

// remotePlan answers GET /v1/magpie/plan?model=<group>: where the group's
// requests would go now (PlanGroup, dry), as another magpie is told it.
func (s *Server) remotePlan(w http.ResponseWriter, r *http.Request) {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, "magpie's routing is told to another machine only when magpie is shared on the local network (Settings → Network and sharing → Share on local network) and the request carries its API key (Authorization: Bearer <key> or x-api-key: <key>)")
		return
	}
	if refuseHeld(w, r, heldRefused) {
		return
	}
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	if model == "" {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the routing group: ?model=group/<id>")
		return
	}
	g, ms, ok := planGroupNamed(model)
	caller := access.Caller(r.Context())
	if !ok || groupShut(caller, g, ms) {
		writeError(w, provider.Chat, http.StatusNotFound, "no routing group "+model+" here")
		return
	}
	// less a group in it bound to other gateway keys, as its requests go
	open := func(ms []provider.Member) []provider.Member { return keyMembers(caller, ms) }
	writeJSON(w, 200, remotePlanOf(g, open(ms), planGroupOf(g, open), caller.Usage))
}

// planGroupNamed is the routing group model names: "group/<id>", or a model
// id a group answers for (GroupFor), as a request for it is the group's.
func planGroupNamed(model string) (provider.Group, []provider.Member, bool) {
	if !strings.HasPrefix(model, provider.GroupPrefix) {
		ref, ok := provider.GroupFor(model)
		if !ok {
			return provider.Group{}, nil, false
		}
		model = ref
	}
	return provider.FindGroup(model)
}

// remotePlanOf is pl, g's plan, as another magpie is told it: its keys
// and accounts counted under the member each serves, nothing of whose,
// and with rests what those sitting out wait for.
func remotePlanOf(g provider.Group, ms []provider.Member, pl GroupPlan, rests bool) RemotePlan {
	out := RemotePlan{ID: g.ID, Ref: g.Ref(), Name: g.Name, Routing: g.Routing, Members: []RemotePlanMember{}, Rests: rests}
	for _, sub := range groupRef(g, ms).Subs {
		out.Subs = append(out.Subs, RemotePlanSub{ID: sub.ID, Name: sub.Name, Routing: sub.Routing, In: sub.In})
	}
	at := map[string]int{}
	add := func(row PlanRow, ready bool) {
		w := row.Weighed
		kind := w.Kind
		if kind != "account" && kind != "key" {
			kind = "provider"
		}
		k := strings.Join([]string{strings.Join(w.Via, ">"), w.Provider, w.Model, w.Fixed, kind, boolKey(w.Fallback)}, "\x00")
		i, seen := at[k]
		if !seen {
			if len(out.Members) >= remotePlanMax {
				return
			}
			i = len(out.Members)
			at[k] = i
			out.Members = append(out.Members, RemotePlanMember{Provider: w.Provider, Name: w.Name, Icon: w.Icon, Preset: w.Preset,
				Model: w.Model, Fixed: w.Fixed, Kind: kind, Fallback: w.Fallback, Via: slices.Clone(w.Via)})
		}
		out.Members[i].N++
		if ready {
			out.Members[i].Ready++
		}
		if !rests {
			return
		}
		if rest := remotePlanRest(row); rest != nil {
			out.Members[i].Resting++
			if rest.sooner(out.Members[i].Rest) {
				out.Members[i].Rest = rest
			}
		}
	}
	for _, row := range pl.Rows {
		add(row, row.fresh() && !row.SignedOut && !row.Paused)
	}
	for _, row := range pl.Out {
		add(row, false)
	}
	return out
}

func boolKey(b bool) string {
	if b {
		return "1"
	}
	return ""
}
