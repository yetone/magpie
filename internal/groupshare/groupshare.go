// Package groupshare shares routing groups on usemagpie.ai
// (site/groups.js; docs/subsystems/gateway-routing.md, "Sharing a
// group"): a link anyone can open, a gallery of the groups shared there
// publicly, and, for a group imported from a link, the author's newer
// version when there is one.
//
// What goes out is provider.PublicShare: no key, account, folder or name
// of a provider the user added; the user sees it before it goes. The user
// shares, never an agent, and nothing is sent by itself but the ids of the
// shared groups imported here (Report, with the usage stats).
//
// shared-groups.json, in magpie's folder and readable by the user alone,
// keeps the link of each group the user shared and the token that updates
// it or takes it down (usemagpie.ai keeps the token only hashed), and the
// link each imported group came from. The user can carry that token to
// another computer of theirs (token.go).
package groupshare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redirect"
	"github.com/yetone/magpie/internal/settings"
)

// Site is where groups are shared. MAGPIE_SHARE_SITE moves it, as it
// moves shared artifacts, and a test names its own: a test never reaches
// the real site.
var Site = func() string {
	if s := os.Getenv("MAGPIE_SHARE_SITE"); s != "" {
		return strings.TrimRight(s, "/")
	}
	if testing.Testing() {
		return ""
	}
	return "https://usemagpie.ai"
}

// ErrOff is sharing with no site to share on (a test that named none).
var ErrOff = errors.New("sharing is off here")

// bodyMost is the largest shared group the site takes (site/groups.js,
// MAX_BODY).
const bodyMost = 64 << 10

// ErrGone is a shared group usemagpie.ai doesn't have: taken down by its
// author, or on a report.
var ErrGone = errors.New("this shared group was taken down on usemagpie.ai")

// Meta is what the user says of a group they share.
type Meta struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	// Public lists it in the gallery; unlisted, only its link opens it
	Public bool `json:"public"`
}

// Mine is a group the user shared, by its id here.
type Mine struct {
	Meta
	ID    string `json:"id"` // on usemagpie.ai
	URL   string `json:"url"`
	Token string `json:"token,omitempty"`
	// Version is the one the group here came from: 0 when this computer
	// was given the token and can't say (Manage)
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	// Auto: a newer version another computer shares is taken unasked
	// (TakeNewer)
	Auto bool `json:"auto,omitempty"`
	// Sum is the content (sumOf) the group here had as Version, by which
	// one changed here since is told: "" when it can't be
	Sum string `json:"sum,omitempty"`
	// Here is what the group here goes by for Title and Description; nil
	// when an older magpie shared it (here)
	Here *Here `json:"here,omitempty"`
}

// From is the shared group a group here was imported from.
type From struct {
	ID      string    `json:"id"`
	Version int       `json:"version"`
	Title   string    `json:"title,omitempty"`
	At      time.Time `json:"at"`
	// Seen is the newest version the user was told of and passed over:
	// not offered again
	Seen int `json:"seen,omitempty"`
	// Here is Mine.Here of the group made of it
	Here *Here `json:"here,omitempty"`
}

// Retired is a link a group shared before it was removed: kept, with its
// token, so it is never lost; a group made later under the same id
// shares at a link of its own (#7883). The link stays up as it was.
type Retired struct {
	Mine
	Group string    `json:"group"` // its id here, when it was removed
	Gone  time.Time `json:"gone"`
}

type record struct {
	Mine    map[string]Mine `json:"mine,omitempty"`
	From    map[string]From `json:"from,omitempty"`
	Retired []Retired       `json:"retired,omitempty"`
	// Patterns is what each group here has for a pattern of its share whose
	// provider isn't here (provider.WithPatterns), by group and pattern
	Patterns map[string]map[string]string `json:"patterns,omitempty"`
	// Ever: a group was imported from a link here once, so the daily
	// report goes on, saying none is used when those were removed
	Ever bool `json:"ever,omitempty"`
	// Liked are the shared groups liked here, by their ids
	Liked []string `json:"liked,omitempty"`
}

// mu is held over each read and write of shared-groups.json, never over
// the network; talkMu is held over each talk with usemagpie.ai that
// changes a shared group, so two clicks never share one group twice.
var mu, talkMu sync.Mutex

