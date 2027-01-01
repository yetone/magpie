package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"runtime"
	"testing"
	"testing/iotest"
	"weak"

	"github.com/yetone/magpie/internal/testenv"
)

func sentReq(t testing.TB, said []byte, body io.Reader, n int64) *http.Request {
	t.Helper()
	ctx := context.Background()
	if said != nil {
		ctx, _ = WithSentBody(ctx, said)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://plugin.invalid/v1/chat/completions", body)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = n
	return req
}

func bigBody() []byte {
	return bytes.Repeat([]byte(`{"role":"user","content":"read <file> & say ok"},`), 20_000) // ~1 MB
}

// A plugin's fetch takes the bytes the gateway made its request of, not a
// copy of them, once the body reads the same; any other body is read as it
// is, whatever the context says.
func TestRequestBodyTakesTheSentBytes(t *testing.T) {
	said := bigBody()
	got, err := requestBody(sentReq(t, said, bytes.NewReader(said), int64(len(said))))
	if err != nil || &got[0] != &said[0] {
		t.Fatalf("the body read the same but was copied (err %v)", err)
	}
	// read a byte at a time, as a slow body can be: still the same bytes
	got, err = requestBody(sentReq(t, said, iotest.OneByteReader(bytes.NewReader(said)), int64(len(said))))
	if err != nil || &got[0] != &said[0] {
		t.Fatalf("a body read in pieces was copied (err %v)", err)
	}

	// a body changed anywhere, at its start, middle or last byte, is
	// what is sent, never the bytes said
	for _, at := range []int{0, 70_000, len(said) / 2, len(said) - 1} {
		other := bytes.Clone(said)
		other[at] ^= 1
		got, err := requestBody(sentReq(t, said, bytes.NewReader(other), int64(len(other))))
		if err != nil || !bytes.Equal(got, other) {
			t.Fatalf("changed at %d: got %d bytes, err %v", at, len(got), err)
		}
	}
	// longer than said, with a length that lies
	longer := append(bytes.Clone(said), "]}"...)
	got, err = requestBody(sentReq(t, said, bytes.NewReader(longer), int64(len(said))))
	if err != nil || !bytes.Equal(got, longer) {
		t.Fatalf("a longer body: got %d bytes, err %v", len(got), err)
	}
	// shorter than said
	got, err = requestBody(sentReq(t, said, bytes.NewReader(said[:1000]), int64(len(said))))
	if err != nil || !bytes.Equal(got, said[:1000]) || &got[0] == &said[0] {
		t.Fatalf("a short body: got %d bytes, err %v", len(got), err)
	}
	// a length other than said's: read as it is
	got, err = requestBody(sentReq(t, said, bytes.NewReader([]byte("{}")), 2))
	if err != nil || string(got) != "{}" {
		t.Fatalf("another length: %q, %v", got, err)
	}
	// nothing said
	got, err = requestBody(sentReq(t, nil, bytes.NewReader(said), int64(len(said))))
	if err != nil || !bytes.Equal(got, said) || &got[0] == &said[0] {
		t.Fatalf("nothing said: got %d bytes, err %v", len(got), err)
	}
	// a read that fails is an error, not the bytes said
	broken := io.MultiReader(bytes.NewReader(said[:5000]), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := requestBody(sentReq(t, said, broken, int64(len(said)))); err == nil {
		t.Fatal("a failed read was taken as the body")
	}
}

// Once let go of, the bytes are held by nothing the request's context
// keeps, and a request saying them still has its body read.
func TestSentBodyLetGo(t *testing.T) {
	said := bigBody()
	first := weak.Make(&said[0])
	ctx, letGo := WithSentBody(t.Context(), said)
	if got := sentBodyOf(ctx); len(got) != len(said) || &got[0] != &said[0] {
		t.Fatalf("%d bytes said of %d", len(got), len(said))
	}
	letGo()
	if got := sentBodyOf(ctx); got != nil {
		t.Fatalf("%d bytes still said", len(got))
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://plugin.invalid/", bytes.NewReader(said))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := requestBody(req); err != nil || !bytes.Equal(got, said) {
		t.Fatalf("read after letting go: %d bytes, err %v", len(got), err)
	}
	req.Body, req.GetBody, said = nil, nil, nil
	for range 10 {
		runtime.GC()
	}
	if first.Value() != nil {
		t.Fatal("the context still holds the bytes")
	}
	runtime.KeepAlive(ctx)
}

// Taking the bytes said allocates next to nothing, where reading a 1 MB
// body allocated it all again.
func TestRequestBodyNoCopy(t *testing.T) {
	said := bigBody()
	r := bytes.NewReader(said)
	req := sentReq(t, said, r, int64(len(said)))
	allocs := testenv.AllocsPerRun(20, func() {
		r.Reset(said)
		req.Body = io.NopCloser(r)
		if _, err := requestBody(req); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 2 {
		t.Fatalf("%.0f allocations to take a %d KB body", allocs, len(said)>>10)
	}
}

func BenchmarkRequestBody(b *testing.B) {
	said := bigBody()
	for _, name := range []string{"read", "said"} {
		b.Run(name, func(b *testing.B) {
			s := said
			if name == "read" {
				s = nil
			}
			r := bytes.NewReader(said)
			req := sentReq(b, s, r, int64(len(said)))
			b.SetBytes(int64(len(said)))
			b.ReportAllocs()
			for b.Loop() {
				r.Reset(said)
				req.Body = io.NopCloser(r)
				requestBody(req)
			}
		})
	}
}
