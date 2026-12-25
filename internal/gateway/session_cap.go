package gateway

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A MaxSessions (gakiclin1 on X: a key's or an account's conversations
// held to a number, as its requests are) is how many conversations may be
// active at once on a gateway key (access.Key.MaxSessions) or on each key
// or account of a provider (provider.Provider.MaxSessions). A
// conversation is active while one of its requests is out, and for
// sessionIdle after its last one ended. A request of an active
// conversation always goes on; one that would open one more past the
// limit is refused by a key (keySessions), and passed to the provider's
// next account by an account (serve's tries, acctSessions), refused only
// when none left can take it.
//
// The conversation is the one magpie's affinity keeps an account for
// (affinityID): the agent's own session id (Claude Code's, Codex's
// session_id, …), else X-Magpie-Session, else the hash of how the
// conversation opens, which every later turn repeats, so a client that
// names no session isn't counted once a request. A Claude Code subagent
// sends its session's id and is its conversation's; a Codex subagent
// counts as the thread that spawned it (x-codex-parent-thread-id). The
// counts are kept in memory: a restart begins them again.

// sessionIdle is how long a conversation stays active after its last
// request; tests shorten it.
var sessionIdle = access.SessionIdle

// sessionClock is the time a conversation is counted at; tests move it.
var sessionClock = time.Now

// capSession is the conversation a request counts as, for a MaxSessions:
// the agent's, by its affinity id, as stickKey keeps it, a Codex
// subagent's its parent thread's.
func capSession(agent string, in http.Header, body []byte) string {
	id := strings.TrimSpace(in.Get("x-codex-parent-thread-id"))
	if id == "" {
		id = affinityID(in, body)
	}
	return agent + "|" + id[:min(len(id), 128)]
}

// sessionSeen is one conversation's count on a key or account.
type sessionSeen struct {
	out  int       // its requests in flight there
	last time.Time // its last request's end there, zero while none has ended
}

// sessionSet is the conversations active on each key or account (an
// owner) with a MaxSessions. An owner holds at most its limit of them, so
// it grows with nothing but the limits set.
type sessionSet struct {
	mu sync.Mutex
	by map[string]map[string]*sessionSeen
}

// sessionCap is one owner's limit a request is held to.
type sessionCap struct {
	owner string
	max   int
}

// active is owner's active conversations, those idle past sessionIdle
// let go. s.mu is held.
func (s *sessionSet) active(owner string, now time.Time) map[string]*sessionSeen {
	m := s.by[owner]
	for id, e := range m {
		if e.out == 0 && !e.last.IsZero() && now.Sub(e.last) >= sessionIdle {
			delete(m, id)
		}
	}
	if len(m) == 0 {
		delete(s.by, owner)
		return nil
	}
	return m
}

// full says whether session would be one more than owner's max takes.
// s.mu is held.
func (s *sessionSet) full(owner, session string, max int, now time.Time) bool {
	m := s.active(owner, now)
	_, in := m[session]
	return !in && len(m) >= max
}

// freeAt is when the first of owner's conversations idles out, zero when
// each has a request out. s.mu is held.
func (s *sessionSet) freeAt(owner string) time.Time {
	var at time.Time
	for _, e := range s.by[owner] {
		if e.out == 0 && !e.last.IsZero() {
			if t := e.last.Add(sessionIdle); at.IsZero() || t.Before(at) {
				at = t
			}
		}
	}
	return at
}

// enter counts a request of session on every owner of caps, when each
// has room for it: active there already, or under its max. It is let in
// on all of them or none: full is the first that has none, and when it
// will (zero: not while its conversations' requests are out). leave ends
// the request; kept says it was the conversation's there (it answered),
// else a conversation it began is forgotten, as if never let in.
func (s *sessionSet) enter(caps []sessionCap, session string) (leave func(kept bool), full *sessionCap, freeAt time.Time) {
	now := sessionClock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range caps {
		if s.full(caps[i].owner, session, caps[i].max, now) {
			return nil, &caps[i], s.freeAt(caps[i].owner)
		}
	}
	if s.by == nil {
		s.by = map[string]map[string]*sessionSeen{}
	}
	type entered struct {
		owner string
		e     *sessionSeen
	}
	ins := make([]entered, 0, len(caps))
	for _, c := range caps {
		m := s.by[c.owner]
		if m == nil {
			m = map[string]*sessionSeen{}
			s.by[c.owner] = m
		}
		e := m[session]
		if e == nil {
			e = &sessionSeen{}
			m[session] = e
		}
		e.out++
		ins = append(ins, entered{c.owner, e})
	}
	var once sync.Once
	return func(kept bool) {
		once.Do(func() {
			now := sessionClock()
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, in := range ins {
				in.e.out--
				if kept {
					in.e.last = now
					continue
				}
				if in.e.out == 0 && in.e.last.IsZero() {
					// it began here and nothing of it was answered here
					if m := s.by[in.owner]; m[session] == in.e {
						delete(m, session)
						if len(m) == 0 {
							delete(s.by, in.owner)
						}
					}
				}
			}
		})
	}, nil, time.Time{}
}

// movedFrom lets session go from every owner but kept that has none of
// its requests out: it went on at kept (affinity moved it), and isn't
// counted where it was until it idles out there.
func (s *sessionSet) movedFrom(session, kept string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for owner, m := range s.by {
		if owner == kept {
			continue
		}
		if e := m[session]; e != nil && e.out == 0 {
			delete(m, session)
			if len(m) == 0 {
				delete(s.by, owner)
			}
		}
	}
}

// busyOn says whether session has a request out on owner now.
func (s *sessionSet) busyOn(owner, session string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.by[owner][session]
	return e != nil && e.out > 0
}

// convoBusy is, for a request of convo about to try cands[i], whose
// provider has a MaxSessions, where its conversation has another request
// out now (WhiCCX on X: one conversation an account, one request at a
// time): here when on cands[i]'s key or account, else at the index of a
// later candidate of the same provider, not resting, signed out nor a
// reserve, on whose key or account it has one (-1 for none). Such a request goes
// there and waits for its slot, never given way to a free account: the
// conversation would hold that one too, and a new conversation be
// turned away for it. One idle on an account isn't held there: routing
// and Stays move it as they would, and it is let go where it was once
// answered (movedFrom).
func (s *Server) convoBusy(cands []candidate, i int, convo string) (here bool, at int) {
	c := cands[i]
	if s.acctSessions.busyOn(c.who(), convo) {
		return true, -1
	}
	signedOut := provider.SignedOut()
	for j := i + 1; j < len(cands); j++ {
		m := cands[j]
		if m.p.ID != c.p.ID || m.who() == c.who() || m.reserve > 0 || m.p.SessionLimit() <= 0 {
			continue
		}
		if _, resting := restedUntil(m); resting || signedOut(m.p) {
			continue
		}
		if s.acctSessions.busyOn(m.who(), convo) {
			return false, j
		}
	}
	return false, -1
}

// count is how many conversations are active on owner now.
func (s *sessionSet) count(owner string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active(owner, sessionClock()))
}

