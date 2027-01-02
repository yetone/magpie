package artifact

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base32"
	"encoding/json"
	"html"
	"io"
	"log"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/site"

	"github.com/yetone/magpie/internal/beat"
)

// The listener that serves the pages shared on the local network (lan.go),
// open while there is one and apart from the gateway's: it knows those
// pages, their files, the libraries they use and their comments, and
// answers everything else with the same 404. It takes no gateway key and
// no sign-in, and does nothing on their word.
//
// A guest's browser is believed for nothing it can set. A request is judged
// by the connection it came on, by a Host that must be the address it came
// to, and by its Origin (lanAllowed); the page is another's code and runs
// in the sandbox it has on usemagpie.ai.

const (
	// lanTick is how often another process's change to lan.json, or one of
	// this computer's addresses, is looked for
	lanTick = 3 * time.Second
	// lanLook is how long the addresses looked up hold: to the third tick.
	// It is half a tick less than three, as the ticks are on the beat and the
	// look comes a moment after one
	lanLook = 3*lanTick - lanTick/2
	// lanRecheck is how long an answer under way goes on after its page is
	// no longer shared
	lanRecheck = 250 * time.Millisecond
	// the connections open at once, of everyone and of one computer
	lanConns     = 256
	lanConnsEach = 32
)

var (
	// lanLast is how long the port stays after the last page is stopped,
	// answering only that nothing is shared: a guest's open view, which asks
	// every four seconds, then says so, not that it can't reach this computer
	lanLast = 5 * time.Second

	lanKicked = make(chan struct{}, 1)
	// lanUp is where the pages are served by this process, and the network
	// each address is on: nil when it isn't the one that serves them
	lanUp atomic.Pointer[map[netip.AddrPort]netip.Prefix]
	// lanPorts is the ports tried in turn, the one the links have first; 0
	// is any that is free
	lanPorts = func(had int) []int {
		ps := []int{lanPort, 3429, 3431, 3433, 3434, 3438, 3441, 3442, 3443, 0, 0, 0}
		if had > 0 {
			ps = append([]int{had}, slices.DeleteFunc(ps, func(p int) bool { return p == had })...)
		}
		return ps
	}
)

// kickLAN has KeepLAN look at which pages are shared now.
func kickLAN() {
	select {
	case lanKicked <- struct{}{}:
	default:
	}
}

// KeepLAN serves the pages shared on the local network until ctx ends: in
// the magpie whose gateway serves, so one of them does.
func KeepLAN(ctx context.Context) {
	s := &lanServer{}
	if err := mendLAN(); err != nil {
		log.Printf("artifact: which pages are shared on the local network couldn't be read: %v", err)
	}
	lanUp.Store(&map[netip.AddrPort]netip.Prefix{})
	defer func() {
		s.close()
		lanUp.Store(nil)
	}()
	for {
		wait := s.sync()
		next := beat.Next(lanTick)
		if wait < lanTick { // the port is due to close before the beat may be
			next = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-lanKicked:
			s.looked = time.Time{}
		case <-next:
		}
	}
}

type lanServer struct {
	looked time.Time // sync's alone
	none   time.Time // sync's alone: since when nothing is shared
	port   int       // sync's alone

	mu    sync.Mutex
	srv   *http.Server
	lns   map[netip.Prefix]net.Listener
	runs  sync.WaitGroup
	conns map[netip.Addr]int
	open  int
	wrote map[netip.Addr]*lanWrites
	// refs is the libraries a version of a shared page names, by the
	// link's id and not the page's: another page may have that by now
	refs map[string]map[string]bool
}

