package groupshare

// A share's management token, carried by hand to another computer of the
// user's, so that one can update the share or stop it too
// (docs/subsystems/providers-accounts.md, "Routing groups"). Whoever has
// it can do both, so it leaves shared-groups.json only when the user asks
// for it (Token), goes to usemagpie.ai in a header and never in an
// address, and is in no error here.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// tokenHead begins a management token as it is carried: the head, the
// share's id, then what usemagpie.ai knows the share's keeper by. An
// older magpie's Import takes it for no group and says so without
// repeating it; internal/redact masks it by the head.
const tokenHead = "mgs_"

var tokenRe = lazyre.New(`^mgs_([a-z2-7]{12})_([A-Za-z0-9_-]{43})$`)

var (
	// ErrToken is a management token that doesn't read.
	ErrToken = errors.New("this management token is cut off or mistyped: copy it again")
	// ErrNotItsToken is one usemagpie.ai doesn't know the share by.
	ErrNotItsToken = errors.New("this isn't the management token of the share it names: copy it again")
	// ErrUnchecked is one usemagpie.ai couldn't be asked about, or that
	// something else answered for: never taken as good.
	ErrUnchecked = errors.New("usemagpie.ai couldn't check this management token: try again later")
	// ErrIsToken is a management token given where a group is.
	ErrIsToken = errors.New("this is a share's management token, not a group")
)

// HereError is a share this computer manages already, with Group.
type HereError struct{ Group string }

func (e *HereError) Error() string {
	return "this computer manages this share already, with " + e.Group
}

// TakenError is a group chosen for a share that has a link of its own.
type TakenError struct{ Group, URL string }

func (e *TakenError) Error() string {
	return e.Group + " is shared at a link of its own already: " + e.URL
}

// NewerError is an update of a share that another computer updated since
// the version this one's group came from: nothing went up. Version is the
// newest, for PublishOver.
type NewerError struct {
	URL     string
	Version int
}

func (e *NewerError) Error() string {
	return fmt.Sprintf("a newer version (%d) was shared from another computer", e.Version)
}

// IsToken reports whether text is a management token, one cut off
// included.
func IsToken(text string) bool { return strings.HasPrefix(strings.TrimSpace(text), tokenHead) }

// readToken is the share and the token in text; a terminal's line breaks
// in it are no part of it.
func readToken(text string) (id, token string, err error) {
	m := tokenRe.FindStringSubmatch(strings.Join(strings.Fields(text), ""))
	if m == nil {
		return "", "", ErrToken
	}
	return m[1], m[2], nil
}

// Token is the management token of the link group gid is shared at, for
// the user to carry to another computer.
func Token(gid string) (string, error) {
	r, _, err := current()
	if err != nil {
		return "", err
	}
	m, ok := r.Mine[gid]
	if !ok || m.Token == "" {
		return "", fmt.Errorf("%s isn't shared from this computer", nameOf(gid))
	}
	return tokenHead + m.ID + "_" + m.Token, nil
}

// nameOf is the name of group gid here, or its id.
func nameOf(gid string) string {
	for _, g := range provider.Groups() {
		if g.ID == gid && g.Name != "" {
			return g.Name
		}
	}
	return gid
}

// Check is the share text is the management token of, as usemagpie.ai has
// it now. Nothing changes, here or there: a token that doesn't read, one
// that isn't the share's, a share managed here already or taken down, and
// an answer that doesn't say are each an error.
func Check(ctx context.Context, text string) (Page, error) {
	p, _, err := check(ctx, text)
	return p, err
}

func check(ctx context.Context, text string) (p Page, token string, err error) {
	id, token, err := readToken(text)
	if err != nil {
		return p, "", err
	}
	r, _, err := current()
	if err != nil {
		return p, "", err
	}
	here := groupIDs()
	for gid, m := range r.Mine {
		if m.ID == id && here[gid] {
			return p, "", &HereError{Group: nameOf(gid)}
		}
	}
	p, yours, err := fetch(ctx, id, token)
	switch {
	case errors.Is(err, ErrGone), errors.Is(err, ErrOff):
		return p, "", err
	case err != nil:
		return p, "", fmt.Errorf("%w (%v)", ErrUnchecked, err)
	case yours == nil:
		return p, "", ErrUnchecked
	case !*yours:
		return p, "", ErrNotItsToken
	}
	return p, token, nil
}

// Belongs is the group here a share's page looks to belong to, by id: the
// one imported from it, or else the one with the id it had where it was
// shared, "" for neither; one shared at another link is never it. sure is
// false for a group that only has the id: its content isn't the share's.
func Belongs(p Page) (gid string, sure bool) {
	mu.Lock()
	r, _ := read()
	mu.Unlock()
	here := groupIDs()
	may := func(gid string) bool { return here[gid] && r.Mine[gid].ID == "" }
	var from []string
	for gid, f := range r.From {
		if f.ID == p.ID && may(gid) {
			from = append(from, gid)
		}
	}
	if len(from) > 0 {
		return slices.Min(from), true
	}
	if gid := p.Group.Group.ID; may(gid) {
		return gid, sameHere(gid, p)
	}
	return "", false
}