// keySessionCaps are the limits a request of who's is held to: its key's
// MaxSessions, and the key's it was issued under.
func keySessionCaps(who access.Identity) []sessionCap {
	var caps []sessionCap
	if who.KeyID != "" && who.MaxSessions > 0 {
		caps = append(caps, sessionCap{who.KeyID, who.MaxSessions})
	}
	if who.Issuer != nil && who.Issuer.KeyID != "" && who.Issuer.MaxSessions > 0 {
		caps = append(caps, sessionCap{who.Issuer.KeyID, who.Issuer.MaxSessions})
	}
	return caps
}

// keySessionRoute says whether a request on pattern is a conversation's,
// held to its key's MaxSessions: keySlotRoutes' lazy routes (whose
// requests go through serve's tries), and every other way a key's
// conversation reaches a model: System One, a native call (a vendor's own
// chat API, sent on as it is) and a Realtime session. An image, an
// embedding or a transcription is no conversation, and isn't counted.
func keySessionRoute(r *http.Request, pattern string) bool {
	switch {
	case strings.HasSuffix(r.URL.Path, "/count_tokens") || strings.HasSuffix(r.URL.Path, ":countTokens"):
		return false
	case realtimeUpgrade(r):
		return pattern == "GET /v1/realtime" || pattern == "GET /realtime" || pattern == "GET "+voiceLivePath
	case r.Method != http.MethodPost:
		return false
	}
	return keySlotRoutes[pattern] == keySlotLazy || pattern == "POST /v1/systemone" || pattern == "POST "+NativePath+"{provider}/{path...}"
}

// realtimeSessionN numbers the Realtime sessions a key's limit counts:
// each socket is a conversation of its own, as long as it is open.
var realtimeSessionN atomic.Uint64