// change has f change shared-groups.json, as read now.
func change(f func(r *record)) error {
	mu.Lock()
	defer mu.Unlock()
	r, err := read()
	if err != nil {
		return err
	}
	f(&r)
	return write(r)
}

func path() string { return filepath.Join(settings.Dir(), "shared-groups.json") }

func init() { provider.GroupsGone, provider.GroupRenamed = forget, renamed }

// renamed has what is kept of group from be kept of to, the id it goes by
// now: the link it is shared at stays its link, its followers with it.
func renamed(from, to string) { move(map[string]string{from: to}) }

func move(ids map[string]string) {
	mu.Lock()
	defer mu.Unlock()
	r, err := read()
	changed := false
	for from, to := range ids {
		if m, ok := r.Mine[from]; ok {
			if was, ok := r.Mine[to]; ok { // of a group that had the id before
				r.Retired = append(r.Retired, Retired{Mine: was, Group: to, Gone: time.Now().UTC()})
			}
			r.Mine[to], changed = m, true
			delete(r.Mine, from)
		}
		if f, ok := r.From[from]; ok {
			r.From[to], changed = f, true
			delete(r.From, from)
		}
		if p, ok := r.Patterns[from]; ok {
			r.Patterns[to], changed = p, true
			delete(r.Patterns, from)
		}
	}
	if err == nil && changed {
		err = write(r)
	}
	if err != nil {
		log.Printf("groups: %v: renamed groups %v lost their shared links", err, ids)
	}
}

// current is shared-groups.json and the ids of the user's groups here. A
// group renamed by a magpie that left its record behind gets it back: a
// record of a group that isn't here is of the one that went by its id
// before (Group.Former), when nothing else is kept of that one.
func current() (record, map[string]bool, error) {
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil || len(r.Mine)+len(r.From) == 0 {
		return r, nil, err
	}
	here, former := map[string]bool{}, map[string]string{}
	for _, g := range provider.Groups() {
		if g.Auto || g.Hidden {
			continue
		}
		here[g.ID] = true
		_, mine := r.Mine[g.ID]
		_, from := r.From[g.ID]
		for _, was := range g.Former {
			if !mine && !from {
				former[was] = g.ID
			}
		}
	}
	back := map[string]string{}
	for _, gid := range slices.Concat(slices.Collect(maps.Keys(r.Mine)), slices.Collect(maps.Keys(r.From))) {
		if to := former[gid]; to != "" && !here[gid] {
			back[gid] = to
		}
	}
	if len(back) == 0 {
		return r, here, nil
	}
	move(back)
	mu.Lock()
	defer mu.Unlock()
	r, err = read()
	return r, here, err
}

// forget is what a removed group leaves behind: where it was imported
// from is dropped, and the link it was shared at is set aside (Retired),
// so a group made later under its id is neither shared at that link as
// its next version nor told of that link's updates (#7883). Nothing is
// written when none of ids is recorded.
func forget(ids []string) {
	mu.Lock()
	defer mu.Unlock()
	r, err := read()
	if err != nil {
		log.Printf("groups: %v: removed groups %v keep their shared links", err, ids)
		return
	}
	changed := false
	for _, gid := range ids {
		if _, ok := r.From[gid]; ok {
			delete(r.From, gid)
			changed = true
		}
		if _, ok := r.Patterns[gid]; ok {
			delete(r.Patterns, gid)
			changed = true
		}
		if m, ok := r.Mine[gid]; ok {
			r.Retired = append(r.Retired, Retired{Mine: m, Group: gid, Gone: time.Now().UTC()})
			delete(r.Mine, gid)
			changed = true
		}
	}
	if !changed {
		return
	}
	if err := write(r); err != nil {
		log.Printf("groups: %v: removed groups %v keep their shared links", err, ids)
	}
}

// read is shared-groups.json; one that doesn't read is an error, never
// "none shared", which would share a group again under a second link.
func read() (record, error) {
	var r record
	b, err := os.ReadFile(path())
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("%s doesn't read: %v", path(), err)
	}
	return r, nil
}

