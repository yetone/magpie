package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/shelf"
)

// passBufs are the buffers passthrough reads a reply into, 32 KB each:
// one made for every request was a fifteenth of what a request
// allocated. A buffer goes back as passthrough returns. Nothing keeps a
// slice of it past one read, as the next read writes over it: what a
// filter or the client's writer holds on to, it copies.
var passBufs = shelf.Of[[]byte]{New: func() *[]byte { b := make([]byte, 32<<10); return &b }}

// poisonPassBufs has a buffer written over as it goes back, in a test
// binary: a slice of it kept past passthrough's end reads as garbage
// there, rather than as another request's reply in a user's.
var poisonPassBufs = testing.Testing()

func putPassBuf(b *[]byte) {
	if poisonPassBufs {
		for i := range *b {
			(*b)[i] = 0xA5
		}
	}
	passBufs.Put(b)
}
