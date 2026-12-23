package netproxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A failover group (settings.NamedProxy.Members, Antony Starr on
// Discord): a saved proxy that stands for several, chosen wherever one
// proxy can be. A request through it goes through one member; when that
// member takes no connection (it doesn't answer, refuses, times out, or
// can't open the tunnel: anything before a connection to the vendor is
// handed to the request), the request goes through the next. Only a
// connection never made moves a request on: once one is, whatever comes
// back, an error reply from the vendor too, is the request's own, and
// its body may have gone out. A body that can't be read again
// (no GetBody) is sent once, through the first member.
//
// The order: in order (ProxyInOrder) the members as the user listed
// them, by lowest latency (ProxyLowestLatency) the one whose TCP
// connection was made fastest the last time they were measured (every
// GroupProbeEvery, while the group is in use), keeping the one in use
// until another is clearly faster. Either way a member that just failed
// goes last for GroupSkip, doubled each time it fails again up to
// GroupSkipMax, and is tried again after: its failures end on a request
// it carries. What starts with an address instead of a request (a CLI's
// HTTPS_PROXY, a plugin's fetch) is given the member first in that order
// when it starts (settings.GroupMember), which the measurement moves off
// a member that stopped answering even when no request of magpie's own
// noticed.

// GroupSkip and GroupSkipMax are how long a member that failed goes last:
// GroupSkip after its first failure, twice as long after each failure
// after it, at most GroupSkipMax.
var GroupSkip, GroupSkipMax = 30 * time.Second, 5 * time.Minute

// GroupProbeEvery is how often a group in use has each member's latency
// measured; groupProbeWait is how long a measurement waits for a member.
var GroupProbeEvery, groupProbeWait = time.Minute, 3 * time.Second

// groupDial connects a measurement to a member; tests replace it.
var groupDial = func(ctx context.Context, _, addr string) (net.Conn, error) { return dialTCP(ctx, 0, addr) }

// groupLog writes a group's moves; tests silence it.
var groupLog = log.Printf

// groupNow is the clock of the waits and the measurements; tests move it.
var groupNow = time.Now

func init() { settings.GroupMember = groupMember }

type memberHealth struct {
	downUntil time.Time
	fails     int
	latency   time.Duration // the last measurement's, 0 none yet
	measured  time.Time
}

var groupState = struct {
	sync.Mutex
	member  map[string]*memberHealth // by the member's id: shared by its groups
	using   map[string]string        // group id -> the member it last went through
	probing map[string]bool          // group id -> a measurement under way
	probed  map[string]time.Time     // group id -> its last measurement's start
}{member: map[string]*memberHealth{}, using: map[string]string{}, probing: map[string]bool{}, probed: map[string]time.Time{}}

func healthOf(id string) *memberHealth {
	h := groupState.member[id]
	if h == nil {
		if len(groupState.member) >= 256 {
			clear(groupState.member)
		}
		h = &memberHealth{}
		groupState.member[id] = h
	}
	return h
}

// groupOrder is g's members in the order a request tries them: those
// not failing in the group's mode's order, then those failing, the one
// whose wait ends first first.
func groupOrder(g settings.NamedProxy, ms []settings.NamedProxy) []settings.NamedProxy {
	now := groupNow()
	groupState.Lock()
	defer groupState.Unlock()
	var up, down []settings.NamedProxy
	for _, m := range ms {
		if healthOf(m.ID).downUntil.After(now) {
			down = append(down, m)
		} else {
			up = append(up, m)
		}
	}
	if g.Mode == settings.ProxyLowestLatency && len(up) > 1 {
		// measured ones by their latency, the rest after in list order
		lat := func(m settings.NamedProxy) time.Duration {
			if l := healthOf(m.ID).latency; l > 0 {
				return l
			}
			return 1<<63 - 1
		}
		slices.SortStableFunc(up, func(a, b settings.NamedProxy) int {
			la, lb := lat(a), lat(b)
			switch {
			case la < lb:
				return -1
			case la > lb:
				return 1
			}
			return 0
		})
		// the one in use stays until another is clearly faster: a few
		// milliseconds either way would move every new connection
		if cur := groupState.using[g.ID]; cur != "" && cur != up[0].ID {
			if i := slices.IndexFunc(up, func(m settings.NamedProxy) bool { return m.ID == cur }); i > 0 {
				if lc, lb := lat(up[i]), lat(up[0]); lc != 1<<63-1 && lc <= lb*5/4+10*time.Millisecond {
					c := up[i]
					up = append(up[:i], up[i+1:]...)
					up = append([]settings.NamedProxy{c}, up...)
				}
			}
		}
	}
	slices.SortStableFunc(down, func(a, b settings.NamedProxy) int {
		return healthOf(a.ID).downUntil.Compare(healthOf(b.ID).downUntil)
	})
	return append(up, down...)
}

// groupMember is settings.GroupMember: the member first in g's order
// now. It has the members measured when that is due.
func groupMember(g settings.NamedProxy, ms []settings.NamedProxy) settings.NamedProxy {
	probeDue(g, ms)
	return groupOrder(g, ms)[0]
}

// GroupUsing is the id of the member a request through g goes through
// first now; "" for a proxy that isn't a group.
func GroupUsing(g settings.NamedProxy) string {
	ms := settings.GroupMembers(g, settings.Shared().Proxies)
	if len(ms) == 0 {
		return ""
	}
	return groupOrder(g, ms)[0].ID
}

func memberWorked(g settings.NamedProxy, m settings.NamedProxy) {
	groupState.Lock()
	defer groupState.Unlock()
	h := healthOf(m.ID)
	h.downUntil, h.fails = time.Time{}, 0
	if len(groupState.using) >= 256 {
		clear(groupState.using)
	}
	groupState.using[g.ID] = m.ID
}

func memberFailed(m settings.NamedProxy) {
	groupState.Lock()
	defer groupState.Unlock()
	h := healthOf(m.ID)
	wait := GroupSkip
	for i := 0; i < h.fails && wait < GroupSkipMax; i++ {
		wait *= 2
	}
	h.downUntil = groupNow().Add(min(wait, GroupSkipMax))
	h.fails++
}

// probeDue has g's members measured, in the background, when they
// haven't been for GroupProbeEvery.
func probeDue(g settings.NamedProxy, ms []settings.NamedProxy) {
	groupState.Lock()
	if groupState.probing[g.ID] || groupNow().Sub(groupState.probed[g.ID]) < GroupProbeEvery {
		groupState.Unlock()
		return
	}
	groupState.probing[g.ID] = true
	if len(groupState.probed) >= 256 {
		clear(groupState.probed)
	}
	groupState.probed[g.ID] = groupNow()
	groupState.Unlock()
	go func() {
		defer func() {
			groupState.Lock()
			delete(groupState.probing, g.ID)
			groupState.Unlock()
		}()
		probeMembers(ms)
	}()
}

// probeMembers measures each member: how long its TCP connection takes.
// One that takes none goes last as a failed request's would; one that
// does keeps any wait a request's failure gave it, since a proxy that
// takes connections may still not carry them.
func probeMembers(ms []settings.NamedProxy) {
	var wg sync.WaitGroup
	for _, m := range ms {
		addr := memberAddr(m)
		if addr == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), groupProbeWait)
			defer cancel()
			start := time.Now()
			c, err := groupDial(ctx, "tcp", addr)
			took := time.Since(start)
			if err != nil {
				memberFailed(m)
				return
			}
			_ = c.Close()
			groupState.Lock()
			h := healthOf(m.ID)
			h.latency, h.measured = max(took, time.Microsecond), groupNow()
			groupState.Unlock()
		}()
	}
	wg.Wait()
}

