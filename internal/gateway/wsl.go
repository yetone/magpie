package gateway

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/wslrun"
)

// A WSL distro in NAT networking (WSL's default) reaches Windows at the
// address Windows has on the WSL network (vEthernet (WSL), 172.17.32.1 for
// a distro at 172.17.38.240), not at 127.0.0.1. magpie wrote that address
// into the distro's agents, but the gateway listened on 127.0.0.1 alone, so
// Codex and the other CLIs there were refused or timed out until the user
// shared magpie on the local network (zaidu259434 on X: "启动codex这些cli连接
// 会失败，没自动启动magpie的网关"). Now, while the gateway is on loopback, it
// also listens on each address Windows has on a WSL network, and a request
// that arrives there from that network with the WSL key (WSLKey, which
// magpie writes into those agents only) is this computer's, as it is from a
// distro in mirrored networking, whose 127.0.0.1 is Windows'. Anything else
// arriving there is judged as a request from another machine: a container
// of Docker Desktop's, which shares that network, has no key.

// WSLNets are the networks Windows has an address on that WSL distros reach
// it through (wslrun.Nets): the vEthernet (WSL…) adapters', NAT's and a
// bridged switch's. None off Windows. A var for the tests.
var WSLNets = wslNets

func wslNets() []*net.IPNet { return wslrun.Nets() }

// OnWSLNet says base (an agent's gateway URL) names an address Windows has
// on a WSL network: where a distro under NAT reaches the gateway.
func OnWSLNet(base string) bool {
	h := base
	if i := strings.Index(h, "://"); i >= 0 {
		h = h[i+3:]
	}
	if i := strings.IndexAny(h, "/?#"); i >= 0 {
		h = h[:i]
	}
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	if ip == nil {
		return false
	}
	return slices.ContainsFunc(WSLNets(), func(n *net.IPNet) bool { return n.IP.Equal(ip) }) || slices.ContainsFunc(WSLVia(), ip.Equal)
}

// A firewall that keeps WSL off vEthernet (WSL) and can't be opened (a
// company's 火绒企业版, H1_B1_K1 on X: "我wsl只能通过vEthernet(172开头)访问
// 主机，而防火墙不允许"), lets the distro reach Windows at its own address on
// the LAN all the same. A distro under NAT whose way to the gateway on the
// WSL network is found shut is pointed at such an address of Windows'
// (agent.wslFindVia), which the gateway, on loopback, then listens at too:
// the WSL vias, kept in magpie's folder (wsl-via), one address a line.
// Under NAT a distro's connection to that address comes from the address
// itself (Windows NATs it, tried on Windows 11 with WSL 2), and nothing
// else is let in there: a connection from anywhere else (the LAN) is
// closed as soon as it is taken (viaListener). A request that comes there
// from Windows' own address or a WSL network, with the WSL key, is this
// computer's, as on the WSL network (fromWSL).

// WSLVia are the WSL vias (wslrun.Via), and wslTrying those being tried.
// None off Windows unless the tests serve WSL there. Vars for the tests.
var WSLVia = func() []net.IP {
	if runtime.GOOS != "windows" && !wslServeEverywhere {
		return nil
	}
	v, _ := wslrun.Via()
	return v
}

var wslTrying = func() []net.IP {
	if runtime.GOOS != "windows" && !wslServeEverywhere {
		return nil
	}
	_, t := wslrun.Via()
	return t
}

// wslViaAll are the vias and those being tried: where the gateway listens.
func wslViaAll() []net.IP { return append(slices.Clone(WSLVia()), wslTrying()...) }

// SetWSLVia makes via the WSL vias and trying those tried
// (wslrun.SetVia); the gateway listens at them within wslWatch, at once in
// this process.
func SetWSLVia(via, trying []string) error {
	if err := wslrun.SetVia(via, trying); err != nil {
		return err
	}
	select {
	case wslLook <- struct{}{}:
	default:
	}
	return nil
}

// wslLook asks serveWSL to look again now.
var wslLook = make(chan struct{}, 1)

// viaListener lets in only connections from Windows' own address it
// listens at (a NATed distro's), or from a WSL network.
type viaListener struct{ net.Listener }

func (l viaListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if viaPeer(c.RemoteAddr(), c.LocalAddr()) {
			return c, nil
		}
		c.Close()
	}
}

