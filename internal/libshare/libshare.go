// Package libshare shares the Library's rules and sets of instructions on
// usemagpie.ai (site/libshares.js): a link anyone can open, and the
// Rules and Instructions markets, the ones shared there publicly, which
// the Library's Rules and Instructions tabs open.
//
// What goes out is the rule's name, the files it is for and its text, or
// the set's name and text: never the agents it is given to, a file of the
// user's own it is kept in, or anything else of the library. Text holding
// what looks like a key or token is refused (redact.Scrub). The user
// shares, never an agent, and nothing is sent by itself but the ids of the
// shared items imported here (Report, with the usage stats).
//
// shared-library.json, in magpie's folder and readable by the user alone,
// keeps the link of each item the user shared and the token that updates
// it or takes it down (usemagpie.ai keeps the token only hashed), and the
// link each imported item came from.
package libshare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/redirect"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skillscan"
)

// The kinds shared, as usemagpie.ai's paths name them.
const (
	Rules        = "rules"
	Instructions = "instructions"
)

// Site is where they are shared. MAGPIE_SHARE_SITE moves it, as it moves
// shared groups and artifacts, and a test names its own: a test never
// reaches the real site.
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

// ErrGone is a shared item usemagpie.ai doesn't have: taken down by its
// author, or on a report.
var ErrGone = errors.New("this was taken down on usemagpie.ai")

// ErrSecret is text that holds what looks like a key or token.
var ErrSecret = errors.New("the text holds what looks like a key or token: take it out before sharing")

// Meta is what the user says of an item they share.
type Meta struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	// Public lists it in the market; unlisted, only its link opens it
	Public bool `json:"public"`
}

// Mine is an item the user shared.
type Mine struct {
	Meta
	ID      string    `json:"id"` // on usemagpie.ai
	URL     string    `json:"url"`
	Token   string    `json:"token,omitempty"`
	Version int       `json:"version"`
	At      time.Time `json:"at"`
}

// From is the shared item one here was imported from.
type From struct {
	ID      string    `json:"id"`
	Version int       `json:"version"`
	Title   string    `json:"title,omitempty"`
	At      time.Time `json:"at"`
}

// Retired is the link an item removed from the library was shared at:
// kept with its token, so it is never lost, while one made later under
// the same name shares at a link of its own. The link stays up.
type Retired struct {
	Mine
	Key  string    `json:"key"`
	Gone time.Time `json:"gone"`
}

// record is shared-library.json. Its maps are by key: the kind, a colon
// and the rule's name or the set's id ("rules:testing").
type record struct {
	Mine    map[string]Mine `json:"mine,omitempty"`
	From    map[string]From `json:"from,omitempty"`
	Retired []Retired       `json:"retired,omitempty"`
	// Ever: an item was imported here once, so the daily report goes on,
	// saying none is used when those were removed
	Ever  bool     `json:"ever,omitempty"`
	Liked []string `json:"liked,omitempty"`
}

// Key is the record's key of a rule's name or a set's id.
func Key(kind, name string) string { return kind + ":" + name }

// mu is held over each read and write of shared-library.json, never over
// the network; talkMu over each talk with usemagpie.ai that changes a
// shared item, so two clicks never share one item twice.
var mu, talkMu sync.Mutex

func path() string { return filepath.Join(settings.Dir(), "shared-library.json") }

// read is shared-library.json; one that doesn't read is an error, never
// "none shared", which would share an item again under a second link.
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

// here is whether the library has the item key names; ok false when the
// library doesn't read.
func here() (func(key string) bool, bool) {
	rules, sets, ok := library.SharedItems()
	return func(key string) bool {
		kind, name, _ := strings.Cut(key, ":")
		switch kind {
		case Rules:
			return rules[name]
		case Instructions:
			return sets[name]
		}
		return false
	}, ok
}

