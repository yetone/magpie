package netproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// groupProxy is a fake HTTP proxy that counts what it carries and answers
// each request with code (200 when 0), as if from the vendor.
type groupProxy struct {
	*httptest.Server
	hits atomic.Int32
	addr string // host:port
}

func newGroupProxy(t *testing.T, name string, code int) *groupProxy {
	t.Helper()
	p := &groupProxy{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.hits.Add(1)
		if code != 0 {
			w.WriteHeader(code)
		}
		io.WriteString(w, name+" carried "+r.URL.String())
	}))
	t.Cleanup(p.Close)
	p.addr = strings.TrimPrefix(p.URL, "http://")
	return p
}

// groupWorld is a group's test: its settings saved, a transport through
// Dispatch whose dials to an address in down are refused, as a proxy
// whose process is gone refuses them, and a clock the test moves.
type groupWorld struct {
	tr   http.RoundTripper
	mu   sync.Mutex
	down map[string]bool
	now  time.Time
	log  []string
}

func newGroupWorld(t *testing.T, mode string, ps ...*groupProxy) *groupWorld {
	t.Helper()
	clearProxyEnv(t)
	w := &groupWorld{down: map[string]bool{}, now: time.Unix(1_800_000_000, 0)}
	var saved []settings.NamedProxy
	var ids []string
	for i, p := range ps {
		id := "pxm" + string(rune('a'+i))
		saved = append(saved, settings.NamedProxy{ID: id, Name: strings.ToUpper(id[3:]), URL: p.URL})
		ids = append(ids, id)
	}
	saved = append(saved, settings.NamedProxy{ID: "pxgrp", Name: "Group", Members: ids, Mode: mode})
	if err := settings.Save(settings.Settings{Proxies: saved}); err != nil {
		t.Fatal(err)
	}
	oldNow, oldLog, oldDial, oldEvery := groupNow, groupLog, groupDial, GroupProbeEvery
	groupNow = func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now }
	groupLog = func(f string, a ...any) { w.mu.Lock(); w.log = append(w.log, f); w.mu.Unlock() }
	// no measurement unless the test asks for one (probeMembers)
	GroupProbeEvery = 1 << 62
	resetGroups()
	groupState.probed["pxgrp"] = w.now
	t.Cleanup(func() {
		groupNow, groupLog, groupDial, GroupProbeEvery = oldNow, oldLog, oldDial, oldEvery
		resetGroups()
	})
	dial := (&net.Dialer{}).DialContext
	base := &http.Transport{Proxy: Func, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		w.mu.Lock()
		d := w.down[addr]
		w.mu.Unlock()
		if d {
			return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
		}
		return dial(ctx, network, addr)
	}}
	t.Cleanup(base.CloseIdleConnections)
	w.tr = Dispatch(base)
	t.Cleanup(w.tr.(*dispatch).CloseIdleConnections)
	return w
}

func resetGroups() {
	groupState.Lock()
	defer groupState.Unlock()
	clear(groupState.member)
	clear(groupState.using)
	clear(groupState.probed)
	clear(groupState.probing)
}

// setDown has the proxy at addr refuse connections (down) or take them;
// one that goes down drops those it had, as its process ending would.
func (w *groupWorld) setDown(addr string, down bool) {
	w.mu.Lock()
	w.down[addr] = down
	w.mu.Unlock()
	w.tr.(*dispatch).CloseIdleConnections()
}

func (w *groupWorld) later(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

// get sends a request through the group, as a provider set to it does.
func (w *groupWorld) get(t *testing.T) (string, int, error) {
	t.Helper()
	req, _ := http.NewRequestWithContext(With(context.Background(), "@pxgrp"), http.MethodGet, "http://vendor.example/v1/models", nil)
	res, err := w.tr.RoundTrip(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b), res.StatusCode, nil
}

// The first proxy of a group in order is gone: the request goes through
// the second, and so does the one after it, without trying the first
// again while it waits out its failure.
func TestGroupFirstDeadSecondCarries(t *testing.T) {
	a, b := newGroupProxy(t, "A", 0), newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, a, b)
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "A carried") {
		t.Fatalf("with both up the first carries it: %q, %v", got, err)
	}
	w.setDown(a.addr, true)
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "B carried") {
		t.Fatalf("the first gone, the second should carry it: %q, %v", got, err)
	}
	if len(w.log) != 1 {
		t.Fatalf("the move should be written once: %q", w.log)
	}
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "B carried") {
		t.Fatalf("while the first waits, the second carries it: %q, %v", got, err)
	}
	if len(w.log) != 1 {
		t.Fatalf("the first was tried again inside its wait: %q", w.log)
	}
	// what starts with an address (a CLI, a plugin) is given the second
	if addr, ok := settings.ResolveProxy("@pxgrp"); !ok || addr != b.URL {
		t.Fatalf("the group resolves to %q (%v), want the second, %s", addr, ok, b.URL)
	}
	// both gone: the request fails, it never goes direct
	w.setDown(b.addr, true)
	if got, _, err := w.get(t); err == nil {
		t.Fatalf("with every member gone the request was carried: %q", got)
	}
}

