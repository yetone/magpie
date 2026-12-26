package gateway

import (
	"context"
	"net/http"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A narrowWhenRead goroutine takes awaitAllowance and allowances as they
// were when its rest was made, so a test that swaps them while one an
// earlier test began still waits is no data race (#8873: ubuntu -race
// CI, TestFactoryStandardOutLeavesCore's swap against a goroutine
// TestCodexSocketErrorIsItsStatus left). Red under -race without it.
func TestNarrowingTakesItsReadersWhenMade(t *testing.T) {
	old, oldAwait := allowances, awaitAllowance
	defer func() { allowances, awaitAllowance = old, oldAwait }()
	defer narrowing.Wait()
	fresh(t)
	allowances = func(string) map[string]provider.Allowance { return nil }
	awaitAllowance = func(context.Context, string, string) bool { return false }
	c := candidate{p: provider.Provider{ID: "factory", Account: &provider.Account{Agent: "factory", User: "a@x.com"}}, model: "claude-opus-5-5", rest: "factory"}
	if r := (&Server{}).restAfter(&c, 402, http.Header{}, []byte(factoryStandardOut)); r.Key != c.restKey() {
		t.Fatalf("windows unread rests %+v, want the account", r)
	}
	// the next test's swap, with the goroutine not waited on
	allowances = func(string) map[string]provider.Allowance { return nil }
	awaitAllowance = func(context.Context, string, string) bool { return false }
}