// State is what the Library's tabs show of sharing: the items the user
// shared, with no token, and where those imported came from, by key, of
// the items still here.
type State struct {
	Shared map[string]Mine `json:"shared"`
	From   map[string]From `json:"from"`
	Liked  []string        `json:"liked"`
}

// Now is the State.
func Now() State {
	mu.Lock()
	r, _ := read()
	mu.Unlock()
	in, _ := here()
	st := State{Shared: map[string]Mine{}, From: map[string]From{}, Liked: orNone(r.Liked)}
	for k, m := range r.Mine {
		if in(k) {
			m.Token = ""
			st.Shared[k] = m
		}
	}
	for k, f := range r.From {
		if in(k) {
			st.From[k] = f
		}
	}
	return st
}

func orNone(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Item is a rule or a set of instructions as it is shared: the body
// usemagpie.ai keeps.
type Item struct {
	Magpie       string     `json:"magpie"` // "rule" or "instructions"
	Version      int        `json:"version"`
	Rule         *RuleItem  `json:"rule,omitempty"`
	Instructions *InstrItem `json:"instructions,omitempty"`
}

// RuleItem is a rule shared.
type RuleItem struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths,omitempty"`
	Body  string   `json:"body"`
}

// InstrSub is one sub-rule of a shared set of instructions, in order.
type InstrSub struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// InstrItem is a set of instructions shared.
type InstrItem struct {
	Name string     `json:"name"`
	Text string     `json:"text"`
	Subs []InstrSub `json:"subs,omitempty"`
}

// text is what the item says.
func (it Item) text() string {
	switch {
	case it.Rule != nil:
		return it.Rule.Body + "\n" + strings.Join(it.Rule.Paths, "\n")
	case it.Instructions != nil:
		var b strings.Builder
		b.WriteString(it.Instructions.Name)
		b.WriteByte('\n')
		b.WriteString(it.Instructions.Text)
		for _, s := range it.Instructions.Subs {
			b.WriteByte('\n')
			b.WriteString(s.Name)
			b.WriteByte('\n')
			b.WriteString(s.Text)
		}
		return b.String()
	}
	return ""
}

// Public is what Publish sends of the rule called name or the set of
// instructions with id name: for the user to see before it goes.
func Public(kind, name string) (Item, error) {
	var it Item
	switch kind {
	case Rules:
		r, err := library.RuleNamed(name)
		if err != nil {
			return it, err
		}
		it = Item{Magpie: "rule", Version: 1, Rule: &RuleItem{Name: r.Name, Paths: r.Paths, Body: r.Body}}
	case Instructions:
		n, text, subs, err := library.SetNamed(name)
		if err != nil {
			return it, err
		}
		if strings.TrimSpace(text) == "" {
			return it, errors.New("the set has no text to share")
		}
		var sharedSubs []InstrSub
		if len(subs) > 0 {
			sharedSubs = make([]InstrSub, len(subs))
			for i, s := range subs {
				sharedSubs[i] = InstrSub{Name: s.Name, Text: s.Text}
			}
		}
		it = Item{Magpie: "instructions", Version: 1, Instructions: &InstrItem{Name: n, Text: text, Subs: sharedSubs}}
	default:
		return it, fmt.Errorf("%q can't be shared", kind)
	}
	if s := it.text(); redact.Scrub(s) != s {
		return it, ErrSecret
	}
	return it, nil
}

