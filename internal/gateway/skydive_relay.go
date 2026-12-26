package gateway

// A Skydive session's picture, sound and commands go through the gateway,
// so a client reaches ChatGPT the way its other requests do: by the proxy
// set for the account, and until Skydive or its key is turned off.
//
// The gateway is each side's other end (skydive_open.go), so it reads what
// is said. Where it can't be, since the client's packets don't reach it or
// its offer is one it doesn't know, the session is carried sealed: the
// answer ChatGPT gives names OpenAI's addresses, the client is handed the
// gateway's own in their place (internal/skydive/relay), and the gateway
// can end the session and say how much went through it, not what.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	skybridge "github.com/yetone/magpie/internal/skydive/bridge"
	"github.com/yetone/magpie/internal/skydive/memory"
	skyrelay "github.com/yetone/magpie/internal/skydive/relay"
)

// skydiveLook is how often a session carried is held to what the user has
// set since; a test looks sooner.
var skydiveLook = 5 * time.Second

// skydiveRelays are the sessions that go through the gateway now.
type skydiveRelays struct {
	mu    sync.Mutex
	on    map[skydiveCloser]string // whose each is (skydiveWhose)
	ended bool
	// deaf are the other computers whose packets didn't reach the gateway,
	// and until when that is taken to be so
	deaf map[netip.Addr]time.Time
	// book is what the sessions leave for the next ones
	book memory.Book
}

// skydiveCloser is a session's relay or bridge.
type skydiveCloser interface{ Close() }

var errSkydiveEnding = errors.New("magpie is restarting")

// skydiveMost is how many sessions the gateway has at once, and
// skydiveEach how many of them one key's are, or one other computer's
// without a key. Each has sockets and a history of its own, for half a
// minute when its client never comes, and an offer that names a model
// other than ChatGPT's costs whoever makes it nothing.
const (
	skydiveMost = 64
	skydiveEach = 16
)

// skydiveWhose is whom r's session counts as: the key, for one issued the
// key it was issued under, and the other computer for a request without
// one; "" for this computer.
func skydiveWhose(r *http.Request) string {
	if who := access.Caller(r.Context()); who.KeyID != "" {
		for who.Issuer != nil {
			who = *who.Issuer
		}
		return "key " + who.KeyID
	}
	if at := skydiveClient(r); at.IsValid() {
		return "from " + at.String()
	}
	return ""
}

// room is why whose may have no session more now, nil when it may.
func (s *skydiveRelays) room(whose string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.roomLocked(whose)
}

func (s *skydiveRelays) roomLocked(whose string) error {
	if s.ended {
		return skydiveRefused{http.StatusServiceUnavailable, errSkydiveEnding}
	}
	if len(s.on) >= skydiveMost {
		return skydiveRefused{http.StatusServiceUnavailable, fmt.Errorf("magpie has %d Skydive sessions open, the most it has at once: end one first", len(s.on))}
	}
	n := 0
	for _, w := range s.on {
		if w == whose {
			n++
		}
	}
	if whose != "" && n >= skydiveEach {
		return skydiveRefused{http.StatusTooManyRequests, fmt.Errorf("you have %d Skydive sessions open, the most one key or computer has at once: end one first", n)}
	}
	return nil
}

// add keeps c, a session of whose, until gone, for end to close. Where it
// says why it may not be, c is the caller's to close.
func (s *skydiveRelays) add(c skydiveCloser, whose string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.roomLocked(whose); err != nil {
		return err
	}
	if s.on == nil {
		s.on = map[skydiveCloser]string{}
	}
	s.on[c] = whose
	return nil
}

func (s *skydiveRelays) gone(c skydiveCloser) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.on, c)
}

// open starts one of whose for answer and gives the answer the client is
// to have.
func (s *skydiveRelays) open(answer, whose string, o skyrelay.Options) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.roomLocked(whose); err != nil {
		return "", err
	}
	var r *skyrelay.Relay
	told := o.Ended
	o.Ended = func(st skyrelay.Stats) {
		s.gone(r)
		if told != nil {
			told(st)
		}
	}
	sdp, opened, err := skyrelay.Open(answer, o)
	if err != nil {
		return "", err
	}
	if r = opened; s.on == nil {
		s.on = map[skydiveCloser]string{}
	}
	s.on[r] = whose
	return sdp, nil
}

// end ends every session, and has no other start.
func (s *skydiveRelays) end() {
	s.mu.Lock()
	s.ended = true
	var on []skydiveCloser
	for r := range s.on {
		on = append(on, r)
	}
	s.mu.Unlock()
	for _, r := range on {
		r.Close()
	}
}

// carry has the gateway carry the session body, ChatGPT's answer on c's
// account, describes, sealed, and gives the body for r's client. It is body as it
// came where nothing can be carried: a client a tunnel stands before, which
// no packet reaches, or an answer that names no address.
func (s *skydiveRelays) carry(r *http.Request, c *candidate, body []byte) ([]byte, error) {
	o, ok := skydiveDoors(r)
	if !ok {
		log.Printf("skydive: a session on %s isn't carried by the gateway: its client came through a tunnel or a proxy, which carries no WebRTC", c.label())
		return body, nil
	}
	var proxied bool
	o.NoUDP, proxied, o.Dial = skydiveGoesOut(r, *c)
	o.Look = skydiveLook
	o.Live = skydiveLive(r, *c)
	o.Ended = func(st skyrelay.Stats) { s.carried(r, c, proxied, st) }
	carried, err := skydiveAnswered(body, func(sdp string) (string, error) { return s.open(sdp, skydiveWhose(r), o) })
	if errors.Is(err, skyrelay.ErrNoAddress) {
		log.Printf("skydive: a session on %s isn't carried by the gateway: %v", c.label(), err)
		return body, nil
	}
	if err != nil {
		return nil, fmt.Errorf("magpie couldn't carry the session: %w", err)
	}
	return carried, nil
}

