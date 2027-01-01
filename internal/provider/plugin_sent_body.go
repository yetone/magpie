package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/yetone/magpie/internal/shelf"
)

type sentBodyKey struct{}

// WithSentBody is ctx carrying body, the bytes the gateway made a request
// to a plugin's provider of. A plugin's fetch hands the plugin host the
// body as bytes, and read it whole into a copy of its own: a second copy
// of every request a plugin served, 1.5 of a live magpie's 111 GB in 10
// hours. With body said here, the request's body is still read, but only
// to check it is body, through a small buffer.
//
// A plugin's reply keeps the request's context as long as it streams, and
// the body in it stayed that long: a second copy of a long conversation
// beside the one the gateway keeps for another try. What is returned with
// ctx lets go of it, called once the request was answered.
func WithSentBody(ctx context.Context, body []byte) (context.Context, func()) {
	h := &heldBody{}
	h.b.Store(&body)
	return context.WithValue(ctx, sentBodyKey{}, h), func() { h.b.Store(nil) }
}

// sentBodyOf is the bytes ctx says its request was made of, nil when it
// says none or they were let go.
func sentBodyOf(ctx context.Context) []byte {
	if h, _ := ctx.Value(sentBodyKey{}).(*heldBody); h != nil {
		if b := h.b.Load(); b != nil {
			return *b
		}
	}
	return nil
}

var bodyChunks = shelf.Of[[]byte]{New: func() *[]byte { b := make([]byte, 32<<10); return &b }}

// requestBody is req's body read whole, and closed. When req's context
// says the bytes it was made of (WithSentBody) and the body reads the
// same, those bytes are the answer, not a copy of them; a body that
// reads otherwise is read as it is. The caller writes nothing into it.
func requestBody(req *http.Request) ([]byte, error) {
	defer req.Body.Close()
	said := sentBodyOf(req.Context())
	if len(said) == 0 || req.ContentLength != int64(len(said)) {
		// read into the length said: io.ReadAll grows from 512 bytes, so
		// a 1 MB request was some 3 MB read (#3472)
		buf := bytes.NewBuffer(make([]byte, 0, max(req.ContentLength, 0)+bytes.MinRead))
		_, err := buf.ReadFrom(req.Body)
		return buf.Bytes(), err
	}
	bp := bodyChunks.Get()
	defer bodyChunks.Put(bp)
	chunk := *bp
	off := 0
	for {
		n, err := req.Body.Read(chunk)
		if n > 0 {
			if off+n > len(said) || !bytes.Equal(chunk[:n], said[off:off+n]) {
				// not the bytes said: what was read so far and the rest
				buf := bytes.NewBuffer(make([]byte, 0, max(req.ContentLength, int64(off+n))+bytes.MinRead))
				buf.Write(said[:off])
				buf.Write(chunk[:n])
				if err == nil {
					_, err = buf.ReadFrom(req.Body)
				} else if err == io.EOF {
					err = nil
				}
				return buf.Bytes(), err
			}
			off += n
		}
		if err == io.EOF {
			if off == len(said) {
				return said, nil
			}
			return bytes.Clone(said[:off]), nil // ended short of them
		}
		if err != nil {
			return nil, err
		}
	}
}
