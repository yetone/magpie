package artifact

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Visitors' comments (docs/subsystems/artifacts.md, "Comments on a
// link"): what the people a shared link was sent to wrote on it. They live
// on usemagpie.ai; the owner's magpie keeps a copy, in visitors.json
// beside comments.json and never in it. comments.json is what an agent
// reads (artifact_comments, read_artifact, a run's prompt); a stranger's
// words reach none.

const (
	visitorsName = "visitors.json"
	// maxVisitorText is the most of one visitor's comment kept here, in
	// bytes: a site takes 2,000 characters
	maxVisitorText = 16 << 10
	maxVisitorName = 160
)

// visitorsFile is a copy of the link's comments. Threads of a link that
// ended stay, under its Link.
type visitorsFile struct {
	// Share is the link asked last, Seq the site's count of its writes
	// then
	Share string `json:"share,omitempty"`
	Seq   int64  `json:"seq,omitempty"`
	// Rev counts the writes here, so that a list asked for before one is
	// never put over it
	Rev int64 `json:"rev,omitempty"`
	// At is when the link was last read, give or take visitorsKept: what is
	// shown when it can't be
	At      time.Time `json:"at,omitzero"`
	Threads []Thread  `json:"threads"`
	// Runs are what an agent did with a thread, by its id: apart from the
	// threads, which each read of the link replaces
	Runs map[string]*visitorRun `json:"runs,omitempty"`
	// From is which computer a comment on the local network's link came
	// from, by the comment's id: a mark that says only which came from the
	// same one (lanFrom)
	From map[string]string `json:"from,omitempty"`
}

func visitorsPath(id string) string { return filepath.Join(folder(id), visitorsName) }

func readVisitors(id string) (visitorsFile, error) {
	var f visitorsFile
	if !ValidID(id) {
		return f, ErrNotFound
	}
	b, err := os.ReadFile(visitorsPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		// unknown, not empty: a write over it would lose what a link that
		// ended had
		return f, fmt.Errorf("%s: %w", visitorsPath(id), err)
	}
	return f, nil
}

// changeVisitors reads the copy, lets fn change it and writes it, under
// the store's lock; fn returning false leaves it.
func changeVisitors(id string, fn func(*visitorsFile) bool) error {
	defer lock()()
	if _, err := readMeta(id); err != nil {
		return err
	}
	f, err := readVisitors(id)
	if err != nil {
		return err
	}
	if !fn(&f) {
		return nil
	}
	f.Rev++
	if f.Threads == nil {
		f.Threads = []Thread{}
	}
	maps.DeleteFunc(f.Runs, func(tid string, _ *visitorRun) bool { return threadAt(f.Threads, tid) < 0 })
	if len(f.From) > 0 {
		there := map[string]bool{}
		for _, t := range f.Threads {
			for _, c := range t.Comments {
				there[c.ID] = true
			}
		}
		maps.DeleteFunc(f.From, func(cid, _ string) bool { return !there[cid] })
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(visitorsPath(id), b); err != nil {
		return err
	}
	os.Chmod(visitorsPath(id), 0o600)
	tell(Change{Artifact: id, Link: true})
	return nil
}

// LinkStamp moves whenever the artifact's link or its visitors' comments
// are written here, by this process or another. Apart from CommentsStamp,
// which agents wait on.
func LinkStamp(id string) string {
	st := ""
	for _, name := range []string{visitorsName, shareName, lanName} {
		if fi, err := os.Stat(filepath.Join(folder(id), name)); err == nil {
			st += fmt.Sprintf("%d-%d ", fi.ModTime().UnixNano(), fi.Size())
		}
	}
	return st
}

// linkComment and linkThread are a comment and a thread as the site has
// them (site/live.js, handleComments).
type linkComment struct {
	ID     string `json:"id"`
	Author string `json:"authorId"`
	Name   string `json:"authorName"`
	Owner  bool   `json:"owner"`
	Text   string `json:"text"`
	At     int64  `json:"at"`
}

type linkThread struct {
	ID       string        `json:"id"`
	Author   string        `json:"authorId"`
	Owner    bool          `json:"owner"`
	Resolved bool          `json:"resolved"`
	Created  int64         `json:"created"`
	Here     bool          `json:"here"`
	Version  int           `json:"version"`
	Anchor   *Anchor       `json:"anchor"`
	Label    string        `json:"label"`
	Quote    string        `json:"quote"`
	Comments []linkComment `json:"comments"`
}

var (
	linkIDRe = lazyre.New(`^[A-Za-z0-9_-]{1,64}$`)
	// linkPathRe is an element's path as runtime.js gives it (pathOf)
	linkPathRe = lazyre.New(`^(?:body|#[A-Za-z][A-Za-z0-9_-]*|` + pathStep + `)(?:>` + pathStep + `)*$`)
)

const pathStep = `[a-z][a-z0-9-]*:nth-of-type\([1-9][0-9]{0,5}\)`

// visitorText is a visitor's words as they are kept: plain text, with no
// control characters but newlines and tabs, and none that turns the text
// around or can't be seen.
func visitorText(s string, most int) string {
	s = Shown(strings.ToValidUTF8(s, ""))
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "")
	}
	return strings.TrimSpace(s)
}

