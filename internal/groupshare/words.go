package groupshare

import (
	"log"
	"maps"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/termsafe"
)

// A share's title and description are the name and the note of the group a
// computer makes of it, and follow the share from version to version until
// the user there says other words, which stay (NG_shiyu on X: taking a
// newer version emptied the note, and renamed a group named here). The
// computer it is shared from is no exception. A shared group's own name is
// for an older magpie, which names its group by that.

// Here is what the group here goes by for its share's title and
// description: its name and its note when it was last shared or taken, nil
// for one that was the user's own word and not the share's.
type Here struct {
	Name *string `json:"name,omitempty"`
	Note *string `json:"note,omitempty"`
}

// named and noted are whether g's name and note are still the share's.
func (h Here) named(g provider.Group) bool { return h.Name != nil && *h.Name == g.Name }
func (h Here) noted(g provider.Group) bool { return h.Note != nil && *h.Note == g.Note }

// hereOf is Here of group g for a share an older magpie kept no Here of,
// read off g: a name that is the title, and a note that is the description
// or that nobody wrote.
func hereOf(g provider.Group, title, about string) Here {
	var h Here
	if g.Name == strings.TrimSpace(title) {
		h.Name = &g.Name
	}
	if g.Note == "" || g.Note == provider.CleanNote(about) {
		h.Note = &g.Note
	}
	return h
}

func (m Mine) here(g provider.Group) Here {
	if m.Here != nil {
		return *m.Here
	}
	return hereOf(g, m.Title, m.Description)
}

func (f From) here(g provider.Group) Here {
	if f.Here != nil {
		return *f.Here
	}
	return hereOf(g, f.Title, "")
}

// groupOf is the user's group gid.
func groupOf(gid string) (provider.Group, bool) {
	for _, g := range provider.Groups() {
		if g.ID == gid && !g.Auto && !g.Hidden {
			return g, true
		}
	}
	return provider.Group{}, false
}

// Own is which words of a group are the user's own and stayed as a version
// of its share was taken (Worded).
type Own struct{ Name, Note bool }

// Worded is shared group s as it is taken here: named and noted as page's
// title and description say, or, pasted as text (page nil), as s says
// itself. over is whether it replaces the group here of its id, whose own
// name or note stays.
func Worded(s provider.SharedGroup, page *Page, over bool) (provider.SharedGroup, Own) {
	name, note := strings.TrimSpace(s.Group.Name), s.Group.Note
	if page != nil {
		name, note = strings.TrimSpace(termsafe.Line(page.Title)), termsafe.Text(page.Description)
	}
	note = provider.CleanNote(note)
	var own Own
	if g, ok := groupOf(s.Group.ID); over && ok {
		// one no share is known of: a note nobody wrote is no word of
		// theirs
		h := hereOf(g, s.Group.Name, "")
		if m, ok := Shared()[g.ID]; ok {
			h = m.here(g)
		} else if f, ok := Sources()[g.ID]; ok {
			if h = f.here(g); f.Here == nil && g.Name == s.Group.Name {
				h.Name = &g.Name // imported by the name it has there
			}
		}
		if own.Name = !h.named(g) && g.Name != name; own.Name {
			name = g.Name
		}
		if own.Note = !h.noted(g) && g.Note != note; own.Note {
			note = g.Note
		}
	}
	return s.Worded(name, note), own
}

// words is Here of group gid as it is now, with own its user's.
func words(gid string, own Own) *Here {
	h := &Here{}
	if g, ok := groupOf(gid); ok {
		if !own.Name {
			h.Name = &g.Name
		}
		if !own.Note {
			h.Note = &g.Note
		}
	}
	return h
}

// sent is Here of group g just shared with meta, which was shared as old
// before (had): its name or note when it is what was sent, or still what
// stood for the words sent before and now again. Others are typed for the
// share, and never become g's.
func sent(g provider.Group, meta Meta, old Mine, had bool) *Here {
	h := &Here{}
	if had {
		was := old.here(g)
		if meta.Title == old.Title && was.named(g) {
			h.Name = was.Name
		}
		if meta.Description == old.Description && was.noted(g) {
			h.Note = was.Note
		}
	}
	if meta.Title == g.Name {
		h.Name = &g.Name
	}
	if provider.CleanNote(meta.Description) == g.Note {
		h.Note = &g.Note
	}
	return h
}

// Opens is what the share sheet of g, shared as m, opens with: what it was
// last shared as, its title and description following a name or a note they
// were and the user changed since.
func (m Mine) Opens(g provider.Group) Meta {
	h, meta := m.here(g), m.Meta
	if h.Name != nil && !h.named(g) {
		meta.Title = g.Name
	}
	// a note nobody wrote stood for no description: one typed for the
	// share stays
	if h.Note != nil && !h.noted(g) && (*h.Note != "" || meta.Description == "") {
		meta.Description = g.Note
	}
	return meta
}

// remember keeps Here, and a sum with no name in it, of the groups an
// older magpie shared, as they are now: renaming one from here on renames
// its share (Opens) and has no newer version wait (isSum).
func remember() {
	old := Shared()
	maps.DeleteFunc(old, func(_ string, m Mine) bool { return m.Here != nil })
	for gid, m := range old {
		g, ok := groupOf(gid)
		s, err := provider.PublicGroup(gid)
		if !ok || err != nil {
			continue
		}
		h := m.here(g)
		if err := change(func(r *record) {
			if now, ok := r.Mine[gid]; ok && now.Here == nil && now.ID == m.ID && now.Version == m.Version {
				if now.Here = &h; isSum(s, now.Sum) {
					now.Sum = sumOf(s)
				}
				r.Mine[gid] = now
			}
		}); err != nil {
			log.Printf("groups: what %s is named after its share wasn't kept: %v", gid, err)
		}
	}
}