// sync opens the port, moves it to the addresses this computer has now, or
// closes it when nothing is shared. It says when to look again.
func (s *lanServer) sync() time.Duration {
	pages, had, err := lanShares()
	if err != nil {
		mendLAN() // looked at again at the next tick
	}
	if err != nil || len(pages) == 0 {
		// what can't be read shares nothing: lanFind finds no page either
		if !s.up() {
			return lanTick
		}
		if s.none.IsZero() {
			s.none = time.Now()
		}
		if left := lanLast - time.Since(s.none); left > 0 {
			return min(left, lanTick)
		}
		s.close()
		return lanTick
	}
	s.none = time.Time{}
	if s.up() && time.Since(s.looked) < lanLook {
		return lanTick
	}
	s.looked = time.Now()
	maps.DeleteFunc(pages, func(id string, _ LANShare) bool { _, err := readMeta(id); return err != nil })
	var hosts []netip.Prefix
	if len(pages) > 0 && !LANContained() {
		// a network no page was shared on hears nothing of them
		shares := slices.Collect(maps.Values(pages))
		hosts = slices.DeleteFunc(lanHosts(), func(h netip.Prefix) bool {
			return !slices.ContainsFunc(shares, func(l LANShare) bool { return l.at(h) })
		})
	}
	if len(hosts) == 0 {
		s.close()
	} else {
		s.serve(pages, had, hosts)
	}
	return lanTick
}

func (s *lanServer) up() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv != nil
}

// serve has the pages served at hosts.
func (s *lanServer) serve(pages map[string]LANShare, had int, hosts []netip.Prefix) {
	s.mu.Lock()
	for h, l := range s.lns {
		if !slices.Contains(hosts, h) {
			delete(s.lns, h)
			l.Close()
		}
	}
	gone := s.srv != nil && len(s.lns) == 0
	s.mu.Unlock()
	if gone {
		s.close()
	}
	if !s.up() {
		lns, port := lanListen(hosts, had)
		if port == 0 {
			return // tried again at the next tick; the user is told (LANState.Down)
		}
		s.port = port
		s.mu.Lock()
		s.srv = &http.Server{
			Handler:           s,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       20 * time.Second,
			IdleTimeout:       time.Minute,
			MaxHeaderBytes:    16 << 10,
			// an address of a request holds the token
			ErrorLog: log.New(io.Discard, "", 0),
		}
		s.lns = map[netip.Prefix]net.Listener{}
		s.conns, s.open = map[netip.Addr]int{}, 0
		for h, l := range lns {
			s.run(h, l)
		}
		s.mu.Unlock()
		log.Printf("artifact: pages shared on the local network are served on port %d", port)
	} else {
		for _, h := range hosts {
			s.mu.Lock()
			had := s.lns[h] != nil
			s.mu.Unlock()
			if had {
				continue
			}
			if l, err := lanListenAt(h.Addr(), s.port); err == nil {
				s.mu.Lock()
				s.run(h, l)
				s.mu.Unlock()
			}
		}
	}
	s.tell()
	if had == s.port && !slices.ContainsFunc(slices.Collect(maps.Values(pages)), func(l LANShare) bool { return l.Port == 0 }) {
		return
	}
	if err := keepLANPort(s.port); err != nil {
		log.Printf("artifact: the port of the pages shared on the local network couldn't be kept: %v", err)
	}
}

// keepLANPort keeps that the pages are served on port, and that it is the
// one a link shared since the last time is sent with.
func keepLANPort(port int) error {
	me, err := lanComputer()
	if err != nil {
		return err
	}
	defer lock()()
	return changeLANIndex(func(x *lanIndex) bool {
		for _, id := range x.Pages {
			if l, err := readLAN(id, me); err == nil && l != nil && l.Port == 0 {
				l.Port = port
				if err := writeLAN(id, *l); err != nil {
					log.Printf("artifact: the port of a page shared on the local network couldn't be kept: %v", err)
				}
			}
		}
		had := x.Port
		x.Port = port
		return had != port
	})
}

// run serves on l, under mu.
func (s *lanServer) run(h netip.Prefix, l net.Listener) {
	s.lns[h] = l
	srv := s.srv
	s.runs.Add(1)
	go func() {
		defer s.runs.Done()
		srv.Serve(lanListener{l, s})
		// closed here, or by the system as its network went away
		s.mu.Lock()
		lost := s.lns[h] == l
		if lost {
			delete(s.lns, h)
		}
		s.mu.Unlock()
		if lost {
			s.tell()
			kickLAN()
		}
	}()
}