// Manage has this computer manage the share text is the management token
// of, with group gid here, or with the group add makes of the share for
// "". The version it is kept at is the one the group came from: the one it
// was imported at, the newest for one just added or whose content is the
// share's, and 0, no version, for any other, whose first update is then
// told of the version there (NewerError) and never goes over it unasked.
func Manage(ctx context.Context, text, gid string, add func(Page) (string, error)) (Mine, error) {
	talkMu.Lock()
	defer talkMu.Unlock()
	if gid != "" {
		if !groupIDs()[gid] {
			return Mine{}, fmt.Errorf("no group %q", gid)
		}
		r, _, err := current()
		if err != nil {
			return Mine{}, err
		}
		if m, ok := r.Mine[gid]; ok {
			if id, _, err := readToken(text); err != nil || id != m.ID {
				return Mine{}, &TakenError{Group: nameOf(gid), URL: m.URL}
			}
		}
	}
	p, token, err := check(ctx, text)
	if err != nil {
		return Mine{}, err
	}
	added := gid == ""
	if added {
		if gid, err = add(p); err != nil {
			return Mine{}, err
		}
	}
	m := Mine{Meta: metaOf(p), ID: p.ID, URL: Site() + "/g/" + p.ID, Token: token, At: time.UnixMilli(p.Updated).UTC()}
	if added || sameHere(gid, p) {
		m.Version, m.Sum = p.Version, sumHere(gid, p)
	}
	if added {
		m.Here = words(gid, Own{})
	} else if g, ok := groupOf(gid); ok {
		h := hereOf(g, p.Title, p.Description)
		m.Here = &h
	}
	err = change(func(r *record) {
		if f, ok := r.From[gid]; ok && f.ID == p.ID {
			if f.Here != nil {
				m.Here = f.Here
			}
			// its updates are this computer's own now, no author's to be
			// told of
			if m.Version == 0 {
				m.Version = f.Version
			}
			delete(r.From, gid)
		}
		for old, o := range r.Mine {
			if o.ID == p.ID {
				if old == gid { // pasted again
					m.Auto = m.Auto || o.Auto
					m.Here = cmp.Or(o.Here, m.Here)
				}
				delete(r.Mine, old) // a group no longer here (check)
			}
		}
		r.Retired = slices.DeleteFunc(r.Retired, func(o Retired) bool { return o.ID == p.ID })
		if r.Mine == nil {
			r.Mine = map[string]Mine{}
		}
		r.Mine[gid] = m
	})
	if err != nil {
		return Mine{}, err
	}
	m.Token = ""
	return m, nil
}

func metaOf(p Page) Meta {
	return Meta{Title: p.Title, Description: p.Description, Author: p.Author, Public: p.Public}
}

// Status is a share of this computer's as usemagpie.ai has it now.
type Status struct {
	// Newer is the version there, when it isn't the one the group here
	// came from: another computer updated the share
	Newer int `json:"newer,omitempty"`
	// Gone: stopped on another computer, or taken down
	Gone bool `json:"gone,omitempty"`
}

// Look asks usemagpie.ai for the version of the link group gid is shared
// at. One the site says it no longer has is set aside with its token
// (Retired), so the group reads as not shared and can be shared anew.
func Look(ctx context.Context, gid string) (Status, error) {
	// an update of this computer's on its way is no other computer's
	talkMu.Lock()
	defer talkMu.Unlock()
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil {
		return Status{}, err
	}
	m, ok := r.Mine[gid]
	if !ok {
		return Status{Gone: true}, nil // stopped here meanwhile
	}
	list, err := versions(ctx, []string{m.ID})
	if err != nil {
		return Status{}, err
	}
	for _, u := range list {
		if u.ID == m.ID {
			seen(u)
			if u.Version <= m.Version {
				return Status{}, nil
			}
			return Status{Newer: u.Version}, nil
		}
	}
	err = change(func(r *record) {
		if r.Mine[gid].ID == m.ID {
			r.Retired = append(r.Retired, Retired{Mine: m, Group: gid, Gone: time.Now().UTC()})
			delete(r.Mine, gid)
		}
	})
	return Status{Gone: true}, err
}

// versions is the newest version of each shared group in ids that
// usemagpie.ai has; an answer with no list in it is an error, never "none
// of them is there".
func versions(ctx context.Context, ids []string) ([]Update, error) {
	site := Site()
	if site == "" {
		return nil, ErrOff
	}
	var list struct {
		Groups []Update `json:"groups"`
	}
	if _, err := ask(ctx, http.MethodGet, site+"/api/groups?ids="+strings.Join(ids, ","), "", nil, &list); err != nil {
		return nil, err
	}
	if list.Groups == nil {
		return nil, errors.New("usemagpie.ai's answer doesn't read: it lists no groups")
	}
	return list.Groups, nil
}

// kept are what usemagpie.ai drops of a group that comes to it
// (site/groups.js, PRIVATE), and its id and name, which are each
// computer's own: no difference between two of them.
var kept = []string{"id", "name", "keys", "accounts", "redact", "note", "matched", "auto", "hidden", "disabled", "seen", "template", "former", "placed", "routedAt"}

// sameHere is whether group gid here is what p has. A share an older
// magpie made may name the user's own providers in places (Publicly):
// that is no difference.
func sameHere(gid string, p Page) bool {
	s, err := provider.PublicGroup(gid)
	if err != nil {
		return false
	}
	there, err := provider.Publicly(p.Group)
	return err == nil && sameGroup(s, there)
}

// sameGroup reports whether a and b are one group's content.
func sameGroup(a, b provider.SharedGroup) bool { return content(a) == content(b) }

// content is s without what is each computer's own (kept), but for those
// of it in but.
func content(s provider.SharedGroup, but ...string) string {
	raw, _ := json.Marshal(s.Group)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	for _, k := range kept {
		if !slices.Contains(but, k) {
			delete(m, k)
		}
	}
	out, _ := json.Marshal(m)
	return string(out)
}