// carried is told once a session carried sealed is over.
func (s *skydiveRelays) carried(r *http.Request, c *candidate, proxied bool, st skyrelay.Stats) {
	if st.Out > 0 {
		s.heard(skydiveClient(r), true) // so its next is one the gateway reads
	}
	log.Printf("skydive: %s", skydiveCarried(c.label(), proxied, st))
	skydiveRecorded("ChatGPT, carried unread", proxied, skybridge.Stats{Why: st.Why, For: st.For, Client: st.Out > 0, Out: st.Out, In: st.In, Via: st.Via, FarError: st.FarError}, "")
}

// skydiveDoors is where r's client reaches the relay, and from where; not
// ok when it can't.
//
// One on this computer is given the loopback address and, for a browser,
// which may have no socket there, each address of the computer's own; every
// packet of its session then goes through the gateway. One elsewhere is
// given the address it reached the gateway at, and OpenAI's own after it,
// since a firewall may let the gateway's port alone through.
func skydiveDoors(r *http.Request) (skyrelay.Options, bool) {
	if FromThisComputer(r) {
		o := skyrelay.Options{
			At: []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1})},
			From: func(at, src netip.Addr) bool {
				return src == at || at.IsLoopback() && src.IsLoopback()
			},
		}
		for _, a := range ownAddrs() {
			if a.Is4() && a.IsGlobalUnicast() && !slices.Contains(o.At, a) {
				o.At = append(o.At, a)
			}
		}
		return o, true
	}
	if proxied(r) || viaPagePort(r) {
		return skyrelay.Options{}, false
	}
	here, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if here == nil {
		return skyrelay.Options{}, false
	}
	at, err := netip.ParseAddrPort(here.String())
	from, err2 := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || err2 != nil || at.Addr().IsUnspecified() {
		return skyrelay.Options{}, false
	}
	client := from.Addr().Unmap()
	return skyrelay.Options{
		At:   []netip.Addr{at.Addr().Unmap()},
		From: func(_, src netip.Addr) bool { return src == client },
		Keep: true,
	}, true
}

// skydiveLive says whether r's session, carried sealed, may go on: what may
// (skydiveMay), but for one of a key that has been given a time since,
// which isn't counted here, and one that would be masked by now.
func skydiveLive(r *http.Request, c candidate) func() bool {
	who := access.Caller(r.Context())
	return func() bool {
		if _, why := skydiveMay(r, false); why != "" || skydiveMasks(r, c) != "" {
			return false
		}
		now, ok := access.Lately(who)
		if !ok {
			return true // no key's
		}
		t, err := access.SkydiveLeft(now)
		return t == nil && err == nil
	}
}

// skydiveGoesOut is how r's session on c's account goes out: over TCP
// alone or not, whether a proxy has that, and what dials it.
func skydiveGoesOut(r *http.Request, c candidate) (noUDP, proxied bool, dial func(context.Context, string) (net.Conn, error)) {
	out := skydiveOut(context.WithoutCancel(r.Context()), c.p)
	proxy, only, err := out()
	return only || err != nil, proxy != nil, func(ctx context.Context, addr string) (net.Conn, error) {
		proxy, _, err := out() // asked anew: a group's proxy may be another by now
		if err != nil {
			return nil, err
		}
		return netproxy.DialVia(ctx, proxy, addr)
	}
}

// skydiveOut is how a session on p's account goes out: the proxy its offer
// took, and whether the user set that one, which then carries all of it.
// One found on the system is for TCP, with UDP tried beside it, as a
// browser does.
func skydiveOut(ctx context.Context, p provider.Provider) func() (*url.URL, bool, error) {
	return func() (*url.URL, bool, error) {
		req, err := http.NewRequestWithContext(p.Via(ctx), http.MethodPost, p.SkydiveURL(), nil)
		if err != nil {
			return nil, false, err
		}
		return netproxy.ForRequest(req)
	}
}

// skydiveAnswered is body, ChatGPT's answer, with its transport.sdp as f
// makes it.
func skydiveAnswered(body []byte, f func(string) (string, error)) ([]byte, error) {
	var top, transport map[string]json.RawMessage
	var sdp string
	if json.Unmarshal(body, &top) != nil || json.Unmarshal(top["transport"], &transport) != nil || json.Unmarshal(transport["sdp"], &sdp) != nil {
		return nil, skyrelay.ErrNoAddress
	}
	sdp, err := f(sdp)
	if err != nil {
		return nil, err
	}
	if transport["sdp"], err = json.Marshal(sdp); err != nil {
		return nil, err
	}
	if top["transport"], err = json.Marshal(transport); err != nil {
		return nil, err
	}
	return json.Marshal(top)
}

// skydiveCarried is the log's line for a session that is over.
func skydiveCarried(account string, proxied bool, st skyrelay.Stats) string {
	msg := fmt.Sprintf("a session on %s ended after %s (%s): ", account, st.For.Round(time.Second), st.Why)
	switch {
	case st.Out == 0:
		return msg + "its client sent nothing through the gateway; if it is on another computer, a firewall may hold its UDP"
	case st.In == 0:
		msg += fmt.Sprintf("OpenAI answered none of the %d KB sent", st.Out>>10)
	default:
		msg += fmt.Sprintf("%d KB sent and %d KB received over %s", st.Out>>10, st.In>>10, st.Via)
		if proxied && strings.HasPrefix(st.Via, "tcp") {
			msg += ", through the proxy"
		}
	}
	if st.FarError != "" {
		msg += "; last error: " + st.FarError
	}
	return msg
}
