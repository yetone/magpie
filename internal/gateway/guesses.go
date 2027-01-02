package gateway

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/browserext"
	"github.com/yetone/magpie/internal/provider"
)

// A gateway key magpie makes is long and random, and nobody finds one by
// trying. A key's own value a user gives it (access.Change.Secret) may be
// eight characters of their choosing, which a word list finds when it can
// be tried fast enough. tooManyAuthFails alone never slowed that down: it
// turns wrong keys into 429s and lets a right one in, so a guesser went on
// at full speed past it and looked for the one answer that wasn't a 429.
//
// guesses holds the tries themselves. Each address may send so many
// different wrong keys (guessBurst, one more each guessRefill); past that
// no typed key is answered from it, the right one the same as a wrong one
// (guessHold), so a try tells nothing. Two kinds of caller are never held:
//
//   - one with a key nobody guesses (guessable): one magpie made, or one of
//     guessLong characters;
//   - one that got in with its key before the flood, known by the address,
//     all its proxies say of it, the page, the Host, the client's name and
//     the key together, so somebody in use behind the proxy or the router a
//     guesser also comes through works on.
//
// What is left: a typed key used for the first time, or after magpie
// started again, from an address that is guessing waits until it stops; and
// a guesser no part of that tells apart from a caller in use (both through
// one TCP tunnel that names nobody, with the same client) still learns
// that caller's key when it hits on it. A key nobody guesses has neither.
//
// A wrong key sent again costs nothing more (it told all it had to tell),
// so a client left with a key since changed doesn't use up the tries of
// everyone behind its proxy.

const (
	guessBurst    = 20               // different wrong keys an address may send at once
	guessRefill   = 10 * time.Second // and one more each
	guessFromMax  = 4096             // addresses kept apart; past it the rest share one
	guessKnownMax = 4096             // callers remembered as let in
	guessWrongMax = 32               // wrong keys remembered for an address
	guessLong     = 32               // characters a key isn't found by trying at
)

// guessable: k, a key somebody sent, is one that trying finds. Judged by
// what was sent, right or wrong, so the two stay the same.
func guessable(k string) bool { return !access.Managed(k) && len(k) < guessLong }

// guessFrom is who wrong keys are counted against: an address, and by what
// way the key is asked for (guessWay).
type guessFrom struct {
	net netip.Prefix
	way guessWay
}

type guessWay byte

const (
	guessFree   guessWay = iota // no key is asked for, so none is guessed
	guessRemote                 // another computer, or a proxy here
	guessPage                   // a web page in a browser on this computer
	guessHere                   // this computer, while a key is asked here too (KeyHere)
	guessWeb                    // magpie web's page (PageKeyHeld)
)

// guessTries is what an address has left. The zero value isn't a full one:
// guessLimit.of makes it.
type guessTries struct {
	tokens float64
	last   time.Time
	wrong  []uint64 // the last guessWrongMax wrong keys' sums
}

type guessLimit struct {
	sync.Mutex
	from  map[guessFrom]*guessTries
	swept time.Time
	known map[[sha256.Size]byte]struct{}
	now   func() time.Time
}

var guesses = guessLimit{now: time.Now}

// guessHold is why a typed key isn't looked at: too many wrong ones came from
// where it came from.
type guessHold struct{ wait time.Duration }

func (h *guessHold) Error() string {
	return "too many wrong gateway keys came from this address, so a key somebody made up is not read from it for now, right or wrong: try again in " +
		fmt.Sprint(int(h.wait.Seconds())+1) + "s, or use a key magpie made (sk-magpie-…) or one of 32 characters or more, which are never held"
}

// guessWayOf is by what way r would be let in by a key.
func guessWayOf(r *http.Request) guessWay {
	switch {
	case !local(r):
		return guessRemote
	case pageNeedsKey(r):
		return guessPage
	case KeyHere():
		return guessHere
	}
	return guessFree
}