// Shown is s without its control characters, but newlines and tabs, and
// without the characters that are drawn as nothing or turn what is around
// them, except where one does its work (works). A tag character or a
// variation selector carries a letter no one sees, and an agent reads it:
// the owner would send it words they weren't shown. site/live.js cleans
// what a link's visitors write the same way (HIDDEN).
func Shown(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return r != '\n' && r != '\t' && (unicode.IsControl(r) || unseen(r)) }) < 0 {
		return s
	}
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range rs {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) && (!unseen(r) || works(rs, i)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// unseen is whether r is drawn as nothing: Unicode's own list of such
// (Default_Ignorable_Code_Point), and the marks of an annotation.
func unseen(r rune) bool {
	if r < 0xad {
		return false
	}
	return unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) ||
		// the signs that go before a number in Arabic are drawn, and those
		// that place hieroglyphs move what is
		unicode.Is(unicode.Cf, r) && !unicode.Is(unicode.Prepended_Concatenation_Mark, r) && (r < 0x13430 || r > 0x1345f)
}

// works is whether rs[i], which is drawn as nothing, changes how the
// character before it is drawn: a joiner after a letter of a script that
// joins them, or between two emoji; the one that asks for an emoji's look;
// Mongolian's own; and the letters in the flags of England, Scotland and
// Wales. One of them alone, each time.
func works(rs []rune, i int) bool {
	at := func(j int) rune {
		if j < 0 || j >= len(rs) {
			return 0
		}
		return rs[j]
	}
	emoji := func(r rune) bool { return r >= 0x2190 && r <= 0x2bff || r >= 0x1f000 && r <= 0x1ffff }
	r, before := rs[i], at(i-1)
	switch {
	case r == 0x200c || r == 0x200d:
		if (before >= 0x600 && before <= 0x109f || before >= 0x1780 && before <= 0x18af) && !unseen(before) {
			return true
		}
		if before == 0xfe0f {
			before = at(i - 2)
		}
		return r == 0x200d && emoji(before) && emoji(at(i+1))
	case r == 0xfe0e || r == 0xfe0f:
		return emoji(before) || strings.ContainsRune("#*0123456789©®‼⁉™ℹ〰〽㊗㊙", before)
	case r >= 0x180b && r <= 0x180f:
		return before >= 0x1820 && before <= 0x18aa
	case r >= 0xe0061 && r <= 0xe007f:
		for j := i - 1; j >= max(0, i-6); j-- {
			if rs[j] == 0x1f3f4 {
				end := min(len(rs), j+7)
				flag := string(rs[j+1 : end])
				return flag == flagOf("gbeng") || flag == flagOf("gbsct") || flag == flagOf("gbwls")
			}
		}
	}
	return false
}

