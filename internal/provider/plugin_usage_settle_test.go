package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin account's usage read goes on when whoever asked gives up on it,
// and writes the plan it was told in logins.json. Ending a test, plugin.Settle
// didn't wait for it: the write landed in the folder being removed
// (TestForgetSelectedSubscriptionAccounts, "unlinkat …/.config/magpie:
// directory not empty", #10390), or in the next test's.
func TestSettleWaitsForAReadingGivenUpOn(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	asked, held := make(chan struct{}, 8), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-held
		_, _ = io.WriteString(w, "Late Plan")
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FAKE_USAGE", srv.URL)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Import(ctx, "fakeco", map[string]any{
		"type": "oauth", "refresh": "r-late", "access": "fake", "expires": 9e15, "accountId": "late@fake",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	loginUsageCache.Lock()
	loginUsageCache.m, loginUsageCache.pending = nil, nil
	loginUsageCache.Unlock()

	askCtx, giveUp := context.WithCancel(ctx)
	gaveUp := make(chan struct{})
	go func() { LoginUsage(askCtx, "plugin:fakeco"); close(gaveUp) }()
	select {
	case <-asked:
	case <-ctx.Done():
		t.Fatal("the plugin was never asked for the account's usage")
	}
	giveUp()
	<-gaveUp

	settled := make(chan struct{})
	go func() { plugin.Settle(); close(settled) }()
	select {
	case <-settled:
		t.Error("settled with an account's usage still being read")
	case <-time.After(time.Second):
	}
	close(held)
	<-settled
	for _, l := range readLogins() {
		if l.Agent == "plugin:fakeco" && l.User == "late@fake" {
			if l.Plan != "Late Plan" {
				t.Errorf("the row's plan is %q once settled, want what the reading was told", l.Plan)
			}
			return
		}
	}
	t.Error("no row for late@fake")
}
