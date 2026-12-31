package tuitools

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/netguard"
)

// Ask is how a small program sends a relay's messages: each on a
// connection of its own, its answer read as it comes and waited for no
// longer than timeout, body included. What goes wrong is said in
// net/http's words, which is what the relay in magpie itself passes on.
func Ask(timeout time.Duration) mcprelay.Ask {
	return func(ctx context.Context, rawURL string, fields map[string]string, body []byte) (*mcprelay.Reply, error) {
		reply, err := ask(ctx, timeout, rawURL, fields, body)
		if err != nil {
			return nil, &url.Error{Op: "Post", URL: rawURL, Err: err}
		}
		return reply, nil
	}
}

func ask(ctx context.Context, timeout time.Duration, rawURL string, fields map[string]string, body []byte) (_ *mcprelay.Reply, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" || u.Host == "" {
		return nil, fmt.Errorf("%q isn't an http URL", u.Redacted())
	}
	head, err := askHead(u, fields, len(body))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	why := func(err error) error {
		switch ctx.Err() {
		case nil:
			return err
		case context.DeadlineExceeded:
			return errAskTimeout
		}
		return ctx.Err()
	}
	c, err := netguard.Dial((&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext)(ctx, "tcp", u.Host)
	if err != nil {
		err = why(err)
		cancel()
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	end := func() {
		stop()
		cancel()
		c.Close()
	}
	// The answer is read while the message is still being sent: a gateway
	// that refuses a large one answers before it has read it all.
	sent := make(chan error, 1)
	go func() {
		msg := net.Buffers{head, body}
		_, err := msg.WriteTo(c)
		sent <- err
	}()
	r := bufio.NewReader(c)
	var status int
	var h header
	if _, err = r.Peek(1); err == nil { // io.EOF: hung up without a word
		status, h, err = readAnswer(r)
	}
	if err != nil {
		select {
		case werr := <-sent:
			if werr != nil {
				err = werr
			}
		default:
		}
		err = why(err)
		end()
		return nil, err
	}
	reply := &mcprelay.Reply{Status: status, Length: h.length, Type: h.typ, Session: h.session}
	var from io.Reader = r
	switch {
	case h.chunked:
		reply.Length, from = -1, &chunks{r: r}
	case h.length >= 0:
		from = &sized{r: r, left: h.length}
	}
	reply.Body = &askBody{from, end}
	return reply, nil
}

// askHead is the message's request line and header.
func askHead(u *url.URL, fields map[string]string, length int) ([]byte, error) {
	h := fmt.Appendf(nil, "POST %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: Go-http-client/1.1\r\nContent-Length: %d\r\nConnection: close\r\n", u.RequestURI(), u.Host, length)
	for k, v := range fields {
		for i := range len(v) {
			if (v[i] < ' ' && v[i] != '\t') || v[i] == 0x7f {
				return nil, fmt.Errorf("net/http: invalid header field value for %q", k)
			}
		}
		h = append(append(append(append(h, k...), ": "...), v...), "\r\n"...)
	}
	return append(h, "\r\n"...), nil
}

// errAskTimeout is what a relay waited too long for; net/http says the
// same of a client's timeout.
var errAskTimeout error = askTimeout{}

type askTimeout struct{}

func (askTimeout) Error() string {
	return "context deadline exceeded (Client.Timeout exceeded while awaiting headers)"
}
func (askTimeout) Timeout() bool { return true }
func (askTimeout) Is(e error) bool {
	return e == context.DeadlineExceeded || e == os.ErrDeadlineExceeded
}

// sized is a body of a length its header gave: one that ends sooner was
// cut off.
type sized struct {
	r    io.Reader
	left int64
}

func (s *sized) Read(p []byte) (int, error) {
	if s.left == 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > s.left {
		p = p[:s.left]
	}
	n, err := s.r.Read(p)
	s.left -= int64(n)
	if err == io.EOF && s.left > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// askBody is an answer's body; closing it ends its connection.
type askBody struct {
	io.Reader
	end func()
}

func (b *askBody) Close() error {
	b.end()
	return nil
}