// viaPeer: a connection from peer to local, a WSL via, is let in.
func viaPeer(peer, local net.Addr) bool {
	p, ok1 := peer.(*net.TCPAddr)
	l, ok2 := local.(*net.TCPAddr)
	if !ok1 || !ok2 {
		return false
	}
	return p.IP.Equal(l.IP) || slices.ContainsFunc(WSLNets(), func(n *net.IPNet) bool { return n.Contains(p.IP) })
}

// ownIP: this computer has ip on one of its interfaces now. A var for the
// tests.
var ownIP = func(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	return ok && slices.Contains(ownAddrs(), a.Unmap())
}

// wslRefused is lanGuard's answer to a request from a WSL network without
// the WSL key, while magpie isn't shared: a bare "isn't shared on the
// local network" told a user who shares nothing, with Claude Desktop's
// Code tab running in WSL, neither why nor what to do (CyberCaius on
// Discord).
const wslRefused = "this request came from WSL's network without magpie's WSL key, so magpie answers it as one from another machine, and magpie isn't shared on the local network. " +
	"An agent in WSL that magpie connects (the Agents page, the agent under the distro's name) sends the key. So does Claude Desktop's Code tab with WSL as its host, once Desktop is restarted: magpie writes the key into Desktop's gateway profile. " +
	"Anything else there, a Docker container on WSL's network included, is answered only while Settings → Network and sharing → Share on local network is on, with an enabled gateway key (Gateway → Gateway keys)"

// wslKeyPrefix starts the WSL key. Neither sk-magpie- (a named gateway
// key's, looked up among the keys) nor magpie- (the token with an agent's
// id after it, agentOf).
const wslKeyPrefix = "wsl-"

var wslKey struct {
	sync.Mutex
	v, at string // the key, and the file it was read from
}

func wslKeyPath() string { return filepath.Join(settings.Dir(), "wsl-key") }

// WSLKey is the key magpie gives the agents of a WSL distro that reaches
// the gateway on the WSL network (OnWSLNet): made once, kept in magpie's
// folder, readable by this user only. "" when it can't be read or made, and
// the agent is given the gateway's token as before.
func WSLKey() string {
	wslKey.Lock()
	defer wslKey.Unlock()
	path := wslKeyPath()
	if wslKey.v != "" && wslKey.at == path {
		return wslKey.v
	}
	b, err := os.ReadFile(path)
	if err == nil {
		if k := strings.TrimSpace(string(b)); strings.HasPrefix(k, wslKeyPrefix) && len(k) > len(wslKeyPrefix)+16 {
			wslKey.v, wslKey.at = k, path
			return k
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "" // unknown: never written over
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	k := wslKeyPrefix + hex.EncodeToString(buf)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return ""
	}
	// made 0600 first, so the write keeps that mode
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	} else if !errors.Is(err, os.ErrExist) {
		return ""
	}
	if err := edit.WriteAtomic(path, []byte(k+"\n")); err != nil {
		return ""
	}
	wslKey.v, wslKey.at = k, path
	return k
}

// WSLKeyMade is the WSL key when one was made, "" when not: for telling
// whether a key is it without making one.
func WSLKeyMade() string { return wslKeyHeld() }

