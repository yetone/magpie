package gui

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/stats"
)

// Sharing a routing group on usemagpie.ai (internal/groupshare): the
// Routing page's Share… sheet, its import preview, its gallery and the
// author's newer versions, as actions of POST /api/groups/{action}.

// groupShareBody is what those actions read of the request, beside the
// group's id (Group.ID).
type groupShareBody struct {
	// publish: what the user says of the group shared
	Meta groupshare.Meta `json:"meta"`
	// preview, import: the members the user sent elsewhere ("" left out),
	// by the member the shared group names (provider.ImportShared); one
	// this magpie has none of and the user said nothing of goes to the
	// nearest model here (provider.WithNear)
	Use map[string]string `json:"use"`
	// import: the shared group's id on usemagpie.ai, fetched again rather
	// than taken from the page; like: the one liked
	Source string `json:"source"`
	// preview, import: the group of the user's it replaces, by id: the
	// one imported from Source, taking the author's newer version
	Into string `json:"into"`
	// community: the gallery's order ("top", "new"), search and page
	Sort string `json:"sort"`
	Q    string `json:"q"`
	Page int    `json:"page"`
	// passover: the version of the source the user passed over; restore:
	// the version of the group's history it goes back to
	// (provider.RestoreGroup)
	Version int `json:"version"`
	// publish: the version another computer shared, put over with the
	// group as it is here (groupshare.NewerError); 0 never goes over one
	Over int `json:"over"`
}

// previewJSON is preview's answer: the shared group read (Text, as
// import takes it), where it came from, and what importing it would make
// here.
//
// Manage: the text is the management token of the share in Source
// (groupshare.Check), and Into the group here it looks to belong to. The
// token itself isn't in the answer.
type previewJSON struct {
	Text   string                `json:"text"`
	Manage bool                  `json:"manage,omitempty"`
	Source *groupshare.Page      `json:"source,omitempty"`
	Plan   provider.ImportPlan   `json:"plan"`
	Into   string                `json:"into,omitempty"`
	Shared *provider.SharedGroup `json:"shared"`
}

// useFor is what shared group s is imported with: the user's picks (use),
// the nearest model for a member that isn't here, and for a pattern whose
// provider isn't, over, what the group it replaces has for it.
func useFor(s provider.SharedGroup, use map[string]string, over bool) map[string]string {
	var kept map[string]string
	if over {
		kept = groupshare.Patterns(s.Group.ID)
	}
	return provider.WithPatterns(s, provider.WithNear(s, use), kept, over)
}

func importShared(s provider.SharedGroup, use map[string]string, over bool) (provider.Imported, error) {
	res, err := provider.ImportShared(s, useFor(s, use, over), over)
	if err == nil {
		err = groupshare.KeepPatterns(res.ID, res.Patterns)
	}
	return res, err
}

