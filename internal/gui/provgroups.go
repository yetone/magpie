package gui

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/settings"
)

// The user's own groups on the Providers page (#7230): a group has a name,
// the providers in it, and whether it is folded. They are kept in
// settings.json (settings.ProviderGroups), so every browser of a Docker
// magpie and a new image on the same /config show them; the page draws
// them (pvgroups.js) and nothing else reads them: routing, the providers'
// ids and the order they are tried in stay as they are.
const (
	maxProviderGroups  = 100
	maxGroupName       = 64
	maxGroupMembers    = 2000
	maxProviderGroupID = 64
	maxGroupMatch      = 200
)

// cleanProviderGroups is the groups as they are kept: each with an id of
// its own and a name, a provider in the first group that names it and no
// other, and a group with nobody in it kept (it was made to be filled).
// A rule is kept as sent, trimmed; the providers taken out of a group by
// hand go with it, and with no rule there is nothing to be taken out of.
func cleanProviderGroups(in []settings.ProviderGroup) ([]settings.ProviderGroup, error) {
	if len(in) > maxProviderGroups {
		return nil, errors.New("too many groups")
	}
	out := make([]settings.ProviderGroup, 0, len(in))
	ids, members, n := map[string]bool{}, map[string]bool{}, 0
	for _, g := range in {
		g.ID, g.Name = strings.TrimSpace(g.ID), strings.TrimSpace(g.Name)
		if g.ID == "" || len(g.ID) > maxProviderGroupID || ids[g.ID] {
			return nil, errors.New("each group needs an id of its own")
		}
		if g.Name == "" || utf8.RuneCountInString(g.Name) > maxGroupName {
			return nil, errors.New("a group's name is 1 to 64 characters")
		}
		ids[g.ID] = true
		var keep []string
		for _, m := range g.Members {
			if m = strings.TrimSpace(m); m == "" || len(m) > 200 || members[m] {
				continue
			}
			members[m] = true
			keep = append(keep, m)
		}
		if n += len(keep); n > maxGroupMembers {
			return nil, errors.New("too many providers in groups")
		}
		g.Members = keep
		// the page compiles the rule (a regular expression of the
		// browser's), so here it is only kept to a size
		if g.Match = strings.TrimSpace(g.Match); utf8.RuneCountInString(g.Match) > maxGroupMatch {
			return nil, errors.New("a group's rule is at most 200 characters")
		}
		if g.Match == "" {
			g.Out = nil
		}
		var outs []string
		for _, m := range g.Out {
			if m = strings.TrimSpace(m); m != "" && len(m) <= 200 && !slices.Contains(outs, m) && !slices.Contains(keep, m) {
				outs = append(outs, m)
			}
		}
		if n += len(outs); n > maxGroupMembers {
			return nil, errors.New("too many providers in groups")
		}
		g.Out = outs
		out = append(out, g)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ungroupedAt is where the providers in no group go among the groups now
// (chen on Discord): where the page put them when it sent that (null for
// after every group), or else after the groups that were above them
// before, so a group deleted, or made, leaves them where they were. After
// every group is kept as unset, so a group made later goes above them.
func ungroupedAt(was []settings.ProviderGroup, wasAt *int, now []settings.ProviderGroup, sent json.RawMessage) (*int, error) {
	at := 0
	switch {
	case len(sent) > 0 && string(sent) != "null":
		if err := json.Unmarshal(sent, &at); err != nil || at < 0 {
			return nil, errors.New(`"ungroupedAt" is how many groups come before the providers in none`)
		}
	case len(sent) > 0, wasAt == nil:
		return nil, nil
	default:
		above := map[string]bool{}
		for _, g := range was[:min(max(*wasAt, 0), len(was))] {
			above[g.ID] = true
		}
		for _, g := range now {
			if above[g.ID] {
				at++
			}
		}
	}
	if at >= len(now) {
		return nil, nil
	}
	return &at, nil
}

func providerGroupRoutes(mux *http.ServeMux) {
	answer := func(rw http.ResponseWriter, s settings.Settings) {
		gs := s.ProviderGroups
		if gs == nil {
			gs = []settings.ProviderGroup{}
		}
		writeJSON(rw, map[string]any{"providerGroups": gs, "providerUngroupedAt": s.ProviderUngroupedAt, "providerUngroupedFolded": s.ProviderUngroupedFolded})
	}
	// every group at once, as the page has them after a change (made,
	// renamed, deleted, a provider moved in or out)
	mux.HandleFunc("POST /api/providers/groups", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Groups *[]settings.ProviderGroup `json:"groups"`
			// where the providers in none go, sent when the page moved them
			UngroupedAt json.RawMessage `json:"ungroupedAt"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 256<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Groups == nil {
			http.Error(rw, `send "groups"`, http.StatusBadRequest)
			return
		}
		gs, err := cleanProviderGroups(*in.Groups)
		if err == nil {
			// the place sent is judged before anything is written
			_, err = ungroupedAt(nil, nil, gs, in.UngroupedAt)
		}
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		// a group's fold is the fold route's: a page that hasn't heard of
		// another browser's fold doesn't undo it
		var kept settings.Settings
		err = settings.Edit(func(s *settings.Settings) error {
			for i, g := range gs {
				for _, was := range s.ProviderGroups {
					if was.ID == g.ID {
						gs[i].Folded = was.Folded
					}
				}
			}
			at, err := ungroupedAt(s.ProviderGroups, s.ProviderUngroupedAt, gs, in.UngroupedAt)
			s.ProviderGroups, s.ProviderUngroupedAt = gs, at
			kept = *s
			return err
		})
		if err != nil {
			fail(rw, err)
			return
		}
		answer(rw, kept)
	})
	// one group folded under its heading, or open; or, with "ungrouped",
	// the providers in none under theirs
	mux.HandleFunc("POST /api/providers/groups/fold", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID        string `json:"id"`
			Ungrouped bool   `json:"ungrouped"`
			Folded    *bool  `json:"folded"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<10)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if (in.ID == "") == !in.Ungrouped || in.Folded == nil {
			http.Error(rw, `send "id" or "ungrouped", and "folded"`, http.StatusBadRequest)
			return
		}
		var kept settings.Settings
		errGone := errors.New("no such group")
		err := settings.Edit(func(s *settings.Settings) error {
			kept = *s
			if in.Ungrouped {
				s.ProviderUngroupedFolded = *in.Folded
				kept = *s
				return nil
			}
			for i := range s.ProviderGroups {
				if s.ProviderGroups[i].ID == in.ID {
					s.ProviderGroups[i].Folded = *in.Folded
					kept = *s
					return nil
				}
			}
			return errGone
		})
		switch {
		case errors.Is(err, errGone):
			http.Error(rw, err.Error(), http.StatusNotFound)
		case err != nil:
			fail(rw, err)
		default:
			answer(rw, kept)
		}
	})
}