// A group by lowest latency takes the member whose connection is made
// fastest, and the next when that one fails.
func TestGroupLowestLatency(t *testing.T) {
	slow, fast := newGroupProxy(t, "slow", 0), newGroupProxy(t, "fast", 0)
	w := newGroupWorld(t, settings.ProxyLowestLatency, slow, fast)
	dial := (&net.Dialer{}).DialContext
	groupDial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == slow.addr {
			time.Sleep(80 * time.Millisecond)
		}
		return dial(ctx, network, addr)
	}
	all := settings.Shared().Proxies
	probeMembers(settings.GroupMembers(all[2], all))
	for range 3 {
		if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "fast carried") {
			t.Fatalf("the faster member should carry it: %q, %v", got, err)
		}
	}
	if slow.hits.Load() != 0 {
		t.Fatalf("the slow member carried %d", slow.hits.Load())
	}
	w.setDown(fast.addr, true)
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "slow carried") {
		t.Fatalf("the faster one gone, the slower should carry it: %q, %v", got, err)
	}
}

// An error the vendor answers, through a proxy that carried the request,
// is the request's own: it is returned, and no other member is asked.
func TestGroupUpstreamErrorStays(t *testing.T) {
	a, b := newGroupProxy(t, "A", http.StatusBadGateway), newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, a, b)
	got, code, err := w.get(t)
	if err != nil || code != http.StatusBadGateway || !strings.HasPrefix(got, "A carried") {
		t.Fatalf("the vendor's 502 should come back as it is: %q %d %v", got, code, err)
	}
	if b.hits.Load() != 0 || len(w.log) != 0 {
		t.Fatalf("a 502 moved the request on: B carried %d, log %q", b.hits.Load(), w.log)
	}
	if id := GroupUsing(settings.Shared().Proxies[2]); id != "pxma" {
		t.Fatalf("a 502 made the group leave its first member: using %q", id)
	}
}

// A member that failed is passed over while it waits, and tried again
// after: back up, it carries the requests again.
func TestGroupMemberBackAfterItsWait(t *testing.T) {
	a, b := newGroupProxy(t, "A", 0), newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, a, b)
	w.setDown(a.addr, true)
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "B carried") {
		t.Fatalf("the first gone, the second should carry it: %q, %v", got, err)
	}
	w.setDown(a.addr, false)
	w.later(GroupSkip - time.Second)
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "B carried") {
		t.Fatalf("inside its wait the first was tried: %q, %v", got, err)
	}
	w.later(2 * time.Second)
	if got, _, err := w.get(t); err != nil || !strings.HasPrefix(got, "A carried") {
		t.Fatalf("after its wait the first should carry it again: %q, %v", got, err)
	}
}

// A member that fails again before carrying anything waits twice as
// long each time.
func TestGroupMemberWaitDoubles(t *testing.T) {
	a, b := newGroupProxy(t, "A", 0), newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, a, b)
	w.setDown(a.addr, true)
	w.get(t)
	w.later(GroupSkip + time.Second)
	// its wait over, it is tried, fails again, and waits 2×GroupSkip
	if got, _, _ := w.get(t); !strings.HasPrefix(got, "B carried") || len(w.log) != 2 {
		t.Fatalf("after its wait the first should be tried and fail: %q, log %q", got, w.log)
	}
	w.setDown(a.addr, false)
	w.later(GroupSkip + time.Second)
	if got, _, _ := w.get(t); !strings.HasPrefix(got, "B carried") {
		t.Fatalf("a second failure in a row should wait twice as long: %q", got)
	}
	w.later(GroupSkip)
	if got, _, _ := w.get(t); !strings.HasPrefix(got, "A carried") {
		t.Fatalf("after the doubled wait the first should carry it: %q", got)
	}
}

// A body that can't be read again is sent once, through the first
// member: failing over would send nothing, or half of it.
func TestGroupBodyReadOnceTriedOnce(t *testing.T) {
	a, b := newGroupProxy(t, "A", 0), newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, a, b)
	w.setDown(a.addr, true)
	req, _ := http.NewRequestWithContext(With(context.Background(), "@pxgrp"), http.MethodPost, "http://vendor.example/v1/chat", io.NopCloser(strings.NewReader("turn")))
	if res, err := w.tr.RoundTrip(req); err == nil {
		res.Body.Close()
		t.Fatal("a body read once was sent again through the second member")
	}
	if b.hits.Load() != 0 {
		t.Fatalf("B carried %d", b.hits.Load())
	}
	// one that can (GetBody) goes on
	req, _ = http.NewRequestWithContext(With(context.Background(), "@pxgrp"), http.MethodPost, "http://vendor.example/v1/chat", strings.NewReader("turn"))
	res, err := w.tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if b.hits.Load() != 1 {
		t.Fatalf("B carried %d", b.hits.Load())
	}
}

