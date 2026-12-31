package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// slowLink is a way to a vendor whose upload goes at rate bytes a second and
// whose download is free: a connection to it is relayed to to.
type slowLink struct {
	ln   net.Listener
	rate int

	mu   sync.Mutex
	up   int64 // bytes it took up
	open []net.Conn
	shut bool
}

func newSlowLink(t *testing.T, to string, rate int) *slowLink {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &slowLink{ln: ln, rate: rate}
	var open sync.WaitGroup
	t.Cleanup(func() {
		ln.Close()
		// the gateway keeps its connection for the next request
		p.mu.Lock()
		p.shut = true
		for _, c := range p.open {
			c.Close()
		}
		p.mu.Unlock()
		open.Wait()
	})
	open.Add(1)
	go func() {
		defer open.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.(*net.TCPConn).SetReadBuffer(64 << 10)
			v, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				continue
			}
			p.mu.Lock()
			p.open = append(p.open, c, v)
			if p.shut {
				c.Close()
				v.Close()
			}
			p.mu.Unlock()
			open.Add(2)
			go func() { defer open.Done(); io.Copy(c, v); c.Close(); v.Close() }()
			go func() {
				defer open.Done()
				defer c.Close()
				defer v.Close()
				buf := make([]byte, 8<<10)
				free := time.Now()
				for {
					n, err := c.Read(buf)
					if n > 0 {
						p.mu.Lock()
						p.up += int64(n)
						p.mu.Unlock()
						if now := time.Now(); free.Before(now) {
							free = now
						}
						free = free.Add(time.Duration(float64(n) / float64(p.rate) * float64(time.Second)))
						time.Sleep(time.Until(free))
						if _, werr := v.Write(buf[:n]); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return p
}

// localProxy is a proxy program on this computer: CONNECT, and what comes
// goes on as its own buffers let it. Those are of a set size: Linux grows
// them until they hold all of a 6 MB body, which then tells no pace
// (#11518).
func localProxy(t *testing.T) *url.URL {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var open sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	shut := false
	keep := func(c net.Conn) {
		mu.Lock()
		defer mu.Unlock()
		conns = append(conns, c)
		if shut {
			c.Close()
		}
	}
	t.Cleanup(func() {
		ln.Close()
		// An HTTP/2 connection whose last stream isn't put away yet is no
		// idle one to the client's CloseIdleConnections: it stays open for
		// the client's 90 s.
		mu.Lock()
		shut = true
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
		open.Wait()
	})
	open.Add(1)
	go func() {
		defer open.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			keep(c)
			open.Add(1)
			go func() {
				defer open.Done()
				defer c.Close()
				c.(*net.TCPConn).SetReadBuffer(64 << 10)
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				v, err := net.Dial("tcp", req.Host)
				if err != nil {
					return
				}
				defer v.Close()
				keep(v)
				v.(*net.TCPConn).SetWriteBuffer(64 << 10)
				io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				open.Add(1)
				go func() { defer open.Done(); io.Copy(c, v); c.Close() }()
				io.Copy(v, br)
				v.Close()
			}()
		}
	}()
	return &url.URL{Scheme: "http", Host: ln.Addr().String()}
}

// uploadOnce sends a body of size bytes over rt to the vendor at addr and
// gives its timing, when it was written and when the vendor had it all
// (got), in ms from its connection.
func uploadOnce(t *testing.T, rt http.RoundTripper, addr string, size int, got *atomic.Int64) (n TryNet, wrote, up float64) {
	t.Helper()
	var nt netTrace
	var a, b, c atomic.Int64
	ctx := withBodyPace(httptrace.WithClientTrace(context.Background(), nt.hooks(&a, &b, &c)), &nt)
	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+addr+"/", bytes.NewReader(make([]byte, size)))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	res, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	nt.mu.Lock()
	last := nt.last
	nt.mu.Unlock()
	return *nt.timing(began, 0), last.wrote.Sub(last.gotConn).Seconds() * 1000, float64(got.Load()-last.gotConn.UnixNano()) / 1e6
}

// cheez_ai on X: requests felt slow while the log's first token and
// output speed looked right; it was the upload. A request counts as
// written once the connection's buffers have it, a local proxy's among
// them, and what they still held went up in what was told as the vendor's
// wait. A large body's own pace tells how fast it went up, and so how
// long, over HTTP/1.1 and HTTP/2, directly and through a proxy on this
// computer. A small one tells nothing.
func TestUploadPaceIsTheWaysUp(t *testing.T) {
	const think = 400 * time.Millisecond
	for _, h2 := range []bool{false, true} {
		for _, proxied := range []bool{false, true} {
			t.Run(fmt.Sprintf("h2=%v proxy=%v", h2, proxied), func(t *testing.T) {
				t.Parallel()
				var got atomic.Int64
				vendor := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					io.Copy(io.Discard, r.Body)
					got.Store(time.Now().UnixNano())
					time.Sleep(think)
				}))
				vendor.EnableHTTP2 = h2
				vendor.StartTLS()
				t.Cleanup(vendor.Close)
				pool := x509.NewCertPool()
				pool.AddCert(vendor.Certificate())
				way := newSlowLink(t, vendor.Listener.Addr().String(), 2<<20)
				tr := plainVendorTransport(time.Minute)
				tr.Proxy = nil
				if proxied {
					tr.Proxy = http.ProxyURL(localProxy(t))
				}
				tr.TLSClientConfig = &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}
				// The client's own send buffer has a set size too. NOT
				// covered by a green run: a real one on Linux can grow while
				// the body goes out, what it grew by counts as gone up, and
				// the pace reads too high (#11523: 3.1 MB/s told where 1.7
				// went, on ubuntu CI). The gateway sets no size.
				tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
					c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
					if err != nil {
						return nil, err
					}
					c.(*net.TCPConn).SetWriteBuffer(64 << 10)
					return c, nil
				}
				t.Cleanup(tr.CloseIdleConnections)
				rt := stallGuard{tr}
				addr := way.ln.Addr().String()

				if n, _, _ := uploadOnce(t, rt, addr, 100<<10, &got); n.Up != 0 {
					t.Errorf("a body the buffers took whole tells a pace: %+v", n)
				}
				n, wrote, up := uploadOnce(t, rt, addr, 6<<20, &got)
				t.Logf("up %.0f ms, written after %.0f: %+v", up, wrote, n)
				if real := (6 << 20) / up * 1000; n.Up < real*0.6 || n.Up > real*1.7 {
					t.Errorf("pace %.0f, the body went up at %.0f", n.Up, real)
				}
				// The sending told is the pace's, as far as the vendor's
				// wait has it, and nothing is lost between them. How near
				// that is to the truth is the pace's bar above, not one of
				// its own: what the pace misses and what the buffers held
				// when the body was written are both the buffers' fill, so
				// a share of one in the other has no room on either side.
				// It went red at 0.6 (#11518) and at 0.85 (#11523) on a
				// busy machine, where a stall early in the write takes the
				// pace from buffers not yet full.
				if whole := float64(n.body) / n.Up * 1000; n.Send < min(whole, n.Send+n.Wait)-1 || n.Send > up*1.4 {
					t.Errorf("sending %.0f ms, the pace's %.0f, it took %.0f, written after %.0f", n.Send, whole, up, wrote)
				}
				if whole := up + float64(think.Milliseconds()); n.Send+n.Wait < whole-5 {
					t.Errorf("sending %.0f and waiting %.0f lose some of %.0f", n.Send, n.Wait, whole)
				}
			})
		}
	}
}

