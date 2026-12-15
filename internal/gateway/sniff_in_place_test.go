package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// TestSniffWritesReadInPlace: a long stream written in a relay's 32 KB
// pieces is sniffed holding only the line a piece cuts, never a copy of
// the piece; each piece was copied after what was held, into a buffer
// grown to its size (~50 KB a reply).
func TestSniffWritesReadInPlace(t *testing.T) {
	stream := plainAnthropicStream(3000)
	const piece = 32 << 10
	if len(stream) < 8*piece {
		t.Fatalf("a %d-byte stream: too short", len(stream))
	}
	sniff := func() *usageSniffer {
		s := newSniffer(provider.Anthropic, "text/event-stream")
		for at := 0; at < len(stream); at += piece {
			s.write(stream[at:min(at+piece, len(stream))])
			if cap(s.buf) > 4<<10 {
				t.Fatalf("held %d bytes at %d, more than the line a piece cuts", cap(s.buf), at)
			}
		}
		return s
	}
	s := sniff()
	if u, end := s.usage(), s.whole(); u.Output == 0 || !end {
		t.Fatalf("usage %+v ended %v", u, end)
	}
	n := allocBytes(func() { sniff() })
	t.Logf("%d bytes a %d-byte reply", n, len(stream))
	if bound := uint64(24 << 10); n > bound && !raceOn {
		t.Errorf("%d bytes allocated sniffing a %d-byte reply, want at most %d", n, len(stream), bound)
	}
}
