package bridge

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"github.com/yetone/magpie/internal/skydive/relay"
)

var here = netip.MustParseAddr("127.0.0.1")

// peer is a WebRTC peer on this computer alone, as a client or as ChatGPT.
func peer(t testing.TB, set func(*webrtc.SettingEngine)) *webrtc.PeerConnection {
	t.Helper()
	var se webrtc.SettingEngine
	se.SetIncludeLoopbackCandidate(true)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	se.LoggerFactory = quiet
	if set != nil {
		set(&se)
	}
	var me webrtc.MediaEngine
	if err := me.RegisterDefaultCodecs(); err != nil {
		t.Fatal(err)
	}
	// no interceptors: what arrives is what was sent, and nothing else
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se), webrtc.WithMediaEngine(&me), webrtc.WithInterceptorRegistry(&interceptor.Registry{})).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

func gathered(t testing.TB, pc *webrtc.PeerConnection, d webrtc.SessionDescription, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(d); err != nil {
		t.Fatal(err)
	}
	<-done
	return pc.LocalDescription().SDP
}

func hear(t testing.TB, pc *webrtc.PeerConnection, kind webrtc.SDPType, sdp string) {
	t.Helper()
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: kind, SDP: sdp}); err != nil {
		t.Fatalf("%v of\n%s", err, sdp)
	}
}

// session is a client and a ChatGPT with something between them.
type session struct {
	client, far   *webrtc.PeerConnection
	screen, voice *webrtc.TrackLocalStaticRTP // the client's, and ChatGPT's
	up, down      *webrtc.DataChannel         // its events, as each has it
	seen          chan []byte                 // screen packets at ChatGPT
	heard         chan []byte                 // voice packets at the client
	atFar         chan webrtc.DataChannelMessage
	atClient      chan webrtc.DataChannelMessage
	between       *Bridge
	ended         chan Stats
}

type how struct {
	o        Options
	far      func(*webrtc.SettingEngine)
	toFar    func(string) string // what the offer becomes on its way
	toClient func(string) string // and the answer on its way to the Bridge
	through  func(t testing.TB, offer string, answer func(string) string) string
}

func (h how) options(s *session) Options {
	o := h.o
	if o.At == nil {
		o.At = []netip.Addr{here}
	}
	if o.Own == nil {
		o.Own = []netip.Addr{here}
	}
	if o.From == nil {
		o.From = func(at, src netip.Addr) bool { return at == here && src == here }
	}
	o.Ended = func(st Stats) { s.ended <- st }
	return o
}

func start(t testing.TB, h how) *session {
	t.Helper()
	s := &session{client: peer(t, nil), far: peer(t, h.far),
		seen: make(chan []byte, 4096), heard: make(chan []byte, 4096), ended: make(chan Stats, 2),
		atFar: make(chan webrtc.DataChannelMessage, 4096), atClient: make(chan webrtc.DataChannelMessage, 4096)}
	track := func(pc *webrtc.PeerConnection, mime, id string) *webrtc.TrackLocalStaticRTP {
		tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: mime}, id, id)
		if err == nil {
			_, err = pc.AddTrack(tr)
		}
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	into := func(to chan []byte) func(*webrtc.TrackRemote, *webrtc.RTPReceiver) {
		return func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			for {
				p, _, err := tr.ReadRTP()
				if err != nil {
					return
				}
				to <- p.Payload
			}
		}
	}
	s.screen = track(s.client, webrtc.MimeTypeH264, "screen")
	if _, err := s.client.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	s.client.OnTrack(into(s.heard))
	s.far.OnTrack(into(s.seen))
	var err error
	if s.up, err = s.client.CreateDataChannel("skydive_v1", nil); err != nil {
		t.Fatal(err)
	}
	s.up.OnMessage(func(m webrtc.DataChannelMessage) { s.atClient <- m })
	open := make(chan struct{}, 2)
	s.up.OnOpen(func() { open <- struct{}{} })
	s.far.OnDataChannel(func(d *webrtc.DataChannel) {
		if d.Label() != "skydive_v1" {
			return
		}
		s.down = d
		d.OnMessage(func(m webrtc.DataChannelMessage) { s.atFar <- m })
		d.OnOpen(func() { open <- struct{}{} })
	})

	d, err := s.client.CreateOffer(nil)
	offer := gathered(t, s.client, d, err)
	answered := func(offer string) string {
		hear(t, s.far, webrtc.SDPTypeOffer, offer)
		s.voice = track(s.far, webrtc.MimeTypeOpus, "voice")
		d, err := s.far.CreateAnswer(nil)
		return gathered(t, s.far, d, err)
	}
	var answer string
	if h.through != nil {
		answer = h.through(t, offer, answered)
	} else {
		var ours string
		if s.between, ours, err = Open(offer, h.options(s)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.between.Close)
		if h.toFar != nil {
			ours = h.toFar(ours)
		}
		answer = answered(ours)
		if h.toClient != nil {
			answer = h.toClient(answer)
		}
		if answer, err = s.between.Answer(answer); err != nil {
			t.Fatal(err)
		}
	}
	hear(t, s.client, webrtc.SDPTypeAnswer, answer)
	if h.toFar != nil || h.toClient != nil {
		return s // which are to fail
	}
	for range 2 {
		take(t, open, "the channel to open")
	}
	return s
}