// What a body tells, moment by moment: only what the buffers took between
// two waits counts, not what filled them first, nor a wait too short or
// few bytes.
func TestUploadPaceOfABody(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	type step struct{ kb, ms int } // a chunk, and how long the connection took it
	run := func(steps ...step) float64 {
		var b upPace
		ms := 0
		for i, s := range steps {
			b.handed(s.kb<<10, at(ms))
			ms += s.ms
			if i < len(steps)-1 {
				b.took(at(ms))
			}
		}
		return b.rate(at(ms))
	}
	for _, c := range []struct {
		name  string
		steps []step
		want  float64 // KB/s
	}{
		{"the buffers took it whole", []step{{800, 0}, {800, 0}}, 0},
		{"one wait, no pace yet", []step{{1000, 500}, {30, 0}}, 0},
		{"a megabyte into them, then the way's 500 a second", []step{{1000, 500}, {250, 500}, {250, 500}, {200, 0}}, 500},
		{"its last chunk waited too", []step{{1000, 500}, {500, 1000}}, 500},
		{"too few bytes between", []step{{1000, 500}, {100, 200}}, 0},
		{"too short a time between", []step{{1000, 500}, {4000, 20}}, 0},
	} {
		if got := run(c.steps...) / 1024; math.Abs(got-c.want) > 0.5 {
			t.Errorf("%s: %.1f KB/s, want %.0f", c.name, got, c.want)
		}
	}
}

