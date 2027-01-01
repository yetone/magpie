package bridge

import (
	"fmt"
	"slices"
	"testing"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"

	"github.com/yetone/magpie/internal/testenv"
)

// packets are n of the screen's, sealed, and what opens and seals them on
// their way.
func packets(t testing.TB, profile srtp.ProtectionProfile, n int) ([][]byte, *crossing) {
	t.Helper()
	theirs := keyed(t, profile, 1)
	var out [][]byte
	for i := range n {
		raw, err := (&rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 102, SequenceNumber: uint16(i), SSRC: 7}, Payload: make([]byte, 1180)}).Marshal()
		if err == nil {
			raw, err = theirs.EncryptRTP(nil, raw, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, raw)
	}
	var to end
	to.to.Store(&way{send: func([]byte) {}})
	c := &crossing{to: &to}
	c.ready(keyed(t, profile, 1), keyed(t, profile, 2))
	return out, c
}

// BenchmarkCross is one packet of the screen opened and sealed again.
func BenchmarkCross(b *testing.B) {
	for _, profile := range []srtp.ProtectionProfile{srtp.ProtectionProfileAeadAes128Gcm, srtp.ProtectionProfileAes128CmHmacSha1_80} {
		b.Run(fmt.Sprint(profile), func(b *testing.B) {
			ps, c := packets(b, profile, 256)
			buf := make([]byte, packet)
			b.ReportAllocs()
			b.SetBytes(int64(len(ps[0])))
			for i := 0; b.Loop(); i++ {
				c.pass(buf[:copy(buf, ps[i%len(ps)])])
			}
			if c.bytes < int64(b.N)*1180 {
				b.Fatalf("%d bytes crossed of %d packets", c.bytes, b.N)
			}
		})
	}
}

// a packet leaves nothing behind: there are a thousand a second.
func TestCrossAllocates(t *testing.T) {
	ps, c := packets(t, srtp.ProtectionProfileAeadAes128Gcm, 256)
	buf := make([]byte, packet)
	i := 0
	if n := testenv.AllocsPerRun(1000, func() { c.pass(buf[:copy(buf, ps[i%len(ps)])]); i++ }); n != 0 {
		t.Fatalf("%v allocations a packet", n)
	}
	if c.bytes < 1000*1180 {
		t.Fatalf("only %d bytes crossed", c.bytes)
	}
}

func keyed(t testing.TB, p srtp.ProtectionProfile, n byte) *srtp.Context {
	t.Helper()
	key, err := p.KeyLen()
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := p.SaltLen()
	k := make([]byte, key+salt)
	for i := range k {
		k[i] = n
	}
	c, err := srtp.CreateContext(k[:key], k[key:], p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestCross: a packet is what it was at the other end, whatever it is
// sealed with there, and none is made of one that isn't the session's.
func TestCross(t *testing.T) {
	all := []srtp.ProtectionProfile{srtp.ProtectionProfileAeadAes128Gcm, srtp.ProtectionProfileAeadAes256Gcm, srtp.ProtectionProfileAes128CmHmacSha1_80}
	pli, err := (&rtcp.PictureLossIndication{SenderSSRC: 1, MediaSSRC: 7}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	voice, err := (&rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: 9, SSRC: 7, Marker: true}, Payload: []byte("said")}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range all {
		for _, into := range all {
			var got [][]byte
			var to end
			to.to.Store(&way{send: func(p []byte) { got = append(got, slices.Clone(p)) }})
			theirs, there := keyed(t, from, 1), keyed(t, into, 2)
			c := crossing{to: &to, hold: 2}
			report, err := theirs.EncryptRTCP(nil, pli, nil)
			if err != nil {
				t.Fatal(err)
			}
			said, err := theirs.EncryptRTP(nil, voice, nil)
			if err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, packet)
			pass := func(p []byte) { c.pass(buf[:copy(buf, p)]) }
			// before the keys are there: two are kept, the third is one too many
			pass(report)
			pass(said)
			pass(said)
			if len(got) != 0 {
				t.Fatal("went on unopened")
			}
			c.ready(keyed(t, from, 1), keyed(t, into, 2))
			broken := slices.Clone(said)
			broken[len(broken)-1] ^= 1
			pass(broken)
			pass(voice)
			if len(got) != 2 {
				t.Fatalf("%v to %v: %d went on, want 2", from, into, len(got))
			}
			if p, err := there.DecryptRTCP(nil, got[0], nil); err != nil || !slices.Equal(p, pli) {
				t.Fatalf("%v to %v: the report came as %x, %v", from, into, p, err)
			}
			if p, err := there.DecryptRTP(nil, got[1], nil); err != nil || !slices.Equal(p, voice) {
				t.Fatalf("%v to %v: the voice came as %x, %v", from, into, p, err)
			}
		}
	}
}