func write(r record) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path()), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(path(), b); err != nil {
		return err
	}
	return os.Chmod(path(), 0o600)
}

// Shared is each group the user shared, by its id here, with no token:
// what the GUI shows. Groups no longer here are left out.
func Shared() map[string]Mine {
	r, here, _ := current()
	out := map[string]Mine{}
	for gid, m := range r.Mine {
		if here[gid] {
			m.Token = ""
			out[gid] = m
		}
	}
	return out
}

// Sources are the shared groups the groups here came from, by id here.
func Sources() map[string]From {
	r, here, _ := current()
	out := map[string]From{}
	for gid, f := range r.From {
		if here[gid] {
			out[gid] = f
		}
	}
	return out
}

func groupIDs() map[string]bool {
	out := map[string]bool{}
	for _, g := range provider.Groups() {
		if !g.Auto && !g.Hidden {
			out[g.ID] = true
		}
	}
	return out
}

// Publish shares group gid on usemagpie.ai as provider.PublicShare has
// it, with meta: at a new link, or, shared already, at its link, as its
// next version. When another computer put a newer version up there since
// the one the group here came from, nothing goes up: NewerError.
func Publish(ctx context.Context, gid string, meta Meta) (Mine, error) {
	return PublishOver(ctx, gid, meta, 0)
}

