package artifact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact/linktest"
)

// lanLoop stands for this computer's address on its local network.
var lanLoop = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}

// lanNow is the addresses this computer has while onLAN serves.
var lanNow atomic.Pointer[[]netip.Prefix]

// onLAN serves the pages shared on the local network until the test ends,
// at lanNow, which is lanLoop until a test changes it.
func onLAN(t *testing.T) {
	t.Helper()
	hosts, ports, contained, last := lanHosts, lanPorts, LANContained, lanLast
	lanLast = time.Second
	lanNow.Store(&lanLoop)
	lanHosts = func() []netip.Prefix { return slices.Clone(*lanNow.Load()) }
	lanPorts = func(had int) []int { return []int{had, 0, 0, 0} }
	LANContained = func() bool { return false }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		KeepLAN(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		lanHosts, lanPorts, LANContained, lanLast = hosts, ports, contained, last
	})
}

func lanPublish(t *testing.T, title, page string) *Artifact {
	t.Helper()
	a, err := PublishPage(Publish{Title: title, Page: []byte(page), Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// lanShared shares a, and is its link: "http://127.0.0.1:port/token/".
func lanShared(t *testing.T, a *Artifact) string {
	t.Helper()
	if err := ShareLAN(a.ID); err != nil {
		t.Fatal(err)
	}
	st := lanState(t, a)
	if !st.On || st.Down || len(st.URLs) != 1 {
		t.Fatalf("shared: %+v", st)
	}
	return st.URLs[0]
}

// lanPut writes the page's share as it is, and that its port was port.
func lanPut(t *testing.T, id string, l LANShare, port int) {
	t.Helper()
	me, err := lanComputer()
	if err != nil {
		t.Fatal(err)
	}
	l.Computer, l.Nets = me, []netip.Prefix{lanLoop[0].Masked()}
	defer lock()()
	if err := errors.Join(writeLAN(id, l), changeLANIndex(func(x *lanIndex) bool {
		x.Pages, x.Port = append(slices.DeleteFunc(x.Pages, func(p string) bool { return p == id }), id), port
		return true
	})); err != nil {
		t.Fatal(err)
	}
}

func lanState(t *testing.T, a *Artifact) LANState {
	t.Helper()
	st, err := LANStateOf(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// The addresses offered are private IPv4 ones of a real network: no public
// one, no link-local one, none of a tunnel or of a bridge to this
// computer's own containers and virtual machines.
func TestPickLAN(t *testing.T) {
	at := func(name string, up bool, addrs ...string) lanIface {
		i := lanIface{name: name, up: up}
		for _, a := range addrs {
			ip := netip.MustParseAddr(a)
			i.addrs = append(i.addrs, netip.PrefixFrom(ip, ip.BitLen()-8))
		}
		return i
	}
	is := []lanIface{
		at("lo0", false, "127.0.0.1"),
		at("en5", true, "169.254.10.2", "fe80::1"),
		at("en1", true, "10.0.0.7", "fd00::7", "2001:db8::7"),
		at("en0", true, "192.168.1.5", "203.0.113.9"),
		at("utun3", false, "10.9.0.2"),
		at("tailscale0", true, "100.101.102.103"),
		at("docker0", true, "172.17.0.1"),
		at("br-0123456789ab", true, "172.18.0.1"),
		at("bridge100", true, "192.168.64.1"),
		at("bridge0", true, "192.168.2.1"),
		at("br-lan", true, "192.168.3.1"),
		at("vEthernet (Default Switch)", true, "172.29.0.1"),
		at("eth0", true, "172.20.1.2"),
	}
	said := func(first string, wsl bool) string {
		var f netip.Addr
		if first != "" {
			f = netip.MustParseAddr(first)
		}
		var out []string
		for _, a := range pickLAN(is, f, wsl) {
			if a.Bits() != 24 {
				t.Errorf("%s has lost its network's length", a)
			}
			out = append(out, a.Addr().String())
		}
		return strings.Join(out, " ")
	}
	if got, want := said("192.168.1.5", false), "192.168.1.5 10.0.0.7 192.168.2.1 192.168.3.1 172.20.1.2"; got != want {
		t.Errorf("offered %s, want %s", got, want)
	}
	if got, want := said("203.0.113.9", false), "10.0.0.7 192.168.1.5 192.168.2.1 192.168.3.1 172.20.1.2"; got != want {
		t.Errorf("with the internet reached from a public address: %s, want %s", got, want)
	}
	if got := said("", true); strings.Contains(got, "172.20.1.2") {
		t.Errorf("WSL's own address behind Windows is offered: %s", got)
	}
}

// Where no other computer can reach this one, nothing is shared, and why
// is said.
func TestLANCant(t *testing.T) {
	sandbox(t)
	onLAN(t)
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	for why, set := range map[string]func(){
		"container": func() { LANContained = func() bool { return true } },
		"address":   func() { lanHosts = func() []netip.Prefix { return nil } },
	} {
		contained, hosts := LANContained, lanHosts
		set()
		err, st := ShareLAN(a.ID), lanState(t, a)
		LANContained, lanHosts = contained, hosts
		if !errors.Is(err, ErrNoLAN) || st.Cant != why || st.On || len(st.URLs) != 0 {
			t.Errorf("%s: %v, %+v", why, err, st)
		}
	}
	if l, err := LANShared(a.ID); l != nil || err != nil {
		t.Errorf("shared after all: %v %v", l, err)
	}
}

// The link is this computer's: it is in one file of the page's folder, which
// Sync sends nothing of, and a copy of that on another computer, or one that
// doesn't read, shares nothing.
func TestLANStaysOnThisComputer(t *testing.T) {
	dir := sandbox(t)
	onLAN(t)
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	url := lanShared(t, a)
	l, err := LANShared(a.ID)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	seen := 0
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), l.Token) || strings.Contains(string(b), l.ID) {
			if seen++; p != filepath.Join(dir, a.ID, "lan.json") {
				t.Errorf("%s holds the link", p)
			}
			if fi, err := d.Info(); err != nil || fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
				t.Errorf("%s: %v, %v", p, fi.Mode(), err)
			}
		}
		return nil
	})
	if seen != 1 {
		t.Errorf("the link is in %d files", seen)
	}

	srv := shelf{}
	p := srv.put(t, a.ID)
	list, _ := json.Marshal(p)
	for _, b := range append(slices.Collect(maps.Values(srv)), list) {
		if s := string(b); strings.Contains(s, l.Token) || strings.Contains(s, l.ID) || strings.Contains(s, "lan.json") {
			t.Errorf("Sync sends the link: %.300s", s)
		}
	}

	me := lanComputer
	lanComputer = func() (string, error) { return "another", nil }
	st, gone := lanState(t, a), lanGet(t, url).status
	lanComputer = me
	if st.On || gone != 404 {
		t.Errorf("on another computer: %+v, %d", st, gone)
	}
	if got := lanGet(t, url).status; got != 200 {
		t.Fatalf("back on this one: %d", got)
	}

	// the list of where to look is made again from the folders
	if err := os.WriteFile(lanIndexPath(), []byte(`{"port":`), 0o600); err != nil {
		t.Fatal(err)
	}
	kickLAN()
	ok := false
	for end := time.Now().Add(20 * time.Second); !ok && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		ok = lanGet(t, url).status == 200
	}
	if x, err := readLANIndex(); !ok || err != nil || !slices.Equal(x.Pages, []string{a.ID}) || !strings.Contains(url, ":"+strconv.Itoa(x.Port)+"/") {
		t.Fatalf("with .lan.json cut in half: %v, %+v %v", ok, x, err)
	}

	b, _ := os.ReadFile(lanPath(a.ID))
	if err := os.WriteFile(lanPath(a.ID), b[:len(b)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LANStateOf(context.Background(), a.ID); err == nil {
		t.Error("a lan.json cut in half says how the page stands")
	}
	if got := lanGet(t, url).status; got == 200 {
		t.Error("a lan.json cut in half shares the page")
	}
	if err := ShareLAN(a.ID); err == nil {
		t.Error("a lan.json cut in half is written over")
	}
	if err := UnshareLAN(a.ID); err != nil {
		t.Errorf("and can't be stopped: %v", err)
	}
	if again := lanShared(t, a); again == url || lanGet(t, again).status != 200 {
		t.Error("nor shared after that")
	}
}

// Sync gave the page another address, and another computer's page came to
// the one it had (MovePage, TakePage). The link goes on opening the page it
// was given for, its guests' comments with it, and nothing of the page that
// came.
func TestLANMoved(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	page := func(lib, what string) []byte {
		return []byte(`<!doctype html><title>Plan</title><script src="/a/_libs/` + lib + `"></script><p>` + what)
	}
	use("a")
	a := publish(t, Publish{Page: page("mine.js", "one"), Agent: "codex"})
	first := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, first, 1)
	publish(t, Publish{ID: a.ID, Page: page("theirs.js", "theirs"), Agent: "claude"})
	theirs := srv.put(t, a.ID)

	use("a")
	if err := os.MkdirAll(filepath.Join(Dir(), "_libs"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mine.js", "theirs.js"} {
		if err := os.WriteFile(filepath.Join(Dir(), "_libs", name), []byte("window.lib = 1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, Publish{ID: a.ID, Page: page("mine.js", "mine"), Agent: "claude"})
	onLAN(t)
	link := lanShared(t, a)
	frame := lanFrameURL(t, link)
	if got := lanGet(t, frame+"_libs/mine.js").status; got != 200 {
		t.Fatalf("its library: %d", got)
	}
	ada := (&lanVisitor{t: t, link: link}).named("Ada")
	ada.say("bigger", "")
	was, _ := LANShared(a.ID)
	asked := lanFind(func(_ string, l LANShare) bool { return l.ID == was.ID })

	mine := pageAt(t, a.ID)
	to := mine.Line.ID(Marks{mine.Prints[1]: true})
	if err := MovePage(a.ID, to, "Mac mini"); err != nil {
		t.Fatal(err)
	}
	srv.mustTake(t, a.ID, theirs, 2)

	if got := lanFrame(t, link).body; !strings.Contains(got, "<p>mine") {
		t.Errorf("the link shows %q", got)
	}
	if got := lanGet(t, frame); got.status != 200 || !strings.Contains(got.body, "<p>mine") {
		t.Errorf("a view that was open: %d %q", got.status, got.body)
	}
	if l, err := LANShared(a.ID); l != nil || err != nil {
		t.Errorf("the page that came is shared: %v %v", l, err)
	}
	if l, err := LANShared(to); err != nil || l == nil || l.Token != was.Token || l.ID != was.ID {
		t.Errorf("the page that moved: %v %v", l, err)
	}
	ada.say("and blue", "")
	if got := ada.reads(); !strings.Contains(got, "bigger") || !strings.Contains(got, "and blue") {
		t.Errorf("its guest reads %q", got)
	}
	if f, err := readVisitors(a.ID); err != nil || len(f.Threads) != 0 {
		t.Errorf("the page that came has their comments: %+v %v", f.Threads, err)
	}
	if f, err := readVisitors(to); err != nil || len(f.Threads) != 2 {
		t.Errorf("the page that moved has %+v %v", f.Threads, err)
	}
	// an answer that found the page before it moved ends without a word of
	// the one there now
	w := httptest.NewRecorder()
	func() {
		defer func() {
			if e := recover(); e != http.ErrAbortHandler {
				t.Errorf("an answer under way: %v", e)
			}
		}()
		(&lanServer{}).file(&lanWriter{ResponseWriter: w, p: asked}, httptest.NewRequest("GET", "/", nil), "")
	}()
	if w.Body.Len() != 0 {
		t.Errorf("an answer under way goes on with %q", w.Body)
	}

	other := lanShared(t, mustGet(t, a.ID))
	at := lanFrameURL(t, other)
	if got := lanGet(t, at).body; !strings.Contains(got, "<p>theirs") {
		t.Errorf("the page that came, shared: %q", got)
	}
	for u, want := range map[string]int{at + "_libs/theirs.js": 200, at + "_libs/mine.js": 404, frame + "_libs/mine.js": 200, frame + "_libs/theirs.js": 404} {
		if got := lanGet(t, u).status; got != want {
			t.Errorf("%s: %d, want %d", u[strings.LastIndex(u, "/p/"):], got, want)
		}
	}
	if err := UnshareLAN(to); err != nil {
		t.Fatal(err)
	}
	if mine, theirs := lanGet(t, link).status, lanGet(t, other).status; mine != 404 || theirs != 200 {
		t.Errorf("stopped where it is now: %d, and the page that came %d", mine, theirs)
	}
}

// A page removed on another computer is archived where it is shared on the
// local network, and nobody there opens it any more.
func TestLANPageAway(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	big := bytes.Repeat([]byte("0123456789abcdef"), 4<<20/16)
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1"), Files: map[string][]byte{"big.bin": big}})
	p := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	onLAN(t)
	link := lanShared(t, a)
	res, err := http.Get(lanFrameURL(t, link) + "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, 1000)); err != nil {
		t.Fatal(err)
	}
	if err := PageAway(a.ID, p.Prints[0]); err != nil {
		t.Fatal(err)
	}
	if got := lanGet(t, link).status; got != 404 {
		t.Errorf("its link says %d", got)
	}
	got, err := Get(a.ID)
	if err != nil || !got.Archived || !pageAt(t, a.ID).Kept {
		t.Errorf("the page: %+v %v", got, err)
	}
	if l, err := LANShared(a.ID); l != nil || err != nil {
		t.Errorf("shared still: %v %v", l, err)
	}
	if _, err := os.Lstat(lanPath(a.ID)); err == nil {
		t.Error("its lan.json is still there")
	}
	time.Sleep(2 * lanRecheck)
	if n, err := io.Copy(io.Discard, res.Body); err == nil || n+1000 >= int64(len(big)) {
		t.Errorf("a file on its way goes on to its end: %d of %d, %v", n+1000, len(big), err)
	}
	u, _ := url.Parse(link)
	closed := false
	for end := time.Now().Add(20 * time.Second); !closed && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		c, err := net.DialTimeout("tcp4", u.Host, time.Second)
		if closed = err != nil; !closed {
			c.Close()
		}
	}
	if !closed {
		t.Error("nothing is shared, and the port is open")
	}
}

// magpie stopped while it took a shared page away: the share has ended and
// the page isn't archived for good yet. It is the next time, not deleted.
func TestLANPageAwayHalfWay(t *testing.T) {
	use := computers(t)
	srv := shelf{}
	use("a")
	a := publish(t, Publish{Page: []byte(planPage + "1")})
	p := srv.put(t, a.ID)
	use("b")
	srv.mustTake(t, a.ID, p, 1)
	lanPut(t, a.ID, LANShare{ID: newID(), Token: newLANToken(), Upto: 1}, 0)
	func() {
		defer lock()()
		if err := emptyLAN(a.ID); err != nil {
			t.Fatal(err)
		}
	}()
	if l, err := LANShared(a.ID); l != nil || err != nil {
		t.Errorf("an emptied record shares: %v %v", l, err)
	}
	if err := PageAway(a.ID, p.Prints[0]); err != nil {
		t.Fatal(err)
	}
	if got, err := Get(a.ID); err != nil || !got.Archived {
		t.Errorf("taken away again after a stop half way: %+v %v", got, err)
	}
}

// A link shows each new version, but one that a visitor's comment asked
// for only once the user gives it.
func TestLANVersions(t *testing.T) {
	sandbox(t)
	onLAN(t)
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	url := lanShared(t, a)
	shows := func(want string) {
		t.Helper()
		if got := lanFrame(t, url).body; !strings.Contains(got, want) {
			t.Fatalf("the link shows %q, want %q", got[:min(len(got), 60)], want)
		}
	}
	publish := func(page string, asked bool) *Artifact {
		t.Helper()
		a, err := PublishPage(Publish{ID: a.ID, Page: []byte("<!doctype html><p>" + page), Asked: asked})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	shows("<p>one")
	publish("two", false)
	shows("<p>two")
	publish("three", true)
	a = publish("four", false)
	shows("<p>two")
	if _, link, err := ListAll(a, 4); err != nil || link == nil || link.Held != 4 {
		t.Fatalf("the viewer isn't told of the waiting version: %+v %v", link, err)
	}
	if _, err := UpdateLink(context.Background(), a.ID, 3); !errors.Is(err, ErrConflict) {
		t.Fatalf("given a version that isn't the newest: %v", err)
	}
	shows("<p>two")
	if _, err := UpdateLink(context.Background(), a.ID, 4); err != nil {
		t.Fatal(err)
	}
	shows("<p>four")
	if err := Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	if l, err := LANShared(a.ID); l != nil || err != nil {
		t.Errorf("a deleted page's link is kept: %v %v", l, err)
	}
	if _, err := UpdateLink(context.Background(), a.ID, 4); err == nil {
		t.Error("a page shared nowhere has a link to update")
	}
}

// The two links are apart: stopping one leaves the other.
func TestLANApartFromTheSite(t *testing.T) {
	sandbox(t)
	site := linktest.New(t)
	onLAN(t)
	a, link := invited(t, site)
	url := lanShared(t, a)
	if err := UnshareLAN(a.ID); err != nil {
		t.Fatal(err)
	}
	if s, err := Shared(a.ID); err != nil || s == nil || s.ID != link || len(site.Links()) != 1 {
		t.Fatalf("stopping on the local network stopped the site's: %v %v", s, err)
	}
	if again := lanShared(t, a); again == url {
		t.Error("shared again, the link is the one that was stopped")
	} else {
		url = again
	}
	if err := Unshare(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	if got := lanGet(t, url).status; got != 200 || len(site.Links()) != 0 {
		t.Errorf("stopping on the site: the local network's says %d, the site has %v", got, site.Links())
	}
}

// Another program has the port: the pages are served at another, and the
// user is told that links sent with the old one are gone.
func TestLANPortTaken(t *testing.T) {
	sandbox(t)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken := l.Addr().(*net.TCPAddr).Port
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	lanPut(t, a.ID, LANShare{ID: newID(), Token: newLANToken(), At: time.Now(), Upto: 1, Port: taken}, taken)
	onLAN(t)
	kickLAN()
	var st LANState
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if st = lanState(t, a); st.Port != taken && len(st.URLs) == 1 {
			break
		}
	}
	if st.Was != taken || st.Port == taken || len(st.URLs) != 1 {
		t.Fatalf("with the port taken: %+v", st)
	}
	if got := lanGet(t, st.URLs[0]).status; got != 200 {
		t.Errorf("the new link says %d", got)
	}
	// a page shared since never had the other port
	b := lanPublish(t, "Two", "<!doctype html><p>two")
	lanShared(t, b)
	if st := lanState(t, b); st.Was != 0 {
		t.Errorf("a page shared at the new port: %+v", st)
	}
}

// Nothing is served by a magpie that isn't the gateway's, and it says so.
func TestLANDown(t *testing.T) {
	sandbox(t)
	hosts := lanHosts
	lanHosts = func() []netip.Prefix { return slices.Clone(lanLoop) }
	t.Cleanup(func() { lanHosts = hosts })
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	if err := ShareLAN(a.ID); err != nil {
		t.Fatal(err)
	}
	l, _ := LANShared(a.ID)
	l.At = l.At.Add(-time.Hour) // not a moment ago, when it would wait
	lanPut(t, a.ID, *l, 0)
	if st := lanState(t, a); !st.On || !st.Down || len(st.URLs) != 0 {
		t.Errorf("with no gateway running: %+v", st)
	}
}

// The port is one at each address, and no other program's.
func TestLANListen(t *testing.T) {
	l, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken := l.Addr().(*net.TCPAddr).Port
	ports := lanPorts
	lanPorts = func(had int) []int { return []int{had, 0} }
	defer func() { lanPorts = ports }()
	lns, port := lanListen(lanLoop, taken)
	for _, l := range lns {
		defer l.Close()
	}
	if port == 0 || port == taken {
		t.Errorf("the port %d that a program has at every address: pages at %d", taken, port)
	}
	if slices.Contains(lanPorts(0), 0) && len(lns) != 1 {
		t.Errorf("%d listeners", len(lns))
	}
}