// wslKeyHeld is the WSL key as the gateway takes it: the one in magpie's
// folder, read again when the cache is empty (another magpie made it).
func wslKeyHeld() string {
	path := wslKeyPath()
	wslKey.Lock()
	v, at := wslKey.v, wslKey.at
	wslKey.Unlock()
	if v != "" && at == path {
		return v
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return WSLKey()
}

// wslToken is what v, a key a caller sent, stands for when it is the WSL
// key k, or the local key (localKeyed): the gateway's token, with the
// agent's id after it when the key has one (WSLKey()+"-codex" is
// Token+"-codex", TokenFor). "" when it isn't.
func wslToken(v, k string) string {
	v = strings.TrimSpace(v)
	if k == "" || len(v) < len(k) {
		return ""
	}
	head, rest := v[:len(k)], v[len(k):]
	if subtle.ConstantTimeCompare([]byte(head), []byte(k)) != 1 {
		return ""
	}
	if rest == "" {
		return Token
	}
	if id, ok := strings.CutPrefix(rest, "-"); ok && id != "" {
		return Token + "-" + id
	}
	return ""
}

// fromWSL: r came to an address Windows has on a WSL network, from that
// network, with the WSL key.
func fromWSL(r *http.Request) bool {
	if !onWSLNet(r) {
		return false
	}
	k := wslKeyHeld()
	if k == "" {
		return false
	}
	if v, _ := r.Context().Value(wslPathKeyCtx{}).(string); wslToken(v, k) != "" {
		return true
	}
	return slices.ContainsFunc(callerKeys(r), func(v string) bool { return wslToken(v, k) != "" })
}

// wslPathKeyCtx holds the WSL key a request's path began with
// (takeWSLPathKey).
type wslPathKeyCtx struct{}

// takeWSLPathKey is r without the WSL key its path begins with, which is
// kept for fromWSL: /wsl-…/v1/messages is /v1/messages. A client that
// can't send the key as its own is given it in the address: Claude Science
// takes only ANTHROPIC_BASE_URL, with no key of magpie's (it sends its
// Claude sign-in as its bearer), and http there only to a loopback
// address, so in a distro under NAT it is given the relay magpie runs
// there (agent/claudescience_wsl.go), http://127.0.0.1:<port>/wsl-…, to
// this address on the WSL network. A path whose first segment isn't the
// key is left as it is.
func takeWSLPathKey(r *http.Request) *http.Request {
	seg, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if !strings.HasPrefix(seg, wslKeyPrefix) {
		return r
	}
	if wslToken(seg, wslKeyHeld()) == "" {
		return r
	}
	r2 := r.Clone(context.WithValue(r.Context(), wslPathKeyCtx{}, seg))
	r2.URL.Path = "/" + rest
	if raw := r2.URL.RawPath; raw != "" {
		_, rawRest, _ := strings.Cut(strings.TrimPrefix(raw, "/"), "/")
		r2.URL.RawPath = "/" + rawRest
	}
	r2.RequestURI = r2.URL.RequestURI()
	return r2
}

// asFromLoopback is r as a request from this computer: from loopback, its
// WSL key put back as the gateway's token, so it is judged, counted and
// routed as an agent on this machine's is.
func asFromLoopback(r *http.Request) *http.Request {
	r2 := r.Clone(r.Context())
	_, port, _ := net.SplitHostPort(r.RemoteAddr)
	r2.RemoteAddr = net.JoinHostPort("127.0.0.1", port)
	wslKeysAsTokens(r2)
	return r2
}

// onWSLNet: r came to an address Windows has on a WSL network, from that
// network (a distro's agent, or a Docker Desktop container beside it),
// whatever key it carries.
func onWSLNet(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(peer)
	la, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	tcp, ok := la.(*net.TCPAddr)
	if ip == nil || ip.IsLoopback() || !ok || tcp.IP.IsLoopback() || tcp.IP.IsUnspecified() {
		return false
	}
	return slices.ContainsFunc(WSLNets(), func(n *net.IPNet) bool { return n.IP.Equal(tcp.IP) && n.Contains(ip) }) ||
		slices.ContainsFunc(wslViaAll(), tcp.IP.Equal) && viaPeer(&net.TCPAddr{IP: ip}, tcp)
}

// wslKeyOnLoopback is r, a request from loopback, with the WSL key it
// carries put back as the gateway's token, as asFromLoopback does: an
// agent on this computer may be given a key of the WSL key's form, since
// the same key also goes with it into a distro. Claude Desktop's profile
// holds one (agent.desktopKey): a Code tab session with WSL as its host
// runs in the distro with the profile's address and key (2.7032's WSL
// sessions skip the provider_loopback refusal that SSH ones meet), while
// Desktop's own chats send the key here. Counted as the agent it names,
// as WSLKey()+"-<agent>" is from WSL. A request with no key of that form
// is r itself, and costs no read of the key.
func wslKeyOnLoopback(r *http.Request) *http.Request {
	if !slices.ContainsFunc(callerKeys(r), func(v string) bool { return strings.HasPrefix(v, wslKeyPrefix) }) {
		return r
	}
	r2 := r.Clone(r.Context())
	wslKeysAsTokens(r2)
	return r2
}

// wslKeyHere says r, on this computer's loopback, carries this computer's
// WSL key (in any place a key is read): a key only magpie hands out, as
// the local key is, so it gets in while a key is asked here too
// (KeyHere). Claude Desktop on Windows holds one form of its key for its
// own chats here and its Code tab's WSL sessions alike (agent.desktopKey),
// and only the WSL key's form passes in WSL: given the local key's, those
// sessions were refused from WSL (#10253).
func wslKeyHere(r *http.Request) bool {
	if !slices.ContainsFunc(callerKeys(r), func(v string) bool { return strings.HasPrefix(v, wslKeyPrefix) }) {
		return false
	}
	k := wslKeyHeld()
	return k != "" && slices.ContainsFunc(callerKeys(r), func(v string) bool { return wslToken(v, k) != "" })
}

// wslKeysAsTokens puts the token each WSL key r carries stands for
// (wslToken) in its place, in every place a key is read. r is a clone of
// the caller's own.
func wslKeysAsTokens(r *http.Request) { keysAsTokens(r, wslKeyHeld()) }

// keyAsToken is a copy of r with k, a key of magpie's own a caller sent
// (the local key), put back as the gateway's token wherever it was sent,
// so the rest of the gateway judges, counts and routes it as the token's.
func keyAsToken(r *http.Request, k string) *http.Request {
	r2 := r.Clone(r.Context())
	keysAsTokens(r2, k)
	return r2
}

// keysAsTokens puts the token each key of k's form r carries stands for
// (wslToken: with the agent's id after it when the key had one) in its
// place, in every place a key is read. r is a clone of the caller's own.
func keysAsTokens(r *http.Request, k string) {
	if a := strings.TrimSpace(r.Header.Get("Authorization")); len(a) >= 7 && strings.EqualFold(a[:7], "Bearer ") {
		if t := wslToken(a[7:], k); t != "" {
			r.Header.Set("Authorization", "Bearer "+t)
		}
	}
	for _, h := range []string{"x-api-key", "x-goog-api-key"} {
		if t := wslToken(r.Header.Get(h), k); t != "" {
			r.Header.Set(h, t)
		}
	}
	if q := r.URL.Query(); q.Has("key") {
		if t := wslToken(q.Get("key"), k); t != "" {
			q.Set("key", t)
			r.URL.RawQuery = q.Encode()
		}
	}
}

// wslWatch is how often the gateway looks for WSL networks come or gone:
// WSL's VM, and its adapter with it, starts with the first distro and goes
// with wsl --shutdown, often on another address. An agent started with the
// distro waits on its first requests until the gateway listens there (the
// Antigravity app's language server, through the relay magpie keeps in the
// distro, agent/wslrelay.go), so a few seconds: a look lists the network
// interfaces, a few milliseconds.
var wslWatch = 3 * time.Second

// serveWSL serves srv on each address Windows has on a WSL network, while
// the gateway listens on loopback alone, until ctx ends.
func (s *Server) serveWSL(ctx context.Context, srv *http.Server) {
	if runtime.GOOS != "windows" && !wslServeEverywhere {
		return
	}
	lns := map[string]net.Listener{}
	defer func() {
		for _, ln := range lns {
			ln.Close()
		}
	}()
	look := func() {
		want := map[string]bool{}
		via := map[string]bool{}
		if s.onLoopback() {
			for _, n := range WSLNets() {
				want[net.JoinHostPort(n.IP.String(), Port())] = true
			}
			for _, ip := range wslViaAll() {
				if a := net.JoinHostPort(ip.String(), Port()); !want[a] && ownIP(ip) {
					want[a], via[a] = true, true
				}
			}
		}
		for a, ln := range lns {
			if !want[a] {
				ln.Close()
				delete(lns, a)
			}
		}
		for a := range want {
			if lns[a] != nil {
				continue
			}
			ln, err := net.Listen("tcp", a)
			if err != nil {
				log.Printf("gateway: can't listen for WSL at %s: %v", a, err)
				continue
			}
			if via[a] {
				ln = viaListener{ln}
			}
			lns[a] = ln
			go srv.Serve(ln)
		}
	}
	look()
	t := time.NewTicker(wslWatch)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			look()
		case <-wslLook:
			look()
		}
	}
}

// wslServeEverywhere lets the tests serve WSL networks off Windows.
var wslServeEverywhere = false

// onLoopback: the gateway listens on loopback alone now — not shared on
// every address, nor at an address MAGPIE_ADDR pins beyond loopback.
func (s *Server) onLoopback() bool {
	s.lnMu.Lock()
	ln := s.ln
	s.lnMu.Unlock()
	if ln == nil {
		return false
	}
	a, ok := ln.Addr().(*net.TCPAddr)
	return ok && a.IP.IsLoopback()
}
