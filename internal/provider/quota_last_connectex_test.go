package provider

import (
	"errors"
	"net/url"
	"testing"
	"time"
)

// #5341: Windows' refused connection is transient too; a bad sign-in is not.
func TestKeepLastAfterWindowsConnectionRefused(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reset := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	reset()
	t.Cleanup(reset)
	later := time.Now().Add(time.Hour)
	good := SubscriptionQuota{Provider: "codex", User: "windows-test", Windows: []QuotaWindow{
		{Name: "5 hours", Used: 40, ResetsAt: &later, Span: 5 * time.Hour},
	}}
	keepLast(good, "")
	err := codexUsageWords(&url.Error{Op: "Get", URL: "http://127.0.0.1:1/backend-api/wham/usage",
		Err: errors.New("dial tcp 127.0.0.1:1: connectex: No connection could be made because the target machine actively refused it.")})
	q := keepLast(SubscriptionQuota{Provider: good.Provider, User: good.User, Error: err.Error()}, "")
	if q.Error != "" || q.AsOf == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 {
		t.Fatalf("connection failure lost the last reading: %+v", q)
	}
	denied := SubscriptionQuota{Provider: good.Provider, User: good.User, Error: "ChatGPT answered the usage read with HTTP 401 Unauthorized"}
	if q := keepLast(denied, ""); q.Error != denied.Error || q.AsOf != nil {
		t.Fatalf("bad sign-in hidden by the last reading: %+v", q)
	}
}

// The same loss on the reset wording: a bare "wsarecv: ... forcibly closed
// by the remote host." carries no WSA code for ECONN[A-Z]+ to find, so it
// needs its own word. A connectex timeout keeps the reading too, as
// "connection timed out" does on macOS and Linux: it says nothing about
// the account either.
func TestKeepLastAfterWindowsConnectionReset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reset := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	reset()
	t.Cleanup(reset)
	later := time.Now().Add(time.Hour)
	good := SubscriptionQuota{Provider: "codex", User: "windows-test", Windows: []QuotaWindow{
		{Name: "5 hours", Used: 40, ResetsAt: &later, Span: 5 * time.Hour},
	}}
	keepLast(good, "")
	resetErr := codexUsageWords(&url.Error{Op: "Get", URL: "http://127.0.0.1:1/backend-api/wham/usage",
		Err: errors.New("read tcp 127.0.0.1:63000->127.0.0.1:1: wsarecv: An existing connection was forcibly closed by the remote host.")})
	q := keepLast(SubscriptionQuota{Provider: good.Provider, User: good.User, Error: resetErr.Error()}, "")
	if q.Error != "" || q.AsOf == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 {
		t.Fatalf("reset losing the connection lost the last reading: %+v", q)
	}
	timeoutErr := "dial tcp public.example:443: connectex: " + windowsLost[10060]
	if q := keepLast(SubscriptionQuota{Provider: good.Provider, User: good.User, Error: timeoutErr}, ""); q.Error != "" || q.AsOf == nil {
		t.Fatalf("a connect timeout lost the last reading: %+v", q)
	}
}

// windowsLost are Windows' words for a connection lost on the way, as Go
// says them there (syscall.Errno(n).Error() on Windows 11, go1.26.12;
// TestWindowsLostIsWindowsWords holds them to it on Windows).
var windowsLost = map[int]string{
	10051: "A socket operation was attempted to an unreachable network.",
	10053: "An established connection was aborted by the software in your host machine.",
	10054: "An existing connection was forcibly closed by the remote host.",
	10060: "A connection attempt failed because the connected party did not properly respond after a period of time, or established connection failed because connected host has failed to respond.",
	10061: "No connection could be made because the target machine actively refused it.",
	10065: "A socket operation was attempted to an unreachable host.",
}

// A connection lost on the way says nothing about the account in any
// system's words: each of Windows' keeps the last reading as its macOS and
// Linux sibling does (#5341), and a sign-in gone bad still doesn't.
func TestPassingReadsEachSystemsWords(t *testing.T) {
	for _, c := range []struct {
		errno int
		op    string
		unix  []string
	}{
		{10061, "dial tcp 127.0.0.1:1: connectex: ", []string{"connect: connection refused"}},
		{10054, "read tcp 127.0.0.1:63000->127.0.0.1:1: wsarecv: ", []string{"read: connection reset by peer"}},
		{10053, "write tcp 127.0.0.1:63000->127.0.0.1:1: wsasend: ", []string{"write: software caused connection abort"}},
		// Linux's ETIMEDOUT, then macOS's
		{10060, "dial tcp 203.0.113.1:443: connectex: ", []string{"connect: connection timed out", "connect: operation timed out"}},
		{10051, "dial tcp 203.0.113.1:443: connectex: ", []string{"connect: network is unreachable"}},
		{10065, "dial tcp 203.0.113.1:443: connectex: ", []string{"connect: no route to host"}},
	} {
		for _, said := range append([]string{c.op + windowsLost[c.errno]}, c.unix...) {
			if !passing.MatchString(`couldn't reach chatgpt.com for the usage read: ` + said) {
				t.Errorf("%d: %q isn't read as passing", c.errno, said)
			}
		}
	}
	for _, said := range []string{
		"ChatGPT answered the usage read with HTTP 401 Unauthorized: Could not parse your authentication token. Please try signing in again.",
		"ChatGPT answered the usage read with HTTP 403 Forbidden: deactivated_workspace",
		"the sign-in was refused: invalid_grant",
	} {
		if passing.MatchString(said) {
			t.Errorf("%q is read as passing", said)
		}
	}
}
