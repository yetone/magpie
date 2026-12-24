// Package linktest is a share site whose links take comments, for tests:
// what the owner's magpie asks of site/shares.js and of site/live.js'
// handleComments, answered as they answer it.
package linktest

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Site is the site. Set its fields before the first ask.
type Site struct {
	*httptest.Server
	// Old is a site from before links took comments
	Old bool
	// Before is run before each ask that deletes a link, with no lock held
	Before func(id string)
	// Listed is run once a list is answered and before it is read, with no
	// lock held
	Listed func()

	at    string
	mu    sync.Mutex
	fail  int
	n     int
	asks  []string
	sent  bytes.Buffer
	links map[string]*link
}

type link struct {
	on       bool
	seq      int64
	version  int // the site's count of what was sent
	made     int // the artifact's version shown
	comments []*comment
}

type comment struct {
	id, parent, author, name, text string
	owner, resolved                bool
	at                             int64
	n, made                        int
	anchor                         map[string]any
}

// Token is what the site gives the owner of link id.
func Token(id string) string { return "tok-" + id }

// New starts a site, and has magpie share there.
func New(t *testing.T) *Site {
	t.Helper()
	s := &Site{links: map[string]*link{}}
	// an address no other test's site has had, whatever port this one gets:
	// what a site can do is remembered by its address
	at := fmt.Sprintf("/%d", time.Now().UnixNano())
	s.Server = httptest.NewServer(http.StripPrefix(at, http.HandlerFunc(s.serve)))
	t.Cleanup(s.Close)
	s.at = s.URL + at
	t.Setenv("MAGPIE_SHARE_SITE", s.at)
	return s
}

// Fail answers every ask with status from now on; 0 answers them again.
func (s *Site) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = status
}

// Asks is how many asks were made of what, "" for all of them: "list",
// "reply" and the like are the comments', "PUT" and the like the link's.
func (s *Site) Asks(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, a := range s.asks {
		if what == "" || a == what {
			n++
		}
	}
	return n
}

// Sent is every ask as it came: its line, its headers and its body.
func (s *Site) Sent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent.String()
}

// Links is the ids of the links that are up.
func (s *Site) Links() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for id := range s.links {
		ids = append(ids, id)
	}
	return ids
}

// Drop takes link id down, as another of the owner's computers does.
func (s *Site) Drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.links, id)
}

// Take is whether link id takes comments, as another of the owner's
// computers sets it.
func (s *Site) Take(id string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.links[id].on = on
}

// Say is a visitor's comment on link id, as they type it; under a thread,
// or a new one, at "body>p:nth-of-type(1)". It answers the comment's id.
func (s *Site) Say(id, thread, name, text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &comment{parent: thread, author: "v-" + name, name: name, text: text}
	if thread == "" {
		c.anchor = map[string]any{"path": "body>p:nth-of-type(1)", "x": 0.5, "y": 0.5}
	}
	return s.write(id, c)
}

func (s *Site) write(id string, c *comment) string {
	l := s.links[id]
	s.n++
	l.seq++
	c.id, c.at, c.n, c.made = fmt.Sprintf("k%d", s.n), time.Now().UnixMilli()+int64(s.n), l.version, l.made
	l.comments = append(l.comments, c)
	return c.id
}