// tell says where the pages are served.
func (s *lanServer) tell() {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := map[netip.AddrPort]netip.Prefix{}
	for h, l := range s.lns {
		if a, err := netip.ParseAddrPort(l.Addr().String()); err == nil {
			at[a] = h
		}
	}
	lanUp.Store(&at)
}

// close ends every connection and lets the port go.
func (s *lanServer) close() {
	s.mu.Lock()
	srv := s.srv
	s.srv, s.lns, s.refs = nil, nil, nil
	s.mu.Unlock()
	if srv == nil {
		return
	}
	s.tell()
	srv.Close()
	s.runs.Wait()
	log.Print("artifact: no page is shared on the local network: its port is closed")
}

// lanListen opens one port at each of hosts, the first that is free at all
// of them. An address that takes no port at all, gone since it was read, is
// left out.
func lanListen(hosts []netip.Prefix, had int) (map[netip.Prefix]net.Listener, int) {
	for _, p := range lanPorts(had) {
		lns, taken := map[netip.Prefix]net.Listener{}, false
		for _, h := range hosts {
			l, err := lanListenAt(h.Addr(), p)
			if err != nil {
				if l, err := lanListenAt(h.Addr(), 0); err == nil {
					l.Close()
					taken = true
					break
				}
				continue
			}
			lns[h], p = l, l.Addr().(*net.TCPAddr).Port
		}
		if !taken && len(lns) > 0 {
			return lns, p
		}
		for _, l := range lns {
			l.Close()
		}
	}
	return nil, 0
}

var errLANTaken = &net.OpError{Op: "listen", Err: os.ErrExist}

// lanListenAt listens at one address, never at every one this computer
// has. A program that listens at all of them has the port too: some systems
// let both, and a guest would reach either.
func lanListenAt(h netip.Addr, port int) (net.Listener, error) {
	at := netip.AddrPortFrom(h, uint16(port)).String()
	if port != 0 {
		if c, err := net.DialTimeout("tcp4", at, 200*time.Millisecond); err == nil {
			c.Close()
			return nil, errLANTaken
		}
	}
	return net.Listen("tcp4", at)
}

// lanListener turns a connection away while there are too many.
type lanListener struct {
	net.Listener
	s *lanServer
}

func (l lanListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		from := addrOf(c.RemoteAddr().String())
		if !l.s.come(from) {
			c.Close()
			continue
		}
		return &lanConn{Conn: c, gone: sync.OnceFunc(func() { l.s.left(from) })}, nil
	}
}

type lanConn struct {
	net.Conn
	gone func()
}

func (c *lanConn) Close() error {
	c.gone()
	return c.Conn.Close()
}

func (s *lanServer) come(from netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open >= lanConns || s.conns[from] >= lanConnsEach {
		return false
	}
	s.open++
	s.conns[from]++
	return true
}

func (s *lanServer) left(from netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[from] == 0 {
		return // of a server closed since
	}
	s.open--
	if s.conns[from]--; s.conns[from] == 0 {
		delete(s.conns, from)
	}
}

func addrOf(hostport string) netip.Addr {
	a, _ := netip.ParseAddrPort(hostport)
	return a.Addr().Unmap()
}

// lanForwarded are what a proxy or a tunnel in front adds. The page is for
// who can reach this computer's own address, so one is refused.
var lanForwarded = []string{
	"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "Via",
	"Cf-Connecting-Ip", "Cf-Ray", "Cdn-Loop", "True-Client-Ip", "Fly-Client-Ip", "X-Original-Forwarded-For",
	"Tailscale-User-Login", "Tailscale-Funnel-Request",
}