// flagOf is the tag characters that spell a part of a country after a black
// flag, and the one that ends them.
func flagOf(region string) string {
	return strings.Map(func(r rune) rune { return r + 0xe0000 }, region+"\x7f")
}

// kept is c as this computer keeps it. Who the owner is, is the site's
// word: a typed name is shown as a visitor's whatever it says.
func (c linkComment) kept(me string) (Comment, bool) {
	k := Comment{ID: c.ID, Author: c.Author, Text: visitorText(c.Text, maxVisitorText), At: time.UnixMilli(c.At).UTC()}
	if c.Owner {
		k.Author = me
	} else {
		k.Visitor = cmp.Or(plainLine(visitorText(strings.ReplaceAll(c.Name, "\n", " "), maxVisitorName), maxVisitorName), "?")
	}
	return k, linkIDRe.MatchString(c.ID) && k.Text != ""
}

func (t linkThread) kept(s *Share, me string) (Thread, bool) {
	k := Thread{ID: t.ID, Link: s.ID, Version: t.Version, Author: t.Author, Created: time.UnixMilli(t.Created).UTC(), Resolved: t.Resolved}
	if t.Owner {
		k.Author = me
	}
	if t.Version <= 0 && t.Here {
		k.Version = s.Version
	}
	if a, err := CheckAnchor(t.Anchor); err == nil && a != nil {
		// a name is the page's own word for a place, which no visitor gives;
		// a path that isn't one could be a sentence
		if a.Name = ""; linkPathRe.MatchString(a.Path) {
			k.Anchor, k.Label, k.Quote = a, plainLine(visitorText(t.Label, maxThreadLabel), maxThreadLabel), plainLine(visitorText(t.Quote, maxQuote), maxQuote)
		}
	}
	for _, c := range t.Comments {
		if c, ok := c.kept(me); ok {
			k.Comments = append(k.Comments, c)
		}
	}
	return k, linkIDRe.MatchString(t.ID) && len(k.Comments) > 0
}

// askLink asks for op on the comments of s's link, as its owner.
func askLink(ctx context.Context, s *Share, op map[string]any, out any) error {
	site := s.site()
	if site == "" {
		return errors.New("sharing is off here")
	}
	b, err := json.Marshal(op)
	if err != nil {
		return err
	}
	return gone(shareAsk(ctx, http.MethodPost, site+"/api/shares/"+s.ID+"/rt/comments", s, b, "application/json", out))
}

// linkSites is whether a share site takes comments pinned to a place, by
// its address: a site asked lately isn't asked again.
var linkSites = struct {
	sync.Mutex
	at map[string]linkSite
}{at: map[string]linkSite{}}

type linkSite struct {
	ok    bool
	until time.Time
}

// LinkComments is whether the site artifact id is shared on, or would be,
// takes comments on its links. One that says no is asked again in an hour,
// so a magpie running since before the site could finds out; an error is
// no answer.
func LinkComments(ctx context.Context, id string) (bool, error) {
	s, err := Shared(id)
	if err != nil {
		return false, err
	}
	site := ShareSite()
	if s != nil {
		site = s.site()
	} else if _, err := configuredShareSite(); err != nil && os.Getenv("MAGPIE_SHARE_SITE") == "" {
		return false, err
	}
	return linkCommentsAt(ctx, site)
}

func linkCommentsAt(ctx context.Context, site string) (bool, error) {
	if site == "" {
		return false, nil
	}
	linkSites.Lock()
	known, ok := linkSites.at[site]
	linkSites.Unlock()
	if ok && time.Now().Before(known.until) {
		return known.ok, nil
	}
	var got struct {
		Pins bool `json:"pins"`
	}
	status, err := shareAsk(ctx, http.MethodGet, site+"/api/shares", nil, nil, "", &got)
	if err != nil && (status < 400 || status >= 500 || status == http.StatusTooManyRequests || status == http.StatusRequestTimeout) {
		return false, err
	}
	now := linkSite{ok: err == nil && got.Pins, until: time.Now().Add(time.Hour)}
	if now.ok {
		now.until = time.Now().Add(24 * time.Hour)
	}
	linkSites.Lock()
	linkSites.at[site] = now
	linkSites.Unlock()
	return now.ok, nil
}

