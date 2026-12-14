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
// needs its own word. A connectex timeout is not a refusal and must not
// pass as one (a bare "connectex" alternative would take it).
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
	timeoutErr := "dial tcp public.example:443: connectex: A connection attempt failed because the connected party did not properly respond after a period of time."
	if q := keepLast(SubscriptionQuota{Provider: good.Provider, User: good.User, Error: timeoutErr}, ""); q.Error == "" {
		t.Fatalf("connect timeout passed as a lost connection: %+v", q)
	}
}
