package gui

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// keyRow is a gateway key as the Gateway page lists it, with what it has
// used of its limit (#585): Used of its first, UsedAll of each (#2227),
// in the order of its limits; and Spend, what it has used today, this
// month and in all, limited or not (CorrectRoad on X).
type keyRow struct {
	access.Key
	Used    *budget.Status   `json:"used,omitempty"`
	UsedAll []budget.Status  `json:"usedAll,omitempty"`
	Spend   *budget.Spending `json:"spend,omitempty"`
	// SkydiveUsed is the seconds of its SkydiveMinutes used today, nil
	// for a key without them and when it can't be read
	SkydiveUsed *int `json:"skydiveUsed,omitempty"`
}

// keyModelJSON is a model a gateway key may be held to, as its picker
// lists it.
type keyModelJSON struct {
	ID           string `json:"id"` // "<provider>/<model>" or "group/<id>", what the key keeps
	Name         string `json:"name"`
	Provider     string `json:"provider,omitempty"`
	ProviderName string `json:"providerName,omitempty"`
	// Icon and Icons: its provider's logo, a group's providers' stacked,
	// for the model picker a key's model names are picked in
	Icon    string   `json:"icon,omitempty"`
	Icons   []string `json:"icons,omitempty"`
	Group   bool     `json:"group,omitempty"`   // a routing group (Magic_zero on Discord)
	Account bool     `json:"account,omitempty"` // a signed-in account the key may be held to (#905)
	Key     bool     `json:"key,omitempty"`     // one of a provider's keys, by its KeyID
	Plan    string   `json:"plan,omitempty"`    // the account's subscription, for the menu's note
	// User is, on a routing group's account (groupAccounts), the user its
	// plan card names (SubscriptionQuota.User): the Routing page draws a
	// group's plan bar from the cards of the accounts it may use alone
	// (abcd___1 on Discord)
	User string `json:"user,omitempty"`
	// Decides marks a decision model (Jev, Clef…), which no agent lists:
	// a key held to some models reaches it at /v1/systemone, and another
	// magpie lists it, only when it is picked (Kautism on Discord)
	Decides bool `json:"decides,omitempty"`
	// Remote is the Remote magpie whose own account this is
	// ("<remote>/<provider>/<id>", equinox0253 on Discord), listed after
	// that remote's models; Provider is then "<remote>/<provider>"
	Remote string `json:"remote,omitempty"`
	// Unticked marks an image, video, embedding, rerank or audio model the
	// user unticked in its provider's editor (HiddenDrawers,
	// HiddenVideomakers, HiddenAPIModels): still a model a key may be
	// given, so it stays in the list, but the pickers fold it away until
	// asked or searched for, unless the key has it already (ati121 on
	// GitHub, #10932: two providers' 15 image models where 2 were ticked)
	Unticked bool `json:"unticked,omitempty"`
}

// keyMCPJSON is an MCP server a gateway key may be held to, with its
// tools, as its picker lists it.
type keyMCPJSON struct {
	Name  string   `json:"name"`
	Title string   `json:"title,omitempty"`
	Tools []string `json:"tools"`
	Own   bool     `json:"own,omitempty"` // one of magpie's own
}

func withLimits(keys []access.Key) []keyRow {
	now := time.Now()
	out := make([]keyRow, 0, len(keys))
	all, spend := budget.AllWithSpend(keys, now)
	for i, k := range keys {
		row := keyRow{Key: k, UsedAll: all[i], Spend: &spend[i]}
		if len(row.UsedAll) > 0 {
			row.Used = &row.UsedAll[0]
		}
		if k.SkydiveMinutes > 0 {
			if used, err := access.SkydiveUsed(k.ID); err == nil {
				s := int(used.Seconds())
				row.SkydiveUsed = &s
			}
		}
		out = append(out, row)
	}
	return out
}

func callerKeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/caller-keys", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		access.MigrateLegacyLANKeyBestEffort()
		keys, err := access.List()
		if err != nil {
			fail(w, err)
			return
		}
		if namesRemote(keys) {
			// a Remote magpie's accounts' names, for the next read: none
			// is waited for here
			go remoteAccountsJSON(context.Background())
		}
		set := settings.Load()
		writeJSON(w, map[string]any{"keys": withLimits(keys), "accountNames": provider.AccountNames(), "accountGroups": accountGroupsJSON(), "usageHidden": set.GatewayKeysUsageHidden, "skydive": set.Skydive})
	})
	// the keys' usage lines hidden on the Gateway page, or shown again
	// (GatewayKeysUsageHidden, chen on Discord): kept in settings.json, so
	// it holds over an update, a Docker image pulled again on the same
	// /config, and in another browser
	mux.HandleFunc("POST /api/settings/gateway-key-usage", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Hidden *bool `json:"hidden"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		if in.Hidden == nil {
			http.Error(w, `send "hidden"`, http.StatusBadRequest)
			return
		}
		if err := settings.Edit(func(s *settings.Settings) error {
			s.GatewayKeysUsageHidden = *in.Hidden
			return nil
		}); err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"usageHidden": *in.Hidden})
	})
	// the subscription accounts' windows a key's limit can follow
	// (ljayic on X): each one's 5 hours, week or month, from the cards as
	// last read; an account not read yet is read meanwhile, waited for a
	// few seconds at most
	mux.HandleFunc("GET /api/caller-keys/account-windows", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		out := provider.KeyWindows(ctx, time.Now())
		if out == nil {
			out = []provider.KeyWindow{}
		}
		writeJSON(w, map[string]any{"windows": out})
	})
	// the models a key may be held to (#882), and the accounts and keys
	// (#905): the routing groups, then each provider's models, then its
	// accounts and keys; a group the key names is its with every member
	mux.HandleFunc("GET /api/caller-keys/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		out := []keyModelJSON{}
		accounts := []keyModelJSON{}
		for _, e := range provider.Catalog() {
			if e.Group != "" {
				// by the id magpie keeps it by, group/<id>, as a key held to it
				// before names it: a found group's auto/<model> passes for it
				// (gateway's allows), and its name is what the picker shows
				out = append(out, keyModelJSON{ID: provider.GroupPrefix + e.Group, Name: cmp.Or(e.Name, e.Group), Group: true, Icons: e.Icons})
				continue
			}
			out = append(out, keyModelJSON{ID: e.Provider.ID + "/" + e.Model, Name: cmp.Or(e.Name, e.Model), Provider: e.Provider.ID, ProviderName: cmp.Or(e.Provider.Shown(), e.Provider.ID), Icon: e.Provider.Icon})
		}
		// the decision groups, after the chat groups: Catalog keeps them
		// out as no agent chats with one, but the gateway gives a key
		// naming one its models at /v1/systemone (serveDecisionGroup's
		// groupGiven), so a key held to some models had no way to be let
		// use one but All models (Kautism on Discord: a group of Clef and
		// Jev, not in the key's list). Only those the gateway serves now:
		// on, and the user's own while their groups are served.
		groupsEnd := 0
		for groupsEnd < len(out) && out[groupsEnd].Group {
			groupsEnd++
		}
		for _, g := range provider.Groups() {
			if g.Hidden || g.Disabled || !g.Decides() {
				continue
			}
			if _, _, ok := provider.FindGroup(provider.GroupPrefix + g.ID); !ok {
				continue
			}
			id := provider.GroupPrefix + g.ID
			if slices.ContainsFunc(out, func(m keyModelJSON) bool { return strings.EqualFold(m.ID, id) }) {
				continue
			}
			out = slices.Insert(out, groupsEnd, keyModelJSON{ID: id, Name: cmp.Or(g.Name, g.ID), Group: true, Decides: true})
			groupsEnd++
		}
		// the groups of image, video, embedding, rerank or audio models
		// only, after those: Catalog leaves out a group none of whose
		// members chats, but /v1/images, /v1/videos, /v1/embeddings,
		// /v1/rerank and /v1/audio hold a key to it by its id (groupGiven),
		// so a key held to some models could be given each member and
		// still be refused the group (ati121 on GitHub, #10926). Ticking
		// the members still doesn't give the group: it is picked here.
		for _, g := range provider.Groups() {
			if g.Hidden || g.Disabled {
				continue
			}
			id := provider.GroupPrefix + g.ID
			if slices.ContainsFunc(out, func(m keyModelJSON) bool { return strings.EqualFold(m.ID, id) }) || !gateway.GroupMakesMedia(id) {
				continue
			}
			out = slices.Insert(out, groupsEnd, keyModelJSON{ID: id, Name: cmp.Or(g.Name, g.ID), Group: true})
			groupsEnd++
		}
		// the models a routing group listing alone keeps out of the lists,
		// or their provider leaves to their groups (HideGrouped), each after its provider's: a key not given the group is listed
		// those it may use (the gateway's keyListed), so the picker offers
		// them to pick one at a time too (luckymanjc on Discord: Codex
		// offered GPT-6-Luna alone)
		for _, s := range provider.GroupStandIns("") {
			e := s.Entry
			id := e.Provider.ID + "/" + e.Model
			if slices.ContainsFunc(out, func(m keyModelJSON) bool { return strings.EqualFold(m.ID, id) }) {
				continue
			}
			m := keyModelJSON{ID: id, Name: cmp.Or(e.Name, e.Model), Provider: e.Provider.ID, ProviderName: cmp.Or(e.Provider.Shown(), e.Provider.ID), Icon: e.Provider.Icon}
			at := len(out)
			for i := len(out) - 1; i >= 0; i-- {
				if out[i].Provider == m.Provider {
					at = i + 1
					break
				}
			}
			out = slices.Insert(out, at, m)
		}
		// the decision models the routing groups' pickers offer, each
		// after its provider's chat models: the gateway holds a key to
		// them as to any model (serveSystemOne, and another magpie's list
		// of them), so a key held to some models had no way to be let use
		// one but All models (Kautism on Discord: a key held to two
		// groups, and Clef and Jev listed nowhere)
		for _, e := range provider.OfferedDeciders(nil) {
			id := e.Provider.ID + "/" + e.Model
			if slices.ContainsFunc(out, func(m keyModelJSON) bool { return strings.EqualFold(m.ID, id) }) {
				continue
			}
			m := keyModelJSON{ID: id, Name: cmp.Or(e.Name, e.Model), Provider: e.Provider.ID, ProviderName: cmp.Or(e.Provider.Shown(), e.Provider.ID), Icon: e.Provider.Icon, Decides: true}
			at := len(out)
			for i := len(out) - 1; i >= 0; i-- {
				if out[i].Provider == m.Provider {
					at = i + 1
					break
				}
			}
			out = slices.Insert(out, at, m)
		}
		// the image and video models, which Catalog leaves out as agents
		// don't chat with them: /v1/images and /v1/videos hold a key to its
		// models as chat does (keyHolds), so a key held to some models had
		// no way to be let draw but All models (aipha2025 on X)
		// One disabled in Settings › Models is left out, as a chat model is:
		// every route refuses it.
		disabled := provider.DisabledPattern()
		for _, p := range provider.All() {
			if !p.On() {
				continue
			}
			var media []catalog.Model
			// unticked: hidden in every kind it is listed under (one
			// ticked as a video model and unticked as an image one is
			// still a ticked model)
			unticked := map[string]bool{}
			untick := func(id string, hidden bool) {
				was, seen := unticked[id]
				unticked[id] = hidden && (!seen || was)
			}
			for _, m := range gateway.Drawers(p) {
				if disabled(p.ID, m.ID) == "" {
					media = append(media, m)
					untick(m.ID, p.DrawerHidden(m.ID))
				}
			}
			for _, m := range gateway.Videomakers(p) {
				if disabled(p.ID, m.ID) == "" {
					media = append(media, m)
					untick(m.ID, p.VideomakerHidden(m.ID))
				}
			}
			// and the audio, embedding and rerank models, which a held key
			// is held to as well (#8073; modelAllowed)
			if !p.DecideOnly() && !p.ServesNone() {
				ms := p.AudioModels()
				ms = append(ms, gateway.RetrievalModels(p, catalog.ServesEmbedding)...)
				ms = append(ms, gateway.RetrievalModels(p, catalog.ServesRerank)...)
				for _, m := range ms {
					if disabled(p.ID, m.ID) == "" {
						media = append(media, m)
						untick(m.ID, p.APIModelHidden(m.ID))
					}
				}
			}
			// and an OpenAI key's Decisions models, held to at
			// /v1/decisions and System One: one not ticked to chat with
			// too (gpt-6-luna on a key kept for Decisions, new_niu_ma on
			// X) was in no list to pick from. One unticked in the editor's
			// Decisions row is left out, not folded: unlike the kinds
			// above, no route serves it (provider.OpenAIDecides).
			if !p.DecideOnly() {
				for _, id := range p.OpenAIDecisionModels() {
					if !p.APIModelHidden(id) && disabled(p.ID, id) == "" {
						media = append(media, catalog.Model{ID: id})
					}
				}
			}
			for _, e := range media {
				id := p.ID + "/" + e.ID
				if slices.ContainsFunc(out, func(m keyModelJSON) bool { return strings.EqualFold(m.ID, id) }) {
					continue
				}
				m := keyModelJSON{ID: id, Name: cmp.Or(e.Name, e.ID), Provider: p.ID, ProviderName: cmp.Or(p.Shown(), p.ID), Unticked: unticked[e.ID]}
				at := len(out)
				for i := len(out) - 1; i >= 0; i-- {
					if out[i].Provider == m.Provider {
						at = i + 1
						break
					}
				}
				out = slices.Insert(out, at, m)
			}
		}
		// a provider that serves no model now (a plugin still starting, a
		// list not fetched yet) can still be allowed whole, <provider>/*,
		// for the models it serves later
		listed := map[string]bool{}
		for _, m := range out {
			listed[m.Provider] = true
		}
		empty := []keyModelJSON{}
		for _, p := range provider.All() {
			if !p.On() {
				continue
			}
			name := cmp.Or(p.Shown(), p.ID)
			if !listed[p.ID] {
				empty = append(empty, keyModelJSON{ID: p.ID + "/*", Name: name, Provider: p.ID, ProviderName: name})
			}
			// an account by its stable id, kept through renames, shown by the
			// name the user gave it, else who is signed in; a key by its
			// fingerprint
			for _, a := range p.AccountIDs() {
				accounts = append(accounts, keyModelJSON{ID: p.ID + "/" + a.ID, Name: a.Shown(p), Provider: p.ID, ProviderName: name, Account: !a.Key, Key: a.Key, Plan: a.Plan})
			}
		}
		accounts = append(accounts, remoteAccountsJSON(r.Context())...)
		// the account groups a key's accounts may name, "@<id>" or "!@<id>"
		// (LeiWang_2000 on X), each with its accounts
		// named as magpie's own pickers name them: by their ids with
		// Model IDs as names on (#8645)
		if set := settings.Shared(); set.IDNames {
			for i := range out {
				out[i].Name = provider.ShownName(&set, out[i].ID, out[i].Name)
			}
		}
		// ?key=<id>: the models that key may give a name of its own (its
		// Model names editor's picker), as aliases-key checks a name's
		// model, not every model to be refused on Save (hanzai on Discord)
		if id := r.URL.Query().Get("key"); id != "" {
			may := access.MayName(id)
			out = slices.DeleteFunc(out, func(m keyModelJSON) bool { return !may(m.ID) })
		}
		writeJSON(w, map[string]any{"models": out, "accounts": accounts, "providers": empty, "groups": accountGroupsJSON()})
	})
	// the MCP servers and tools a key may be held to (wakaka on Discord):
	// magpie's own, then the Library's, each with its tools by name
	mux.HandleFunc("GET /api/caller-keys/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		out := []keyMCPJSON{}
		for _, o := range gateway.OwnMCPTools(r.Context()) {
			m := keyMCPJSON{Name: o.Name, Title: o.Title, Tools: o.Tools, Own: true}
			if m.Tools == nil {
				m.Tools = []string{}
			}
			out = append(out, m)
		}
		for _, s := range library.KeyMCPServers() {
			m := keyMCPJSON{Name: s.Name, Title: s.Title, Tools: []string{}}
			for _, t := range s.Tools {
				m.Tools = append(m.Tools, t.Name)
			}
			out = append(out, m)
		}
		writeJSON(w, map[string]any{"servers": out})
	})
	mux.HandleFunc("POST /api/caller-keys/{action}", func(w http.ResponseWriter, r *http.Request) {
		var in access.Change
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		access.MigrateLegacyLANKeyBestEffort()
		secret, err := access.Update(r.PathValue("action"), in)
		if err != nil {
			fail(w, err)
			return
		}
		keys, err := access.List()
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"keys": withLimits(keys), "accountNames": provider.AccountNames(), "accountGroups": accountGroupsJSON(), "secret": secret})
	})
	// a provider's side of the keys' models (justforlxz on X): the keys
	// that may use a model, each with how far it reaches the provider, and
	// ticking or unticking some of them, written to each key's own models
	mux.HandleFunc("GET /api/provider-keys", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		pid := r.URL.Query().Get("provider")
		keys, err := access.ProviderKeys(pid, groupRefs(pid))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]any{"keys": keys})
	})
	mux.HandleFunc("POST /api/provider-keys", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Provider string   `json:"provider"`
			Add      []string `json:"add"`
			Remove   []string `json:"remove"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		access.MigrateLegacyLANKeyBestEffort()
		// a key on every model, unticked, keeps every other provider
		var ids []string
		for _, p := range provider.All() {
			ids = append(ids, p.ID)
		}
		groups := groupRefs(in.Provider)
		if err := access.SetProviderKeys(in.Provider, in.Add, in.Remove, ids, groups); err != nil {
			fail(w, err)
			return
		}
		keys, err := access.ProviderKeys(in.Provider, groups)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"keys": keys})
	})
	// the account groups a key's accounts may name, "@<id>" or "!@<id>"
	// (LeiWang_2000 on X): save adds one (no id) or changes it, remove
	// takes one off unless a key names it
	mux.HandleFunc("GET /api/account-groups", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		gs, err := access.AccountGroups()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]any{"groups": gs})
	})
	mux.HandleFunc("POST /api/account-groups/{action}", func(w http.ResponseWriter, r *http.Request) {
		var in access.AccountGroup
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		var err error
		switch r.PathValue("action") {
		case "save":
			_, err = access.SaveAccountGroup(in)
		case "remove":
			err = access.RemoveAccountGroup(in.ID)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		gs, err := access.AccountGroups()
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"groups": gs})
	})
}