// Said is what link id's comments are, a line each: "name: text", with
// "owner" for the owner's, " (resolved)" after a thread's first.
func (s *Site) Said(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	if l := s.links[id]; l != nil {
		for _, c := range l.comments {
			who := c.name
			if c.owner {
				who = "owner"
			}
			fmt.Fprintf(&b, "%s: %s", who, c.text)
			if c.resolved {
				b.WriteString(" (resolved)")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (s *Site) serve(w http.ResponseWriter, r *http.Request) {
	// what is written is held until this returns
	if s.answer(w, r) == "list" && s.Listed != nil {
		s.Listed()
	}
}

func (s *Site) answer(w http.ResponseWriter, r *http.Request) (what string) {
	id, sub, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/shares"), "/"), "/")
	if r.Method == http.MethodDelete && s.Before != nil {
		s.Before(id)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(&s.sent, "%s %s %v\n%s\n", r.Method, r.URL, r.Header, body)
	var op struct {
		Op, Thread, Text string
		Resolved         bool
		Seq              *int64
	}
	if sub == "rt/comments" {
		json.NewDecoder(r.Body).Decode(&op)
	}
	what = cmp.Or(op.Op, r.Method)
	s.asks = append(s.asks, what)
	say := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	no := func(status int, code, msg string) {
		say(status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
	}
	refuse := func(status int, msg string) { say(status, map[string]string{"error": msg}) }
	if s.fail != 0 {
		refuse(s.fail, "down")
		return what
	}
	if id == "" {
		switch {
		case r.Method == http.MethodGet && s.Old:
			refuse(http.StatusMethodNotAllowed, "POST shares a page")
		case r.Method == http.MethodGet:
			say(http.StatusOK, map[string]bool{"comments": true, "pins": true})
		default:
			s.n++
			id = strings.Repeat("a", 15) + string(rune('a'+s.n%26))
			s.links[id] = &link{}
			s.shared(w, r, id, http.StatusCreated)
		}
		return what
	}
	l := s.links[id]
	if l == nil {
		refuse(http.StatusNotFound, "no such shared page: it was taken down")
		return what
	}
	if r.Header.Get("Authorization") != "Bearer "+Token(id) {
		refuse(http.StatusForbidden, "that isn't this page's token")
		return what
	}
	switch {
	case sub == "" && r.Method == http.MethodPut:
		s.shared(w, r, id, http.StatusOK)
	case sub == "" && r.Method == http.MethodDelete:
		if q := r.URL.Query().Get("comments"); q != "" && q != fmt.Sprint(l.seq) {
			refuse(http.StatusConflict, "a comment was written since; read them again")
			return what
		}
		delete(s.links, id)
		say(http.StatusOK, map[string]bool{"deleted": true})
	case sub == "access" && !s.Old:
		var p struct{ Comments *bool }
		json.NewDecoder(r.Body).Decode(&p)
		if p.Comments != nil {
			l.on = *p.Comments
		}
		say(http.StatusOK, map[string]any{"access": "anyone", "comments": l.on})
	case sub == "rt/comments" && !s.Old:
		s.comments(l, id, op.Op, op.Thread, op.Text, op.Resolved, op.Seq, say, no)
	default:
		refuse(http.StatusNotFound, "no such call")
	}
	return what
}

// sent is a version of the page put on link id.
func (s *Site) shared(w http.ResponseWriter, r *http.Request, id string, status int) {
	var meta struct {
		ArtifactVersion int
		Comments        *bool
	}
	r.ParseMultipartForm(1 << 20)
	json.Unmarshal([]byte(r.FormValue("meta")), &meta)
	l := s.links[id]
	l.version++
	l.made = meta.ArtifactVersion
	got := map[string]any{"id": id, "url": s.at + "/a/" + id, "token": Token(id), "version": l.version}
	if !s.Old {
		if meta.Comments != nil {
			l.on = *meta.Comments
		}
		got["comments"] = l.on
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(got)
}

func (s *Site) comments(l *link, id, op, thread, text string, resolved bool, seq *int64, say func(int, any), no func(int, string, string)) {
	of := func(c *comment) map[string]any {
		return map[string]any{"id": c.id, "authorId": c.author, "authorName": c.name, "owner": c.owner, "text": c.text, "at": c.at}
	}
	at := slices.IndexFunc(l.comments, func(c *comment) bool { return c.id == thread })
	switch op {
	case "list":
		said := map[string]any{"seq": l.seq, "on": l.on}
		if seq != nil && *seq == l.seq {
			said["same"] = true
			say(http.StatusOK, said)
			return
		}
		threads := []map[string]any{}
		for _, c := range l.comments {
			if c.parent != "" {
				continue
			}
			th := map[string]any{"id": c.id, "authorId": c.author, "authorName": c.name, "owner": c.owner, "resolved": c.resolved, "created": c.at, "here": c.n == l.version, "version": c.made, "anchor": c.anchor, "label": "Plan", "quote": "one"}
			all := []map[string]any{of(c)}
			for _, r := range l.comments {
				if r.parent == c.id {
					all = append(all, of(r))
				}
			}
			th["comments"] = all
			threads = append(threads, th)
		}
		said["threads"] = threads
		say(http.StatusOK, said)
	case "reply":
		switch {
		case !l.on:
			no(http.StatusForbidden, "comments_off", "this page doesn't take comments")
		case at < 0 || l.comments[at].parent != "":
			no(http.StatusNotFound, "not_found", "thread not found")
		default:
			c := &comment{parent: thread, author: "own", owner: true, text: strings.TrimSpace(text)}
			cid := s.write(id, c)
			say(http.StatusOK, map[string]any{"id": cid, "threadId": thread, "reply": of(c)})
		}
	case "resolve":
		if at < 0 || l.comments[at].parent != "" {
			no(http.StatusNotFound, "not_found", "thread not found")
			return
		}
		l.comments[at].resolved = resolved
		l.seq++
		say(http.StatusOK, map[string]bool{"resolved": resolved})
	case "delete":
		if at < 0 {
			no(http.StatusNotFound, "not_found", "comment not found")
			return
		}
		l.comments = slices.DeleteFunc(l.comments, func(c *comment) bool { return c.id == thread || c.parent == thread })
		l.seq++
		say(http.StatusOK, map[string]bool{"deleted": true})
	default:
		no(http.StatusBadRequest, "invalid_argument", "unknown comments op")
	}
}
