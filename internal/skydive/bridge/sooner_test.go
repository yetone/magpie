package bridge

import (
	"encoding/binary"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/pion/sctp"
	"github.com/pion/webrtc/v4"
)

// When ChatGPT's answer says how its SCTP begins, as the Bridge's offer
// did, the two begin so and ask each other nothing. The client is told of
// neither.
func TestSCTPAgreedInTheOffer(t *testing.T) {
	tag := func(init []byte) uint64 { return uint64(binary.BigEndian.Uint32(init[4:])) } // RFC 9260 3.3.2
	for name, snaps := range map[string]bool{"it does": true, "it doesn't": false} {
		t.Run(name, func(t *testing.T) {
			s := start(t, how{far: func(e *webrtc.SettingEngine) { e.EnableSctpSnap(snaps) }})
			s.words(t)
			ours, err := describe(s.far.RemoteDescription().SDP)
			if err != nil || len(ours.init) == 0 || string(ours.init) != string(s.between.far.init) {
				t.Fatalf("offered %x (%v), kept %x", ours.init, err, s.between.far.init)
			}
			theirs, err := describe(s.far.LocalDescription().SDP)
			if err != nil || len(theirs.init) > 0 != snaps {
				t.Fatalf("the far end's answer says %x (%v)", theirs.init, err)
			}
			if told := s.client.RemoteDescription().SDP; strings.Contains(told, "sctp-init") {
				t.Errorf("the client is told how ChatGPT's begins:\n%s", told)
			}
			// a tag asked for is another one
			if used := reflect.ValueOf(s.between.far.assoc).Elem().FieldByName("peerVerificationTag").Uint(); snaps && used != tag(theirs.init) {
				t.Errorf("the far end's tag is %x, its answer said %x", used, theirs.init)
			}
		})
	}
}

// An offer says once how the Bridge's SCTP begins, and never how the
// client's does.
func TestSCTPOfTheClientStaysHere(t *testing.T) {
	const sdp = "v=0\r\ns=-\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\na=rtcp-mux\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=sctp-init:AAAA\r\na=sctp-port:5000\r\n" +
		"m=application 0 UDP/DTLS/SCTP webrtc-datachannel\r\n"
	got := retold(sdp, party{init: []byte("mine")}, nil, false)
	if strings.Contains(got, "AAAA") || strings.Count(got, "a=sctp-init:bWluZQ==\r\n") != 1 {
		t.Error(got)
	}
	if got := retold(sdp, party{}, nil, true); strings.Contains(got, "sctp-init") {
		t.Error(got)
	}
}

// The client needn't wait for ChatGPT to say that its channel is open: a
// round trip less. It is told so once, and what it says comes after.
func TestChannelOpenAtOnce(t *testing.T) {
	ends := func() (theirs, ours *sctp.Association) {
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
	read := func(s *sctp.Stream) string {
		t.Helper()
		p := make([]byte, 1024)
		n, kind, err := s.ReadSCTP(p)
		if err != nil {
			t.Fatal(err)
		}
		if kind == sctp.PayloadTypeWebRTCDCEP {
			return map[byte]string{dcepAck: "<ack>", dcepOpen: "<open>"}[p[0]]
		}
		return string(p[:n])
	}
	write := func(s *sctp.Stream, p string, kind sctp.PayloadProtocolIdentifier) {
		t.Helper()
		if _, err := s.WriteSCTP([]byte(p), kind); err != nil {
			t.Fatal(err)
		}
	}
	const words, dcep = sctp.PayloadTypeWebRTCString, sctp.PayloadTypeWebRTCDCEP
	client, a := ends()
	far, c := ends()
	b := &Bridge{ctx: t.Context(), cancel: func() {}, done: make(chan struct{})}
	b.client.assoc, b.far.assoc = a, c
	b.once.Do(func() {}) // nothing else of it to end
	go b.accept(&b.client)

	for i, kind := range []byte{0, 0x80} { // in order, and in any
		up, err := client.OpenStream(uint16(i), dcep)
		if err != nil {
			t.Fatal(err)
		}
		write(up, "\x03"+string([]byte{kind})+"\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00x", dcep)
		if kind == 0 {
			if got := read(up); got != "<ack>" { // nothing of the far end's yet
				t.Fatal("first told", got)
			}
			write(up, "hello", words)
		}
		down, err := far.AcceptStream()
		if err != nil {
			t.Fatal(err)
		}
		if got := read(down); got != "<open>" {
			t.Fatal("the far end first got", got)
		}
		if kind == 0 {
			if got := read(down); got != "hello" {
				t.Fatal("then got", got)
			}
			write(down, "\x02", dcep)
			write(down, "hi", words)
			if got := read(up); got != "hi" {
				t.Errorf("told %s, not only what was said", got)
			}
			continue
		}
		// one in any order waits: what it says could be there before it is
		write(down, "hi", words)
		write(down, "\x02", dcep)
		if got := read(up) + read(up); got != "hi<ack>" {
			t.Errorf("told %s of one in any order", got)
		}
	}
}
