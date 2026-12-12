package agent

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	syncatomic "sync/atomic"
	"testing"
)

// An answer the same as the one before is that one, read without a buffer
// of its own; one that differs anywhere, is longer or shorter, its length
// named or not, is what came.
func TestAlmaBodyAgainSameIsKept(t *testing.T) {
	prev := almaProvidersBody(7)
	resp := func(body []byte, named bool) *http.Response {
		n := int64(-1)
		if named {
			n = int64(len(body))
		}
		return &http.Response{ContentLength: n, Body: io.NopCloser(bytes.NewReader(body))}
	}
	for _, named := range []bool{true, false} {
		got := almaBodyAgain(resp(prev, named), prev)
		if &got[0] != &prev[0] || len(got) != len(prev) {
			t.Errorf("named %v: the same answer read into a new buffer", named)
		}
		changed := func(at int) []byte {
			b := bytes.Clone(prev)
			b[at] ^= 1
			return b
		}
		for name, body := range map[string][]byte{
			"first byte": changed(0),
			"middle":     changed(len(prev) / 2),
			"past chunk": changed(32<<10 + 5),
			"last byte":  changed(len(prev) - 1),
			"longer":     append(bytes.Clone(prev), " more"...),
			"shorter":    prev[:len(prev)-9],
			"empty":      nil,
			"new":        almaProvidersBody(8),
		} {
			want := bytes.Clone(body)
			got := almaBodyAgain(resp(body, named), prev)
			if !bytes.Equal(got, want) {
				t.Errorf("named %v, %s: read %d B, want %d", named, name, len(got), len(want))
			}
			if len(got) > 0 && &got[0] == &prev[0] && cap(got) > len(got) {
				t.Errorf("named %v, %s: the answer can grow into the one before", named, name)
			}
		}
		if !bytes.Equal(prev, almaProvidersBody(7)) {
			t.Fatal("the answer before was written to")
		}
	}
	// chunked through a real server, the same and then a new one
	for _, body := range [][]byte{prev, almaProvidersBody(9)} {
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			rw.Write(body[:1000])
			rw.(http.Flusher).Flush()
			rw.Write(body[1000:])
		}))
		r, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if got := almaBodyAgain(r, prev); !bytes.Equal(got, body) {
			t.Errorf("chunked: read %d B, want %d", len(got), len(body))
		}
		r.Body.Close()
		srv.Close()
	}
	// what the same answer costs, against reading it whole
	again := allocated(10, func() { almaBodyAgain(resp(prev, true), prev) })
	whole := allocated(10, func() { almaBody(resp(prev, true)) })
	t.Logf("a %d B answer the same as before: %d B read again, %d B read whole", len(prev), again, whole)
	if again > 1<<10 {
		t.Errorf("the same %d B answer took %d B to read", len(prev), again)
	}
}

// almaSend answers a GET past almaReadFor with the bytes it kept when
// Alma's answer is the same, and with the new answer when it isn't.
func TestAlmaSendKeepsTheSameAnswer(t *testing.T) {
	var answer syncatomic.Pointer[[]byte]
	first := almaProvidersBody(1)
	answer.Store(&first)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body := *answer.Load()
		rw.Header().Set("Content-Length", fmt.Sprint(len(body)))
		rw.Write(body)
	}))
	defer srv.Close()
	was := almaAPI
	almaAPI = srv.URL
	t.Cleanup(func() {
		almaAPI = was
		almaRead.Lock()
		almaRead.at, almaRead.body = nil, nil
		almaRead.Unlock()
	})
	a, err := almaSend("GET", "/api/providers", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := almaSend("GET", "/api/providers", nil, true)
	if err != nil || &a[0] != &b[0] {
		t.Fatalf("the same answer twice: %v, kept %v", err, err == nil && &a[0] == &b[0])
	}
	body := almaProvidersBody(2)
	answer.Store(&body)
	c, err := almaSend("GET", "/api/providers", nil, true)
	if err != nil || !bytes.Equal(c, body) || bytes.Equal(c, a) {
		t.Fatalf("a new answer: %v, read %d B", err, len(c))
	}
}