// lanAllowed is whether r may be answered at all: it came to an address
// the pages are served at, from the same network or from this computer,
// under that address's own name and not another's (a page that points its
// name here is one), through no proxy, and, when a page sent it, from the
// guest's own view of the page. framed: r is for a file of the page, which
// the page itself, whose origin is "null", may read.
func lanAllowed(r *http.Request, framed bool) bool {
	here, on := lanHere(r)
	if !on.IsValid() {
		return false
	}
	if from := addrOf(r.RemoteAddr); from != here.Addr() && !(from.Is4() && from.IsPrivate()) {
		return false
	}
	if r.Host != here.String() || !strings.HasPrefix(r.RequestURI, "/") {
		return false
	}
	for _, k := range lanForwarded {
		if _, ok := r.Header[k]; ok {
			return false
		}
	}
	own := "http://" + here.String()
	from := r.Header["Origin"]
	if len(from) > 1 {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return len(from) == 0 || from[0] == own || framed && from[0] == "null"
	case http.MethodPost:
		site := r.Header.Get("Sec-Fetch-Site")
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		return len(from) == 1 && from[0] == own && (site == "" || site == "same-origin") && ct == "application/json"
	}
	return false
}

// lanHere is the address r came to and the network that is on: none when no
// page is served there.
func lanHere(r *http.Request) (at netip.AddrPort, on netip.Prefix) {
	la, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	up := lanUp.Load()
	if la == nil || up == nil {
		return at, on
	}
	at, _ = netip.ParseAddrPort(la.String())
	at = netip.AddrPortFrom(at.Addr().Unmap(), at.Port())
	return at, (*up)[at]
}

// lanPage is a page shared on the local network, as one request has it.
type lanPage struct {
	LANShare
	a *Artifact
	n int // the version shown
}

// key names the page in the addresses of its own files. The page reads
// them, and is never told the link's token, which would let it comment and
// give itself a name.
func (p *lanPage) key() string { return lanKey(p.Token, "page:"+p.ID) }

func lanKey(secret, of string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(of))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(m.Sum(nil)[:20]))
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// lanFind is the shared page that is says it is, read afresh: one no longer
// shared is found no more.
func lanFind(is func(id string, l LANShare) bool) *lanPage {
	shares, _, err := lanShares()
	if err != nil {
		return nil
	}
	var id string
	for i, l := range shares {
		if is(i, l) {
			id = i
		}
	}
	if id == "" {
		return nil
	}
	a, err := readMeta(id)
	if err != nil {
		return nil
	}
	p := &lanPage{LANShare: shares[id], a: a}
	if p.n = p.shown(a); p.n == 0 {
		return nil
	}
	return p
}

// on is whether p is shared still, at the same link.
func (p *lanPage) on() bool {
	l, err := LANShared(p.a.ID)
	return err == nil && l != nil && l.ID == p.ID
}

// lanWriter ends an answer whose page is no longer shared, and one whose
// reader takes nothing (takes). It looks before the first byte too: the
// page was found by its link, and what is answered with is read by its id,
// which another page may have got in between (MovePage).
type lanWriter struct {
	http.ResponseWriter
	p  *lanPage
	at time.Time
}

func (w *lanWriter) Write(b []byte) (int, error) {
	now := time.Now()
	if now.Sub(w.at) > lanRecheck {
		if !w.p.on() {
			panic(http.ErrAbortHandler)
		}
		w.at = now
	}
	return w.ResponseWriter.Write(b)
}

// lanAnswerIn is how long an answer of size bytes may take in all, however
// it is read: a slow network's 256 KB a second, and half a minute.
var lanAnswerIn = func(size int64) time.Duration {
	return 30*time.Second + time.Duration(size)*time.Second/(256<<10)
}

// takes says how large the answer is, once it is known.
func (w *lanWriter) takes(size int64) {
	http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(lanAnswerIn(size)))
}