// Publish shares the rule or set name on usemagpie.ai as Public has it,
// with meta: at a new link, or, shared already, at its link as its next
// version.
func Publish(ctx context.Context, kind, name string, meta Meta) (Mine, error) {
	site := Site()
	if site == "" {
		return Mine{}, ErrOff
	}
	if meta.Title = strings.TrimSpace(meta.Title); meta.Title == "" {
		return Mine{}, errors.New("a shared item needs a title")
	}
	it, err := Public(kind, name)
	if err != nil {
		return Mine{}, err
	}
	key := Key(kind, name)
	talkMu.Lock()
	defer talkMu.Unlock()
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil {
		return Mine{}, err
	}
	old, had := r.Mine[key]
	body, _ := json.Marshal(map[string]any{
		"title": meta.Title, "description": strings.TrimSpace(meta.Description),
		"author": strings.TrimSpace(meta.Author), "public": meta.Public, "item": it,
	})
	method, u, token := http.MethodPost, site+"/api/library/"+kind, ""
	if had {
		method, u, token = http.MethodPut, site+"/api/library/"+kind+"/"+old.ID, old.Token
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
		if err := change(func(r *record) { delete(r.Mine, key) }); err != nil {
			return Mine{}, err
		}
		return Mine{}, ErrGone
	}
	if err != nil {
		return Mine{}, err
	}
	m := Mine{Meta: meta, ID: got.ID, URL: got.URL, Token: got.Token, Version: got.Version, At: time.Now().UTC()}
	if had {
		m.ID, m.URL, m.Token = old.ID, old.URL, old.Token
	}
	if !ValidID(m.ID) || !strings.HasPrefix(m.URL, "https://") && !strings.HasPrefix(m.URL, site) || m.Token == "" || m.Version < 1 {
		// without the token: whoever has it may change or delete the item
		return Mine{}, fmt.Errorf("usemagpie.ai's answer doesn't read: id %q, link %q, version %d", m.ID, m.URL, m.Version)
	}
	err = change(func(r *record) {
		if r.Mine == nil {
			r.Mine = map[string]Mine{}
		}
		r.Mine[key] = m
	})
	if err != nil {
		return Mine{}, err
	}
	m.Token = ""
	return m, nil
}

// Unpublish takes the shared link of the rule or set name down; one not
// shared, or taken down already, is done.
func Unpublish(ctx context.Context, kind, name string) error {
	key := Key(kind, name)
	talkMu.Lock()
	defer talkMu.Unlock()
	mu.Lock()
	r, err := read()
	mu.Unlock()
	if err != nil {
		return err
	}
	m, ok := r.Mine[key]
	if !ok {
		return nil
	}
	site := Site()
	if site == "" {
		return ErrOff
	}
	status, err := ask(ctx, http.MethodDelete, site+"/api/library/"+kind+"/"+m.ID, m.Token, nil, nil)
	if err != nil && status != http.StatusNotFound {
		return err
	}
	return change(func(r *record) {
		if r.Mine[key].ID == m.ID {
			delete(r.Mine, key)
		}
	})
}

// Renamed carries what is recorded of a rule or set from its old name to
// its new one: the link it is shared at, and where it came from.
func Renamed(kind, old, name string) error {
	if old == "" || old == name {
		return nil
	}
	ok, nk := Key(kind, old), Key(kind, name)
	mu.Lock()
	defer mu.Unlock()
	r, err := read()
	if err != nil {
		return err
	}
	m, mine := r.Mine[ok]
	f, from := r.From[ok]
	if !mine && !from {
		return nil
	}
	if mine {
		delete(r.Mine, ok)
		r.Mine[nk] = m
	}
	if from {
		delete(r.From, ok)
		r.From[nk] = f
	}
	return write(r)
}