// Settings' own proxy may be a group: every request without its own
// proxy fails over through it too.
func TestGroupAsTheGlobalProxy(t *testing.T) {
	a, b := newGroupProxy(t, "A", 0), newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, a, b)
	s := settings.Load()
	s.Proxy = "@pxgrp"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	old := lanLookup
	lanLookup = func(context.Context, string) ([]net.IPAddr, error) { return nil, &net.DNSError{IsNotFound: true} }
	t.Cleanup(func() { lanLookup = old; clear(lanCache.m) })
	w.setDown(a.addr, true)
	req, _ := http.NewRequest(http.MethodGet, "http://vendor.example/v1/models", nil)
	res, err := w.tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got, _ := io.ReadAll(res.Body); !strings.HasPrefix(string(got), "B carried") {
		t.Fatalf("the global group should fail over: %q", got)
	}
}

// A group is saved with its first member's address and login, which a
// magpie from before groups takes it for; members gone are dropped, and
// a group with an unknown mode is refused.
func TestGroupSavedForOlderVersions(t *testing.T) {
	clearProxyEnv(t)
	ps := []settings.NamedProxy{
		{ID: "pxa", Name: "A", URL: "http://127.0.0.1:7890", User: "u", Pass: "p"},
		{ID: "pxb", Name: "B", URL: "socks5://127.0.0.1:1080"},
		{ID: "pxg", Name: "G", Members: []string{"pxgone", "pxa", "pxb", "pxa"}},
	}
	if err := settings.Save(settings.Settings{Proxies: ps}); err != nil {
		t.Fatal(err)
	}
	g := settings.Load().Proxies[2]
	if g.URL != "http://127.0.0.1:7890" || g.User != "u" || g.Pass != "p" || strings.Join(g.Members, ",") != "pxa,pxb" {
		t.Fatalf("saved as %+v", g)
	}
	ps[2].Mode = "fastest"
	if err := settings.Save(settings.Settings{Proxies: ps}); err == nil {
		t.Fatal("an unknown mode was saved")
	}
}

// A proxy that takes the connection but won't open the tunnel (its
// CONNECT refused) is passed over as one that is gone: nothing of the
// request reached the vendor.
func TestGroupTunnelRefusedMovesOn(t *testing.T) {
	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "vendor "+r.URL.Path) }))
	t.Cleanup(vendor.Close)
	vendorAddr := strings.TrimPrefix(vendor.URL, "https://")
	refusing := newGroupProxy(t, "refusing", http.StatusBadGateway)
	var carried atomic.Int32
	tunnel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		up, err := net.Dial("tcp", vendorAddr) // every host is the vendor
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		carried.Add(1)
		w.WriteHeader(http.StatusOK)
		c, buf, _ := w.(http.Hijacker).Hijack()
		go func() { io.Copy(up, buf); up.Close() }()
		io.Copy(c, up)
		c.Close()
	}))
	t.Cleanup(tunnel.Close)
	w := newGroupWorld(t, settings.ProxyInOrder, refusing, &groupProxy{Server: tunnel, addr: strings.TrimPrefix(tunnel.URL, "http://")})
	base := vendor.Client().Transport.(*http.Transport).Clone()
	base.Proxy = Func
	base.TLSClientConfig.ServerName = "example.com"
	t.Cleanup(base.CloseIdleConnections)
	w.tr = Dispatch(base)
	t.Cleanup(w.tr.(*dispatch).CloseIdleConnections)
	req, _ := http.NewRequestWithContext(With(context.Background(), "@pxgrp"), http.MethodGet, "https://vendor.example/v1/models", nil)
	res, err := w.tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if string(got) != "vendor /v1/models" || carried.Load() != 1 || len(w.log) != 1 {
		t.Fatalf("a refused tunnel should move the request on: %q, carried %d, log %q", got, carried.Load(), w.log)
	}
}

// A proxy that took the connection and the request, then dropped it
// without an answer, may have sent the request on: it is not sent again
// through another member, whose answer would be a second turn.
func TestGroupNoSecondSendAfterTheConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var took atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			took.Add(1)
			buf := make([]byte, 4096)
			c.Read(buf) // the request, then nothing
			c.Close()
		}
	}()
	t.Cleanup(func() { ln.Close(); <-done })
	dropping := &groupProxy{Server: &httptest.Server{URL: "http://" + ln.Addr().String()}, addr: ln.Addr().String()}
	b := newGroupProxy(t, "B", 0)
	w := newGroupWorld(t, settings.ProxyInOrder, dropping, b)
	req, _ := http.NewRequestWithContext(With(context.Background(), "@pxgrp"), http.MethodPost, "http://vendor.example/v1/chat", strings.NewReader("turn"))
	if res, err := w.tr.RoundTrip(req); err == nil {
		res.Body.Close()
		t.Fatal("a dropped request came back answered")
	}
	if took.Load() != 1 || b.hits.Load() != 0 {
		t.Fatalf("the request was sent again: first took %d, B carried %d", took.Load(), b.hits.Load())
	}
}