// An upload's pace lately is kept beside its key's speed, by the agent's
// bytes, and weighs only what a request has more than those its first
// token is of.
func TestUploadLately(t *testing.T) {
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	c := func(size int) *candidate {
		return &candidate{p: provider.Provider{ID: "v"}, rest: "v", model: "m", size: size}
	}
	learn := func(size int, ttft int64, n *TryNet, at time.Time) {
		noteSpeed(ptrTo(*c(size)), ttft, 0, 0, at)
		noteUpload(ptrTo(*c(size)), Try{TTFT: ttft, Net: n}, at)
	}
	want := func(what string, size int, at time.Time, ms, up float64) {
		t.Helper()
		if gms, gup := uploadOf(c(size), at); math.Abs(gms-ms) > 1 || math.Abs(gup-up) > 1 {
			t.Errorf("%s: %.0f ms at %.0f, want %.0f at %.0f", what, gms, gup, ms, up)
		}
	}
	// a plugin's or a CLI's: no timing of ours, so nothing measured
	learn(4e6, 9000, nil, now)
	want("sent by a plugin", 8e6, now, 0, 0)
	forgetSpeeds()
	// a small one tells no pace
	learn(100e3, 1000, &TryNet{Send: 1}, now)
	want("only a small one measured", 4e6, now, 0, 0)
	forgetSpeeds()
	// 4 MB, compressed to 2 on the way, at 200 KB/s: 400 of the agent's.
	// Its first token has its 10s of upload in it, so one as big adds
	// nothing, a smaller one neither, and one of 5 MB the 1 MB more
	learn(4e6, 11000, &TryNet{Up: 200e3, body: 2e6}, now)
	want("as big as those measured", 4e6, now, 0, 0)
	want("a small one", 50e3, now, 0, 0)
	want("a few bytes more", 4e6+500, now, 0, 0)
	want("a megabyte more", 5e6, now, 2500, 400e3)
	want("an hour on", 5e6, now.Add(speedStale+time.Second), 0, 0)
	// small ones since: a big one is more than the average they leave
	later := now.Add(speedHalfLife)
	for range 20 {
		learn(50e3, 1000, &TryNet{Send: 1}, later)
	}
	if ms, up := uploadOf(c(4e6), later); ms < 9000 || ms > 10000 || up != 400e3 {
		t.Errorf("after small ones: %.0f ms at %.0f", ms, up)
	}
	// a body the buffers took whole was up before the first token came:
	// that is faster than the record, so the way up got faster
	learn(1e6, 500, &TryNet{Send: 1}, later)
	_, faster := uploadOf(c(4e6), later)
	if faster <= 400e3 {
		t.Errorf("a megabyte in half a second left it at %.0f", faster)
	}
	// and one that took longer than the record says tells the vendor's time
	learn(1e6, 60000, &TryNet{Send: 1}, later)
	if _, up := uploadOf(c(4e6), later); up != faster {
		t.Errorf("a slow first token moved the upload from %.0f to %.0f", faster, up)
	}
}

// cheez_ai on X: a provider whose upload is slow goes behind for a request
// with images in it, though its first token comes sooner, and a small
// request still goes to it, as before. The upload is measured from a
// request that went there; none is sent for it.
func TestSpeedFirstPutsASlowUploadBehindForALargeRequest(t *testing.T) {
	fresh(t)
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	var asked atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Add(1); streamed(w, r) })
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	const rate = 3 << 20
	way := newSlowLink(t, up.Listener.Addr().String(), rate)
	if err := provider.Save(provider.Provider{ID: "slowup", Name: "SLOWUP", Key: "sk-slow", Models: []string{"m"}, Chat: "http://" + way.ln.Addr().String() + "/v1"}); err != nil {
		t.Fatal(err)
	}
	serveOn(t, "other", "sk-other", []string{"m"}, h)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"slowup/m", "other/m"}, Routing: provider.Fastest}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := func(model string, size int) *Route {
		t.Helper()
		img := make([]byte, size*3/4)
		rand.NewChaCha8([32]byte{1}).Read(img)
		copy(img, "\x89PNG\r\n\x1a\n")
		code, body := postAs(t, s, "", `{"model":"`+model+`","stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"what is this"},{"type":"image_url","image_url":{"url":"data:image/png;base64,`+base64.StdEncoding.EncodeToString(img)+`"}}]}]}`)
		if code != 200 {
			t.Fatalf("code %d: %s", code, body)
		}
		return s.trace.routes[len(s.trace.routes)-1]
	}
	const small, large = 10 << 10, 6 << 20
	big := ask("slowup/m", large)
	ask("other/m", small)
	n := big.Tries[0].Net
	if n == nil || n.Up < rate*0.4 || n.Up > rate*1.7 {
		t.Fatalf("the upload's pace: %+v, over a way of %d", n, rate)
	}
	// the request's own time says so too: it was sent when it was up, not
	// when the buffers had it
	if n.late < 20 || float64(big.Sent) < n.Send-5 || big.Sent > big.TTFT {
		t.Errorf("sent after %d ms of %d to the first token: %+v", big.Sent, big.TTFT, n)
	}
	// as many small answers would leave them: slowup's the sooner
	speeds.edit(func(recs map[string]speedRec) bool {
		for id, r := range recs {
			r.TTFT, r.Size, r.TTFTW = 900, small, 5
			if strings.HasPrefix(id, "slowup") {
				r.TTFT = 500
			} else if r.Up != 0 {
				t.Errorf("other's upload wasn't measured, and has a pace: %+v", r)
			}
			recs[id] = r
		}
		return true
	})
	asked.Store(0)
	if r := ask("group/g", small); r.Order[0].Provider != "slowup" || r.Order[0].LateUp != 0 || r.Order[1].LateUp != 0 {
		t.Errorf("a small request's order changed: %+v", r.Order)
	}
	r := ask("group/g", large)
	if r.Order[0].Provider != "other" || r.Order[1].Provider != "slowup" {
		t.Errorf("a large request went to the slow upload first: %+v", r.Order)
	}
	if r.Order[0].LateUp != 0 || r.Order[1].LateUp < rate*0.4 {
		t.Errorf("the trace doesn't tell the upload it counted: %+v", r.Order)
	}
	if n := asked.Load(); n != 2 {
		t.Errorf("%d requests sent for 2", n)
	}
}
