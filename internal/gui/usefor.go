package gui

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/settings"
)

// What the user does with magpie (the onboarding sheet, usefor.js):
// each pick adds the sidebar pages it needs, and the pages no pick needs
// wait under the sidebar's More. Agents, Providers, Plugins and Settings
// always show. A pick changes which pages show and nothing else: the
// built-ins' switches (plugins.yml) are never touched. A page whose
// built-in is in use (pluginrt's InUse) when the user picks goes where the
// picks say: leaving it out is the user's call, and it is a click away
// under More. One that comes into use after the pick comes back by itself.

// useForGoals are the picks, by id, and the pages each adds; "sub" (a
// subscription already paid for) adds none, only a step to Get started
var useForGoals = map[string][]string{
	"own":   {"sessions", "library", "artifacts"},
	"sub":   nil,
	"pool":  {"usage"},
	"route": {"routing", "groups"},
	"usage": {"usage"},
	"mask":  {"masking"},
	"share": {"gateway"},
}

// useForAll is the pick of every page ("Show everything")
const useForAll = "all"

// useForPages are the pages a pick can leave out, in the sidebar's order
var useForPages = []string{"sessions", "library", "artifacts", "routing", "groups", "gateway", "usage", "masking"}

// useForKeeps are the pages a built-in in use keeps in the sidebar, by
// the built-in's id: what the user made with it is seen and changed there
var useForKeeps = map[string][]string{
	"library":  {"library", "artifacts"},
	"sessions": {"sessions"},
	"routing":  {"routing", "groups"},
	"groups":   {"routing", "groups"},
	"gateway":  {"gateway"},
	"redact":   {"masking"},
	"warmups":  {"usage"},
	"rotation": {"usage"},
}

// useForHidden says which pages the sidebar leaves out, and back, the
// pages the picks leave out that show because they came into use after
// the pick and the user hasn't been told yet (the window says so once,
// and keeps them, through /api/usefor/show). Pages in use at the pick
// that it left out (UseForLeft) stay out. Nothing is hidden until the
// user picked.
func useForHidden(s settings.Settings, list []builtinJSON) (hidden, back []string) {
	if !s.UseForChosen || slices.Contains(s.UseFor, useForAll) {
		return nil, nil
	}
	keep := map[string]bool{}
	for _, g := range s.UseFor {
		for _, p := range useForGoals[g] {
			keep[p] = true
		}
	}
	for _, p := range s.UseForShown {
		keep[p] = true
	}
	left := map[string]bool{}
	for _, p := range s.UseForLeft {
		left[p] = true
	}
	used := map[string]bool{}
	for _, b := range list {
		// an error counts as in use (pluginrt), and a page that is off
		// is left out by its switch already
		if b.InUse > 0 && b.On {
			for _, p := range useForKeeps[b.ID] {
				used[p] = true
			}
		}
	}
	for _, p := range useForPages {
		switch {
		case keep[p]:
		case used[p] && !left[p]:
			back = append(back, p)
		default:
			hidden = append(hidden, p)
		}
	}
	return hidden, back
}

// useForPick is the sheet's answer: the picks, with the pages in use now
// that they leave out put away as the user chose (UseForLeft), not
// brought back as pages that came into use later are
func useForPick(s *settings.Settings, goals []string, list []builtinJSON) {
	s.UseFor, s.UseForChosen, s.UseForShown, s.UseForHintOff, s.UseForLeft = goals, true, nil, true, nil
	_, s.UseForLeft = useForHidden(*s, list)
}

func useForRoutes(mux *http.ServeMux) {
	// the picks, from the sheet: what shows now, the pages brought back
	// before started again
	mux.HandleFunc("POST /api/usefor", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Goals []string `json:"goals"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<10)).Decode(&in); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		goals := []string{}
		for _, g := range in.Goals {
			if _, ok := useForGoals[g]; !ok && g != useForAll {
				http.Error(rw, "no such pick: "+g, http.StatusBadRequest)
				return
			}
			if !slices.Contains(goals, g) {
				goals = append(goals, g)
			}
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		useForPick(&s, goals, builtinsState())
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	// a page kept in the sidebar after the pick left it out: opened from
	// More and kept, or come back by itself once in use
	mux.HandleFunc("POST /api/usefor/show", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Pages []string `json:"pages"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<10)).Decode(&in); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		for _, p := range in.Pages {
			if !slices.Contains(useForPages, p) {
				http.Error(rw, "no such page: "+p, http.StatusBadRequest)
				return
			}
			if !slices.Contains(s.UseForShown, p) {
				s.UseForShown = append(s.UseForShown, p)
			}
			s.UseForLeft = slices.DeleteFunc(s.UseForLeft, func(l string) bool { return l == p })
		}
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	// the Agents page's offer to a user from before, put away for good
	mux.HandleFunc("POST /api/usefor/hint", func(rw http.ResponseWriter, r *http.Request) {
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		s.UseForHintOff = true
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
}