// sharedFrom is the shared group text names: a link to one on
// usemagpie.ai, fetched, or the group as text.
func sharedFrom(ctx context.Context, text string) (provider.SharedGroup, *groupshare.Page, error) {
	if groupshare.IsToken(text) {
		return provider.SharedGroup{}, nil, groupshare.ErrIsToken
	}
	if id := groupshare.LinkID(text); id != "" {
		p, err := groupshare.Fetch(ctx, id)
		if err != nil {
			return provider.SharedGroup{}, nil, err
		}
		s, err := provider.ReadShared(mustJSON(p.Group))
		return s, &p, err
	}
	s, err := provider.ReadShared(text)
	return s, nil, err
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// groupShareAction answers the sharing actions; false for any other.
func groupShareAction(rw http.ResponseWriter, r *http.Request, action, gid, text string, replace, on bool, b groupShareBody) bool {
	ctx := r.Context()
	switch action {
	case "publish":
		m, err := groupshare.PublishOver(ctx, gid, b.Meta, b.Over)
		if err != nil {
			fail(rw, err)
			return true
		}
		st := groupsState()
		st.Published = &m
		writeJSON(rw, st)
	case "unpublish":
		if err := groupshare.Unpublish(ctx, gid); err != nil {
			fail(rw, err)
			return true
		}
		writeJSON(rw, groupsState())
	case "public":
		// what Share… would send, for the user to see before it goes
		s, err := provider.PublicGroup(gid)
		if err != nil {
			fail(rw, err)
			return true
		}
		writeJSON(rw, map[string]any{"shared": s})
	case "token":
		// the share's management token, for the user to carry to another
		// computer: a secret, answered to this alone and kept nowhere
		tok, err := groupshare.Token(gid)
		if err != nil {
			fail(rw, err)
			return true
		}
		rw.Header().Set("Cache-Control", "no-store")
		writeJSON(rw, map[string]string{"token": tok})
	case "status":
		// whether another computer updated or stopped the group's share
		was, err := groupshare.Look(ctx, gid)
		if err != nil {
			fail(rw, err)
			return true
		}
		out := map[string]any{"status": was}
		if was.Gone {
			out["groups"] = groupsState()
		}
		writeJSON(rw, out)
	case "manage":
		var added *provider.Imported
		m, err := groupshare.Manage(ctx, text, b.Into, func(p groupshare.Page) (string, error) {
			s, err := provider.ReadShared(mustJSON(p.Group))
			if err != nil {
				return "", err
			}
			s, _ = groupshare.Worded(s, &p, false)
			res, err := importShared(s, b.Use, false)
			added = &res
			return res.ID, err
		})
		if err != nil {
			fail(rw, err)
			return true
		}
		st := groupsState()
		st.Published, st.Imported = &m, added
		writeJSON(rw, st)
	case "preview":
		if groupshare.IsToken(text) && b.Source == "" {
			p, err := groupshare.Check(ctx, text)
			if err != nil {
				fail(rw, err)
				return true
			}
			s, err := provider.ReadShared(mustJSON(p.Group))
			if err != nil {
				fail(rw, err)
				return true
			}
			into, _ := groupshare.Belongs(p)
			named, _ := groupshare.Worded(s, &p, false)
			out := previewJSON{Manage: true, Source: &p, Plan: provider.PlanImport(named, useFor(s, b.Use, false), false), Into: into, Shared: &s}
			out.Source.Group = provider.SharedGroup{} // it is Shared
			writeJSON(rw, out)
			return true
		}
		s, page, err := sharedFrom(ctx, text)
		if b.Source != "" && page == nil {
			s, page, err = sharedFrom(ctx, b.Source)
		}
		if err != nil {
			fail(rw, err)
			return true
		}
		over := replace
		if b.Into != "" {
			s.Group.ID, over = b.Into, true
		}
		named, _ := groupshare.Worded(s, page, over)
		out := previewJSON{Text: mustJSON(s), Source: page, Plan: provider.PlanImport(named, useFor(s, b.Use, over), over), Into: b.Into, Shared: &s}
		if page != nil {
			out.Source.Group = provider.SharedGroup{} // it is Shared
		}
		writeJSON(rw, out)
	case "import":
		s, page, err := sharedFrom(ctx, text)
		if b.Source != "" {
			// the page as usemagpie.ai has it now, never as the GUI says
			s, page, err = sharedFrom(ctx, b.Source)
		}
		if err != nil {
			fail(rw, err)
			return true
		}
		over := replace
		if b.Into != "" {
			s.Group.ID, over = b.Into, true
		}
		s, own := groupshare.Worded(s, page, over)
		res, err := importShared(s, b.Use, over)
		if err != nil {
			fail(rw, err)
			return true
		}
		if page != nil {
			if err := groupshare.Imported(res.ID, *page, own); err != nil {
				fail(rw, err)
				return true
			}
		}
		st := groupsState()
		st.Imported = &res
		writeJSON(rw, st)
	case "community":
		g, err := groupshare.List(ctx, b.Sort, b.Q, b.Page)
		if err != nil {
			fail(rw, err)
			return true
		}
		writeJSON(rw, g)
	case "like":
		install, err := stats.InstallID()
		if err != nil {
			fail(rw, err)
			return true
		}
		n, err := groupshare.Like(ctx, install, b.Source, on)
		if err != nil {
			fail(rw, err)
			return true
		}
		writeJSON(rw, map[string]any{"likes": n, "liked": groupshare.Liked()})
	case "auto":
		// newer versions from the user's other computers taken unasked, or
		// not; one that waits already is taken now
		if err := groupshare.SetAuto(ctx, gid, on); err != nil {
			fail(rw, err)
			return true
		}
		if on {
			takeNewer(ctx)
		}
		writeJSON(rw, groupsState())
	case "updates":
		took := takeNewer(ctx)
		u, err := groupshare.Updates(ctx)
		if err != nil {
			// offline is no newer version, said nowhere
			u = map[string]groupshare.Update{}
		}
		out := map[string]any{"updates": u}
		if took {
			out["groups"] = groupsState()
		}
		writeJSON(rw, out)
	case "passover":
		if err := groupshare.PassOver(gid, b.Version); err != nil {
			fail(rw, err)
			return true
		}
		writeJSON(rw, groupsState())
	default:
		return false
	}
	return true
}

// takeNewer is whether a group set to it took a newer version just now;
// what fails is tried again in an hour, and shows on the group's row
// meanwhile.
func takeNewer(ctx context.Context) bool {
	took, err := groupshare.TakeNewer(ctx)
	if err != nil {
		log.Printf("groups: a newer shared version wasn't taken: %v", err)
	}
	return len(took) > 0
}

// groupGone is a shared group usemagpie.ai doesn't have, sharing off here,
// or a management token refused, as fail says it: a code, and the words
// the page says it in, an i18n.js key, which may name the group.
func groupGone(err error) (code, said, group string) {
	var here *groupshare.HereError
	var taken *groupshare.TakenError
	var newer *groupshare.NewerError
	switch {
	case errors.As(err, &here):
		return "share_here", "This computer manages this share already, with {group}", here.Group
	case errors.As(err, &taken):
		return "share_taken", "{group} is shared at a link of its own already", taken.Group
	case errors.As(err, &newer):
		return "share_newer", "A newer version was shared from another computer", ""
	case errors.Is(err, groupshare.ErrToken):
		return "share_token", "This management token is cut off or mistyped: copy it again", ""
	case errors.Is(err, groupshare.ErrNotItsToken):
		return "share_token", "This isn't the management token of the share it names: copy it again", ""
	case errors.Is(err, groupshare.ErrUnchecked):
		return "share_unchecked", "usemagpie.ai couldn't check this management token: try again later", ""
	case errors.Is(err, groupshare.ErrGone):
		return "group_gone", "This group is no longer shared: its author stopped sharing it, or it was taken down", ""
	case errors.Is(err, groupshare.ErrOff):
		return "share_off", "Sharing isn't available in this magpie", ""
	}
	return "", "", ""
}
