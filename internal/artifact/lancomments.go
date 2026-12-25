package artifact

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// The comments of a page shared on the local network. They are kept with
// the site's visitors' (visitors.json), under the link's own id, so what
// they are to the user and to their agents is the same: a stranger's words,
// listed apart, never an instruction (drafts.go). Who wrote one is this
// computer's word, by a cookie it signed; the rest is only ever text.

const (
	lanCookie  = "magpie-lan-guest"
	lanNameMax = 40
	lanTextMax = 2000
	// what one page takes, as on usemagpie.ai (site/live.js), and what one
	// computer may write in an hour
	lanCommentsMost = 1000
	lanCommentsEach = 200
	// of those, the ones from one address: a family's or an office's, which
	// may all come from their router's, and half of the page's
	lanCommentsFrom = 500
	lanWritesMost   = 300
)

// lanGuest is someone who gave themselves a name on a link.
type lanGuest struct {
	ID   string `json:"i"`
	Name string `json:"n"`
}

func lanGuestMAC(link, body string) (string, error) {
	k, err := pageSecret()
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("lan-guest:" + link + ":" + body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)), nil
}

func (g lanGuest) sign(link string) (string, error) {
	b, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(b)
	mac, err := lanGuestMAC(link, body)
	return body + "." + mac, err
}

// lanGuestOf is the guest r's cookie names, one signed here for this link:
// no other cookie is looked at. The browser sends the gateway's, at the
// same address, too.
func lanGuestOf(r *http.Request, link string) (lanGuest, bool) {
	for _, c := range r.CookiesNamed(lanCookie) {
		body, mac, _ := strings.Cut(c.Value, ".")
		want, err := lanGuestMAC(link, body)
		if err != nil || !same(want, mac) {
			continue
		}
		var g lanGuest
		if b, err := base64.RawURLEncoding.DecodeString(body); err == nil && json.Unmarshal(b, &g) == nil && linkIDRe.MatchString(g.ID) && g.Name != "" {
			return g, true
		}
	}
	return lanGuest{}, false
}

func lanNo(w *lanWriter, status int, code, message string) {
	lanJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// lanWrites is what one computer wrote in the hour from at.
type lanWrites struct {
	at time.Time
	n  int
}

func (s *lanServer) mayWrite(from netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for a, had := range s.wrote {
		if now.Sub(had.at) > time.Hour {
			delete(s.wrote, a)
		}
	}
	if s.wrote == nil {
		s.wrote = map[netip.Addr]*lanWrites{}
	}
	had := s.wrote[from]
	if had == nil {
		had = &lanWrites{at: now}
		s.wrote[from] = had
	}
	if had.n >= lanWritesMost {
		return false
	}
	had.n++
	return true
}

func lanBody(w *lanWriter, r *http.Request, most int64, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w.ResponseWriter, r.Body, most)).Decode(into); err != nil {
		lanNo(w, http.StatusBadRequest, "invalid_argument", "the request doesn't read")
		return false
	}
	return true
}

// guestName is a guest's name as it is kept: one plain line.
func guestName(s string) string {
	s = plainLine(visitorText(strings.ReplaceAll(s, "\n", " "), maxVisitorName), maxVisitorName)
	if r := []rune(s); len(r) > lanNameMax {
		s = strings.TrimSpace(string(r[:lanNameMax]))
	}
	return s
}

