//go:build darwin && cgo && !nogui

package skydive

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"

	"github.com/yetone/magpie/internal/skydive/relay"
)

// far is the model's end, on this computer, reached over UDP or TCP. It is
// told no address of the client's, as OpenAI has none it can reach.
func far(t *testing.T, offer string, tcp bool, video chan<- *rtp.Packet) (*webrtc.PeerConnection, string) {
	t.Helper()
	var s webrtc.SettingEngine
	s.SetIncludeLoopbackCandidate(true)
	if tcp {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		s.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4})
		s.SetICETCPMux(webrtc.NewICETCPMux(nil, ln, 64))
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(s)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			if tr.Kind() == webrtc.RTPCodecTypeVideo {
				video <- p
			}
		}
	})
	pc.OnDataChannel(func(d *webrtc.DataChannel) {
		if d.Label() == ChannelLabel {
			d.OnOpen(func() { _ = d.SendText(`{"type":"session.created"}`) })
			d.OnMessage(func(m webrtc.DataChannelMessage) { _ = d.SendText("back " + string(m.Data)) })
		}
	})
	var unreached strings.Builder
	for line := range strings.Lines(offer) {
		if !strings.HasPrefix(line, "a=candidate:") {
			unreached.WriteString(line)
		}
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: unreached.String()}); err != nil {
		t.Fatal(err)
	}
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(a); err != nil {
		t.Fatal(err)
	}
	<-done
	return pc, pc.LocalDescription().SDP
}

// relayed carries answer's session as the gateway does, and gives the
// answer for the client, the port it names, and what was carried.
func relayed(t *testing.T, answer string) (string, map[int]bool, func() relay.Stats) {
	t.Helper()
	ended := make(chan relay.Stats, 1)
	here := netip.MustParseAddr("127.0.0.1")
	sdp, r, err := relay.Open(answer, relay.Options{At: []netip.Addr{here}, From: func(_, src netip.Addr) bool { return src == here },
		Ended: func(s relay.Stats) { ended <- s }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	ports := map[int]bool{}
	for line := range strings.Lines(sdp) {
		if f := strings.Fields(line); strings.HasPrefix(line, "a=candidate:") {
			n, _ := strconv.Atoi(f[5])
			ports[n] = true
		}
	}
	return sdp, ports, func() relay.Stats { r.Close(); return <-ended }
}

// A session over the gateway's relay: what is said and shown gets there
// whole, over UDP and over TCP, and none of it goes another way.
func TestPeer(t *testing.T) {
	t.Run("udp", func(t *testing.T) { testPeer(t, false) })
	t.Run("tcp", func(t *testing.T) { testPeer(t, true) })
}

func testPeer(t *testing.T, tcp bool) {
	msgs, video := make(chan string, 16), make(chan *rtp.Packet, 256)
	p, err := newPeer(LinkEvents{Message: func(b []byte) { msgs <- string(b) }})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	offer, err := p.Offer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"H264/90000", "opus/48000/2", "profile-level-id=42e01f", "packetization-mode=1", "webrtc-datachannel", "a=candidate"} {
		if !strings.Contains(offer, want) {
			t.Errorf("the offer lacks %s", want)
		}
	}
	for _, no := range []string{"VP8", "AV1", ".local", " 127.0.0.1 ", " ::1 "} {
		if strings.Contains(offer, no) {
			t.Errorf("the offer has %s", no)
		}
	}
	_, answer := far(t, offer, tcp, video)
	answer, ports, carried := relayed(t, answer)
	if err := p.Answer(answer); err != nil {
		t.Fatal(err)
	}
	wait := func(want string) {
		t.Helper()
		select {
		case m := <-msgs:
			if m != want {
				t.Errorf("heard %q", m)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("never heard %q", want)
		}
	}
	wait(`{"type":"session.created"}`)
	if err := p.Send([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	wait("back hello")
	if err := p.Send(make([]byte, MaxEvent+1)); err == nil {
		t.Error("an event over the limit went out")
	}

	// two frames, the first larger than a packet, a second apart by their
	// capture whatever the time they were sent
	idr := append([]byte{0x65}, bytes.Repeat([]byte{0xab}, 5000)...)
	frame := append([]byte{0, 0, 0, 1, 0x67, 0x42, 0xe0, 0x1f, 0, 0, 0, 1, 0x68, 0xce, 0, 0, 0, 1}, idr...)
	at := time.Now()
	var got []byte
	var stamps []uint32
	var d codecs.H264Packet
	for len(stamps) < 2 {
		p.Video(frame, at.Add(time.Duration(len(stamps))*time.Second))
		for end := false; !end; {
			select {
			case r := <-video:
				b, err := d.Unmarshal(r.Payload)
				if err != nil {
					t.Fatal(err)
				}
				if len(stamps) == 0 {
					got = append(got, b...)
				}
				if end = r.Marker; end {
					stamps = append(stamps, r.Timestamp)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("no picture came")
			}
		}
	}
	if !bytes.HasSuffix(got, idr) || !bytes.Contains(got, []byte{0x67, 0x42, 0xe0, 0x1f}) {
		t.Errorf("the picture came as %d bytes", len(got))
	}
	if gap := stamps[1] - stamps[0]; gap < videoClock-90 || gap > videoClock+90 {
		t.Errorf("a second between frames is %d ticks", gap)
	}
	pair, err := p.pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Remote.Address != "127.0.0.1" || !ports[int(pair.Remote.Port)] {
		t.Errorf("connected to %v (%v), not to the relay at %v", pair, err, ports)
	}
	if s := carried(); s.Out < 10_000 || s.In == 0 || strings.HasPrefix(s.Via, "tcp ") != tcp {
		t.Errorf("the relay carried %+v", s)
	}
}

// An offer names no address OpenAI could go around the gateway by.
func TestOfferIsNotDirect(t *testing.T) {
	c := func(addr string) string { return "a=candidate:1 1 udp 9 " + addr + " 5000 typ host\r\n" }
	keep := "v=0\r\nc=IN IP4 0.0.0.0\r\n" + c("192.168.1.7") + c("fd00::7") + c("10.0.0.7") + "a=end-of-candidates\r\n"
	got := withoutDirect("v=0\r\nc=IN IP4 0.0.0.0\r\n" + c("127.0.0.1") + c("192.168.1.7") + c("::1") + c("2001:db8::7") + c("fd00::7") + c("203.0.113.7") + c("10.0.0.7") + "a=end-of-candidates\r\n")
	if got != keep {
		t.Errorf("offered %q", got)
	}
}
