package gui

import "github.com/yetone/magpie/internal/pii"

// privacyGroupJSON is one rule pack's group under Settings › Privacy & Security.
type privacyGroupJSON struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Summary    string                `json:"summary,omitempty"`
	Error      string                `json:"error,omitempty"`
	Categories []privacyCategoryJSON `json:"categories"`
}

// privacyCategoryJSON is one switch in a group.
type privacyCategoryJSON struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
	On      bool   `json:"on"`
}

// privacyGroupsState is the rule packs of the plugins that are on, named
// in lang where their package names them in it.
func privacyGroupsState(lang string) []privacyGroupJSON {
	packs := pii.RulePacks()
	if len(packs) == 0 {
		return nil
	}
	out := make([]privacyGroupJSON, 0, len(packs))
	for _, p := range packs {
		if p.Off {
			continue
		}
		g := privacyGroupJSON{ID: p.ID, Name: p.Name.Pick(lang), Summary: p.Summary.Pick(lang)}
		if err := p.Err(); err != nil {
			g.Error = err.Error()
			out = append(out, g)
			continue
		}
		g.Categories = make([]privacyCategoryJSON, 0, len(p.Categories))
		for _, c := range p.Categories {
			g.Categories = append(g.Categories, privacyCategoryJSON{ID: c.ID, Name: c.Name.Pick(lang), Summary: c.Summary.Pick(lang), On: c.On})
		}
		out = append(out, g)
	}
	return out
}

// privacyLang is the language privacy group names are picked in: the
// setting, or the system's when it follows the system ("system"). A var for
// tests.
var privacyLang = func(pref string) string { return trayLang(pref, systemLang) }