func take[T any](t testing.TB, from chan T, what string) (v T) {
	t.Helper()
	select {
	case v = <-from:
	case <-time.After(20 * time.Second):
		t.Fatalf("waited for %s", what)
	}
	return v
}

func none[T any](t *testing.T, from chan T, what string) {
	t.Helper()
	select {
	case <-from:
		t.Fatalf("got %s", what)
	case <-time.After(300 * time.Millisecond):
	}
}

func picture(n uint16, body []byte) *rtp.Packet {
	return &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: n, Timestamp: uint32(n) * 3000, Marker: true}, Payload: body}
}

// media sends both ways until it is there: a track is bound a moment after
// the peers are connected.
func (s *session) media(t testing.TB) {
	t.Helper()
	for name, one := range map[string]struct {
		from *webrtc.TrackLocalStaticRTP
		at   chan []byte
	}{"screen": {s.screen, s.seen}, "voice": {s.voice, s.heard}} {
		body := []byte(name + " as it was drawn")
		got, until := false, time.Now().Add(20*time.Second)
		for n := uint16(1); !got && time.Now().Before(until); n++ {
			if err := one.from.WriteRTP(picture(n, body)); err != nil {
				t.Fatal(err)
			}
			select {
			case p := <-one.at:
				if got = true; !bytes.Equal(p, body) {
					t.Fatalf("%s: got %q", name, p)
				}
			case <-time.After(20 * time.Millisecond):
			}
		}
		if !got {
			t.Fatalf("no %s came through", name)
		}
	}
}

func (s *session) words(t testing.TB) {
	t.Helper()
	for i := range 20 {
		up, down := fmt.Sprintf(`{"n":%d}`, i), fmt.Sprintf(`{"m":%d}`, i)
		if err := errors.Join(s.up.SendText(up), s.down.SendText(down)); err != nil {
			t.Fatal(err)
		}
		if m := take(t, s.atFar, "a message at ChatGPT"); string(m.Data) != up || !m.IsString {
			t.Fatalf("ChatGPT got %q, text %v", m.Data, m.IsString)
		}
		if m := take(t, s.atClient, "a message at the client"); string(m.Data) != down || !m.IsString {
			t.Fatalf("the client got %q, text %v", m.Data, m.IsString)
		}
	}
}

func overTCP(t testing.TB) func(*webrtc.SettingEngine) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return func(se *webrtc.SettingEngine) {
		se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4})
		se.SetICETCPMux(webrtc.NewICETCPMux(nil, l, 512))
	}
}

