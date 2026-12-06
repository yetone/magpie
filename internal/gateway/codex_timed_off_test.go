package gateway

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// infiniter on Discord: the account Codex is signed in to, its allowance
// spent, stopped in magpie for seven days while another is on. No turn
// goes to it until the time is up; then it is first again, with nothing
// done by hand.
func TestCodexTimedStopComesBack(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	var tried, models []string
	usedUp(t, &tried, &models)
	now := time.Now()
	t.Cleanup(provider.OffClockForTest(func() time.Time { return now }))

	until := now.Add(7 * 24 * time.Hour)
	if err := provider.SetLoginOffFor("codex", "me@example.com", until); err != nil {
		t.Fatal(err)
	}
	code, body := codexPost(t, `{"model":"gpt-5.5","stream":true,"input":"ping"}`)
	if code != 200 || strings.Join(tried, ",") != "acct-2" {
		t.Fatalf("stopped: %d %s tried %v", code, body, tried)
	}
	now = until.Add(-time.Minute)
	tried = nil
	codexPost(t, `{"model":"gpt-5.5","stream":true,"input":"ping"}`)
	if strings.Join(tried, ",") != "acct-2" {
		t.Fatalf("a minute before its time, tried %v", tried)
	}

	// the minute's look magpie takes while it serves (KeepTimedOffWoken),
	// once: what is built from the accounts is built again
	now = until
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider.KeepTimedOffWoken(ctx, nil)
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
	tried = nil
	codexPost(t, `{"model":"gpt-5.5","stream":true,"input":"ping"}`)
	if len(tried) == 0 || tried[0] != "acct-1" {
		t.Fatalf("at its time, tried %v", tried)
	}
	for _, l := range provider.Logins("codex") {
		if l.User == "me@example.com" && (l.Paused || l.OffUntil != nil) {
			t.Fatalf("own account still stopped: %+v", l)
		}
	}
}