// memberAddr is the host:port a member's connection goes to: the
// proxy's, or an SSH server's.
func memberAddr(m settings.NamedProxy) string {
	raw := strings.TrimSpace(m.URL)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	if p := u.Port(); p != "" {
		return net.JoinHostPort(u.Hostname(), p)
	}
	port := map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080", "ssh": "22"}[strings.ToLower(u.Scheme)]
	if port == "" {
		return ""
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// groupFor is the group req goes through, ok false when its proxy is
// none: its provider's own choice, else the global one, which a host on
// the user's network goes around (onLAN) as Func has it.
func groupFor(req *http.Request) (settings.NamedProxy, []settings.NamedProxy, bool) {
	if req.URL == nil || Held(req.Context()) != nil || loopback(req.URL.Hostname()) {
		return settings.NamedProxy{}, nil, false
	}
	c := choiceOf(req.Context())
	global := c == ""
	if global {
		c = settings.Shared().Proxy
	}
	id := settings.ProxyID(c)
	if id == "" {
		return settings.NamedProxy{}, nil, false
	}
	all := settings.Shared().Proxies
	i := slices.IndexFunc(all, func(p settings.NamedProxy) bool { return p.ID == id })
	if i < 0 || !all[i].IsGroup() {
		return settings.NamedProxy{}, nil, false
	}
	ms := settings.GroupMembers(all[i], all)
	if len(ms) == 0 || global && onLAN(req.URL.Hostname()) {
		return settings.NamedProxy{}, nil, false
	}
	return all[i], ms, true
}

// throughGroup sends req through g's members in turn (groupOrder), each
// as its own saved proxy, while none takes the connection.
func throughGroup(req *http.Request, g settings.NamedProxy, ms []settings.NamedProxy, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	probeDue(g, ms)
	order := groupOrder(g, ms)
	// a body read once can't be sent again: one try
	if !(req.Body == nil || req.Body == http.NoBody || req.GetBody != nil) {
		order = order[:1]
	}
	var res *http.Response
	var err error
	for n, m := range order {
		if n > 0 && req.Context().Err() != nil {
			break
		}
		var got atomic.Bool
		ctx := context.WithValue(req.Context(), choiceKey{}, settings.ProxyRef(m.ID))
		if n < len(order)-1 {
			ctx = context.WithValue(ctx, tryCapKey{}, failoverTry)
		}
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { got.Store(true) }})
		r := req.Clone(ctx)
		if n > 0 && req.GetBody != nil {
			b, berr := req.GetBody()
			if berr != nil {
				return nil, berr
			}
			r.Body = b
		}
		res, err = send(r)
		if err == nil {
			memberWorked(g, m)
			return res, nil
		}
		if got.Load() || req.Context().Err() != nil || !memberFault(err) {
			return res, err
		}
		memberFailed(m)
		if n < len(order)-1 {
			groupLog("proxy: %s of %s took no connection to %s (%v); trying %s", m.Name, g.Name, req.URL.Host, memberErr(err), order[n+1].Name)
		}
	}
	return res, err
}

// memberFault is whether err, a request's that never had a connection
// handed to it, is the proxy's: a certificate the vendor's name doesn't
// check out against is the vendor's (or the network's) whichever proxy
// carries it.
func memberFault(err error) bool {
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	return !errors.As(err, &unknown) && !errors.As(err, &host) && !errors.As(err, &invalid) && !errors.As(err, &verify)
}

// memberErr is err's text with any proxy login in it left out.
func memberErr(err error) string {
	s := err.Error()
	for _, f := range strings.Fields(s) {
		if u, perr := url.Parse(strings.Trim(f, `"',()`)); perr == nil && u.User != nil {
			s = strings.ReplaceAll(s, u.User.String()+"@", "")
		}
	}
	return s
}