func TestCarries(t *testing.T) {
	for name, h := range map[string]how{
		"udp, ChatGPT starts": {far: func(se *webrtc.SettingEngine) { _ = se.SetAnsweringDTLSRole(webrtc.DTLSRoleClient) }},
		"udp, ChatGPT waits":  {far: func(se *webrtc.SettingEngine) { _ = se.SetAnsweringDTLSRole(webrtc.DTLSRoleServer) }},
		"udp, ChatGPT lite":   {far: func(se *webrtc.SettingEngine) { se.SetLite(true) }},
		"tcp":                 {far: overTCP(t), o: Options{NoUDP: true}},
		"tcp, udp allowed":    {far: overTCP(t)},
	} {
		t.Run(name, func(t *testing.T) {
			s := start(t, h)
			s.media(t)
			s.words(t)
			s.between.Close()
			st := take(t, s.ended, "the end")
			proto := name[:3]
			if st.Why != "closed" || !strings.HasPrefix(st.Via, proto+" 127.0.0.1:") || !st.Client || st.Opened <= 0 || st.Opened > st.For ||
				st.Out < 1000 || st.In < 1000 || st.MediaOut == 0 || st.MediaIn == 0 || st.MediaOut >= st.Out || st.MediaIn >= st.In {
				t.Fatalf("got %+v", st)
			}
		})
	}
}

// what is in a session comes from the offer and the answer alone, so the
// descriptions pass as they are but for the way there.
func TestDescriptions(t *testing.T) {
	client, far := peer(t, nil), peer(t, nil)
	if _, err := client.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CreateDataChannel("skydive_v1", nil); err != nil {
		t.Fatal(err)
	}
	d, err := client.CreateOffer(nil)
	offer := gathered(t, client, d, err)
	b, ours, err := Open(offer, Options{At: []netip.Addr{here}, Own: []netip.Addr{here}, From: func(_, _ netip.Addr) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	hear(t, far, webrtc.SDPTypeOffer, ours)
	d, err = far.CreateAnswer(nil)
	answer := gathered(t, far, d, err)
	back, err := b.Answer(answer)
	if err != nil {
		t.Fatal(err)
	}
	way := regexp.MustCompile(`(?m)^(a=(ice-|sctp-init:|fingerprint:|candidate:|end-of-candidates|rtcp:)|c=|m=\w+ \d+).*\r\n`)
	port := regexp.MustCompile(`(?m)^m=\w+ \d+`)
	for name, two := range map[string][2]string{"offer": {offer, ours}, "answer": {answer, back}} {
		was, is := way.ReplaceAllString(two[0], ""), way.ReplaceAllString(two[1], "")
		if was != is {
			t.Errorf("%s: was\n%s\nis\n%s", name, was, is)
		}
		media := func(s string) (out []string) {
			for l := range strings.SplitSeq(s, "\r\n") {
				if strings.HasPrefix(l, "m=") {
					out = append(out, port.ReplaceAllString(l, ""))
				}
			}
			return out
		}
		if a, b := fmt.Sprint(media(two[0])), fmt.Sprint(media(two[1])); a != b {
			t.Errorf("%s: media was %s, is %s", name, a, b)
		}
		theirs, _ := describe(two[0])
		if strings.Contains(two[1], theirs.ufrag) || strings.Contains(two[1], theirs.pwd) || strings.Contains(two[1], theirs.print) {
			t.Errorf("%s: goes on with the other end's keys:\n%s", name, two[1])
		}
	}
}

func TestMessages(t *testing.T) {
	var mu sync.Mutex
	var got []Message
	h := how{o: Options{Message: func(m Message) (on, back []byte) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, m)
		switch string(m.Data) {
		case "secret":
			return []byte("a longer word in its place"), nil
		case "drop":
			return nil, nil
		case "held":
			return nil, []byte("why it was")
		}
		return m.Data, nil
	}}}
	s := start(t, h)
	for _, m := range []string{"secret", "drop", "held", "plain"} {
		if err := s.up.SendText(m); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"a longer word in its place", "plain"} {
		if m := take(t, s.atFar, "a message"); string(m.Data) != want || !m.IsString {
			t.Fatalf("got %q, want %q", m.Data, want)
		}
	}
	if m := take(t, s.atClient, "what it is told"); string(m.Data) != "why it was" || !m.IsString {
		t.Fatalf("its sender is told %q", m.Data)
	}
	// larger than what is read at first, and bytes
	long := bytes.Repeat([]byte{0, 1, 2, 3}, 50_000)
	for i := 0; i < len(long); i += 60_000 {
		if err := s.down.Send(long[i:min(i+60_000, len(long))]); err != nil {
			t.Fatal(err)
		}
	}
	var back []byte
	for len(back) < len(long) {
		m := take(t, s.atClient, "bytes")
		if m.IsString {
			t.Fatal("bytes came as text")
		}
		back = append(back, m.Data...)
	}
	if sha256.Sum256(back) != sha256.Sum256(long) {
		t.Fatal("other bytes came")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 8 || !got[0].Up || !got[0].Text || got[0].Channel != "skydive_v1" || got[4].Up || got[4].Text || got[4].Channel != "skydive_v1" {
		t.Fatalf("was given %d: %+v", len(got), got[:min(len(got), 3)])
	}
}

// What is streamed to a message's sender comes whole, as bytes and in
// order, and what else it is told doesn't wait for the end of it.
func TestStream(t *testing.T) {
	const parts = 200 // of 32 KiB, more than any connection holds
	h := how{o: Options{Message: func(m Message) (on, back []byte) {
		if string(m.Data) == "pages" {
			m.Stream(func(yield func([]byte) bool) {
				for i := range parts {
					p := bytes.Repeat([]byte{byte(i)}, 32<<10)
					if !yield(p) {
						return
					}
				}
			})
			return nil, []byte("first")
		}
		return m.Data, nil
	}}}
	s := start(t, h)
	if err := s.up.SendText("pages"); err != nil {
		t.Fatal(err)
	}
	if err := s.down.SendText("meanwhile"); err != nil {
		t.Fatal(err)
	}
	n, between := 0, false
	var texts []string
	for n < parts || len(texts) < 2 {
		m := take(t, s.atClient, "a part")
		if m.IsString {
			texts = append(texts, string(m.Data))
			between = between || string(m.Data) == "meanwhile" && n < parts
			continue
		}
		if len(m.Data) != 32<<10 || m.Data[0] != byte(n) || m.Data[len(m.Data)-1] != byte(n) {
			t.Fatalf("part %d is %d bytes of %d", n, len(m.Data), m.Data[0])
		}
		n++
	}
	slices.Sort(texts)
	if !slices.Equal(texts, []string{"first", "meanwhile"}) || !between {
		t.Errorf("told %q, before the last part: %v", texts, between)
	}
}

// What takes long to hear is not all held here meanwhile: the rest of it is
// made as it goes out.
func TestStreamWaits(t *testing.T) {
	const parts = 200
	var made atomic.Int64
	hold := make(chan struct{})
	h := how{o: Options{Message: func(m Message) (on, back []byte) {
		m.Stream(func(yield func([]byte) bool) {
			for range parts {
				made.Add(1)
				if !yield(make([]byte, 32<<10)) {
					return
				}
			}
		})
		return nil, nil
	}}}
	s := start(t, h)
	var got atomic.Int64
	s.up.OnMessage(func(webrtc.DataChannelMessage) { <-hold; got.Add(1) })
	if err := s.up.SendText("pages"); err != nil {
		t.Fatal(err)
	}
	// as much as is made while nobody listens
	for was := int64(-1); was != made.Load() || was == 0; time.Sleep(300 * time.Millisecond) {
		was = made.Load()
	}
	if n := made.Load(); n == parts {
		t.Error("all of it was made with nobody listening")
	}
	close(hold)
	for end := time.Now().Add(20 * time.Second); got.Load() < parts; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d of %d parts came", got.Load(), parts)
		}
	}
}

