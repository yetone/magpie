package testenv

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
)

// VendorProxy is a proxy on 127.0.0.1 that carries what targets holds
// (host:port → a local address) and turns the rest down: an HTTP proxy
// (CONNECT, and a plain GET in absolute form) or, with socks, a SOCKS5
// one. An HTTP proxy that refuses hangs up on the CONNECT with no answer,
// as YaCo's did for platform.claude.com; a SOCKS5 one answers "not
// allowed by ruleset". asked lists the targets it was asked for.
func VendorProxy(t testing.TB, socks bool, targets map[string]string) (url string, asked func() []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []string
	var conns []net.Conn
	var wg sync.WaitGroup
	// whatever it holds ends with the test: a pipe left open waits on
	// both ends
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	hold := func(c net.Conn) {
		mu.Lock()
		conns = append(conns, c)
		mu.Unlock()
	}
	note := func(target string) string {
		mu.Lock()
		seen = append(seen, target)
		mu.Unlock()
		return targets[target]
	}
	pipe := func(c net.Conn, br *bufio.Reader, to string) {
		up, err := net.Dial("tcp", to)
		if err != nil {
			return
		}
		hold(up)
		defer up.Close()
		done := make(chan struct{}, 2)
		go func() { io.Copy(up, br); done <- struct{}{} }()
		go func() { io.Copy(c, up); done <- struct{}{} }()
		<-done
	}
	serve := func(c net.Conn) {
		defer c.Close()
		br := bufio.NewReader(c)
		if socks {
			// greeting, no auth
			h := make([]byte, 2)
			if _, err := io.ReadFull(br, h); err != nil || h[0] != 5 {
				return
			}
			io.CopyN(io.Discard, br, int64(h[1]))
			c.Write([]byte{5, 0})
			req := make([]byte, 4)
			if _, err := io.ReadFull(br, req); err != nil || req[1] != 1 {
				return
			}
			var host string
			switch req[3] {
			case 1:
				ip := make([]byte, 4)
				io.ReadFull(br, ip)
				host = net.IP(ip).String()
			case 3:
				n, _ := br.ReadByte()
				name := make([]byte, n)
				io.ReadFull(br, name)
				host = string(name)
			case 4:
				ip := make([]byte, 16)
				io.ReadFull(br, ip)
				host = net.IP(ip).String()
			}
			pb := make([]byte, 2)
			io.ReadFull(br, pb)
			to := note(net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(pb)))))
			if to == "" {
				c.Write([]byte{5, 2, 0, 1, 0, 0, 0, 0, 0, 0})
				return
			}
			c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
			pipe(c, br, to)
			return
		}
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		if req.Method == http.MethodConnect {
			to := note(req.Host)
			if to == "" {
				return // hung up, no answer to the CONNECT
			}
			fmt.Fprint(c, "HTTP/1.1 200 Connection established\r\n\r\n")
			pipe(c, br, to)
			return
		}
		host := req.URL.Host
		if req.URL.Port() == "" {
			host += ":80"
		}
		to := note(host)
		if to == "" {
			return
		}
		up, err := net.Dial("tcp", to)
		if err != nil {
			return
		}
		hold(up)
		defer up.Close()
		// one request a connection: the answer ends with it
		req.Close = true
		req.RequestURI = ""
		req.Write(up)
		io.Copy(c, up)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			hold(c)
			wg.Go(func() { serve(c) })
		}
	}()
	scheme := "http"
	if socks {
		scheme = "socks5h"
	}
	return scheme + "://" + ln.Addr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}
