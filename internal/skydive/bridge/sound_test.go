package bridge

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"
	"github.com/pion/webrtc/v4"
)

// The client's voice comes to Sound as it was sent, and nothing else does.
func TestHostTakesTheVoice(t *testing.T) {
	type bit struct {
		seq  uint16
		at   uint32
		opus string
	}
	got := make(chan bit, 64)
	c := hostStart(t, Options{Sound: func(seq uint16, at uint32, opus []byte) { got <- bit{seq, at, string(opus)} }}, nil, nil)
	take(t, c.open, "the channel to open")
	parts, _ := sections(c.pc.RemoteDescription().SDP)
	for _, s := range parts[1:] {
		kind := strings.Fields(s.media)[0]
		if (kind == "m=audio") != s.has("recvonly") || (kind == "m=video") != s.has("inactive") {
			t.Errorf("%s\nis answered as\n%s", s.media, strings.Join(s.lines, "\n"))
		}
	}
	var voice, picture *webrtc.TrackLocalStaticRTP
	for _, s := range c.pc.GetSenders() {
		if tr := s.Track().(*webrtc.TrackLocalStaticRTP); tr.Kind() == webrtc.RTPCodecTypeAudio {
			voice = tr
		} else {
			picture = tr
		}
	}
	write := func(tr *webrtc.TrackLocalStaticRTP, i int, b string) {
		if err := tr.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: uint16(65530 + i), Timestamp: uint32(960 * i)}, Payload: []byte(b)}); err != nil {
			t.Fatal(err)
		}
	}
	// the sender starts once the answer is taken: the first may be too soon
	first := bit{}
	for i := 0; first.opus == ""; i++ {
		write(voice, i, fmt.Sprint("said ", i))
		select {
		case first = <-got:
		case <-time.After(20 * time.Millisecond):
		}
		if i > 500 {
			t.Fatal("no sound came")
		}
	}
	for len(got) > 0 {
		<-got
	}
	for i := 1000; i < 1020; i++ {
		write(picture, i, "drawn")
		write(voice, i, fmt.Sprint("said ", i))
	}
	for i := 1000; i < 1020; i++ {
		b := take(t, got, "the voice")
		if b.opus != fmt.Sprint("said ", i) || b.at != uint32(960*i) || b.seq != uint16(65530+i) {
			t.Fatalf("came as %+v, want number %d", b, i)
		}
	}
	none(t, got, "more than the voice")
	c.b.End("done")
	if st := take(t, c.ended, "the end"); st.MediaOut < 20*8 {
		t.Errorf("%d bytes of sound were counted", st.MediaOut)
	}
}