// accountGroupsJSON are the account groups for the keys' rows, none when
// they can't be read (a key naming one still holds: identityOf).
func accountGroupsJSON() []access.AccountGroup {
	gs, err := access.AccountGroups()
	if err != nil || gs == nil {
		return []access.AccountGroup{}
	}
	return gs
}

// groupRefs are the routing groups as they reach provider pid, for its
// side of the keys: a key that names a group is sent to every member of
// it, so one that may have a member of pid's reaches pid through it. A
// group reaches pid when a member it names is pid's, a group in it does,
// a pattern of its may match a model of pid's (a regular expression may
// match any), a member it resolves to now is pid's, or it follows a
// template (Group.Template): magpie picks its members again from the
// user's models as they change, so a model of pid's may join it later
// with no save by the user, and a key held to it would reach pid then.
func groupRefs(pid string) []access.GroupRef {
	pid = strings.TrimSpace(pid)
	all := provider.Groups()
	byID := map[string]provider.Group{}
	for _, g := range all {
		byID[strings.ToLower(g.ID)] = g
	}
	find := provider.GroupFinder()
	var reaches func(g provider.Group, seen map[string]bool) bool
	reaches = func(g provider.Group, seen map[string]bool) bool {
		if seen[strings.ToLower(g.ID)] {
			return false
		}
		seen[strings.ToLower(g.ID)] = true
		if g.Template != "" {
			return true
		}
		for _, m := range slices.Concat(g.Members, g.Matched) {
			if id, ok := strings.CutPrefix(m, provider.GroupPrefix); ok {
				if in, ok := byID[strings.ToLower(id)]; ok && reaches(in, seen) {
					return true
				}
				continue
			}
			if head, _, _ := strings.Cut(m, "/"); strings.EqualFold(strings.TrimSpace(head), pid) {
				return true
			}
		}
		for _, p := range g.Match {
			head, _, ok := strings.Cut(p, "/")
			if access.IsPattern(p) || !ok || access.ModelAllowed([]string{head}, pid) {
				return true
			}
		}
		if _, ms, ok := find(provider.GroupPrefix + g.ID); ok {
			for _, m := range ms {
				if strings.EqualFold(m.Provider.ID, pid) {
					return true
				}
			}
		}
		return false
	}
	out := make([]access.GroupRef, 0, len(all))
	for _, g := range all {
		refs := []string{provider.GroupPrefix + g.ID}
		if ref := g.Ref(); ref != refs[0] {
			refs = append(refs, ref)
		}
		out = append(out, access.GroupRef{Refs: refs, Found: g.Auto || strings.HasPrefix(g.ID, "auto-"), Reaches: reaches(g, map[string]bool{})})
	}
	return out
}