// keySessions holds each request of a key with a MaxSessions to it, on
// the routes of a conversation (keySessionRoute): one of a conversation
// active on the key goes on, one that would open one more past its limit
// is refused with a 429 that names the limit, before any provider is
// asked.
func (s *Server) keySessions(mux *routeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := access.Caller(r.Context())
		caps := keySessionCaps(who)
		if len(caps) == 0 || r.Method != http.MethodPost && r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		if _, pattern := mux.Handler(r); !keySessionRoute(r, pattern) {
			next.ServeHTTP(w, r)
			return
		}
		c := callerOf(r)
		session := ""
		var body []byte
		switch {
		case realtimeUpgrade(r):
			// a socket has no body to hash and names no session a turn
			// of it would: it is one conversation, held while it lasts
			session = c.agent + "|realtime-" + strconv.FormatUint(realtimeSessionN.Add(1), 10)
		case sessionOf(r.Header) == "" && strings.TrimSpace(r.Header.Get("x-codex-parent-thread-id")) == "":
			// no session named: the conversation is told by how it
			// opens, read from the body, which goes on as it was read
			var most int64
			if strings.HasPrefix(r.URL.Path, CodexPath+"/") {
				most = codexBodyLimit()
			}
			b, status, err := readBoundedRequestBody(w, r, requestLimits{body: most})
			if err != nil {
				writeError(w, protoOfPath(r.URL.Path), status, err.Error())
				return
			}
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
			body = b
			// the session a Messages body names in metadata.user_id,
			// as the handler names it (claude_user_session.go)
			r = claudeBodySession(r, protoOfPath(r.URL.Path), body)
		}
		if session == "" {
			session = capSession(c.agent, r.Header, body)
		}
		leave, full, freeAt := s.keySessionSet.enter(caps, session)
		if full != nil {
			now := sessionClock()
			msg := keySessionsSaid(who, *full, freeAt, now)
			// the Anthropic and OpenAI SDKs would otherwise retry a 429;
			// no Retry-After, for a magpie using this one as its remote
			// not to rest the model for its other conversations, which
			// go on here
			w.Header().Set("X-Should-Retry", "false")
			writeError(w, protoOfPath(r.URL.Path), http.StatusTooManyRequests, msg)
			appendUsage(r, usage.Record{Time: now, Agent: c.agent, Via: c.via, Status: http.StatusTooManyRequests, Rejected: true,
				Error: msg, ErrType: "gateway_key_sessions", Endpoint: r.URL.Path, Session: sessionOf(r.Header), NativeSession: nativeSessionOf(r.Header)})
			return
		}
		// a socket's id is never used again: it is a conversation while
		// it is open, and lets go when it closes
		defer leave(!realtimeUpgrade(r))
		next.ServeHTTP(w, r)
	})
}

// keySessionsSaid is the refusal of a conversation past a key's
// MaxSessions: the key, its limit, and when one is free.
func keySessionsSaid(who access.Identity, full sessionCap, freeAt, now time.Time) string {
	name := who.KeyName
	whose := "the gateway key"
	if who.Issuer != nil && full.owner == who.Issuer.KeyID && full.owner != who.KeyID {
		name, whose = who.Issuer.KeyName, "the gateway key it was issued under,"
	}
	msg := fmt.Sprintf("%s %q has %d conversations active, its limit of conversations at once (Sessions at once): this one can't start until one of them has been idle %d minutes", whose, name, full.max, int(sessionIdle.Minutes()))
	if !freeAt.IsZero() {
		msg += fmt.Sprintf(", in about %s", waitSaid(freeAt.Sub(now)))
	}
	return msg
}

// waitSaid is a wait in whole minutes, a minute at least.
func waitSaid(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute)
	if m <= 1 {
		return "a minute"
	}
	return fmt.Sprintf("%d minutes", m)
}

// saidSessionsFull is a route's order with c's rows marked passed over for
// its max conversations at once, free at freeAt (zero: not told), for the
// log and the Routing page: before, the account stood first in the order
// with nothing to say why the next one answered (FarSignalX on X). A new
// slice, as the plan's own is shared.
func saidSessionsFull(order []Weighed, c candidate, max int, freeAt time.Time) []Weighed {
	order = slices.Clone(order)
	for i, w := range order {
		if w.ID != c.rest || w.Model != c.model {
			continue
		}
		order[i].SessionsFull = max
		if !freeAt.IsZero() {
			order[i].SessionsFree = &freeAt
		}
	}
	return order
}

// acctSessionsSaid is why a conversation new to an account isn't sent
// there: it serves its provider's MaxSessions already.
func acctSessionsSaid(label string, max int) string {
	return fmt.Sprintf("%s serves %d conversations already, its provider's limit of conversations at once (Sessions at once); a new one can start there once one of them has been idle %d minutes", label, max, int(sessionIdle.Minutes()))
}
