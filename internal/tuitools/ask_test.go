package tuitools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/mcprelay"
)

// netAsk is browsermcp's askWith: what magpie itself sends a relay's
// messages with.
func netAsk(timeout time.Duration) mcprelay.Ask {
	c := &http.Client{Timeout: timeout}
	return func(ctx context.Context, url string, header map[string]string, body []byte) (*mcprelay.Reply, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, v := range header {
			r.Header.Set(k, v)
		}
		resp, err := c.Do(r)
		if err != nil {
			return nil, err
		}
		return &mcprelay.Reply{Status: resp.StatusCode, Length: resp.ContentLength, Type: resp.Header.Get("Content-Type"),
			Session: resp.Header.Get(mcprelay.SessionHeader), Body: resp.Body}, nil
	}
}

var asks = []struct {
	name string
	with func(time.Duration) mcprelay.Ask
}{{"net/http", netAsk}, {"the small program", Ask}}

// said is all of an answer a relay looks at.
func said(reply *mcprelay.Reply, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	defer reply.Body.Close()
	b, err := io.ReadAll(reply.Body)
	return fmt.Sprintf("%d length %d type %q session %q body %d %.60q error %v",
		reply.Status, max(reply.Length, 0), reply.Type, reply.Session, len(b), b, err)
}

func TestAskReadsWhatNetHTTPReads(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 200<<10/16)
	type sending struct {
		*http.Request
		body string
	}
	asked := make(chan sending, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked <- sending{r, string(b)}
		w.Header().Set(mcprelay.SessionHeader, "s-1")
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		case "/big":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, big)
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			for i := range 3 {
				fmt.Fprintf(w, "data: %d\n\n", i)
				w.(http.Flusher).Flush()
			}
		case "/early":
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusTeapot)
			io.WriteString(w, "short and stout")
		case "/accepted":
			w.WriteHeader(http.StatusAccepted)
		case "/none":
			w.WriteHeader(http.StatusNoContent)
		case "/refused":
			http.Error(w, "that key isn't this gateway's", http.StatusUnauthorized)
		case "/short":
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "ten bytes.")
		}
	}))
	defer srv.Close()
	for _, path := range []string{"/json", "/big", "/events", "/early", "/accepted", "/none", "/refused", "/short"} {
		var was, wasSent string
		for i, a := range asks {
			fields := map[string]string{"Content-Type": "application/json", "Authorization": "Bearer k", "X-Name": " a b\t"}
			now := said(a.with(10*time.Second)(t.Context(), srv.URL+path+"?q=1", fields, []byte(big)))
			var got sending
			select {
			case got = <-asked:
			case <-time.After(10 * time.Second):
				t.Fatalf("%s: %s asked nothing: %s", path, a.name, now)
			}
			got.Header.Del("Accept-Encoding") // net/http asks for gzip, which the gateway doesn't send
			got.Header.Del("Connection")
			sent := fmt.Sprint(got.Method, got.URL, got.Host, got.Proto, got.ContentLength, got.Header, len(got.body), got.body == big)
			if i == 0 {
				was, wasSent = now, sent
				continue
			}
			if now != was {
				t.Errorf("%s: %s reads %s\nwant %s", path, a.name, now, was)
			}
			if sent != wasSent {
				t.Errorf("%s: %s sends %s\nwant %s", path, a.name, sent, wasSent)
			}
		}
	}
}

func TestAskFailsInNetHTTPsWords(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := "http://" + ln.Addr().String() + "/x"
	ln.Close()
	stop := make(chan struct{})
	held := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	defer held.Close()
	defer close(stop)
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _, _ := http.NewResponseController(w).Hijack()
		c.Close()
	}))
	defer cut.Close()
	for _, c := range []struct {
		name, url string
		timeout   time.Duration
		cancel    bool
		fields    map[string]string
	}{
		{name: "nobody there", url: gone, timeout: 10 * time.Second},
		{name: "no answer in time", url: held.URL, timeout: 300 * time.Millisecond},
		{name: "given up on", url: held.URL, timeout: 10 * time.Second, cancel: true},
		{name: "hung up", url: cut.URL, timeout: 10 * time.Second},
		{name: "a field over two lines", url: cut.URL, timeout: 10 * time.Second, fields: map[string]string{"X-Name": "a\r\nb"}},
	} {
		var was string
		for i, a := range asks {
			ctx, cancel := context.WithCancel(t.Context())
			if c.cancel {
				time.AfterFunc(200*time.Millisecond, cancel)
			}
			reply, err := a.with(c.timeout)(ctx, c.url, c.fields, []byte("{}"))
			cancel()
			if err == nil {
				t.Errorf("%s: %s gives no error: %s", c.name, a.name, said(reply, nil))
				continue
			}
			if i == 0 {
				was = err.Error()
			} else if err.Error() != was {
				t.Errorf("%s: %s says %q, want %q", c.name, a.name, err, was)
			}
		}
	}
}

func TestAskSpeaksPlainHTTPOnly(t *testing.T) {
	var asked atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer s.Close()
	for _, u := range []string{"https" + strings.TrimPrefix(s.URL, "http"), strings.TrimPrefix(s.URL, "http:"), "http:///x"} {
		if reply, err := Ask(10*time.Second)(t.Context(), u, nil, []byte("{}")); err == nil || asked.Load() != 0 {
			t.Errorf("%s: asked %d times: %s", u, asked.Load(), said(reply, err))
		}
	}
}

// The gateway may turn a large message away before it has read it: the
// answer is what the agent has to see, not the write that failed.
func TestAskHearsAnEarlyRefusal(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.ReadFull(c, make([]byte, 1000))
		io.WriteString(c, "HTTP/1.1 413 Request Entity Too Large\r\nContent-Length: 7\r\nConnection: close\r\n\r\ntoo big")
		io.Copy(io.Discard, c)
	}()
	got := said(Ask(20*time.Second)(t.Context(), "http://"+ln.Addr().String(), nil, make([]byte, 8<<20)))
	if !strings.HasPrefix(got, "413 ") || !strings.Contains(got, `"too big"`) {
		t.Fatal(got)
	}
}

// An answer's events are there as they come, and its time runs until its
// body has been read.
func TestAskReadsEventsAsTheyCome(t *testing.T) {
	next := make(chan string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		for {
			select {
			case s := <-next:
				io.WriteString(w, s)
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	}))
	defer srv.Close()
	reply, err := Ask(2*time.Second)(t.Context(), srv.URL, nil, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	for _, s := range []string{"data: 1\n\n", "data: 2\n\n"} {
		next <- s
		b := make([]byte, len(s))
		if _, err := io.ReadFull(reply.Body, b); err != nil || string(b) != s {
			t.Fatalf("%q, %v", b, err)
		}
	}
	if _, err := io.ReadAll(reply.Body); err == nil {
		t.Error("an answer that never ends was read to its end")
	}
}