// pageNeedsKey: r comes from a web page on this computer that is refused
// without a gateway key: by rebound, corsGuard, usageIngest or
// browserExtensionKey.
func pageNeedsKey(r *http.Request) bool {
	if !fromBrowser(r) {
		return false
	}
	if !ownHost(r.Host) || r.URL.Path == "/v1/magpie/usage/requests" {
		return true
	}
	switch o := r.Header.Get("Origin"); {
	case o == "", appOrigin(o):
		return false
	case o == "null":
		// an artifact's own requests carry its token, which is no key
		return !artifactPageRead(r) && !artifactAPICall(r)
	case o == browserext.Origin:
		return !loopbackHost(r.Host) || corsAllowed(o)
	default:
		return localhostSubdomain(o) || foreignPage(r, o) || corsAllowed(o)
	}
}

// pageHeld answers a web page's request on this computer whose typed key
// is held. identifyCaller does for one with an enabled key; a page with a
// wrong one goes past it to the refusal it is due, so it is held here, or
// the two would be told apart.
func pageHeld(w http.ResponseWriter, r *http.Request) bool {
	if guessWayOf(r) != guessPage {
		return false
	}
	_, err := callerBy(r)
	return refuseGuess(w, err)
}

// refuseGuess answers 429 when err is a *guessHold.
func refuseGuess(w http.ResponseWriter, err error) bool {
	var held *guessHold
	if !errors.As(err, &held) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(held.wait.Seconds())+1))
	writeError(w, provider.Chat, http.StatusTooManyRequests, held.Error())
	return true
}

// guessNet is the addresses one guesser is taken to have: an IPv4 address,
// or the /56 an IPv6 customer is given.
func guessNet(a netip.Addr) netip.Prefix {
	bits := 56
	if a.Is4() {
		bits = 32
	}
	p, _ := a.Prefix(bits) // the zero Prefix for no address
	return p
}

func guessFromOf(r *http.Request, way guessWay) guessFrom {
	a, _ := peerAddr(r)
	return guessFrom{guessNet(a), way}
}

func guessSum(k string) uint64 {
	s := sha256.Sum256([]byte(k))
	return binary.LittleEndian.Uint64(s[:])
}

// of is the tries left at from, filled up to now. made keeps them when
// they are full and weren't kept.
func (g *guessLimit) of(from guessFrom, made bool) *guessTries {
	now := g.now()
	fill := func(t *guessTries) *guessTries {
		t.tokens = min(guessBurst, t.tokens+max(0, now.Sub(t.last).Seconds())/guessRefill.Seconds())
		t.last = now
		return t
	}
	if t := g.from[from]; t != nil {
		return fill(t)
	}
	if len(g.from) >= guessFromMax {
		if now.Sub(g.swept) >= time.Second || now.Before(g.swept) {
			g.swept = now
			for k, t := range g.from {
				if fill(t).tokens >= guessBurst {
					delete(g.from, k)
				}
			}
		}
		if len(g.from) >= guessFromMax {
			from = guessFrom{} // the one the rest share
			if t := g.from[from]; t != nil {
				return fill(t)
			}
		}
	}
	t := &guessTries{tokens: guessBurst, last: now}
	if made {
		if g.from == nil {
			g.from = map[guessFrom]*guessTries{}
		}
		g.from[from] = t
	}
	return t
}

func (t *guessTries) wait() time.Duration {
	if t.tokens >= 1 {
		return 0
	}
	return time.Duration((1 - t.tokens) * float64(guessRefill))
}

// right: r brought k, a typed key that is an enabled one. 0 lets it in and
// remembers it; a wait says it is held.
func (g *guessLimit) right(r *http.Request, way guessWay, k string) time.Duration {
	id := knownID(r, way, k)
	g.Lock()
	defer g.Unlock()
	if _, ok := g.known[id]; ok {
		return 0
	}
	if w := g.of(guessFromOf(r, way), false).wait(); w > 0 {
		return w
	}
	if way != guessWeb && r.Header.Get("Origin") == "null" {
		return 0 // every sandboxed frame's, so it tells none from another
	}
	g.know(id)
	return 0
}

