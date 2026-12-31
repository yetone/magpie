package library

import (
	"os"
	"slices"
	"sort"
)

// SameNameSkill is a skill an agent has of its own, in its own skills
// folder, by the name of one of the library's: not the library's link or
// copy, but the user's (629911dw on X: Claude Code's own aside-browser
// was in no list while the library had another aside-browser, given to
// other agents). FoundSkills leaves it out, as it can't be brought in
// under a name the library has; it is listed here instead, for the page
// to show it as the agent's and to settle it either way: the agent keeps
// it (KeepAgentSkill, when the library's is ticked for it), or it is set
// aside with the backups for the library's (UseLibrarySkill).
type SameNameSkill struct {
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	FrontmatterError string   `json:"frontmatterError,omitempty"`
	Agents           []string `json:"agents"`          // the agents that have this very folder
	Given            []string `json:"given,omitempty"` // of them, those the library's is ticked for
	// Same: it holds the very same files as the library's, which a sync
	// puts aside for the library's once the agent is given it
	Same   bool   `json:"same,omitempty"`
	Path   string `json:"path"`           // its entry in the first agent's folder
	Link   string `json:"link,omitempty"` // where it really is, when it's a link
	Manual bool   `json:"manual,omitempty"`
	// for one that differs from the library's: when it and the library's
	// last changed (RFC 3339), and where the library's is (#9872)
	Changed    string `json:"changed,omitempty"`
	LibChanged string `json:"libChanged,omitempty"`
	LibPath    string `json:"libPath,omitempty"`
	real       string
}

// sameNameSkills are the skills the agents have of their own by the
// library's skills' names, one for each folder, with every agent that
// has that very folder. Claude Desktop's are left out, as foundSkills
// leaves them: they are settled from the Library's warning alone. So are
// an Orca bot's (pickOnly), which aren't put aside unasked.
func sameNameSkills(l *Library) []SameNameSkill {
	if len(l.Skills) == 0 {
		return nil
	}
	var out []*SameNameSkill
	for _, t := range Targets() {
		if t.Skills == "" || t.Desktop != nil || t.Gone || pickOnly(t.Agent.ID) {
			continue
		}
		for _, s := range l.Skills {
			p := skillPath(t, s.Name)
			if _, err := os.Lstat(p); err != nil {
				continue
			}
			if ours(p, s.Name) || routerOurs(p) || l.blocked(p) {
				continue
			}
			r := realDir(p)
			if r == realDir(skillDir(s.Name)) {
				continue
			}
			given := s.gives(t.Agent.ID)
			if i := slices.IndexFunc(out, func(f *SameNameSkill) bool { return f.Name == s.Name && f.real == r }); i >= 0 {
				f := out[i]
				if !slices.Contains(f.Agents, t.Agent.ID) {
					f.Agents = append(f.Agents, t.Agent.ID)
					if given {
						f.Given = append(f.Given, t.Agent.ID)
					}
				}
				continue
			}
			m, ok := readMeta(p)
			if !ok {
				continue
			}
			f := &SameNameSkill{Name: s.Name, Description: m.Description, FrontmatterError: m.FrontmatterError, Manual: m.Manual,
				Agents: []string{t.Agent.ID}, Path: p, real: r, Same: sameTree(p, skillDir(s.Name))}
			if given {
				f.Given = []string{t.Agent.ID}
			}
			if linked(p) {
				f.Link = r
			}
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	res := make([]SameNameSkill, 0, len(out))
	for _, f := range out {
		res = append(res, *f)
	}
	dated(res)
	return res
}