// remoteAccountsJSON are the accounts and keys each Remote magpie that is
// on lists to its key here (equinox0253 on Discord: A's ChatGPT accounts,
// shown on B's Usage, which B shares on by account), "<remote>/<its
// provider>/<id>", read at once and waited for a few seconds at most. A
// remote that can't be read, or doesn't hold a request to its accounts
// (a magpie from before), lists none.
func remoteAccountsJSON(ctx context.Context) []keyModelJSON {
	var ps []provider.Provider
	for _, p := range provider.All() {
		if p.IsRemoteMagpie() && p.On() && p.Key != "" {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	lists := make([][]keyModelJSON, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			as, holds, err := provider.RemoteAccounts(ctx, p)
			if err != nil || !holds {
				return
			}
			name := cmp.Or(p.Shown(), p.ID)
			for _, a := range as {
				lists[i] = append(lists[i], keyModelJSON{ID: p.ID + "/" + a.Provider + "/" + a.ID, Name: cmp.Or(a.Label, a.ID), Provider: p.ID + "/" + a.Provider,
					ProviderName: name + " · " + cmp.Or(a.ProviderName, a.Provider), Account: a.Kind != "key", Key: a.Kind == "key", Plan: a.Plan, Remote: p.ID})
			}
		}()
	}
	wg.Wait()
	var out []keyModelJSON
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

// namesRemote says some key's accounts name a Remote magpie's own account,
// "<remote>/<provider>/<id>".
func namesRemote(keys []access.Key) bool {
	for _, k := range keys {
		for _, a := range k.Accounts {
			if strings.Count(a, "/") >= 2 {
				return true
			}
		}
	}
	return false
}