// a channel is opened by either end, at any time, and closed by either.
func TestChannels(t *testing.T) {
	s := start(t, how{})
	for name, two := range map[string][2]*webrtc.PeerConnection{"the client's": {s.client, s.far}, "ChatGPT's": {s.far, s.client}} {
		for round := range 3 {
			ordered, times := false, uint16(3)
			opened, got, closed := make(chan struct{}, 1), make(chan string, 1), make(chan struct{}, 1)
			at := make(chan *webrtc.DataChannel, 1)
			two[1].OnDataChannel(func(d *webrtc.DataChannel) {
				d.OnMessage(func(m webrtc.DataChannelMessage) { got <- string(m.Data) })
				d.OnClose(func() { closed <- struct{}{} })
				at <- d
			})
			d, err := two[0].CreateDataChannel("more", &webrtc.DataChannelInit{Ordered: &ordered, MaxRetransmits: &times})
			if err != nil {
				t.Fatal(err)
			}
			d.OnOpen(func() { opened <- struct{}{} })
			take(t, opened, name+" channel to open")
			other := take(t, at, name+" channel at the other end")
			if other.Label() != "more" || other.Ordered() || other.MaxRetransmits() == nil || *other.MaxRetransmits() != 3 {
				t.Fatalf("%s channel came as %q, ordered %v", name, other.Label(), other.Ordered())
			}
			if err := d.SendText(name); err != nil {
				t.Fatal(err)
			}
			if m := take(t, got, "its message"); m != name {
				t.Fatalf("got %q", m)
			}
			if err := d.Close(); err != nil {
				t.Fatal(err)
			}
			take(t, closed, fmt.Sprintf("%s channel to close, round %d", name, round))
		}
	}
	s.words(t)
}

