//go:build darwin && cgo && !nogui

package skydive

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/interceptor/pkg/report"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

const (
	videoClock = 90000
	audioClock = 48000
	mtu        = 1160
)

// peer is a Link over WebRTC: the screen as H.264, the microphone as Opus
// and a data channel for the events.
type peer struct {
	pc    *webrtc.PeerConnection
	dc    *webrtc.DataChannel
	video *track
	audio *track
	on    LinkEvents
	once  sync.Once
	up    atomic.Bool // there is a way out
	start time.Time
}

// track is one kind of media going out, its clock the capture's.
type track struct {
	local *webrtc.TrackLocalStaticRTP
	rate  float64
	delay atomic.Int64 // how long after its capture a frame is sent

	mu   sync.Mutex
	seq  uint16
	pack rtp.Payloader
	last uint32
	sent bool
}

func (t *track) stamp(start, at time.Time) uint32 {
	return uint32(int64(at.Sub(start).Seconds() * t.rate))
}

// write sends one frame captured at at.
func (t *track) write(b []byte, start, at time.Time, marker bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ts := t.stamp(start, at)
	if t.sent && int32(ts-t.last) <= 0 {
		ts = t.last + 1 // time never goes back
	}
	t.last, t.sent = ts, true
	if d := time.Since(at); d > 0 && d < time.Second {
		was := time.Duration(t.delay.Load())
		t.delay.Store(int64(was + (d-was)/8))
	}
	parts := t.pack.Payload(mtu, b)
	for i, p := range parts {
		t.seq++
		_ = t.local.WriteRTP(&rtp.Packet{
			Header:  rtp.Header{Version: 2, SequenceNumber: t.seq, Timestamp: ts, Marker: marker && i == len(parts)-1},
			Payload: p,
		})
	}
}

// newPeer makes the link. Its far side is the gateway's relay, on this
// computer.
func newPeer(on LinkEvents) (*peer, error) {
	p := &peer{on: on, start: time.Now()}
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: videoClock,
			SDPFmtpLine:  "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}},
		PayloadType: 102,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: audioClock, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"},
		PayloadType:        111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}
	p.video = &track{rate: videoClock, pack: &codecs.H264Payloader{}}
	p.audio = &track{rate: audioClock, pack: &codecs.OpusPayloader{}}

	reg := &interceptor.Registry{}
	responder, err := nack.NewResponderInterceptor()
	if err != nil {
		return nil, err
	}
	reg.Add(responder)
	receiver, err := report.NewReceiverInterceptor()
	if err != nil {
		return nil, err
	}
	reg.Add(receiver)
	// a report ties the picture's clock to the wall's by when a packet
	// went out; it is told when the picture was taken instead, which is
	// what a command's time is held against
	sender, err := report.NewSenderInterceptor(report.SenderNow(func() time.Time {
		return time.Now().Add(-time.Duration(p.video.delay.Load()))
	}))
	if err != nil {
		return nil, err
	}
	reg.Add(sender)

	var s webrtc.SettingEngine
	// UDP is what the relay is reached by; TCP is offered beside it, as a
	// browser does
	s.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6, webrtc.NetworkTypeTCP4, webrtc.NetworkTypeTCP6})
	s.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	s.SetICETimeouts(8*time.Second, 25*time.Second, 2*time.Second)
	s.SetIncludeLoopbackCandidate(true) // where the relay is
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(reg), webrtc.WithSettingEngine(s))
	p.pc, err = api.NewPeerConnection(webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle})
	if err != nil {
		return nil, err
	}
	if err := p.open(); err != nil {
		p.pc.Close()
		return nil, err
	}
	return p, nil
}