func (s *lanServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if e := recover(); e != nil {
			if e != http.ErrAbortHandler {
				// never the address, which holds the token
				log.Printf("artifact: a page shared on the local network couldn't be served: %T", e)
			}
			panic(http.ErrAbortHandler)
		}
	}()
	// until the answer is known: the wait for a text (lanTurn), and to say
	// that there was no turn
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(lanTurn + 10*time.Second))
	h := w.Header()
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex")
	first, rest, slash := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	framed := first == "p" || first == "_blob"
	if !lanAllowed(r, framed) {
		lanGone(w, r)
		return
	}
	read := r.Method != http.MethodPost
	_, on := lanHere(r)
	lanFind := func(is func(id string, l LANShare) bool) *lanPage {
		return lanFind(func(id string, l LANShare) bool { return l.at(on) && is(id, l) })
	}
	switch {
	case first == "p" && read:
		key, rest, _ := strings.Cut(rest, "/")
		n, name, ok := strings.Cut(rest, "/")
		p := lanFind(func(_ string, l LANShare) bool { return same(lanKey(l.Token, "page:"+l.ID), key) })
		if p == nil || !ok || n != strconv.Itoa(p.n) {
			break
		}
		s.file(&lanWriter{ResponseWriter: w, p: p}, r, name)
		return
	case first == "_blob" && read:
		p := lanFind(func(id string, _ LANShare) bool { _, _, err := AssetFile(id, rest); return err == nil })
		if p == nil {
			break
		}
		s.asset(&lanWriter{ResponseWriter: w, p: p}, r, rest)
		return
	case !framed && first != "":
		p := lanFind(func(_ string, l LANShare) bool { return same(l.Token, first) })
		if p == nil {
			break
		}
		lw := &lanWriter{ResponseWriter: w, p: p}
		switch {
		case !slash && read:
			h.Set("Location", "/"+p.Token+"/")
			w.WriteHeader(http.StatusFound)
			return
		case rest == "" && read:
			s.view(lw, r)
			return
		case rest == "now" && read:
			s.now(lw, r)
			return
		case rest == "comments" && !read:
			s.comments(lw, r)
			return
		case rest == "name" && !read:
			s.name(lw, r)
			return
		}
	}
	lanGone(w, r)
}

// lanNothing is what every refusal says, in the reader's language: the
// same for a wrong link, a page no longer shared and a request that isn't
// allowed.
var lanNothing = map[string]string{
	"en":    "Nothing is shared at this address any more.",
	"zh-CN": "这个地址没有分享的页面，或者已经停止分享。",
	"zh-TW": "這個網址沒有分享的頁面，或者已經停止分享。",
	"ja":    "このアドレスで共有されているページはありません。",
	"de":    "Unter dieser Adresse wird nichts mehr geteilt.",
}

func lanLang(accept string) string {
	l, _, _ := strings.Cut(strings.ToLower(accept), ",")
	l, _, _ = strings.Cut(strings.TrimSpace(l), ";")
	for _, p := range []string{"zh-tw", "zh-hk", "zh-mo", "zh-hant"} {
		if strings.HasPrefix(l, p) {
			return "zh-TW"
		}
	}
	switch l, _, _ = strings.Cut(l, "-"); l {
	case "zh":
		return "zh-CN"
	case "ja", "de":
		return l
	}
	return "en"
}

func lanGone(w http.ResponseWriter, r *http.Request) {
	lang := lanLang(r.Header.Get("Accept-Language"))
	words := lanNothing[lang]
	b := `<!doctype html>
<html lang="` + lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + words + `</title>
<style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;background:#fff;color:#6e6e73}p{margin:0;padding:24px;text-align:center}@media (prefers-color-scheme:dark){body{background:#1c1c1e;color:#98989d}}</style>
</head><body><p>` + words + "</p></body></html>\n"
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	h.Set("Connection", "close") // one who has no link keeps no connection
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		io.WriteString(w, b)
	}
}

//go:embed lanview.html
var lanViewHTML string