// knownID is who a caller let in with k is remembered as. magpie web's page
// has no Origin on a page opened and one on what it asks for, so there it
// says nothing.
func knownID(r *http.Request, way guessWay, k string) [sha256.Size]byte {
	a, _ := peerAddr(r)
	origin := r.Header.Get("Origin")
	if way == guessWeb {
		origin = ""
	}
	return sha256.Sum256([]byte(strings.Join([]string{string(rune(way)), a.String(), fwdChain(r), origin, r.Host, r.UserAgent(), k}, "\x00")))
}

// know remembers id, with g locked.
func (g *guessLimit) know(id [sha256.Size]byte) {
	if g.known == nil {
		g.known = map[[sha256.Size]byte]struct{}{}
	}
	for old := range g.known {
		if len(g.known) < guessKnownMax {
			break
		}
		delete(g.known, old)
	}
	g.known[id] = struct{}{}
}

// wrong: r brought keys that let nobody in. 0 says so may be told; a wait
// says they are held, as a right one would be.
func (g *guessLimit) wrong(r *http.Request, way guessWay, keys []string) time.Duration {
	g.Lock()
	defer g.Unlock()
	t := g.of(guessFromOf(r, way), true)
	if w := t.wait(); w > 0 {
		return w
	}
next:
	for _, k := range keys {
		sum := guessSum(k)
		for _, had := range t.wrong {
			if had == sum {
				continue next
			}
		}
		t.tokens--
		if len(t.wrong) >= guessWrongMax {
			t.wrong = append(t.wrong[:0], t.wrong[1:]...)
		}
		t.wrong = append(t.wrong, sum)
	}
	return 0
}

// reset forgets every try, for tests (resetAuthThrottle).
func (g *guessLimit) reset() {
	g.Lock()
	g.from, g.known, g.swept, g.now = nil, nil, time.Time{}, time.Now
	g.Unlock()
}

// callerBy is who r's gateway key lets in, by the first of callerKeys that
// is an enabled one. Every place that lets a request in by the key it
// carries asks here, not access.Check, so none of them answers a guess the
// others hold. The error is an *access.Refused for an expired key or one
// its issuer no longer lets in, a *guessHold for one held, errNotKey for
// any other.
func callerBy(r *http.Request) (access.Identity, error) {
	way := guessWayOf(r)
	var refused *access.Refused
	var wait time.Duration
	var typed []string
	for _, k := range callerKeys(r) {
		who, err := access.Check(k)
		free := way == guessFree || !guessable(k)
		if err == nil {
			if free {
				return who, nil
			}
			if wait = guesses.right(r, way, k); wait == 0 {
				return who, nil
			}
			continue
		}
		if refused == nil {
			errors.As(err, &refused)
		}
		if !free && k != Token { // the placeholder agents are given is no guess
			typed = append(typed, k)
		}
	}
	// counted whatever else r carries: a guess beside an expired key is one
	if len(typed) > 0 {
		wait = max(wait, guesses.wrong(r, way, typed))
	}
	if wait > 0 {
		return access.Identity{}, &guessHold{wait}
	}
	if refused != nil {
		return access.Identity{}, refused
	}
	return access.Identity{}, errNotKey
}

// PageKeyHeld is how long what a browser sent magpie web's page as its key
// (key, the user's own MAGPIE_WEB_KEY) isn't looked at, 0 when it is:
// ok says key is among sent. The page's key opens everything, and one
// somebody made up is guessed as a gateway key is, so it is held as one
// (guesses), a browser that is signed in let on. One of guessLong
// characters, as the docs make it, never is.
func PageKeyHeld(r *http.Request, key string, sent []string, ok bool) time.Duration {
	if !guessable(key) {
		return 0
	}
	if ok {
		return guesses.right(r, guessWeb, key)
	}
	return guesses.wrong(r, guessWeb, sent)
}

// PageKeyIn remembers the browser r came from as signed in with key,
// however it was (a passkey), for PageKeyHeld.
func PageKeyIn(r *http.Request, key string) {
	id := knownID(r, guessWeb, key)
	guesses.Lock()
	guesses.know(id)
	guesses.Unlock()
}

var errNotKey = errors.New("no enabled gateway key")
