package netproxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// speaksFirst is a server that greets each connection and then echoes it.
func speaksFirst(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.WriteString(c, "hello\n"); io.Copy(c, c) }()
		}
	}()
	return ln.Addr().String()
}

// connectProxy carries CONNECT for the login given ("" for any), sending
// what the far side says first together with its own answer.
func connectProxy(t *testing.T, login string, secure bool) (*url.URL, *string) {
	t.Helper()
	asked := new(string)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = r.Method + " " + r.RequestURI + " " + r.Host
		if u, p, _ := (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth(); login != "" && u+":"+p != login {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		up, err := net.Dial("tcp", r.Host)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer up.Close()
		in := bufio.NewReader(up)
		first, _ := in.ReadString('\n')
		c, _, _ := w.(http.Hijacker).Hijack()
		defer c.Close()
		io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n"+first)
		go func() { io.Copy(up, c); up.Close() }()
		io.Copy(c, in)
	}))
	if secure {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u, asked
}

func says(t *testing.T, c net.Conn) {
	t.Helper()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	in := bufio.NewReader(c)
	if l, err := in.ReadString('\n'); l != "hello\n" {
		t.Fatalf("heard %q %v", l, err)
	}
	io.WriteString(c, "there\n")
	if l, err := in.ReadString('\n'); l != "there\n" {
		t.Fatalf("heard %q %v", l, err)
	}
}

// A connection opens through each kind of proxy, and nothing of what the
// far side says first is lost.
func TestDialVia(t *testing.T) {
	to := speaksFirst(t)
	socks, carried := fakeSOCKS(t, "u", "p@:")
	socks.User = url.UserPassword("u", "p@:")
	plain, asked := connectProxy(t, "me:a b", false)
	plain.User = url.UserPassword("me", "a b")
	for name, p := range map[string]*url.URL{"none": nil, "socks": socks, "http": plain} {
		t.Run(name, func(t *testing.T) {
			c, err := DialVia(t.Context(), p, to)
			if err != nil {
				t.Fatal(err)
			}
			says(t, c)
		})
	}
	if carried.Load() != 1 || *asked != "CONNECT "+to+" "+to {
		t.Errorf("the SOCKS proxy carried %d, the HTTP one was asked %q", carried.Load(), *asked)
	}
}

func TestDialViaRefused(t *testing.T) {
	to := speaksFirst(t)
	p, _ := connectProxy(t, "me:right", false)
	p.User = url.UserPassword("me", "wrong")
	if _, err := DialVia(t.Context(), p, to); err == nil || !strings.Contains(err.Error(), "407") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("a wrong login: %v", err)
	}
	secure, _ := connectProxy(t, "", true)
	if _, err := DialVia(t.Context(), secure, to); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a proxy whose certificate no one signed: %v", err)
	}
	if _, err := DialVia(t.Context(), &url.URL{Scheme: "ftp", Host: "127.0.0.1:1"}, to); err == nil {
		t.Error("dialled through ftp")
	}

	// one that takes the connection and says nothing is left with ctx
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := DialVia(ctx, &url.URL{Scheme: "http", Host: silent.Addr().String()}, to); err == nil || time.Since(start) > 15*time.Second {
		t.Errorf("a silent proxy: %v after %s", err, time.Since(start))
	}
}