// lanLocalCaps are what a page may declare that a guest misses nothing by:
// what the view has itself, and what only the owner's viewer shows. The
// rest is null on the page (SharedRuntime), and the view says so.
var lanLocalCaps = []string{"assets", "comments", "trace", "ui"}

// view is what a guest opens: the page in a frame of its own, as
// usemagpie.ai frames one (site/shares.js), and its comments
// (site/linkcomments.js).
func (s *lanServer) view(w *lanWriter, r *http.Request) {
	p := w.p
	nonce, key := newLANToken(), newLANToken()
	part := false
	for name := range p.a.Version(p.n).Capabilities {
		part = part || !slices.Contains(lanLocalCaps, name)
	}
	at := p.key()
	cfg, err := json.Marshal(map[string]any{"id": at[:16], "src": "/p/" + at + "/" + strconv.Itoa(p.n) + "/", "key": key, "version": p.n, "part": part})
	if err != nil {
		lanGone(w.ResponseWriter, r)
		return
	}
	b := strings.NewReplacer(
		"{{title}}", html.EscapeString(p.title()),
		"{{nonce}}", nonce,
		"{{talk}}", strings.ReplaceAll(site.Comments, "\nexport ", "\n"),
		"{{cfg}}", string(cfg),
	).Replace(lanViewHTML)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'unsafe-inline'; frame-src 'self'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(b))
}

// title is what the page is called at the version shown. The artifact's own
// title is its newest version's, which may wait for the user (Upto).
func (p *lanPage) title() string {
	v := p.a.Version(p.n)
	title := v.Title
	if v == p.a.Latest() {
		title = p.a.Title
	} else if title == "" {
		if f, err := os.Open(filepath.Join(versionDir(p.a.ID, p.n), Page)); err == nil {
			b, _ := io.ReadAll(io.LimitReader(f, 256<<10))
			f.Close()
			title = PageTitle(b)
		}
	}
	return cmp.Or(title, "Untitled")
}

// now is what an open view asks every few seconds: which version is shown,
// whether the comments changed, and who the guest is here. A view asks,
// rather than being told on a stream, so that one whose page is no longer
// shared gets a 404 and nothing is left open.
func (s *lanServer) now(w *lanWriter, r *http.Request) {
	out := map[string]any{"version": w.p.n, "seen": lanKey(w.p.Token, LinkStamp(w.p.a.ID))[:12]}
	if g, ok := lanGuestOf(r, w.p.ID); ok {
		out["me"] = map[string]string{"id": g.ID, "name": g.Name}
	}
	lanJSON(w, http.StatusOK, out)
}

func lanJSON(w *lanWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		status, b = http.StatusInternalServerError, []byte(`{"error":{"code":"internal"}}`)
	}
	lanJSONText(w, status, b)
}

func lanJSONText(w *lanWriter, status int, b []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.takes(int64(len(b)))
	w.WriteHeader(status)
	w.Write(b)
}

// lanPageCSP is the sandbox a shared page has on usemagpie.ai: an origin
// of its own, which reads no cookie and nothing of the view's.
const lanPageCSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads"