func (p *peer) open() error {
	var err error
	add := func(t *track, mime string, rate uint32, channels uint16, id string) error {
		t.local, err = webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: mime, ClockRate: rate, Channels: channels}, id, "skydive")
		if err != nil {
			return err
		}
		sender, err := p.pc.AddTrack(t.local)
		if err != nil {
			return err
		}
		go p.reports(sender, t == p.video)
		return nil
	}
	if err := add(p.audio, webrtc.MimeTypeOpus, audioClock, 2, "audio"); err != nil {
		return err
	}
	if err := add(p.video, webrtc.MimeTypeH264, videoClock, 0, "screen"); err != nil {
		return err
	}
	ordered := true
	if p.dc, err = p.pc.CreateDataChannel(ChannelLabel, &webrtc.DataChannelInit{Ordered: &ordered}); err != nil {
		return err
	}
	p.dc.OnOpen(func() {
		if p.on.Open != nil {
			p.on.Open()
		}
	})
	p.dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if p.on.Message != nil {
			p.on.Message(m.Data)
		}
	})
	p.dc.OnClose(func() { p.down("the connection was closed") })
	p.pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateConnected && !p.up.Swap(true) && p.on.Keyframe != nil {
			p.on.Keyframe()
		}
		if s == webrtc.PeerConnectionStateFailed {
			p.down("the connection to OpenAI was lost (UDP 3478 or TCP 443 must be open)")
		}
	})
	return nil
}

func (p *peer) down(why string) {
	p.once.Do(func() {
		if p.on.Down != nil {
			p.on.Down(why)
		}
	})
}

// reports reads what the far side says of a track: a lost key frame is
// sent anew, and losses and delay set the picture's quality.
func (p *peer) reports(s *webrtc.RTPSender, video bool) {
	for {
		pkts, _, err := s.ReadRTCP()
		if err != nil {
			return
		}
		if !video {
			continue
		}
		for _, k := range pkts {
			switch k := k.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				if p.on.Keyframe != nil {
					p.on.Keyframe()
				}
			case *rtcp.ReceiverReport:
				for _, r := range k.Reports {
					if p.on.Quality != nil {
						p.on.Quality(float64(r.FractionLost)/256, roundTrip(r, time.Now().Add(-time.Duration(p.video.delay.Load()))))
					}
				}
			}
		}
	}
}

// roundTrip is the time a sender report took there and back, 0 when none
// has been answered yet.
func roundTrip(r rtcp.ReceptionReport, now time.Time) time.Duration {
	if r.LastSenderReport == 0 {
		return 0
	}
	ms := float64(now.UnixMicro())/1000 + ntpEpoch
	compact := uint32(uint64(ms / 1000 * 65536))
	d := int32(compact - r.LastSenderReport - r.Delay)
	if d < 0 {
		return 0
	}
	return time.Duration(float64(d) / 65536 * float64(time.Second))
}

// Offer is this side's description. The session goes through the gateway,
// so an address OpenAI could reach this computer at itself isn't in it, nor
// is the loopback one, which means nothing elsewhere.
func (p *peer) Offer(ctx context.Context) (string, error) {
	o, err := p.pc.CreateOffer(nil)
	if err != nil {
		return "", err
	}
	gathered := webrtc.GatheringCompletePromise(p.pc)
	if err := p.pc.SetLocalDescription(o); err != nil {
		return "", err
	}
	select {
	case <-gathered:
	case <-time.After(3 * time.Second): // what there is will do
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return withoutDirect(p.pc.LocalDescription().SDP), nil
}

// withoutDirect is sdp less its loopback and public addresses.
func withoutDirect(sdp string) string {
	var out strings.Builder
	for line := range strings.Lines(sdp) {
		if f := strings.Fields(line); strings.HasPrefix(line, "a=candidate:") && len(f) > 4 {
			if a, err := netip.ParseAddr(f[4]); err == nil && (a.IsLoopback() || a.IsGlobalUnicast() && !a.IsPrivate()) {
				continue
			}
		}
		out.WriteString(line)
	}
	return out.String()
}

func (p *peer) Answer(sdp string) error {
	return p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp})
}

func (p *peer) Send(b []byte) error {
	if len(b) > MaxEvent {
		return errors.New("an event over 64 KiB")
	}
	if p.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return nil
	}
	return p.dc.SendText(string(b))
}

// Video sends a picture. One made before there is a way out would go in
// part, and what follows can't be read without it: the first is a key frame
// asked for once the connection is up.
func (p *peer) Video(b []byte, at time.Time) bool {
	if !p.up.Load() {
		return false
	}
	p.video.write(b, p.start, at, true)
	return true
}
func (p *peer) Audio(b []byte, at time.Time) { p.audio.write(b, p.start, at, false) }

func (p *peer) Close() {
	p.once.Do(func() {}) // its own closing is no fault
	// what was sent last goes out before the door shuts
	time.Sleep(150 * time.Millisecond)
	_ = p.pc.GracefulClose()
}