// Forget is what removing rules or sets leaves behind: where they came
// from is dropped, and the links they were shared at are set aside
// (Retired), so one made later under the same name shares at a link of
// its own. Nothing is written when none is recorded.
func Forget(kind string, names []string) error {
	mu.Lock()
	defer mu.Unlock()
	r, err := read()
	if err != nil {
		return err
	}
	changed := false
	for _, n := range names {
		k := Key(kind, n)
		if _, ok := r.From[k]; ok {
			delete(r.From, k)
			changed = true
		}
		if m, ok := r.Mine[k]; ok {
			r.Retired = append(r.Retired, Retired{Mine: m, Key: k, Gone: time.Now().UTC()})
			delete(r.Mine, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return write(r)
}

// Page is a shared item as usemagpie.ai has it.
type Page struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	Public      bool   `json:"public"`
	Version     int    `json:"version"`
	Updated     int64  `json:"updated,omitempty"`
	Item        Item   `json:"item"`
	Uses        int    `json:"uses,omitempty"`
	Likes       int    `json:"likes,omitempty"`
	// Liked here, and Imported: the key of the item here imported from
	// it (filled in by Fetch, not the site)
	Liked    bool   `json:"liked,omitempty"`
	Imported string `json:"imported,omitempty"`
	Mine     bool   `json:"mine,omitempty"`
	// Free: for a rule, a name it can be added under here, its own or
	// its own with -2, -3… (filled in by the page's API)
	Free string `json:"free,omitempty"`
	// Scan: what the skill check found in its text (Item.Check), nil
	// when nothing (filled in by Fetch)
	Scan *skillscan.Report `json:"scan,omitempty"`
}

func kindOK(kind string) bool { return kind == Rules || kind == Instructions }

// Fetch is shared item id of kind.
func Fetch(ctx context.Context, kind, id string) (Page, error) {
	var p Page
	site := Site()
	if site == "" {
		return p, ErrOff
	}
	if !kindOK(kind) || !ValidID(id) {
		return p, fmt.Errorf("%q is not a shared item's id", id)
	}
	status, err := ask(ctx, http.MethodGet, site+"/api/library/"+kind+"/"+id, "", nil, &p)
	if status == http.StatusNotFound {
		return p, ErrGone
	}
	if err != nil {
		return p, err
	}
	want := map[string]string{Rules: "rule", Instructions: "instructions"}[kind]
	if p.ID != id || p.Item.Magpie != want || kind == Rules && p.Item.Rule == nil || kind == Instructions && p.Item.Instructions == nil {
		return p, fmt.Errorf("usemagpie.ai's answer for %s doesn't read", id)
	}
	p.Kind = kind
	st := Now()
	mark(st, p.ID, &p.Liked, &p.Imported, &p.Mine)
	p.Scan = p.Item.Check()
	return p, nil
}

func mark(st State, id string, liked *bool, imported *string, mine *bool) {
	*liked = slices.Contains(st.Liked, id)
	for _, m := range st.Shared {
		*mine = *mine || m.ID == id
	}
	for k, f := range st.From {
		if f.ID == id {
			*imported = k
		}
	}
}

// Card is an item in a market.
type Card struct {
	ID          string   `json:"id"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Author      string   `json:"author,omitempty"`
	Version     int      `json:"version"`
	Updated     int64    `json:"updated,omitempty"`
	Name        string   `json:"name,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Excerpt     string   `json:"excerpt,omitempty"`
	Chars       int      `json:"chars,omitempty"`
	Uses        int      `json:"uses,omitempty"`
	Likes       int      `json:"likes,omitempty"`
	Mine        bool     `json:"mine,omitempty"`
	Imported    string   `json:"imported,omitempty"`
	Liked       bool     `json:"liked,omitempty"`
}

// Market is a page of a market.
type Market struct {
	Items []Card `json:"items"`
	More  bool   `json:"more,omitempty"`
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

// List is a page of kind's market: sort "top" (most used), "hot" (most
// popular this week), "liked" (most liked) or "new", any other top; q
// what the user searches for.
func List(ctx context.Context, kind, sort, q string, page int) (Market, error) {
	var g Market
	site := Site()
	if site == "" {
		return g, ErrOff
	}
	if !kindOK(kind) {
		return g, fmt.Errorf("there is no market of %q", kind)
	}
	v := url.Values{"sort": {sortOf(sort)}}
	if q = strings.TrimSpace(q); q != "" {
		v.Set("q", q)
	}
	if page > 0 {
		v.Set("page", fmt.Sprint(page))
	}
	if _, err := ask(ctx, http.MethodGet, site+"/api/library/"+kind+"?"+v.Encode(), "", nil, &g); err != nil {
		return g, err
	}
	st := Now()
	for i := range g.Items {
		c := &g.Items[i]
		mark(st, c.ID, &c.Liked, &c.Imported, &c.Mine)
	}
	if g.Items == nil {
		g.Items = []Card{}
	}
	return g, nil
}

// Imported records that the item key names here came from page.
func Imported(key string, page Page) error {
	return change(func(r *record) {
		if r.From == nil {
			r.From = map[string]From{}
		}
		r.From[key] = From{ID: page.ID, Version: page.Version, Title: page.Title, At: time.Now().UTC()}
		r.Ever = true
	})
}

// Like likes shared item id, or unlikes it, from install (this
// computer's random id, stats.InstallID): its likes after.
func Like(ctx context.Context, install, id string, on bool) (int, error) {
	site := Site()
	if site == "" {
		return 0, ErrOff
	}
	if !ValidID(id) {
		return 0, fmt.Errorf("%q is not a shared item's id", id)
	}
	var out struct {
		Likes int `json:"likes"`
	}
	body, _ := json.Marshal(map[string]any{"id": install, "item": id, "on": on})
	if _, err := ask(ctx, http.MethodPost, site+"/api/library/like", "", body, &out); err != nil {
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

// Report tells usemagpie.ai the shared items imported here that are
// still here, from install, for the markets' counts: with the usage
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
	in, ok := here()
	if !ok {
		// the library doesn't read: not "every one removed"
		return nil
	}
	ids := []string{}
	for k, f := range r.From {
		if in(k) && !slices.Contains(ids, f.ID) && len(ids) < 100 {
			ids = append(ids, f.ID)
		}
	}
	slices.Sort(ids)
	body, _ := json.Marshal(map[string]any{"id": install, "items": ids})
	_, err = ask(ctx, http.MethodPost, site+"/api/library/report", "", body, nil)
	return err
}

var idRe = lazyre.New(`^[a-z2-7]{12}$`)

// ValidID reports whether id is a shared item's id on usemagpie.ai.
func ValidID(id string) bool { return idRe.MatchString(id) }

// LinkID is the kind and id of the shared item in text: a link to its
// page (https://usemagpie.ai/r/<id> for a rule, /i/<id> for
// instructions) or a magpie://rule?id=<id> or magpie://instructions?id=
// link; "" for anything else.
func LinkID(text string) (kind, id string) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "usemagpie.ai/") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || strings.ContainsAny(text, " \n{") {
		return "", ""
	}
	switch strings.ToLower(u.Scheme) {
	case "magpie":
		host := strings.ToLower(u.Host + strings.Trim(u.Opaque+u.Path, "/"))
		id := u.Query().Get("id")
		if !ValidID(id) {
			return "", ""
		}
		switch host {
		case "rule":
			return Rules, id
		case "instructions":
			return Instructions, id
		}
	case "https", "http":
		site, _ := url.Parse(Site())
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if h != "usemagpie.ai" && (site == nil || site.Host == "" || u.Host != site.Host) {
			return "", ""
		}
		p := strings.TrimRight(u.Path, "/")
		if id, ok := strings.CutPrefix(p, "/r/"); ok && ValidID(id) {
			return Rules, id
		}
		if id, ok := strings.CutPrefix(p, "/i/"); ok && ValidID(id) {
			return Instructions, id
		}
	}
	return "", ""
}

// ask sends one request to usemagpie.ai, with token as its bearer when
// there is one, and reads its JSON answer into out: the status, and an
// error for one not 2xx, saying what the site said.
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
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return res.StatusCode, fmt.Errorf("usemagpie.ai: %s", e.Error)
		}
		return res.StatusCode, fmt.Errorf("usemagpie.ai: %s", res.Status)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return res.StatusCode, fmt.Errorf("usemagpie.ai's answer doesn't read: %v", err)
		}
	}
	return res.StatusCode, nil
}