// PublishOver is Publish over version over of the link, which another
// computer put up and the user was told of (NewerError) and chose to
// replace; one newer still is told of too.
func PublishOver(ctx context.Context, gid string, meta Meta, over int) (Mine, error) {
	site := Site()
	if site == "" {
		return Mine{}, ErrOff
	}
	if meta.Title = strings.TrimSpace(meta.Title); meta.Title == "" {
		return Mine{}, errors.New("a shared group needs a title")
	}
	s, err := provider.PublicShare(gid)
	if err != nil {
		return Mine{}, err
	}
	g, _ := groupOf(gid)
	talkMu.Lock()
	defer talkMu.Unlock()
	r, _, err := current()
	if err != nil {
		return Mine{}, err
	}
	old, had := r.Mine[gid]
	meta.Description, meta.Author = strings.TrimSpace(meta.Description), strings.TrimSpace(meta.Author)
	send := map[string]any{
		"title": meta.Title, "description": meta.Description, "author": meta.Author, "public": meta.Public, "group": s,
	}
	method, u, token := http.MethodPost, site+"/api/groups", ""
	if had {
		method, u, token = http.MethodPut, site+"/api/groups/"+old.ID, old.Token
		if send["base"] = old.Version; over > 0 {
			send["base"] = over
		}
	}
	body, _ := json.Marshal(send)
	if len(body) > bodyMost && len(s.Models) > 0 {
		// the names of what its patterns match never keep a group from
		// being shared: they go as a number
		s.Models, s.Unnamed = nil, s.Unnamed+len(s.Models)
		send["group"] = s
		body, _ = json.Marshal(send)
	}
	var got struct {
		ID      string `json:"id"`
		URL     string `json:"url"`
		Token   string `json:"token"`
		Version int    `json:"version"`
	}
	status, err := ask(ctx, method, u, token, body, &got)
	if status == http.StatusNotFound && had {
		// taken down there: not shared again behind the user's back
		if err := change(func(r *record) { delete(r.Mine, gid) }); err != nil {
			return Mine{}, err
		}
		return Mine{}, ErrGone
	}
	var no *siteError
	if had && status == http.StatusConflict && errors.As(err, &no) && no.Version > 0 {
		// an update of this computer's whose answer was lost on its way
		// is there already, and is no other computer's; compared as sent,
		// so names an older magpie left there (provider.Publicly) are
		// never taken for already gone
		p, _, ferr := fetch(ctx, old.ID, old.Token)
		if ferr != nil || p.Version != no.Version || metaOf(p) != meta || p.Group.Group.Name != s.Group.Name || !sameGroup(s, p.Group) {
			return Mine{}, &NewerError{URL: old.URL, Version: no.Version}
		}
		got.Version, err = p.Version, nil
	}
	if err != nil {
		return Mine{}, err
	}
	m := Mine{Meta: meta, ID: got.ID, URL: got.URL, Token: got.Token, Version: got.Version, At: time.Now().UTC(), Auto: old.Auto, Sum: sumOf(s)}
	m.Here = sent(g, meta, old, had)
	if had {
		m.ID, m.URL, m.Token = old.ID, old.URL, old.Token
	}
	if !ValidID(m.ID) || !strings.HasPrefix(m.URL, "https://") && !strings.HasPrefix(m.URL, site) || m.Token == "" || m.Version < 1 {
		// never the token it gave
		return Mine{}, fmt.Errorf("usemagpie.ai's answer doesn't read: link %q, version %d", m.URL, m.Version)
	}
	err = change(func(r *record) {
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

// Unpublish takes group gid's shared link down; one not shared, or taken
// down already, is done.
func Unpublish(ctx context.Context, gid string) error {
	talkMu.Lock()
	defer talkMu.Unlock()
	r, _, err := current()
	if err != nil {
		return err
	}
	m, ok := r.Mine[gid]
	if !ok {
		// a link a removed group was shared at, by its link or id
		old, ok := retiredIn(r, gid)
		if !ok {
			return nil
		}
		m = old.Mine
	}
	site := Site()
	if site == "" {
		return ErrOff
	}
	status, err := ask(ctx, http.MethodDelete, site+"/api/groups/"+m.ID, m.Token, nil, nil)
	if err != nil && status != http.StatusNotFound {
		return err
	}
	return change(func(r *record) {
		if r.Mine[gid].ID == m.ID {
			delete(r.Mine, gid)
		}
		r.Retired = slices.DeleteFunc(r.Retired, func(o Retired) bool { return o.ID == m.ID })
	})
}

// RetiredLink is the link a removed group was shared at, by the link or
// its id (LinkID): still up, and taken down by Unpublish with it.
func RetiredLink(link string) (Retired, bool) {
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil {
		return Retired{}, false
	}
	o, ok := retiredIn(r, link)
	o.Token = "" // only Unpublish sends it
	return o, ok
}

func retiredIn(r record, link string) (Retired, bool) {
	if id := LinkID(link); id != "" {
		for _, o := range r.Retired {
			if o.ID == id {
				return o, true
			}
		}
	}
	return Retired{}, false
}

// Page is a shared group as usemagpie.ai has it.
type Page struct {
	ID          string               `json:"id"`
	URL         string               `json:"url"`
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	Author      string               `json:"author,omitempty"`
	Public      bool                 `json:"public"`
	Version     int                  `json:"version"`
	Updated     int64                `json:"updated,omitempty"`
	Group       provider.SharedGroup `json:"group,omitzero"`
	Uses        int                  `json:"uses,omitempty"`
	Likes       int                  `json:"likes,omitempty"`
}

// Shared is the page's group read as one pasted from a chat is
// (provider.ReadShared): the site's word for it is no more than its
// author's, so it is imported from this and never from Group.
func (p Page) Shared() (provider.SharedGroup, error) {
	b, err := json.Marshal(p.Group)
	if err != nil {
		return provider.SharedGroup{}, err
	}
	return provider.ReadShared(string(b))
}

// Fetch is shared group id.
func Fetch(ctx context.Context, id string) (Page, error) {
	p, _, err := fetch(ctx, id, "")
	return p, err
}

// fetch is shared group id, asked with token when there is one: yours is
// then whether it is the group's, nil when the answer doesn't say.
func fetch(ctx context.Context, id, token string) (p Page, yours *bool, err error) {
	site := Site()
	if site == "" {
		return p, nil, ErrOff
	}
	if !ValidID(id) {
		return p, nil, fmt.Errorf("%q is not a shared group's id", id)
	}
	var got struct {
		Page
		Yours *bool `json:"yours"`
	}
	status, err := ask(ctx, http.MethodGet, site+"/api/groups/"+id, token, nil, &got)
	if status == http.StatusNotFound {
		return p, nil, ErrGone
	}
	if err != nil {
		return p, nil, err
	}
	if got.ID != id || got.Group.Magpie != provider.ShareMark {
		return p, nil, fmt.Errorf("usemagpie.ai's answer for %s doesn't read", id)
	}
	return got.Page, got.Yours, nil
}

// Card is a group in the gallery.
type Card struct {
	ID          string   `json:"id"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Author      string   `json:"author,omitempty"`
	Version     int      `json:"version"`
	Updated     int64    `json:"updated,omitempty"`
	Members     []string `json:"members"`
	Routing     string   `json:"routing,omitempty"`
	Rules       int      `json:"rules,omitempty"`
	Uses        int      `json:"uses,omitempty"`
	Likes       int      `json:"likes,omitempty"`
	// Match are its patterns
	Match []string `json:"match,omitempty"`
	// Models are the models its patterns matched for its author, and
	// Unnamed how many more (provider.SharedGroup)
	Models  []string `json:"models,omitempty"`
	Unnamed int      `json:"unnamed,omitempty"`
	// Here is how many of the Of models it names this magpie can serve
	// (provider.SharedHere)
	Here int `json:"here"`
	Of   int `json:"of"`
	// Mine: one the user shared; Imported: the id of the group here
	// imported from it
	Mine     bool   `json:"mine,omitempty"`
	Imported string `json:"imported,omitempty"`
	Liked    bool   `json:"liked,omitempty"`
}

// Gallery is a page of the groups shared publicly.
type Gallery struct {
	Groups []Card `json:"groups"`
	More   bool   `json:"more,omitempty"`
}

// sortOf is sort when the site's list knows it, else top: site/'s
// ORDER in groups.js and libshares.js.
func sortOf(sort string) string {
	switch sort {
	case "hot", "liked", "new":
		return sort
	}
	return "top"
}

// countFor is how long a page of the gallery is counted for: what others
// put there doesn't hold up the page, and a group past it shows no count,
// as one that names no model.
var countFor = 5 * time.Second

// List is a page of the gallery: sort "top" (most used), "hot" (most
// popular this week), "liked" (most liked) or "new", any other top; q
// what the user searches for.
func List(ctx context.Context, sort, q string, page int) (Gallery, error) {
	var g Gallery
	site := Site()
	if site == "" {
		return g, ErrOff
	}
	v := url.Values{"sort": {sortOf(sort)}}
	if q = strings.TrimSpace(q); q != "" {
		v.Set("q", q)
	}
	if page > 0 {
		v.Set("page", fmt.Sprint(page))
	}
	if _, err := ask(ctx, http.MethodGet, site+"/api/groups?"+v.Encode(), "", nil, &g); err != nil {
		return g, err
	}
	mine, from, liked := Shared(), Sources(), Liked()
	at, count := time.Now(), provider.SharedCounter()
	for i := range g.Groups {
		c := &g.Groups[i]
		// two of the sharer's own providers are both "custom/*"
		var match []string
		for _, p := range c.Match {
			if !slices.Contains(match, p) {
				match = append(match, p)
			}
		}
		c.Match = match
		c.Liked = slices.Contains(liked, c.ID)
		for _, m := range mine {
			c.Mine = c.Mine || m.ID == c.ID
		}
		for gid, f := range from {
			if f.ID == c.ID {
				c.Imported = gid
			}
		}
		if time.Since(at) < countFor {
			c.Here, c.Of = count(provider.SharedGroup{Group: provider.Group{Members: c.Members, Match: c.Match}, Models: c.Models, Unnamed: c.Unnamed})
		}
	}
	if g.Groups == nil {
		g.Groups = []Card{}
	}
	return g, nil
}

// Imported records that group gid here was imported from page, for
// Updates to tell the user of the author's newer versions; one that is
// shared there by this computer (Mine) took a version another computer
// put up, and its next update is of that one. own is the words of it that
// stayed the user's (Worded).
func Imported(gid string, page Page, own Own) error {
	updates.Lock()
	updates.at = time.Time{}
	updates.Unlock()
	sum, here := sumHere(gid, page), words(gid, own)
	return change(func(r *record) {
		if m, ok := r.Mine[gid]; ok && m.ID == page.ID {
			m.Meta, m.Version, m.At, m.Sum = metaOf(page), page.Version, time.Now().UTC(), sum
			m.Here = here
			r.Mine[gid] = m
			return
		}
		if r.From == nil {
			r.From = map[string]From{}
		}
		r.From[gid] = From{ID: page.ID, Version: page.Version, Title: page.Title, At: time.Now().UTC(), Here: here}
		r.Ever = true
	})
}

// Patterns is what the user took group gid's shared patterns as, when it
// was imported (KeepPatterns).
func Patterns(gid string) map[string]string {
	mu.Lock()
	defer mu.Unlock()
	r, _ := read()
	return r.Patterns[gid]
}

// KeepPatterns keeps what group gid, just imported, has for the patterns
// of its share (provider.Imported.Patterns), so its next version has the
// same and not the share's again.
func KeepPatterns(gid string, use map[string]string) error {
	if len(use) == 0 && len(Patterns(gid)) == 0 {
		return nil
	}
	return change(func(r *record) {
		if r.Patterns == nil {
			r.Patterns = map[string]map[string]string{}
		}
		if r.Patterns[gid] = use; len(use) == 0 {
			delete(r.Patterns, gid)
		}
	})
}

// PassOver has the user not told of version of group gid's source again.
func PassOver(gid string, version int) error {
	return change(func(r *record) {
		if f, ok := r.From[gid]; ok {
			f.Seen = max(f.Seen, version)
			r.From[gid] = f
		}
	})
}

// Update is a newer version of the shared group a group here came from.
type Update struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Title   string `json:"title,omitempty"`
	// Own: this computer manages the share (Mine), so the version is one
	// another computer of the user's shared
	Own bool `json:"own,omitempty"`
}

// updates is what Updates asked last, by the shares' ids, kept an hour:
// the Routing page asks each time it opens.
var updates struct {
	sync.Mutex
	at  time.Time
	got map[string]Update
}

// Updates are the groups here whose shared group has a version newer than
// the one here, by id here: of one imported, than the one the user passed
// over too.
func Updates(ctx context.Context) (map[string]Update, error) {
	kept := func() (map[string]Update, bool) {
		updates.Lock()
		defer updates.Unlock()
		return updates.got, time.Since(updates.at) < time.Hour && updates.got != nil
	}
	if got, fresh := kept(); fresh {
		return newer(got), nil
	}
	// an update of this computer's on its way is no other computer's
	talkMu.Lock()
	defer talkMu.Unlock()
	if got, fresh := kept(); fresh {
		return newer(got), nil // asked while this one waited
	}
	var ids []string
	for _, m := range Shared() {
		ids = append(ids, m.ID)
	}
	for _, f := range Sources() {
		ids = append(ids, f.ID)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if Site() == "" || len(ids) == 0 {
		return map[string]Update{}, nil
	}
	got := map[string]Update{}
	// usemagpie.ai reads 50 at a time (site/groups.js), asked with no
	// other lock held: Imported and PassOver never wait on the network
	for some := range slices.Chunk(ids, 50) {
		list, err := versions(ctx, some)
		if err != nil {
			return nil, err
		}
		for _, u := range list {
			got[u.ID] = u
		}
	}
	updates.Lock()
	updates.at, updates.got = time.Now(), got
	updates.Unlock()
	return newer(got), nil
}

// seen puts a version asked for on its own (Look) into the answer Updates
// keeps, so a group's row says what its share sheet just said.
func seen(u Update) {
	updates.Lock()
	defer updates.Unlock()
	if updates.got != nil {
		updates.got = maps.Clone(updates.got) // the old one may be being read
		updates.got[u.ID] = u
	}
}

// newer is what got has newer than the groups here: those imported, past
// what each was imported at and passed over, and those shared from here,
// past the version each came from.
func newer(got map[string]Update) map[string]Update {
	out := map[string]Update{}
	for gid, f := range Sources() {
		if u, ok := got[f.ID]; ok && u.Version > max(f.Version, f.Seen) {
			out[gid] = u
		}
	}
	for gid, m := range Shared() {
		if u, ok := got[m.ID]; ok && u.Version > m.Version {
			u.Own = true
			out[gid] = u
		}
	}
	return out
}

// Like likes shared group id, or unlikes it, from install (this
// computer's random id, stats.InstallID): its likes after.
func Like(ctx context.Context, install, id string, on bool) (int, error) {
	site := Site()
	if site == "" {
		return 0, ErrOff
	}
	var out struct {
		Likes int `json:"likes"`
	}
	if !ValidID(id) {
		return 0, fmt.Errorf("%q is not a shared group's id", id)
	}
	body, _ := json.Marshal(map[string]any{"id": install, "group": id, "on": on})
	if _, err := ask(ctx, http.MethodPost, site+"/api/groups/like", "", body, &out); err != nil {
		return 0, err
	}
	err := change(func(r *record) {
		r.Liked = slices.DeleteFunc(r.Liked, func(l string) bool { return l == id })
		if on {
			r.Liked = append(r.Liked, id)
		}
	})
	return out.Likes, err
}

// Liked are the shared groups liked here.
func Liked() []string {
	mu.Lock()
	r, _ := read()
	mu.Unlock()
	if r.Liked == nil {
		return []string{}
	}
	return r.Liked
}

// Report tells usemagpie.ai the shared groups imported here that are
// still here, from install, for the gallery's counts: with the usage
// stats, and never when the user turned those off.
func Report(ctx context.Context, install string) error {
	site := Site()
	if site == "" {
		return nil
	}
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil || len(r.From) == 0 && !r.Ever {
		// nothing ever imported here: nothing to say, every day
		return err
	}
	ids := []string{}
	for _, f := range Sources() {
		if !slices.Contains(ids, f.ID) && len(ids) < 50 {
			ids = append(ids, f.ID)
		}
	}
	// none left is said too: the site counts this computer out of the
	// groups it removed
	slices.Sort(ids)
	body, _ := json.Marshal(map[string]any{"id": install, "groups": ids})
	_, err = ask(ctx, http.MethodPost, site+"/api/groups/report", "", body, nil)
	return err
}

var idRe = lazyre.New(`^[a-z2-7]{12}$`)

// ValidID reports whether id is a shared group's id on usemagpie.ai.
func ValidID(id string) bool { return idRe.MatchString(id) }

// LinkID is the shared group's id in text: a link to its page
// (https://usemagpie.ai/g/<id>), a magpie://group?id=<id> link, or the id
// alone; "" for anything else, a group shared as text included.
func LinkID(text string) string {
	text = strings.TrimSpace(text)
	if ValidID(text) {
		return text
	}
	if strings.HasPrefix(text, "usemagpie.ai/") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || strings.ContainsAny(text, " \n{") {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case provider.Scheme:
		host := strings.ToLower(u.Host + strings.Trim(u.Opaque+u.Path, "/"))
		if id := u.Query().Get("id"); host == "group" && ValidID(id) {
			return id
		}
	case "https", "http":
		site, _ := url.Parse(Site())
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if h != "usemagpie.ai" && (site == nil || site.Host == "" || u.Host != site.Host) {
			return ""
		}
		if id, ok := strings.CutPrefix(strings.TrimRight(u.Path, "/"), "/g/"); ok && ValidID(id) {
			return id
		}
	}
	return ""
}

// siteError is an answer of usemagpie.ai's that isn't 2xx: what it said,
// and the version it named beside it, the newest of a share (409).
type siteError struct {
	Said    string
	Version int
}

func (e *siteError) Error() string { return "usemagpie.ai: " + e.Said }

// ask sends one request to usemagpie.ai, with token as its bearer when
// there is one, and reads its JSON answer into out: the status, and an
// error for one not 2xx, saying what the site said (siteError).
func ask(ctx context.Context, method, u, token string, body []byte, out any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		// what a proxy keeps for anyone doesn't say whose the token is
		req.Header.Set("Cache-Control", "no-cache")
	}
	res, err := redirect.Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return res.StatusCode, err
	}
	if res.StatusCode/100 != 2 {
		var e struct {
			Error   string `json:"error"`
			Version int    `json:"version"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return res.StatusCode, &siteError{Said: e.Error, Version: e.Version}
		}
		return res.StatusCode, &siteError{Said: res.Status}
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return res.StatusCode, fmt.Errorf("usemagpie.ai's answer doesn't read: %v", err)
		}
	}
	return res.StatusCode, nil
}
