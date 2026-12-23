//go:build darwin && cgo && !nogui

package skydive

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

// far is the model's end, on this computer.
func far(t *testing.T, offer string, video chan<- *rtp.Packet) (*webrtc.PeerConnection, string) {
	t.Helper()
	var s webrtc.SettingEngine
	s.SetIncludeLoopbackCandidate(true)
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
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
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

func TestPeer(t *testing.T) {
	msgs, video := make(chan string, 16), make(chan *rtp.Packet, 256)
	p, err := newPeer(LinkEvents{Message: func(b []byte) { msgs <- string(b) }}, true)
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
	for _, no := range []string{"VP8", "AV1", ".local"} {
		if strings.Contains(offer, no) {
			t.Errorf("the offer has %s", no)
		}
	}
	_, answer := far(t, offer, video)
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
}
