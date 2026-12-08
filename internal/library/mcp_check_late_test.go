package library

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A local server another app starts after magpie (李飞 on Discord: a login
// item's HTTP server at 127.0.0.1, up three minutes after magpie) was
// "connection refused" in the Library until magpie restarted, while every
// call through the router listed and ran its tools. A failed check is kept
// only a while, and the router reaching the server, saving it, or turning
// it off and on has it checked again.
func TestFailedCheckFollowsTheServer(t *testing.T) {
	for _, c := range []struct {
		name string
		// again does what has the server checked anew; it is given the
		// server, up now
		again func(t *testing.T, s *Server)
	}{
		{"its wait over", func(t *testing.T, s *Server) {
			// the check's time is ms: the wait is over once a few have passed
			was := failRetry
			failRetry = time.Millisecond
			t.Cleanup(func() { failRetry = was })
			time.Sleep(5 * time.Millisecond)
		}},
		{"the router reached it", func(t *testing.T, s *Server) {
			t.Cleanup(hubStopAll)
			ts, err := backendOf(s).tools(context.Background())
			if err != nil || len(ts) != 2 {
				t.Fatalf("the router's list: %v, %v", ts, err)
			}
		}},
		{"saved as it was", func(t *testing.T, s *Server) {
			if _, err := SaveServer(s.Name, *s); err != nil {
				t.Fatal(err)
			}
		}},
		{"turned off and on", func(t *testing.T, s *Server) {
			if _, err := ServerOn(s.Name, false); err != nil {
				t.Fatal(err)
			}
			if _, err := ServerOn(s.Name, true); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sandbox(t)
			checked.Lock()
			checked.m = map[string]checkedServer{}
			checked.Unlock()
			// a port nothing listens on yet, the server's own later
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().String()
			ln.Close()
			s := &Server{Name: "late", Transport: "http", URL: "http://" + addr + "/mcp", Agents: []string{"claude"}}
			if _, err := SaveServer("", *s); err != nil {
				t.Fatal(err)
			}
			m, err := CheckServers(context.Background(), []string{"late"}, false)
			if err != nil || m["late"].Why != "refused" {
				t.Fatalf("before it is up: %+v, %v", m["late"], err)
			}
			// up now, on the address it had
			ln, err = net.Listen("tcp", addr)
			if err != nil {
				t.Skipf("the port was taken meanwhile: %v", err)
			}
			srv := httptest.NewUnstartedServer(mcpHandler(t, false, new(http.Header)))
			srv.Listener.Close()
			srv.Listener = ln
			srv.Start()
			t.Cleanup(srv.Close)
			// a look straight after is the failure kept, not another
			// connection each time the page is drawn
			if m, _ := CheckServers(context.Background(), []string{"late"}, false); m["late"].Why != "refused" {
				t.Fatalf("checked again at once: %+v", m["late"])
			}
			c.again(t, s)
			m, err = CheckServers(context.Background(), []string{"late"}, false)
			if err != nil || m["late"].State != "ok" || m["late"].Tools != 2 {
				t.Fatalf("up, and still shown as %+v (%v)", m["late"], err)
			}
		})
	}
}

// Each failure in a row waits twice the one before, up to failRetryMax.
func TestFailedCheckWaitsLonger(t *testing.T) {
	now := time.Now()
	at := func(ago time.Duration, fails int) checkedServer {
		return checkedServer{h: ServerHealth{State: "error", At: now.Add(-ago).UnixMilli()}, fails: fails}
	}
	for _, c := range []struct {
		ago   time.Duration
		fails int
		due   bool
	}{
		{10 * time.Second, 1, false},
		{16 * time.Second, 1, true},
		{20 * time.Second, 2, false},
		{31 * time.Second, 2, true},
		{4 * time.Minute, 6, false},
		{5 * time.Minute, 6, true},
		{4 * time.Minute, 40, false},
		{5 * time.Minute, 40, true},
	} {
		if got := at(c.ago, c.fails).due(now); got != c.due {
			t.Errorf("%d failures, %v ago: due %v, want %v", c.fails, c.ago, got, c.due)
		}
	}
	ok := checkedServer{h: ServerHealth{State: "ok", At: now.Add(-time.Hour).UnixMilli()}}
	if ok.due(now) {
		t.Error("a working server's check is never due")
	}
}
