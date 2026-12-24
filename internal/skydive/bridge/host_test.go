package bridge

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// hostClient is a client whose offer Host answers.
type hostClient struct {
	pc    *webrtc.PeerConnection
	up    *webrtc.DataChannel
	b     *Bridge
	told  chan string // what it is told
	open  chan string // channels Host was told of
	said  chan Message
	ended chan Stats
}

func hostStart(t testing.TB, o Options, set func(*webrtc.SettingEngine), offered func(string) string) *hostClient {
	t.Helper()
	return hostStartAs(t, o, set, offered, nil)
}

// hostStartAs is hostStart, whose client reads the answer as answered has it.
func hostStartAs(t testing.TB, o Options, set func(*webrtc.SettingEngine), offered, answered func(string) string) *hostClient {
	t.Helper()
	c := &hostClient{pc: peer(t, set), told: make(chan string, 64), open: make(chan string, 4), said: make(chan Message, 64), ended: make(chan Stats, 2)}
	for _, mime := range []string{webrtc.MimeTypeOpus, webrtc.MimeTypeH264} {
		tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: mime}, mime, mime)
		if err == nil {
			_, err = c.pc.AddTrack(tr)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	if c.up, err = c.pc.CreateDataChannel("skydive_v1", nil); err != nil {
		t.Fatal(err)
	}
	c.up.OnMessage(func(m webrtc.DataChannelMessage) { c.told <- string(m.Data) })
	d, err := c.pc.CreateOffer(nil)
	offer := gathered(t, c.pc, d, err)
	if offered != nil {
		offer = offered(offer)
	}
	o.At, o.From = []netip.Addr{here}, func(at, src netip.Addr) bool { return at == here && src == here }
	o.Opened = func(name string) { c.open <- name }
	o.Ended = func(st Stats) { c.ended <- st }
	if o.Message == nil {
		o.Message = func(m Message) ([]byte, []byte) { c.said <- m; return nil, nil }
	}
	var answer string
	if c.b, answer, err = Host(offer, o); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.b.Close)
	if answered != nil {
		answer = answered(answer)
	}
	hear(t, c.pc, webrtc.SDPTypeAnswer, answer)
	return c
}

// isOpen waits for d to be open here: the other side has it open first.
func isOpen(t testing.TB, d *webrtc.DataChannel) {
	t.Helper()
	open := make(chan struct{}, 1)
	d.OnOpen(func() { open <- struct{}{} })
	take(t, open, "the channel to be open here too")
}