// file serves the version shown: its page, a file of it, or a library its
// text names. A script is compiled and the libraries' addresses made the
// page's own, as in a shared copy (shareBody).
func (s *lanServer) file(w *lanWriter, r *http.Request, name string) {
	p := w.p
	where, _, err := File(p.a.ID, p.n, name)
	if err != nil {
		if lib, ok := strings.CutPrefix(name, "_libs/"); ok {
			s.lib(w, r, lib)
		} else {
			lanGone(w.ResponseWriter, r)
		}
		return
	}
	page := name == "" || name == Page
	if !page {
		name, _ = CleanPath(name) // as File took it
	}
	f, err := os.Open(where)
	if err != nil || serverCode(p.a.Version(p.n).Capabilities, name) {
		if err == nil {
			f.Close()
		}
		lanGone(w.ResponseWriter, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		lanGone(w.ResponseWriter, r)
		return
	}
	ct := FileType(name)
	if page {
		ct = "text/html; charset=utf-8"
	}
	var content io.ReadSeeker = f
	size := fi.Size()
	if (page || isLibScannableText(name)) && size <= MaxPage {
		t, done, err := lanAnswers.get(r.Context(), "file/"+p.ID+"/"+strconv.Itoa(p.n)+"/"+name, addrOf(r.RemoteAddr), func(ctx context.Context) (lanMade, error) {
			return lanMakeText(ctx, f, int(size), name, page)
		})
		if err != nil {
			lanUnmade(w, r, err)
			return
		}
		defer done()
		content, size, ct = bytes.NewReader(t.b), int64(len(t.b)), cmp.Or(t.ct, ct)
	}
	lanFileHeaders(w, ct)
	w.takes(size)
	http.ServeContent(w, r, "", time.Time{}, content)
}

// lanUnmade answers for a text there is none of.
func lanUnmade(w *lanWriter, r *http.Request, err error) {
	status := http.StatusUnprocessableEntity
	switch err {
	case errLANBusy:
		status = http.StatusServiceUnavailable
		w.Header().Set("Retry-After", "10")
	case errLANTooLarge, errLANScript:
	default:
		lanGone(w.ResponseWriter, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(status)
	io.WriteString(w, err.Error()+"\n")
}

func lanMakeText(ctx context.Context, f io.Reader, size int, name string, page bool) (m lanMade, err error) {
	b := make([]byte, size)
	n, err := io.ReadFull(f, b)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return m, err
	}
	b = b[:n]
	// a .ts may be a video
	if !page && IsTranspilableScript(name) && len(b) <= MaxScriptSource && bytes.IndexByte(b, 0) < 0 {
		js, err := TransformJSX(ctx, name, string(b))
		if err != nil {
			return m, errLANScript
		}
		b, m.ct = []byte(js), "text/javascript; charset=utf-8"
	}
	if b, err = lanLibRefs(b, name); err != nil {
		return m, err
	}
	if page {
		b = Served(b)
	}
	if page || htmlName(name) {
		// window.claude, with nothing of this computer's behind it
		b = WithRuntime(b, SharedRuntime(nil))
	}
	m.b = b
	return m, nil
}

// lanLibRefs is b, file name's text, with the libraries it names at the
// page's own addresses. How large that is is counted first: an address may
// be many times the one it stands for.
func lanLibRefs(b []byte, name string) ([]byte, error) {
	// as sharedLibRefRe finds them, which for a file full of them takes many
	// times the file to say where
	from, to := []byte("/a/_libs/"), relativeLibsPrefix(name)
	next := func(at int) int {
		for {
			i := bytes.Index(b[at:], from)
			if i < 0 {
				return -1
			}
			at += i + len(from)
			if at < len(b) && (b[at]|0x20 >= 'a' && b[at]|0x20 <= 'z' || b[at] >= '0' && b[at] <= '9') {
				return at - len(from)
			}
		}
	}
	size, some := len(b), false
	for i := next(0); i >= 0; i = next(i + len(from)) {
		size += len(to) - len(from)
		some = true
	}
	if size > MaxPage {
		return nil, errLANTooLarge
	}
	if !some {
		return b, nil
	}
	out, at := make([]byte, 0, size), 0
	for i := next(0); i >= 0; i = next(at) {
		out = append(append(out, b[at:i]...), to...)
		at = i + len(from)
	}
	return append(out, b[at:]...), nil
}

func lanFileHeaders(w http.ResponseWriter, ct string) {
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", lanPageCSP)
	// the page's own scripts and fetches come from its opaque origin
	h.Set("Access-Control-Allow-Origin", "*")
}

// lib serves a library that comes with magpie, or one of the user's own
// that the page names: the others in their folder are nobody else's.
func (s *lanServer) lib(w *lanWriter, r *http.Request, name string) {
	from := addrOf(r.RemoteAddr)
	named, err := s.names(r.Context(), w.p, from, name)
	if err != nil {
		lanUnmade(w, r, err)
		return
	}
	t, done, err := lanAnswers.get(r.Context(), "lib/"+strconv.FormatBool(named)+"/"+name, from, func(context.Context) (m lanMade, err error) {
		b, ct, bundled, err := ReadLib(name, "/a/_libs/", false)
		if err != nil || len(b) == 0 || !bundled && !named {
			return m, errLANNone
		}
		if m.ct = ct; isLibScannableText(name) {
			b, err = lanLibRefs(b, "_libs/"+name)
		}
		m.b = b
		return m, err
	})
	if err != nil {
		lanUnmade(w, r, err)
		return
	}
	defer done()
	lanFileHeaders(w, t.ct)
	w.takes(int64(len(t.b)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(t.b))
}

// names is whether the version shown uses library lib: named by one of its
// files, or by a library that is. The version is read for it once.
func (s *lanServer) names(ctx context.Context, p *lanPage, from netip.Addr, lib string) (bool, error) {
	at := p.ID + "/" + strconv.Itoa(p.n)
	had := func() map[string]bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.refs[at]
	}
	if all := had(); all != nil {
		return all[lib], nil
	}
	t, done, err := lanAnswers.get(ctx, "libs/"+at, from, func(context.Context) (m lanMade, err error) {
		if m.libs = had(); m.libs != nil {
			return m, nil
		}
		m.libs = lanLibs(p)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.refs == nil || len(s.refs) > 64 {
			s.refs = map[string]map[string]bool{}
		}
		s.refs[at] = m.libs
		return m, nil
	})
	if err != nil {
		return false, err
	}
	done()
	return t.libs[lib], nil
}

// lanLibs is the libraries the version shown uses, its files read one at a
// time.
func lanLibs(p *lanPage) map[string]bool {
	all := map[string]bool{}
	var queue []string
	add := func(name string) {
		if !all[name] && len(all) < lanLibsMost {
			all[name] = true
			queue = append(queue, name)
		}
	}
	scan := func(b []byte) {
		eachMatch(sharedLibRefRe, b, func(m []int) { add(string(b[m[2]:m[3]])) })
	}
	shims := shimScan{}
	for _, name := range append([]string{Page}, p.a.Version(p.n).Files...) {
		if !isLibScannableText(name) {
			continue
		}
		where, _, err := File(p.a.ID, p.n, name)
		if err != nil {
			continue
		}
		if fi, err := os.Stat(where); err != nil || fi.Size() > MaxPage {
			continue
		}
		if b, err := os.ReadFile(where); err == nil {
			scan(b)
			shims.add(b)
		}
	}
	for _, name := range shims.scripts() {
		add(name)
	}
	for i := 0; i < len(queue); i++ {
		if !isLibScannableText(queue[i]) {
			continue
		}
		if b, _, _, err := ReadLib(queue[i], "/a/_libs/", false); err == nil {
			scan(b)
		}
	}
	return all
}

// asset serves one of the page's assets, at the address the page has it
// (/_blob/<id>).
func (s *lanServer) asset(w *lanWriter, r *http.Request, aid string) {
	where, a, err := AssetFile(w.p.a.ID, aid)
	if err != nil {
		lanGone(w.ResponseWriter, r)
		return
	}
	f, err := os.Open(where)
	if err != nil {
		lanGone(w.ResponseWriter, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		lanGone(w.ResponseWriter, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.ContentType)
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	if a.ContentType != "application/pdf" {
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; font-src 'self'; media-src 'self'")
	}
	w.takes(fi.Size())
	http.ServeContent(w, r, "", time.Time{}, f)
}

// FileType is the Content-Type a page's file is served with, by its name.
func FileType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".js", ".mjs", ".cjs":
		return "text/javascript; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".csv":
		return "text/csv; charset=utf-8"
	case ".md", ".txt", ".tsv", "":
		return "text/plain; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