func TestHeardAlone(t *testing.T) {
	const profile = srtp.ProtectionProfileAeadAes128Gcm
	theirs := keyed(t, profile, 1)
	sealed := func(p *rtp.Packet) []byte {
		raw, err := p.Marshal()
		if err == nil {
			raw, err = theirs.EncryptRTP(nil, raw, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	head := func(n uint16) rtp.Header { return rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: n, SSRC: 7} }
	with := head(2)
	if err := with.SetExtension(1, []byte{0x80}); err != nil {
		t.Fatal(err)
	}
	padded := head(3)
	padded.Padding, padded.PaddingSize = true, 4
	report, err := (&rtcp.PictureLossIndication{SenderSSRC: 1, MediaSSRC: 7}).Marshal()
	if err == nil {
		report, err = theirs.EncryptRTCP(nil, report, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var to end
	to.to.Store(&way{send: func([]byte) { t.Error("something crossed") }})
	c := crossing{to: &to, hold: 8, hear: func(p *rtp.Packet) { got = append(got, fmt.Sprint(p.SequenceNumber, " ", string(p.Payload))) }}
	buf := make([]byte, packet)
	pass := func(p []byte) { c.pass(buf[:copy(buf, p)]) }
	pass(sealed(&rtp.Packet{Header: head(1), Payload: []byte("early")}))
	c.ready(keyed(t, profile, 1), nil)
	pass(sealed(&rtp.Packet{Header: with, Payload: []byte("a level beside it")}))
	pass(sealed(&rtp.Packet{Header: padded, Payload: []byte("padded")}))
	pass(report)
	broken := sealed(&rtp.Packet{Header: head(4), Payload: []byte("broken")})
	broken[len(broken)-1] ^= 1
	pass(broken)
	pass([]byte{128, 111})
	if want := []string{"1 early", "2 a level beside it", "3 padded"}; !slices.Equal(got, want) {
		t.Errorf("heard %q, want %q", got, want)
	}
}

// Which sound of an offer is taken, and what the answer then says of it.
func TestHostedVoice(t *testing.T) {
	const top = "v=0\no=- 1 1 IN IP4 127.0.0.1\ns=-\nt=0 0\na=group:BUNDLE 0 1 2\n"
	const data = "m=application 9 UDP/DTLS/SCTP webrtc-datachannel\na=mid:2\na=sctp-port:5000\n"
	audio := func(mid int, types, more string) string {
		return fmt.Sprintf("m=audio 9 UDP/TLS/RTP/SAVPF %s\na=mid:%d\na=rtcp-mux\n%s", types, mid, more)
	}
	chrome := "a=rtpmap:111 opus/48000/2\na=rtcp-fb:111 transport-cc\na=fmtp:111 minptime=10;useinbandfec=1\n" +
		"a=rtpmap:63 red/48000/2\na=fmtp:63 111/111\na=rtpmap:0 PCMU/8000\n"
	for _, c := range []struct {
		name, offer string
		voice       []uint8
		section     string
	}{
		{"a browser's", audio(0, "111 63 0", "a=sendrecv\n"+chrome), []uint8{111},
			"m=audio 9 UDP/TLS/RTP/SAVPF 111\nc=IN IP4 0.0.0.0\na=mid:0\na=rtcp-mux\na=rtpmap:111 opus/48000/2\na=fmtp:111 minptime=10;useinbandfec=1\na=recvonly\na=setup:"},
		{"two of Opus", audio(0, "96 97", "a=rtpmap:96 OPUS/48000/2\na=rtpmap:97 opus/48000/2\n"), []uint8{96, 97},
			"m=audio 9 UDP/TLS/RTP/SAVPF 96 97\n"},
		{"the first of two", audio(0, "111", chrome) + audio(1, "111", chrome), []uint8{111},
			"a=recvonly\na=setup:passive\na=ice-ufrag:\na=ice-pwd:\na=fingerprint:sha-256 \nm=audio 9 UDP/TLS/RTP/SAVPF 111\nc=IN IP4 0.0.0.0\na=mid:1\na=rtcp-mux\na=rtpmap:111 opus/48000/2\na=rtcp-fb:111 transport-cc\n"},
		{"one that only listens", audio(0, "111", "a=recvonly\n"+chrome), nil, "a=inactive"},
		{"one on hold", audio(0, "111", "a=inactive\n"+chrome), nil, "a=inactive"},
		{"no Opus", audio(0, "0", "a=rtpmap:0 PCMU/8000\n"), nil, "a=inactive"},
		{"Opus it doesn't offer", audio(0, "0", chrome), nil, "a=inactive"},
		{"a type that is none", audio(0, "300", "a=rtpmap:300 opus/48000/2\n"), nil, "a=inactive"},
		{"refused", strings.Replace(audio(0, "111", chrome), "audio 9", "audio 0", 1), nil, "m=audio 0 UDP/TLS/RTP/SAVPF 111\nc=IN IP4 0.0.0.0\na=inactive"},
		{"the picture", "m=video 9 UDP/TLS/RTP/SAVPF 111\na=mid:0\na=rtpmap:111 opus/48000/2\n", nil, "a=inactive"},
	} {
		sdp, voice := hosted(top+c.offer+data, party{}, nil, false, true)
		if !slices.Equal(voice, c.voice) {
			t.Errorf("%s: takes %v, want %v", c.name, voice, c.voice)
		}
		if !strings.Contains(sdp, c.section) || strings.Contains(sdp, "recvonly") != (c.voice != nil) || strings.Count(sdp, "a=recvonly") > 1 {
			t.Errorf("%s is answered as\n%s\nwant\n%s", c.name, sdp, c.section)
		}
		if sdp, voice := hosted(top+c.offer+data, party{}, nil, false, false); voice != nil || strings.Contains(sdp, "recvonly") {
			t.Errorf("%s: taken by a session that takes no sound", c.name)
		}
	}
}