func TestHost(t *testing.T) {
	for _, setup := range []string{"actpass", "active", "passive"} {
		t.Run(setup, func(t *testing.T) {
			c := hostStart(t, Options{}, func(se *webrtc.SettingEngine) {
				// the part the client then has, as its offer will say
				switch setup {
				case "active":
					_ = se.SetAnsweringDTLSRole(webrtc.DTLSRoleClient)
				case "passive":
					_ = se.SetAnsweringDTLSRole(webrtc.DTLSRoleServer)
				}
			}, func(o string) string { return strings.ReplaceAll(o, "a=setup:actpass", "a=setup:"+setup) })
			if got := take(t, c.open, "the channel to open"); got != "skydive_v1" {
				t.Fatalf("opened %q", got)
			}
			if err := c.b.Say("another", []byte("{}")); err == nil {
				t.Error("a channel that isn't open was told something")
			}
			long := strings.Repeat("é", 100_000)
			for i := range 20 {
				if err := c.b.Say("skydive_v1", fmt.Appendf(nil, "%d", i)); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.b.Say("skydive_v1", []byte(long)); err != nil {
				t.Fatal(err)
			}
			for i := range 20 {
				if got := take(t, c.told, "what it was told"); got != fmt.Sprint(i) {
					t.Fatalf("told %q, want %d", got, i)
				}
			}
			if got := take(t, c.told, "the long one"); got != long {
				t.Fatalf("a long message came as %d bytes, want %d", len(got), len(long))
			}
			if err := c.up.SendText("hello"); err != nil {
				t.Fatal(err)
			}
			if err := c.up.Send([]byte(strings.Repeat("x", 60_000))); err != nil {
				t.Fatal(err)
			}
			if m := take(t, c.said, "what it said"); string(m.Data) != "hello" || !m.Text || !m.Up || m.Channel != "skydive_v1" {
				t.Fatalf("said %+v", m)
			}
			if m := take(t, c.said, "the second it said"); len(m.Data) != 60_000 || m.Text {
				t.Fatalf("said %d bytes, text %v", len(m.Data), m.Text)
			}
			if err := c.b.Say("skydive_v1", []byte("bye")); err != nil {
				t.Fatal(err)
			}
			c.b.End("it was done")
			if got := take(t, c.told, "the last word"); got != "bye" {
				t.Fatalf("told %q last", got)
			}
			st := take(t, c.ended, "the end")
			if st.Why != "it was done" || !st.Client || st.Opened == 0 {
				t.Fatalf("ended as %+v", st)
			}
		})
	}
}

// What Message gives back is told at once, on its channel.
func TestHostAnswersAMessage(t *testing.T) {
	c := hostStart(t, Options{Message: func(m Message) ([]byte, []byte) { return []byte("nowhere"), append([]byte("got "), m.Data...) }}, nil, nil)
	take(t, c.open, "the channel to open")
	isOpen(t, c.up)
	if err := c.up.SendText("one"); err != nil {
		t.Fatal(err)
	}
	if got := take(t, c.told, "the answer"); got != "got one" {
		t.Fatalf("told %q", got)
	}
}

func TestHostClientLeaves(t *testing.T) {
	c := hostStart(t, Options{}, nil, nil)
	take(t, c.open, "the channel to open")
	c.pc.Close()
	if st := take(t, c.ended, "the end"); !strings.HasPrefix(st.Why, "the client ") || !st.Client {
		t.Fatalf("ended as %+v", st)
	}
	if err := c.b.Say("skydive_v1", []byte("x")); err == nil {
		t.Error("a client that left was told something")
	}
}

// A session that may no longer go on ends, its client told why.
func TestHostMayNotGoOn(t *testing.T) {
	open := make(chan struct{})
	c := hostStart(t, Options{Look: 10 * time.Millisecond, Live: func() ([]byte, bool) {
		select {
		case <-open:
			return []byte("no more"), false
		default:
			return nil, true
		}
	}}, nil, nil)
	take(t, c.open, "the channel to open")
	close(open)
	if got := take(t, c.told, "why"); got != "no more" {
		t.Fatalf("told %q", got)
	}
	take(t, c.ended, "the end")
}

func TestHostRefusesWhatItCantOpen(t *testing.T) {
	if _, _, err := Host("v=0\r\n", Options{}); err == nil {
		t.Fatal("an offer of nothing was answered")
	}
}

// The answer takes no sound or picture, and says so of each.
func TestHostAnswerShape(t *testing.T) {
	c := hostStart(t, Options{}, nil, nil)
	sdp := c.pc.RemoteDescription().SDP
	parts, _ := sections(sdp)
	if len(parts) != 4 {
		t.Fatalf("%d sections in\n%s", len(parts)-1, sdp)
	}
	for _, s := range parts[1:] {
		if app := strings.HasPrefix(s.media, "m=application"); app == s.has("inactive") || s.refused() {
			t.Errorf("%s\nis answered as\n%s", s.media, strings.Join(s.lines, "\n"))
		}
	}
	if n := strings.Count(sdp, "a=candidate:"); n != 1 {
		t.Errorf("%d candidates in\n%s", n, sdp)
	}
}

// A client has no more channels at once than a session keeps: one that
// opens more is let go. One it closed is not counted.
func TestHostChannelsAtOnce(t *testing.T) {
	c := hostStart(t, Options{}, nil, nil)
	take(t, c.open, "the channel to open")
	opens := func(name string) *webrtc.DataChannel {
		t.Helper()
		d, err := c.pc.CreateDataChannel(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	var last *webrtc.DataChannel
	for i := range most - 1 {
		last = opens(fmt.Sprint(i))
		if got := take(t, c.open, "a channel to open"); got != fmt.Sprint(i) {
			t.Fatalf("opened %q, want %d", got, i)
		}
	}
	isOpen(t, last)
	if err := last.Close(); err != nil {
		t.Fatal(err)
	}
	on := func() int {
		c.b.channels.mu.Lock()
		defer c.b.channels.mu.Unlock()
		return len(c.b.channels.on)
	}
	for end := time.Now().Add(20 * time.Second); on() >= most; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a channel its client closed is still there")
		}
	}
	opens("again")
	if got := take(t, c.open, "one in its place"); got != "again" {
		t.Fatalf("opened %q", got)
	}
	opens("one more")
	if st := take(t, c.ended, "the end"); st.Why != errChannels {
		t.Fatalf("ended as %+v", st)
	}
	if n := on(); n > most {
		t.Errorf("it had %d channels", n)
	}
}

// A message longer than a client was told it may send isn't taken, and its
// channel is closed.
func TestHostLongMessage(t *testing.T) {
	c := hostStartAs(t, Options{}, nil, nil, func(a string) string {
		told := fmt.Sprintf("a=max-message-size:%d", takes)
		if !strings.Contains(a, told) {
			t.Errorf("the answer doesn't say %s", told)
		}
		return strings.ReplaceAll(a, told, "a=max-message-size:1000000")
	})
	take(t, c.open, "the channel to open")
	isOpen(t, c.up)
	closed := make(chan struct{})
	c.up.OnClose(func() { close(closed) })
	if err := c.up.SendText(strings.Repeat("x", takes)); err != nil {
		t.Fatal(err)
	}
	if m := take(t, c.said, "the longest it may send"); len(m.Data) != takes {
		t.Fatalf("said %d bytes", len(m.Data))
	}
	if err := c.up.SendText(strings.Repeat("y", takes+1)); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-c.said:
		t.Fatalf("took %d bytes", len(m.Data))
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Fatal("the channel is still open")
	}
}
