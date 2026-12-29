package bridge

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/sctp"
	"github.com/pion/webrtc/v4"
)

// An offer with a section that doesn't say what it is ("m=audio" and no
// more) is refused before anything is opened for it.
func TestOfferOfHalfASection(t *testing.T) {
	c := peer(t, nil)
	if _, err := c.CreateDataChannel("skydive_v1", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	d, err := c.CreateOffer(nil)
	offer := gathered(t, c, d, err)
	audio := regexp.MustCompile(`(?m)^m=audio [^\r\n]*`)
	if !audio.MatchString(offer) {
		t.Fatalf("no sound in\n%s", offer)
	}
	o := Options{At: []netip.Addr{here}, Own: []netip.Addr{here}, From: func(_, _ netip.Addr) bool { return true }}
	for name, open := range map[string]func(string, Options) (*Bridge, string, error){"Host": Host, "Open": Open} {
		// what it does with one, a panic too: net/http lives through that
		try := func(sdp string) (err error) {
			defer func() {
				if v := recover(); v != nil {
					err = fmt.Errorf("panicked: %v", v)
				}
			}()
			b, _, err := open(sdp, o)
			if err == nil {
				b.Close()
			}
			return err
		}
		if err := try(offer); err != nil {
			t.Fatalf("%s: the whole offer: %v", name, err)
		}
		was := settled()
		for _, m := range []string{"m=audio", "m=audio 9", "m=audio 9 UDP/TLS/RTP/SAVPF"} {
			for range 5 {
				if err := try(audio.ReplaceAllString(offer, m)); !errors.Is(err, ErrShape) {
					t.Errorf("%s: an offer with %q: %v", name, m, err)
				}
			}
		}
		if is := settled(); is > was+4 { // each left three behind
			t.Errorf("%s: %d goroutines before the refused offers, %d after", name, was, is)
		}
	}
}

// settled is how many goroutines there are once their number stays the same.
func settled() int {
	n, since := runtime.NumGoroutine(), time.Now()
	for end := time.Now().Add(10 * time.Second); time.Since(since) < 300*time.Millisecond && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if is := runtime.NumGoroutine(); is != n {
			n, since = is, time.Now()
		}
	}
	return n
}

// A client that takes nothing it is told, and goes on saying what is to be
// answered, doesn't have the answers pile up: it is heard again once it
// takes them, and then has them all.
func TestAnswersWaitForTheClient(t *testing.T) {
	const says, long = 160, 64 << 10 // 10 MB of answers
	var heard atomic.Int64
	o := Options{Message: func(m Message) (on, back []byte) {
		if !m.Up {
			return m.Data, nil
		}
		heard.Add(1)
		return nil, []byte(strings.Repeat("a", long))
	}}
	for name, begin := range map[string]func() (*webrtc.DataChannel, *Bridge){
		"Host": func() (*webrtc.DataChannel, *Bridge) {
			c := hostStart(t, o, nil, nil)
			take(t, c.open, "the channel to open")
			isOpen(t, c.up)
			return c.up, c.b
		},
		"Open": func() (*webrtc.DataChannel, *Bridge) {
			s := start(t, how{o: o})
			return s.up, s.between
		},
	} {
		t.Run(name, func(t *testing.T) {
			heard.Store(0)
			up, b := begin()
			taking, got := make(chan struct{}), make(chan int, says)
			up.OnMessage(func(m webrtc.DataChannelMessage) {
				<-taking
				got <- len(m.Data)
			})
			for range says {
				if err := up.SendText("x"); err != nil {
					t.Fatal(err)
				}
			}
			waiting := func() (most uint64) {
				b.channels.mu.Lock()
				defer b.channels.mu.Unlock()
				for _, ch := range b.channels.on {
					most = max(most, ch.client.BufferedAmount())
				}
				return most
			}
			// until it is heard no more for a while, or all was answered
			var most uint64
			for last, since := int64(-1), time.Now(); time.Since(since) < time.Second && last < says; time.Sleep(5 * time.Millisecond) {
				if n := heard.Load(); n != last {
					last, since = n, time.Now()
				}
				most = max(most, waiting())
			}
			if most = max(most, waiting()); most > behind+long {
				t.Errorf("%d bytes of answers waited for a client that takes none, after %d of its %d messages", most, heard.Load(), says)
			}
			close(taking)
			for i := range says {
				if n := take(t, got, fmt.Sprintf("answer %d", i)); n != long {
					t.Fatalf("answer %d has %d bytes", i, n)
				}
			}
		})
	}
}

// A channel is opened once: what asks for it again on the same one isn't
// answered again, by a Host or by what stands between.
func TestChannelOpensOnce(t *testing.T) {
	ends := func(t *testing.T) (theirs, ours *sctp.Association) {
		a, b := net.Pipe()
		got := make(chan *sctp.Association, 1)
		go func() {
			s, err := sctp.ClientContext(t.Context(), append(association("theirs"), sctp.WithNetConn(a))...)
			if err != nil {
				t.Error(err)
			}
			got <- s
		}()
		ours, err := sctp.ClientContext(t.Context(), append(association("ours"), sctp.WithNetConn(b))...)
		if err != nil {
			t.Fatal(err)
		}
		theirs = <-got
		t.Cleanup(func() { _ = theirs.Close(); _ = ours.Close() })
		return theirs, ours
	}
	for _, alone := range []bool{true, false} {
		t.Run(map[bool]string{true: "Host", false: "Open"}[alone], func(t *testing.T) {
			client, a := ends(t)
			b := &Bridge{ctx: t.Context(), cancel: func() {}, done: make(chan struct{}), alone: alone}
			b.o.Message = func(m Message) (on, back []byte) { return nil, []byte("heard " + string(m.Data)) }
			b.client.assoc = a
			if !alone {
				_, b.far.assoc = ends(t)
			}
			b.once.Do(func() {}) // nothing else of it to end
			go b.accept(&b.client)
			up, err := client.OpenStream(0, sctp.PayloadTypeWebRTCDCEP)
			if err != nil {
				t.Fatal(err)
			}
			for range 5 {
				if _, err := up.WriteSCTP([]byte("\x03\x00\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00x"), sctp.PayloadTypeWebRTCDCEP); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := up.WriteSCTP([]byte("one"), sctp.PayloadTypeWebRTCString); err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{string([]byte{dcepAck}), "heard one"} {
				p := make([]byte, 64)
				n, _, err := up.ReadSCTP(p)
				if err != nil {
					t.Fatal(err)
				}
				if got := string(p[:n]); got != want {
					t.Fatalf("answer %d is %q, want %q", i, got, want)
				}
			}
		})
	}
}