// Neither end has more channels at once than a session keeps: one more ends
// it.
func TestChannelsAtOnce(t *testing.T) {
	for name, of := range map[string]func(*session) *webrtc.PeerConnection{
		"the client's": func(s *session) *webrtc.PeerConnection { return s.client },
		"ChatGPT's":    func(s *session) *webrtc.PeerConnection { return s.far },
	} {
		t.Run(name, func(t *testing.T) {
			s := start(t, how{})
			for _, pc := range []*webrtc.PeerConnection{s.client, s.far} {
				pc.OnDataChannel(func(*webrtc.DataChannel) {}) // or it closes them
			}
			opened := make(chan struct{}, most)
			opens := func() {
				t.Helper()
				d, err := of(s).CreateDataChannel("more", nil)
				if err != nil {
					t.Fatal(err)
				}
				d.OnOpen(func() { opened <- struct{}{} })
			}
			for range most - 1 {
				opens()
				take(t, opened, "a channel to open")
			}
			s.words(t)
			opens()
			if st := take(t, s.ended, "the end"); st.Why != errChannels {
				t.Fatalf("ended as %+v", st)
			}
		})
	}
}

// what the two ends tell each other of their packets passes too.
func TestReports(t *testing.T) {
	s := start(t, how{})
	s.media(t)
	at := make(chan rtcp.Packet, 64)
	sender := s.client.GetSenders()[0]
	go func() {
		for {
			ps, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			for _, p := range ps {
				at <- p
			}
		}
	}()
	ssrc := uint32(sender.GetParameters().Encodings[0].SSRC)
	if err := s.far.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc}}); err != nil {
		t.Fatal(err)
	}
	if p, ok := take(t, at, "a report").(*rtcp.PictureLossIndication); !ok || p.MediaSSRC != ssrc {
		t.Fatalf("got %+v", p)
	}
}

// says has the Bridge be told m, and no more than that.
func says(t *testing.T, d *webrtc.DataChannel, m string) {
	t.Helper()
	if err := d.SendText(m); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(20 * time.Second); d.BufferedAmount() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("it was never told")
		}
	}
}

func TestEnds(t *testing.T) {
	t.Run("the client leaves", func(t *testing.T) {
		s := start(t, how{})
		gone := make(chan struct{})
		s.down.OnClose(sync.OnceFunc(func() { close(gone) }))
		says(t, s.up, "last")
		s.client.Close()
		if m := take(t, s.atFar, "the last message"); string(m.Data) != "last" {
			t.Fatalf("got %q", m.Data)
		}
		take(t, gone, "ChatGPT to be told")
		if st := take(t, s.ended, "the end"); st.Why != "the client left" {
			t.Fatalf("got %+v", st)
		}
	})
	t.Run("ChatGPT leaves", func(t *testing.T) {
		s := start(t, how{})
		gone := make(chan struct{})
		s.up.OnClose(sync.OnceFunc(func() { close(gone) }))
		says(t, s.down, "last")
		s.far.Close()
		if m := take(t, s.atClient, "the last message"); string(m.Data) != "last" {
			t.Fatalf("got %q", m.Data)
		}
		take(t, gone, "the client to be told")
		if st := take(t, s.ended, "the end"); st.Why != "ChatGPT left" {
			t.Fatalf("got %+v", st)
		}
	})
	t.Run("it may not go on", func(t *testing.T) {
		var mu sync.Mutex
		live := true
		s := start(t, how{o: Options{Look: 20 * time.Millisecond, Live: func() ([]byte, bool) {
			mu.Lock()
			defer mu.Unlock()
			return []byte("time is up"), live
		}}})
		s.words(t)
		none(t, s.ended, "an end")
		mu.Lock()
		live = false
		mu.Unlock()
		if m := take(t, s.atClient, "why"); string(m.Data) != "time is up" {
			t.Fatalf("got %q", m.Data)
		}
		if st := take(t, s.ended, "the end"); st.Why != "it may no longer go on" {
			t.Fatalf("got %+v", st)
		}
	})
	t.Run("never answered", func(t *testing.T) {
		client := peer(t, nil)
		if _, err := client.CreateDataChannel("skydive_v1", nil); err != nil {
			t.Fatal(err)
		}
		d, err := client.CreateOffer(nil)
		ended := make(chan Stats, 1)
		b, _, err := Open(gathered(t, client, d, err), Options{Ended: func(st Stats) { ended <- st }})
		if err != nil {
			t.Fatal(err)
		}
		b.Close()
		b.Close()
		none(t, ended, "an end of what never began")
	})
}