// name gives the guest a name others see, or another one.
func (s *lanServer) name(w *lanWriter, r *http.Request) {
	var ask struct {
		Name string `json:"name"`
	}
	if !lanBody(w, r, 4<<10, &ask) {
		return
	}
	name := guestName(ask.Name)
	if name == "" {
		lanNo(w, http.StatusBadRequest, "invalid_argument", "a name is required")
		return
	}
	if !s.mayWrite(addrOf(r.RemoteAddr)) {
		lanNo(w, http.StatusTooManyRequests, "rate_limited", "too many; try again later")
		return
	}
	g, ok := lanGuestOf(r, w.p.ID)
	if !ok {
		g.ID = newID()
	}
	g.Name = name
	v, err := g.sign(w.p.ID)
	if err != nil {
		lanNo(w, http.StatusInternalServerError, "internal", "the name couldn't be kept")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: lanCookie, Value: v, Path: "/" + w.p.Token + "/", MaxAge: 180 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	lanJSON(w, http.StatusOK, map[string]any{"me": map[string]string{"id": g.ID, "name": g.Name}})
}

type lanAsk struct {
	Op       string  `json:"op"`
	Thread   string  `json:"thread"`
	Text     string  `json:"text"`
	Version  *int    `json:"version"`
	Resolved bool    `json:"resolved"`
	Anchor   *Anchor `json:"anchor"`
	Label    string  `json:"label"`
	Quote    string  `json:"quote"`
}

// lanSaid is a thread as a guest reads it: the owner's words are the
// owner's, under no name, and what an agent made of it is nobody else's.
func lanSaid(t *ListedThread) linkThread {
	out := linkThread{ID: t.ID, Author: t.Author, Resolved: t.Resolved, Created: t.Created.UnixMilli(), Here: t.Here, Version: t.Version, Anchor: t.Anchor, Label: t.Label, Quote: t.Quote, Comments: []linkComment{}}
	for _, c := range t.Comments {
		out.Comments = append(out.Comments, lanSaidComment(c))
	}
	return out
}

func lanSaidComment(c Comment) linkComment {
	k := linkComment{ID: c.ID, Author: c.Author, Name: c.Visitor, Text: c.Text, At: c.At.UnixMilli()}
	if c.Visitor == "" {
		k.Owner, k.Author = true, "owner"
	}
	return k
}

// comments answers what a guest's view asks of the link's comments, with
// the site's words (handleComments in site/live.js): one drawer reads both.
func (s *lanServer) comments(w *lanWriter, r *http.Request) {
	var ask lanAsk
	if !lanBody(w, r, 32<<10, &ask) {
		return
	}
	me, known := lanGuestOf(r, w.p.ID)
	if ask.Op == "list" {
		// the stamp is of before they are read: no one who asks after a
		// change is given what was there before it
		at := fmt.Sprintf("said/%s/%d/%d/%s", w.p.ID, w.p.n, w.p.a.Latest().N, LinkStamp(w.p.a.ID))
		t, done, err := lanAnswers.get(r.Context(), at, addrOf(r.RemoteAddr), func(context.Context) (lanMade, error) { return lanList(w.p) })
		switch err {
		case nil:
			defer done()
			lanJSONText(w, http.StatusOK, t.b)
		case errLANBusy:
			lanNo(w, http.StatusServiceUnavailable, "unavailable", "too much is asked for at once; try again")
		default:
			lanNo(w, http.StatusInternalServerError, "internal", "the comments can't be read")
		}
		return
	}
	if !known {
		lanNo(w, http.StatusForbidden, "not_permitted", "a name is required")
		return
	}
	if !s.mayWrite(addrOf(r.RemoteAddr)) {
		lanNo(w, http.StatusTooManyRequests, "rate_limited", "too many; try again later")
		return
	}
	switch ask.Op {
	case "create", "reply":
		s.comment(w, me, addrOf(r.RemoteAddr), ask)
	case "resolve", "delete":
		s.settle(w, me, ask)
	default:
		lanNo(w, http.StatusBadRequest, "invalid_argument", "unknown comments op")
	}
}

// lanList is the comments of p's link, as every guest reads them.
func lanList(p *lanPage) (m lanMade, err error) {
	f, err := readVisitors(p.a.ID)
	if err != nil {
		return m, err
	}
	ts := slices.DeleteFunc(f.Threads, func(t Thread) bool { return t.Link != p.ID })
	said := []linkThread{}
	for _, t := range ListThreads(p.a, ts, p.n) {
		said = append(said, lanSaid(&t))
	}
	m.b, err = json.Marshal(map[string]any{"seq": f.Rev, "on": true, "threads": said})
	return m, err
}

// lanFrom marks what came from one computer on a link, and says nothing
// else of it: its address isn't kept.
func lanFrom(link string, from netip.Addr) (string, error) {
	k, err := pageSecret()
	if err != nil {
		return "", err
	}
	return lanKey(string(k), "lan-from:"+link+":"+from.String())[:16], nil
}

// comment keeps what the guest wrote: a thread of its own, or a reply.
func (s *lanServer) comment(w *lanWriter, me lanGuest, addr netip.Addr, ask lanAsk) {
	text := visitorText(ask.Text, maxVisitorText)
	if r := []rune(text); len(r) > lanTextMax {
		text = strings.TrimSpace(string(r[:lanTextMax]))
	}
	if text == "" {
		lanNo(w, http.StatusBadRequest, "invalid_argument", "comment text is required")
		return
	}
	now := time.Now()
	c := linkComment{ID: newID(), Author: me.ID, Name: me.Name, Text: text, At: now.UnixMilli()}
	var t Thread
	if ask.Op == "create" {
		if ask.Version != nil && *ask.Version != w.p.n {
			lanNo(w, http.StatusConflict, "changed", "the page has a new version; open it again")
			return
		}
		if ask.Anchor != nil {
			if _, err := CheckAnchor(ask.Anchor); err != nil || !linkPathRe.MatchString(ask.Anchor.Path) {
				lanNo(w, http.StatusBadRequest, "invalid_argument", "an anchor is an element's path and a point in it, each 0 to 1")
				return
			}
		}
		// the thread has its first comment's id, as on the site: deleting
		// that one deletes it
		k, ok := linkThread{ID: c.ID, Author: me.ID, Created: now.UnixMilli(), Version: w.p.n, Anchor: ask.Anchor, Label: ask.Label, Quote: ask.Quote, Comments: []linkComment{c}}.kept(&Share{ID: w.p.ID, Version: w.p.n}, "")
		if !ok {
			lanNo(w, http.StatusBadRequest, "invalid_argument", "comment text is required")
			return
		}
		t = k
	}
	said, _ := c.kept("")
	status, code, why := 0, "", ""
	from, err := lanFrom(w.p.ID, addr) // before the store's lock, as a new secret takes it
	if err != nil {
		lanNo(w, http.StatusInternalServerError, "internal", "the comment couldn't be kept")
		return
	}
	err = changeVisitors(w.p.a.ID, func(f *visitorsFile) bool {
		if !w.p.on() {
			panic(http.ErrAbortHandler) // stopped meanwhile: not a word more
		}
		all, mine, near, at := 0, 0, 0, -1
		for i, t := range f.Threads {
			if t.Link != w.p.ID {
				continue
			}
			if t.ID == ask.Thread {
				at = i
			}
			for _, c := range t.Comments {
				if all++; c.Author == me.ID && c.Visitor != "" {
					mine++
				}
				if f.From[c.ID] == from {
					near++
				}
			}
		}
		switch {
		case all >= lanCommentsMost:
			status, code, why = http.StatusTooManyRequests, "limit_reached", "the page holds no more comments"
		case mine >= lanCommentsEach:
			status, code, why = http.StatusTooManyRequests, "limit_reached", "one visitor has no more comments on a page"
		case near >= lanCommentsFrom:
			status, code, why = http.StatusTooManyRequests, "limit_reached", "one computer has no more comments on a page"
		case ask.Op == "create":
			f.Threads = append(f.Threads, t)
		case at < 0:
			status, code, why = http.StatusNotFound, "not_found", "thread not found"
		default:
			f.Threads[at].Comments = append(f.Threads[at].Comments, said)
		}
		if status == 0 {
			if f.From == nil {
				f.From = map[string]string{}
			}
			f.From[c.ID] = from
		}
		return status == 0
	})
	switch {
	case err != nil:
		lanNo(w, http.StatusInternalServerError, "internal", "the comment couldn't be kept")
	case status != 0:
		lanNo(w, status, code, why)
	case ask.Op == "create":
		l := lanSaid(&ListedThread{Thread: t, Here: true})
		lanJSON(w, http.StatusOK, map[string]any{"thread": l, "id": t.ID, "threadId": t.ID})
	default:
		lanJSON(w, http.StatusOK, map[string]any{"id": ask.Thread, "threadId": ask.Thread, "reply": lanSaidComment(said)})
	}
}

// settle resolves a thread or deletes a comment, the guest's own.
func (s *lanServer) settle(w *lanWriter, me lanGuest, ask lanAsk) {
	found, mine := false, false
	err := changeVisitors(w.p.a.ID, func(f *visitorsFile) bool {
		if !w.p.on() {
			panic(http.ErrAbortHandler)
		}
		for i := range f.Threads {
			t := &f.Threads[i]
			j := slices.IndexFunc(t.Comments, func(c Comment) bool { return c.ID == ask.Thread })
			if t.Link != w.p.ID || j < 0 || j > 0 && ask.Op == "resolve" {
				continue
			}
			found = true
			c := t.Comments[j]
			if mine = c.Visitor != "" && c.Author == me.ID; !mine {
				return false
			}
			switch {
			case ask.Op == "resolve":
				was := t.Resolved
				t.Resolved = ask.Resolved
				return was != ask.Resolved
			case j == 0:
				f.Threads = slices.Delete(f.Threads, i, i+1)
			default:
				t.Comments = slices.Delete(t.Comments, j, j+1)
			}
			return true
		}
		return false
	})
	switch {
	case err != nil:
		lanNo(w, http.StatusInternalServerError, "internal", "the change couldn't be kept")
	case !found:
		lanNo(w, http.StatusNotFound, "not_found", "comment not found")
	case !mine:
		lanNo(w, http.StatusForbidden, "not_permitted", "only the author or owner may "+ask.Op)
	case ask.Op == "resolve":
		lanJSON(w, http.StatusOK, map[string]any{"resolved": ask.Resolved})
	default:
		lanJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// replyLAN keeps the owner's reply in t, a thread of the page's link on the
// local network: its guests read it at their next ask.
func replyLAN(id string, t *Thread, me, text string) (Comment, error) {
	l, err := LANShared(id)
	if err != nil {
		return Comment{}, err
	}
	if l == nil || l.ID != t.Link {
		return Comment{}, errLinkClosed
	}
	c := Comment{ID: newID(), Author: me, Text: visitorText(text, maxVisitorText), At: time.Now().UTC().Truncate(time.Millisecond)}
	if c.Text == "" {
		return Comment{}, &CommentError{Code: "invalid_argument", Message: "comment text is required"}
	}
	return c, addReply(id, t.ID, c)
}
