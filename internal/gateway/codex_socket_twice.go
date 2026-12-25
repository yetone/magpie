package gateway

import (
	"log"
	"time"
)

// A turn that goes up on a new socket whole, gets no reply there and is
// then answered over HTTP was uploaded twice. Once is a passing fault.
// DreamOneX (Discord) had a relay whose socket took every turn and ended
// it without a word: with the WebSocket on Auto each turn of a long
// conversation went up on the socket, then again over HTTP, from v0.1.6650
// to v0.1.7680, since only a refused handshake left a host to HTTP. No
// socket is kept after such a turn, so the next goes up whole too.

// codexTwiceTurns is how many turns in a row are uploaded twice to a host
// before its socket is left alone for codexSocketShun.
const codexTwiceTurns = 3

// codexTwiceKept is how long a host's count waits for its next: faults
// hours apart aren't in a row. It outlasts codexSocketShun, so the turn
// that tries the socket again after it is the only one uploaded twice.
const codexTwiceKept = time.Hour

// socketTwice is a host's turns in a row that were uploaded twice.
type socketTwice struct {
	turns int
	// size is the smallest message among them.
	size int
	// last is when the last of them was known.
	last time.Time
	// smaller says the host answered a smaller message on its socket
	// since the first of them: it is big ones its socket won't do.
	smaller bool
}

// codexTwice is each host's socketTwice, under codexShunMu.
var codexTwice = map[string]socketTwice{}

// codexSentTwice notes that a turn of size bytes, begun at began, went up
// on host's new socket with no reply and was answered over HTTP. After
// codexTwiceTurns in a row the host is spoken HTTP for codexSocketShun, or
// only messages as big as those when its socket answers smaller ones. A
// turn begun before the last one counted was known isn't counted: a
// network that drops ten turns at once is one fault.
func codexSentTwice(host string, size int, began time.Time) {
	now := time.Now()
	codexShunMu.Lock()
	tw, was := codexTwice[host]
	switch {
	case was && now.Sub(tw.last) > codexTwiceKept:
		tw = socketTwice{size: size}
	case !was:
		tw.size = size
	case began.Before(tw.last):
		codexShunMu.Unlock()
		return
	}
	tw.turns++
	tw.size = min(tw.size, size)
	tw.last = now
	codexTwice[host] = tw
	big := tw.turns >= codexTwiceTurns && tw.smaller
	if big {
		codexTooBig[host] = tooBig{size: tw.size, until: now.Add(codexSocketShun)}
	}
	codexShunMu.Unlock()
	switch {
	case big:
		log.Printf("codex: %s ended the WebSocket without a reply on %d turns in a row of %d bytes or more, each uploaded again over HTTP; turns that big go over HTTP for %s", host, tw.turns, tw.size, codexSocketShun)
	case tw.turns >= codexTwiceTurns:
		shunCodexSocket(host, "it took turns and ended without a reply, and HTTP answered them", codexSocketShun)
	}
}

// codexSocketAnswered notes that host answered a message of size bytes on
// its socket: one as big as those uploaded twice ends their count.
func codexSocketAnswered(host string, size int) {
	codexShunMu.Lock()
	defer codexShunMu.Unlock()
	tw, ok := codexTwice[host]
	switch {
	case !ok:
	case size >= tw.size:
		delete(codexTwice, host)
	case !tw.smaller:
		tw.smaller = true
		codexTwice[host] = tw
	}
}