// visitorsEvery is how often an open page asks for its link's comments.
var visitorsEvery = time.Minute

const (
	// visitorsMost is the longest between two asks of a site that keeps
	// failing
	visitorsMost = 15 * time.Minute
	// visitorsOff is how long a link that takes none isn't asked again:
	// another of the owner's computers may have invited them
	visitorsOff = 15 * time.Minute
	// visitorsKept is how old the copy's At may be before it is written
	// again with nothing else to write
	visitorsKept    = 10 * time.Minute
	visitorsTimeout = 20 * time.Second
)

// linkRead is how reading one link's comments goes, in this process,
// whoever looks at the page.
type linkRead struct {
	asking sync.Mutex // one ask at a time
	sync.Mutex
	link   string // the share this is about, by its id
	at     time.Time
	next   time.Time
	wait   time.Duration
	failed bool
	off    bool // the last answer said the link takes no comments
}

var linkReads sync.Map // artifact id → *linkRead

func linkReadOf(id string) *linkRead {
	r, _ := linkReads.LoadOrStore(id, &linkRead{})
	return r.(*linkRead)
}

// FollowVisitors keeps the copy up to the link's comments until ctx ends:
// while the page is open.
func FollowVisitors(ctx context.Context, id string) {
	tick := time.NewTicker(visitorsEvery)
	defer tick.Stop()
	for {
		PullVisitors(ctx, id, false)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// PullVisitors brings the copy up to the link's comments, unless they were
// asked for lately (now asks all the same) or another ask is on its way. A
// site that fails is asked less and less. How it went is ListAll's to say.
func PullVisitors(ctx context.Context, id string, now bool) {
	s, err := Shared(id)
	if err != nil || s == nil || s.site() == "" {
		return
	}
	r := linkReadOf(id)
	if !r.asking.TryLock() {
		return
	}
	defer r.asking.Unlock()
	r.Lock()
	if r.link != s.ID {
		r.link, r.at, r.next, r.wait, r.failed, r.off = s.ID, time.Time{}, time.Time{}, 0, false, false
	}
	from := time.Now()
	early := from.Add(visitorsEvery / 10).Before(r.next)
	if r.off && s.Comments != nil && *s.Comments {
		early = false // invited since
	}
	r.Unlock()
	if early && !now {
		return
	}
	ask, stop := context.WithTimeout(ctx, visitorsTimeout)
	defer stop()
	ok, err := linkCommentsAt(ask, s.site())
	on := false
	if err == nil && ok {
		if _, _, err = pullVisitors(ask, id, s); err == nil {
			if s, _ := Shared(id); s != nil {
				on = s.Comments != nil && *s.Comments
			}
		}
	}
	if errors.Is(err, errShareNotFound) {
		linkGone(id, s.ID)
		return
	}
	if err != nil && ctx.Err() != nil {
		return // the page closed: nothing the site did
	}
	r.Lock()
	was := r.failed
	// a site that never said it takes comments failed at nothing
	r.failed = err != nil && (ok || s.Comments != nil)
	if err != nil {
		r.wait = min(max(2*r.wait, visitorsEvery), visitorsMost)
	} else if r.wait, r.at, r.off = visitorsEvery, time.Now(), !on; r.off {
		r.wait = visitorsOff
	}
	r.next = from.Add(r.wait)
	turned := was != r.failed
	r.Unlock()
	if turned {
		tell(Change{Artifact: id, Link: true})
	}
}

// linkGone is a link taken down elsewhere, by another of the owner's
// computers say: it isn't shared from here any more either.
func linkGone(id, sid string) {
	shareMu.Lock()
	defer shareMu.Unlock()
	if s, err := Shared(id); err == nil && s != nil && s.ID == sid {
		sharedGone(id, errShareNotFound)
	}
}

// pullVisitors asks for the comments of link s in any case: the site's
// count of what was written there, and whether the copy is of that.
func pullVisitors(ctx context.Context, id string, s *Share) (seq int64, whole bool, err error) {
	had, err := readVisitors(id)
	if err != nil {
		return 0, false, err
	}
	me, err := viewerID()
	if err != nil {
		return 0, false, err
	}
	ask := map[string]any{"op": "list"}
	if had.Share == s.ID {
		ask["seq"] = had.Seq
	}
	var got struct {
		Seq     *int64       `json:"seq"`
		On      bool         `json:"on"`
		Same    bool         `json:"same"`
		Threads []linkThread `json:"threads"`
	}
	if err := askLink(ctx, s, ask, &got); err != nil {
		return 0, false, err
	}
	if got.Seq == nil || got.Same && ask["seq"] != *got.Seq {
		return 0, false, errors.New("the site's answer about the link's comments doesn't read")
	}
	var now []Thread
	for _, t := range got.Threads {
		if t, ok := t.kept(s, me); ok {
			now = append(now, t)
		}
	}
	at := time.Now().UTC().Truncate(time.Second)
	if whole = got.Same; !whole || at.Sub(had.At) > visitorsKept {
		err := changeVisitors(id, func(f *visitorsFile) bool {
			if f.Rev != had.Rev {
				// written meanwhile, by a pull or by the owner's own word on
				// the link: the next one has it all
				return false
			}
			f.At = at
			if got.Same {
				return true
			}
			if whole = true; f.Share == "" && len(now) == 0 && !got.On {
				return false // a link that takes none, and never did
			}
			f.Share, f.Seq = s.ID, *got.Seq
			f.Threads = append(slices.DeleteFunc(f.Threads, func(t Thread) bool { return t.Link == s.ID }), now...)
			return true
		})
		if err != nil {
			return 0, false, err
		}
	}
	return *got.Seq, whole, changeShare(id, s.ID, func(s *Share) bool {
		was := s.Comments
		s.Comments = &got.On
		return was == nil || *was != got.On
	})
}

// Invite is how the viewer may have the artifact's link take comments.
type Invite struct {
	// Can is whether the share site takes them; On, whether the link does
	Can bool `json:"can"`
	On  bool `json:"on"`
	// URL is the link, "" when it isn't shared; Host, where the page is
	// opened, or would be
	URL  string `json:"url,omitempty"`
	Host string `json:"host,omitempty"`
}

// LinkInvite is the artifact's Invite. A site that can't be asked takes
// none, but on a link known to: that one is stopped from here all the same.
func LinkInvite(ctx context.Context, id string) Invite {
	s, err := Shared(id)
	if err != nil {
		return Invite{}
	}
	at := ShareSite()
	if at == defaultShareURL {
		at = sharePages
	}
	var in Invite
	if s != nil {
		in.URL, in.On, at = s.URL, s.Comments != nil && *s.Comments, s.URL
	}
	if u, err := url.Parse(at); err == nil {
		in.Host = u.Host
	}
	in.Can = in.On
	if ok, err := LinkComments(ctx, id); err == nil {
		in.Can = in.Can || ok
	}
	return in
}

// keepVisitors is the copy taken before the link ends, whole or not at
// all: what it returns is the site's count the copy was made at.
func keepVisitors(ctx context.Context, id string, s *Share) (int64, error) {
	for range 5 {
		if seq, whole, err := pullVisitors(ctx, id, s); err != nil || whole {
			return seq, err
		}
	}
	return 0, errors.New("the link's comments kept changing while they were read")
}

// LinkState is how the artifact's link and its comments stand, for the
// viewer.
type LinkState struct {
	// On is whether the link takes comments
	On bool `json:"on"`
	// At is when they were last read; nil when never
	At *time.Time `json:"at,omitempty"`
	// Failed: the last ask failed, so what is listed is as of At
	Failed bool `json:"failed,omitempty"`
	// Held is the newest version while the link waits for the viewer to
	// give it that (held)
	Held int `json:"held,omitempty"`
}

// ListAll is what the viewer lists on version n of a: its own threads, and
// the link's. link is nil for an artifact with no link that takes comments,
// has some or waits for a version. The link's own that can't be read never
// take the viewer's from the list.
func ListAll(a *Artifact, n int) (list []ListedThread, link *LinkState, err error) {
	ts, err := Threads(a.ID)
	if err != nil {
		return nil, nil, err
	}
	f, err := visitorsNow(a.ID)
	s, serr := Shared(a.ID)
	l, lerr := LANShared(a.ID)
	if err != nil || serr != nil || lerr != nil {
		return ListThreads(a, ts, n), &LinkState{Failed: true}, nil
	}
	// a link takes comments, or it is shared on the local network
	siteOn := s != nil && s.Comments != nil && *s.Comments
	on, drafts := map[string]bool{}, map[string]*Draft{}
	for _, v := range f.Threads {
		if threadAt(ts, v.ID) >= 0 {
			continue // never over one of the viewer's own
		}
		on[v.ID], drafts[v.ID] = s != nil && s.ID == v.Link && (siteOn || l == nil) || l != nil && l.ID == v.Link, f.listed(&v)
		ts = append(ts, v)
	}
	slices.SortStableFunc(ts, func(a, b Thread) int { return a.Created.Compare(b.Created) })
	list = ListThreads(a, ts, n)
	for i, t := range list {
		list[i].OnLink, list[i].Draft = on[t.ID], drafts[t.ID]
	}
	heldLAN := 0
	if l != nil && l.shown(a) != a.Latest().N {
		heldLAN = a.Latest().N
	}
	if s == nil {
		if l == nil {
			return list, nil, nil
		}
		// nothing to read elsewhere: its comments are written here
		now := time.Now().UTC().Truncate(time.Second)
		return list, &LinkState{On: true, At: &now, Held: heldLAN}, nil
	}
	link = &LinkState{On: siteOn || l != nil, Held: heldLAN}
	if held(a, s.Version) {
		link.Held = a.Latest().N
	}
	at := f.At
	if f.Share != s.ID {
		at = time.Time{}
	}
	r := linkReadOf(a.ID)
	r.Lock()
	if r.link == s.ID {
		if link.Failed = r.failed; r.at.After(at) {
			at = r.at
		}
	}
	r.Unlock()
	if !link.On && link.Held == 0 && !(link.Failed && s.Comments == nil) && !slices.ContainsFunc(f.Threads, func(t Thread) bool { return t.Link == s.ID }) {
		return list, nil, nil
	}
	if !at.IsZero() {
		link.At = &at
	}
	return list, link, nil
}

// VisitorThread is thread tid when it is a visitor's, as this computer has
// it: nil for one of the viewer's own.
func VisitorThread(id, tid string) (*Thread, error) {
	ts, err := readThreads(id)
	if err != nil || threadAt(ts, tid) >= 0 {
		return nil, err
	}
	f, err := readVisitors(id)
	if err != nil {
		return nil, err
	}
	if i := threadAt(f.Threads, tid); i >= 0 {
		return &f.Threads[i], nil
	}
	return nil, nil
}

// onLink is the link thread t is on, while it is up.
func onLink(id string, t *Thread) (*Share, error) {
	s, err := Shared(id)
	if err != nil || s == nil || s.ID != t.Link {
		return nil, err
	}
	return s, nil
}

// LinkAway is whether err is the share site not being reached, or not
// working, rather than its answer.
func LinkAway(err error) bool {
	var ue *url.Error
	var se *SiteError
	return errors.As(err, &ue) || errors.As(err, &se) && se.Status >= 500
}

// linkSaysGone is whether the link no longer has what was asked of it.
func linkSaysGone(err error) bool {
	var se *SiteError
	return errors.Is(err, errShareNotFound) || errors.As(err, &se) && se.Status == http.StatusNotFound && se.Code == "not_found"
}

// errLinkClosed answers a reply on a link that takes none any more.
var errLinkClosed = &CommentError{Code: "link_closed", Message: "the link takes no comments any more"}

// ReplyVisitor posts the owner's reply in t, on the link: everyone there
// reads it. A link stopped or taken down elsewhere is known for one from
// then on.
func ReplyVisitor(ctx context.Context, id string, t *Thread, text string) (Comment, error) {
	s, err := onLink(id, t)
	if err != nil {
		return Comment{}, err
	}
	me, err := viewerID()
	if err != nil {
		return Comment{}, err
	}
	if s == nil {
		return replyLAN(id, t, me, text)
	}
	var got struct {
		Reply linkComment `json:"reply"`
	}
	if err := askLink(ctx, s, map[string]any{"op": "reply", "thread": t.ID, "text": text}, &got); err != nil {
		var se *SiteError
		switch {
		case errors.Is(err, errShareNotFound):
			linkGone(id, s.ID)
			return Comment{}, errLinkClosed
		case errors.As(err, &se) && se.Code == "comments_off":
			no := false
			changeShare(id, s.ID, func(s *Share) bool { s.Comments = &no; return true })
			return Comment{}, errLinkClosed
		}
		return Comment{}, err
	}
	c, ok := got.Reply.kept(me)
	if !ok {
		return Comment{}, errors.New("the site's answer to the reply doesn't read")
	}
	return c, addReply(id, t.ID, c)
}

// addReply keeps c in thread tid, once.
func addReply(id, tid string, c Comment) error {
	return changeVisitors(id, func(f *visitorsFile) bool {
		i := threadAt(f.Threads, tid)
		if i < 0 || slices.ContainsFunc(f.Threads[i].Comments, func(o Comment) bool { return o.ID == c.ID }) {
			return false
		}
		f.Threads[i].Comments = append(f.Threads[i].Comments, c)
		return true
	})
}

// ResolveVisitor marks t resolved or open, on the link while it is up and
// here.
func ResolveVisitor(ctx context.Context, id string, t *Thread, resolved bool) error {
	s, err := onLink(id, t)
	if err != nil {
		return err
	}
	if s != nil {
		if err := askLink(ctx, s, map[string]any{"op": "resolve", "thread": t.ID, "resolved": resolved}, nil); err != nil && !linkSaysGone(err) {
			return err
		}
	}
	return changeVisitors(id, func(f *visitorsFile) bool {
		i := threadAt(f.Threads, t.ID)
		if i < 0 || f.Threads[i].Resolved == resolved {
			return false
		}
		f.Threads[i].Resolved = resolved
		return true
	})
}

// DeleteVisitor deletes t, or comment cid of it, on the link while it is
// up and here.
func DeleteVisitor(ctx context.Context, id string, t *Thread, cid string) error {
	s, err := onLink(id, t)
	if err != nil {
		return err
	}
	if cid != "" && !slices.ContainsFunc(t.Comments, func(c Comment) bool { return c.ID == cid }) {
		return notFound("comment")
	}
	if s != nil {
		if err := askLink(ctx, s, map[string]any{"op": "delete", "thread": cmp.Or(cid, t.ID)}, nil); err != nil && !linkSaysGone(err) {
			return err
		}
	}
	return changeVisitors(id, func(f *visitorsFile) bool {
		i := threadAt(f.Threads, t.ID)
		if i < 0 {
			return false
		}
		if cid == "" || cid == f.Threads[i].Comments[0].ID {
			// the first one's is the thread, as on the site
			f.Threads = slices.Delete(f.Threads, i, i+1)
			return true
		}
		n := len(f.Threads[i].Comments)
		f.Threads[i].Comments = slices.DeleteFunc(f.Threads[i].Comments, func(c Comment) bool { return c.ID == cid })
		return len(f.Threads[i].Comments) < n
	})
}
