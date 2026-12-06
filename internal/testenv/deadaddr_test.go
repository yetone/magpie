package testenv

import (
	"net"
	"strings"
	"testing"
	"time"
)

// A dead address refuses a connect at once, and a listener asking for a
// free port is never handed its port (#8515).
func TestDeadAddrRefusesAndKeepsItsPort(t *testing.T) {
	a := DeadAddr(t)
	start := time.Now()
	c, err := net.DialTimeout("tcp", a, 10*time.Second)
	if err == nil {
		c.Close()
		t.Fatalf("a connect to %s went through", a)
	}
	// "connection refused"; Windows: "… actively refused it"
	if !strings.Contains(err.Error(), "refused") {
		t.Fatalf("a connect to %s: %v after %v, want refused", a, err, time.Since(start))
	}
	_, p, _ := net.SplitHostPort(a)
	for range 2000 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		got := l.Addr().String()
		l.Close()
		if _, gp, _ := net.SplitHostPort(got); gp == p {
			t.Fatalf("a listener asking for a free port was given %s's port", a)
		}
	}
}
