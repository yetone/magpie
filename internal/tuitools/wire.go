package tuitools

// The tool server's callback and the bridge speak HTTP/1.1 by hand, one
// request a connection: both run in the small helper program
// (internal/helperexe), and net/http brought crypto/tls, x509 and HTTP/2
// with it, which the callback, plain HTTP to this computer, never used
// (38 more package inits, ~17M more instructions to start the program,
// ~5.5 MB more resident memory on a test Mac). The far end of the
// callback is magpie's gateway (net/http) or a Bridge; a Bridge's
// callers are the tool server and, in tests, net/http's client.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/netguard"
)

// bodyMost is the most of a body either end reads.
const bodyMost = 32 << 20

// post sends body to rawURL (http only: the callback is this computer, in
// the clear) and gives the answer's status and up to bodyMost of its body.
// It never goes through a proxy.
func post(rawURL string, body []byte) (int, []byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0, nil, err
	}
	if u.Scheme != "http" || u.Host == "" {
		return 0, nil, fmt.Errorf("callback %q: not an http URL", u.Redacted())
	}
	addr := u.Host
	if u.Port() == "" {
		addr = net.JoinHostPort(u.Hostname(), "80")
	}
	c, err := netguard.Dial((&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext)(context.Background(), "tcp", addr)
	if err != nil {
		return 0, nil, err
	}
	defer c.Close()
	var req bytes.Buffer
	fmt.Fprintf(&req, "POST %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: Go-http-client/1.1\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", u.RequestURI(), u.Host, len(body))
	req.Write(body)
	if _, err := c.Write(req.Bytes()); err != nil {
		return 0, nil, err
	}
	r := bufio.NewReader(c)
	status, h, err := readAnswer(r)
	if err != nil {
		return 0, nil, err
	}
	b, err := readBody(r, h, true)
	return status, b, err
}

// readAnswer reads an answer up to its body.
func readAnswer(r *bufio.Reader) (int, header, error) {
	for {
		line, err := readLine(r)
		if err != nil {
			return 0, header{}, err
		}
		proto, rest, _ := strings.Cut(line, " ")
		code, _, _ := strings.Cut(rest, " ")
		status, err := strconv.Atoi(code)
		if !strings.HasPrefix(proto, "HTTP/1.") || err != nil || status < 100 || status > 999 {
			return 0, header{}, fmt.Errorf("malformed HTTP response %q", line)
		}
		h, err := readHeader(r)
		if err != nil {
			return 0, header{}, err
		}
		if status < 200 && status != 101 {
			continue // 100 Continue and the like come before the answer
		}
		return status, h, nil
	}
}

// header is a message's header as the two ends read it: the fields a
// body's length rests on, and an answer's type and MCP session.
type header struct {
	length       int64 // -1: not given
	chunked      bool
	typ, session string
}

func readLine(r *bufio.Reader) (string, error) {
	var line []byte
	for {
		part, more, err := r.ReadLine()
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return "", err
		}
		line = append(line, part...)
		if len(line) > 64<<10 {
			return "", errors.New("HTTP header line too long")
		}
		if !more {
			return string(line), nil
		}
	}
}

func readHeader(r *bufio.Reader) (header, error) {
	h := header{length: -1}
	for n := 0; ; n++ {
		line, err := readLine(r)
		if err != nil {
			return h, err
		}
		if line == "" {
			return h, nil
		}
		if n > 256 {
			return h, errors.New("too many HTTP header fields")
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return h, fmt.Errorf("malformed HTTP header %q", line)
		}
		v = strings.TrimSpace(v)
		switch {
		case strings.EqualFold(k, "Content-Length"):
			l, err := strconv.ParseInt(v, 10, 64)
			if err != nil || l < 0 {
				return h, fmt.Errorf("bad Content-Length %q", v)
			}
			h.length = l
		case strings.EqualFold(k, "Transfer-Encoding"):
			h.chunked = strings.EqualFold(v, "chunked")
		case h.typ == "" && strings.EqualFold(k, "Content-Type"):
			h.typ = v
		case h.session == "" && strings.EqualFold(k, mcprelay.SessionHeader):
			h.session = v
		}
	}
}