var printed = regexp.MustCompile(`(a=fingerprint:sha-256 )(\S\S)`)

// another's certificate is one who has read the descriptions, and is on
// the way.
func otherPrint(sdp string) string {
	return printed.ReplaceAllStringFunc(sdp, func(l string) string {
		if strings.HasSuffix(l, " 00") {
			return l[:len(l)-2] + "01"
		}
		return l[:len(l)-2] + "00"
	})
}

func TestKnowsWhoIsThere(t *testing.T) {
	t.Run("ChatGPT", func(t *testing.T) {
		s := start(t, how{toClient: otherPrint})
		if st := take(t, s.ended, "the end"); st.Why != "ChatGPT showed another certificate than its description names" || st.Opened != 0 {
			t.Fatalf("got %+v", st)
		}
	})
	t.Run("the client", func(t *testing.T) {
		client, far := peer(t, nil), peer(t, nil)
		if _, err := client.CreateDataChannel("skydive_v1", nil); err != nil {
			t.Fatal(err)
		}
		d, err := client.CreateOffer(nil)
		ended := make(chan Stats, 1)
		b, ours, err := Open(otherPrint(gathered(t, client, d, err)), Options{At: []netip.Addr{here}, Own: []netip.Addr{here},
			From: func(_, _ netip.Addr) bool { return true }, Ended: func(st Stats) { ended <- st }})
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		hear(t, far, webrtc.SDPTypeOffer, ours)
		d, err = far.CreateAnswer(nil)
		answer, err := b.Answer(gathered(t, far, d, err))
		if err != nil {
			t.Fatal(err)
		}
		hear(t, client, webrtc.SDPTypeAnswer, answer)
		if st := take(t, ended, "the end"); st.Why != "the client showed another certificate than its description names" || st.Opened != 0 {
			t.Fatalf("got %+v", st)
		}
	})
	t.Run("another address", func(t *testing.T) {
		was := openWait
		openWait = 2 * time.Second
		defer func() { openWait = was }()
		s := start(t, how{o: Options{From: func(_, _ netip.Addr) bool { return false }}, toFar: func(s string) string { return s }})
		if st := take(t, s.ended, "the end"); st.Why != "the client never came" || st.Client {
			t.Fatalf("got %+v", st)
		}
	})
}

func TestNoWayToChatGPT(t *testing.T) {
	s := &session{ended: make(chan Stats, 1)}
	client, far := peer(t, nil), peer(t, nil)
	if _, err := client.CreateDataChannel("skydive_v1", nil); err != nil {
		t.Fatal(err)
	}
	d, err := client.CreateOffer(nil)
	b, ours, err := Open(gathered(t, client, d, err), how{}.options(s))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	hear(t, far, webrtc.SDPTypeOffer, ours)
	d, err = far.CreateAnswer(nil)
	answer := regexp.MustCompile(`a=candidate:.*\r\n`).ReplaceAllString(gathered(t, far, d, err), "")
	if _, err := b.Answer(answer); !errors.Is(err, relay.ErrNoAddress) {
		t.Fatalf("got %v", err)
	}
}