// readBody reads up to bodyMost of a body; one with neither a length nor
// chunks runs to EOF when toEOF (an answer), and is empty otherwise (a
// request).
func readBody(r *bufio.Reader, h header, toEOF bool) ([]byte, error) {
	var body io.Reader
	switch {
	case h.chunked:
		body = &chunks{r: r}
	case h.length >= 0:
		body = io.LimitReader(r, h.length)
	case toEOF:
		body = r
	default:
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(body, bodyMost))
	if err == nil && h.length > int64(len(b)) && len(b) < bodyMost {
		err = io.ErrUnexpectedEOF
	}
	return b, err
}

// chunks reads a chunked body.
type chunks struct {
	r    *bufio.Reader
	left int64
	done bool
}

func (c *chunks) Read(p []byte) (int, error) {
	for c.left == 0 {
		if c.done {
			return 0, io.EOF
		}
		line, err := readLine(c.r)
		if err != nil {
			return 0, err
		}
		size, _, _ := strings.Cut(line, ";")
		n, err := strconv.ParseInt(strings.TrimSpace(size), 16, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("malformed chunk size %q", line)
		}
		if n == 0 {
			// the trailer, to its blank line
			if _, err := readHeader(c.r); err != nil {
				return 0, err
			}
			c.done = true
			return 0, io.EOF
		}
		c.left = n
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left == 0 && err == nil {
		// the CRLF after a chunk's data
		var crlf [2]byte
		if _, err = io.ReadFull(c.r, crlf[:]); err == nil && crlf != [2]byte{'\r', '\n'} {
			err = errors.New("malformed chunk end")
		}
	}
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// request is a request as the bridge reads it.
type request struct {
	method string
	path   string
	body   []byte
}

// errNotHere is a request to a method or path nobody answers here: its
// body is never read.
var errNotHere = errors.New("no such method or path")

// readRequest reads a request's line, header and up to bodyMost of its
// body, the header within headerWait and the body within bodyWait. A
// request here (method, path) doesn't take is errNotHere before its body
// is read: whoever doesn't know the bridge's token can make it hold
// neither a body nor a connection waiting on one.
func readRequest(c net.Conn, r *bufio.Reader, headerWait time.Duration, here func(method, path string) bool) (request, error) {
	c.SetReadDeadline(time.Now().Add(headerWait))
	line, err := readLine(r)
	if err != nil {
		return request{}, err
	}
	method, rest, _ := strings.Cut(line, " ")
	target, proto, _ := strings.Cut(rest, " ")
	if method == "" || target == "" || !strings.HasPrefix(proto, "HTTP/1.") {
		return request{}, fmt.Errorf("malformed HTTP request %q", line)
	}
	u, err := url.ParseRequestURI(target)
	if err != nil {
		return request{}, err
	}
	h, err := readHeader(r)
	if err != nil {
		return request{}, err
	}
	req := request{method: method, path: u.Path}
	if here != nil && !here(method, u.Path) {
		return req, errNotHere
	}
	if method != "POST" {
		c.SetReadDeadline(time.Time{})
		return req, nil
	}
	c.SetReadDeadline(time.Now().Add(bodyWait))
	req.body, err = readBody(r, h, false)
	c.SetReadDeadline(time.Time{})
	return req, err
}

// bodyWait is how long a request's body may take to arrive once its
// header has: a tool call's, from a program on this computer, takes
// moments.
const bodyWait = time.Minute

// writeAnswer writes an answer and says the connection ends with it.
func writeAnswer(w io.Writer, status int, contentType string, body []byte) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", status, statusText[status])
	if contentType != "" {
		fmt.Fprintf(&b, "Content-Type: %s\r\n", contentType)
	}
	if contentType == textPlain {
		b.WriteString("X-Content-Type-Options: nosniff\r\n")
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\nConnection: close\r\n\r\n", len(body))
	b.Write(body)
	_, err := w.Write(b.Bytes())
	return err
}

const textPlain = "text/plain; charset=utf-8"

var statusText = map[int]string{
	200: "OK",
	400: "Bad Request",
	404: "Not Found",
	503: "Service Unavailable",
}
